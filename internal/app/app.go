// Package app wires the 8111 poller, the rule engine, the toy link and the web panel.
package app

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"sync"
	"time"

	"lovethunder/internal/autostart"
	"lovethunder/internal/config"
	"lovethunder/internal/logx"
	"lovethunder/internal/lovense"
	"lovethunder/internal/paths"
	"lovethunder/internal/redact"
	"lovethunder/internal/rules"
	"lovethunder/internal/state"
	"lovethunder/internal/update"
	"lovethunder/internal/wt"
)

// NoticeVersion is the current first-run notice. Raise it when the text changes in a way
// users must see again.
const NoticeVersion = 1

// Disclaimer is the short notice for logs and the CLI.
const Disclaimer = "Love Thunder is an unofficial fan project. It is not affiliated with or endorsed by " +
	"Gaijin Entertainment (War Thunder) or Lovense. Adults (18+) only. Use at your own risk; keep the " +
	"intensity cap low and the STOP button (Esc) in reach."

// Version is set at build time with -ldflags "-X lovethunder/internal/app.Version=..."
var Version = "dev"

// LogEntry is one line of the live log.
type LogEntry struct {
	ID      int64          `json:"id"`
	Time    time.Time      `json:"time"`
	Kind    string         `json:"kind"` // event | sent | skip | error | info
	Text    string         `json:"text"`
	Outcome *rules.Outcome `json:"outcome,omitempty"`
}

// LovenseStatus is the toy side state for the panel.
type LovenseStatus struct {
	Mode    string        `json:"mode"` // mock | local
	URL     string        `json:"url"`
	OK      bool          `json:"ok"`
	Error   string        `json:"error,omitempty"`
	Toys    []lovense.Toy `json:"toys"`
	Checked time.Time     `json:"checked"`
}

// App is the running program.
type App struct {
	Path      string
	ForceMock bool
	State     *state.Store
	Dirs      paths.Dirs      // where config, state and logs live (empty in tests)
	PanelURL  string          // set by main once the panel listens
	LogLines  func() []string // recent app log lines for diagnostics, may be nil
	Updater   *update.Checker
	Autostart autostart.Manager // nil when this system has no autostart support
	QuitFunc  func()            // starts a graceful exit (POST /api/quit); nil = not offered
	asMu      sync.Mutex        // one autostart change at a time (the portal may show a dialog)
	cfgMu     sync.Mutex        // one SetConfig at a time

	mu      sync.Mutex
	cfg     config.Config
	lov     LovenseStatus
	logs    []LogEntry
	nextID  int64
	subs    map[chan LogEntry]struct{}
	mock    *lovense.Mock
	real    *lovense.HTTP
	Engine  *rules.Engine
	Poller  *wt.Poller
	refresh chan struct{}
	bind    string
}

// New builds the app from a config file path.
func New(path string, forceMock bool) (*App, error) {
	cfg, err := config.Load(path)
	a := &App{Path: path, ForceMock: forceMock, cfg: cfg, subs: map[chan LogEntry]struct{}{},
		mock: &lovense.Mock{}, refresh: make(chan struct{}, 1), State: &state.Store{}}
	a.real = lovense.NewHTTP(a.lovenseURL)
	a.real.Debugf = logx.Debugf
	logx.SetVerbose(cfg.VerboseLog)
	a.Engine = rules.NewEngine(a.mock, nil, cfg.Settings)
	if rerr := a.Engine.SetRules(cfg.Rules); rerr != nil {
		a.Logf("error", "config rules invalid, using defaults: %v", rerr)
		a.Engine.SetRules(rules.Defaults())
	}
	a.applyClient()
	a.Poller = wt.NewPoller(a.wtURL, a.nickname, a.onEvent)
	a.Poller.Debugf = logx.Debugf
	a.Poller.Tracker.Lang = a.hudLanguage
	a.Updater = &update.Checker{
		Current: Version,
		Repo:    func() string { a.mu.Lock(); defer a.mu.Unlock(); return a.cfg.UpdateRepo },
		Enabled: func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.cfg.UpdateCheck },
		Store:   func() *state.Store { return a.State },
		Notify: func(r update.Result) {
			a.Logf("info", "Love Thunder %s is out (you have %s): %s. Nothing is installed automatically.", r.Latest, r.Current, r.URL)
		},
	}
	if err != nil {
		a.Logf("error", "could not read config (%v), using defaults", err)
	}
	return a, nil
}

func (a *App) wtURL() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return fmt.Sprintf("http://%s:%d", a.cfg.WT.Host, a.cfg.WT.Port)
}

func (a *App) nickname() string { a.mu.Lock(); defer a.mu.Unlock(); return a.cfg.WT.Nickname }

func (a *App) hudLanguage() string { a.mu.Lock(); defer a.mu.Unlock(); return a.cfg.WT.Language }

func (a *App) lovenseURL() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return lovense.BaseURL(a.cfg.Lovense.Host, a.cfg.Lovense.Port, a.cfg.Lovense.HTTPS)
}

func (a *App) mockMode() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ForceMock || a.cfg.Lovense.Mock
}

func (a *App) applyClient() {
	var c lovense.Client = a.real
	if a.mockMode() {
		c = a.mock
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	err := a.Engine.SwapClient(ctx, c) // stops the old link first
	cancel()
	if err != nil {
		a.Logf("error", "stop on the old toy link failed: %v", err)
	}
	select {
	case a.refresh <- struct{}{}:
	default:
	}
}

// Config returns a copy of the current config, with live rules and settings.
func (a *App) Config() config.Config {
	a.mu.Lock()
	c := a.cfg
	a.mu.Unlock()
	c.Rules = a.Engine.Rules()
	c.Settings = a.Engine.Settings()
	return c
}

// SetConfig validates, saves and then applies a new config. Calls are serialized, and
// nothing is applied when the save fails.
func (a *App) SetConfig(c config.Config) error {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if err := c.Validate(); err != nil {
		return err
	}
	if c.UpdateRepo != "" && !update.ValidRepo(c.UpdateRepo) {
		return fmt.Errorf("update repository must look like owner/repo")
	}
	if err := rules.ValidateRules(c.Rules); err != nil {
		return err
	}
	a.mu.Lock()
	if c.PanelPort == 0 {
		c.PanelPort = a.cfg.PanelPort
	}
	if c.PanelBind == "" {
		c.PanelBind = a.cfg.PanelBind
	}
	a.mu.Unlock()
	if err := config.Save(a.Path, c); err != nil {
		return fmt.Errorf("could not save the config: %w", err)
	}

	s := c.Settings
	a.Engine.SetRules(c.Rules) // validated above
	wasEnabled := a.Engine.Settings().Enabled
	a.Engine.SetSettings(s)
	a.mu.Lock()
	a.cfg = c
	a.mu.Unlock()
	a.applyClient()
	if logx.Verbose() != c.VerboseLog {
		logx.SetVerbose(c.VerboseLog)
		a.Logf("info", "verbose log %v", c.VerboseLog)
	}
	if wasEnabled && !s.Enabled {
		a.Engine.StopToys(context.Background())
	}
	a.Logf("info", "config saved")
	return nil
}

// Lovense returns the toy side status.
func (a *App) Lovense() LovenseStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lov
}

// RefreshToys asks the toy loop to poll now.
func (a *App) RefreshToys() {
	select {
	case a.refresh <- struct{}{}:
	default:
	}
}

// CheckToys asks the toy link for its toys once (read only; used by -diagnose).
func (a *App) CheckToys(ctx context.Context) { a.checkToys(ctx) }

func (a *App) checkToys(ctx context.Context) {
	mock := a.mockMode()
	st := LovenseStatus{Mode: "local", URL: a.lovenseURL(), Checked: time.Now()}
	var c lovense.Client = a.real
	if mock {
		st.Mode, st.URL, c = "mock", "dry-run (no toy)", a.mock
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	toys, err := c.GetToys(cctx)
	cancel()
	st.Toys = toys
	if err != nil {
		st.Error = err.Error()
	} else {
		st.OK = true
	}
	a.mu.Lock()
	was := a.lov.OK
	a.lov = st
	a.mu.Unlock()
	if was != st.OK {
		if st.OK {
			a.Logf("info", "Lovense connected (%s), %d toy(s)", st.Mode, len(toys))
		} else {
			a.Logf("error", "Lovense not reachable: %s", st.Error)
		}
	}
}

// Run starts the poller and the toy loop. It blocks until ctx ends, then stops the toys.
func (a *App) Run(ctx context.Context) {
	var poll sync.WaitGroup
	poll.Add(1)
	go func() { defer poll.Done(); a.Poller.Run(ctx) }()
	go a.Updater.Run(ctx)
	go func() {
		wasUp := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			up := a.Poller.Status().Connected
			if up != wasUp {
				if up {
					a.Logf("info", "War Thunder 8111 connected")
				} else {
					a.Logf("info", "War Thunder 8111 not reachable (game closed)")
				}
				wasUp = up
			}
		}
	}()
	a.checkToys(ctx)
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			// no poll or event dispatch may run after the final Stop
			poll.Wait()
			sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			// latched, so a late panel request cannot start the toy again
			a.Engine.Panic(sctx)
			cancel()
			return
		case <-t.C:
		case <-a.refresh:
		}
		a.checkToys(ctx)
	}
}

func (a *App) onEvent(ev wt.Event) {
	o := a.Engine.Handle(context.Background(), ev)
	a.logOutcome(o, wt.Continuous(ev.Type))
}

// Simulate pushes a fake event through the rules (panel "simulate").
func (a *App) Simulate(ev wt.Event) rules.Outcome {
	ev.Time = time.Now()
	if ev.Text == "" {
		ev.Text = "simulated"
	}
	o := a.Engine.Handle(context.Background(), ev)
	a.logOutcome(o, false)
	return o
}

// Test fires one rule.
func (a *App) Test(id string) (rules.Outcome, error) {
	o, err := a.Engine.Test(context.Background(), id)
	if err == nil {
		a.logOutcome(o, false)
	}
	return o, err
}

func describe(ev wt.Event) string {
	s := ev.Type
	if ev.Target != "" {
		s += " [" + ev.Target + "]"
	}
	if ev.Streak > 0 {
		s += " streak " + strconv.Itoa(ev.Streak)
	}
	if ev.Value != 0 && ev.Type != "kill" {
		s += " value " + strconv.FormatFloat(ev.Value, 'f', 2, 64)
	}
	if ev.Text != "" {
		s += " - " + ev.Text
	}
	return s
}

func (a *App) logOutcome(o rules.Outcome, quiet bool) {
	if quiet && !o.Sent {
		return // continuous events that did nothing would flood the log
	}
	kind := "skip"
	text := describe(o.Event)
	switch {
	case o.Sent:
		kind = "sent"
		text += " -> " + o.RuleID + ": " + o.Command
	case o.Reason == "no rule":
		kind = "event"
	case o.Command != "":
		kind = "error"
		text += " -> " + o.RuleID + " failed: " + o.Reason
	default:
		text += " -> " + o.RuleID + " skipped: " + o.Reason
	}
	oc := o
	a.add(LogEntry{Kind: kind, Text: text, Outcome: &oc})
}

// Logf adds an info or error line.
func (a *App) Logf(kind, format string, args ...any) {
	a.add(LogEntry{Kind: kind, Text: fmt.Sprintf(format, args...)})
}

func (a *App) add(e LogEntry) {
	e.Text = redact.Secrets(e.Text)
	if e.Kind != "skip" || logx.Verbose() {
		log.Printf("%s: %s", e.Kind, e.Text) // to the log file (and stderr)
	}
	a.mu.Lock()
	a.nextID++
	e.ID = a.nextID
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	a.logs = append(a.logs, e)
	if len(a.logs) > 300 {
		a.logs = a.logs[len(a.logs)-300:]
	}
	for ch := range a.subs {
		select {
		case ch <- e:
		default: // slow client: drop
		}
	}
	a.mu.Unlock()
}

// Logs returns recent log lines.
func (a *App) Logs() []LogEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]LogEntry(nil), a.logs...)
}

// Subscribe returns a channel of new log lines and a cancel func.
func (a *App) Subscribe() (chan LogEntry, func()) {
	ch := make(chan LogEntry, 64)
	a.mu.Lock()
	a.subs[ch] = struct{}{}
	a.mu.Unlock()
	return ch, func() {
		a.mu.Lock()
		delete(a.subs, ch)
		a.mu.Unlock()
	}
}

// Bind returns the panel listen address (set at start, default 127.0.0.1).
func (a *App) Bind() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.bind != "" {
		return a.bind
	}
	return a.cfg.PanelBind
}

// SetBind records the address the panel really listens on.
func (a *App) SetBind(b string) { a.mu.Lock(); a.bind = b; a.mu.Unlock() }

// PanelPort returns the configured panel port.
func (a *App) PanelPort() int { a.mu.Lock(); defer a.mu.Unlock(); return a.cfg.PanelPort }

// AutostartStatus is the login-start state for the panel.
type AutostartStatus struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Method    string `json:"method,omitempty"`
	Error     string `json:"error,omitempty"`
}

// AutostartState reads the current autostart setting.
func (a *App) AutostartState() AutostartStatus {
	if a.Autostart == nil {
		return AutostartStatus{}
	}
	on, err := a.Autostart.Enabled()
	return AutostartStatus{Supported: true, Enabled: on, Method: a.Autostart.Method(), Error: errString(err)}
}

// SetAutostart turns start-at-login on or off.
func (a *App) SetAutostart(on bool) error {
	if a.Autostart == nil {
		return autostart.ErrUnsupported
	}
	a.asMu.Lock()
	defer a.asMu.Unlock()
	if err := a.Autostart.Set(on); err != nil {
		a.Logf("error", "autostart: %v", err)
		return err
	}
	state := "off"
	if on {
		state = "on"
	}
	a.Logf("info", "start at login turned %s (%s)", state, a.Autostart.Method())
	return nil
}

// NoticeAccepted reports whether the user accepted the current first-run notice.
func (a *App) NoticeAccepted() bool { return a.State.Get().NoticeAccepted >= NoticeVersion }

// AcceptNotice records that the user read and accepted the notice.
func (a *App) AcceptNotice() error {
	a.Logf("info", "first-run notice accepted")
	return a.State.Update(func(d *state.Data) { d.NoticeAccepted = NoticeVersion })
}

package rules

import (
	"context"
	"fmt"
	"sync"
	"time"

	"lovethunder/internal/lovense"
	"lovethunder/internal/wt"
)

// Outcome says what happened to one event.
type Outcome struct {
	Time    time.Time        `json:"time"`
	Event   wt.Event         `json:"event"`
	RuleID  string           `json:"ruleId,omitempty"`
	Sent    bool             `json:"sent"`
	Command string           `json:"command,omitempty"`
	Peak    float64          `json:"peak,omitempty"`
	Reason  string           `json:"reason,omitempty"` // why not sent, or the send error
	Raw     *lovense.Command `json:"-"`
}

// Engine picks a rule for each event and drives the toy within the limits.
type Engine struct {
	mu       sync.Mutex
	sendMu   sync.Mutex // one toy command at a time, so nothing lands after a Stop
	rules    []Rule
	settings Settings
	client   lovense.Client
	Now      func() time.Time

	stopped   bool // panic latch: nothing is sent until Arm
	cooldown  map[string]time.Time
	busyUntil time.Time
	busyPrio  int
	lastSend  time.Time
	lastCont  map[string]string // last continuous action per rule, for dedupe
	lastErr   string
	epoch     uint64             // bumped by every Stop; a command decided in an older epoch is dropped
	inflight  context.CancelFunc // cancels the command being sent, if any
}

// NewEngine makes an engine.
func NewEngine(c lovense.Client, rs []Rule, s Settings) *Engine {
	return &Engine{client: c, rules: rs, settings: s, Now: time.Now,
		cooldown: map[string]time.Time{}, lastCont: map[string]string{}}
}

// SetClient swaps the toy link (mock vs real) without stopping the old one.
func (e *Engine) SetClient(c lovense.Client) { e.mu.Lock(); e.client = c; e.mu.Unlock() }

// SwapClient stops the old toy link, then switches to c, so a toy left running on the
// old link is not stranded. It does nothing when c is already the link.
func (e *Engine) SwapClient(ctx context.Context, c lovense.Client) error {
	e.mu.Lock()
	old := e.client
	if old == c {
		e.mu.Unlock()
		return nil
	}
	e.beginStop()
	e.mu.Unlock()
	e.sendMu.Lock()
	defer e.sendMu.Unlock()
	var err error
	if old != nil {
		err = old.Send(ctx, lovense.StopCommand())
	}
	e.mu.Lock()
	e.client = c
	e.mu.Unlock()
	return err
}

// Client returns the toy link.
func (e *Engine) Client() lovense.Client { e.mu.Lock(); defer e.mu.Unlock(); return e.client }

// ValidateRules checks every rule and that the ids are unique.
func ValidateRules(rs []Rule) error {
	seen := map[string]bool{}
	for _, r := range rs {
		if err := r.Validate(); err != nil {
			return err
		}
		if seen[r.ID] {
			return fmt.Errorf("duplicate rule id %q", r.ID)
		}
		seen[r.ID] = true
	}
	return nil
}

// SetRules replaces the rules after validation.
func (e *Engine) SetRules(rs []Rule) error {
	if err := ValidateRules(rs); err != nil {
		return err
	}
	e.mu.Lock()
	e.rules = append([]Rule(nil), rs...)
	e.mu.Unlock()
	return nil
}

// Rules returns a copy of the rules.
func (e *Engine) Rules() []Rule {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Rule(nil), e.rules...)
}

// SetSettings replaces the global settings.
func (e *Engine) SetSettings(s Settings) { e.mu.Lock(); e.settings = s; e.mu.Unlock() }

// Settings returns the global settings.
func (e *Engine) Settings() Settings { e.mu.Lock(); defer e.mu.Unlock(); return e.settings }

// Stopped reports the panic latch.
func (e *Engine) Stopped() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.stopped }

// LastError is the last toy send error, if any.
func (e *Engine) LastError() string { e.mu.Lock(); defer e.mu.Unlock(); return e.lastErr }

// Pick returns the highest-priority matching rule.
func (e *Engine) Pick(ev wt.Event) (Rule, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return pick(e.rules, ev)
}

func pick(rs []Rule, ev wt.Event) (Rule, bool) {
	var best Rule
	found := false
	for _, r := range rs {
		if r.Matches(ev) && (!found || r.Priority > best.Priority) {
			best, found = r, true
		}
	}
	return best, found
}

// Handle runs one game event through the rules.
func (e *Engine) Handle(ctx context.Context, ev wt.Event) Outcome {
	e.mu.Lock()
	r, ok := pick(e.rules, ev)
	e.mu.Unlock()
	if !ok {
		return Outcome{Time: e.Now(), Event: ev, Reason: "no rule"}
	}
	return e.run(ctx, r, ev, false)
}

// Test fires a rule with a sample event, ignoring cooldown, busy and enabled flags,
// but keeping the cap, the panic latch and the global switch.
func (e *Engine) Test(ctx context.Context, id string) (Outcome, error) {
	e.mu.Lock()
	var r Rule
	found := false
	for _, x := range e.rules {
		if x.ID == id {
			r, found = x, true
		}
	}
	e.mu.Unlock()
	if !found {
		return Outcome{}, fmt.Errorf("no rule %q", id)
	}
	ev := wt.Event{Type: r.Event, Target: r.Target, Streak: max(r.MinStreak, 1), Value: 1, Text: "test", Time: e.Now()}
	if r.MinValue != nil {
		ev.Value = *r.MinValue
	}
	if r.Action.Scale != nil {
		if r.Action.Scale.By == "streak" {
			ev.Streak = max(ev.Streak, int(r.Action.Scale.To))
		} else {
			ev.Value = r.Action.Scale.To
		}
	}
	return e.run(ctx, r, ev, true), nil
}

func (e *Engine) run(ctx context.Context, r Rule, ev wt.Event, test bool) Outcome {
	e.mu.Lock()
	now := e.Now()
	out := Outcome{Time: now, Event: ev, RuleID: r.ID}
	s := e.settings
	cont := wt.Continuous(ev.Type)
	switch {
	case e.stopped:
		out.Reason = "panic stop is on"
	case !s.Enabled:
		out.Reason = "output disabled"
	case !test && now.Before(e.cooldown[r.ID]):
		out.Reason = "cooldown"
	case !test && now.Before(e.busyUntil) && r.Priority < e.busyPrio:
		out.Reason = "busy with higher priority"
	case !test && cont && now.Sub(e.lastSend) < time.Duration(s.MinIntervalMs)*time.Millisecond:
		out.Reason = "rate limit"
	case !test && !cont && now.Sub(e.lastSend) < 100*time.Millisecond && r.Priority <= e.busyPrio:
		out.Reason = "rate limit"
	}
	if out.Reason != "" {
		e.mu.Unlock()
		return out
	}
	cmd, peak := Build(r, ev, s)
	if r.Action.Type != "stop" && peak <= 0 {
		e.mu.Unlock()
		out.Reason = "strength is 0 after limits"
		return out
	}
	key := cmd.Summary()
	if !test && cont && e.lastCont[r.ID] == key && now.Sub(e.lastSend) < time.Duration(cmd.TimeSec*750)*time.Millisecond {
		e.mu.Unlock()
		out.Reason = "unchanged"
		return out
	}
	// commit the slot before sending so parallel events do not double-fire
	e.lastSend = now
	e.lastCont[r.ID] = key
	if r.CooldownMs > 0 {
		e.cooldown[r.ID] = now.Add(time.Duration(r.CooldownMs) * time.Millisecond)
	}
	if r.Action.Type == "stop" {
		e.busyUntil, e.busyPrio = time.Time{}, 0
	} else {
		e.busyUntil = now.Add(time.Duration(cmd.TimeSec * float64(time.Second)))
		e.busyPrio = r.Priority
	}
	ep := e.epoch
	e.mu.Unlock()

	out.Command, out.Peak, out.Raw = key, peak, &cmd
	e.sendMu.Lock()
	defer e.sendMu.Unlock()
	e.mu.Lock()
	if e.epoch != ep || e.stopped {
		e.mu.Unlock()
		out.Reason = "stopped before send"
		return out
	}
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	e.inflight = cancel
	client := e.client
	e.mu.Unlock()
	err := client.Send(sctx, cmd)
	e.mu.Lock()
	e.inflight = nil
	if err != nil {
		e.lastErr = err.Error()
		out.Reason = err.Error()
	} else {
		e.lastErr = ""
		out.Sent = true
	}
	e.mu.Unlock()
	return out
}

// beginStop starts a new epoch and cancels the command in flight. The caller must then
// hold sendMu while it sends Stop, so no older command can land after it.
func (e *Engine) beginStop() {
	e.epoch++
	if e.inflight != nil {
		e.inflight()
		e.inflight = nil
	}
	e.busyUntil, e.busyPrio = time.Time{}, 0
}

// Panic stops all toys now and latches output off until Arm.
func (e *Engine) Panic(ctx context.Context) error {
	e.mu.Lock()
	e.stopped = true
	e.beginStop()
	toys := toyParam(e.settings.Toys)
	e.mu.Unlock()
	e.sendMu.Lock()
	defer e.sendMu.Unlock()
	c := e.Client()
	stop := lovense.StopCommand()
	// stop every toy, not only the selected ones
	err := c.Send(ctx, stop)
	if err != nil && toys != nil {
		stop.Toy = toys
		err = c.Send(ctx, stop)
	}
	return err
}

// Arm clears the panic latch.
func (e *Engine) Arm() { e.mu.Lock(); e.stopped = false; e.mu.Unlock() }

// StopToys sends Stop without latching (used on exit, battle end, disable).
func (e *Engine) StopToys(ctx context.Context) error {
	e.mu.Lock()
	e.beginStop()
	e.mu.Unlock()
	e.sendMu.Lock()
	defer e.sendMu.Unlock()
	return e.Client().Send(ctx, lovense.StopCommand())
}

// State is a snapshot of the engine for diagnostics.
type State struct {
	Settings     Settings             `json:"settings"`
	Stopped      bool                 `json:"stopped"`
	LastError    string               `json:"lastError,omitempty"`
	Rules        int                  `json:"rules"`
	EnabledRules []string             `json:"enabledRules"`
	BusyUntil    time.Time            `json:"busyUntil,omitempty"`
	BusyPriority int                  `json:"busyPriority,omitempty"`
	LastSend     time.Time            `json:"lastSend,omitempty"`
	Cooldowns    map[string]time.Time `json:"cooldowns,omitempty"` // only the ones still running
}

// Snapshot returns the engine state.
func (e *Engine) Snapshot() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.Now()
	st := State{Settings: e.settings, Stopped: e.stopped, LastError: e.lastErr, Rules: len(e.rules),
		EnabledRules: []string{}, LastSend: e.lastSend, Cooldowns: map[string]time.Time{}}
	if e.busyUntil.After(now) {
		st.BusyUntil, st.BusyPriority = e.busyUntil, e.busyPrio
	}
	for _, r := range e.rules {
		if r.Enabled {
			st.EnabledRules = append(st.EnabledRules, r.ID)
		}
	}
	for id, t := range e.cooldown {
		if t.After(now) {
			st.Cooldowns[id] = t
		}
	}
	return st
}

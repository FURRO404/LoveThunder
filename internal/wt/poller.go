package wt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Status is the WT link state shown in the panel.
type Status struct {
	Connected bool      `json:"connected"`
	InBattle  bool      `json:"inBattle"`
	Army      string    `json:"army"`
	Streak    int       `json:"streak"`
	Error     string    `json:"error,omitempty"`
	LastOK    time.Time `json:"lastOk"`
	HudLines  int       `json:"hudLines"`  // new HUD lines seen
	HudParsed int       `json:"hudParsed"` // of those, lines the parser understood
	HudLang   string    `json:"hudLang"`   // game language the parsed lines matched, "" if none yet
}

// Response is the last answer to one 8111 path, kept for diagnostics.
type Response struct {
	Time   time.Time `json:"time"`
	Status int       `json:"status,omitempty"`
	Error  string    `json:"error,omitempty"`
	Body   string    `json:"body,omitempty"` // first 2 KB
}

// Poller polls 8111 and sends events to Out.
type Poller struct {
	BaseURL  func() string // e.g. http://127.0.0.1:8111
	Interval time.Duration
	Out      func(Event)
	Tracker  *Tracker
	HTTP     *http.Client
	Debugf   func(format string, args ...any) // verbose log, may be nil
	// ResetAfter is how many /map_info.json failures in a row mean the game is gone.
	// One timeout is a hiccup: the battle state is kept until then.
	ResetAfter int

	mu     sync.Mutex
	status Status
	last   map[string]Response
	fails  int
}

// Last returns the last answer per path.
func (p *Poller) Last() map[string]Response {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]Response, len(p.last))
	for k, v := range p.last {
		out[k] = v
	}
	return out
}

func (p *Poller) record(path string, r Response) {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	p.mu.Lock()
	if p.last == nil {
		p.last = map[string]Response{}
	}
	p.last[path] = r
	p.mu.Unlock()
	if p.Debugf != nil {
		if r.Error != "" {
			p.Debugf("8111 %s: %s", path, r.Error)
		} else {
			p.Debugf("8111 %s: HTTP %d, %d bytes", path, r.Status, len(r.Body))
		}
	}
}

// NewPoller makes a poller with sane defaults.
func NewPoller(base func() string, nick func() string, out func(Event)) *Poller {
	return &Poller{
		BaseURL:  base,
		Interval: 500 * time.Millisecond,
		Out:      out,
		Tracker:  NewTracker(nick),
		HTTP:     &http.Client{Timeout: 1500 * time.Millisecond},

		ResetAfter: 5,
	}
}

// Status returns a copy of the current status.
func (p *Poller) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// Run polls until ctx ends. When the game is not running it backs off to 3 s.
func (p *Poller) Run(ctx context.Context) {
	wait := p.Interval
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err := p.Poll(ctx); err != nil {
			wait = 3 * time.Second
		} else {
			wait = p.Interval
		}
	}
}

// Poll does one round of requests.
func (p *Poller) Poll(ctx context.Context) error {
	now := time.Now()
	t := p.Tracker
	var evs []Event

	var mi MapInfo
	if err := p.get(ctx, "/map_info.json", &mi); err != nil {
		p.fail(err)
		return err
	}
	evs = append(evs, t.MapInfo(mi, now)...)

	if t.InBattle() {
		var h HudMsg
		if err := p.get(ctx, fmt.Sprintf("/hudmsg?lastEvt=%d&lastDmg=%d", t.LastEvt, t.LastDmg), &h); err == nil {
			evs = append(evs, t.Hud(h, now)...)
		}
		var ind Indicators
		if err := p.get(ctx, "/indicators", &ind); err == nil {
			evs = append(evs, t.Indicators(ind, now)...)
		}
		if t.Army() == "air" {
			var st State
			if err := p.get(ctx, "/state", &st); err == nil {
				evs = append(evs, t.State(st, now)...)
			}
		}
	}
	var m Mission
	if err := p.get(ctx, "/mission.json", &m); err == nil {
		evs = append(evs, t.Mission(m, now)...)
	}
	evs = append(evs, t.Tick(now)...)
	if err := ctx.Err(); err != nil {
		return err // shutting down: do not act on this round
	}

	p.mu.Lock()
	p.fails = 0
	seen, parsed := t.HudCounts()
	p.status = Status{Connected: true, InBattle: t.InBattle(), Army: t.Army(), Streak: t.Streak(), LastOK: now,
		HudLines: seen, HudParsed: parsed, HudLang: t.HudLanguage()}
	p.mu.Unlock()
	for _, e := range evs {
		if p.Out != nil {
			p.Out(e)
		}
	}
	return nil
}

func (p *Poller) fail(err error) {
	limit := max(p.ResetAfter, 1)
	p.mu.Lock()
	p.fails++
	gone := p.fails == limit
	if p.fails >= limit || !p.status.Connected {
		p.status = Status{Connected: false, Error: err.Error(), LastOK: p.status.LastOK,
			HudLines: p.status.HudLines, HudParsed: p.status.HudParsed, HudLang: p.status.HudLang}
	} else {
		p.status.Error = err.Error() // a hiccup: keep the battle state
	}
	p.mu.Unlock()
	if gone {
		p.Tracker.Reset() // game closed or restarted: start clean on reconnect
	}
}

func (p *Poller) get(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.BaseURL()+path, nil)
	if err != nil {
		return err
	}
	resp, err := p.HTTP.Do(req)
	if err != nil {
		p.record(path, Response{Time: time.Now(), Error: err.Error()})
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	rec := Response{Time: time.Now(), Status: resp.StatusCode, Body: string(b[:min(len(b), 2048)])}
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	if err == nil {
		err = json.Unmarshal(b, v)
	}
	if err != nil {
		rec.Error = err.Error()
	}
	p.record(path, rec)
	return err
}

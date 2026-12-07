package wt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
}

// Poller polls 8111 and sends events to Out.
type Poller struct {
	BaseURL  func() string // e.g. http://127.0.0.1:8111
	Interval time.Duration
	Out      func(Event)
	Tracker  *Tracker
	HTTP     *http.Client

	mu     sync.Mutex
	status Status
}

// NewPoller makes a poller with sane defaults.
func NewPoller(base func() string, nick func() string, out func(Event)) *Poller {
	return &Poller{
		BaseURL:  base,
		Interval: 500 * time.Millisecond,
		Out:      out,
		Tracker:  NewTracker(nick),
		HTTP:     &http.Client{Timeout: 1500 * time.Millisecond},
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

	p.mu.Lock()
	p.status = Status{Connected: true, InBattle: t.InBattle(), Army: t.Army(), Streak: t.Streak(), LastOK: now}
	p.mu.Unlock()
	for _, e := range evs {
		if p.Out != nil {
			p.Out(e)
		}
	}
	return nil
}

func (p *Poller) fail(err error) {
	p.mu.Lock()
	was := p.status.Connected
	p.status = Status{Connected: false, Error: err.Error(), LastOK: p.status.LastOK}
	p.mu.Unlock()
	if was {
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
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

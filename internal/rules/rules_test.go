package rules

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"lovethunder/internal/lovense"
	"lovethunder/internal/wt"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func newEngine(rs []Rule, s Settings) (*Engine, *lovense.Mock, *clock) {
	m := &lovense.Mock{}
	e := NewEngine(m, rs, s)
	c := &clock{t: time.Unix(1000, 0)}
	e.Now = c.now
	return e, m, c
}

func open() Settings { s := DefaultSettings(); s.Intensity, s.Cap = 1, 1; return s }

func TestDefaultsValid(t *testing.T) {
	e, _, _ := newEngine(nil, DefaultSettings())
	if err := e.SetRules(Defaults()); err != nil {
		t.Fatal(err)
	}
	// every event type should have at least one default rule
	have := map[string]bool{}
	for _, r := range Defaults() {
		have[r.Event] = true
	}
	for _, ev := range wt.AllEventTypes {
		if !have[ev] {
			t.Errorf("no default rule for %s", ev)
		}
	}
}

func TestValidateRejects(t *testing.T) {
	bad := []Rule{
		{ID: "", Event: "kill", Action: Action{Type: "stop"}},
		{ID: "a", Event: "nope", Action: Action{Type: "stop"}},
		{ID: "a", Event: "kill", Action: Action{Type: "function", Function: "Explode", DurationSec: 1}},
		{ID: "a", Event: "kill", Action: Action{Type: "pattern", DurationSec: 1}},
		{ID: "a", Event: "kill", Action: Action{Type: "preset", Preset: "x", DurationSec: 1}},
		{ID: "a", Event: "kill", Action: Action{Type: "function", Function: "Vibrate"}},
	}
	for i, r := range bad {
		if r.Validate() == nil {
			t.Errorf("case %d should fail", i)
		}
	}
	e, _, _ := newEngine(nil, open())
	dup := []Rule{Defaults()[0], Defaults()[0]}
	if e.SetRules(dup) == nil {
		t.Error("duplicate ids should fail")
	}
}

func TestPickByTargetStreakPriority(t *testing.T) {
	rs := Defaults()
	cases := []struct {
		ev   wt.Event
		want string
	}{
		{wt.Event{Type: "kill", Target: "ground", Streak: 1}, "kill-ground"},
		{wt.Event{Type: "kill", Target: "air", Streak: 2}, "kill-air"},
		{wt.Event{Type: "kill", Target: "air", Streak: 3}, "kill-streak"},
		{wt.Event{Type: "death"}, "death"},
		{wt.Event{Type: "gload", Value: 6}, "gload"},
	}
	for _, c := range cases {
		r, ok := pick(rs, c.ev)
		if !ok || r.ID != c.want {
			t.Errorf("%+v -> %s, want %s", c.ev, r.ID, c.want)
		}
	}
	if _, ok := pick(rs, wt.Event{Type: "gload", Value: 1.5}); ok {
		t.Error("1.5 G should not match")
	}
	if _, ok := pick(rs, wt.Event{Type: "idle"}); ok {
		t.Error("idle is disabled by default")
	}
}

func TestBuildFunctionAndCap(t *testing.T) {
	r := Rule{ID: "x", Event: "death", Action: Action{Type: "function", Function: "Vibrate", Strength: 1, DurationSec: 30}}
	s := DefaultSettings() // intensity 0.7, cap 0.6, max 12 s
	c, peak := Build(r, wt.Event{}, s)
	if c.Command != "Function" || c.Action != "Vibrate:12" || c.TimeSec != 12 || c.APIVer != 1 {
		t.Fatalf("%+v", c)
	}
	if peak != 0.6 {
		t.Fatalf("peak %v", peak)
	}
	r.Action.Function = "Pump"
	c, _ = Build(r, wt.Event{}, open())
	if c.Action != "Pump:3" {
		t.Fatalf("pump range: %s", c.Action)
	}
	r.Action.DurationSec = 0.2
	c, _ = Build(r, wt.Event{}, open())
	if c.TimeSec != 1 {
		t.Fatalf("timeSec must never be below 1 (0 = forever): %v", c.TimeSec)
	}
}

func TestBuildPatternScaleAndToys(t *testing.T) {
	r := Rule{ID: "x", Event: "damaged", Action: Action{Type: "pattern", Steps: []float64{1, 0.5, 0}, StepMs: 50, DurationSec: 2,
		Scale: &Scale{By: "value", From: 0, To: 1, Min: 0.5, Max: 1}}}
	s := open()
	s.Toys = []string{"a"}
	c, peak := Build(r, wt.Event{Value: 0}, s)
	if c.Command != "Pattern" || c.APIVer != 2 || c.Rule != "V:1;F:v;S:110#" || c.Strength != "10;5;0" || peak != 0.5 || c.Toy != "a" {
		t.Fatalf("%+v peak %v", c, peak)
	}
	s.Toys = []string{"a", "b"}
	c, _ = Build(r, wt.Event{Value: 1}, s)
	if c.Strength != "20;10;0" {
		t.Fatalf("scaled %s", c.Strength)
	}
	if ids, ok := c.Toy.([]string); !ok || len(ids) != 2 {
		t.Fatalf("toy %v", c.Toy)
	}
	streak := Rule{ID: "k", Event: "kill", Action: Action{Type: "function", Function: "Vibrate", Strength: 0.5, DurationSec: 1,
		Scale: &Scale{By: "streak", From: 1, To: 5, Min: 1, Max: 2}}}
	c1, _ := Build(streak, wt.Event{Streak: 1}, open())
	c5, _ := Build(streak, wt.Event{Streak: 5}, open())
	c9, _ := Build(streak, wt.Event{Streak: 9}, open())
	if c1.Action != "Vibrate:10" || c5.Action != "Vibrate:20" || c9.Action != "Vibrate:20" {
		t.Fatalf("streak escalation %s %s %s", c1.Action, c5.Action, c9.Action)
	}
}

func TestPresetNeedsOptIn(t *testing.T) {
	r := Rule{ID: "p", Event: "win", Action: Action{Type: "preset", Preset: "fireworks", DurationSec: 3}}
	if _, peak := Build(r, wt.Event{}, open()); peak != 0 {
		t.Fatal("preset must be blocked unless allowed")
	}
	s := open()
	s.AllowPresets = true
	if c, _ := Build(r, wt.Event{}, s); c.Command != "Preset" || c.Name != "fireworks" {
		t.Fatalf("%+v", c)
	}
}

func TestEngineCooldownPriorityAndPanic(t *testing.T) {
	e, m, clk := newEngine(Defaults(), open())
	ctx := context.Background()

	o := e.Handle(ctx, wt.Event{Type: "damaged", Value: 0.5})
	if !o.Sent || o.RuleID != "damaged" {
		t.Fatalf("%+v", o)
	}
	clk.add(500 * time.Millisecond)
	if o := e.Handle(ctx, wt.Event{Type: "damaged", Value: 0.5}); o.Sent || o.Reason != "cooldown" {
		t.Fatalf("want cooldown, got %+v", o)
	}
	// death (90) overrides, then a hit (30) is blocked while the death burst runs
	if o := e.Handle(ctx, wt.Event{Type: "death"}); !o.Sent {
		t.Fatalf("%+v", o)
	}
	clk.add(time.Second)
	if o := e.Handle(ctx, wt.Event{Type: "hit_enemy", Value: 0.6}); o.Sent || o.Reason != "busy with higher priority" {
		t.Fatalf("%+v", o)
	}
	clk.add(4 * time.Second)
	if o := e.Handle(ctx, wt.Event{Type: "hit_enemy", Value: 0.6}); !o.Sent {
		t.Fatalf("after burst: %+v", o)
	}

	if err := e.Panic(ctx); err != nil {
		t.Fatal(err)
	}
	if last, _ := m.Last(); last.Action != "Stop" || last.TimeSec != 0 {
		t.Fatalf("panic must send Stop: %+v", last)
	}
	clk.add(10 * time.Second)
	if o := e.Handle(ctx, wt.Event{Type: "death"}); o.Sent {
		t.Fatal("nothing may be sent while panic is latched")
	}
	if _, err := e.Test(ctx, "death"); err != nil {
		t.Fatal(err)
	}
	if last, _ := m.Last(); last.Action != "Stop" {
		t.Fatal("test-fire must also respect panic")
	}
	e.Arm()
	if o := e.Handle(ctx, wt.Event{Type: "death"}); !o.Sent {
		t.Fatalf("after arm: %+v", o)
	}
}

func TestEngineContinuousRateAndDedupe(t *testing.T) {
	e, m, clk := newEngine(Defaults(), open())
	ctx := context.Background()
	if o := e.Handle(ctx, wt.Event{Type: "gload", Value: 6}); !o.Sent {
		t.Fatalf("%+v", o)
	}
	clk.add(500 * time.Millisecond)
	if o := e.Handle(ctx, wt.Event{Type: "gload", Value: 8}); o.Reason != "busy with higher priority" && o.Reason != "rate limit" {
		// same priority while busy is allowed, so rate limit must catch it
		if o.Sent {
			t.Fatalf("sent within min interval: %+v", o)
		}
	}
	clk.add(600 * time.Millisecond)
	if o := e.Handle(ctx, wt.Event{Type: "gload", Value: 6}); o.Sent || o.Reason != "unchanged" {
		t.Fatalf("same strength soon after should dedupe: %+v", o)
	}
	clk.add(500 * time.Millisecond)
	if o := e.Handle(ctx, wt.Event{Type: "gload", Value: 6}); !o.Sent {
		t.Fatalf("refresh before it expires: %+v", o)
	}
	n := len(m.Sent)
	e.SetSettings(Settings{Enabled: false, Intensity: 1, Cap: 1})
	clk.add(5 * time.Second)
	e.Handle(ctx, wt.Event{Type: "death"})
	if len(m.Sent) != n {
		t.Fatal("disabled output must not send")
	}
}

type failClient struct{ lovense.Mock }

func (f *failClient) Send(context.Context, lovense.Command) error {
	return &lovense.APIError{Code: 402}
}

func TestEngineSendErrorReported(t *testing.T) {
	e := NewEngine(&failClient{}, Defaults(), open())
	o := e.Handle(context.Background(), wt.Event{Type: "death"})
	var ae *lovense.APIError
	if o.Sent || !strings.Contains(o.Reason, "402") || e.LastError() == "" || errors.As(nil, &ae) {
		t.Fatalf("%+v", o)
	}
}

func TestTestFireUsesScaleTop(t *testing.T) {
	e, m, _ := newEngine(Defaults(), open())
	o, err := e.Test(context.Background(), "gload")
	if err != nil || !o.Sent {
		t.Fatalf("%v %+v", err, o)
	}
	if last, _ := m.Last(); last.Action != "Vibrate:16" {
		t.Fatalf("gload test at 9G should be 0.8 -> 16, got %s", last.Action)
	}
	if _, err := e.Test(context.Background(), "nope"); err == nil {
		t.Fatal("unknown rule")
	}
}

// gate blocks the first non-Stop command until released and records the order of sends.
type gate struct {
	mu      sync.Mutex
	sent    []string
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *gate) GetToys(context.Context) ([]lovense.Toy, error) { return nil, nil }
func (g *gate) Send(ctx context.Context, c lovense.Command) error {
	if c.Action != "Stop" {
		blocked := false
		g.once.Do(func() { blocked = true })
		if blocked {
			close(g.entered)
			<-g.release // ignores ctx: a slow link that answers late
		}
	}
	g.mu.Lock()
	g.sent = append(g.sent, c.Action)
	g.mu.Unlock()
	return nil
}

func TestNoCommandLandsAfterStop(t *testing.T) {
	for _, stop := range []string{"panic", "stoptoys"} {
		t.Run(stop, func(t *testing.T) {
			g := &gate{entered: make(chan struct{}), release: make(chan struct{})}
			r := Rule{ID: "k", Enabled: true, Event: "kill", Priority: 1,
				Action: Action{Type: "function", Function: "Vibrate", Strength: 1, DurationSec: 2}}
			e := NewEngine(g, []Rule{r}, open())
			var wg sync.WaitGroup
			wg.Add(2)
			go func() { defer wg.Done(); e.Test(context.Background(), "k") }()
			<-g.entered
			go func() { defer wg.Done(); e.Test(context.Background(), "k") }() // queued behind the first
			time.Sleep(20 * time.Millisecond)
			done := make(chan struct{})
			go func() {
				if stop == "panic" {
					e.Panic(context.Background())
				} else {
					e.StopToys(context.Background())
				}
				close(done)
			}()
			time.Sleep(20 * time.Millisecond)
			close(g.release)
			<-done
			wg.Wait()
			g.mu.Lock()
			defer g.mu.Unlock()
			if n := len(g.sent); n == 0 || g.sent[n-1] != "Stop" {
				t.Fatalf("sends %v: last one must be Stop", g.sent)
			}
		})
	}
}

func TestStopCancelsInFlightSend(t *testing.T) {
	c := &ctxClient{entered: make(chan struct{})}
	r := Rule{ID: "k", Enabled: true, Event: "kill", Priority: 1,
		Action: Action{Type: "function", Function: "Vibrate", Strength: 1, DurationSec: 2}}
	e := NewEngine(c, []Rule{r}, open())
	res := make(chan Outcome, 1)
	go func() { o, _ := e.Test(context.Background(), "k"); res <- o }()
	<-c.entered
	if err := e.Panic(context.Background()); err != nil {
		t.Fatal(err)
	}
	if o := <-res; o.Sent {
		t.Fatalf("in-flight command should be cancelled: %+v", o)
	}
}

type ctxClient struct{ entered chan struct{} }

func (c *ctxClient) GetToys(context.Context) ([]lovense.Toy, error) { return nil, nil }
func (c *ctxClient) Send(ctx context.Context, cmd lovense.Command) error {
	if cmd.Action == "Stop" {
		return nil
	}
	close(c.entered)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Second):
		return nil
	}
}

func TestBuildNeverUnlimited(t *testing.T) {
	r := Rule{ID: "k", Event: "kill", Action: Action{Type: "function", Function: "Vibrate", Strength: 1, DurationSec: 1e6}}
	s := open()
	s.MaxDurationSec = 0
	if c, _ := Build(r, wt.Event{Type: "kill"}, s); c.TimeSec > MaxDurationLimit {
		t.Fatalf("timeSec %v with maxDurationSec 0", c.TimeSec)
	}
}

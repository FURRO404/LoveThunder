// Package rules maps game events to toy commands.
package rules

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"lovethunder/internal/lovense"
	"lovethunder/internal/wt"
)

// Rule maps one event type to one action.
type Rule struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Enabled    bool     `json:"enabled"`
	Event      string   `json:"event"`
	Target     string   `json:"target,omitempty"`    // "", "air", "ground", "tank"... must equal event target
	MinStreak  int      `json:"minStreak,omitempty"` // kill streak at least this
	MinValue   *float64 `json:"minValue,omitempty"`  // event value at least this
	MaxValue   *float64 `json:"maxValue,omitempty"`  // event value at most this
	CooldownMs int      `json:"cooldownMs,omitempty"`
	Priority   int      `json:"priority"` // higher wins; a running higher one blocks lower ones
	Action     Action   `json:"action"`
}

// Action is what the toy does. Strengths are 0..1 of the toy range.
type Action struct {
	Type        string    `json:"type"`               // function | pattern | preset | stop
	Function    string    `json:"function,omitempty"` // Vibrate, Rotate, Pump, Thrusting, Suction, Depth, Oscillate, Fingering, All
	Strength    float64   `json:"strength,omitempty"` // function strength, and multiplier for pattern steps
	Steps       []float64 `json:"steps,omitempty"`    // pattern steps 0..1
	StepMs      int       `json:"stepMs,omitempty"`   // pattern step length, > 100
	DurationSec float64   `json:"durationSec"`
	LoopOnSec   float64   `json:"loopOnSec,omitempty"`
	LoopOffSec  float64   `json:"loopOffSec,omitempty"`
	Preset      string    `json:"preset,omitempty"` // pulse | wave | fireworks | earthquake
	Scale       *Scale    `json:"scale,omitempty"`
}

// Scale multiplies strength by a factor read from the event.
// k = clamp((x-From)/(To-From)); factor = Min + k*(Max-Min).
type Scale struct {
	By   string  `json:"by"` // value | streak
	From float64 `json:"from"`
	To   float64 `json:"to"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
}

// Settings are the global safety knobs.
type Settings struct {
	Enabled        bool     `json:"enabled"`
	Intensity      float64  `json:"intensity"`      // master multiplier 0..1
	Cap            float64  `json:"cap"`            // hard max strength 0..1
	MaxDurationSec float64  `json:"maxDurationSec"` // no command runs longer
	MinIntervalMs  int      `json:"minIntervalMs"`  // rate limit for continuous rules
	AllowPresets   bool     `json:"allowPresets"`   // presets ignore the cap, so off by default
	Toys           []string `json:"toys"`           // empty = all toys
}

// DefaultSettings are low and safe.
func DefaultSettings() Settings {
	return Settings{Enabled: true, Intensity: 0.7, Cap: 0.6, MaxDurationSec: 12, MinIntervalMs: 1000}
}

// MaxDurationLimit is the longest any one command may run, whatever the settings say.
const MaxDurationLimit = 60.0

// Validate checks the settings and returns a readable error.
func (s Settings) Validate() error {
	ok01 := func(x float64) bool { return x >= 0 && x <= 1 } // false for NaN
	if !ok01(s.Cap) || !ok01(s.Intensity) {
		return fmt.Errorf("cap and intensity must be 0..1")
	}
	if !(s.MaxDurationSec >= 1 && s.MaxDurationSec <= MaxDurationLimit) {
		return fmt.Errorf("max duration must be 1..%g s", MaxDurationLimit)
	}
	if s.MinIntervalMs < 0 || s.MinIntervalMs > 60000 {
		return fmt.Errorf("min interval must be 0..60000 ms")
	}
	return nil
}

// Clamp pulls out-of-range settings back into range. A missing or bad max duration
// becomes the default, never unlimited.
func (s Settings) Clamp() Settings {
	d := DefaultSettings()
	fix01 := func(x, def float64) float64 {
		if math.IsNaN(x) {
			return def
		}
		return clamp01(x)
	}
	s.Cap = fix01(s.Cap, d.Cap)
	s.Intensity = fix01(s.Intensity, d.Intensity)
	switch {
	case math.IsNaN(s.MaxDurationSec) || s.MaxDurationSec <= 0:
		s.MaxDurationSec = d.MaxDurationSec
	case s.MaxDurationSec < 1:
		s.MaxDurationSec = 1
	case s.MaxDurationSec > MaxDurationLimit:
		s.MaxDurationSec = MaxDurationLimit
	}
	s.MinIntervalMs = min(max(s.MinIntervalMs, 0), 60000)
	return s
}

// Validate checks a rule and returns a readable error.
func (r Rule) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return fmt.Errorf("rule needs an id")
	}
	known := false
	for _, t := range wt.AllEventTypes {
		known = known || t == r.Event
	}
	if !known {
		return fmt.Errorf("rule %s: unknown event %q", r.ID, r.Event)
	}
	a := r.Action
	switch a.Type {
	case "function":
		if _, ok := lovense.FunctionMax[a.Function]; !ok {
			return fmt.Errorf("rule %s: unknown function %q", r.ID, a.Function)
		}
	case "pattern":
		if len(a.Steps) == 0 || len(a.Steps) > 50 {
			return fmt.Errorf("rule %s: pattern needs 1 to 50 steps", r.ID)
		}
		if a.Function != "" {
			if _, ok := lovense.PatternLetter[a.Function]; !ok {
				return fmt.Errorf("rule %s: unknown function %q", r.ID, a.Function)
			}
		}
	case "preset":
		ok := false
		for _, p := range lovense.Presets {
			ok = ok || p == a.Preset
		}
		if !ok {
			return fmt.Errorf("rule %s: unknown preset %q", r.ID, a.Preset)
		}
	case "stop":
	default:
		return fmt.Errorf("rule %s: unknown action type %q", r.ID, a.Type)
	}
	if a.Type != "stop" && a.DurationSec <= 0 {
		return fmt.Errorf("rule %s: duration must be > 0", r.ID)
	}
	return nil
}

// Matches reports whether the rule applies to the event.
func (r Rule) Matches(e wt.Event) bool {
	if !r.Enabled || r.Event != e.Type {
		return false
	}
	if r.Target != "" && !strings.EqualFold(r.Target, e.Target) {
		return false
	}
	if r.MinStreak > 0 && e.Streak < r.MinStreak {
		return false
	}
	if r.MinValue != nil && e.Value < *r.MinValue {
		return false
	}
	if r.MaxValue != nil && e.Value > *r.MaxValue {
		return false
	}
	return true
}

func clamp01(x float64) float64 { return math.Max(0, math.Min(1, x)) }

// factor returns the scale multiplier for an event.
func (s *Scale) factor(e wt.Event) float64 {
	if s == nil {
		return 1
	}
	x := e.Value
	if s.By == "streak" {
		x = float64(e.Streak)
	}
	k := 1.0
	if s.To != s.From {
		k = clamp01((x - s.From) / (s.To - s.From))
	}
	return s.Min + k*(s.Max-s.Min)
}

// Build turns a rule plus an event into a Lovense command, with all limits applied.
// The second value is the peak strength 0..1 after limits (0 means nothing to send).
func Build(r Rule, e wt.Event, s Settings) (lovense.Command, float64) {
	a := r.Action
	f := a.Scale.factor(e)
	limit := func(x float64) float64 { return math.Min(clamp01(x*f*clamp01(s.Intensity)), clamp01(s.Cap)) }
	dur := a.DurationSec
	maxDur := s.MaxDurationSec
	if !(maxDur > 0 && maxDur <= MaxDurationLimit) {
		maxDur = MaxDurationLimit // never unlimited
	}
	if !(dur <= maxDur) { // also catches NaN
		dur = maxDur
	}
	if dur < 1 {
		dur = 1 // the API wants timeSec >= 1; 0 would mean forever
	}
	dur = math.Round(dur*10) / 10
	c := lovense.Command{TimeSec: dur, APIVer: 1, Toy: toyParam(s.Toys)}

	switch a.Type {
	case "stop":
		c = lovense.StopCommand()
		c.Toy = toyParam(s.Toys)
		return c, 0
	case "function":
		fn := a.Function
		st := limit(a.Strength)
		n := int(math.Round(st * float64(lovense.FunctionMax[fn])))
		if n <= 0 {
			return c, 0
		}
		c.Command = "Function"
		c.Action = fn + ":" + strconv.Itoa(n)
		if a.LoopOnSec > 1 && a.LoopOffSec > 1 {
			c.LoopRunningSec, c.LoopPauseSec = a.LoopOnSec, a.LoopOffSec
		}
		return c, st
	case "pattern":
		ms := a.StepMs
		if ms < 110 {
			ms = 110
		}
		base := a.Strength
		if base == 0 {
			base = 1
		}
		parts := make([]string, 0, len(a.Steps))
		peak := 0.0
		for i, v := range a.Steps {
			if i >= 50 {
				break
			}
			st := limit(v * base)
			peak = math.Max(peak, st)
			parts = append(parts, strconv.Itoa(int(math.Round(st*20))))
		}
		if peak <= 0 {
			return c, 0
		}
		letter := lovense.PatternLetter[a.Function]
		if a.Function == "" {
			letter = "v"
		}
		c.Command = "Pattern"
		c.Rule = fmt.Sprintf("V:1;F:%s;S:%d#", letter, ms)
		c.Strength = strings.Join(parts, ";")
		c.APIVer = 2
		return c, peak
	case "preset":
		if !s.AllowPresets {
			return c, 0
		}
		c.Command = "Preset"
		c.Name = a.Preset
		return c, clamp01(s.Cap)
	}
	return c, 0
}

func toyParam(ids []string) any {
	var clean []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			clean = append(clean, id)
		}
	}
	switch len(clean) {
	case 0:
		return nil
	case 1:
		return clean[0]
	}
	return clean
}

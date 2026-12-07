package rules

import "math"

func f(x float64) *float64 { return &x }

func wave(n int) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n))
	}
	return s
}

func ramp(from, to float64, n int) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = from + (to-from)*float64(i)/float64(n-1)
	}
	return s
}

// Defaults is the starting rule set. Strengths are 0..1 and then go through
// the global intensity and cap, so the real output is lower.
func Defaults() []Rule {
	return []Rule{
		{ID: "kill-ground", Name: "Ground kill: heavy thump, grows with streak", Enabled: true, Event: "kill", Target: "ground", Priority: 50,
			Action: Action{Type: "pattern", Steps: []float64{1, 1, 0.4, 0, 0.8, 0.2}, StepMs: 180, DurationSec: 2, Strength: 0.7,
				Scale: &Scale{By: "streak", From: 1, To: 5, Min: 1, Max: 1.5}}},
		{ID: "kill-air", Name: "Air kill: double snap, grows with streak", Enabled: true, Event: "kill", Target: "air", Priority: 50,
			Action: Action{Type: "pattern", Steps: []float64{1, 0, 1, 0, 0.3, 0}, StepMs: 130, DurationSec: 2, Strength: 0.7,
				Scale: &Scale{By: "streak", From: 1, To: 5, Min: 1, Max: 1.5}}},
		{ID: "kill-streak", Name: "Streak 3+: escalating wave", Enabled: true, Event: "kill", MinStreak: 3, Priority: 55,
			Action: Action{Type: "pattern", Steps: ramp(0.4, 1, 12), StepMs: 200, DurationSec: 4, Strength: 0.8,
				Scale: &Scale{By: "streak", From: 3, To: 8, Min: 1, Max: 1.4}}},
		{ID: "assist", Name: "Assist: gentle pulse", Enabled: true, Event: "assist", Priority: 30,
			Action: Action{Type: "function", Function: "Vibrate", Strength: 0.3, DurationSec: 1}},
		{ID: "hit-enemy", Name: "Hit an enemy (fire/crit): tick", Enabled: true, Event: "hit_enemy", Priority: 30, CooldownMs: 1500,
			Action: Action{Type: "function", Function: "Vibrate", Strength: 0.35, DurationSec: 1,
				Scale: &Scale{By: "value", From: 0.5, To: 0.9, Min: 0.8, Max: 1.2}}},
		{ID: "damaged", Name: "Damage taken: jolt scaled by severity", Enabled: true, Event: "damaged", Priority: 40, CooldownMs: 1000,
			Action: Action{Type: "pattern", Steps: []float64{1, 0.3, 0.8, 0.2, 0.5, 0}, StepMs: 150, DurationSec: 2, Strength: 0.7,
				Scale: &Scale{By: "value", From: 0, To: 1, Min: 0.4, Max: 1.2}}},
		{ID: "on-fire", Name: "On fire: rising buzz", Enabled: true, Event: "on_fire", Priority: 45, CooldownMs: 8000,
			Action: Action{Type: "pattern", Steps: ramp(0.1, 0.9, 40), StepMs: 200, DurationSec: 8, Strength: 0.8}},
		{ID: "crew-lost", Name: "Crew knocked out: stutter", Enabled: true, Event: "crew_lost", Priority: 45, CooldownMs: 500,
			Action: Action{Type: "pattern", Steps: []float64{1, 0, 1, 0, 1, 0, 1, 0}, StepMs: 120, DurationSec: 2, Strength: 0.6,
				Scale: &Scale{By: "value", From: 1, To: 3, Min: 1, Max: 1.4}}},
		{ID: "death", Name: "Own death: long hard burst, then stop", Enabled: true, Event: "death", Priority: 90,
			Action: Action{Type: "function", Function: "Vibrate", Strength: 1, DurationSec: 4}},
		{ID: "left-vehicle", Name: "Bail out / eject: whoosh and drop", Enabled: true, Event: "left_vehicle", Priority: 60,
			Action: Action{Type: "pattern", Steps: []float64{0.2, 0.4, 0.6, 0.8, 1, 0, 0, 0}, StepMs: 200, DurationSec: 2, Strength: 0.7}},
		{ID: "win", Name: "Victory: long wave", Enabled: true, Event: "win", Priority: 80,
			Action: Action{Type: "pattern", Steps: wave(20), StepMs: 250, DurationSec: 10, Strength: 0.9}},
		{ID: "loss", Name: "Defeat: fade out", Enabled: true, Event: "loss", Priority: 80,
			Action: Action{Type: "pattern", Steps: ramp(0.7, 0, 12), StepMs: 400, DurationSec: 5, Strength: 0.8}},
		{ID: "battle-start", Name: "Battle start: double tap", Enabled: true, Event: "battle_start", Priority: 20,
			Action: Action{Type: "pattern", Steps: []float64{0.5, 0, 0.5, 0}, StepMs: 150, DurationSec: 1}},
		{ID: "achievement", Name: "Achievement: sparkle", Enabled: true, Event: "achievement", Priority: 35, CooldownMs: 3000,
			Action: Action{Type: "pattern", Steps: []float64{0.3, 0.8, 0.2, 0.9, 0.4, 1, 0}, StepMs: 140, DurationSec: 2, Strength: 0.6}},
		{ID: "gload", Name: "High G: vibration follows G (3G to 9G)", Enabled: true, Event: "gload", MinValue: f(3), Priority: 10,
			Action: Action{Type: "function", Function: "Vibrate", Strength: 1, DurationSec: 2,
				Scale: &Scale{By: "value", From: 3, To: 9, Min: 0.1, Max: 0.8}}},
		{ID: "stall", Name: "Near stall: flutter", Enabled: false, Event: "stall", Priority: 12, CooldownMs: 2000,
			Action: Action{Type: "pattern", Steps: []float64{0.3, 0, 0.3, 0, 0.3, 0}, StepMs: 110, DurationSec: 2}},
		{ID: "low-fuel", Name: "Low fuel: three slow pulses", Enabled: true, Event: "low_fuel", Priority: 25,
			Action: Action{Type: "pattern", Steps: []float64{0.4, 0.4, 0, 0, 0.4, 0.4, 0, 0, 0.4, 0.4, 0, 0}, StepMs: 250, DurationSec: 3}},
		{ID: "idle", Name: "Idle in battle: faint heartbeat", Enabled: false, Event: "idle", Priority: 5,
			Action: Action{Type: "pattern", Steps: []float64{0.15, 0.3, 0, 0.15, 0.3, 0, 0, 0, 0, 0}, StepMs: 120, DurationSec: 3}},
		{ID: "tank-speed", Name: "Tank speed rumble (20 to 70 km/h)", Enabled: false, Event: "speed", Target: "tank", MinValue: f(20), Priority: 8,
			Action: Action{Type: "function", Function: "Vibrate", Strength: 1, DurationSec: 2,
				Scale: &Scale{By: "value", From: 20, To: 70, Min: 0.05, Max: 0.3}}},
	}
}

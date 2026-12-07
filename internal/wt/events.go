// Package wt reads the War Thunder localhost:8111 telemetry and turns it into events.
package wt

import "time"

// Event types produced by the tracker.
const (
	EvKill        = "kill"         // you destroyed or shot down someone. Target: air|ground. Streak set.
	EvAssist      = "assist"       // assist line naming you (best effort)
	EvHitEnemy    = "hit_enemy"    // you set afire / crit / severely damaged an enemy. Value = severity 0..1
	EvDamaged     = "damaged"      // you were hit. Value = severity 0..1
	EvOnFire      = "on_fire"      // your vehicle was set afire
	EvCrewLost    = "crew_lost"    // tank crew count dropped. Value = members lost
	EvDeath       = "death"        // you were destroyed, shot down, crashed or wrecked
	EvLeftVehicle = "left_vehicle" // vehicle went away without a death line (bail out / eject / J-out)
	EvAchievement = "achievement"  // "<you> has achieved ..."
	EvBattleStart = "battle_start" // a map got loaded
	EvWin         = "win"          // mission status -> success
	EvLoss        = "loss"         // mission status -> fail
	EvGLoad       = "gload"        // aircraft G (Ny). Value = |G|. Continuous.
	EvStall       = "stall"        // aircraft AoA high at low speed. Value = AoA deg. Continuous.
	EvLowFuel     = "low_fuel"     // fuel under 10 %. Value = fraction
	EvIdle        = "idle"         // in battle, nothing happening. Periodic.
	EvSpeed       = "speed"        // vehicle speed km/h. Continuous.
)

// AllEventTypes lists every event type, for the panel.
var AllEventTypes = []string{
	EvKill, EvAssist, EvHitEnemy, EvDamaged, EvOnFire, EvCrewLost, EvDeath,
	EvLeftVehicle, EvAchievement, EvBattleStart, EvWin, EvLoss, EvGLoad,
	EvStall, EvLowFuel, EvIdle, EvSpeed,
}

// Continuous reports whether an event type fires on every poll (not logged each time).
func Continuous(t string) bool {
	return t == EvGLoad || t == EvStall || t == EvSpeed || t == EvIdle
}

// Event is one game happening.
type Event struct {
	Type   string    `json:"type"`
	Value  float64   `json:"value,omitempty"`
	Target string    `json:"target,omitempty"` // air|ground for kills, own army for others
	Streak int       `json:"streak,omitempty"`
	Text   string    `json:"text,omitempty"`
	Time   time.Time `json:"time"`
}

package wt

import (
	"math"
	"strings"
	"time"
)

// Tracker turns successive 8111 snapshots into events. It holds no I/O so it is easy to test.
type Tracker struct {
	Nick       func() string
	Lang       func() string // kill feed language, "" = detect from all languages
	IdleAfter  time.Duration // in battle with no event for this long -> EvIdle, repeating
	LeaveGrace time.Duration // wait this long for a death line before calling it left_vehicle

	LastEvt, LastDmg int64
	baselined        bool
	hudLines         int // new HUD lines seen since the start
	hudParsed        int // of those, lines the parser understood
	parser           HudParser

	inBattle    bool
	generation  int64
	streak      int
	army        string
	vehValid    bool
	crew        float64
	missionStat string
	leftAt      time.Time // vehicle went invalid at
	lastDeath   time.Time
	lastAct     time.Time
	lastIdle    time.Time
	lowFuel     bool
	dead        bool // died in this vehicle: its disappearance is not a left_vehicle
	exited      bool // a "left the vehicle" line already gave the left_vehicle event
	ended       bool // the mission has a result: the vehicle goes away with the battle
}

// NewTracker returns a tracker with default timings.
func NewTracker(nick func() string) *Tracker {
	return &Tracker{Nick: nick, IdleAfter: 20 * time.Second, LeaveGrace: 2500 * time.Millisecond}
}

// InBattle reports whether a map is loaded.
func (t *Tracker) InBattle() bool { return t.inBattle }

// Army returns the last seen own vehicle class.
func (t *Tracker) Army() string { return t.army }

// Streak returns kills since the last death.
func (t *Tracker) Streak() int { return t.streak }

// Reset forgets everything (game closed).
func (t *Tracker) Reset() {
	nick, lang, idle, grace := t.Nick, t.Lang, t.IdleAfter, t.LeaveGrace
	seen, parsed, parser := t.hudLines, t.hudParsed, t.parser // kept for the diagnostics hint
	*t = Tracker{Nick: nick, Lang: lang, IdleAfter: idle, LeaveGrace: grace, hudLines: seen, hudParsed: parsed, parser: parser}
}

func (t *Tracker) nick() string {
	if t.Nick == nil {
		return ""
	}
	return t.Nick()
}

func (t *Tracker) lang() string {
	if t.Lang == nil {
		return ""
	}
	return t.Lang()
}

// MapInfo feeds /map_info.json. A false->true valid edge starts a battle.
func (t *Tracker) MapInfo(m MapInfo, now time.Time) []Event {
	var out []Event
	if m.Valid && !t.inBattle {
		t.inBattle = true
		t.streak = 0
		t.dead, t.ended, t.exited = false, false, false
		t.lastAct = now
		// ids may restart per battle: read from 0 again, without firing old lines
		t.LastEvt, t.LastDmg, t.baselined = 0, 0, false
		out = append(out, Event{Type: EvBattleStart, Time: now})
	}
	if !m.Valid && t.inBattle {
		t.inBattle = false
		t.vehValid = false
		t.leftAt = time.Time{}
	}
	t.generation = m.Generation
	return out
}

// Mission feeds /mission.json. running -> success/fail gives win/loss.
func (t *Tracker) Mission(m Mission, now time.Time) []Event {
	prev := t.missionStat
	t.missionStat = m.Status
	st := strings.ToLower(m.Status)
	if st != "" && st != "running" {
		t.ended = true
		t.leftAt = time.Time{}
	} else if st == "running" {
		t.ended = false
	}
	if prev == m.Status || prev == "" {
		return nil
	}
	switch st {
	case "success", "win", "victory":
		return []Event{{Type: EvWin, Time: now}}
	case "fail", "failed", "loss", "defeat":
		return []Event{{Type: EvLoss, Time: now}}
	}
	return nil
}

// Baselined reports whether the first /hudmsg read was taken.
func (t *Tracker) Baselined() bool { return t.baselined }

// Hud feeds a /hudmsg response. The first call only records the ids, so
// lines from before the app started do not fire.
func (t *Tracker) Hud(h HudMsg, now time.Time) []Event {
	var out []Event
	fire := t.baselined
	t.baselined = true
	for _, l := range h.Events {
		if l.ID > t.LastEvt {
			t.LastEvt = l.ID
			if fire {
				out = append(out, t.line(l.Msg, now)...)
			}
		}
	}
	for _, l := range h.Damage {
		if l.ID > t.LastDmg {
			t.LastDmg = l.ID
			if fire {
				out = append(out, t.line(l.Msg, now)...)
			}
		}
	}
	t.touch(out, now)
	return out
}

// HudCounts returns how many new HUD lines were seen and how many of them parsed.
// Many lines with none parsed usually means a wrong language setting or a game update.
func (t *Tracker) HudCounts() (seen, parsed int) { return t.hudLines, t.hudParsed }

// HudLanguage returns the game language the kill feed lines matched, "" if none yet.
func (t *Tracker) HudLanguage() string { return t.parser.Detected() }

func (t *Tracker) line(msg string, now time.Time) []Event {
	t.hudLines++
	p, ok := t.parser.Parse(msg, t.lang())
	if !ok {
		p, ok = parseAssist(msg)
	}
	if !ok {
		return nil
	}
	t.hudParsed++
	nick := t.nick()
	me := func(s string) bool { return SameName(s, nick) }
	ev := func(typ string) Event { return Event{Type: typ, Text: msg, Time: now, Target: t.army} }
	switch p.Verb {
	case VerbShotDown, VerbDestroyed:
		if me(p.Victim) {
			return t.death(ev(EvDeath))
		}
		if me(p.Actor) && !me(p.Victim) {
			t.streak++
			e := ev(EvKill)
			e.Target = "ground"
			if p.Verb == VerbShotDown {
				e.Target = "air"
			}
			e.Streak = t.streak
			e.Value = float64(t.streak)
			return []Event{e}
		}
	case VerbCrashed, VerbWrecked, VerbAirDefense:
		if me(p.Victim) {
			return t.death(ev(EvDeath))
		}
	case VerbLeft:
		if me(p.Victim) && !t.dead && !t.exited {
			t.exited = true
			t.leftAt = time.Time{}
			t.streak = 0
			return []Event{ev(EvLeftVehicle)}
		}
	case VerbSetAfire:
		if me(p.Victim) {
			e := ev(EvOnFire)
			e.Value = 0.6
			return []Event{e}
		}
		if me(p.Actor) {
			e := ev(EvHitEnemy)
			e.Value = 0.6
			return []Event{e}
		}
	case VerbCritical, VerbSevere:
		sev := 0.5
		if p.Verb == VerbCritical {
			sev = 0.9
		}
		if me(p.Victim) {
			e := ev(EvDamaged)
			e.Value = sev
			return []Event{e}
		}
		if me(p.Actor) {
			e := ev(EvHitEnemy)
			e.Value = sev
			return []Event{e}
		}
	case VerbAchieved:
		if me(p.Actor) || startsWithName(msg, nick) {
			return []Event{ev(EvAchievement)}
		}
	case VerbAssist:
		if nick != "" && strings.Contains(strings.ToLower(msg), strings.ToLower(stripTag(nick))) {
			return []Event{ev(EvAssist)}
		}
	}
	return nil
}

func (t *Tracker) death(e Event) []Event {
	if !t.lastDeath.IsZero() && e.Time.Sub(t.lastDeath) < 3*time.Second {
		return nil // "destroyed" and "has crashed" for the same death
	}
	t.lastDeath = e.Time
	t.leftAt = time.Time{}
	t.dead = true
	e.Streak = t.streak
	t.streak = 0
	return []Event{e}
}

// Indicators feeds /indicators: crew loss and leaving the vehicle.
func (t *Tracker) Indicators(ind Indicators, now time.Time) []Event {
	var out []Event
	valid := ind.Valid()
	if valid && !t.vehValid {
		t.dead, t.exited = false, false // a new vehicle
	}
	if valid {
		if a := ind.Army(); a != "" {
			t.army = a
		}
		if c, ok := ind.Num("crew_current"); ok && c >= 0 {
			if t.vehValid && t.crew > 0 && c < t.crew {
				out = append(out, Event{Type: EvCrewLost, Value: t.crew - c, Target: t.army, Time: now})
				if total, ok := ind.Num("crew_total"); ok && total > 0 {
					out = append(out, Event{Type: EvDamaged, Value: math.Min(1, (t.crew-c)/total+0.3), Target: t.army, Time: now, Text: "crew lost"})
				}
			}
			t.crew = c
		}
		if s, ok := ind.Num("speed"); ok {
			out = append(out, Event{Type: EvSpeed, Value: s, Target: t.army, Time: now})
		}
		t.leftAt = time.Time{}
	}
	if !valid && t.vehValid && t.inBattle && !t.dead && !t.ended && !t.exited {
		t.leftAt = now
	}
	if !valid {
		t.crew = 0
	}
	t.vehValid = valid
	// left the vehicle without a death line arriving in the grace window
	if !t.leftAt.IsZero() && now.Sub(t.leftAt) >= t.LeaveGrace {
		t.leftAt = time.Time{}
		if !t.dead && !t.ended {
			out = append(out, Event{Type: EvLeftVehicle, Target: t.army, Time: now})
			t.streak = 0
		}
	}
	t.touch(out, now)
	return out
}

// State feeds /state (aircraft only): G-load, stall, low fuel.
func (t *Tracker) State(s State, now time.Time) []Event {
	if !s.Valid() {
		return nil
	}
	var out []Event
	if ny, ok := s.Num("Ny"); ok {
		out = append(out, Event{Type: EvGLoad, Value: math.Abs(ny), Target: "air", Time: now})
	}
	aoa, okA := s.Num("AoA, deg")
	ias, okI := s.Num("IAS, km/h")
	if okA && okI && math.Abs(aoa) > 14 && ias > 30 && ias < 300 {
		out = append(out, Event{Type: EvStall, Value: math.Abs(aoa), Target: "air", Time: now})
	}
	f, ok1 := s.Num("Mfuel, kg")
	f0, ok2 := s.Num("Mfuel0, kg")
	if ok1 && ok2 && f0 > 0 {
		frac := f / f0
		if frac < 0.1 && !t.lowFuel {
			t.lowFuel = true
			out = append(out, Event{Type: EvLowFuel, Value: frac, Target: "air", Time: now})
		} else if frac > 0.15 {
			t.lowFuel = false
		}
	}
	return out
}

// Tick runs once per poll for time-based events (idle heartbeat).
func (t *Tracker) Tick(now time.Time) []Event {
	if !t.inBattle || !t.vehValid || t.IdleAfter <= 0 {
		return nil
	}
	if now.Sub(t.lastAct) >= t.IdleAfter && now.Sub(t.lastIdle) >= t.IdleAfter/2 {
		t.lastIdle = now
		return []Event{{Type: EvIdle, Target: t.army, Time: now}}
	}
	return nil
}

func (t *Tracker) touch(evs []Event, now time.Time) {
	for _, e := range evs {
		if !Continuous(e.Type) {
			t.lastAct = now
			return
		}
	}
}

// startsWithName reports whether a line starts with the nickname, after an optional
// squad tag. Some award phrases start with the award name, so the name/award split
// is not always clear.
func startsWithName(msg, nick string) bool {
	nick = stripTag(nick)
	if nick == "" {
		return false
	}
	f := strings.Fields(cleanLine(msg))
	for i := 0; i < len(f) && i < 2; i++ {
		if strings.EqualFold(f[i], nick) {
			return true
		}
	}
	return false
}

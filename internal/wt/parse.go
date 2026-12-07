package wt

import (
	"encoding/json"
	"strings"
)

// HudLine is one entry of /hudmsg "events" or "damage", or of /gamechat.
type HudLine struct {
	ID     int64  `json:"id"`
	Msg    string `json:"msg"`
	Sender string `json:"sender"`
	Enemy  bool   `json:"enemy"`
	Mode   string `json:"mode"`
	Time   int64  `json:"time"`
}

// HudMsg is the /hudmsg response.
type HudMsg struct {
	Events []HudLine `json:"events"`
	Damage []HudLine `json:"damage"`
}

// MapInfo is the part of /map_info.json we use.
type MapInfo struct {
	Valid      bool  `json:"valid"`
	Generation int64 `json:"map_generation"`
	HudType    int   `json:"hud_type"`
}

// Mission is /mission.json.
type Mission struct {
	Status string `json:"status"`
}

// Indicators keeps /indicators as a loose map; numbers are float64.
type Indicators map[string]any

// Valid reports the "valid" flag.
func (i Indicators) Valid() bool { b, _ := i["valid"].(bool); return b }

// Army returns "tank", "air", ... or "".
func (i Indicators) Army() string { s, _ := i["army"].(string); return s }

// Num returns a numeric field and whether it exists.
func (i Indicators) Num(k string) (float64, bool) { f, ok := i[k].(float64); return f, ok }

// State is /state, same loose shape. Keys look like "IAS, km/h" and "Ny".
type State = Indicators

// ParseHudMsg decodes a /hudmsg body.
func ParseHudMsg(b []byte) (HudMsg, error) {
	var h HudMsg
	err := json.Unmarshal(b, &h)
	return h, err
}

// ParseIndicators decodes /indicators or /state.
func ParseIndicators(b []byte) (Indicators, error) {
	var m Indicators
	err := json.Unmarshal(b, &m)
	return m, err
}

// Verb is what a damage line says happened.
type Verb string

const (
	VerbShotDown  Verb = "shot down"
	VerbDestroyed Verb = "destroyed"
	VerbSetAfire  Verb = "set afire"
	VerbCritical  Verb = "critically damaged"
	VerbSevere    Verb = "severely damaged"
	VerbCrashed   Verb = "has crashed"
	VerbWrecked   Verb = "has been wrecked"
	VerbAchieved  Verb = "has achieved"
	VerbAssist    Verb = "assist"
)

// two-party verbs, longest first so "critically damaged" wins over shorter text
var pairVerbs = []Verb{VerbCritical, VerbSevere, VerbShotDown, VerbDestroyed, VerbSetAfire}

// Line is a parsed HUD damage line.
type Line struct {
	Verb      Verb
	Actor     string // player name of the one who did it (squad tag removed)
	ActorVeh  string
	Victim    string
	VictimVeh string
}

// ParseLine splits a HUD line like "=TAG= Name (Tiger) destroyed Other (T-34)".
// ok is false for lines we do not understand.
func ParseLine(msg string) (Line, bool) {
	msg = strings.TrimSpace(msg)
	for _, v := range pairVerbs {
		sep := " " + string(v) + " "
		i := strings.Index(msg, sep)
		if i < 0 {
			continue
		}
		a, av := splitUnit(msg[:i])
		b, bv := splitUnit(msg[i+len(sep):])
		if a == "" && av == "" {
			continue
		}
		return Line{Verb: v, Actor: a, ActorVeh: av, Victim: b, VictimVeh: bv}, true
	}
	for _, v := range []Verb{VerbCrashed, VerbWrecked} {
		sep := " " + string(v)
		if i := strings.Index(msg, sep); i > 0 {
			a, av := splitUnit(msg[:i])
			return Line{Verb: v, Victim: a, VictimVeh: av}, true
		}
	}
	if i := strings.Index(msg, " "+string(VerbAchieved)+" "); i > 0 {
		a, _ := splitUnit(msg[:i])
		return Line{Verb: VerbAchieved, Actor: a, Victim: strings.Trim(msg[i+len(VerbAchieved)+2:], " \"")}, true
	}
	if strings.Contains(strings.ToLower(msg), "assist") {
		return Line{Verb: VerbAssist, Actor: msg}, true
	}
	return Line{}, false
}

// splitUnit splits "=TAG= Name (Vehicle (Variant))" into name and vehicle.
// AI units have no name, only a vehicle.
func splitUnit(s string) (name, veh string) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "."))
	if strings.HasSuffix(s, ")") {
		if i := strings.Index(s, " ("); i >= 0 {
			name = s[:i]
			veh = s[i+2 : len(s)-1]
		} else if strings.HasPrefix(s, "(") {
			veh = s[1 : len(s)-1]
		} else {
			name = s
		}
	} else {
		name = s
	}
	return stripTag(name), veh
}

// stripTag drops a leading squadron tag like "=TAG=" or "[TAG]" or "^TAG^".
func stripTag(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, " "); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// SameName compares a parsed name with the configured nickname.
func SameName(parsed, nick string) bool {
	nick = strings.TrimSpace(nick)
	return nick != "" && strings.EqualFold(stripTag(parsed), stripTag(nick))
}

// PlayerNames returns the player names a HUD line mentions, each with and without its
// squad tag, so a report can hide them. AI units (vehicle only) and achievement names
// are not names.
func PlayerNames(msg string) []string {
	msg = strings.TrimSpace(msg)
	var units []string
	for _, v := range pairVerbs {
		sep := " " + string(v) + " "
		if i := strings.Index(msg, sep); i >= 0 {
			units = append(units, msg[:i], msg[i+len(sep):])
			break
		}
	}
	if units == nil {
		for _, v := range []Verb{VerbCrashed, VerbWrecked, VerbAchieved} {
			if i := strings.Index(msg, " "+string(v)); i > 0 {
				units = append(units, msg[:i])
				break
			}
		}
	}
	var out []string
	for _, u := range units {
		u = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(u), "."))
		if i := strings.Index(u, " ("); i >= 0 {
			u = u[:i]
		} else if strings.HasPrefix(u, "(") {
			continue
		}
		if u = strings.TrimSpace(u); u == "" {
			continue
		}
		out = append(out, u)
		if n := stripTag(u); n != u {
			out = append(out, n)
		}
	}
	return out
}

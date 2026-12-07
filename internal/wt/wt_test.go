package wt

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func nick(n string) func() string { return func() string { return n } }

func TestParseLine(t *testing.T) {
	cases := []struct {
		msg                           string
		verb                          Verb
		actor, actorVeh, victim, vVeh string
	}{
		{"PlayerOne (Fox) destroyed ZSU-23-4V", VerbDestroyed, "PlayerOne", "Fox", "ZSU-23-4V", ""},
		{"=TAG= PlayerOne (Tiger H1) destroyed Enemy_1 (T-34 (1942))", VerbDestroyed, "PlayerOne", "Tiger H1", "Enemy_1", "T-34 (1942)"},
		{"A (Bf 109 F-4) shot down B (Spitfire Mk Vb)", VerbShotDown, "A", "Bf 109 F-4", "B", "Spitfire Mk Vb"},
		{"A (SU-152) critically damaged [SQD] B (Tiger H1)", VerbCritical, "A", "SU-152", "B", "Tiger H1"},
		{"A (SU-152) severely damaged B (Tiger H1)", VerbSevere, "A", "SU-152", "B", "Tiger H1"},
		{"A (SU-152) set afire B (Tiger H1)", VerbSetAfire, "A", "SU-152", "B", "Tiger H1"},
		{"PlayerOne (Bf 109 F-4) has crashed.", VerbCrashed, "", "", "PlayerOne", "Bf 109 F-4"},
		{"PlayerOne (Tiger H1) has been wrecked", VerbWrecked, "", "", "PlayerOne", "Tiger H1"},
	}
	for _, c := range cases {
		l, ok := ParseLine(c.msg)
		if !ok {
			t.Errorf("%q: not parsed", c.msg)
			continue
		}
		if l.Verb != c.verb || l.Actor != c.actor || l.ActorVeh != c.actorVeh || l.Victim != c.victim || l.VictimVeh != c.vVeh {
			t.Errorf("%q: got %+v", c.msg, l)
		}
	}
	if _, ok := ParseLine("Capture the point!"); ok {
		t.Error("random text should not parse")
	}
}

func TestSameName(t *testing.T) {
	if !SameName("PlayerOne", "=TAG= playerone") || SameName("PlayerOne2", "PlayerOne") || SameName("x", "") {
		t.Fatal("SameName wrong")
	}
}

func startBattle(t *testing.T, tr *Tracker, now time.Time) {
	var mi MapInfo
	if err := jsonUnmarshal(fixture(t, "map_info.json"), &mi); err != nil {
		t.Fatal(err)
	}
	evs := tr.MapInfo(mi, now)
	if len(evs) != 1 || evs[0].Type != EvBattleStart {
		t.Fatalf("want battle_start, got %+v", evs)
	}
}

func types(evs []Event) string {
	var s []string
	for _, e := range evs {
		if !Continuous(e.Type) {
			s = append(s, e.Type)
		}
	}
	return strings.Join(s, ",")
}

func TestHudBaselineSkipsOldLines(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	startBattle(t, tr, now)
	h, err := ParseHudMsg(fixture(t, "hudmsg_testdrive.json"))
	if err != nil {
		t.Fatal(err)
	}
	if evs := tr.Hud(h, now); len(evs) != 0 {
		t.Fatalf("baseline must not fire: %+v", evs)
	}
	if tr.LastDmg != 1 {
		t.Fatalf("LastDmg = %d", tr.LastDmg)
	}
	// same id again: nothing
	if evs := tr.Hud(h, now); len(evs) != 0 {
		t.Fatalf("repeat id fired: %+v", evs)
	}
}

func TestHudBattle(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	startBattle(t, tr, now)
	tr.Hud(HudMsg{}, now) // baseline with nothing
	h, err := ParseHudMsg(fixture(t, "hudmsg_battle.json"))
	if err != nil {
		t.Fatal(err)
	}
	evs := tr.Hud(h, now)
	got := types(evs)
	want := "achievement,kill,hit_enemy,kill,damaged,on_fire,death"
	if got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
	if evs[1].Target != "ground" || evs[1].Streak != 1 {
		t.Errorf("first kill: %+v", evs[1])
	}
	if evs[3].Target != "air" || evs[3].Streak != 2 {
		t.Errorf("second kill: %+v", evs[3])
	}
	if evs[4].Value != 0.9 {
		t.Errorf("critical severity = %v", evs[4].Value)
	}
	if evs[6].Streak != 2 || tr.Streak() != 0 {
		t.Errorf("death should carry and reset streak: %+v, now %d", evs[6], tr.Streak())
	}
}

func TestHudAirDeathDedup(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	startBattle(t, tr, now)
	tr.Hud(HudMsg{}, now)
	h, _ := ParseHudMsg(fixture(t, "hudmsg_air_crash.json"))
	if got := types(tr.Hud(h, now)); got != "kill,damaged,death" {
		t.Fatalf("got %s", got)
	}
}

func TestNoNickNoAttribution(t *testing.T) {
	tr := NewTracker(nick(""))
	now := time.Now()
	startBattle(t, tr, now)
	tr.Hud(HudMsg{}, now)
	h, _ := ParseHudMsg(fixture(t, "hudmsg_battle.json"))
	if evs := tr.Hud(h, now); len(evs) != 0 {
		t.Fatalf("without a nickname nothing is ours: %+v", evs)
	}
}

func TestIndicatorsCrewLossAndLeave(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	startBattle(t, tr, now)
	full, _ := ParseIndicators(fixture(t, "indicators_tank.json"))
	hurt, _ := ParseIndicators(fixture(t, "indicators_tank_crewloss.json"))
	gone, _ := ParseIndicators(fixture(t, "invalid.json"))

	if got := types(tr.Indicators(full, now)); got != "" {
		t.Fatalf("first read fired %s", got)
	}
	if tr.Army() != "tank" {
		t.Fatalf("army %q", tr.Army())
	}
	evs := tr.Indicators(hurt, now)
	if types(evs) != "crew_lost,damaged" || evs[0].Value != 2 {
		t.Fatalf("crew loss: %+v", evs)
	}
	// vehicle disappears; no death line -> left_vehicle after grace
	if got := types(tr.Indicators(gone, now.Add(time.Second))); got != "" {
		t.Fatalf("fired too early: %s", got)
	}
	if got := types(tr.Indicators(gone, now.Add(4*time.Second))); got != "left_vehicle" {
		t.Fatalf("want left_vehicle, got %q", got)
	}
}

func TestDeathCancelsLeftVehicle(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	startBattle(t, tr, now)
	tr.Hud(HudMsg{}, now)
	full, _ := ParseIndicators(fixture(t, "indicators_tank.json"))
	gone, _ := ParseIndicators(fixture(t, "invalid.json"))
	tr.Indicators(full, now)
	tr.Indicators(gone, now.Add(500*time.Millisecond))
	tr.Hud(HudMsg{Damage: []HudLine{{ID: 1, Msg: "X (KV-2) destroyed PlayerOne (Tiger H1)"}}}, now.Add(time.Second))
	if got := types(tr.Indicators(gone, now.Add(5*time.Second))); got != "" {
		t.Fatalf("death already reported, got %q", got)
	}
}

func TestStateAir(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	st, _ := ParseIndicators(fixture(t, "state_air.json"))
	evs := tr.State(st, now)
	if len(evs) != 1 || evs[0].Type != EvGLoad || evs[0].Value != 6.8 {
		t.Fatalf("gload: %+v", evs)
	}
	st2, _ := ParseIndicators(fixture(t, "state_air_stall_lowfuel.json"))
	evs = tr.State(st2, now)
	var seen []string
	for _, e := range evs {
		seen = append(seen, e.Type)
	}
	if strings.Join(seen, ",") != "gload,stall,low_fuel" {
		t.Fatalf("got %v", seen)
	}
	// low fuel fires once
	for _, e := range tr.State(st2, now) {
		if e.Type == EvLowFuel {
			t.Fatal("low_fuel fired twice")
		}
	}
	inv, _ := ParseIndicators(fixture(t, "invalid.json"))
	if len(tr.State(inv, now)) != 0 {
		t.Fatal("invalid state fired")
	}
}

func TestMissionWinLoss(t *testing.T) {
	tr := NewTracker(nick("x"))
	now := time.Now()
	var run, win, fail Mission
	jsonUnmarshal(fixture(t, "mission_running.json"), &run)
	jsonUnmarshal(fixture(t, "mission_success.json"), &win)
	jsonUnmarshal(fixture(t, "mission_fail.json"), &fail)
	if len(tr.Mission(win, now)) != 0 {
		t.Fatal("first status must not fire (app started mid-result)")
	}
	tr.Mission(run, now)
	if evs := tr.Mission(win, now); len(evs) != 1 || evs[0].Type != EvWin {
		t.Fatalf("win: %+v", evs)
	}
	tr.Mission(run, now)
	if evs := tr.Mission(fail, now); len(evs) != 1 || evs[0].Type != EvLoss {
		t.Fatalf("loss: %+v", evs)
	}
}

func TestIdleHeartbeat(t *testing.T) {
	tr := NewTracker(nick("x"))
	now := time.Now()
	startBattle(t, tr, now)
	full, _ := ParseIndicators(fixture(t, "indicators_tank.json"))
	tr.Indicators(full, now)
	if len(tr.Tick(now.Add(5*time.Second))) != 0 {
		t.Fatal("idle too soon")
	}
	if evs := tr.Tick(now.Add(21 * time.Second)); len(evs) != 1 || evs[0].Type != EvIdle {
		t.Fatalf("want idle, got %+v", evs)
	}
}

// fake 8111 server: game not running first, then a battle with a kill.
func TestPollerAgainstFakeServer(t *testing.T) {
	var mu sync.Mutex
	up := false
	dmg := `{"events":[],"damage":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !up {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/map_info.json":
			w.Write(fixture(t, "map_info.json"))
		case "/hudmsg":
			if r.URL.Query().Get("lastDmg") == "0" {
				w.Write([]byte(dmg))
			} else {
				w.Write([]byte(`{"events":[],"damage":[]}`))
			}
		case "/indicators":
			w.Write(fixture(t, "indicators_tank.json"))
		case "/mission.json":
			w.Write(fixture(t, "mission_running.json"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var got []Event
	p := NewPoller(func() string { return srv.URL }, nick("PlayerOne"), func(e Event) { got = append(got, e) })
	ctx := context.Background()
	if err := p.Poll(ctx); err == nil || p.Status().Connected {
		t.Fatal("expected disconnected")
	}
	mu.Lock()
	up = true
	mu.Unlock()
	if err := p.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	if !p.Status().Connected || !p.Status().InBattle {
		t.Fatalf("status %+v", p.Status())
	}
	mu.Lock()
	dmg = `{"events":[],"damage":[{"id":1,"msg":"PlayerOne (Tiger H1) destroyed E (T-34)"}]}`
	mu.Unlock()
	if err := p.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	if types(got) != "battle_start,kill" {
		t.Fatalf("events: %s", types(got))
	}
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// one /map_info.json timeout mid-battle must not restart the battle or drop HUD lines
func TestPollerHiccupKeepsBattle(t *testing.T) {
	var mu sync.Mutex
	failMap := false
	dmg := `{"events":[],"damage":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/map_info.json":
			if failMap {
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
			w.Write(fixture(t, "map_info.json"))
		case "/hudmsg":
			w.Write([]byte(dmg))
		case "/indicators":
			w.Write(fixture(t, "indicators_tank.json"))
		case "/mission.json":
			w.Write(fixture(t, "mission_running.json"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var got []Event
	p := NewPoller(func() string { return srv.URL }, nick("PlayerOne"), func(e Event) { got = append(got, e) })
	ctx := context.Background()
	set := func(f bool, d string) { mu.Lock(); failMap, dmg = f, d; mu.Unlock() }
	p.Poll(ctx) // battle start
	p.Poll(ctx) // hudmsg baseline taken
	set(true, `{"events":[],"damage":[{"id":1,"msg":"PlayerOne (Tiger H1) destroyed E (T-34)"}]}`)
	if err := p.Poll(ctx); err == nil {
		t.Fatal("want a map_info error")
	}
	if !p.Status().Connected || !p.Status().InBattle {
		t.Fatalf("one hiccup dropped the battle: %+v", p.Status())
	}
	set(false, `{"events":[],"damage":[{"id":1,"msg":"PlayerOne (Tiger H1) destroyed E (T-34)"}]}`)
	p.Poll(ctx)
	if types(got) != "battle_start,kill" {
		t.Fatalf("events: %s", types(got))
	}
	// the game really went away: reset after ResetAfter failures in a row
	set(true, dmg)
	for i := 0; i < p.ResetAfter; i++ {
		p.Poll(ctx)
	}
	if p.Status().Connected || p.Tracker.InBattle() {
		t.Fatalf("still in battle after %d failures: %+v", p.ResetAfter, p.Status())
	}
}

// the kill cam keeps the dead vehicle valid for a while: its later disappearance is
// the same death, not a left_vehicle
func TestKillCamIsNotLeftVehicle(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	startBattle(t, tr, now)
	tr.Hud(HudMsg{}, now)
	full, _ := ParseIndicators(fixture(t, "indicators_tank.json"))
	gone, _ := ParseIndicators(fixture(t, "invalid.json"))
	tr.Indicators(full, now)
	tr.Hud(HudMsg{Damage: []HudLine{{ID: 1, Msg: "X (KV-2) destroyed PlayerOne (Tiger H1)"}}}, now.Add(time.Second))
	tr.Indicators(full, now.Add(8*time.Second)) // kill cam
	tr.Indicators(gone, now.Add(9*time.Second))
	if got := types(tr.Indicators(gone, now.Add(15*time.Second))); got != "" {
		t.Fatalf("death fired again as %q", got)
	}
	// next vehicle: leaving it without a death is a left_vehicle again
	tr.Indicators(full, now.Add(30*time.Second))
	tr.Indicators(gone, now.Add(31*time.Second))
	if got := types(tr.Indicators(gone, now.Add(35*time.Second))); got != "left_vehicle" {
		t.Fatalf("want left_vehicle, got %q", got)
	}
}

func TestBattleEndIsNotLeftVehicle(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	startBattle(t, tr, now)
	full, _ := ParseIndicators(fixture(t, "indicators_tank.json"))
	gone, _ := ParseIndicators(fixture(t, "invalid.json"))
	tr.Mission(Mission{Status: "running"}, now)
	tr.Indicators(full, now)
	if got := types(tr.Mission(Mission{Status: "success"}, now.Add(time.Second))); got != "win" {
		t.Fatalf("want win, got %q", got)
	}
	tr.Indicators(gone, now.Add(2*time.Second))
	if got := types(tr.Indicators(gone, now.Add(8*time.Second))); got != "" {
		t.Fatalf("battle end fired %q", got)
	}
}

func TestHudCountsUnknownLanguage(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	startBattle(t, tr, now)
	tr.Hud(HudMsg{}, now)
	tr.Hud(HudMsg{Damage: []HudLine{{ID: 1, Msg: "xx yy zz"}, {ID: 2, Msg: "PlayerOne (Tiger H1) destroyed E (T-34)"}}}, now)
	if seen, parsed := tr.HudCounts(); seen != 2 || parsed != 1 {
		t.Fatalf("seen %d parsed %d", seen, parsed)
	}
}

func TestLeftVehicleOnce(t *testing.T) {
	tr := NewTracker(nick("PlayerOne"))
	now := time.Now()
	startBattle(t, tr, now)
	tr.Hud(HudMsg{}, now)
	full, _ := ParseIndicators(fixture(t, "indicators_tank.json"))
	gone, _ := ParseIndicators(fixture(t, "invalid.json"))
	tr.Indicators(full, now)
	tr.Indicators(gone, now.Add(time.Second))
	if got := types(tr.Indicators(gone, now.Add(4*time.Second))); got != "left_vehicle" {
		t.Fatalf("want left_vehicle after the grace time, got %q", got)
	}
	// the line arrives late: no second event
	evs := tr.Hud(HudMsg{Damage: []HudLine{{ID: 1, Msg: "PlayerOne (Tiger H1) left the vehicle"}}}, now.Add(5*time.Second))
	if got := types(evs); got != "" {
		t.Fatalf("left_vehicle fired twice: %q", got)
	}
}

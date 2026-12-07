package wt

import (
	"strings"
	"testing"
	"time"
)

// The lines below are built the way the game's battle log builds them:
// "<who> <phrase> <whom>", "<whom> <phrase>" and "<who> <award phrase>", with the
// phrases from the game's lang tables (hudlang_gen.go).
func TestParseLineLanguages(t *testing.T) {
	cases := []struct {
		lang, msg                     string
		verb                          Verb
		actor, actorVeh, victim, vVeh string
	}{
		{"German", "=TAG= Spieler (Tiger H1) zerstört Feind (T-34 (1942))", VerbDestroyed, "Spieler", "Tiger H1", "Feind", "T-34 (1942)"},
		{"German", "Spieler (Bf 109 F-4) abgeschossen Feind (Spitfire Mk Vb)", VerbShotDown, "Spieler", "Bf 109 F-4", "Feind", "Spitfire Mk Vb"},
		{"German", "Feind (SU-152) in Brand gesetzt Spieler (Tiger H1)", VerbSetAfire, "Feind", "SU-152", "Spieler", "Tiger H1"},
		{"German", "Feind (SU-152) kritisch beschädigt Spieler (Tiger H1)", VerbCritical, "Feind", "SU-152", "Spieler", "Tiger H1"},
		{"German", "Spieler (Bf 109 F-4) ist abgestürzt.", VerbCrashed, "", "", "Spieler", "Bf 109 F-4"},
		{"German", "Spieler (Tiger H1) wurde zerstört", VerbWrecked, "", "", "Spieler", "Tiger H1"},
		{"German", "Spieler (Tiger H1) hat sein Fahrzeug verlassen", VerbLeft, "", "", "Spieler", "Tiger H1"},
		{"German", "=TAG= Spieler hat \"Panzerretter\" erreicht", VerbAchieved, "Spieler", "", "Panzerretter", ""},
		{"Russian", "Игрок (Т-34) уничтожил Враг (Tiger H1)", VerbDestroyed, "Игрок", "Т-34", "Враг", "Tiger H1"},
		{"Russian", "Игрок (Як-3) сбил Враг (Bf 109 F-4)", VerbShotDown, "Игрок", "Як-3", "Враг", "Bf 109 F-4"},
		{"Russian", "Враг (Tiger H1) нанёс критическое повреждение Игрок (Т-34)", VerbCritical, "Враг", "Tiger H1", "Игрок", "Т-34"},
		{"Russian", "Враг (Tiger H1) нанёс фатальное повреждение Игрок (Т-34)", VerbSevere, "Враг", "Tiger H1", "Игрок", "Т-34"},
		{"Russian", "Враг (Tiger H1) поджёг Игрок (Т-34)", VerbSetAfire, "Враг", "Tiger H1", "Игрок", "Т-34"},
		{"Russian", "Игрок (Як-3) разбился", VerbCrashed, "", "", "Игрок", "Як-3"},
		{"Russian", "Игрок (Як-3) сбит ПВО.", VerbAirDefense, "", "", "Игрок", "Як-3"},
		{"Russian", "Игрок получил \"Спасатель\"", VerbAchieved, "Игрок", "", "Спасатель", ""},
		{"French", "Joueur (AMX-13) détruit Ennemi (T-34)", VerbDestroyed, "Joueur", "AMX-13", "Ennemi", "T-34"},
		{"French", "Ennemi (T-34) endommagé de manière critique Joueur (AMX-13)", VerbCritical, "Ennemi", "T-34", "Joueur", "AMX-13"},
		{"French", "Ennemi (T-34) Sévèrement endommagé Joueur (AMX-13)", VerbSevere, "Ennemi", "T-34", "Joueur", "AMX-13"},
		{"French", "Joueur (D.520) s'est écrasé.", VerbCrashed, "", "", "Joueur", "D.520"},
		{"French", "Joueur (AMX-13) a été détruit", VerbWrecked, "", "", "Joueur", "AMX-13"},
		{"French", "Joueur (D.520) abattu par la défense antiaérienne.", VerbAirDefense, "", "", "Joueur", "D.520"},
		{"French", "Joueur a obtenu « Sauveur »", VerbAchieved, "Joueur", "", "Sauveur", ""},
		// Japanese: the lang file puts tab line-break hints in the phrase
		{"Japanese", "プレイヤー (Chi-Nu) によって\t撃破されました 敵 (M4A2)", VerbDestroyed, "プレイヤー", "Chi-Nu", "敵", "M4A2"},
		{"Japanese", "プレイヤー (Chi-Nu) によって撃破されました 敵 (M4A2)", VerbDestroyed, "プレイヤー", "Chi-Nu", "敵", "M4A2"},
		{"Japanese", "プレイヤー (A6M2) 撃墜されました 敵 (F4F-3)", VerbShotDown, "プレイヤー", "A6M2", "敵", "F4F-3"},
		{"Japanese", "敵 (M4A2) 火が\t着きました プレイヤー (Chi-Nu)", VerbSetAfire, "敵", "M4A2", "プレイヤー", "Chi-Nu"},
		{"Japanese", "プレイヤー (A6M2) は\t墜落しました", VerbCrashed, "", "", "プレイヤー", "A6M2"},
		// Chinese: zero-width spaces between the characters, kept or dropped
		{"Chinese", "玩家 (ZTZ59) 击​毁​了 敌人 (M48)", VerbDestroyed, "玩家", "ZTZ59", "敌人", "M48"},
		{"Chinese", "玩家 (ZTZ59) 击毁了 敌人 (M48)", VerbDestroyed, "玩家", "ZTZ59", "敌人", "M48"},
		{"Chinese", "玩家 (J-2) 击落了 敌人 (F-86F)", VerbShotDown, "玩家", "J-2", "敌人", "F-86F"},
		{"Chinese", "敌人 (M48) 重创 玩家 (ZTZ59)", VerbSevere, "敌人", "M48", "玩家", "ZTZ59"},
		{"Chinese", "玩家 (J-2) 已坠毁。", VerbCrashed, "", "", "玩家", "J-2"},
		{"Spanish", "Jugador (Pz.IV H) ha destruido a Enemigo (M4A2)", VerbDestroyed, "Jugador", "Pz.IV H", "Enemigo", "M4A2"},
		{"Turkish", "Oyuncu (M60) imha etti: Düşman (T-62)", VerbDestroyed, "Oyuncu", "M60", "Düşman", "T-62"},
		{"Korean", "플레이어 (K2) 격파  ↓ 적 (T-90A)", VerbDestroyed, "플레이어", "K2", "적", "T-90A"},
		// the award name comes first in Hungarian
		{"Hungarian", "Játékos Mentő kitüntetést kapott.", VerbAchieved, "Játékos", "", "", ""},
		// no-break spaces between tag, name and vehicle
		{"German", "=TAG= Spieler (Tiger H1) zerstört Feind (T-34)", VerbDestroyed, "Spieler", "Tiger H1", "Feind", "T-34"},
	}
	for _, c := range cases {
		l, ok := ParseLine(c.msg)
		if !ok {
			t.Errorf("%s %q: not parsed", c.lang, c.msg)
			continue
		}
		if l.Verb != c.verb || l.Actor != c.actor || l.ActorVeh != c.actorVeh || l.VictimVeh != c.vVeh ||
			(c.victim != "" || c.verb != VerbAchieved) && l.Victim != c.victim {
			t.Errorf("%s %q: got %+v", c.lang, c.msg, l)
		}
		var p HudParser
		if _, ok := p.Parse(c.msg, c.lang); !ok {
			t.Errorf("%s %q: not parsed with the language set", c.lang, c.msg)
		}
	}
}

func TestPhrasesFromLangFiles(t *testing.T) {
	if len(HudLanguages) < 10 || HudLanguages[0] != "English" {
		t.Fatalf("languages: %v", HudLanguages)
	}
	have := map[Verb]map[string]bool{}
	for _, p := range hudPhrases {
		for i, l := range HudLanguages {
			if p.langs&(1<<i) != 0 {
				if have[p.verb] == nil {
					have[p.verb] = map[string]bool{}
				}
				have[p.verb][l] = true
			}
		}
	}
	for _, v := range []Verb{VerbShotDown, VerbDestroyed, VerbSetAfire, VerbCritical, VerbSevere, VerbCrashed, VerbWrecked, VerbLeft, VerbAirDefense, VerbAchieved} {
		for _, l := range HudLanguages {
			if !have[v][l] {
				t.Errorf("no %q phrase for %s", v, l)
			}
		}
	}
}

func TestLanguageSetting(t *testing.T) {
	var p HudParser
	de := "Spieler (Tiger H1) zerstört Feind (T-34)"
	if _, ok := p.Parse(de, "Russian"); ok {
		t.Error("a German line parsed with the language set to Russian")
	}
	if _, ok := p.Parse("Spieler (Tiger H1) destroyed Feind (T-34)", "Russian"); !ok {
		t.Error("English must always be tried")
	}
	p = HudParser{}
	for i := 0; i < 3; i++ {
		if _, ok := p.Parse(de, ""); !ok {
			t.Fatal("not parsed")
		}
	}
	p.Parse("A (B) destroyed C (D)", "")
	if got := p.Detected(); got != "German" {
		t.Fatalf("detected %q, want German", got)
	}
	if LanguageMask("") != ^uint32(0) || LanguageMask("Klingon") != ^uint32(0) || LanguageMask("german") != 1<<3|1 {
		t.Fatal("LanguageMask")
	}
}

func TestTrackerOtherLanguages(t *testing.T) {
	for _, c := range []struct {
		lang, nick string
		lines      []string
		want       string
	}{
		{"German", "Spieler", []string{
			"=TAG= Spieler (Tiger H1) zerstört Feind (T-34)",
			"Feind2 (SU-152) in Brand gesetzt =TAG= Spieler (Tiger H1)",
			"Feind2 (SU-152) zerstört =TAG= Spieler (Tiger H1)",
		}, "kill,on_fire,death"},
		{"Russian", "Игрок", []string{
			"Игрок (Як-3) сбил Враг (Bf 109 F-4)",
			"Враг2 (Fw 190 A-5) нанёс фатальное повреждение Игрок (Як-3)",
			"Игрок (Як-3) разбился",
		}, "kill,damaged,death"},
		{"Japanese", "プレイヤー", []string{
			"プレイヤー (A6M2) 撃墜されました 敵 (F4F-3)",
			"プレイヤー (A6M2) 最初の\t一撃を\t与えました！",
		}, "kill,achievement"},
		{"Chinese", "玩家", []string{
			"玩家 (ZTZ59) 击​毁​了 敌人 (M48)",
			"玩家 获​得​嘉​奖​“救援者”",
		}, "kill,achievement"},
		{"French", "Joueur", []string{
			"Joueur (AMX-13) a abandonné son véhicule",
		}, "left_vehicle"},
	} {
		tr := NewTracker(nick(c.nick))
		now := time.Now()
		startBattle(t, tr, now)
		tr.Hud(HudMsg{}, now)
		var msgs []HudLine
		for i, l := range c.lines {
			msgs = append(msgs, HudLine{ID: int64(i + 1), Msg: l})
		}
		var got []string
		for _, e := range tr.Hud(HudMsg{Damage: msgs}, now) {
			got = append(got, e.Type)
		}
		if strings.Join(got, ",") != c.want {
			t.Errorf("%s: got %v, want %s", c.lang, got, c.want)
		}
		if tr.HudLanguage() != c.lang {
			t.Errorf("%s: detected %q", c.lang, tr.HudLanguage())
		}
	}
}

func TestPlayerNamesOtherLanguages(t *testing.T) {
	got := PlayerNames("=TAG= Spieler (Tiger H1) zerstört Feind (T-34)")
	if strings.Join(got, "|") != "=TAG= Spieler|Spieler|Feind" {
		t.Fatalf("got %q", got)
	}
	if got := PlayerNames("玩家 (ZTZ59) 击毁了 (M48)"); strings.Join(got, "|") != "玩家" {
		t.Fatalf("got %q", got)
	}
}

// In an award line the actor is the unit before the phrase. A "%s" at the start of
// the phrase is the other player, so the own name there is not an own award.
func TestAwardActorIsLeadingUnit(t *testing.T) {
	for _, c := range []struct {
		lang, msg string
		want      string
	}{
		{"Turkish", "Enemy Me adlı oyuncunun galibiyet serisini bozdu", ""},
		{"Japanese", "Enemy Me の 連勝を止めました", ""},
		{"Turkish", "Me Enemy adlı oyuncunun galibiyet serisini bozdu", "achievement"},
		{"Turkish", "=TAG= Me Enemy adlı oyuncunun galibiyet serisini bozdu", "achievement"},
		{"Hungarian", "=TAG= Me Mentő kitüntetést kapott.", "achievement"},
		{"Hungarian", "Enemy Me kitüntetést kapott.", ""},
	} {
		tr := NewTracker(nick("Me"))
		now := time.Now()
		startBattle(t, tr, now)
		tr.Hud(HudMsg{}, now)
		var got []string
		for _, e := range tr.Hud(HudMsg{Damage: []HudLine{{ID: 1, Msg: c.msg}}}, now) {
			got = append(got, e.Type)
		}
		if strings.Join(got, ",") != c.want {
			t.Errorf("%s %q: got %v, want %q", c.lang, c.msg, got, c.want)
		}
	}
	l, ok := ParseLine("=TAG= Enemy Me adlı oyuncunun galibiyet serisini bozdu")
	if !ok || l.Actor != "Enemy" || l.Victim != "Me" {
		t.Errorf("got %+v", l)
	}
}

func TestPlayerNamesLeadingPlaceholder(t *testing.T) {
	for msg, want := range map[string]string{
		"=TAG= Enemy 50 győzelem kitüntetést kapott.":             "=TAG= Enemy|Enemy",
		"[SQ] ⋇ Enemy Me adlı oyuncunun galibiyet serisini bozdu": "[SQ] ⋇ Enemy|Enemy",
		"Enemy Mentő kitüntetést kapott.":                         "Enemy",
	} {
		if got := strings.Join(PlayerNames(msg), "|"); got != want {
			t.Errorf("%q: got %q, want %q", msg, got, want)
		}
	}
}

// A player name can be a phrase word of another language.
func TestCrossLanguageName(t *testing.T) {
	msg := "A (Spitfire) shot down abgeschossen (Bf 109)"
	want := Line{Verb: VerbShotDown, Actor: "A", ActorVeh: "Spitfire", Victim: "abgeschossen", VictimVeh: "Bf 109"}
	check := func(what string, l Line, ok bool) {
		t.Helper()
		if !ok || l.Verb != want.Verb || l.Actor != want.Actor || l.ActorVeh != want.ActorVeh ||
			l.Victim != want.Victim || l.VictimVeh != want.VictimVeh {
			t.Errorf("%s: got %+v", what, l)
		}
	}
	l, ok := ParseLine(msg)
	check("ParseLine", l, ok)
	var p HudParser
	l, ok = p.Parse(msg, "")
	check("auto", l, ok)
	l, ok = p.Parse(msg, "German")
	check("German set", l, ok)
	// the detected language is tried first
	p = HudParser{}
	p.Parse("Spieler (Tiger H1) zerstört Feind (T-34)", "")
	l, ok = p.Parse(msg, "")
	check("German detected", l, ok)
	// a German line whose victim is named like the English phrase
	l, ok = p.Parse("Spieler (Bf 109) abgeschossen shot down (Spitfire)", "")
	if !ok || l.Verb != VerbShotDown || l.Actor != "Spieler" || l.units[1] != "shot down (Spitfire)" {
		t.Errorf("German line: got %+v", l)
	}
	if !wellFormed([]string{"=TAG= A (T-34 (1942))", "(M48)", "ZSU-23-4V"}) || wellFormed([]string{"A (Spitfire) shot down"}) {
		t.Error("wellFormed")
	}
}

// A phrase that starts with punctuation may follow the name with no space.
func TestGluedPhrase(t *testing.T) {
	for _, c := range []struct{ msg, actor, award string }{
		{"Me, \"Ace\" başarımını kazandı", "Me", "Ace"},
		{"=TAG= Me , \"Ace\" başarımını kazandı", "Me", "Ace"},
		{"Me ¡has asestado el golpe final!", "Me", ""},
		{"Me¡has asestado el golpe final!", "Me", ""},
	} {
		l, ok := ParseLine(c.msg)
		if !ok || l.Verb != VerbAchieved || l.Actor != c.actor || c.award != "" && l.Victim != c.award {
			t.Errorf("%q: got %+v %v", c.msg, l, ok)
		}
	}
	tr := NewTracker(nick("Me"))
	now := time.Now()
	startBattle(t, tr, now)
	tr.Hud(HudMsg{}, now)
	if got := types(tr.Hud(HudMsg{Damage: []HudLine{{ID: 1, Msg: "Me, \"Ace\" başarımını kazandı"}}}, now)); got != "achievement" {
		t.Errorf("got %q", got)
	}
}

func TestDetectedPerBattle(t *testing.T) {
	de := "Spieler (Tiger H1) zerstört Feind (T-34)"
	ru := "Игрок (Т-34) уничтожил Враг (Tiger H1)"
	shared := "A (T-34) critically damaged B (Tiger H1)" // English, Serbian, Hungarian, Romanian, HChinese
	tr := NewTracker(nick("Me"))
	now := time.Now()
	feed := func(msgs ...string) {
		tr.Hud(HudMsg{}, now)
		var ls []HudLine
		for i, m := range msgs {
			ls = append(ls, HudLine{ID: int64(i + 1), Msg: m})
		}
		tr.Hud(HudMsg{Damage: ls}, now)
	}
	startBattle(t, tr, now)
	feed(de, de, de, de, de)
	if got := tr.HudLanguage(); got != "German" {
		t.Fatalf("battle 1: %q", got)
	}
	tr.MapInfo(MapInfo{}, now)
	startBattle(t, tr, now)
	if got := tr.HudLanguage(); got != "German" {
		t.Fatalf("before the first line of battle 2: %q", got)
	}
	feed(ru)
	if got := tr.HudLanguage(); got != "Russian" {
		t.Fatalf("battle 2: %q, the count of battle 1 stuck", got)
	}
	// a shared phrase: no English win by table order
	var p HudParser
	p.Parse(shared, "")
	p.Parse("A (T-34) uništio B (Tiger H1)", "")
	if got := p.Detected(); got != "Serbian" {
		t.Fatalf("shared + Serbian: %q", got)
	}
	p = HudParser{}
	p.Parse(shared, "Hungarian")
	if got := p.Detected(); got != "Hungarian" {
		t.Fatalf("tie with the setting: %q", got)
	}
	p = HudParser{prev: "Romanian"}
	p.Parse(shared, "")
	if got := p.Detected(); got != "Romanian" {
		t.Fatalf("tie with the last battle: %q", got)
	}
}

// CJK lines may come with or without a space between the names and the phrase.
func TestCJKSpacing(t *testing.T) {
	cases := []struct {
		msg                           string
		verb                          Verb
		actor, actorVeh, victim, vVeh string
	}{
		{"玩家 (J-2) 击落了 敌人 (F-86F)", VerbShotDown, "玩家", "J-2", "敌人", "F-86F"},
		{"玩家 (J-2)击落了敌人 (F-86F)", VerbShotDown, "玩家", "J-2", "敌人", "F-86F"},
		{"玩家 (J-2)已坠毁。", VerbCrashed, "", "", "玩家", "J-2"},
		{"プレイヤー (A6M2)は墜落しました", VerbCrashed, "", "", "プレイヤー", "A6M2"},
		{"プレイヤー (Chi-Nu)によって撃破されました敵 (M4A2)", VerbDestroyed, "プレイヤー", "Chi-Nu", "敵", "M4A2"},
		{"플레이어 (K2) 격파 ↓ 적 (T-90A)", VerbDestroyed, "플레이어", "K2", "적", "T-90A"},
		{"플레이어 (K2)격파↓적 (T-90A)", VerbDestroyed, "플레이어", "K2", "적", "T-90A"},
		{"플레이어 (K2) 이(가) 파괴되었습니다", VerbWrecked, "", "", "플레이어", "K2"},
		{"플레이어 (K2)이(가) 파괴되었습니다", VerbWrecked, "", "", "플레이어", "K2"},
		{"플레이어이(가) 연착륙에 성공했습니다.", VerbAchieved, "플레이어", "", "", ""},
		{"플레이어(이)가 선취점 달성!", VerbAchieved, "플레이어", "", "", ""},
		{"玩家获得嘉奖“救援者”", VerbAchieved, "玩家", "", "救援者", ""},
		{"玩家 终结了敌人的连胜", VerbAchieved, "玩家", "", "敌人", ""},
		{"玩家 终结了 敌人 的连胜", VerbAchieved, "玩家", "", "敌人", ""},
		{"Enemy Meの連勝を止めました", VerbAchieved, "Enemy", "", "Me", ""},
	}
	for _, c := range cases {
		l, ok := ParseLine(c.msg)
		if !ok || l.Verb != c.verb || l.Actor != c.actor || l.ActorVeh != c.actorVeh || l.VictimVeh != c.vVeh ||
			(c.victim != "" || c.verb != VerbAchieved) && l.Victim != c.victim {
			t.Errorf("%q: got %+v %v", c.msg, l, ok)
		}
	}
	// a phrase shared with English still needs its spaces
	if l, ok := ParseLine("A (T-34)critically damagedB (Tiger H1)"); ok && l.Verb == VerbCritical {
		t.Errorf("unspaced English phrase parsed: %+v", l)
	}
}

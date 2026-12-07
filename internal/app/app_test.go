package app

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"lovethunder/internal/config"
	"lovethunder/internal/logx"
	"lovethunder/internal/lovense"
	"lovethunder/internal/rules"
	"lovethunder/internal/wt"
)

func newTest(t *testing.T) (*App, http.Handler) {
	a, err := New(filepath.Join(t.TempDir(), "c.json"), true)
	if err != nil {
		t.Fatal(err)
	}
	return a, a.Handler()
}

func do(h http.Handler, method, path, body string, hdr bool, host string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = host
	if hdr {
		r.Header.Set("X-Love-Thunder", "1")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestGuard(t *testing.T) {
	_, h := newTest(t)
	if w := do(h, "GET", "/api/status", "", false, "evil.example:8112"); w.Code != 403 {
		t.Fatalf("foreign Host must be refused, got %d", w.Code)
	}
	if w := do(h, "POST", "/api/arm", "", false, "127.0.0.1:8112"); w.Code != 403 {
		t.Fatalf("POST without header must be refused, got %d", w.Code)
	}
	if w := do(h, "GET", "/", "", false, "localhost:8112"); w.Code != 200 || !strings.Contains(w.Body.String(), "Love Thunder") {
		t.Fatalf("index: %d", w.Code)
	}
	if w := do(h, "GET", "/app.js", "", false, "[::1]:8112"); w.Code != 200 {
		t.Fatalf("app.js: %d", w.Code)
	}
}

func TestPanelFlow(t *testing.T) {
	a, h := newTest(t)
	host := "127.0.0.1:8112"
	w := do(h, "GET", "/api/config", "", false, host)
	var c config.Config
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || len(c.Rules) == 0 {
		t.Fatalf("config: %v", err)
	}
	// test-fire works in mock mode
	if w := do(h, "POST", "/api/test", `{"id":"kill-ground"}`, true, host); w.Code != 200 || !strings.Contains(w.Body.String(), `"sent":true`) {
		t.Fatalf("test: %d %s", w.Code, w.Body)
	}
	if last, ok := a.mock.Last(); !ok || last.Command != "Pattern" {
		t.Fatalf("mock got %+v", last)
	}
	// bad config is rejected and not applied
	c.Settings.Cap = 3
	b, _ := json.Marshal(c)
	if w := do(h, "PUT", "/api/config", string(b), true, host); w.Code != 400 {
		t.Fatalf("cap 3 must fail: %d", w.Code)
	}
	c.Settings.Cap = 0.25
	c.WT.Nickname = "PlayerOne"
	c.Rules = append(c.Rules, rules.Rule{ID: "x", Event: "kill", Priority: 99, Enabled: true,
		Action: rules.Action{Type: "function", Function: "Rotate", Strength: 1, DurationSec: 2}})
	b, _ = json.Marshal(c)
	if w := do(h, "PUT", "/api/config", string(b), true, host); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if got, _ := config.Load(a.Path); got.WT.Nickname != "PlayerOne" || got.Settings.Cap != 0.25 {
		t.Fatalf("not saved to disk: %+v", got.WT)
	}
	// simulate goes through the new rule and the cap: Rotate 1.0 * 0.7 capped 0.25 -> 5/20
	if w := do(h, "POST", "/api/simulate", `{"type":"kill","target":"ground","streak":1}`, true, host); !strings.Contains(w.Body.String(), "Rotate:5") {
		t.Fatalf("simulate: %s", w.Body)
	}
	// panic stop latches
	do(h, "POST", "/api/stop", "", true, host)
	if last, _ := a.mock.Last(); last.Action != "Stop" {
		t.Fatalf("stop not sent: %+v", last)
	}
	if w := do(h, "POST", "/api/simulate", `{"type":"death"}`, true, host); strings.Contains(w.Body.String(), `"sent":true`) {
		t.Fatal("sent while stopped")
	}
	do(h, "POST", "/api/arm", "", true, host)
	if w := do(h, "POST", "/api/simulate", `{"type":"death"}`, true, host); !strings.Contains(w.Body.String(), `"sent":true`) {
		t.Fatalf("after arm: %s", w.Body)
	}
	if len(a.Logs()) == 0 {
		t.Fatal("log empty")
	}
}

func req(h http.Handler, method, path string, hdr map[string]string, host string) int {
	r := httptest.NewRequest(method, path, strings.NewReader(""))
	r.Host = host
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestGuardCSRF(t *testing.T) {
	_, h := newTest(t)
	host := "127.0.0.1:8112"
	x := "X-Love-Thunder"
	cases := []struct {
		name   string
		method string
		hdr    map[string]string
		host   string
		want   int
	}{
		{"same-origin write", "POST", map[string]string{x: "1", "Origin": "http://127.0.0.1:8112", "Sec-Fetch-Site": "same-origin"}, host, 200},
		{"write without origin (curl)", "POST", map[string]string{x: "1"}, host, 200},
		{"foreign origin", "POST", map[string]string{x: "1", "Origin": "http://evil.example"}, host, 403},
		{"null origin", "POST", map[string]string{x: "1", "Origin": "null"}, host, 403},
		{"other port origin", "POST", map[string]string{x: "1", "Origin": "http://127.0.0.1:9999"}, host, 403},
		{"https origin", "POST", map[string]string{x: "1", "Origin": "https://127.0.0.1:8112"}, host, 403},
		{"cross-site fetch", "POST", map[string]string{x: "1", "Sec-Fetch-Site": "cross-site"}, host, 403},
		{"same-site fetch", "POST", map[string]string{x: "1", "Sec-Fetch-Site": "same-site"}, host, 403},
		{"cross-site read", "GET", map[string]string{"Sec-Fetch-Site": "cross-site"}, host, 403},
		{"rebinding host", "POST", map[string]string{x: "1"}, "attacker.example:8112", 403},
		{"lan ip host on loopback bind", "GET", nil, "192.168.1.5:8112", 403},
		{"header value must be 1", "POST", map[string]string{x: "yes"}, host, 403},
	}
	for _, c := range cases {
		if got := req(h, c.method, "/api/arm", c.hdr, c.host); c.method == "GET" {
			if got2 := req(h, "GET", "/api/status", c.hdr, c.host); got2 != c.want {
				t.Errorf("%s: got %d want %d", c.name, got2, c.want)
			}
		} else if got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
	// a cross-site page may still load static files (they hold nothing private)
	if got := req(h, "GET", "/style.css", map[string]string{"Sec-Fetch-Site": "cross-site"}, host); got != 200 {
		t.Errorf("static: %d", got)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = host
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers missing: %v", w.Header())
	}
}

func TestGuardNonLoopbackBind(t *testing.T) {
	a, h := newTest(t)
	a.SetBind("0.0.0.0")
	if got := req(h, "GET", "/api/status", nil, "192.168.1.5:8112"); got != 200 {
		t.Errorf("IP literal host on LAN bind: %d", got)
	}
	if got := req(h, "GET", "/api/status", nil, "evil.example:8112"); got != 403 {
		t.Errorf("name host on LAN bind must still be refused: %d", got)
	}
	if got := req(h, "POST", "/api/arm", map[string]string{"X-Love-Thunder": "1", "Origin": "http://192.168.1.5:8112"}, "192.168.1.5:8112"); got != 200 {
		t.Errorf("same-origin LAN write: %d", got)
	}
}

func TestNoSecretsInResponses(t *testing.T) {
	a, h := newTest(t)
	a.Logf("error", "lovense said token=abc123XYZ")
	for _, p := range []string{"/api/status", "/api/config", "/api/log", "/api/meta"} {
		w := do(h, "GET", p, "", false, "127.0.0.1:8112")
		if w.Code != 200 {
			t.Fatalf("%s: %d", p, w.Code)
		}
		if strings.Contains(w.Body.String(), "abc123XYZ") || strings.Contains(strings.ToLower(w.Body.String()), `"token"`) {
			t.Errorf("%s leaks a token: %s", p, w.Body)
		}
	}
}

type fakeAutostart struct{ on bool }

func (f *fakeAutostart) Enabled() (bool, error) { return f.on, nil }
func (f *fakeAutostart) Set(on bool) error      { f.on = on; return nil }
func (f *fakeAutostart) Method() string         { return "fake" }

func TestAutostartAPI(t *testing.T) {
	a, h := newTest(t)
	host := "127.0.0.1:8112"
	if w := do(h, "GET", "/api/autostart", "", false, host); !strings.Contains(w.Body.String(), `"supported":false`) {
		t.Fatalf("no manager: %s", w.Body)
	}
	if w := do(h, "PUT", "/api/autostart", `{"enabled":true}`, true, host); w.Code != 502 {
		t.Fatalf("unsupported set: %d", w.Code)
	}
	f := &fakeAutostart{}
	a.Autostart = f
	if w := do(h, "PUT", "/api/autostart", `{"enabled":true}`, false, host); w.Code != 403 || f.on {
		t.Fatal("autostart change without the CSRF header")
	}
	if w := do(h, "PUT", "/api/autostart", `{"enabled":true}`, true, host); w.Code != 200 || !f.on || !strings.Contains(w.Body.String(), `"enabled":true`) {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
}

func TestNotice(t *testing.T) {
	a, h := newTest(t)
	host := "127.0.0.1:8112"
	if a.NoticeAccepted() || !strings.Contains(do(h, "GET", "/api/status", "", false, host).Body.String(), `"notice":false`) {
		t.Fatal("notice accepted on a fresh start")
	}
	if w := do(h, "POST", "/api/notice", `{"accept":true}`, true, host); w.Code != 400 || a.NoticeAccepted() {
		t.Fatal("accepted without the 18+ box")
	}
	if w := do(h, "POST", "/api/notice", `{"adult":true,"accept":true}`, true, host); w.Code != 200 || !a.NoticeAccepted() {
		t.Fatalf("accept: %d %s", w.Code, w.Body)
	}
	if w := do(h, "GET", "/", "", false, host); !strings.Contains(w.Body.String(), "Not affiliated with or endorsed by Gaijin Entertainment") {
		t.Fatal("panel footer has no disclaimer")
	}
}

func TestUpdateAPI(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v9.9.9","html_url":"https://github.com/me/LoveThunder/releases/tag/v9.9.9"}`))
	}))
	defer gh.Close()
	a, h := newTest(t)
	host := "127.0.0.1:8112"
	if !a.Config().UpdateCheck {
		t.Fatal("update check must be on by default")
	}
	a.Updater.API, a.Updater.Current = gh.URL, "v1.0.0"
	c := a.Config()
	c.UpdateRepo = "bad repo"
	b, _ := json.Marshal(c)
	if w := do(h, "PUT", "/api/config", string(b), true, host); w.Code != 400 {
		t.Fatalf("bad repo accepted: %d", w.Code)
	}
	c.UpdateRepo = "me/LoveThunder"
	b, _ = json.Marshal(c)
	if w := do(h, "PUT", "/api/config", string(b), true, host); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if w := do(h, "POST", "/api/update/check", "", false, host); w.Code != 403 {
		t.Fatal("check without CSRF header")
	}
	if w := do(h, "POST", "/api/update/check", "", true, host); !strings.Contains(w.Body.String(), `"available":true`) {
		t.Fatalf("check: %s", w.Body)
	}
	if w := do(h, "GET", "/api/status", "", false, host); !strings.Contains(w.Body.String(), `"latest":"v9.9.9"`) {
		t.Fatalf("status: %s", w.Body)
	}
}

func TestDiagnostics(t *testing.T) {
	game := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/map_info.json" {
			w.Write([]byte(`{"valid":false}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer game.Close()
	a, h := newTest(t)
	host := "127.0.0.1:8112"
	_, port, _ := net.SplitHostPort(game.Listener.Addr().String())
	c := a.Config()
	c.WT.Nickname = "PlayerOne"
	c.WT.Port, _ = strconv.Atoi(port)
	c.Lovense.Host = "192.168.1.50"
	c.Settings.Toys = []string{"f0e1d2c3b4a5"} // selected but offline
	b, _ := json.Marshal(c)
	if w := do(h, "PUT", "/api/config", string(b), true, host); w.Code != 200 {
		t.Fatal(w.Body)
	}
	a.Poller.Out = nil
	a.Poller.Poll(context.Background())
	a.mu.Lock()
	a.lov = LovenseStatus{Mode: "local", URL: "https://192-168-1-50.lovense.club:30010", OK: true,
		Toys: []lovense.Toy{{ID: "c4a1b2c3d4e5", Name: "lush", Connected: true}}}
	a.mu.Unlock()
	a.LogLines = func() []string {
		return []string{"2026/12/06 info: PlayerOne joined from 192.168.1.50",
			"2026/12/06 event: kill - Bob_Builder (KV-2) shot down =RIV= Rival99 (IL-2)",
			`2026/12/06 lovense {"command":"Function","toy":"0a1b2c3d4e5f"} -> HTTP 200`}
	}
	a.Simulate(wt.Event{Type: "kill", Target: "ground", Text: "PlayerOne destroyed T-34"})
	a.Simulate(wt.Event{Type: "death", Text: "=SQD= Enemy_5 (SU-152) destroyed PlayerOne (Tiger H1)"})

	w := do(h, "GET", "/api/diagnostics", "", false, host)
	var d Diagnostics
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || d.Version == "" || d.OS == "" || !d.WT.Connected ||
		d.WTLast["/map_info.json"].Body == "" || d.Engine.Rules == 0 || len(d.Lovense.Toys) != 1 {
		t.Fatalf("json report: %v %+v", err, d)
	}
	full := do(h, "GET", "/api/diagnostics?format=text&redact=0", "", false, host).Body.String()
	if !strings.Contains(full, "PlayerOne") {
		t.Fatal("unredacted text should be complete")
	}
	red := do(h, "GET", "/api/diagnostics?format=text", "", false, host).Body.String()
	for _, bad := range []string{"PlayerOne", "192.168.1.50", "192-168-1-50", "c4a1b2c3d4e5", "f0e1d2c3b4a5",
		"0a1b2c3d4e5f", "Enemy_5", "SQD", "Bob_Builder", "Rival99", "RIV"} {
		if strings.Contains(red, bad) {
			t.Errorf("redacted report still has %q", bad)
		}
	}
	for _, want := range []string{"War Thunder 8111: reachable", "/map_info.json", "rule engine", "<toy1>", "app log", "panel log", "<nickname> destroyed", "<player> (SU-152) destroyed", "(KV-2) shot down <player> (IL-2)"} {
		if !strings.Contains(red, want) {
			t.Errorf("redacted report lacks %q", want)
		}
	}
	if w := do(h, "GET", "/diagnostics.html", "", false, host); w.Code != 200 || !strings.Contains(w.Body.String(), "Copy diagnostics") {
		t.Fatalf("diagnostics page: %d", w.Code)
	}
}

func TestVerboseToggle(t *testing.T) {
	a, h := newTest(t)
	defer logx.SetVerbose(false)
	c := a.Config()
	c.VerboseLog = true
	b, _ := json.Marshal(c)
	if w := do(h, "PUT", "/api/config", string(b), true, "127.0.0.1:8112"); w.Code != 200 || !logx.Verbose() {
		t.Fatal("verbose not applied")
	}
	c.VerboseLog = false
	b, _ = json.Marshal(c)
	do(h, "PUT", "/api/config", string(b), true, "127.0.0.1:8112")
	if logx.Verbose() {
		t.Fatal("verbose not turned off")
	}
}

func TestRunStopsLastAndLatches(t *testing.T) {
	a, _ := newTest(t)
	a.Poller.BaseURL = func() string { return "http://127.0.0.1:1" }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	cancel()
	<-done
	if last, ok := a.mock.Last(); !ok || last.Action != "Stop" {
		t.Fatalf("last command %+v, want Stop", last)
	}
	if o := a.Simulate(wt.Event{Type: "death"}); o.Sent {
		t.Fatal("a command was sent after the final Stop")
	}
}

// switching to dry-run must stop the real toy first, not the mock
func TestDryRunSwitchStopsRealToy(t *testing.T) {
	var mu sync.Mutex
	var got []string
	toy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, string(b))
		mu.Unlock()
		w.Write([]byte(`{"code":200,"type":"OK"}`))
	}))
	defer toy.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(toy.URL, "http://"))
	a, _ := newTest(t)
	a.ForceMock = false
	c := a.Config()
	c.Lovense = config.Lovense{Host: host, Port: mustAtoi(t, port), HTTPS: false, Mock: false}
	if err := a.SetConfig(c); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got = nil
	mu.Unlock()
	c.Lovense.Mock = true
	if err := a.SetConfig(c); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || !strings.Contains(got[0], "Stop") {
		t.Fatalf("real toy got %q, want one Stop", got)
	}
	if a.Engine.Client() != lovense.Client(a.mock) {
		t.Fatal("not switched to the mock")
	}
}

func mustAtoi(t *testing.T, s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSetConfigNotAppliedWhenSaveFails(t *testing.T) {
	a, _ := newTest(t)
	c := a.Config()
	c.Settings.Cap = 0.11
	a.Path = filepath.Join(t.TempDir(), "missing-dir-is-a-file")
	if err := os.WriteFile(a.Path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	a.Path = filepath.Join(a.Path, "c.json") // parent is a file: save fails
	if err := a.SetConfig(c); err == nil {
		t.Fatal("want a save error")
	}
	if a.Engine.Settings().Cap == 0.11 {
		t.Fatal("settings applied although the save failed")
	}
}

func TestSetConfigConcurrent(t *testing.T) {
	a, _ := newTest(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c := a.Config()
			c.Settings.Cap = float64(i) / 10
			if err := a.SetConfig(c); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	got, err := config.Load(a.Path)
	if err != nil || got.Settings.Cap != a.Engine.Settings().Cap {
		t.Fatalf("disk cap %v, live cap %v (%v)", got.Settings.Cap, a.Engine.Settings().Cap, err)
	}
}

func TestRedactPlayersInHudBody(t *testing.T) {
	body := `/hudmsg: {"damage":[{"id":3,"msg":"=AB= Foe_One (T-34) destroyed Ally2 (Tiger H1)","time":5},{"id":4,"msg":"Me (Tiger H1) shot down Foe_Two (IL-2`
	got := redactPlayers(body, "Me")
	for _, bad := range []string{"Foe_One", "=AB=", "Ally2", "Foe_Two"} {
		if strings.Contains(got, bad) {
			t.Errorf("still has %q: %s", bad, got)
		}
	}
	if !strings.Contains(got, "Me (Tiger H1)") || !strings.Contains(got, "(T-34) destroyed") {
		t.Errorf("redacted too much: %s", got)
	}
}

func TestHints(t *testing.T) {
	if h := hints(wt.Status{Connected: true, HudLines: 12, HudParsed: 0}, "Me", ""); len(h) != 1 || !strings.Contains(h[0], "every game language") {
		t.Fatalf("want the unknown-phrases hint, got %q", h)
	}
	if h := hints(wt.Status{Connected: true, HudLines: 12, HudParsed: 0}, "Me", "German"); len(h) != 1 || !strings.Contains(h[0], "set to German") {
		t.Fatalf("want the language setting hint, got %q", h)
	}
	for _, h := range hints(wt.Status{Connected: true, HudLines: 12, HudParsed: 0}, "Me", "") {
		if strings.Contains(h, "English") {
			t.Fatalf("hint still asks for English: %q", h)
		}
	}
	if h := hints(wt.Status{Connected: true, HudLines: 12, HudParsed: 3}, "Me", ""); len(h) != 0 {
		t.Fatalf("no hint expected, got %q", h)
	}
	if h := hints(wt.Status{Connected: true}, "", ""); len(h) != 1 || !strings.Contains(h[0], "nickname") {
		t.Fatalf("want the nickname hint, got %q", h)
	}
}

func TestQuitEndpoint(t *testing.T) {
	a, h := newTest(t)
	host := "127.0.0.1:8112"
	if w := do(h, "POST", "/api/quit", "", true, host); w.Code != http.StatusNotImplemented {
		t.Fatalf("without a quit func: %d", w.Code)
	}
	called := make(chan struct{}, 1)
	a.QuitFunc = func() { called <- struct{}{} }
	if w := do(h, "POST", "/api/quit", "", false, host); w.Code != 403 {
		t.Fatalf("quit without the header must be refused: %d", w.Code)
	}
	if w := do(h, "POST", "/api/quit", "", true, host); w.Code != 200 {
		t.Fatalf("quit: %d", w.Code)
	}
	<-called
}

func TestRedactPlayersWholeName(t *testing.T) {
	body := "/hudmsg: {\"damage\":[{\"id\":5,\"msg\":\"=TAG= Enemy 50 győzelem kitüntetést kapott.\"}," +
		"{\"id\":6,\"msg\":\"-SQD-\\u00a0Foe_Three\\u00a0(T-34) destroyed Me\\u00a0(Tiger H1)\"}]}\n" +
		"event - [ZZ] ⋇ Foe_Four (IL-2) shot down Me (Bf 109)\n"
	got := redactPlayers(body, "Me")
	for _, bad := range []string{"=TAG=", "Enemy", "-SQD-", "Foe_Three", "[ZZ]", "Foe_Four"} {
		if strings.Contains(got, bad) {
			t.Errorf("still has %q: %s", bad, got)
		}
	}
	if !strings.Contains(got, "50 győzelem") || !strings.Contains(got, "Me\\u00a0(Tiger H1)") {
		t.Errorf("redacted too much: %s", got)
	}
}

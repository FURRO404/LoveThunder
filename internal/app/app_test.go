package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"lovethunder/internal/config"
	"lovethunder/internal/rules"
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

package update

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lovethunder/internal/state"
)

type fakeGitHub struct {
	hits  atomic.Int32
	body  string
	code  int
	agent atomic.Value
	path  atomic.Value
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hits.Add(1)
	f.agent.Store(r.UserAgent() + "|" + r.Header.Get("Cookie") + "|" + r.URL.RawQuery)
	f.path.Store(r.URL.Path)
	if f.code != 0 {
		w.WriteHeader(f.code)
	}
	io.WriteString(w, f.body)
}

func rig(t *testing.T, current string) (*Checker, *fakeGitHub, *time.Time, *bool) {
	f := &fakeGitHub{body: `{"tag_name":"v1.2.0","html_url":"https://github.com/me/LoveThunder/releases/tag/v1.2.0"}`}
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	on := true
	st := &state.Store{}
	c := &Checker{Current: current, API: ts.URL, Repo: func() string { return "me/LoveThunder" },
		Enabled: func() bool { return on }, Store: func() *state.Store { return st }, Now: func() time.Time { return now }}
	return c, f, &now, &on
}

func TestCheckOncePerDay(t *testing.T) {
	c, f, now, on := rig(t, "v1.1.0")
	var notified []Result
	c.Notify = func(r Result) { notified = append(notified, r) }
	if !c.Due() {
		t.Fatal("never checked: must be due")
	}
	r, err := c.Check(context.Background())
	if err != nil || !r.Available || r.Latest != "v1.2.0" || r.URL != "https://github.com/me/LoveThunder/releases/tag/v1.2.0" {
		t.Fatalf("check: %+v %v", r, err)
	}
	if p := f.path.Load().(string); p != "/repos/me/LoveThunder/releases/latest" {
		t.Fatalf("path %s", p)
	}
	if a := f.agent.Load().(string); a != "LoveThunder-update-check||" {
		t.Fatalf("request carries more than it should: %q", a)
	}
	if len(notified) != 1 {
		t.Fatalf("notified %d times", len(notified))
	}
	if c.Due() {
		t.Fatal("due again right after a check")
	}
	*now = now.Add(23 * time.Hour)
	if c.Due() {
		t.Fatal("due after 23 h")
	}
	*now = now.Add(time.Hour)
	if !c.Due() {
		t.Fatal("not due after 24 h")
	}
	c.Check(context.Background())
	if len(notified) != 1 {
		t.Fatal("same version notified twice")
	}
	if got := c.Status(); !got.Available || got.Latest != "v1.2.0" {
		t.Fatalf("status from store: %+v", got)
	}
	*on = false
	*now = now.Add(48 * time.Hour)
	if c.Due() {
		t.Fatal("due while turned off")
	}
	if f.hits.Load() != 2 {
		t.Fatalf("hits %d", f.hits.Load())
	}
}

func TestCheckErrorsAndEdges(t *testing.T) {
	c, f, _, _ := rig(t, "v1.2.0")
	if r, _ := c.Check(context.Background()); r.Available {
		t.Fatal("same version is not an update")
	}
	f.code, f.body = 404, `{"message":"Not Found"}`
	if _, err := c.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "no releases") {
		t.Fatalf("404: %v", err)
	}
	if c.Due() {
		t.Fatal("an error must still wait a day")
	}
	f.code, f.body = 0, `{"tag_name":"v9.0.0","html_url":"https://evil.example/x"}`
	r, _ := c.Check(context.Background())
	if r.URL != "https://github.com/me/LoveThunder/releases/tag/v9.0.0" {
		t.Fatalf("foreign html_url used: %s", r.URL)
	}
	f.body = `{"tag_name":"nightly"}`
	if _, err := c.Check(context.Background()); err == nil {
		t.Fatal("non-version tag accepted")
	}

	dev, f2, _, _ := rig(t, "dev")
	if r, err := dev.Check(context.Background()); err != nil || r.Available {
		t.Fatalf("dev build must not nag: %+v %v", r, err)
	}
	_ = f2

	ph, f3, _, _ := rig(t, "v1.0.0")
	ph.Repo = func() string { return "owner/LoveThunder" } // the old placeholder
	if ph.Due() {
		t.Fatal("placeholder repo must never be due")
	}
	if _, err := ph.Check(context.Background()); err == nil || f3.hits.Load() != 0 {
		t.Fatal("placeholder repo was queried")
	}
	ph.Repo = func() string { return "../../evil" }
	if _, err := ph.Check(context.Background()); err == nil || f3.hits.Load() != 0 {
		t.Fatal("bad repo name was queried")
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		l, c string
		want bool
	}{
		{"v1.2.0", "v1.1.9", true}, {"1.10.0", "1.9.0", true}, {"v1.2", "v1.2.0", false},
		{"v1.2.0", "v1.2.0-rc1", true}, {"v1.2.0-rc1", "v1.2.0", false}, {"v2.0.0", "dev", false},
		{"garbage", "v1.0.0", false}, {"v1.0.0", "v1.0.1", false},
	} {
		if got := Newer(c.l, c.c); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.l, c.c, got)
		}
	}
	if !ValidRepo(DefaultRepo) || !ValidRepo("me/LoveThunder") || ValidRepo("me") || ValidRepo("a/b/c") || ValidRepo("../x") || ValidRepo("me/..") {
		t.Error("ValidRepo")
	}
}

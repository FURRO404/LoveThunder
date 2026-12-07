package instance

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test binary act as a second process that tries the lock.
func TestMain(m *testing.M) {
	if p := os.Getenv("LT_LOCK_CHILD"); p != "" {
		l, err := Acquire(p)
		if errors.Is(err, ErrRunning) {
			os.Exit(3)
		}
		if err != nil {
			os.Exit(2)
		}
		l.Release()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func child(t *testing.T, lock string) int {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "LT_LOCK_CHILD="+lock)
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0
}

func TestLock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", "instance.lock")
	l, err := Acquire(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(p); !errors.Is(err, ErrRunning) {
		t.Fatalf("second Acquire in process: %v", err)
	}
	if code := child(t, p); code != 3 {
		t.Fatalf("other process got the lock (exit %d)", code)
	}
	l.Release()
	if code := child(t, p); code != 0 {
		t.Fatalf("lock not free after release (exit %d)", code)
	}
	l2, err := Acquire(p)
	if err != nil {
		t.Fatal(err)
	}
	l2.Release()
}

func TestHandoff(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/status" {
			io.WriteString(w, `{"version":"1.0.0"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	url := ts.URL + "/"
	info := filepath.Join(t.TempDir(), "instance.json")
	if err := WriteInfo(info, Info{PID: 1, URL: url}); err != nil {
		t.Fatal(err)
	}
	var opened string
	if err := Handoff(info, time.Second, func(u string) { opened = u }); err != nil || opened != url {
		t.Fatalf("handoff: %v %q", err, opened)
	}
	// something else on the port: not a Love Thunder panel
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "{}") }))
	defer other.Close()
	WriteInfo(info, Info{URL: other.URL + "/"})
	opened = ""
	if err := Handoff(info, 300*time.Millisecond, func(u string) { opened = u }); err == nil || opened != "" {
		t.Fatalf("opened a foreign server: %v %q", err, opened)
	}
	// never open a non-local URL from the info file
	if Probe("http://example.com/") || Probe("file:///etc/passwd") {
		t.Fatal("non-local URL accepted")
	}
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Skip("httptest not on 127.0.0.1")
	}
}

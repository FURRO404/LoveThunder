package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// End-to-end: build the binary, run it on a private DBus session bus with a fake tray
// host and a fake Lovense API, and check that tray Quit (or SIGTERM when headless)
// sends Stop to the toy before the process exits.

type fakeToy struct {
	mu   sync.Mutex
	cmds []map[string]any
}

func (f *fakeToy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var c map[string]any
	json.NewDecoder(r.Body).Decode(&c)
	f.mu.Lock()
	f.cmds = append(f.cmds, c)
	f.mu.Unlock()
	io.WriteString(w, `{"code":200,"type":"OK","data":{"toys":"{}"}}`)
}

func (f *fakeToy) last() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.cmds) == 0 {
		return nil
	}
	return f.cmds[len(f.cmds)-1]
}

type watcher struct{ reg chan string }

func (w *watcher) RegisterStatusNotifierItem(sender dbus.Sender, path string) *dbus.Error {
	w.reg <- string(sender)
	return nil
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

type rig struct {
	bin, cfg, busAddr string
	dir               string // fake XDG dirs and a fake xdg-open live here
	toy               *fakeToy
}

// env keeps the app out of the real user dirs and records browser opens.
func (r *rig) env() []string {
	return append(os.Environ(), "DBUS_SESSION_BUS_ADDRESS="+r.busAddr,
		"XDG_CONFIG_HOME="+filepath.Join(r.dir, "config"), "XDG_STATE_HOME="+filepath.Join(r.dir, "state"),
		"PATH="+filepath.Join(r.dir, "fakebin")+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// opened waits a little for the fake xdg-open (started, not waited for) to write.
func (r *rig) opened() string {
	for i := 0; i < 30; i++ {
		if b, _ := os.ReadFile(filepath.Join(r.dir, "opened")); len(b) > 0 {
			return strings.TrimSpace(string(b))
		}
		time.Sleep(100 * time.Millisecond)
	}
	return ""
}

func setup(t *testing.T) *rig {
	if testing.Short() {
		t.Skip("end-to-end test")
	}
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("dbus-daemon not installed")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not in PATH")
	}
	dir := t.TempDir()
	r := &rig{bin: filepath.Join(dir, "lovethunder"), cfg: filepath.Join(dir, "config.json"), dir: dir, toy: &fakeToy{}}
	os.MkdirAll(filepath.Join(dir, "fakebin"), 0o755)
	fake := "#!/bin/sh\necho \"$1\" >> '" + filepath.Join(dir, "opened") + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "fakebin", "xdg-open"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(goBin, "build", "-o", r.bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	ts := httptest.NewServer(r.toy)
	t.Cleanup(ts.Close)
	toyPort := ts.Listener.Addr().(*net.TCPAddr).Port
	cfg := fmt.Sprintf(`{"panelPort":%d,"wt":{"host":"127.0.0.1","port":%d},
		"lovense":{"host":"127.0.0.1","port":%d,"https":false,"mock":false}}`, freePort(t), freePort(t), toyPort)
	if err := os.WriteFile(r.cfg, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	bus := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")
	out, _ := bus.StdoutPipe()
	if err := bus.Start(); err != nil {
		t.Skipf("dbus-daemon: %v", err)
	}
	t.Cleanup(func() { bus.Process.Kill(); bus.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	r.busAddr = strings.TrimSpace(addr)
	return r
}

func (r *rig) start(t *testing.T, args ...string) (*exec.Cmd, chan error, *strings.Builder) {
	r.toy.mu.Lock()
	r.toy.cmds = nil
	r.toy.mu.Unlock()
	cmd := exec.Command(r.bin, append([]string{"-config", r.cfg}, args...)...)
	cmd.Env = r.env()
	var logs strings.Builder
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		cmd.Process.Kill()
		if t.Failed() {
			t.Logf("app output:\n%s", logs.String())
		}
	})
	return cmd, exited, &logs
}

func (r *rig) waitStop(t *testing.T, exited chan error) {
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("app did not exit")
	}
	if c := r.toy.last(); c == nil || c["action"] != "Stop" {
		t.Fatalf("last toy command = %v, want Stop", c)
	}
}

func TestTrayQuitStopsToy(t *testing.T) {
	r := setup(t)
	host, err := dbus.Connect(r.busAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	w := &watcher{reg: make(chan string, 4)}
	host.Export(w, "/StatusNotifierWatcher", "org.kde.StatusNotifierWatcher")
	if _, err := host.RequestName("org.kde.StatusNotifierWatcher", dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}

	_, exited, _ := r.start(t)
	var sender string
	select {
	case sender = <-w.reg:
	case err := <-exited:
		t.Fatalf("app exited early: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("app did not show a tray icon")
	}

	menu := host.Object(sender, "/StatusNotifierItem/menu")
	var rev uint32
	var root []any
	if err := menu.Call("com.canonical.dbusmenu.GetLayout", 0, int32(0), int32(-1), []string{}).Store(&rev, &root); err != nil {
		t.Fatal(err)
	}
	quitID := int32(-1)
	for _, c := range root[2].([]dbus.Variant) {
		item := c.Value().([]any)
		if l, ok := item[1].(map[string]dbus.Variant)["label"]; ok && l.Value() == "Quit" {
			quitID = item[0].(int32)
		}
	}
	if quitID < 0 {
		t.Fatal("no Quit item")
	}
	if err := menu.Call("com.canonical.dbusmenu.Event", 0, quitID, "clicked", dbus.MakeVariant(int32(0)), uint32(0)).Err; err != nil {
		t.Fatal(err)
	}
	r.waitStop(t, exited)
}

func TestHeadlessFallback(t *testing.T) {
	r := setup(t) // bus without a tray host
	for _, args := range [][]string{{"-no-tray"}, nil} {
		cmd, exited, logs := r.start(t, args...)
		wait := 2 * time.Second
		if args == nil {
			wait += trayWait // it waits for a tray host first
		}
		select {
		case err := <-exited:
			t.Fatalf("%v: app exited early: %v", args, err)
		case <-time.After(wait):
		}
		cmd.Process.Signal(syscall.SIGTERM)
		r.waitStop(t, exited)
		if got := strings.Contains(logs.String(), "running headless"); got != (args == nil) {
			t.Errorf("%v: headless fallback logged = %v\n%s", args, got, logs.String())
		}
	}
}

func TestSecondLaunchOpensPanel(t *testing.T) {
	r := setup(t)
	first, exited, _ := r.start(t, "-no-tray")
	info := filepath.Join(r.dir, "state", "LoveThunder", "instance.json")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(info); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first copy did not publish instance.json")
		}
		time.Sleep(100 * time.Millisecond)
	}

	second := exec.Command(r.bin, "-config", r.cfg, "-no-tray")
	second.Env = r.env()
	done := make(chan error, 1)
	var out strings.Builder
	second.Stdout, second.Stderr = &out, &out
	if err := second.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- second.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("second launch: %v\n%s", err, out.String())
		}
	case <-time.After(10 * time.Second):
		second.Process.Kill()
		t.Fatal("second launch kept running")
	}
	if got := r.opened(); !strings.HasPrefix(got, "http://127.0.0.1:") {
		t.Fatalf("second launch opened %q\n%s", got, out.String())
	}
	logFile := filepath.Join(r.dir, "state", "LoveThunder", "logs", "lovethunder.log")
	if b, _ := os.ReadFile(logFile); strings.Contains(string(b), "already running") {
		t.Fatalf("the second launch wrote to the running copy's log:\n%s", b)
	}
	select {
	case err := <-exited:
		t.Fatalf("first copy died: %v", err)
	default:
	}
	first.Process.Signal(syscall.SIGTERM)
	r.waitStop(t, exited)
	if _, err := os.Stat(info); !os.IsNotExist(err) {
		t.Error("instance.json left behind after exit")
	}
}

func TestDiagnoseFlag(t *testing.T) {
	r := setup(t)
	// no running copy: one-off check, read only
	cmd := exec.Command(r.bin, "-config", r.cfg, "-diagnose")
	cmd.Env = r.env()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("-diagnose: %v\n%s", err, out)
	}
	s := string(out)
	for _, want := range []string{"Love Thunder diagnostics", "not running", "War Thunder 8111: not reachable (game not running", "rule engine", "== paths"} {
		if !strings.Contains(s, want) {
			t.Errorf("report lacks %q:\n%s", want, s)
		}
	}
	if c := r.toy.last(); c != nil && c["command"] != "GetToys" {
		t.Fatalf("-diagnose sent a toy command: %v", c)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "state", "LoveThunder", "instance.lock")); !os.IsNotExist(err) {
		t.Error("-diagnose must not take the lock")
	}

	// with a running copy: ask it, and its log file exists
	first, exited, _ := r.start(t, "-no-tray", "-verbose")
	info := filepath.Join(r.dir, "state", "LoveThunder", "instance.json")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(info); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("no instance.json")
		}
	}
	cmd = exec.Command(r.bin, "-diagnose")
	cmd.Env = r.env()
	out, err = cmd.Output()
	if err != nil || !strings.Contains(string(out), "from the running copy") || !strings.Contains(string(out), "verbose   true") {
		t.Fatalf("-diagnose with a running copy: %v\n%s", err, out)
	}
	logFile := filepath.Join(r.dir, "state", "LoveThunder", "logs", "lovethunder.log")
	if b, err := os.ReadFile(logFile); err != nil || !strings.Contains(string(b), "started, panel at") {
		t.Fatalf("log file: %v\n%s", err, b)
	}
	first.Process.Signal(syscall.SIGTERM)
	r.waitStop(t, exited)
}

func (r *rig) waitInfo(t *testing.T) {
	info := filepath.Join(r.dir, "state", "LoveThunder", "instance.json")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(info); err == nil {
			return
		}
		if time.Now().After(end) {
			t.Fatal("no instance.json")
		}
	}
}

func TestSIGHUPStopsToy(t *testing.T) {
	r := setup(t)
	cmd, exited, _ := r.start(t, "-no-tray")
	r.waitInfo(t)
	cmd.Process.Signal(syscall.SIGHUP)
	r.waitStop(t, exited)
}

// -quit (the uninstaller's graceful path) stops the running copy through /api/quit
func TestQuitFlagStopsRunningCopy(t *testing.T) {
	r := setup(t)
	_, exited, _ := r.start(t, "-no-tray")
	r.waitInfo(t)
	q := exec.Command(r.bin, "-quit")
	q.Env = r.env()
	if out, err := q.CombinedOutput(); err != nil || !strings.Contains(string(out), "stopped") {
		t.Fatalf("-quit: %v\n%s", err, out)
	}
	r.waitStop(t, exited)
	q = exec.Command(r.bin, "-quit")
	q.Env = r.env()
	if out, err := q.CombinedOutput(); err != nil || !strings.Contains(string(out), "not running") {
		t.Fatalf("-quit with nothing running: %v\n%s", err, out)
	}
}

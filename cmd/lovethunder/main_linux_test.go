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
	toy               *fakeToy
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
	r := &rig{bin: filepath.Join(dir, "lovethunder"), cfg: filepath.Join(dir, "config.json"), toy: &fakeToy{}}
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
	cmd.Env = append(os.Environ(), "DBUS_SESSION_BUS_ADDRESS="+r.busAddr)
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

package tray

import (
	"bufio"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestAvailableNoBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	err := Available(0)
	if err == nil || !strings.Contains(err.Error(), "no DBus session bus") {
		t.Fatalf("err = %v, want no session bus", err)
	}
}

func TestAvailableDeadBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+t.TempDir()+"/nobus")
	if err := Available(0); err == nil {
		t.Fatal("want an error for a bus that does not exist")
	}
}

// privateBus starts a throwaway session bus and points DBUS_SESSION_BUS_ADDRESS at it.
func privateBus(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("dbus-daemon not installed")
	}
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skipf("dbus-daemon: %v", err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	addr = strings.TrimSpace(addr)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	return addr
}

// watcher is a fake tray host: it records RegisterStatusNotifierItem calls.
type watcher struct {
	reg chan string
}

func (w *watcher) RegisterStatusNotifierItem(sender dbus.Sender, path string) *dbus.Error {
	w.reg <- string(sender) + path
	return nil
}

// visible lists the labels of the visible menu items, walking the dbusmenu layout.
func visible(v []any, out *[]string) {
	props := v[1].(map[string]dbus.Variant)
	if l, ok := props["label"]; ok {
		if vis, ok := props["visible"]; !ok || vis.Value().(bool) {
			*out = append(*out, l.Value().(string))
		}
	}
	for _, c := range v[2].([]dbus.Variant) {
		visible(c.Value().([]any), out)
	}
}

// labels maps menu labels to item ids, walking the dbusmenu layout.
func labels(v []any, out map[string]int32) {
	id := v[0].(int32)
	props := v[1].(map[string]dbus.Variant)
	if l, ok := props["label"]; ok {
		out[l.Value().(string)] = id
	}
	for _, c := range v[2].([]dbus.Variant) {
		labels(c.Value().([]any), out)
	}
}

// TestTrayOnPrivateBus runs the real tray against a fake watcher: it must register,
// open the panel on left-click and on "Open panel", and call Quit on "Quit".
func TestTrayOnPrivateBus(t *testing.T) {
	addr := privateBus(t)
	if err := Available(0); err == nil || !strings.Contains(err.Error(), "no tray host") {
		t.Fatalf("no watcher yet: err = %v", err)
	}

	host, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	w := &watcher{reg: make(chan string, 4)}
	if err := host.Export(w, "/StatusNotifierWatcher", watcherName); err != nil {
		t.Fatal(err)
	}
	if r, err := host.RequestName(watcherName, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("own watcher name: %v %v", r, err)
	}
	if err := Available(time.Second); err != nil {
		t.Fatalf("with watcher: %v", err)
	}

	opened := make(chan struct{}, 4)
	quit := make(chan struct{}, 1)
	ran := make(chan struct{})
	var loginMu sync.Mutex
	loginOn := false
	loginSet := make(chan bool, 4)
	refreshEvery = 20 * time.Millisecond
	defer func() { refreshEvery = 2 * time.Second }()
	var calls atomic.Int64
	go func() {
		Run(Options{
			Status: func() Status {
				// the status changes on every refresh, with an update out
				return Status{WTConnected: true, ToyMock: true, Toys: int(calls.Add(1)), Update: "v9.9.9"}
			},
			Open: func() { opened <- struct{}{} },
			Quit: func() { quit <- struct{}{} },
			Autostart: func() bool {
				loginMu.Lock()
				defer loginMu.Unlock()
				return loginOn
			},
			SetAutostart: func(on bool) error {
				loginMu.Lock()
				loginOn = on
				loginMu.Unlock()
				loginSet <- on
				return nil
			},
		})
		close(ran)
	}()

	var item string
	select {
	case item = <-w.reg:
	case <-time.After(5 * time.Second):
		t.Fatal("tray did not register with the watcher")
	}
	sender := item[:strings.Index(item, "/")]
	sni := host.Object(sender, "/StatusNotifierItem")

	var pix []struct {
		W, H int32
		Data []byte
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		err := sni.StoreProperty("org.kde.StatusNotifierItem.IconPixmap", &pix)
		if err == nil && len(pix) == 1 && pix[0].W == 64 && len(pix[0].Data) == 64*64*4 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("icon pixmap not set: %v", err)
		}
	}

	// left-click
	if err := sni.Call("org.kde.StatusNotifierItem.Activate", 0, int32(0), int32(0)).Err; err != nil {
		t.Fatal(err)
	}
	wait(t, opened, "left-click did not open the panel")

	menu := host.Object(sender, "/StatusNotifierItem/menu")
	var rev uint32
	var root []any
	if err := menu.Call("com.canonical.dbusmenu.GetLayout", 0, int32(0), int32(-1), []string{}).Store(&rev, &root); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int32{}
	labels(root, ids)
	for _, l := range []string{"Open panel", "War Thunder: connected", "Toy: dry-run (no toy)", AutostartLabel, "Quit",
		(Status{Update: "v9.9.9"}).UpdateLine()} {
		if _, ok := ids[l]; !ok {
			t.Errorf("menu has no %q (have %v)", l, ids)
		}
	}
	// after many refreshes the menu holds one visible update line and no extra items
	for calls.Load() < 10 {
		time.Sleep(20 * time.Millisecond)
	}
	if err := menu.Call("com.canonical.dbusmenu.GetLayout", 0, int32(0), int32(-1), []string{}).Store(&rev, &root); err != nil {
		t.Fatal(err)
	}
	var vis []string
	visible(root, &vis)
	n := 0
	for _, l := range vis {
		if strings.HasPrefix(l, "Update available") {
			n++
		}
	}
	all := map[string]int32{}
	labels(root, all)
	if n != 1 || len(all) != len(ids) {
		t.Fatalf("update lines visible %d, items %d (was %d): %v", n, len(all), len(ids), vis)
	}
	click := func(label string) {
		err := menu.Call("com.canonical.dbusmenu.Event", 0, ids[label], "clicked", dbus.MakeVariant(int32(0)), uint32(0)).Err
		if err != nil {
			t.Fatal(err)
		}
	}
	click("Open panel")
	wait(t, opened, "Open panel did nothing")
	click(AutostartLabel)
	select {
	case on := <-loginSet:
		if !on {
			t.Fatal("first click on Start at login must turn it on")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Start at login did nothing")
	}
	click("Quit")
	wait(t, quit, "Quit did nothing")

	Stop()
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}

func wait(t *testing.T, ch chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal(msg)
	}
}

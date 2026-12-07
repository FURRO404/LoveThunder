package autostart

import (
	"bufio"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakePortal answers RequestBackground like xdg-desktop-portal: it returns the request
// handle and then emits Response on it.
type fakePortal struct {
	conn  *dbus.Conn
	code  uint32
	got   chan map[string]dbus.Variant
	grant bool
}

func (f *fakePortal) RequestBackground(sender dbus.Sender, parent string, opts map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	tok, _ := opts["handle_token"].Value().(string)
	path := dbus.ObjectPath(portalPath + "/request/" + strings.ReplaceAll(strings.TrimPrefix(string(sender), ":"), ".", "_") + "/" + tok)
	f.got <- opts
	go func() {
		time.Sleep(50 * time.Millisecond)
		res := map[string]dbus.Variant{"background": dbus.MakeVariant(true), "autostart": dbus.MakeVariant(f.grant)}
		f.conn.Emit(path, "org.freedesktop.portal.Request.Response", f.code, res)
	}()
	return path, nil
}

func privateBus(t *testing.T) string {
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("dbus-daemon not installed")
	}
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Skipf("dbus-daemon: %v", err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(addr)
}

func TestPortal(t *testing.T) {
	addr := privateBus(t)
	host, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	fp := &fakePortal{conn: host, got: make(chan map[string]dbus.Variant, 4), grant: true}
	host.Export(fp, portalPath, "org.freedesktop.portal.Background")
	if _, err := host.RequestName(portalDest, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}

	p := &Portal{StateFile: filepath.Join(t.TempDir(), "autostart-portal"), Timeout: 5 * time.Second,
		Conn: func() (*dbus.Conn, error) { return dbus.Connect(addr) }}
	if on, _ := p.Enabled(); on {
		t.Fatal("on before any request")
	}
	if err := p.Set(true); err != nil {
		t.Fatal(err)
	}
	opts := <-fp.got
	if v, _ := opts["autostart"].Value().(bool); !v {
		t.Fatalf("autostart option not sent: %v", opts)
	}
	if v, _ := opts["commandline"].Value().([]string); len(v) != 1 || v[0] != "lovethunder" {
		t.Fatalf("commandline: %v", opts["commandline"])
	}
	if on, _ := p.Enabled(); !on {
		t.Fatal("not on after the portal granted it")
	}

	fp.grant = false
	if err := p.Set(false); err != nil {
		t.Fatal(err)
	}
	<-fp.got
	if on, _ := p.Enabled(); on {
		t.Fatal("still on")
	}

	fp.code = 1 // user cancelled
	if err := p.Set(true); err == nil {
		t.Fatal("cancelled request must fail")
	}
	<-fp.got
	if on, _ := p.Enabled(); on {
		t.Fatal("a refused request must not flip the state")
	}
}

package autostart

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	portalDest = "org.freedesktop.portal.Desktop"
	portalPath = "/org/freedesktop/portal/desktop"
)

// Portal asks the Background portal (Flatpak) to autostart the app.
type Portal struct {
	StateFile string                     // remembers the last answer, the sandbox cannot see the host entry
	Command   []string                   // command inside the sandbox, default ["lovethunder"]
	Timeout   time.Duration              // the portal may show a dialog; default 2 min
	Conn      func() (*dbus.Conn, error) // a private, authenticated session bus connection
}

// InFlatpak reports whether we run in a Flatpak sandbox.
func InFlatpak() bool {
	if os.Getenv("FLATPAK_ID") != "" {
		return true
	}
	_, err := os.Stat("/.flatpak-info")
	return err == nil
}

// Method describes the portal.
func (p *Portal) Method() string {
	return "Flatpak Background portal (org.freedesktop.portal.Background)"
}

// Enabled returns the last state the portal granted.
func (p *Portal) Enabled() (bool, error) {
	b, err := os.ReadFile(p.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return strings.TrimSpace(string(b)) == "1", err
}

// Set calls RequestBackground and waits for the Response signal.
func (p *Portal) Set(on bool) error {
	connect := p.Conn
	if connect == nil {
		connect = func() (*dbus.Conn, error) { return dbus.ConnectSessionBus() }
	}
	conn, err := connect()
	if err != nil {
		return fmt.Errorf("session bus: %w", err)
	}
	defer conn.Close()
	cmd := p.Command
	if len(cmd) == 0 {
		cmd = []string{"lovethunder"}
	}
	tok := make([]byte, 8)
	rand.Read(tok)
	token := "lovethunder_" + hex.EncodeToString(tok)
	sender := strings.ReplaceAll(strings.TrimPrefix(conn.Names()[0], ":"), ".", "_")
	reqPath := dbus.ObjectPath(portalPath + "/request/" + sender + "/" + token)

	if err := conn.AddMatchSignal(dbus.WithMatchObjectPath(reqPath),
		dbus.WithMatchInterface("org.freedesktop.portal.Request"), dbus.WithMatchMember("Response")); err != nil {
		return err
	}
	sig := make(chan *dbus.Signal, 4)
	conn.Signal(sig)

	opts := map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(token),
		"reason":       dbus.MakeVariant("Start Love Thunder in the background when you log in"),
		"autostart":    dbus.MakeVariant(on),
		"commandline":  dbus.MakeVariant(cmd),
	}
	var handle dbus.ObjectPath
	call := conn.Object(portalDest, portalPath).Call("org.freedesktop.portal.Background.RequestBackground", 0, "", opts)
	if err := call.Store(&handle); err != nil {
		return fmt.Errorf("Background portal: %w", err)
	}
	timeout := p.Timeout
	if timeout == 0 {
		timeout = 2 * time.Minute
	}
	deadline := time.After(timeout)
	for {
		select {
		case s := <-sig:
			if s.Path != handle && s.Path != reqPath || s.Name != "org.freedesktop.portal.Request.Response" || len(s.Body) < 2 {
				continue
			}
			code, _ := s.Body[0].(uint32)
			if code != 0 {
				return fmt.Errorf("the Background portal refused (response %d); allow Love Thunder to run in the background in your system settings", code)
			}
			granted := on
			if res, ok := s.Body[1].(map[string]dbus.Variant); ok {
				if v, ok := res["autostart"].Value().(bool); ok {
					granted = v
				}
			}
			if on && !granted {
				return errors.New("the Background portal did not allow autostart")
			}
			state := "0"
			if granted {
				state = "1"
			}
			os.MkdirAll(filepath.Dir(p.StateFile), 0o700)
			return os.WriteFile(p.StateFile, []byte(state), 0o600)
		case <-deadline:
			return errors.New("no answer from the Background portal")
		}
	}
}

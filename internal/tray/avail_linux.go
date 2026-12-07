package tray

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/godbus/dbus/v5"
)

const watcherName = "org.kde.StatusNotifierWatcher"

// sessionBusAddress finds the session bus from the environment. It never autolaunches a bus.
func sessionBusAddress() (string, error) {
	if a := os.Getenv("DBUS_SESSION_BUS_ADDRESS"); a != "" && a != "autolaunch:" {
		return a, nil
	}
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		p := filepath.Join(d, "bus")
		if fi, err := os.Stat(p); err == nil && fi.Mode()&os.ModeSocket != 0 {
			return "unix:path=" + dbus.EscapeBusAddressValue(p), nil
		}
	}
	return "", errors.New("no DBus session bus")
}

// Available checks that a StatusNotifierWatcher (the tray host) is on the session bus.
// It keeps asking for up to wait while a desktop is still starting.
func Available(wait time.Duration) error {
	addr, err := sessionBusAddress()
	if err != nil {
		return err
	}
	conn, err := dbus.Connect(addr)
	if err != nil {
		return fmt.Errorf("DBus session bus: %w", err)
	}
	defer conn.Close()
	// the tray library connects with dbus.SessionBus, which reads this first
	os.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	deadline := time.Now().Add(wait)
	for {
		var has bool
		err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, watcherName).Store(&has)
		if err != nil {
			return fmt.Errorf("DBus NameHasOwner: %w", err)
		}
		if has {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("no tray host (" + watcherName + ") on the session bus")
		}
		time.Sleep(500 * time.Millisecond)
	}
}

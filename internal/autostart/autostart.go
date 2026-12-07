// Package autostart turns "start Love Thunder when I log in" on and off.
//
//   - Linux, plain binary: an XDG autostart entry in $XDG_CONFIG_HOME/autostart/.
//   - Linux, Flatpak: the org.freedesktop.portal.Background portal (RequestBackground with
//     autostart=true), which writes the host autostart entry for us. The sandbox cannot read
//     that entry, so the last answer from the portal is kept in the state folder.
//   - Windows: a value under HKCU\Software\Microsoft\Windows\CurrentVersion\Run.
package autostart

import (
	"errors"
	"os"
)

// AppID is the desktop/Flatpak application id.
const AppID = "io.github.lovethunder.LoveThunder"

// ErrUnsupported is returned on systems with no autostart support here.
var ErrUnsupported = errors.New("autostart is not supported on this system")

// Manager reads and changes the autostart setting.
type Manager interface {
	Enabled() (bool, error)
	Set(on bool) error
	Method() string // a short human description of where it lives
}

// InFlatpak reports whether we run in a Flatpak sandbox.
func InFlatpak() bool {
	if os.Getenv("FLATPAK_ID") != "" {
		return true
	}
	_, err := os.Stat("/.flatpak-info")
	return err == nil
}

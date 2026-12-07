package autostart

import "path/filepath"

// New picks the portal inside Flatpak and the XDG entry otherwise. stateDir keeps the
// portal answer.
func New(stateDir string) (Manager, error) {
	if InFlatpak() {
		return &Portal{StateFile: filepath.Join(stateDir, "autostart-portal")}, nil
	}
	return NewXDG()
}

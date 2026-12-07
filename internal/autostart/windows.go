//go:build windows

package autostart

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// RunValue is the value name under HKCU\...\Run.
const RunValue = "LoveThunder"

// Registry uses the HKCU Run key.
type Registry struct {
	Exec string
	Name string // value name, default RunValue
}

func (r *Registry) name() string {
	if r.Name != "" {
		return r.Name
	}
	return RunValue
}

// New returns the Run key manager for the running exe.
func New(string) (Manager, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return &Registry{Exec: exe}, nil
}

// Method describes the key.
func (r *Registry) Method() string { return `registry HKCU\` + runKey + ` value "` + r.name() + `"` }

// Enabled is true when the Run value or an old Startup folder shortcut exists.
func (r *Registry) Enabled() (bool, error) {
	if _, err := os.Stat(startupShortcut()); err == nil && r.Name == "" {
		return true, nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false, nil
	}
	defer k.Close()
	_, _, err = k.GetStringValue(r.name())
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Set writes or deletes the Run value (and removes an old Startup shortcut when turning off).
func (r *Registry) Set(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if on {
		return k.SetStringValue(r.name(), `"`+r.Exec+`"`)
	}
	if r.Name == "" {
		os.Remove(startupShortcut())
	}
	if err := k.DeleteValue(r.name()); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// startupShortcut is where older installers put a shortcut.
func startupShortcut() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Startup`, "Love Thunder.lnk")
}

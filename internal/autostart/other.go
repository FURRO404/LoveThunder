//go:build !linux && !windows

package autostart

// New has no autostart support on this platform.
func New(string) (Manager, error) { return nil, ErrUnsupported }

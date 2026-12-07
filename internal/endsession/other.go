//go:build !windows

package endsession

// Watch does nothing on this platform.
func Watch(onEnd func()) error { return nil }

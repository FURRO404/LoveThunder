//go:build !linux && !windows

package tray

import (
	"errors"
	"time"
)

// Supported is false: this build has no tray.
const Supported = false

// Options wires the tray to the app.
type Options struct {
	Status func() Status
	Open   func()
	Quit   func()
	Exit   func()

	Autostart    func() bool
	SetAutostart func(on bool) error
}

// Available always fails on this platform.
func Available(_ time.Duration) error { return errors.New("no tray support on this platform") }

// Run does nothing on this platform.
func Run(Options) {}

// Stop does nothing on this platform.
func Stop() {}

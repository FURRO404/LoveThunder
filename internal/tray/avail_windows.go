package tray

import "time"

// Available is always true on Windows: the notification area is part of the shell.
func Available(_ time.Duration) error { return nil }

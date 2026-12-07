// Package tray shows Love Thunder as a system tray icon (StatusNotifierItem on Linux,
// notification area on Windows) with "Open panel" and "Quit".
package tray

import "fmt"

// Status is what the tray shows about the links.
type Status struct {
	WTConnected bool
	InBattle    bool
	ToyMock     bool // dry-run, no real toy
	ToyOK       bool
	Toys        int
	Stopped     bool   // STOP latched in the panel
	Update      string // newer release tag, "" when none
}

// UpdateLine is shown when a newer release exists.
func (s Status) UpdateLine() string { return "Update available: " + s.Update + " (see the panel)" }

// WTLine is the War Thunder menu line.
func (s Status) WTLine() string {
	switch {
	case !s.WTConnected:
		return "War Thunder: not connected"
	case s.InBattle:
		return "War Thunder: connected, in battle"
	default:
		return "War Thunder: connected"
	}
}

// ToyLine is the toy menu line.
func (s Status) ToyLine() string {
	switch {
	case s.ToyMock:
		return "Toy: dry-run (no toy)"
	case !s.ToyOK:
		return "Toy: not reachable"
	case s.Toys == 1:
		return "Toy: connected, 1 toy"
	default:
		return fmt.Sprintf("Toy: connected, %d toys", s.Toys)
	}
}

// Tooltip is the short hover text.
func (s Status) Tooltip() string {
	wt, toy := "off", "off"
	if s.WTConnected {
		wt = "on"
	}
	switch {
	case s.ToyMock:
		toy = "dry-run"
	case s.ToyOK:
		toy = "on"
	}
	t := fmt.Sprintf("Love Thunder - WT %s, toy %s", wt, toy)
	if s.Stopped {
		t += ", STOPPED"
	}
	return t
}

// StopLine is shown while STOP is latched.
const StopLine = "Output: STOPPED (re-arm in the panel)"

// AutostartLabel is the tray checkbox for start at login.
const AutostartLabel = "Start at login"

//go:build linux || windows

package tray

import (
	"log"
	"runtime"
	"time"

	"fyne.io/systray"
)

// refreshEvery is how often the menu lines are updated.
var refreshEvery = 2 * time.Second

// Supported is true when this build has a tray.
const Supported = true

// Options wires the tray to the app.
type Options struct {
	Status func() Status // polled every 2 s for the menu lines and tooltip
	Open   func()        // "Open panel" and left-click
	Quit   func()        // "Quit": must start the shutdown; Run returns after Stop
	// Exit runs when the tray goes away, also on its own (Windows session end). It must
	// stop the toys before it returns; nil does nothing.
	Exit func()

	// Autostart reads and SetAutostart changes "Start at login"; nil hides the item.
	Autostart    func() bool
	SetAutostart func(on bool) error
}

// Run shows the tray icon and blocks until Stop is called.
// A tray failure is logged and Run returns, so the caller can carry on headless.
func Run(o Options) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("tray failed, running without it: %v", r)
		}
	}()
	systray.Run(func() { setup(o) }, o.Exit)
}

// Stop removes the icon and makes Run return.
func Stop() { systray.Quit() }

func setup(o Options) {
	setIcon()
	systray.SetTitle("Love Thunder")
	systray.SetTooltip("Love Thunder")
	systray.SetOnTapped(o.Open)

	open := systray.AddMenuItem("Open panel", "Open the control panel in the browser")
	systray.AddSeparator()
	wtLine := systray.AddMenuItem("War Thunder: ...", "")
	wtLine.Disable()
	toyLine := systray.AddMenuItem("Toy: ...", "")
	toyLine.Disable()
	stopLine := systray.AddMenuItem(StopLine, "")
	stopLine.Disable()
	stopLine.Hide()
	updLine := systray.AddMenuItem("Update available", "A newer Love Thunder release is out. Nothing is installed automatically.")
	updLine.Hide()
	systray.AddSeparator()
	var login *systray.MenuItem
	loginCh := make(<-chan struct{})
	if o.Autostart != nil && o.SetAutostart != nil {
		login = systray.AddMenuItemCheckbox(AutostartLabel, "Start Love Thunder in the background when you log in", o.Autostart())
		loginCh = login.ClickedCh
	}
	quit := systray.AddMenuItem("Quit", "Stop the toy and exit")

	var last Status
	first := true
	update := func() {
		s := o.Status()
		if !first && s == last {
			return
		}
		first, last = false, s
		wtLine.SetTitle(s.WTLine())
		toyLine.SetTitle(s.ToyLine())
		if s.Stopped {
			stopLine.Show()
		} else {
			stopLine.Hide()
		}
		if s.Update != "" {
			updLine.SetTitle(s.UpdateLine())
			updLine.Show()
		} else {
			updLine.Hide()
		}
		systray.SetTooltip(s.Tooltip())
	}
	syncLogin := func() {
		if login == nil {
			return
		}
		if o.Autostart() {
			login.Check()
		} else {
			login.Uncheck()
		}
	}
	update()

	go func() {
		t := time.NewTicker(refreshEvery)
		defer t.Stop()
		for {
			select {
			case <-open.ClickedCh:
				o.Open()
			case <-updLine.ClickedCh:
				o.Open()
			case <-quit.ClickedCh:
				quit.Disable()
				quit.SetTitle("Quitting...")
				o.Quit()
			case <-loginCh:
				go func(on bool) {
					if err := o.SetAutostart(on); err != nil {
						log.Printf("tray: start at login: %v", err)
					}
					syncLogin()
				}(!login.Checked())
			case <-t.C:
				update()
				syncLogin()
			}
		}
	}()
}

func setIcon() {
	// on Linux SetIcon panics if the session bus went away; the app must keep running
	defer func() {
		if r := recover(); r != nil {
			log.Printf("tray: set icon: %v", r)
		}
	}()
	if runtime.GOOS == "windows" {
		systray.SetIcon(ICO(16, 32, 48))
	} else {
		systray.SetIcon(PNG(64))
	}
}

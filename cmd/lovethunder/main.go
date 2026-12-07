// Love Thunder: War Thunder events -> Lovense toys, with a localhost control panel.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"lovethunder/internal/app"
	"lovethunder/internal/autostart"
	"lovethunder/internal/config"
	"lovethunder/internal/instance"
	"lovethunder/internal/paths"
	"lovethunder/internal/state"
	"lovethunder/internal/tray"
)

// handoffWait is how long a second launch waits for the first one's panel to come up.
const handoffWait = 5 * time.Second

// trayWait is how long to wait for a tray host that is still starting (login autostart).
const trayWait = 5 * time.Second

func main() {
	dirs, dirsErr := paths.Default()
	cfgPath := flag.String("config", "", "config file (default "+defaultConfigHelp()+")")
	port := flag.Int("port", 0, "panel port (overrides config, default 8112)")
	bind := flag.String("bind", "", "panel listen address (overrides config, default 127.0.0.1; anything else exposes the panel to your network)")
	mock := flag.Bool("mock", false, "dry-run: never talk to a real toy")
	open := flag.Bool("open", false, "open the panel in the browser at start (a second launch always opens it)")
	noTray := flag.Bool("no-tray", false, "no tray icon: run headless (the panel and signals still work)")
	version := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *version {
		fmt.Println("lovethunder", app.Version)
		return
	}

	if dirsErr != nil {
		log.Fatalf("cannot find a folder for settings and logs: %v", dirsErr)
	}
	if err := dirs.Ensure(); err != nil {
		log.Fatalf("cannot create %s: %v", dirs.State, err)
	}
	// one copy per user: a second launch opens the running panel and exits
	lock, err := instance.Acquire(dirs.LockFile())
	if errors.Is(err, instance.ErrRunning) {
		if err := instance.Handoff(dirs.InstanceFile(), handoffWait, openBrowser); err != nil {
			log.Fatalf("Love Thunder is already running, but: %v", err)
		}
		log.Print("Love Thunder is already running: opened its panel")
		return
	}
	if err != nil {
		log.Fatalf("single-instance lock %s: %v", dirs.LockFile(), err)
	}
	defer lock.Release()

	var migrated string
	if *cfgPath == "" {
		*cfgPath = dirs.ConfigFile()
		var err error
		if migrated, err = paths.Migrate(*cfgPath, paths.LegacyConfigs()); err != nil {
			log.Printf("could not move the old config: %v", err)
		}
	}

	a, err := app.New(*cfgPath, *mock)
	if err != nil {
		log.Fatal(err)
	}
	if st, err := state.Open(dirs.StateFile()); err != nil {
		log.Printf("state file %s unreadable, starting fresh: %v", dirs.StateFile(), err)
		a.State = &state.Store{Path: dirs.StateFile()}
	} else {
		a.State = st
	}
	if !a.NoticeAccepted() {
		log.Print(app.Disclaimer)
	}
	if m, err := autostart.New(dirs.State); err == nil {
		a.Autostart = m
	}
	p := a.PanelPort()
	if *port != 0 {
		p = *port
	}
	b := a.Bind()
	if *bind != "" {
		b = *bind
	}
	a.SetBind(b)
	addr := net.JoinHostPort(b, strconv.Itoa(p))
	url := fmt.Sprintf("http://127.0.0.1:%d/", p)
	if !config.IsLoopback(b) {
		warnBind(a, b)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if instance.Probe(url) { // an older build without the lock
			openBrowser(url)
			return
		}
		log.Fatalf("panel port %d is busy (used by another program? change panelPort or use -port): %v", p, err)
	}
	if err := instance.WriteInfo(dirs.InstanceFile(), instance.Info{PID: os.Getpid(), URL: url}); err != nil {
		log.Printf("could not write %s: %v", dirs.InstanceFile(), err)
	}
	defer os.Remove(dirs.InstanceFile())
	srv := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, quit := context.WithCancel(ctx) // tray "Quit"
	defer quit()
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	if migrated != "" {
		a.Logf("info", "copied the old config from %s to %s", migrated, *cfgPath)
	}
	a.Logf("info", "Love Thunder %s started, panel at %s", app.Version, url)
	log.Printf("Love Thunder %s: panel at %s (config %s)", app.Version, url, *cfgPath)
	if *open {
		openBrowser(url)
	}

	if !*noTray {
		if err := tray.Available(trayWait); err != nil {
			log.Printf("no tray icon, running headless: %v", err)
			a.Logf("info", "no tray icon (%v), running headless", err)
		} else {
			// Stop the tray only after Run has sent Stop to the toys.
			go func() { <-ctx.Done(); <-done; tray.Stop() }()
			opts := tray.Options{
				Status: func() tray.Status { return trayStatus(a) },
				Open:   func() { openBrowser(url) },
				Quit:   quit,
			}
			if a.Autostart != nil {
				opts.Autostart = func() bool { return a.AutostartState().Enabled }
				opts.SetAutostart = a.SetAutostart
			}
			tray.Run(opts)
		}
	}

	<-ctx.Done()
	log.Print("stopping toys and exiting")
	<-done // Run sends Stop on exit
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	srv.Shutdown(sctx)
}

// warnBind shouts on stderr and in the panel log: a non-loopback bind lets anyone on the
// network drive the toy (the panel has no login).
func warnBind(a *app.App, b string) {
	msg := fmt.Sprintf("WARNING: the panel listens on %s, not 127.0.0.1. Anyone who can reach this "+
		"address can control your toy and read your config. The panel has no password. "+
		"Use the default bind unless you know what you are doing.", b)
	log.Print(strings.Repeat("!", 72))
	log.Print(msg)
	log.Print(strings.Repeat("!", 72))
	a.Logf("error", "%s", msg)
}

func defaultConfigHelp() string {
	if runtime.GOOS == "windows" {
		return `%APPDATA%\LoveThunder\config.json`
	}
	return "$XDG_CONFIG_HOME/LoveThunder/config.json"
}

func trayStatus(a *app.App) tray.Status {
	wt, lov := a.Poller.Status(), a.Lovense()
	upd := ""
	if u := a.Updater.Status(); u.Available {
		upd = u.Latest
	}
	return tray.Status{
		Update:      upd,
		WTConnected: wt.Connected,
		InBattle:    wt.InBattle,
		ToyMock:     lov.Mode == "mock",
		ToyOK:       lov.OK,
		Toys:        len(lov.Toys),
		Stopped:     a.Engine.Stopped(),
	}
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("open %s in your browser (%v)", url, err)
	}
}

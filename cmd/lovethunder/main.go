// Love Thunder: War Thunder events -> Lovense toys, with a localhost control panel.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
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
	"lovethunder/internal/endsession"
	"lovethunder/internal/instance"
	"lovethunder/internal/logx"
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
	verbose := flag.Bool("verbose", false, "verbose log: every 8111 answer and Lovense command (also a panel toggle)")
	diagnose := flag.Bool("diagnose", false, "print a redacted diagnostics report and exit (safe to paste in an issue)")
	quitRunning := flag.Bool("quit", false, "ask the running copy to stop the toy and exit, then exit (used by the uninstaller)")
	flag.Parse()
	if *version {
		fmt.Println("lovethunder", app.Version)
		return
	}

	if dirsErr != nil {
		log.Fatalf("cannot find a folder for settings and logs: %v", dirsErr)
	}
	if *diagnose {
		os.Exit(runDiagnose(dirs, *cfgPath))
	}
	if *quitRunning {
		os.Exit(runQuit(dirs, quitWait))
	}
	if err := dirs.Ensure(); err != nil {
		log.Fatalf("cannot create %s: %v", dirs.State, err)
	}
	// one copy per user: a second launch opens the running panel and exits. The log file
	// is opened only after the lock, so a second launch never rotates or writes the
	// running copy's log.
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
	ring, rot, err := logx.Setup(dirs.LogFile(), 300)
	if err != nil {
		log.Printf("no log file (%v), logging to stderr only", err)
	}
	defer rot.Close()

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
	a.Dirs, a.LogLines = dirs, ring.Lines
	if *verbose {
		logx.SetVerbose(true)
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
	urlHost := "127.0.0.1"
	if ip := net.ParseIP(b); ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
		urlHost = b // bound to one LAN address only: 127.0.0.1 would not answer
	}
	url := "http://" + net.JoinHostPort(urlHost, strconv.Itoa(p)) + "/"
	a.PanelURL = url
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

	// SIGHUP: the terminal or the session went away. On Windows the console close, log off
	// and shut down events arrive as SIGTERM (console build); the GUI build uses endsession.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ctx, quit := context.WithCancel(ctx) // tray "Quit", /api/quit, session end
	defer quit()
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	// quitAndWait starts the exit and returns once Run has sent Stop to the toys.
	quitAndWait := func() {
		quit()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
		}
	}
	a.QuitFunc = quit
	if err := endsession.Watch(quitAndWait); err != nil {
		log.Printf("no session end notice (%v): log off may not stop the toy", err)
	}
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
			a.Logf("info", "no tray icon (%v), running headless", err)
		} else {
			// Stop the tray only after Run has sent Stop to the toys.
			go func() { <-ctx.Done(); <-done; tray.Stop() }()
			opts := tray.Options{
				Status: func() tray.Status { return trayStatus(a) },
				Open:   func() { openBrowser(url) },
				Quit:   quit,
				Exit:   quitAndWait, // also when the tray goes away on its own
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

// quitWait is how long -quit waits for the running copy to exit.
const quitWait = 10 * time.Second

// runQuit asks the running copy to stop the toys and exit, through the panel API with the
// same header check the panel uses, and waits until its panel stops answering. It returns
// 0 when no copy runs any more.
func runQuit(dirs paths.Dirs, wait time.Duration) int {
	i, err := instance.ReadInfo(dirs.InstanceFile())
	if err != nil || !instance.Probe(i.URL) {
		fmt.Println("Love Thunder is not running")
		return 0
	}
	req, _ := http.NewRequest(http.MethodPost, i.URL+"api/quit", nil)
	req.Header.Set("X-Love-Thunder", "1")
	c := http.Client{Timeout: 5 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "quit request failed: %v\n", err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "quit request refused: HTTP %d\n", resp.StatusCode)
		return 1
	}
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if !instance.Probe(i.URL) {
			fmt.Println("Love Thunder stopped")
			return 0
		}
	}
	fmt.Fprintln(os.Stderr, "Love Thunder did not exit in time")
	return 1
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

// runDiagnose prints the report. With a running copy it asks that copy (live state and log);
// otherwise it loads the config, polls 8111 once and asks Lovense for its toys (read only,
// no commands are sent) and adds the end of the log file.
func runDiagnose(dirs paths.Dirs, cfgPath string) int {
	if i, err := instance.ReadInfo(dirs.InstanceFile()); err == nil && instance.Probe(i.URL) {
		c := http.Client{Timeout: 10 * time.Second}
		resp, err := c.Get(i.URL + "api/diagnostics?format=text&redact=1")
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				fmt.Printf("(from the running copy at %s)\n\n", i.URL)
				io.Copy(os.Stdout, resp.Body)
				return 0
			}
		}
		fmt.Fprintf(os.Stderr, "running copy did not answer (%v), checking directly\n", err)
	}
	if cfgPath == "" {
		cfgPath = dirs.ConfigFile()
	}
	a, err := app.New(cfgPath, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	a.Dirs = dirs
	a.Poller.Out = nil // never act on events here
	lines := logx.Tail(dirs.LogFile(), 200)
	a.LogLines = func() []string { return lines }
	if st, err := state.Open(dirs.StateFile()); err == nil {
		st.Path = "" // read only
		a.State = st
	}
	if m, err := autostart.New(dirs.State); err == nil {
		a.Autostart = m
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	a.Poller.Poll(ctx)
	a.CheckToys(ctx)
	fmt.Println("(Love Thunder is not running: one-off check)")
	fmt.Println()
	fmt.Print(a.Redacted(a.Diagnostics()))
	return 0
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

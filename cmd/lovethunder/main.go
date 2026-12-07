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
	"syscall"
	"time"

	"lovethunder/internal/app"
	"lovethunder/internal/config"
)

func main() {
	cfgPath := flag.String("config", config.DefaultPath(), "config file")
	port := flag.Int("port", 0, "panel port (overrides config, default 8112)")
	mock := flag.Bool("mock", false, "dry-run: never talk to a real toy")
	open := flag.Bool("open", false, "open the panel in the browser at start")
	version := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *version {
		fmt.Println("lovethunder", app.Version)
		return
	}

	a, err := app.New(*cfgPath, *mock)
	if err != nil {
		log.Fatal(err)
	}
	p := a.PanelPort()
	if *port != 0 {
		p = *port
	}
	addr := fmt.Sprintf("127.0.0.1:%d", p)
	url := "http://" + addr + "/"
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if *open && alreadyRunning(url) {
			openBrowser(url) // second launch from the menu: show the running instance
			return
		}
		log.Fatalf("panel port %d is busy (is Love Thunder already running?): %v", p, err)
	}
	srv := &http.Server{Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	a.Logf("info", "Love Thunder %s started, panel at %s", app.Version, url)
	log.Printf("Love Thunder %s: panel at %s (config %s)", app.Version, url, *cfgPath)
	if *open {
		openBrowser(url)
	}

	<-ctx.Done()
	log.Print("stopping toys and exiting")
	<-done // Run sends Stop on exit
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	srv.Shutdown(sctx)
}

func alreadyRunning(url string) bool {
	c := http.Client{Timeout: time.Second}
	resp, err := c.Get(url + "api/status")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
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

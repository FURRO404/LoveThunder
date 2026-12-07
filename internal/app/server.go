package app

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"lovethunder/internal/config"
	"lovethunder/internal/lovense"
	"lovethunder/internal/rules"
	"lovethunder/internal/wt"
)

//go:embed static
var static embed.FS

// Handler returns the panel and its JSON API.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(static, "static")
	mux.Handle("GET /", http.FileServerFS(sub))

	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		s := a.Engine.Settings()
		writeJSON(w, map[string]any{
			"version":    Version,
			"wt":         a.Poller.Status(),
			"wtUrl":      a.wtURL(),
			"lovense":    a.Lovense(),
			"enabled":    s.Enabled,
			"stopped":    a.Engine.Stopped(),
			"lastError":  a.Engine.LastError(),
			"nickname":   a.nickname(),
			"configPath": a.Path,
			"forceMock":  a.ForceMock,
			"notice":     a.NoticeAccepted(),
			"update":     a.Updater.Status(),
		})
	})
	mux.HandleFunc("GET /api/meta", func(w http.ResponseWriter, r *http.Request) {
		fns := []string{"Vibrate", "Rotate", "Pump", "Thrusting", "Fingering", "Suction", "Depth", "Oscillate", "All"}
		writeJSON(w, map[string]any{
			"events":    wt.AllEventTypes,
			"functions": fns,
			"ranges":    lovense.FunctionMax,
			"presets":   lovense.Presets,
			"os":        runtime.GOOS,
			"languages": wt.HudLanguages,
		})
	})
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.Config()) })
	mux.HandleFunc("PUT /api/config", func(w http.ResponseWriter, r *http.Request) {
		var c config.Config
		if !readJSON(w, r, &c) {
			return
		}
		if err := a.SetConfig(c); err != nil {
			httpErr(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, a.Config())
	})
	mux.HandleFunc("GET /api/defaults", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, rules.Defaults()) })
	mux.HandleFunc("POST /api/test", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ ID string }
		if !readJSON(w, r, &b) {
			return
		}
		o, err := a.Test(b.ID)
		if err != nil {
			httpErr(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, o)
	})
	mux.HandleFunc("POST /api/simulate", func(w http.ResponseWriter, r *http.Request) {
		var ev wt.Event
		if !readJSON(w, r, &ev) {
			return
		}
		writeJSON(w, a.Simulate(ev))
	})
	mux.HandleFunc("POST /api/stop", func(w http.ResponseWriter, r *http.Request) {
		err := a.Engine.Panic(r.Context())
		a.Logf("info", "PANIC STOP pressed: output latched off")
		if err != nil {
			a.Logf("error", "stop command failed: %v", err)
		}
		writeJSON(w, map[string]any{"stopped": true, "error": errString(err)})
	})
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		if a.QuitFunc == nil {
			httpErr(w, http.StatusNotImplemented, fmt.Errorf("quit is not available"))
			return
		}
		a.Logf("info", "quit requested from the panel API")
		writeJSON(w, map[string]any{"quitting": true})
		go a.QuitFunc() // stops the toys, then the process exits
	})
	mux.HandleFunc("POST /api/arm", func(w http.ResponseWriter, r *http.Request) {
		a.Engine.Arm()
		a.Logf("info", "output re-armed")
		writeJSON(w, map[string]any{"stopped": false})
	})
	mux.HandleFunc("POST /api/toys/refresh", func(w http.ResponseWriter, r *http.Request) {
		a.RefreshToys()
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/notice", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Adult  bool `json:"adult"`
			Accept bool `json:"accept"`
		}
		if !readJSON(w, r, &b) {
			return
		}
		if !b.Adult || !b.Accept {
			httpErr(w, http.StatusBadRequest, fmt.Errorf("you must be 18 or older and accept the notice"))
			return
		}
		if err := a.AcceptNotice(); err != nil {
			httpErr(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, map[string]any{"notice": true})
	})
	mux.HandleFunc("POST /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		res, err := a.Updater.Check(r.Context())
		if err != nil {
			res.Error = err.Error()
		}
		writeJSON(w, res)
	})
	mux.HandleFunc("GET /api/diagnostics", func(w http.ResponseWriter, r *http.Request) {
		d := a.Diagnostics()
		q := r.URL.Query()
		if q.Get("format") != "text" && q.Get("redact") != "1" {
			writeJSON(w, d)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if q.Get("redact") == "0" {
			io.WriteString(w, d.Text())
			return
		}
		io.WriteString(w, a.Redacted(d)) // redacted unless asked otherwise
	})
	mux.HandleFunc("GET /api/autostart", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.AutostartState()) })
	mux.HandleFunc("PUT /api/autostart", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Enabled bool `json:"enabled"`
		}
		if !readJSON(w, r, &b) {
			return
		}
		if err := a.SetAutostart(b.Enabled); err != nil {
			httpErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, a.AutostartState())
	})
	mux.HandleFunc("GET /api/log", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.Logs()) })
	mux.HandleFunc("GET /api/stream", a.stream)
	return a.guard(mux)
}

// guard blocks DNS rebinding (Host check), cross-site writes (custom header, Origin and
// Sec-Fetch-Site checks) and framing. A plain cross-origin form or fetch cannot send the
// custom header without a CORS preflight, and we never answer preflights.
func (a *App) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.hostAllowed(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		site := r.Header.Get("Sec-Fetch-Site")
		crossSite := site != "" && site != "same-origin" && site != "none"
		if crossSite && strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("X-Love-Thunder") != "1" {
				http.Error(w, "missing X-Love-Thunder header", http.StatusForbidden)
				return
			}
			if o := r.Header.Get("Origin"); o != "" && !sameOrigin(o, r.Host) {
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
		}
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// hostAllowed accepts loopback names always. When the panel is bound to a non-loopback
// address it also accepts IP literals: DNS rebinding needs a host name, so an IP is safe.
func (a *App) hostAllowed(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || !config.IsLoopback(a.Bind())
}

// sameOrigin reports whether an Origin header names this panel.
func sameOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" {
		return false
	}
	return strings.EqualFold(u.Host, host)
}

func (a *App) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	ch, cancel := a.Subscribe()
	defer cancel()
	fmt.Fprint(w, ": hi\n\n")
	fl.Flush()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		case e := <-ch:
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fl.Flush()
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		httpErr(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func httpErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

package app

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"lovethunder/internal/autostart"
	"lovethunder/internal/config"
	"lovethunder/internal/logx"
	"lovethunder/internal/redact"
	"lovethunder/internal/rules"
	"lovethunder/internal/update"
	"lovethunder/internal/wt"
)

// Diagnostics is everything a bug report needs.
type Diagnostics struct {
	Generated time.Time              `json:"generated"`
	Version   string                 `json:"version"`
	Go        string                 `json:"go"`
	OS        string                 `json:"os"`
	Arch      string                 `json:"arch"`
	Flatpak   bool                   `json:"flatpak"`
	Paths     map[string]string      `json:"paths"`
	PanelURL  string                 `json:"panelUrl"`
	Bind      string                 `json:"bind"`
	Verbose   bool                   `json:"verboseLog"`
	WTURL     string                 `json:"wtUrl"`
	WT        wt.Status              `json:"wt"`
	WTLast    map[string]wt.Response `json:"wtLastResponses"`
	Lovense   LovenseStatus          `json:"lovense"`
	Engine    rules.State            `json:"engine"`
	Autostart AutostartStatus        `json:"autostart"`
	Update    update.Result          `json:"update"`
	Hints     []string               `json:"hints"`  // likely causes when nothing happens
	Log       []string               `json:"log"`    // app log (file / stderr), newest last
	Events    []string               `json:"events"` // panel live log, newest last
}

// Diagnostics collects the report.
func (a *App) Diagnostics() Diagnostics {
	d := Diagnostics{
		Generated: time.Now(), Version: Version, Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH,
		Flatpak:  runtime.GOOS == "linux" && autostart.InFlatpak(),
		Paths:    map[string]string{"config": a.Path},
		PanelURL: a.PanelURL, Bind: a.Bind(), Verbose: logx.Verbose(),
		WTURL: a.wtURL(), WT: a.Poller.Status(), WTLast: a.Poller.Last(),
		Lovense: a.Lovense(), Engine: a.Engine.Snapshot(), Autostart: a.AutostartState(),
		Update: a.Updater.Status(), Log: []string{}, Events: []string{},
	}
	d.Hints = hints(d.WT, a.nickname(), a.hudLanguage())
	if a.Dirs.State != "" {
		d.Paths["state"], d.Paths["logs"], d.Paths["logFile"] = a.Dirs.State, a.Dirs.Logs, a.Dirs.LogFile()
		d.Paths["lock"] = a.Dirs.LockFile()
	}
	if exe, err := os.Executable(); err == nil {
		d.Paths["binary"] = exe
	}
	if a.LogLines != nil {
		d.Log = a.LogLines()
	}
	logs := a.Logs()
	if len(logs) > 150 {
		logs = logs[len(logs)-150:]
	}
	for _, e := range logs {
		d.Events = append(d.Events, e.Time.Format("15:04:05")+" "+e.Kind+" "+e.Text)
	}
	return d
}

// Text renders the report for a bug report.
func (d Diagnostics) Text() string {
	var b strings.Builder
	j := func(v any) string { x, _ := json.MarshalIndent(v, "  ", "  "); return string(x) }
	fmt.Fprintf(&b, "Love Thunder diagnostics, %s\n\n", d.Generated.Format(time.RFC3339))
	fmt.Fprintf(&b, "version   %s (%s)\nsystem    %s/%s, flatpak=%v\npanel     %s (bind %s)\nverbose   %v\n",
		d.Version, d.Go, d.OS, d.Arch, d.Flatpak, d.PanelURL, d.Bind, d.Verbose)
	if len(d.Hints) > 0 {
		b.WriteString("\n== hints\n")
		for _, h := range d.Hints {
			b.WriteString("  - " + h + "\n")
		}
	}
	keys := make([]string, 0, len(d.Paths))
	for k := range d.Paths {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b.WriteString("\n== paths\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "  %-8s %s\n", k, d.Paths[k])
	}
	reach := "not reachable (game not running; 8111 only answers while War Thunder runs)"
	if d.WT.Connected {
		reach = "reachable"
	}
	fmt.Fprintf(&b, "\n== War Thunder 8111: %s at %s\n  %s\n", reach, d.WTURL, j(d.WT))
	paths := make([]string, 0, len(d.WTLast))
	for p := range d.WTLast {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		r := d.WTLast[p]
		fmt.Fprintf(&b, "  %s at %s: HTTP %d %s\n    %s\n", p, r.Time.Format("15:04:05"), r.Status, r.Error, oneLine(r.Body, 600))
	}
	fmt.Fprintf(&b, "\n== Lovense (%s): ok=%v\n  %s\n", d.Lovense.Mode, d.Lovense.OK, j(d.Lovense))
	fmt.Fprintf(&b, "\n== rule engine\n  %s\n", j(d.Engine))
	fmt.Fprintf(&b, "\n== autostart\n  %s\n\n== update check\n  %s\n", j(d.Autostart), j(d.Update))
	b.WriteString("\n== app log (newest last)\n")
	for _, l := range d.Log {
		b.WriteString("  " + l + "\n")
	}
	b.WriteString("\n== panel log (newest last)\n")
	for _, l := range d.Events {
		b.WriteString("  " + l + "\n")
	}
	return b.String()
}

// hudHintMin is how many HUD lines must go unparsed before the language hint shows.
const hudHintMin = 5

// hints explains the usual reasons why no game events arrive.
func hints(st wt.Status, nick, lang string) []string {
	h := []string{}
	if st.HudLines >= hudHintMin && st.HudParsed == 0 {
		msg := fmt.Sprintf("No events seen: 8111 sent %d HUD lines and none were understood.", st.HudLines)
		if lang != "" {
			msg += fmt.Sprintf(" The game language is set to %s in the panel: check that it matches the game, or set it to Auto.", lang)
		} else {
			msg += " The kill feed phrases of every game language were tried. A game update may have changed them: please report it with this diagnostics report."
		}
		h = append(h, msg)
	}
	if st.Connected && strings.TrimSpace(nick) == "" {
		h = append(h, "No nickname set: your kills, deaths and damage cannot be told apart from other players'.")
	}
	return h
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n] + "..."
	}
	return s
}

// Redacted renders the report with tokens, IP addresses, host names, toy ids and names,
// the nickname, other players' names and the home dir hidden, safe to paste in a public
// issue.
func (a *App) Redacted(d Diagnostics) string {
	s := d.Text()
	cfg := a.Config()
	// toy ids are hardware ids: the listed toys, and the selected ones even when offline
	var ids []string
	for _, t := range d.Lovense.Toys {
		ids = append(ids, t.ID)
	}
	ids = append(append(ids, d.Engine.Settings.Toys...), cfg.Settings.Toys...)
	n := 0
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] || strings.HasPrefix(id, "mock-") {
			continue
		}
		seen[id] = true
		n++
		s = strings.ReplaceAll(s, id, fmt.Sprintf("<toy%d>", n))
	}
	s = toyIDRe.ReplaceAllString(s, "<toy>")
	for _, t := range d.Lovense.Toys {
		if nn := strings.TrimSpace(t.Nickname); len(nn) >= 2 {
			s = strings.ReplaceAll(s, nn, "<toyname>")
		}
	}
	for _, h := range []string{cfg.Lovense.Host, cfg.WT.Host} {
		if h != "" && net.ParseIP(h) == nil && !config.IsLoopback(h) {
			s = strings.ReplaceAll(s, h, "<host>")
		}
	}
	s = redactPlayers(s, cfg.WT.Nickname)
	home, _ := os.UserHomeDir()
	return redact.Report(s, redact.Options{Nickname: cfg.WT.Nickname, Home: home})
}

var (
	// Lovense toy ids are 12 hex digits
	toyIDRe = regexp.MustCompile(`(?i)\b[0-9a-f]{12}\b`)
	// a HUD line inside an 8111 body, or after " - " in a log line
	hudMsgRe  = regexp.MustCompile(`"msg"\s*:\s*"((?:[^"\\]|\\.)*)`)
	hudTextRe = regexp.MustCompile(` - (.+?)(?: -> |$)`)
)

// redactPlayers hides the names of other players found in HUD lines anywhere in s. The
// own nickname is left for redact.Report.
func redactPlayers(s, nick string) string {
	names := map[string]bool{}
	for _, line := range strings.Split(s, "\n") {
		var msgs []string
		for _, m := range hudMsgRe.FindAllStringSubmatch(line, -1) {
			msg := m[1]
			if u, err := strconv.Unquote(`"` + msg + `"`); err == nil {
				msg = u // \u00a0 between tag, name and vehicle
			}
			msgs = append(msgs, msg)
		}
		for _, m := range hudTextRe.FindAllStringSubmatch(line, -1) {
			msgs = append(msgs, m[1])
		}
		for _, m := range msgs {
			for _, p := range wt.PlayerNames(m) {
				if len([]rune(p)) >= 3 && !wt.SameName(p, nick) {
					names[p] = true
				}
			}
		}
	}
	list := make([]string, 0, len(names))
	for p := range names {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) }) // tag+name first
	for _, p := range list {
		// the game joins tag, icon and name with a no-break space, raw or JSON-escaped
		var parts []string
		for _, f := range strings.Fields(p) {
			parts = append(parts, regexp.QuoteMeta(f))
		}
		name := strings.Join(parts, `(?:\s|\x{00A0}|\\u00[aA]0)+`)
		re := regexp.MustCompile(`(^|[^\p{L}\p{N}_])` + name + `($|[^\p{L}\p{N}_])`)
		s = re.ReplaceAllString(s, "${1}<player>${2}")
	}
	return s
}

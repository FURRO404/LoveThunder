// Package config loads and saves the JSON config file.
package config

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"lovethunder/internal/rules"
	"lovethunder/internal/wt"
)

// WT is the game side.
type WT struct {
	Host     string `json:"host"`     // 127.0.0.1
	Port     int    `json:"port"`     // 8111
	Nickname string `json:"nickname"` // your in-game name, needed to tell your kills from others
	// Language is the game language of the HUD kill feed, a wt.HudLanguages name.
	// "" detects it: every language is tried.
	Language string `json:"language,omitempty"`
}

// Lovense is the toy side.
type Lovense struct {
	Host  string `json:"host"`  // 127.0.0.1 for Lovense Remote PC, phone LAN IP for Game Mode
	Port  int    `json:"port"`  // 30010 https, 20010 http
	HTTPS bool   `json:"https"` // use https://<ip-dashed>.lovense.club
	Mock  bool   `json:"mock"`  // dry-run: no real toy
}

// Config is the whole file.
type Config struct {
	PanelPort int            `json:"panelPort"`
	PanelBind string         `json:"panelBind"` // 127.0.0.1; anything else exposes the panel to the network
	WT        WT             `json:"wt"`
	Lovense   Lovense        `json:"lovense"`
	Settings  rules.Settings `json:"settings"`
	Rules     []rules.Rule   `json:"rules"`

	VerboseLog  bool   `json:"verboseLog"`           // log every 8111 answer and Lovense command
	UpdateCheck bool   `json:"updateCheck"`          // ask GitHub once a day for a new release (notify only)
	UpdateRepo  string `json:"updateRepo,omitempty"` // owner/repo, empty = the built-in default
}

// DefaultBind keeps the panel on this PC only.
const DefaultBind = "127.0.0.1"

// IsLoopback reports whether a bind address only accepts local connections.
func IsLoopback(bind string) bool {
	if bind == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(bind, "[]"))
	return ip != nil && ip.IsLoopback()
}

// Default is a safe start: mock mode on, low caps.
func Default() Config {
	return Config{
		PanelPort: 8112,
		PanelBind: DefaultBind,
		WT:        WT{Host: "127.0.0.1", Port: 8111},
		Lovense:   Lovense{Host: "127.0.0.1", Port: 30010, HTTPS: true, Mock: true},
		Settings:  rules.DefaultSettings(),
		Rules:     rules.Defaults(),

		UpdateCheck: true,
	}
}

// Load reads the file, or returns defaults when it does not exist.
// A file that others can read is tightened to owner-only.
func Load(path string) (Config, error) {
	c := Default()
	tightenPerms(path)
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return Default(), err
	}
	c.normalize()
	return c, nil
}

// normalize fixes missing or out-of-range values from a hand-edited file.
func (c *Config) normalize() {
	d := Default()
	badPort := func(p int) bool { return p <= 0 || p > 65535 }
	if badPort(c.PanelPort) {
		c.PanelPort = d.PanelPort
	}
	if c.PanelBind == "" {
		c.PanelBind = DefaultBind
	}
	if badPort(c.WT.Port) {
		c.WT.Port = d.WT.Port
	}
	if badPort(c.Lovense.Port) {
		c.Lovense.Port = d.Lovense.Port
	}
	if !knownLanguage(c.WT.Language) {
		c.WT.Language = ""
	}
	c.Settings = c.Settings.Clamp()
}

// Validate checks a config from the panel; unlike Load it refuses bad values.
func (c Config) Validate() error {
	if c.WT.Port <= 0 || c.WT.Port > 65535 || c.Lovense.Port <= 0 || c.Lovense.Port > 65535 {
		return errors.New("ports must be 1..65535")
	}
	if c.PanelPort < 0 || c.PanelPort > 65535 {
		return errors.New("panel port must be 1..65535")
	}
	if !knownLanguage(c.WT.Language) {
		return errors.New("unknown game language " + c.WT.Language)
	}
	return c.Settings.Validate()
}

// Save writes the file atomically, readable by the owner only.
func Save(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, b)
}

// WriteFileAtomic writes b to path through a temp file in the same dir.
// The dir is created 0700 and the file is 0600.
func WriteFileAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// tightenPerms removes group and other access from an existing file (no-op on Windows,
// where the per-user profile dirs are already private).
func tightenPerms(path string) {
	if runtime.GOOS == "windows" {
		return
	}
	if fi, err := os.Stat(path); err == nil && fi.Mode().Perm()&0o077 != 0 {
		os.Chmod(path, fi.Mode().Perm()&0o700)
	}
}

func knownLanguage(l string) bool {
	if l == "" {
		return true
	}
	for _, x := range wt.HudLanguages {
		if x == l {
			return true
		}
	}
	return false
}

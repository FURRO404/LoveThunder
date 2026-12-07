// Package config loads and saves the JSON config file.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"lovethunder/internal/rules"
)

// WT is the game side.
type WT struct {
	Host     string `json:"host"`     // 127.0.0.1
	Port     int    `json:"port"`     // 8111
	Nickname string `json:"nickname"` // your in-game name, needed to tell your kills from others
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
	WT        WT             `json:"wt"`
	Lovense   Lovense        `json:"lovense"`
	Settings  rules.Settings `json:"settings"`
	Rules     []rules.Rule   `json:"rules"`
}

// Default is a safe start: mock mode on, low caps.
func Default() Config {
	return Config{
		PanelPort: 8112,
		WT:        WT{Host: "127.0.0.1", Port: 8111},
		Lovense:   Lovense{Host: "127.0.0.1", Port: 30010, HTTPS: true, Mock: true},
		Settings:  rules.DefaultSettings(),
		Rules:     rules.Defaults(),
	}
}

// DefaultPath is <user config dir>/LoveThunder/config.json.
func DefaultPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "LoveThunder", "config.json")
}

// Load reads the file, or returns defaults when it does not exist.
func Load(path string) (Config, error) {
	c := Default()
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
	if c.PanelPort == 0 {
		c.PanelPort = 8112
	}
	if c.WT.Port == 0 {
		c.WT.Port = 8111
	}
	if c.Lovense.Port == 0 {
		c.Lovense.Port = 30010
	}
	return c, nil
}

// Save writes the file atomically.
func Save(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

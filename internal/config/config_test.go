package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadSaveRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	c, err := Load(p)
	if err != nil || !c.Lovense.Mock || len(c.Rules) == 0 {
		t.Fatalf("defaults: %v %+v", err, c.Lovense)
	}
	c.WT.Nickname = "PlayerOne"
	c.Settings.Cap = 0.3
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	d, err := Load(p)
	if err != nil || d.WT.Nickname != "PlayerOne" || d.Settings.Cap != 0.3 || len(d.Rules) != len(c.Rules) {
		t.Fatalf("%v %+v", err, d)
	}
	os.WriteFile(p, []byte("{bad"), 0o600)
	if _, err := Load(p); err == nil {
		t.Fatal("bad json should error")
	}
}

func TestFilePerms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permissions")
	}
	dir := filepath.Join(t.TempDir(), "LoveThunder")
	p := filepath.Join(dir, "config.json")
	if err := Save(p, Default()); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("config mode %v, want 0600", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v, want 0700", fi.Mode().Perm())
	}
	os.Chmod(p, 0o644)
	if _, err := Load(p); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("Load did not tighten mode: %v", fi.Mode().Perm())
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("temp files left behind: %v", ents)
	}
}

func TestIsLoopback(t *testing.T) {
	for bind, want := range map[string]bool{"127.0.0.1": true, "::1": true, "[::1]": true, "localhost": true,
		"127.0.0.2": true, "0.0.0.0": false, "": false, "192.168.1.5": false, "::": false} {
		if got := IsLoopback(bind); got != want {
			t.Errorf("IsLoopback(%q) = %v", bind, got)
		}
	}
	if Default().PanelBind != "127.0.0.1" {
		t.Fatal("default bind must be loopback")
	}
}

func TestLoadClampsSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(p, []byte(`{"wt":{"port":99999},"settings":{"enabled":true,"cap":5,"intensity":-1,"maxDurationSec":0,"minIntervalMs":-5}}`), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	s := c.Settings
	if s.Cap != 1 || s.Intensity != 0 || s.MaxDurationSec != 12 || s.MinIntervalMs != 0 || c.WT.Port != 8111 {
		t.Fatalf("not clamped: %+v port %d", s, c.WT.Port)
	}
	os.WriteFile(p, []byte(`{"settings":{"maxDurationSec":3600}}`), 0o600)
	if c, _ := Load(p); c.Settings.MaxDurationSec != 60 {
		t.Fatalf("max duration %v, want 60", c.Settings.MaxDurationSec)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("clamped config must validate: %v", err)
	}
	c.Settings.MaxDurationSec = 0
	if c.Validate() == nil {
		t.Fatal("max duration 0 must be refused")
	}
}

func TestLanguageSetting(t *testing.T) {
	c := Default()
	c.WT.Language = "German"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.WT.Language = "Klingon"
	if c.Validate() == nil {
		t.Fatal("unknown language accepted")
	}
	c.normalize()
	if c.WT.Language != "" {
		t.Fatalf("unknown language kept on load: %q", c.WT.Language)
	}
}

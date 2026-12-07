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

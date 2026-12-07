package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestResolveLinux(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths: filepath joins with backslashes and /home/u is not absolute on Windows")
	}
	d, err := Resolve("linux", env(nil), "/home/u")
	if err != nil || d.Config != "/home/u/.config/LoveThunder" || d.State != "/home/u/.local/state/LoveThunder" ||
		d.Logs != "/home/u/.local/state/LoveThunder/logs" {
		t.Fatalf("linux default: %+v %v", d, err)
	}
	// Flatpak sets the XDG vars to the per-app dirs
	fp := env(map[string]string{"XDG_CONFIG_HOME": "/home/u/.var/app/x/config", "XDG_STATE_HOME": "/home/u/.var/app/x/.local/state"})
	d, _ = Resolve("linux", fp, "/home/u")
	if d.Config != "/home/u/.var/app/x/config/LoveThunder" || d.State != "/home/u/.var/app/x/.local/state/LoveThunder" {
		t.Fatalf("flatpak: %+v", d)
	}
	old := env(map[string]string{"FLATPAK_ID": "x", "XDG_CONFIG_HOME": "/home/u/.var/app/x/config"})
	d, _ = Resolve("linux", old, "/home/u")
	if d.State != "/home/u/.var/app/x/.local/state/LoveThunder" {
		t.Fatalf("flatpak without XDG_STATE_HOME: %+v", d)
	}
	// relative XDG values are ignored
	d, _ = Resolve("linux", env(map[string]string{"XDG_CONFIG_HOME": "rel"}), "/home/u")
	if d.Config != "/home/u/.config/LoveThunder" {
		t.Fatalf("relative xdg: %+v", d)
	}
	if _, err := Resolve("linux", env(nil), ""); err == nil {
		t.Fatal("no home and no XDG must fail, not fall back to the binary dir")
	}
}

func TestResolveWindows(t *testing.T) {
	d, err := Resolve("windows", env(map[string]string{"APPDATA": `C:\Users\u\AppData\Roaming`}), "")
	if err != nil || d.Config != filepath.Join(`C:\Users\u\AppData\Roaming`, "LoveThunder") || d.Logs != filepath.Join(d.Config, "logs") {
		t.Fatalf("windows: %+v %v", d, err)
	}
	if _, err := Resolve("windows", env(nil), "x"); err == nil {
		t.Fatal("no APPDATA must fail")
	}
}

func TestMigrate(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old", "config.json")
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, []byte(`{"panelPort":9000}`), 0o644)
	dst := filepath.Join(dir, "new", "LoveThunder", "config.json")
	from, err := Migrate(dst, []string{filepath.Join(dir, "missing.json"), old})
	if err != nil || from != old {
		t.Fatalf("migrate: %q %v", from, err)
	}
	if b, _ := os.ReadFile(dst); string(b) != `{"panelPort":9000}` {
		t.Fatalf("copied: %s", b)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("old file must stay")
	}
	if fi, _ := os.Stat(dst); fi.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
		t.Fatalf("mode %v", fi.Mode())
	}
	// never overwrite an existing config
	os.WriteFile(old, []byte(`{"panelPort":1}`), 0o644)
	if from, _ := Migrate(dst, []string{old}); from != "" {
		t.Fatal("overwrote existing config")
	}
}

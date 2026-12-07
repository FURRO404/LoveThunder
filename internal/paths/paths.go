// Package paths finds where Love Thunder keeps its config, state and logs.
//
// Linux:   config $XDG_CONFIG_HOME/LoveThunder (~/.config/LoveThunder),
//
//	state and logs $XDG_STATE_HOME/LoveThunder (~/.local/state/LoveThunder).
//	Inside the Flatpak these XDG vars point into ~/.var/app/<app-id>/.
//
// Windows: everything in %APPDATA%\LoveThunder (logs in a logs subfolder).
//
// Nothing is ever written next to the binary.
package paths

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// App is the folder name used in every base dir.
const App = "LoveThunder"

// Dirs are the folders the app writes to.
type Dirs struct {
	Config string `json:"config"`
	State  string `json:"state"`
	Logs   string `json:"logs"`
}

// ConfigFile is the default config path.
func (d Dirs) ConfigFile() string { return filepath.Join(d.Config, "config.json") }

// StateFile holds small runtime state (first-run notice, update check time).
func (d Dirs) StateFile() string { return filepath.Join(d.State, "state.json") }

// LogFile is the current log file.
func (d Dirs) LogFile() string { return filepath.Join(d.Logs, "lovethunder.log") }

// LockFile guards against a second running copy.
func (d Dirs) LockFile() string { return filepath.Join(d.State, "instance.lock") }

// InstanceFile tells a second launch where the running panel is.
func (d Dirs) InstanceFile() string { return filepath.Join(d.State, "instance.json") }

// Default resolves the dirs for this OS and user.
func Default() (Dirs, error) {
	home, _ := os.UserHomeDir()
	return Resolve(runtime.GOOS, os.Getenv, home)
}

// Resolve is Default with the environment passed in, for tests.
func Resolve(goos string, env func(string) string, home string) (Dirs, error) {
	abs := func(p string) string { // XDG says relative paths are invalid and must be ignored
		if p != "" && filepath.IsAbs(p) {
			return p
		}
		return ""
	}
	switch goos {
	case "windows":
		base := env("APPDATA")
		if base == "" {
			return Dirs{}, errors.New("%APPDATA% is not set")
		}
		d := filepath.Join(base, App)
		return Dirs{Config: d, State: d, Logs: filepath.Join(d, "logs")}, nil
	case "darwin":
		if home == "" {
			return Dirs{}, errors.New("no home directory")
		}
		d := filepath.Join(home, "Library", "Application Support", App)
		return Dirs{Config: d, State: d, Logs: filepath.Join(home, "Library", "Logs", App)}, nil
	}
	cfg, state := abs(env("XDG_CONFIG_HOME")), abs(env("XDG_STATE_HOME"))
	if state == "" && cfg != "" && env("FLATPAK_ID") != "" {
		// old Flatpak versions do not set XDG_STATE_HOME; host ~/.local/state is not
		// reachable from the sandbox, so use the per-app ~/.var/app/<id>/.local/state
		state = filepath.Join(filepath.Dir(cfg), ".local", "state")
	}
	if (cfg == "" || state == "") && home == "" {
		return Dirs{}, errors.New("neither $HOME nor $XDG_CONFIG_HOME / $XDG_STATE_HOME is set")
	}
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	s := filepath.Join(state, App)
	return Dirs{Config: filepath.Join(cfg, App), State: s, Logs: filepath.Join(s, "logs")}, nil
}

// Ensure creates the dirs, owner-only.
func (d Dirs) Ensure() error {
	for _, p := range []string{d.Config, d.State, d.Logs} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// LegacyConfigs are places older builds could have used: when the user config dir was
// unknown they fell back to the working dir, and portable setups kept it beside the exe.
func LegacyConfigs() []string {
	var out []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		out = append(out, filepath.Join(dir, App, "config.json"), filepath.Join(dir, "config.json"))
	}
	if wd, err := os.Getwd(); err == nil {
		out = append(out, filepath.Join(wd, App, "config.json"))
	}
	return out
}

// Migrate copies the first legacy config it finds to dst when dst does not exist yet.
// The old file is left alone (it may sit next to the binary, which is read-only for us).
// It returns the path it copied from, or "".
func Migrate(dst string, legacy []string) (string, error) {
	if _, err := os.Stat(dst); err == nil || !errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	for _, src := range legacy {
		if src == dst {
			continue
		}
		in, err := os.Open(src)
		if err != nil {
			continue
		}
		defer in.Close()
		if fi, err := in.Stat(); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return "", err
		}
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(out, io.LimitReader(in, 4<<20)); err != nil {
			out.Close()
			os.Remove(dst)
			return "", err
		}
		return src, out.Close()
	}
	return "", nil
}

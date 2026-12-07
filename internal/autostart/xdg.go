package autostart

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// XDG writes $XDG_CONFIG_HOME/autostart/<AppID>.desktop.
type XDG struct {
	Dir  string // the autostart dir
	Exec string // absolute path of the binary
}

// NewXDG uses $XDG_CONFIG_HOME/autostart (or ~/.config/autostart) and the running binary.
func NewXDG() (*XDG, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" || !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		base = filepath.Join(home, ".config")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return &XDG{Dir: filepath.Join(base, "autostart"), Exec: exe}, nil
}

func (x *XDG) path() string { return filepath.Join(x.Dir, AppID+".desktop") }

// Method describes the file.
func (x *XDG) Method() string { return "XDG autostart entry " + x.path() }

// Enabled is true when our entry exists and is not hidden or disabled.
func (x *XDG) Enabled() (bool, error) {
	b, err := os.ReadFile(x.path())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if strings.EqualFold(l, "Hidden=true") || strings.EqualFold(l, "X-GNOME-Autostart-enabled=false") {
			return false, nil
		}
	}
	return true, nil
}

// Set writes or removes the entry.
func (x *XDG) Set(on bool) error {
	if !on {
		err := os.Remove(x.path())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(x.Dir, 0o700); err != nil {
		return err
	}
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Love Thunder
Comment=Start Love Thunder in the background at login
Exec=%s
Icon=%s
Terminal=false
NoDisplay=true
X-GNOME-Autostart-enabled=true
`, ExecQuote(x.Exec), AppID)
	tmp := x.path() + ".tmp"
	if err := os.WriteFile(tmp, []byte(entry), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, x.path())
}

// ExecQuote quotes one argument for a desktop entry Exec key: double quotes with \ " ` $
// escaped, then every backslash doubled for the string type, and % doubled.
func ExecQuote(arg string) string {
	var b strings.Builder
	for _, r := range arg {
		switch r {
		case '"', '`', '$', '\\':
			b.WriteString(`\\`) // escape for the quoting rules, itself escaped for the string type
			if r == '\\' {
				b.WriteString(`\\`)
				continue
			}
			b.WriteRune(r)
		case '%':
			b.WriteString("%%")
		default:
			b.WriteRune(r)
		}
	}
	return `"` + b.String() + `"`
}

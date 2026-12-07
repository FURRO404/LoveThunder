package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestXDG(t *testing.T) {
	x := &XDG{Dir: filepath.Join(t.TempDir(), "autostart"), Exec: "/opt/Love Thunder/lovethunder"}
	if on, err := x.Enabled(); on || err != nil {
		t.Fatalf("fresh: %v %v", on, err)
	}
	if err := x.Set(true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(x.Dir, AppID+".desktop"))
	if !strings.Contains(string(b), `Exec="/opt/Love Thunder/lovethunder"`) || !strings.HasPrefix(string(b), "[Desktop Entry]") {
		t.Fatalf("entry:\n%s", b)
	}
	if on, _ := x.Enabled(); !on {
		t.Fatal("not enabled after Set(true)")
	}
	// a user who hides the entry in their desktop settings turns it off
	os.WriteFile(filepath.Join(x.Dir, AppID+".desktop"), append(b, []byte("Hidden=true\n")...), 0o600)
	if on, _ := x.Enabled(); on {
		t.Fatal("Hidden=true must count as off")
	}
	if err := x.Set(false); err != nil {
		t.Fatal(err)
	}
	if on, _ := x.Enabled(); on {
		t.Fatal("still on")
	}
	if err := x.Set(false); err != nil {
		t.Fatalf("Set(false) twice: %v", err)
	}
}

func TestExecQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/bin/lovethunder": `"/usr/bin/lovethunder"`,
		`/a b/c"d`:             `"/a b/c\\"d"`,
		`/x/$HOME/50%`:         `"/x/\\$HOME/50%%"`,
		`/back\slash`:          `"/back\\\\slash"`,
	} {
		if got := ExecQuote(in); got != want {
			t.Errorf("ExecQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

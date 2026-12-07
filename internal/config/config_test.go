package config

import (
	"os"
	"path/filepath"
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

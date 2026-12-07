//go:build windows

package autostart

import "testing"

func TestRegistry(t *testing.T) {
	r := &Registry{Exec: `C:\Program Files\Love Thunder\LoveThunder.exe`, Name: "LoveThunderTest"}
	t.Cleanup(func() { r.Set(false) })
	if err := r.Set(true); err != nil {
		t.Fatal(err)
	}
	if on, err := r.Enabled(); !on || err != nil {
		t.Fatalf("after Set(true): %v %v", on, err)
	}
	if err := r.Set(false); err != nil {
		t.Fatal(err)
	}
	if on, _ := r.Enabled(); on {
		t.Fatal("still enabled")
	}
	if err := r.Set(false); err != nil {
		t.Fatalf("second Set(false): %v", err)
	}
}

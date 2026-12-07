package logx

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRotator(t *testing.T) {
	p := filepath.Join(t.TempDir(), "logs", "lovethunder.log")
	r := &Rotator{Path: p, MaxSize: 100, Keep: 2}
	defer r.Close()
	line := strings.Repeat("x", 39) + "\n" // 40 bytes
	for i := 0; i < 12; i++ {
		if _, err := r.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{p, p + ".1", p + ".2"} {
		fi, err := os.Stat(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if fi.Size() > 100 {
			t.Errorf("%s is %d bytes, over the limit", f, fi.Size())
		}
		if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v", f, fi.Mode().Perm())
		}
	}
	if _, err := os.Stat(p + ".3"); !os.IsNotExist(err) {
		t.Error("kept more files than Keep")
	}
}

func TestRingAndVerbose(t *testing.T) {
	r := NewRing(3)
	for i := 0; i < 5; i++ {
		fmt.Fprintf(r, "line %d\n", i)
	}
	if got := r.Lines(); len(got) != 3 || got[0] != "line 2" || got[2] != "line 4" {
		t.Fatalf("ring: %v", got)
	}

	var buf bytes.Buffer
	old := log.Writer()
	defer log.SetOutput(old)
	log.SetOutput(scrub{&buf})
	SetVerbose(false)
	Debugf("hidden")
	SetVerbose(true)
	Debugf("shown token=abc123")
	SetVerbose(false)
	out := buf.String()
	if strings.Contains(out, "hidden") || !strings.Contains(out, "debug: shown") || strings.Contains(out, "abc123") {
		t.Fatalf("output: %q", out)
	}
}

func TestSetupAndTail(t *testing.T) {
	p := filepath.Join(t.TempDir(), "lovethunder.log")
	old := log.Writer()
	defer log.SetOutput(old)
	ring, rot, err := Setup(p, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer rot.Close()
	log.Print("hello password=hunter2")
	if l := ring.Lines(); len(l) != 1 || !strings.Contains(l[0], "hello") || strings.Contains(l[0], "hunter2") {
		t.Fatalf("ring: %v", l)
	}
	if tail := Tail(p, 5); len(tail) != 1 || strings.Contains(tail[0], "hunter2") {
		t.Fatalf("file: %v", tail)
	}
}

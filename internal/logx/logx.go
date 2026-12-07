// Package logx sends the app log to a size-rotated file, stderr and an in-memory ring
// buffer (for diagnostics), scrubbing secrets on the way. Verbose lines only show when
// verbose logging is on.
package logx

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"lovethunder/internal/redact"
)

// Defaults for rotation.
const (
	MaxSize = 1 << 20 // bytes per file
	Keep    = 3       // rotated files kept: .1 .. .3
)

var verbose atomic.Bool

// SetVerbose turns verbose logging on or off.
func SetVerbose(on bool) { verbose.Store(on) }

// Verbose reports whether verbose logging is on.
func Verbose() bool { return verbose.Load() }

// Debugf logs only in verbose mode.
func Debugf(format string, args ...any) {
	if verbose.Load() {
		log.Output(2, "debug: "+fmt.Sprintf(format, args...))
	}
}

// Rotator is an io.Writer that starts a new file when the current one would pass MaxSize.
// Files are owner-only.
type Rotator struct {
	Path    string
	MaxSize int64
	Keep    int

	mu   sync.Mutex
	f    *os.File
	size int64
}

func (r *Rotator) open() error {
	if err := os.MkdirAll(filepath.Dir(r.Path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(r.Path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	r.f, r.size = f, fi.Size()
	return nil
}

func (r *Rotator) rotate() error {
	if r.f != nil {
		r.f.Close()
		r.f = nil
	}
	keep := r.Keep
	if keep <= 0 {
		keep = Keep
	}
	os.Remove(fmt.Sprintf("%s.%d", r.Path, keep))
	for i := keep - 1; i >= 1; i-- {
		os.Rename(fmt.Sprintf("%s.%d", r.Path, i), fmt.Sprintf("%s.%d", r.Path, i+1))
	}
	os.Rename(r.Path, r.Path+".1")
	return r.open()
}

// Write appends p, rotating first when needed.
func (r *Rotator) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	max := r.MaxSize
	if max <= 0 {
		max = MaxSize
	}
	if r.f == nil {
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	if r.size > 0 && r.size+int64(len(p)) > max {
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

// Close closes the current file.
func (r *Rotator) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}

// Ring keeps the last N lines written to it.
type Ring struct {
	mu    sync.Mutex
	n     int
	lines []string
}

// NewRing keeps n lines.
func NewRing(n int) *Ring { return &Ring{n: n} }

// Write splits p into lines and keeps the newest.
func (r *Ring) Write(p []byte) (int, error) {
	sc := bufio.NewScanner(bytes.NewReader(p))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	r.mu.Lock()
	defer r.mu.Unlock()
	for sc.Scan() {
		r.lines = append(r.lines, sc.Text())
	}
	if len(r.lines) > r.n {
		r.lines = append([]string(nil), r.lines[len(r.lines)-r.n:]...)
	}
	return len(p), nil
}

// Lines returns a copy of the kept lines, oldest first.
func (r *Ring) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lines...)
}

// scrub removes secrets before the line reaches any output.
type scrub struct{ w io.Writer }

func (s scrub) Write(p []byte) (int, error) {
	if _, err := s.w.Write([]byte(redact.Secrets(string(p)))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// fanout writes to every writer and ignores failures (a GUI build on Windows has no stderr;
// a full disk must not stop the app).
type fanout []io.Writer

func (f fanout) Write(p []byte) (int, error) {
	for _, w := range f {
		w.Write(p)
	}
	return len(p), nil
}

// Setup points the standard logger at file (rotated), stderr and the returned ring.
// If the file cannot be opened, logging carries on without it.
func Setup(file string, ringLines int) (*Ring, *Rotator, error) {
	ring := NewRing(ringLines)
	rot := &Rotator{Path: file, MaxSize: MaxSize, Keep: Keep}
	var err error
	outs := fanout{ring, os.Stderr}
	if err = rot.open(); err == nil {
		outs = fanout{rot, ring, os.Stderr}
	}
	log.SetOutput(scrub{outs})
	log.SetFlags(log.LstdFlags)
	return ring, rot, err
}

// Tail returns up to n last lines of a file (for -diagnose without a running copy).
func Tail(path string, n int) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	if len(b) > 256<<10 {
		b = b[len(b)-256<<10:]
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

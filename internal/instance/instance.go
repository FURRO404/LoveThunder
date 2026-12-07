// Package instance keeps one copy of Love Thunder running per user.
//
// The first copy holds an exclusive OS lock on a lock file (flock on Linux, LockFileEx on
// Windows; the OS drops it when the process dies, so a crash leaves no stale lock) and
// writes its panel URL to an info file. A second launch fails to take the lock, reads
// the URL, checks that a Love Thunder panel answers there, opens it and exits.
package instance

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrRunning means another copy holds the lock.
var ErrRunning = errors.New("Love Thunder is already running")

// Lock is a held single-instance lock.
type Lock struct{ f *os.File }

// Acquire takes the lock at path, or returns ErrRunning.
func Acquire(path string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return &Lock{f: f}, nil
}

// Release drops the lock.
func (l *Lock) Release() {
	if l != nil && l.f != nil {
		unlockFile(l.f)
		l.f.Close()
		l.f = nil
	}
}

// Info is what the running copy publishes.
type Info struct {
	PID int    `json:"pid"`
	URL string `json:"url"` // http://127.0.0.1:8112/
}

// WriteInfo saves the info file, owner-only.
func WriteInfo(path string, i Info) error {
	b, _ := json.Marshal(i)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ReadInfo loads the info file.
func ReadInfo(path string) (Info, error) {
	var i Info
	b, err := os.ReadFile(path)
	if err != nil {
		return i, err
	}
	err = json.Unmarshal(b, &i)
	return i, err
}

// Probe reports whether a Love Thunder panel answers at url.
func Probe(url string) bool {
	if !strings.HasPrefix(url, "http://127.0.0.1:") && !strings.HasPrefix(url, "http://localhost:") &&
		!strings.HasPrefix(url, "http://[::1]:") {
		return false // only ever open a local panel
	}
	c := http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(strings.TrimSuffix(url, "/") + "/api/status")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var s struct {
		Version *string `json:"version"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&s) == nil && s.Version != nil
}

// Handoff is the second-launch path: wait up to wait for the running copy to publish a
// panel that answers, then call open with its URL.
func Handoff(infoPath string, wait time.Duration, open func(string)) error {
	deadline := time.Now().Add(wait)
	for {
		if i, err := ReadInfo(infoPath); err == nil && Probe(i.URL) {
			open(i.URL)
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("another copy holds the lock but its panel does not answer; quit it from the tray or end it in the task manager")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

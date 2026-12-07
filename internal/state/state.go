// Package state keeps small facts between runs (not settings): the accepted notice and
// the last update check. It lives in the state folder, owner-only.
package state

import (
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"lovethunder/internal/config"
)

// Data is the file content.
type Data struct {
	NoticeAccepted int       `json:"noticeAccepted,omitempty"` // version of the first-run notice the user accepted
	UpdateChecked  time.Time `json:"updateChecked,omitempty"`  // last time the releases API was asked
	UpdateLatest   string    `json:"updateLatest,omitempty"`   // newest release tag seen
	UpdateURL      string    `json:"updateUrl,omitempty"`      // its release page
}

// Store reads and writes the file. A zero Store (no path) keeps data in memory only.
type Store struct {
	Path string
	mu   sync.Mutex
	d    Data
}

// Open loads the file; a missing or broken file gives empty data.
func Open(path string) (*Store, error) {
	s := &Store{Path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s.d); err != nil {
		s.d = Data{}
		return s, err
	}
	return s, nil
}

// Get returns a copy of the data.
func (s *Store) Get() Data { s.mu.Lock(); defer s.mu.Unlock(); return s.d }

// Update changes the data and saves it.
func (s *Store) Update(f func(*Data)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.d)
	if s.Path == "" {
		return nil
	}
	b, _ := json.MarshalIndent(s.d, "", "  ")
	return config.WriteFileAtomic(s.Path, b)
}

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/drug-recall-nsq-alert-subscriber/internal/recall"
)

// Store keeps the register in memory and on disk in one plain JSON file. There
// is no database and no server. The file holds the medicines a pharmacy stocks,
// the recall lists it has imported and its append-only quarantine log, so it is
// written only to its owner (mode 0600) and saved atomically: a temporary file
// in the same directory, flushed, then renamed over the old one, so a crash or
// a full disk leaves the previous good file intact rather than half a new one.
type Store struct {
	mu       sync.RWMutex
	path     string
	register *recall.Register
}

// OpenStore loads the data file, or starts an empty register if there is not
// one yet. A file that exists but is empty or unreadable is refused rather than
// opened as new, because opening a cut-off file as empty would silently discard
// the quarantine log — the one record a pharmacy must be able to produce.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, register: recall.New()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start fresh", absolute)
	}
	loaded := recall.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON (it may be truncated): %w", absolute, err)
	}
	loaded.Normalise()
	s.register = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the owner always knows which file they are editing.
func (s *Store) Path() string { return s.path }

// Read runs fn against the register under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(r *recall.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn against a copy of the register under a write lock, saves the
// copy, and only then makes it the register. If fn or the save fails, memory
// and disk both still hold what they held before.
func (s *Store) Write(fn func(r *recall.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := clone(s.register)
	if err != nil {
		return err
	}
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.register = next
	return nil
}

// Replace swaps the whole register for an imported one, used by a backup
// restore. It is still saved atomically before it takes effect.
func (s *Store) Replace(next *recall.Register) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next.Normalise()
	if err := s.save(next); err != nil {
		return err
	}
	s.register = next
	return nil
}

func clone(r *recall.Register) (*recall.Register, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("could not copy the register: %w", err)
	}
	next := recall.New()
	if err := json.Unmarshal(raw, next); err != nil {
		return nil, fmt.Errorf("could not copy the register: %w", err)
	}
	next.Normalise()
	return next, nil
}

func (s *Store) save(register *recall.Register) error {
	raw, err := json.MarshalIndent(register, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the register: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// The register names a pharmacy's stock and its recall history. It is
	// readable by its owner and nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}

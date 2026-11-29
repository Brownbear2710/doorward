package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// Store is the live service list. HTTP handlers read it on every request while
// a PUT may replace it, so the slice is guarded by a RWMutex and only swapped
// after the new file is safely on disk.
type Store struct {
	path string
	mu   sync.RWMutex
	list []Service
}

// DefaultPath resolves services.json next to the executable. An empty result
// means the store can serve an empty list but cannot persist a replacement.
func DefaultPath() string {
	exe, err := os.Executable()
	if err != nil {
		log.Printf("locate executable: %v; services.json is unavailable", err)
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "services.json")
}

// NewStore loads services.json once at startup. A missing file is a fresh
// install and stays silent; a broken or invalid file is logged once. Both
// start from an empty list, so every tile and proxy comes from the file.
func NewStore(path string) *Store {
	if path == "" {
		path = DefaultPath()
	}
	store := &Store{path: path, list: []Service{}}
	if path == "" {
		return store
	}

	services, err := LoadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return store
	}
	if err != nil {
		log.Printf("%v; using an empty service list", err)
		return store
	}

	log.Printf("loaded %d services from %s", len(services), path)
	store.list = services
	return store
}

// List returns a copy so callers cannot mutate the live list; it is never nil
// so the API always encodes [] instead of null.
func (s *Store) List() []Service {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.list) == 0 {
		return []Service{}
	}
	list := make([]Service, len(s.list))
	copy(list, s.list)
	return list
}

// Replace validates and persists the complete list, then swaps it in. If any
// step fails the previous list and the file on disk stay untouched.
func (s *Store) Replace(services []Service) error {
	if err := Validate(services); err != nil {
		return err
	}
	if s.path == "" {
		return errors.New("cannot locate executable to store services.json")
	}
	// A nil slice would be written as null, which LoadFile rejects.
	if services == nil {
		services = []Service{}
	}
	if err := writeServices(s.path, services); err != nil {
		return err
	}

	list := make([]Service, len(services))
	copy(list, services)
	s.mu.Lock()
	s.list = list
	s.mu.Unlock()
	return nil
}

// writeServices writes a sibling temp file and renames it over the target, so
// a crash or a failed write never leaves a truncated services.json behind.
func writeServices(path string, services []Service) error {
	data, err := json.MarshalIndent(services, "", "  ")
	if err != nil {
		return fmt.Errorf("write services: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), ".services-*.json")
	if err != nil {
		return fmt.Errorf("write services: %w", err)
	}
	name := tmp.Name()
	// The rename consumes the temp file; every other path must clean it up.
	defer func() { _ = os.Remove(name) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write services: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write services: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write services: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("write services: %w", err)
	}
	return nil
}

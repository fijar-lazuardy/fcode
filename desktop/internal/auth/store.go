package auth

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Store keeps one credential per environment in a 0600 JSON file.
type Store struct {
	path string
	mu   sync.Mutex
}

type storeFile struct {
	Environments []Credential `json:"environments"`
}

func NewStore(path string) *Store { return &Store{path: path} }

func (s *Store) Load() ([]Credential, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// Put adds a credential or replaces the one for the same environment (re-pair).
func (s *Store) Put(c Credential) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	creds, err := s.load()
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(creds, func(e Credential) bool { return e.EnvironmentID == c.EnvironmentID }); i >= 0 {
		creds[i] = c
	} else {
		creds = append(creds, c)
	}
	return s.save(creds)
}

func (s *Store) Remove(environmentID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	creds, err := s.load()
	if err != nil {
		return err
	}
	return s.save(slices.DeleteFunc(creds, func(e Credential) bool { return e.EnvironmentID == environmentID }))
}

func (s *Store) load() ([]Credential, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f storeFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	return f.Environments, nil
}

// save writes a temp file created 0600 and renames it over the old one, so a
// crash never leaves a torn file and the tokens are never world-readable.
func (s *Store) save(creds []Credential) error {
	data, err := json.MarshalIndent(storeFile{Environments: creds}, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".credentials-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

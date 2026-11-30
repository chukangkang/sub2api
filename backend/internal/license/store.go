package license

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrNoState indicates that no persisted license state exists yet.
var ErrNoState = errors.New("license: no persisted state")

// persistedState survives restarts so the grace window is not reset by a
// crash or a deploy that happens while the license server is unreachable.
type persistedState struct {
	LicenseKey  string    `json:"license_key"`
	MachineCode string    `json:"machine_code"`
	LastSuccess time.Time `json:"last_success"`
	ExpiresAt   time.Time `json:"expires_at"`
	CheckedAt   time.Time `json:"checked_at"`
	Blocked     bool      `json:"blocked"`
	BlockReason string    `json:"block_reason"`
}

// Store persists license state in a local JSON file with atomic replace.
type Store struct {
	path string
}

// NewStore returns a store writing to path. An empty path disables persistence.
func NewStore(path string) *Store {
	return &Store{path: path}
}

func (s *Store) disabled() bool {
	return s == nil || s.path == ""
}

// Load reads the persisted state or returns ErrNoState.
func (s *Store) Load() (persistedState, error) {
	if s.disabled() {
		return persistedState{}, ErrNoState
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return persistedState{}, ErrNoState
		}
		return persistedState{}, fmt.Errorf("license: read state: %w", err)
	}
	var st persistedState
	if err := json.Unmarshal(raw, &st); err != nil {
		return persistedState{}, fmt.Errorf("license: decode state: %w", err)
	}
	return st, nil
}

// Save writes the state atomically (temp file + rename).
func (s *Store) Save(st persistedState) error {
	if s.disabled() {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("license: create state dir: %w", err)
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("license: encode state: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("license: write state: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("license: replace state: %w", err)
	}
	return nil
}

package licenseserver

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Blocking reasons returned to the client. They must match the client-side
// constants in internal/license so operators see one vocabulary.
const (
	ReasonUnknownLicense  = "unknown_license"
	ReasonMachineMismatch = "machine_mismatch"
	ReasonExpired         = "expired"
	ReasonRevoked         = "revoked"
)

// LicenseKeyPrefix prefixes every issued license key.
const LicenseKeyPrefix = "lic_"

// Record is one issued license.
type Record struct {
	LicenseKey  string    `json:"license_key"`
	MachineCode string    `json:"machine_code"`
	ExpiresAt   time.Time `json:"expires_at"`
	Revoked     bool      `json:"revoked"`
	RevokedNote string    `json:"revoked_note,omitempty"`
	Note        string    `json:"note,omitempty"`
	IssuedAt    time.Time  `json:"issued_at"`
	RenewedAt   *time.Time `json:"renewed_at,omitempty"`
}

// CheckResponse is the authoritative answer sent to the client.
type CheckResponse struct {
	Valid     bool       `json:"valid"`
	Reason    string     `json:"reason,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// IssueRequest describes a license to issue.
type IssueRequest struct {
	MachineCode string
	ExpiresAt   time.Time
	Note        string
}

// Store keeps licenses in a JSON file guarded by a mutex. The volume is
// low (one record per deployment), so a file is enough and keeps the license
// server dependency-free.
type Store struct {
	path string
	now  func() time.Time

	mu       sync.RWMutex
	licenses map[string]Record
}

// NewStore loads (or initializes) the license store at path.
func NewStore(path string, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	s := &Store{path: path, now: now, licenses: map[string]Record{}}
	s.load()
	return s
}

func (s *Store) load() {
	if s.path == "" {
		return
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var records []Record
	if err := json.Unmarshal(raw, &records); err != nil {
		return
	}
	for _, rec := range records {
		s.licenses[rec.LicenseKey] = rec
	}
}

func (s *Store) persistLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("licenseserver: create dir: %w", err)
	}
	records := make([]Record, 0, len(s.licenses))
	for _, rec := range s.licenses {
		records = append(records, rec)
	}
	raw, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("licenseserver: encode store: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("licenseserver: write store: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("licenseserver: replace store: %w", err)
	}
	return nil
}

// Issue creates a license bound to a machine code.
func (s *Store) Issue(req IssueRequest) (Record, error) {
	machine := strings.TrimSpace(req.MachineCode)
	if machine == "" {
		return Record{}, errors.New("licenseserver: machine code is required")
	}
	if req.ExpiresAt.IsZero() {
		return Record{}, errors.New("licenseserver: expiry is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := generateLicenseKey()
	if err != nil {
		return Record{}, err
	}
	rec := Record{
		LicenseKey:  key,
		MachineCode: machine,
		ExpiresAt:   req.ExpiresAt.UTC(),
		Note:        strings.TrimSpace(req.Note),
		IssuedAt:    s.now().UTC(),
	}
	s.licenses[key] = rec
	if err := s.persistLocked(); err != nil {
		delete(s.licenses, key)
		return Record{}, err
	}
	return rec, nil
}

// Check answers whether a license is usable on the given machine.
func (s *Store) Check(licenseKey, machineCode string) CheckResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rec, ok := s.licenses[strings.TrimSpace(licenseKey)]
	if !ok {
		return CheckResponse{Valid: false, Reason: ReasonUnknownLicense}
	}
	if rec.Revoked {
		return CheckResponse{Valid: false, Reason: ReasonRevoked}
	}
	if !strings.EqualFold(strings.TrimSpace(rec.MachineCode), strings.TrimSpace(machineCode)) {
		return CheckResponse{Valid: false, Reason: ReasonMachineMismatch}
	}
	if !s.now().Before(rec.ExpiresAt) {
		return CheckResponse{Valid: false, Reason: ReasonExpired}
	}
	expires := rec.ExpiresAt
	return CheckResponse{Valid: true, ExpiresAt: &expires}
}

// Revoke marks a license unusable.
func (s *Store) Revoke(licenseKey, note string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.licenses[strings.TrimSpace(licenseKey)]
	if !ok {
		return errors.New("licenseserver: unknown license key")
	}
	rec.Revoked = true
	rec.RevokedNote = strings.TrimSpace(note)
	s.licenses[rec.LicenseKey] = rec
	return s.persistLocked()
}

// Renew extends a license expiry.
func (s *Store) Renew(licenseKey string, expiresAt time.Time) error {
	if expiresAt.IsZero() {
		return errors.New("licenseserver: expiry is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.licenses[strings.TrimSpace(licenseKey)]
	if !ok {
		return errors.New("licenseserver: unknown license key")
	}
	rec.ExpiresAt = expiresAt.UTC()
	now := s.now().UTC()
	rec.RenewedAt = &now
	rec.Revoked = false
	rec.RevokedNote = ""
	s.licenses[rec.LicenseKey] = rec
	return s.persistLocked()
}

// List returns all licenses, newest issue first.
func (s *Store) List() []Record {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Record, 0, len(s.licenses))
	for _, rec := range s.licenses {
		out = append(out, rec)
	}
	// Deterministic ordering without pulling in sort by time only:
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].IssuedAt.After(out[j-1].IssuedAt); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func generateLicenseKey() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("licenseserver: generate license key: %w", err)
	}
	return LicenseKeyPrefix + hex.EncodeToString(buf), nil
}

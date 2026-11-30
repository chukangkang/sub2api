package license

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// TestEndToEndManagerAgainstFakeServer wires the real HTTP client and the real
// manager against a fake authorization server, which is the closest thing to
// the production path without standing up the full gateway.
func TestEndToEndManagerAgainstFakeServer(t *testing.T) {
	var issuedAt time.Time
	expiresAt := time.Now().Add(24 * time.Hour).UTC()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/license/check" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var req CheckRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		issuedAt = time.Now()
		if req.LicenseKey != "lic_ok" || req.MachineCode != "mc1_host" {
			_ = json.NewEncoder(w).Encode(map[string]any{"valid": false, "reason": "machine_mismatch"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"valid":      true,
			"expires_at": expiresAt.Format(time.RFC3339),
		})
	}))
	defer srv.Close()

	cfg := Config{
		ServerURL:     srv.URL,
		Key:           "lic_ok",
		MachineCode:   "mc1_host",
		CheckInterval: time.Hour,
		GracePeriod:   2 * time.Hour,
		Timeout:       5 * time.Second,
		StateFile:     filepath.Join(t.TempDir(), "state.json"),
	}
	m := NewManager(cfg, NewHTTPClient(HTTPClientOptions{BaseURL: cfg.ServerURL, Timeout: cfg.Timeout}))

	if m.Snapshot().Allowed {
		t.Fatal("expected blocked before the first check")
	}
	if err := m.CheckNow(context.Background()); err != nil {
		t.Fatalf("CheckNow: %v", err)
	}
	snap := m.Snapshot()
	if !snap.Allowed {
		t.Fatalf("expected allowed, got %+v", snap)
	}
	if !snap.ExpiresAt.Equal(expiresAt.Truncate(time.Second)) {
		t.Fatalf("expiry mismatch: %v vs %v", snap.ExpiresAt, expiresAt)
	}
	if issuedAt.IsZero() {
		t.Fatal("fake server was never called")
	}

	// Same state file, different license key → no inherited grace.
	other := cfg
	other.Key = "lic_other"
	m2 := NewManager(other, NewHTTPClient(HTTPClientOptions{BaseURL: other.ServerURL, Timeout: other.Timeout}))
	if m2.Snapshot().Allowed {
		t.Fatal("different license key must not inherit persisted state")
	}
}

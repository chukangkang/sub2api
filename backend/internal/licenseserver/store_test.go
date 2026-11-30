package licenseserver

import (
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(filepath.Join(t.TempDir(), "licenses.json"), func() time.Time {
		return time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	})
}

func TestIssueAndCheck(t *testing.T) {
	s := newTestStore(t)
	expires := time.Date(2027, 11, 30, 10, 0, 0, 0, time.UTC)

	rec, err := s.Issue(IssueRequest{MachineCode: "mc1_a", ExpiresAt: expires, Note: "customer A"})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if rec.LicenseKey == "" {
		t.Fatal("expected a license key")
	}
	if rec.MachineCode != "mc1_a" {
		t.Fatalf("unexpected machine code %q", rec.MachineCode)
	}

	res := s.Check(rec.LicenseKey, "mc1_a")
	if !res.Valid {
		t.Fatalf("expected valid, got %+v", res)
	}
	if res.ExpiresAt == nil || !res.ExpiresAt.Equal(expires) {
		t.Fatalf("unexpected expiry %v", res.ExpiresAt)
	}
}

func TestCheckUnknownKey(t *testing.T) {
	s := newTestStore(t)
	res := s.Check("lic_missing", "mc1_a")
	if res.Valid {
		t.Fatal("unknown key must be invalid")
	}
	if res.Reason != ReasonUnknownLicense {
		t.Fatalf("unexpected reason %q", res.Reason)
	}
}

func TestCheckMachineMismatch(t *testing.T) {
	s := newTestStore(t)
	rec, err := s.Issue(IssueRequest{MachineCode: "mc1_a", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	res := s.Check(rec.LicenseKey, "mc1_b")
	if res.Valid {
		t.Fatal("machine mismatch must be invalid")
	}
	if res.Reason != ReasonMachineMismatch {
		t.Fatalf("unexpected reason %q", res.Reason)
	}
}

func TestCheckExpired(t *testing.T) {
	s := newTestStore(t)
	rec, err := s.Issue(IssueRequest{MachineCode: "mc1_a", ExpiresAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	res := s.Check(rec.LicenseKey, "mc1_a")
	if res.Valid {
		t.Fatal("expired license must be invalid")
	}
	if res.Reason != ReasonExpired {
		t.Fatalf("unexpected reason %q", res.Reason)
	}
}

func TestCheckRevoked(t *testing.T) {
	s := newTestStore(t)
	rec, err := s.Issue(IssueRequest{MachineCode: "mc1_a", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if err := s.Revoke(rec.LicenseKey, "fraud"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}

	res := s.Check(rec.LicenseKey, "mc1_a")
	if res.Valid {
		t.Fatal("revoked license must be invalid")
	}
	if res.Reason != ReasonRevoked {
		t.Fatalf("unexpected reason %q", res.Reason)
	}
}

func TestRevokeUnknownKey(t *testing.T) {
	s := newTestStore(t)
	if err := s.Revoke("lic_missing", "x"); err == nil {
		t.Fatal("expected error revoking unknown key")
	}
}

func TestStorePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "licenses.json")
	first := NewStore(path, time.Now)
	rec, err := first.Issue(IssueRequest{MachineCode: "mc1_a", ExpiresAt: time.Now().Add(24 * time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	second := NewStore(path, time.Now)
	if res := second.Check(rec.LicenseKey, "mc1_a"); !res.Valid {
		t.Fatalf("expected persisted license to validate, got %+v", res)
	}
}

func TestIssueRequiresMachineCodeAndExpiry(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Issue(IssueRequest{ExpiresAt: time.Now().Add(time.Hour)}); err == nil {
		t.Fatal("expected error without machine code")
	}
	if _, err := s.Issue(IssueRequest{MachineCode: "mc1_a"}); err == nil {
		t.Fatal("expected error without expiry")
	}
}

func TestListAndRenew(t *testing.T) {
	s := newTestStore(t)
	rec, err := s.Issue(IssueRequest{MachineCode: "mc1_a", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	newExpiry := time.Now().Add(365 * 24 * time.Hour)
	if err := s.Renew(rec.LicenseKey, newExpiry); err != nil {
		t.Fatalf("Renew: %v", err)
	}
	list := s.List()
	if len(list) != 1 {
		t.Fatalf("expected 1 license, got %d", len(list))
	}
	if !list[0].ExpiresAt.Equal(newExpiry) {
		t.Fatalf("renew did not apply: %v", list[0].ExpiresAt)
	}
}

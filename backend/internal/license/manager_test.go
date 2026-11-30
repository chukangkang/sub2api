package license

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

type fakeClient struct {
	result    CheckResult
	err       error
	calls     int
	lastReq   CheckRequest
	callDelay time.Duration
}

func (f *fakeClient) Check(_ context.Context, req CheckRequest) (CheckResult, error) {
	f.calls++
	f.lastReq = req
	if f.callDelay > 0 {
		time.Sleep(f.callDelay)
	}
	return f.result, f.err
}

func newTestConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		ServerURL:     "https://license.example.test",
		Key:           "lic_test_key",
		MachineCode:   "mc1_deadbeef",
		CheckInterval: time.Hour,
		GracePeriod:   2 * time.Hour,
		StateFile:     filepath.Join(t.TempDir(), "state.json"),
	}
}

func fixedClock(ts time.Time) func() time.Time {
	return func() time.Time { return ts }
}

func TestConfigEnabled(t *testing.T) {
	cfg := newTestConfig(t)
	if !cfg.Enabled() {
		t.Fatal("expected enabled when server url and key are set")
	}

	for _, mutate := range []func(*Config){
		func(c *Config) { c.ServerURL = "" },
		func(c *Config) { c.Key = "" },
		func(c *Config) { c.ServerURL = "   " },
	} {
		c := cfg
		mutate(&c)
		if c.Enabled() {
			t.Fatalf("expected disabled for %+v", c)
		}
	}
}

func TestManagerDisabledDoesNotGate(t *testing.T) {
	cfg := newTestConfig(t)
	cfg.ServerURL = ""
	m := NewManager(cfg, &fakeClient{})
	snap := m.Snapshot()
	if !snap.Allowed {
		t.Fatalf("disabled license must not gate traffic, got %+v", snap)
	}
}

func TestManagerBlocksBeforeFirstSuccess(t *testing.T) {
	cfg := newTestConfig(t)
	m := NewManager(cfg, &fakeClient{})
	m.now = fixedClock(time.Now())

	snap := m.Snapshot()
	if snap.Allowed {
		t.Fatalf("expected blocked before first successful check, got %+v", snap)
	}
	if snap.Reason == "" {
		t.Fatal("expected a blocking reason")
	}
}

func TestManagerSuccessAllowsAndPersists(t *testing.T) {
	cfg := newTestConfig(t)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	client := &fakeClient{result: CheckResult{Valid: true, ExpiresAt: now.Add(24 * time.Hour)}}
	m := NewManager(cfg, client)
	m.now = fixedClock(now)

	if err := m.CheckNow(context.Background()); err != nil {
		t.Fatalf("CheckNow: %v", err)
	}
	if client.lastReq.LicenseKey != cfg.Key || client.lastReq.MachineCode != cfg.MachineCode {
		t.Fatalf("unexpected request: %+v", client.lastReq)
	}
	if snap := m.Snapshot(); !snap.Allowed {
		t.Fatalf("expected allowed after success, got %+v", snap)
	}

	// A fresh manager sharing the state file must keep the grace window.
	restarted := NewManager(cfg, &fakeClient{})
	restarted.now = fixedClock(now.Add(90 * time.Minute))
	if snap := restarted.Snapshot(); !snap.Allowed {
		t.Fatalf("expected persisted grace to survive restart, got %+v", snap)
	}
}

func TestManagerAllowsWithinGraceOnFailure(t *testing.T) {
	cfg := newTestConfig(t)
	base := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

	seed := NewManager(cfg, &fakeClient{result: CheckResult{Valid: true}})
	seed.now = fixedClock(base)
	if err := seed.CheckNow(context.Background()); err != nil {
		t.Fatalf("seed CheckNow: %v", err)
	}

	m := NewManager(cfg, &fakeClient{err: errors.New("network down")})
	m.now = fixedClock(base.Add(2*time.Hour - time.Minute))
	if err := m.CheckNow(context.Background()); err == nil {
		t.Fatal("expected transport error to be returned")
	}
	if snap := m.Snapshot(); !snap.Allowed {
		t.Fatalf("expected grace period to keep traffic allowed, got %+v", snap)
	}
}

func TestManagerBlocksAfterGraceExpires(t *testing.T) {
	cfg := newTestConfig(t)
	base := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

	seed := NewManager(cfg, &fakeClient{result: CheckResult{Valid: true}})
	seed.now = fixedClock(base)
	if err := seed.CheckNow(context.Background()); err != nil {
		t.Fatalf("seed CheckNow: %v", err)
	}

	m := NewManager(cfg, &fakeClient{err: errors.New("network down")})
	m.now = fixedClock(base.Add(2*time.Hour + time.Minute))
	_ = m.CheckNow(context.Background())

	snap := m.Snapshot()
	if snap.Allowed {
		t.Fatalf("expected blocked after grace period, got %+v", snap)
	}
	if snap.Reason != ReasonGraceExpired {
		t.Fatalf("expected reason %q, got %q", ReasonGraceExpired, snap.Reason)
	}
}

func TestManagerBlocksImmediatelyWhenServerRejects(t *testing.T) {
	cfg := newTestConfig(t)
	base := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

	ok := NewManager(cfg, &fakeClient{result: CheckResult{Valid: true}})
	ok.now = fixedClock(base)
	if err := ok.CheckNow(context.Background()); err != nil {
		t.Fatalf("seed CheckNow: %v", err)
	}

	rejected := NewManager(cfg, &fakeClient{result: CheckResult{Valid: false, Reason: "machine_mismatch"}})
	rejected.now = fixedClock(base.Add(time.Minute))
	if err := rejected.CheckNow(context.Background()); err != nil {
		t.Fatalf("CheckNow: %v", err)
	}

	snap := rejected.Snapshot()
	if snap.Allowed {
		t.Fatalf("server rejection must block immediately (no grace), got %+v", snap)
	}
	if snap.Reason != "machine_mismatch" {
		t.Fatalf("expected server reason to surface, got %q", snap.Reason)
	}
}

func TestManagerBlocksWhenLicenseExpired(t *testing.T) {
	cfg := newTestConfig(t)
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

	m := NewManager(cfg, &fakeClient{result: CheckResult{
		Valid:     true,
		ExpiresAt: now.Add(-time.Minute),
	}})
	m.now = fixedClock(now)
	if err := m.CheckNow(context.Background()); err != nil {
		t.Fatalf("CheckNow: %v", err)
	}

	snap := m.Snapshot()
	if snap.Allowed {
		t.Fatalf("expected expired license to block, got %+v", snap)
	}
	if snap.Reason != ReasonExpired {
		t.Fatalf("expected reason %q, got %q", ReasonExpired, snap.Reason)
	}
}

func TestManagerRecoversAfterRejection(t *testing.T) {
	cfg := newTestConfig(t)
	base := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

	client := &fakeClient{result: CheckResult{Valid: false, Reason: "revoked"}}
	m := NewManager(cfg, client)
	m.now = fixedClock(base)
	_ = m.CheckNow(context.Background())
	if m.Snapshot().Allowed {
		t.Fatal("expected blocked")
	}

	client.result = CheckResult{Valid: true}
	base = base.Add(time.Hour)
	m.now = fixedClock(base)
	if err := m.CheckNow(context.Background()); err != nil {
		t.Fatalf("CheckNow: %v", err)
	}
	if snap := m.Snapshot(); !snap.Allowed {
		t.Fatalf("expected recovery after a later success, got %+v", snap)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	store := NewStore(path)

	if _, err := store.Load(); !errors.Is(err, ErrNoState) {
		t.Fatalf("expected ErrNoState, got %v", err)
	}

	want := persistedState{
		LicenseKey:  "k",
		MachineCode: "m",
		LastSuccess: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC),
		ExpiresAt:   time.Date(2027, 11, 30, 10, 0, 0, 0, time.UTC),
		Blocked:     true,
		BlockReason: "revoked",
	}
	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.LicenseKey != want.LicenseKey || got.MachineCode != want.MachineCode ||
		!got.LastSuccess.Equal(want.LastSuccess) || !got.ExpiresAt.Equal(want.ExpiresAt) ||
		got.Blocked != want.Blocked || got.BlockReason != want.BlockReason {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, want)
	}
}

func TestStoreIgnoresLicenseKeyChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	store := NewStore(path)
	if err := store.Save(persistedState{
		LicenseKey:  "old",
		MachineCode: "m",
		LastSuccess: time.Now(),
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	cfg := newTestConfig(t)
	cfg.StateFile = path
	cfg.Key = "new"
	m := NewManager(cfg, &fakeClient{})
	m.now = fixedClock(time.Now())
	if snap := m.Snapshot(); snap.Allowed {
		t.Fatalf("state from a different license key must not grant access, got %+v", snap)
	}
}

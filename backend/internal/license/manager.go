package license

import (
	"context"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// Manager owns the remote license state machine. It checks the license every
// CheckInterval in the background and keeps the gateway open while the last
// successful check is within GracePeriod.
type Manager struct {
	cfg    Config
	client Client
	store  *Store
	now    func() time.Time

	mu          sync.RWMutex
	state       persistedState
	lastErr     string
	started     atomic.Bool
	startupOnce sync.Once
}

// NewManager loads any persisted state for the configured license key.
func NewManager(cfg Config, client Client) *Manager {
	cfg = cfg.withDefaults()
	m := &Manager{
		cfg:    cfg,
		client: client,
		store:  NewStore(cfg.StateFile),
		now:    time.Now,
	}
	if !cfg.Enabled() {
		return m
	}
	st, err := m.store.Load()
	if err != nil {
		if err != ErrNoState {
			log.Printf("license: failed to load state: %v", err)
		}
		return m
	}
	// State from another license key must never extend the grace window.
	if st.LicenseKey != cfg.Key {
		return m
	}
	m.state = st
	return m
}

// Start launches the background check loop. It is safe to call more than once.
func (m *Manager) Start(ctx context.Context) {
	if !m.cfg.Enabled() {
		log.Print("license: remote verification is not configured, gateway gate disabled")
		return
	}
	m.startupOnce.Do(func() {
		m.started.Store(true)
		go m.loop(ctx)
	})
}

func (m *Manager) loop(ctx context.Context) {
	m.checkAndLog(ctx)

	ticker := time.NewTicker(m.cfg.CheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.checkAndLog(ctx)
		}
	}
}

func (m *Manager) checkAndLog(ctx context.Context) {
	if err := m.CheckNow(ctx); err != nil {
		log.Printf("license: check failed: %v (grace active: %t)", err, m.Snapshot().Allowed)
		return
	}
	snap := m.Snapshot()
	if !snap.Allowed {
		log.Printf("license: gateway disabled, reason=%s expires_at=%s", snap.Reason, formatTime(snap.ExpiresAt))
		return
	}
	log.Printf("license: check ok, expires_at=%s", formatTime(snap.ExpiresAt))
}

// CheckNow performs one synchronous check against the license server.
func (m *Manager) CheckNow(ctx context.Context) error {
	if !m.cfg.Enabled() {
		return nil
	}
	if m.cfg.MachineCode == "" {
		// Without a machine code the server cannot bind the license, and a
		// failed binding must not silently look like a transport outage.
		m.mu.Lock()
		m.state.Blocked = true
		m.state.BlockReason = ReasonMachineCodeUnavailable
		m.state.CheckedAt = m.now()
		m.persistLocked()
		m.mu.Unlock()
		return fmt.Errorf("license: machine code is unavailable")
	}
	if m.client == nil {
		return fmt.Errorf("license: no client configured")
	}

	res, err := m.client.Check(ctx, CheckRequest{LicenseKey: m.cfg.Key, MachineCode: m.cfg.MachineCode})
	now := m.now()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.state.LicenseKey = m.cfg.Key
	m.state.MachineCode = m.cfg.MachineCode
	m.state.CheckedAt = now

	if err != nil {
		m.lastErr = err.Error()
		m.persistLocked()
		return err
	}

	m.lastErr = ""
	if res.Valid {
		m.state.LastSuccess = now
		m.state.ExpiresAt = res.ExpiresAt
		m.state.Blocked = false
		m.state.BlockReason = ""
	} else {
		m.state.Blocked = true
		if res.Reason != "" {
			m.state.BlockReason = res.Reason
		} else {
			m.state.BlockReason = ReasonRejected
		}
	}
	m.persistLocked()
	return nil
}

func (m *Manager) persistLocked() {
	if m.store == nil {
		return
	}
	if err := m.store.Save(m.state); err != nil {
		// Persistence failures must not change the in-memory decision, but they
		// do mean the grace window will not survive a restart.
		m.lastErr = err.Error()
	}
}

// Snapshot returns the current gate decision, recomputed against the clock so
// an expired grace window blocks even if the background loop is stalled.
func (m *Manager) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshotLocked(m.now())
}

func (m *Manager) snapshotLocked(now time.Time) Snapshot {
	snap := Snapshot{
		LastSuccess: m.state.LastSuccess,
		ExpiresAt:   m.state.ExpiresAt,
		CheckedAt:   m.state.CheckedAt,
		LastError:   m.lastErr,
	}
	if !m.cfg.Enabled() {
		snap.Allowed = false
		snap.Reason = ReasonDisabled
		return snap
	}
	if m.state.Blocked {
		snap.Allowed = false
		snap.Reason = m.state.BlockReason
		if snap.Reason == "" {
			snap.Reason = ReasonRejected
		}
		return snap
	}
	if m.state.LastSuccess.IsZero() {
		snap.Allowed = false
		snap.Reason = ReasonNeverVerified
		return snap
	}
	if !m.state.ExpiresAt.IsZero() && !now.Before(m.state.ExpiresAt) {
		snap.Allowed = false
		snap.Reason = ReasonExpired
		return snap
	}
	if now.Sub(m.state.LastSuccess) > m.cfg.GracePeriod {
		snap.Allowed = false
		snap.Reason = ReasonGraceExpired
		return snap
	}
	snap.Allowed = true
	return snap
}

// Config exposes the normalized configuration (used for diagnostics).
func (m *Manager) Config() Config { return m.cfg }

func formatTime(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return t.UTC().Format(time.RFC3339)
}

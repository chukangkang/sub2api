// Package license implements remote license verification for sub2api.
//
// The gateway keeps forwarding traffic as long as the most recent successful
// check is within the configured grace period. A server-side rejection
// (revoked license, machine mismatch, expired subscription) blocks immediately
// because it is an authoritative answer rather than a transport failure.
package license

import (
	"context"
	"strings"
	"time"
)

// Blocking reasons surfaced in Snapshot.Reason and the gateway error response.
const (
	ReasonDisabled               = "license_check_disabled"
	ReasonNeverVerified          = "license_never_verified"
	ReasonRejected               = "license_rejected"
	ReasonExpired                = "license_expired"
	ReasonGraceExpired           = "license_grace_expired"
	ReasonMachineCodeUnavailable = "machine_code_unavailable"
)

const (
	defaultCheckInterval = time.Hour
	defaultGracePeriod   = 2 * time.Hour
	defaultHTTPTimeout   = 15 * time.Second
)

// Config is the runtime configuration for remote license verification.
// An empty ServerURL or Key disables the gate entirely, which keeps upgrades
// backwards compatible for installations that have not onboarded yet.
type Config struct {
	ServerURL     string
	Key           string
	MachineCode   string
	CheckInterval time.Duration
	GracePeriod   time.Duration
	Timeout       time.Duration
	StateFile     string
}

// Enabled reports whether remote license verification is configured.
func (c Config) Enabled() bool {
	return strings.TrimSpace(c.ServerURL) != "" && strings.TrimSpace(c.Key) != ""
}

func (c Config) withDefaults() Config {
	if c.CheckInterval <= 0 {
		c.CheckInterval = defaultCheckInterval
	}
	if c.GracePeriod <= 0 {
		c.GracePeriod = defaultGracePeriod
	}
	if c.Timeout <= 0 {
		c.Timeout = defaultHTTPTimeout
	}
	c.ServerURL = strings.TrimRight(strings.TrimSpace(c.ServerURL), "/")
	c.Key = strings.TrimSpace(c.Key)
	c.MachineCode = strings.TrimSpace(c.MachineCode)
	c.StateFile = strings.TrimSpace(c.StateFile)
	return c
}

// CheckRequest is the payload sent to the license server.
type CheckRequest struct {
	LicenseKey  string `json:"license_key"`
	MachineCode string `json:"machine_code"`
}

// CheckResult is the authoritative answer from the license server.
type CheckResult struct {
	Valid     bool
	Reason    string
	ExpiresAt time.Time
}

// Client checks a license against the remote authorization server.
type Client interface {
	Check(ctx context.Context, req CheckRequest) (CheckResult, error)
}

// Snapshot is the immutable view consumed by the gateway middleware.
type Snapshot struct {
	Allowed     bool
	Reason      string
	LastSuccess time.Time
	ExpiresAt   time.Time
	CheckedAt   time.Time
	LastError   string
}

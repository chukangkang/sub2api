package license

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const checkPath = "/api/v1/license/check"

// HTTPClientOptions configures the remote license client.
type HTTPClientOptions struct {
	BaseURL   string
	Timeout   time.Duration
	UserAgent string
	// HTTPClient allows tests to inject a custom transport.
	HTTPClient *http.Client
}

type httpClient struct {
	baseURL   string
	userAgent string
	client    *http.Client
}

type checkResponse struct {
	Valid     bool   `json:"valid"`
	Reason    string `json:"reason"`
	ExpiresAt string `json:"expires_at"`
}

// NewHTTPClient builds the default remote license client.
func NewHTTPClient(opts HTTPClientOptions) Client {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = "sub2api-license"
	}
	return &httpClient{
		baseURL:   strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		userAgent: userAgent,
		client:    hc,
	}
}

func (c *httpClient) Check(ctx context.Context, req CheckRequest) (CheckResult, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return CheckResult{}, fmt.Errorf("license: encode request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+checkPath, bytes.NewReader(payload))
	if err != nil {
		return CheckResult{}, fmt.Errorf("license: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", c.userAgent)

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return CheckResult{}, fmt.Errorf("license: check request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return CheckResult{}, fmt.Errorf("license: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CheckResult{}, fmt.Errorf("license: check returned HTTP %d: %s", resp.StatusCode, truncate(string(body), 256))
	}

	var decoded checkResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return CheckResult{}, fmt.Errorf("license: decode response: %w", err)
	}

	result := CheckResult{Valid: decoded.Valid, Reason: strings.TrimSpace(decoded.Reason)}
	if raw := strings.TrimSpace(decoded.ExpiresAt); raw != "" {
		expiresAt, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return CheckResult{}, fmt.Errorf("license: invalid expires_at %q: %w", raw, err)
		}
		result.ExpiresAt = expiresAt
	}
	if !result.Valid && result.Reason == "" {
		result.Reason = ReasonRejected
	}
	return result, nil
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

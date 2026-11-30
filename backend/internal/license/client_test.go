package license

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPClientCheckSuccess(t *testing.T) {
	var gotPath string
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("unexpected content type %q", ct)
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"valid":      true,
			"expires_at": "2027-01-02T03:04:05Z",
		})
	}))
	defer srv.Close()

	client := NewHTTPClient(HTTPClientOptions{BaseURL: srv.URL, Timeout: 5 * time.Second})
	res, err := client.Check(context.Background(), CheckRequest{LicenseKey: "lic_k", MachineCode: "mc1_x"})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !res.Valid {
		t.Fatalf("expected valid, got %+v", res)
	}
	if gotPath != "/api/v1/license/check" {
		t.Fatalf("unexpected path %q", gotPath)
	}
	if gotBody["license_key"] != "lic_k" || gotBody["machine_code"] != "mc1_x" {
		t.Fatalf("unexpected body: %+v", gotBody)
	}
	want := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	if !res.ExpiresAt.Equal(want) {
		t.Fatalf("unexpected expires_at: %v", res.ExpiresAt)
	}
}

func TestHTTPClientTrailingSlashBaseURL(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"valid":true}`))
	}))
	defer srv.Close()

	client := NewHTTPClient(HTTPClientOptions{BaseURL: srv.URL + "/", Timeout: 5 * time.Second})
	if _, err := client.Check(context.Background(), CheckRequest{}); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if gotPath != "/api/v1/license/check" {
		t.Fatalf("unexpected path %q", gotPath)
	}
}

func TestHTTPClientCheckRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"valid":false,"reason":"machine_mismatch"}`))
	}))
	defer srv.Close()

	client := NewHTTPClient(HTTPClientOptions{BaseURL: srv.URL, Timeout: 5 * time.Second})
	res, err := client.Check(context.Background(), CheckRequest{})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Valid {
		t.Fatal("expected invalid")
	}
	if res.Reason != "machine_mismatch" {
		t.Fatalf("unexpected reason %q", res.Reason)
	}
}

func TestHTTPClientNon2xxIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream exploded"))
	}))
	defer srv.Close()

	client := NewHTTPClient(HTTPClientOptions{BaseURL: srv.URL, Timeout: 5 * time.Second})
	if _, err := client.Check(context.Background(), CheckRequest{}); err == nil {
		t.Fatal("expected error for HTTP 502")
	}
}

func TestHTTPClientMalformedJSONIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not json"))
	}))
	defer srv.Close()

	client := NewHTTPClient(HTTPClientOptions{BaseURL: srv.URL, Timeout: 5 * time.Second})
	if _, err := client.Check(context.Background(), CheckRequest{}); err == nil {
		t.Fatal("expected decode error")
	}
}

func TestHTTPClientHonorsTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	client := NewHTTPClient(HTTPClientOptions{BaseURL: srv.URL, Timeout: 50 * time.Millisecond})
	_, err := client.Check(context.Background(), CheckRequest{})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "timeout") &&
		!strings.Contains(strings.ToLower(err.Error()), "deadline") {
		t.Logf("timeout surfaced as: %v", err)
	}
}

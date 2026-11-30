package licenseserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func newTestRouter(t *testing.T, adminToken string) (*gin.Engine, *Store) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store := NewStore(filepath.Join(t.TempDir(), "licenses.json"), time.Now)
	r := gin.New()
	RegisterRoutes(r, store, adminToken)
	return r, store
}

func postJSON(r *gin.Engine, path, token string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestCheckRequiresValidLicense(t *testing.T) {
	r, store := newTestRouter(t, "admin-secret")
	rec, err := store.Issue(IssueRequest{MachineCode: "mc1_a", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	resp := postJSON(r, "/api/v1/license/check", "", CheckRequest{LicenseKey: rec.LicenseKey, MachineCode: "mc1_a"})
	if resp.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", resp.Code, resp.Body.String())
	}
	var out CheckResponse
	if err := json.Unmarshal(resp.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.Valid {
		t.Fatalf("expected valid, got %+v", out)
	}
}

func TestCheckRejectsBadRequest(t *testing.T) {
	r, _ := newTestRouter(t, "admin-secret")
	resp := postJSON(r, "/api/v1/license/check", "", map[string]string{})
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", resp.Code, resp.Body.String())
	}
}

func TestAdminRequiresToken(t *testing.T) {
	r, _ := newTestRouter(t, "admin-secret")

	resp := postJSON(r, "/api/v1/admin/licenses", "", map[string]any{
		"machine_code": "mc1_a",
		"expires_at":   time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	})
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.Code)
	}

	resp = postJSON(r, "/api/v1/admin/licenses", "wrong", map[string]any{
		"machine_code": "mc1_a",
		"expires_at":   time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	})
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", resp.Code)
	}
}

func TestAdminDisabledWhenTokenUnset(t *testing.T) {
	r, _ := newTestRouter(t, "")
	resp := postJSON(r, "/api/v1/admin/licenses", "", map[string]any{
		"machine_code": "mc1_a",
		"expires_at":   time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	})
	if resp.Code == http.StatusOK || resp.Code < 400 {
		t.Fatalf("expected admin to be closed when no token configured, got %d", resp.Code)
	}
}

func TestIssueRevokeRenewFlow(t *testing.T) {
	r, store := newTestRouter(t, "admin-secret")
	expires := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)

	resp := postJSON(r, "/api/v1/admin/licenses", "admin-secret", map[string]any{
		"machine_code": "mc1_a",
		"expires_at":   expires.Format(time.RFC3339),
		"note":         "customer A",
	})
	if resp.Code != http.StatusCreated {
		t.Fatalf("issue: unexpected status %d: %s", resp.Code, resp.Body.String())
	}
	var issued Record
	if err := json.Unmarshal(resp.Body.Bytes(), &issued); err != nil {
		t.Fatalf("decode issued: %v", err)
	}

	// valid
	chk := postJSON(r, "/api/v1/license/check", "", CheckRequest{LicenseKey: issued.LicenseKey, MachineCode: "mc1_a"})
	var chkOut CheckResponse
	_ = json.Unmarshal(chk.Body.Bytes(), &chkOut)
	if !chkOut.Valid {
		t.Fatalf("expected valid, got %+v", chkOut)
	}

	// revoke → invalid
	rev := postJSON(r, "/api/v1/admin/licenses/"+issued.LicenseKey+"/revoke", "admin-secret", map[string]any{"note": "fraud"})
	if rev.Code != http.StatusOK {
		t.Fatalf("revoke: unexpected status %d: %s", rev.Code, rev.Body.String())
	}
	chk = postJSON(r, "/api/v1/license/check", "", CheckRequest{LicenseKey: issued.LicenseKey, MachineCode: "mc1_a"})
	_ = json.Unmarshal(chk.Body.Bytes(), &chkOut)
	if chkOut.Valid || chkOut.Reason != ReasonRevoked {
		t.Fatalf("expected revoked, got %+v", chkOut)
	}

	// renew → valid again with new expiry
	newExpiry := time.Now().Add(365 * 24 * time.Hour).UTC().Truncate(time.Second)
	ren := postJSON(r, "/api/v1/admin/licenses/"+issued.LicenseKey+"/renew", "admin-secret", map[string]any{
		"expires_at": newExpiry.Format(time.RFC3339),
	})
	if ren.Code != http.StatusOK {
		t.Fatalf("renew: unexpected status %d: %s", ren.Code, ren.Body.String())
	}
	chk = postJSON(r, "/api/v1/license/check", "", CheckRequest{LicenseKey: issued.LicenseKey, MachineCode: "mc1_a"})
	_ = json.Unmarshal(chk.Body.Bytes(), &chkOut)
	if !chkOut.Valid {
		t.Fatalf("expected valid after renew, got %+v", chkOut)
	}
	if !store.List()[0].ExpiresAt.Equal(newExpiry) {
		t.Fatalf("renew did not persist: %v", store.List()[0].ExpiresAt)
	}
}

func TestListLicenses(t *testing.T) {
	r, store := newTestRouter(t, "admin-secret")
	if _, err := store.Issue(IssueRequest{MachineCode: "mc1_a", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatalf("Issue: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/licenses", nil)
	req.Header.Set("Authorization", "Bearer admin-secret")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	var list []Record
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(list) != 1 || list[0].MachineCode != "mc1_a" {
		t.Fatalf("unexpected list: %+v", list)
	}
}

func TestHealthz(t *testing.T) {
	r, _ := newTestRouter(t, "admin-secret")
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

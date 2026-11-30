package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/license"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func newLicenseGateRouter(snapshot func() license.Snapshot) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(LicenseGate(snapshot))
	r.POST("/v1/messages", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	r.POST("/v1/chat/completions", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	r.POST("/v1beta/models/gemini-pro:generateContent", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	return r
}

func serveLicenseGate(r *gin.Engine, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, nil)
	r.ServeHTTP(rec, req)
	return rec
}

func TestLicenseGateAllowsWhenValid(t *testing.T) {
	r := newLicenseGateRouter(func() license.Snapshot {
		return license.Snapshot{Allowed: true, LastSuccess: time.Now()}
	})

	rec := serveLicenseGate(r, "/v1/messages")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Empty(t, rec.Header().Get(licenseStatusHeader))
}

func TestLicenseGateNilSnapshotAllows(t *testing.T) {
	r := newLicenseGateRouter(nil)
	rec := serveLicenseGate(r, "/v1/messages")
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestLicenseGateBlocksAnthropic(t *testing.T) {
	r := newLicenseGateRouter(func() license.Snapshot {
		return license.Snapshot{Allowed: false, Reason: license.ReasonGraceExpired}
	})

	rec := serveLicenseGate(r, "/v1/messages")
	require.Equal(t, http.StatusForbidden, rec.Code)
	body := rec.Body.String()
	require.Equal(t, "error", gjson.Get(body, "type").String(), body)
	require.Equal(t, "permission_error", gjson.Get(body, "error.type").String(), body)
	require.Contains(t, gjson.Get(body, "error.message").String(), license.ReasonGraceExpired)
	require.Equal(t, license.ReasonGraceExpired, rec.Header().Get(licenseStatusHeader))
}

func TestLicenseGateBlocksOpenAI(t *testing.T) {
	r := newLicenseGateRouter(func() license.Snapshot {
		return license.Snapshot{Allowed: false, Reason: license.ReasonNeverVerified}
	})

	rec := serveLicenseGate(r, "/v1/chat/completions")
	require.Equal(t, http.StatusForbidden, rec.Code)
	body := rec.Body.String()
	require.Equal(t, license.ReasonNeverVerified, gjson.Get(body, "error.code").String(), body)
	require.Equal(t, "invalid_request_error", gjson.Get(body, "error.type").String(), body)
}

func TestLicenseGateBlocksGemini(t *testing.T) {
	r := newLicenseGateRouter(func() license.Snapshot {
		return license.Snapshot{Allowed: false, Reason: license.ReasonExpired}
	})

	rec := serveLicenseGate(r, "/v1beta/models/gemini-pro:generateContent")
	require.Equal(t, http.StatusForbidden, rec.Code)
	body := rec.Body.String()
	require.Equal(t, "PERMISSION_DENIED", gjson.Get(body, "error.status").String(), body)
	require.Contains(t, gjson.Get(body, "error.message").String(), license.ReasonExpired)
}

func TestLicenseGateDoesNotLeakServerDetail(t *testing.T) {
	r := newLicenseGateRouter(func() license.Snapshot {
		return license.Snapshot{Allowed: false, Reason: "machine_mismatch", LastError: "dial tcp 10.0.0.1:443: connection refused"}
	})

	rec := serveLicenseGate(r, "/v1/messages")
	body := rec.Body.String()
	require.NotContains(t, body, "10.0.0.1")
	require.True(t, strings.Contains(body, "machine_mismatch"))
}

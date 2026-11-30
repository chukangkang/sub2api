package middleware

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/license"

	"github.com/gin-gonic/gin"
)

// licenseStatusHeader exposes the blocking reason to operators and clients
// without leaking upstream URLs or transport errors.
const licenseStatusHeader = "X-Sub2API-License-Status"

// LicenseGate blocks gateway traffic (model forwarding) when remote license
// verification is not valid. Administrative, auth and panel routes are not
// wrapped with this middleware, so operators can still sign in, fix the
// license and inspect logs while the gateway is disabled.
//
// A nil snapshot provider means "no gate" (license check not configured).
func LicenseGate(snapshot func() license.Snapshot) gin.HandlerFunc {
	if snapshot == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		snap := snapshot()
		if snap.Allowed {
			c.Next()
			return
		}
		reason := strings.TrimSpace(snap.Reason)
		if reason == "" {
			reason = "license_invalid"
		}
		message := "Sub2API license is not valid (" + reason + "). Please contact your administrator to renew the license."
		c.Header(licenseStatusHeader, reason)
		writeLicenseGateError(c, http.StatusForbidden, reason, message)
		c.Abort()
	}
}

type licenseErrorWriter func(c *gin.Context, status int, reason, message string)

func writeLicenseGateError(c *gin.Context, status int, reason, message string) {
	licenseGateWriterFor(c)(c, status, reason, message)
}

// licenseGateWriterFor selects the wire format by inbound protocol so clients
// get a parseable error for their own SDK.
func licenseGateWriterFor(c *gin.Context) licenseErrorWriter {
	path := ""
	if c.Request != nil && c.Request.URL != nil {
		path = c.Request.URL.Path
	}
	switch {
	case strings.HasPrefix(path, "/v1beta") || strings.HasPrefix(path, "/antigravity/v1beta"):
		return writeGoogleLicenseError
	case strings.Contains(path, "/messages"):
		return writeAnthropicLicenseError
	default:
		return writeOpenAILicenseError
	}
}

func writeAnthropicLicenseError(c *gin.Context, status int, _ string, message string) {
	c.JSON(status, gin.H{
		"type": "error",
		"error": gin.H{
			"type":    "permission_error",
			"message": message,
		},
	})
}

func writeOpenAILicenseError(c *gin.Context, status int, reason, message string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"message": message,
			"type":    "invalid_request_error",
			"code":    reason,
		},
	})
}

func writeGoogleLicenseError(c *gin.Context, status int, _ string, message string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"code":    status,
			"message": message,
			"status":  "PERMISSION_DENIED",
		},
	})
}

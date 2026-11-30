package licenseserver

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// CheckRequest 是客户端上报的授权校验请求体。
type CheckRequest struct {
	LicenseKey  string `json:"license_key"`
	MachineCode string `json:"machine_code"`
}

type issueRequestBody struct {
	MachineCode string `json:"machine_code"`
	ExpiresAt   string `json:"expires_at"`
	Note        string `json:"note"`
}

type renewRequestBody struct {
	ExpiresAt string `json:"expires_at"`
}

type revokeRequestBody struct {
	Note string `json:"note"`
}

// RegisterRoutes 注册授权服务的全部路由。
//
// 客户端只需要 POST /api/v1/license/check；管理接口必须带 Bearer token，
// 且 adminToken 为空时整组关闭（fail closed），避免裸奔的管理面。
func RegisterRoutes(r *gin.Engine, store *Store, adminToken string) {
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	r.POST("/api/v1/license/check", func(c *gin.Context) {
		var req CheckRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}
		if strings.TrimSpace(req.LicenseKey) == "" || strings.TrimSpace(req.MachineCode) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "license_key and machine_code are required"})
			return
		}
		c.JSON(http.StatusOK, store.Check(req.LicenseKey, req.MachineCode))
	})

	admin := r.Group("/api/v1/admin/licenses", requireAdminToken(adminToken))
	{
		admin.POST("", func(c *gin.Context) {
			var body issueRequestBody
			if err := c.ShouldBindJSON(&body); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
				return
			}
			expiresAt, err := time.Parse(time.RFC3339, strings.TrimSpace(body.ExpiresAt))
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "expires_at must be RFC3339"})
				return
			}
			rec, err := store.Issue(IssueRequest{
				MachineCode: body.MachineCode,
				ExpiresAt:   expiresAt,
				Note:        body.Note,
			})
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusCreated, rec)
		})

		admin.GET("", func(c *gin.Context) {
			c.JSON(http.StatusOK, store.List())
		})

		admin.POST("/:key/revoke", func(c *gin.Context) {
			var body revokeRequestBody
			_ = c.ShouldBindJSON(&body)
			if err := store.Revoke(c.Param("key"), body.Note); err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"status": "revoked"})
		})

		admin.POST("/:key/renew", func(c *gin.Context) {
			var body renewRequestBody
			if err := c.ShouldBindJSON(&body); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
				return
			}
			expiresAt, err := time.Parse(time.RFC3339, strings.TrimSpace(body.ExpiresAt))
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "expires_at must be RFC3339"})
				return
			}
			if err := store.Renew(c.Param("key"), expiresAt); err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"status": "renewed"})
		})
	}
}

// requireAdminToken enforces the static admin bearer token. An empty token
// disables the whole group: misconfiguration must not expose license issuance.
func requireAdminToken(token string) gin.HandlerFunc {
	token = strings.TrimSpace(token)
	if token == "" {
		return func(c *gin.Context) {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": "license admin API is disabled: admin token is not configured",
			})
		}
	}
	return func(c *gin.Context) {
		provided := strings.TrimSpace(strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer "))
		if subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid admin token"})
			return
		}
		c.Next()
	}
}

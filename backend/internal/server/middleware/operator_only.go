package middleware

import (
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// OperatorOnly 操作员权限中间件
// 仅允许 operator 角色访问（管理员与普通用户均被拒绝）。
// 用于账号管理、IP（代理）管理等基础设施类功能：这些功能已从管理员职责中剥离，
// 交由专职的操作员负责。
// 必须在 JWTAuth / AdminAuth 中间件之后使用。
func OperatorOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		role, ok := GetUserRoleFromContext(c)
		if !ok {
			AbortWithError(c, 401, "UNAUTHORIZED", "User not found in context")
			return
		}

		if role != service.RoleOperator {
			AbortWithError(c, 403, "FORBIDDEN", "Operator access required")
			return
		}

		c.Next()
	}
}
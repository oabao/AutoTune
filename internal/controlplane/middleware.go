package controlplane

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// RequireAuth 认证中间件：请求头 X-User-ID 识别用户（MVP 简化，生产走 OIDC/SSO）。
func RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetHeader("X-User-ID")
		if userID == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "未认证"})
			c.Abort()
			return
		}
		c.Set("user_id", userID)
		c.Next()
	}
}

// RequirePermission 授权中间件：按角色（X-User-Role）检查权限点。
func RequirePermission(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		role := c.GetHeader("X-User-Role")
		if !rbac.HasPermission(role, action) {
			c.JSON(http.StatusForbidden, gin.H{"error": "权限不足"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// Audit 审计中间件：请求完成后记录操作审计（docs《ControlPlane》16.2）。
func Audit(repo *store.Repository) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		actor := c.GetString("user_id")
		if actor == "" {
			actor = "anonymous"
		}
		_ = repo.Create(model.NewAuditLog(actor, c.Request.Method+" "+c.FullPath(),
			c.FullPath(), "SUCCESS"))
	}
}

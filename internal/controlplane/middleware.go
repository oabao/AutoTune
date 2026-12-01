package controlplane

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/auth"
	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// Gin context 键：RequireAuth 校验 token 后写入，供 RequirePermission / Audit 读取。
const (
	ctxUserID   = "user_id"
	ctxUserRole = "user_role"
	ctxUserOrg  = "user_org"
)

// RequireAuth 认证中间件：校验 `Authorization: Bearer <token>`。
// 校验通过后把 user_id / user_role / user_org 写入 context；不再信任 X-User-ID/X-User-Role header。
func RequireAuth(signer *auth.Signer) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := bearerToken(c.GetHeader("Authorization"))
		if !ok || signer == nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "未认证"})
			c.Abort()
			return
		}
		claims, err := signer.Verify(token)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "未认证"})
			c.Abort()
			return
		}
		c.Set(ctxUserID, claims.Sub)
		c.Set(ctxUserRole, claims.Role)
		c.Set(ctxUserOrg, claims.Org)
		c.Next()
	}
}

// bearerToken 从 Authorization header 解析 Bearer token。
func bearerToken(header string) (string, bool) {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return token, token != ""
}

// RequirePermission 授权中间件：从 context 读取角色，检查权限点。
func RequirePermission(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		role := c.GetString(ctxUserRole)
		if !rbac.HasPermission(role, action) {
			c.JSON(http.StatusForbidden, gin.H{"error": "权限不足"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// Audit 审计中间件：请求完成后记录操作审计（docs《ControlPlane》16.2）。
// 依赖 RequireAuth 在之前挂载写入的 user_id；无身份时记为 anonymous。
func Audit(repo *store.Repository) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		actor := c.GetString(ctxUserID)
		if actor == "" {
			actor = "anonymous"
		}
		_ = repo.Create(model.NewAuditLog(actor, c.Request.Method+" "+c.FullPath(),
			c.FullPath(), "SUCCESS"))
	}
}

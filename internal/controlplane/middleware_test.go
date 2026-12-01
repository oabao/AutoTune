package controlplane

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/auth"
)

// newTestSigner 构造固定 32 字节密钥的签名器，供 controlplane 各测试共享。
func newTestSigner(t *testing.T) *auth.Signer {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	s, err := auth.NewSigner(key, time.Hour)
	if err != nil {
		t.Fatalf("构造 signer 失败: %v", err)
	}
	return s
}

func issueToken(t *testing.T, s *auth.Signer, role string) string {
	t.Helper()
	token, _, err := s.Issue("usr_test", role, "org_test")
	if err != nil {
		t.Fatalf("签发 token 失败: %v", err)
	}
	return token
}

func TestRequireAuthRejectsAnonymous(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	s := newTestSigner(t)
	r.GET("/test", RequireAuth(s), func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/test", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("无 token 应返回 401，实际 %d", w.Code)
	}
}

// TestRequireAuthIgnoresLegacyHeaders 证明不再信任伪造的 X-User-ID/X-User-Role header。
func TestRequireAuthIgnoresLegacyHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	s := newTestSigner(t)
	r.GET("/test", RequireAuth(s), func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("X-User-ID", "usr-demo-admin")
	req.Header.Set("X-User-Role", "organization_admin")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("伪造 header 且无 token 应返回 401，实际 %d", w.Code)
	}
}

func TestRequireAuthRejectsBadToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	s := newTestSigner(t)
	r.GET("/test", RequireAuth(s), func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer not-a-valid-token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("错误 token 应返回 401，实际 %d", w.Code)
	}
}

func TestRequireAuthAllowsValidToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	s := newTestSigner(t)
	r.GET("/test", RequireAuth(s), func(c *gin.Context) {
		c.JSON(200, gin.H{
			"user_id":   c.GetString(ctxUserID),
			"user_role": c.GetString(ctxUserRole),
			"user_org":  c.GetString(ctxUserOrg),
		})
	})

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Authorization", "Bearer "+issueToken(t, s, "organization_admin"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("有效 token 应返回 200，实际 %d body=%s", w.Code, w.Body.String())
	}
	if w.Body.String() != `{"user_id":"usr_test","user_org":"org_test","user_role":"organization_admin"}` {
		t.Fatalf("context 未正确写入，body=%s", w.Body.String())
	}
}

func TestRequirePermissionReadsContextRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	s := newTestSigner(t)
	r.POST("/projects", RequireAuth(s), RequirePermission("create_project"),
		func(c *gin.Context) { c.JSON(201, gin.H{"ok": true}) })

	// viewer 角色：即便伪造 X-User-Role=project_owner 也仍按 token 角色 403。
	req := httptest.NewRequest("POST", "/projects", nil)
	req.Header.Set("Authorization", "Bearer "+issueToken(t, s, "viewer"))
	req.Header.Set("X-User-Role", "project_owner")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer 创建项目应返回 403（按 token 角色），实际 %d", w.Code)
	}

	// project_owner 角色：放行。
	req2 := httptest.NewRequest("POST", "/projects", nil)
	req2.Header.Set("Authorization", "Bearer "+issueToken(t, s, "project_owner"))
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusCreated {
		t.Fatalf("project_owner 创建项目应返回 201，实际 %d", w2.Code)
	}
}

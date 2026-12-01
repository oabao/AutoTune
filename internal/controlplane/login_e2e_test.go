package controlplane

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/store"
)

// TestLoginE2E 覆盖登录→token→受保护接口→伪造 header 401 的完整链路。
func TestLoginE2E(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("RSI_DEMO_ADMIN_PASSWORD", "admin123")

	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	if err := SeedDemoAdmin(repo); err != nil {
		t.Fatalf("seed 失败: %v", err)
	}

	signer := newTestSigner(t)
	authSvc := NewAuthService(repo, signer)

	r := gin.New()
	public := r.Group("/api/v1")
	public.POST("/auth/login", LoginHandler(authSvc))
	api := r.Group("/api/v1", RequireAuth(signer))
	api.GET("/programs", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"programs": []string{}}) })

	// 1) 登录拿 token。
	loginReq := httptest.NewRequest("POST", "/api/v1/auth/login",
		strings.NewReader(`{"username":"admin","password":"admin123"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	lw := httptest.NewRecorder()
	r.ServeHTTP(lw, loginReq)
	if lw.Code != http.StatusOK {
		t.Fatalf("登录应 200，实际 %d %s", lw.Code, lw.Body.String())
	}
	var loginResp LoginResponse
	if err := json.Unmarshal(lw.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("解析登录响应失败: %v", err)
	}
	if loginResp.Token == "" {
		t.Fatal("登录响应 token 为空")
	}
	if loginResp.User.Role != "organization_admin" || loginResp.User.OrgID != demoOrgID {
		t.Fatalf("登录用户信息不正确: %+v", loginResp.User)
	}

	// 2) 带 token 访问受保护接口 → 200。
	req := httptest.NewRequest("GET", "/api/v1/programs", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.Token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("带 token 应 200，实际 %d %s", w.Code, w.Body.String())
	}

	// 3) 不带 token，仅伪造 X-User-ID/X-User-Role → 401（证明不再信任 header）。
	req2 := httptest.NewRequest("GET", "/api/v1/programs", nil)
	req2.Header.Set("X-User-ID", "usr-demo-admin")
	req2.Header.Set("X-User-Role", "organization_admin")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("伪造 header 且无 token 应 401，实际 %d", w2.Code)
	}

	// 4) 篡改 token → 401。
	req3 := httptest.NewRequest("GET", "/api/v1/programs", nil)
	req3.Header.Set("Authorization", "Bearer "+loginResp.Token+"x")
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	if w3.Code != http.StatusUnauthorized {
		t.Fatalf("篡改 token 应 401，实际 %d", w3.Code)
	}
}

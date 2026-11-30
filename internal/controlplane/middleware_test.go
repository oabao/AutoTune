package controlplane

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/store"
)

func newTestEngine(t *testing.T) (*gin.Engine, *store.Repository) {
	t.Helper()
	gin.SetMode(gin.TestMode)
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
	return gin.New(), store.NewRepository(db)
}

func TestRequireAuthRejectsAnonymous(t *testing.T) {
	r, _ := newTestEngine(t)
	r.GET("/test", RequireAuth(), func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/test", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("无认证应返回 401，实际 %d", w.Code)
	}
}

func TestRequireAuthAllowsUser(t *testing.T) {
	r, _ := newTestEngine(t)
	r.GET("/test", RequireAuth(), func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("X-User-ID", "usr_1")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("有认证应返回 200，实际 %d", w.Code)
	}
}

func TestRequirePermissionDeniesInsufficientRole(t *testing.T) {
	r, _ := newTestEngine(t)
	r.POST("/projects", RequireAuth(), RequirePermission("create_project"),
		func(c *gin.Context) { c.JSON(201, gin.H{"ok": true}) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/projects", nil)
	req.Header.Set("X-User-ID", "usr_1")
	req.Header.Set("X-User-Role", "viewer")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer 创建项目应返回 403，实际 %d", w.Code)
	}
}

func TestRequirePermissionAllowsRole(t *testing.T) {
	r, _ := newTestEngine(t)
	r.POST("/projects", RequireAuth(), RequirePermission("create_project"),
		func(c *gin.Context) { c.JSON(201, gin.H{"ok": true}) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/projects", nil)
	req.Header.Set("X-User-ID", "usr_1")
	req.Header.Set("X-User-Role", "project_owner")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("project_owner 创建项目应返回 201，实际 %d", w.Code)
	}
}

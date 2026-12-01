package controlplane

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

func newAuthTestRepo(t *testing.T) *store.Repository {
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
	return store.NewRepository(db)
}

// seedLoginUser 创建带 bcrypt 密码的用户及其成员关系。
func seedLoginUser(t *testing.T, repo *store.Repository, name, password, role string) *model.User {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("bcrypt 失败: %v", err)
	}
	u := model.NewUser(name)
	u.PasswordHash = string(hash)
	if err := repo.Create(u); err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}
	org := model.NewOrganization("演示组织")
	if err := repo.Create(org); err != nil {
		t.Fatalf("创建组织失败: %v", err)
	}
	if err := repo.Create(model.NewMembership(u.ID, org.ID, role)); err != nil {
		t.Fatalf("创建成员关系失败: %v", err)
	}
	return u
}

func TestAuthServiceLoginSuccess(t *testing.T) {
	repo := newAuthTestRepo(t)
	u := seedLoginUser(t, repo, "admin", "admin123", "organization_admin")
	signer := newTestSigner(t)
	svc := NewAuthService(repo, signer)

	res, err := svc.Login("admin", "admin123")
	if err != nil {
		t.Fatalf("登录失败: %v", err)
	}
	if res.Token == "" || res.User.ID != u.ID || res.User.Role != "organization_admin" || res.User.OrgID == "" {
		t.Fatalf("登录响应非法: %+v", res)
	}
	claims, err := signer.Verify(res.Token)
	if err != nil {
		t.Fatalf("token 校验失败: %v", err)
	}
	if claims.Sub != u.ID || claims.Role != "organization_admin" {
		t.Fatalf("claims 不匹配: %+v", claims)
	}
}

func TestAuthServiceLoginWrongPassword(t *testing.T) {
	repo := newAuthTestRepo(t)
	seedLoginUser(t, repo, "admin", "admin123", "organization_admin")
	svc := NewAuthService(repo, newTestSigner(t))

	if _, err := svc.Login("admin", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("密码错误应返回 ErrInvalidCredentials，实际 %v", err)
	}
}

func TestAuthServiceLoginUserNotFound(t *testing.T) {
	repo := newAuthTestRepo(t)
	svc := NewAuthService(repo, newTestSigner(t))

	if _, err := svc.Login("ghost", "x"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("用户不存在应返回 ErrInvalidCredentials（防枚举），实际 %v", err)
	}
}

func TestAuthServiceLoginUserWithoutPassword(t *testing.T) {
	repo := newAuthTestRepo(t)
	u := model.NewUser("nopass")
	if err := repo.Create(u); err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}
	org := model.NewOrganization("o")
	_ = repo.Create(org)
	_ = repo.Create(model.NewMembership(u.ID, org.ID, "viewer"))

	svc := NewAuthService(repo, newTestSigner(t))
	if _, err := svc.Login("nopass", "whatever"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("无密码用户应返回 ErrInvalidCredentials，实际 %v", err)
	}
}

func TestAuthServiceLoginWithoutMembership(t *testing.T) {
	repo := newAuthTestRepo(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
	u := model.NewUser("admin")
	u.PasswordHash = string(hash)
	if err := repo.Create(u); err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}

	svc := NewAuthService(repo, newTestSigner(t))
	if _, err := svc.Login("admin", "admin123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("无成员关系应返回 ErrInvalidCredentials，实际 %v", err)
	}
}

func TestAuthServiceLoginDBUnavailable(t *testing.T) {
	svc := NewAuthService(nil, newTestSigner(t))
	if _, err := svc.Login("admin", "x"); !errors.Is(err, ErrDBUnavailable) {
		t.Fatalf("repo 为 nil 应返回 ErrDBUnavailable，实际 %v", err)
	}
}

func TestLoginHandlerHTTP(t *testing.T) {
	repo := newAuthTestRepo(t)
	seedLoginUser(t, repo, "admin", "admin123", "organization_admin")
	svc := NewAuthService(repo, newTestSigner(t))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/auth/login", LoginHandler(svc))

	do := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/auth/login", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	if w := do(`{"username":"admin","password":"admin123"}`); w.Code != http.StatusOK {
		t.Fatalf("正确凭证应 200，实际 %d %s", w.Code, w.Body.String())
	}
	if w := do(`{"username":"admin","password":"wrong"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("错误凭证应 401，实际 %d %s", w.Code, w.Body.String())
	}
	if w := do(`{"username":"admin"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("缺失密码应 400，实际 %d %s", w.Code, w.Body.String())
	}
}

func TestLoginHandlerDBUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/auth/login", LoginHandler(NewAuthService(nil, newTestSigner(t))))

	req := httptest.NewRequest("POST", "/auth/login", strings.NewReader(`{"username":"admin","password":"admin123"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("DB 不可用应 503，实际 %d %s", w.Code, w.Body.String())
	}
}

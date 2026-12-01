package controlplane

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"rsi-platform/internal/auth"
	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// ErrInvalidCredentials 表示用户名或密码错误（对外统一 401 防枚举）。
var ErrInvalidCredentials = errors.New("invalid credentials")

// LoginRequest 是登录请求体。
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoginUser 是登录响应中的用户信息。
type LoginUser struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	OrgID string `json:"org_id"`
}

// LoginResponse 是登录成功响应。
type LoginResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      LoginUser `json:"user"`
}

// AuthService 编排登录：查询用户 → 校验密码 → 解析角色/组织 → 签发 token。
type AuthService struct {
	repo   *store.Repository
	signer *auth.Signer
}

// NewAuthService 创建认证服务。repo 为 nil 时登录返回 ErrDBUnavailable（503）。
func NewAuthService(repo *store.Repository, signer *auth.Signer) *AuthService {
	return &AuthService{repo: repo, signer: signer}
}

// Login 校验账号密码并签发 token。
func (s *AuthService) Login(username, password string) (*LoginResponse, error) {
	if s.repo == nil || s.signer == nil {
		return nil, ErrDBUnavailable
	}
	u, err := s.repo.GetUserByName(username)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			log.Printf("登录失败：用户 %q 不存在", username)
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if u.PasswordHash == "" {
		log.Printf("登录失败：用户 %q 未设置密码", username)
		return nil, ErrInvalidCredentials
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		log.Printf("登录失败：用户 %q 密码错误", username)
		return nil, ErrInvalidCredentials
	}
	memberships, err := s.repo.ListMembershipsByUser(u.ID)
	if err != nil {
		return nil, err
	}
	if len(memberships) == 0 {
		log.Printf("登录失败：用户 %q 无成员关系", username)
		return nil, ErrInvalidCredentials
	}
	m := resolveMembership(memberships)
	token, exp, err := s.signer.Issue(u.ID, m.Role, m.OrganizationID)
	if err != nil {
		return nil, err
	}
	return &LoginResponse{
		Token:     token,
		ExpiresAt: exp,
		User: LoginUser{
			ID:    u.ID,
			Name:  u.Name,
			Role:  m.Role,
			OrgID: m.OrganizationID,
		},
	}, nil
}

// resolveMembership 确定性取一条成员关系：优先 organization_admin，其次按 created_at 最早（已排序）。
func resolveMembership(list []model.Membership) model.Membership {
	for _, m := range list {
		if m.Role == rbac.RoleOrgAdmin {
			return m
		}
	}
	return list[0]
}

// LoginHandler 处理 POST /auth/login。错误映射：缺失字段 400，凭证错误 401，DB 不可用 503。
func LoginHandler(svc *AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req LoginRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		username := strings.TrimSpace(req.Username)
		if username == "" || req.Password == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "用户名和密码不能为空"})
			return
		}
		res, err := svc.Login(username, req.Password)
		if err != nil {
			switch {
			case errors.Is(err, ErrInvalidCredentials):
				c.JSON(http.StatusUnauthorized, gin.H{"error": "用户名或密码错误"})
			case errors.Is(err, ErrDBUnavailable):
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			default:
				// 其余为 DB 查询/签发异常，统一按服务不可用处理。
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用"})
			}
			return
		}
		c.JSON(http.StatusOK, res)
	}
}

package controlplane

import (
	"github.com/gin-gonic/gin"

	"rsi-platform/internal/auth"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// SetupRouter 注册控制平面 API 路由（docs《ControlPlane》13 节）。
// 所有端点要求认证 + 审计；写操作额外要求对应权限点（RBAC）。
func SetupRouter(h *Handler, repo *store.Repository, signer *auth.Signer) *gin.Engine {
	r := gin.New()
	RegisterContractLifecycleRoutes(r.Group("/api/v1"), repo, signer)
	api := r.Group("/api/v1")
	api.Use(RequireAuth(signer), Audit(repo))
	{
		api.POST("/organizations", RequirePermission(rbac.ActionCreateProject), h.CreateOrganization)
		api.POST("/projects", RequirePermission(rbac.ActionCreateProject), h.CreateProject)
		api.GET("/projects", h.ListProjects)
		api.POST("/programs", RequirePermission(rbac.ActionCreateProgram), h.AddProgram)
		api.GET("/programs", h.ListPrograms)
		api.POST("/workloads", RequirePermission(rbac.ActionCreateProgram), h.AddWorkload)
		api.POST("/contracts", RequirePermission(rbac.ActionCreateProgram), h.AddContract)
		api.POST("/goals", RequirePermission(rbac.ActionCreateProgram), h.AddGoal)
		api.POST("/tasks", RequirePermission(rbac.ActionCreateTask), h.CreateTask)
		api.GET("/tasks/:id", h.GetTask)
	}
	return r
}

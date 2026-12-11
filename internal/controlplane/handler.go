package controlplane

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// Handler HTTP 处理器（对应 docs《ControlPlane》13 节 API 设计）。
type Handler struct {
	svc  *Service
	repo *store.Repository
}

func NewHandler(svc *Service, repo *store.Repository) *Handler {
	return &Handler{svc: svc, repo: repo}
}

// ---- 请求体 ----

type orgReq struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
}

type projectReq struct {
	OrganizationID string `json:"organization_id" binding:"required"`
	Name           string `json:"name" binding:"required"`
}

type programReq struct {
	OrganizationID string `json:"organization_id" binding:"required"`
	ProjectID      string `json:"project_id" binding:"required"`
	Name           string `json:"name" binding:"required"`
	ProgramType    string `json:"program_type" binding:"required"`
	SourceType     string `json:"source_type" binding:"required"`
}

type workloadReq struct {
	Object         *model.ObjectRef       `json:"object"`
	Objects        model.ObjectRefs       `json:"objects"`
	ProgramID      string                 `json:"program_id" binding:"required_without_all=Object Objects"`
	Name           string                 `json:"name" binding:"required"`
	WorkloadType   string                 `json:"workload_type" binding:"required"`
	WorkloadConfig map[string]interface{} `json:"workload_config"`
	DatasetHash    string                 `json:"dataset_hash"`
}

type contractReq struct {
	ProgramID       string                 `json:"program_id" binding:"required"`
	Name            string                 `json:"name" binding:"required"`
	ContractVersion string                 `json:"contract_version" binding:"required"`
	ContractSchema  map[string]interface{} `json:"contract_schema"`
}

type goalReq struct {
	Object           *model.ObjectRef       `json:"object"`
	Objects          model.ObjectRefs       `json:"objects"`
	ProgramID        string                 `json:"program_id" binding:"required_without_all=Object Objects"`
	GoalName         string                 `json:"goal_name" binding:"required"`
	ObjectiveSchema  map[string]interface{} `json:"objective_schema"`
	ConstraintSchema map[string]interface{} `json:"constraint_schema"`
	SearchBudget     map[string]interface{} `json:"search_budget"`
}

type taskReq struct {
	Object    *model.ObjectRef `json:"object"`
	Objects   model.ObjectRefs `json:"objects"`
	ProgramID string           `json:"program_id" binding:"required_without_all=Object Objects"`
	TaskName  string           `json:"task_name" binding:"required"`
}

// ---- 处理器 ----

func (h *Handler) CreateOrganization(c *gin.Context) {
	var req orgReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	org, err := h.svc.CreateOrganization(req.Name)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, org)
}

func (h *Handler) CreateProject(c *gin.Context) {
	var req projectReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	prj, err := h.svc.CreateProject(req.OrganizationID, req.Name)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, prj)
}

func (h *Handler) ListProjects(c *gin.Context) {
	orgID := c.Query("organization_id")
	list, err := h.repo.ListProjects(orgID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *Handler) AddProgram(c *gin.Context) {
	var req programReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	prg, err := h.svc.AddProgram(req.OrganizationID, req.ProjectID, req.Name,
		req.ProgramType, req.SourceType)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, prg)
}

func (h *Handler) ListPrograms(c *gin.Context) {
	projectID := c.Query("project_id")
	list, err := h.repo.ListPrograms(projectID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *Handler) AddWorkload(c *gin.Context) {
	var req workloadReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	programID, err := h.svc.resourceProgram(req.ProgramID, req.Object, req.Objects)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	wl, err := h.svc.AddWorkload(programID, req.Name, req.WorkloadType,
		req.WorkloadConfig, req.DatasetHash)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, wl)
}

func (h *Handler) AddContract(c *gin.Context) {
	var req contractReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	cc, err := h.svc.AddContract(req.ProgramID, req.Name, req.ContractVersion, req.ContractSchema)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, cc)
}

func (h *Handler) AddGoal(c *gin.Context) {
	var req goalReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	programID, err := h.svc.resourceProgram(req.ProgramID, req.Object, req.Objects)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	goal, err := h.svc.AddGoal(programID, req.GoalName, req.ObjectiveSchema,
		req.ConstraintSchema, req.SearchBudget)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, goal)
}

func (h *Handler) CreateTask(c *gin.Context) {
	var req taskReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	programID, err := h.svc.resourceProgram(req.ProgramID, req.Object, req.Objects)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	task, err := h.svc.CreateTask(programID, req.TaskName)
	if err != nil {
		if writeEvolutionError(c, err) {
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, task)
}

func (h *Handler) GetTask(c *gin.Context) {
	task, err := h.repo.GetTask(c.Param("id"))
	if err != nil {
		if err == store.ErrNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "任务不存在"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, task)
}

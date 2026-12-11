// worker 控制协议 HTTP 端点（版本化 JSON /api/v1，设计 §3.2）。
//
// 复用 worker.Manager（调度权威）与 worker.Dispatcher（Job 队列 + 租约连通），
// 收敛于 controlplane；不 import 任何领域包。
package controlplane

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/worker"
)

// maxWorkerBodyBytes 是 worker 协议写端点的请求体大小上限（防内存 DoS）。
const maxWorkerBodyBytes int64 = 1 << 20 // 1MB

// WorkerHandler 暴露 worker 协议的 HTTP 端点。
type WorkerHandler struct {
	mgr          *worker.Manager
	dispatcher   *worker.Dispatcher
	token        string // 共享 token（X-Worker-Token）；空=本地免鉴权
	maxBodyBytes int64
}

// NewWorkerHandler 创建 worker 协议处理器。
func NewWorkerHandler(mgr *worker.Manager, dispatcher *worker.Dispatcher, token string) *WorkerHandler {
	return &WorkerHandler{mgr: mgr, dispatcher: dispatcher, token: token, maxBodyBytes: maxWorkerBodyBytes}
}

// Handler 返回独立 Gin 引擎（供测试/集成直接挂 httptest）。
func (h *WorkerHandler) Handler() http.Handler {
	r := gin.New()
	h.Register(r.Group("/api/v1"))
	return r
}

// Register 把 worker 协议端点挂到指定路由组。
func (h *WorkerHandler) Register(rg *gin.RouterGroup) {
	auth := h.auth()
	rg.POST("/workers/register", auth, h.register)
	rg.POST("/workers/:worker_id/heartbeat", auth, h.heartbeat)
	rg.POST("/workers/:worker_id/claim", auth, h.claim)
	rg.POST("/workers/:worker_id/jobs/:job_id/result", auth, h.result)
	rg.GET("/workers/:worker_id/jobs", h.workerJobs)
	rg.GET("/jobs", h.jobs)
}

// auth 共享 token 中间件：token 为空时放行（P0 本地 127.0.0.1 场景）。
func (h *WorkerHandler) auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.token == "" {
			c.Next()
			return
		}
		if c.GetHeader("X-Worker-Token") != h.token {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "未认证"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// bindJSON 用请求体大小上限包裹 body 后绑定 JSON；超限返回 413，其它绑定错误返回 400。
func (h *WorkerHandler) bindJSON(c *gin.Context, dst interface{}) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.maxBodyBytes)
	if err := c.ShouldBindJSON(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "请求体过大"})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		}
		return false
	}
	return true
}

func (h *WorkerHandler) register(c *gin.Context) {
	var req worker.RegisterRequest
	if !h.bindJSON(c, &req) {
		return
	}
	if strings.TrimSpace(req.WorkerID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "worker_id 不能为空"})
		return
	}
	w := &worker.Worker{
		ID:            req.WorkerID,
		WorkerVersion: req.WorkerVersion,
		Resources:     req.Resources,
		Capabilities:  req.Capabilities,
		Labels:        req.Labels,
	}
	if err := h.mgr.Register(w); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, worker.RegisterResponse{
		Status:           "OK",
		WorkerID:         req.WorkerID,
		LeaseTTLSeconds:  h.mgr.LeaseTTLSeconds(),
		MinWorkerVersion: worker.MinWorkerVersion,
	})
}

func (h *WorkerHandler) heartbeat(c *gin.Context) {
	workerID := c.Param("worker_id")
	var req worker.HeartbeatRequest
	// heartbeat 允许空 body（resources 可选）。
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.maxBodyBytes)
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "请求体过大"})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		}
		return
	}
	if err := h.mgr.Heartbeat(workerID); err != nil {
		c.JSON(workerErrStatus(err), gin.H{"error": err.Error()})
		return
	}
	if req.Resources != nil {
		// 资源刷新尽力而为，不影响心跳成功。
		_ = h.mgr.UpdateResources(workerID, *req.Resources)
	}
	// 隐式续租该 worker 名下未过期 lease。
	renewed := make([]string, 0)
	now := time.Now()
	for _, l := range h.mgr.LeasesForWorker(workerID) {
		if now.Before(l.ExpiresAt) {
			if err := h.mgr.RenewLease(l.LeaseID); err == nil {
				renewed = append(renewed, l.LeaseID)
			}
		}
	}
	c.JSON(http.StatusOK, worker.HeartbeatResponse{Status: "OK", WorkerID: workerID, RenewedLeaseIDs: renewed})
}

func (h *WorkerHandler) claim(c *gin.Context) {
	if h.dispatcher == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "dispatcher 未配置"})
		return
	}
	workerID := c.Param("worker_id")
	spec, lease, assigned, err := h.dispatcher.Claim(workerID)
	if err != nil {
		c.JSON(workerErrStatus(err), gin.H{"error": err.Error()})
		return
	}
	if !assigned {
		c.JSON(http.StatusOK, worker.ClaimResponse{Assigned: false})
		return
	}
	c.JSON(http.StatusOK, worker.ClaimResponse{Assigned: true, Spec: spec, Lease: lease})
}

func (h *WorkerHandler) result(c *gin.Context) {
	if h.dispatcher == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "dispatcher 未配置"})
		return
	}
	workerID := c.Param("worker_id")
	jobID := c.Param("job_id")
	var rep worker.ResultReport
	if !h.bindJSON(c, &rep) {
		return
	}
	if rep.WorkerID != workerID || rep.JobID != jobID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "worker_id/job_id 与路径不一致"})
		return
	}
	ack, err := h.dispatcher.Complete(rep)
	if err != nil {
		c.JSON(workerErrStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, ack)
}

func (h *WorkerHandler) workerJobs(c *gin.Context) {
	if h.dispatcher == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "dispatcher 未配置"})
		return
	}
	jobs := h.dispatcher.ListJobs(c.Param("worker_id"), "")
	writeJobList(c, jobs)
}

func (h *WorkerHandler) jobs(c *gin.Context) {
	if h.dispatcher == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "dispatcher 未配置"})
		return
	}
	status := worker.JobStatus(c.Query("status"))
	jobs := h.dispatcher.ListJobs("", status)
	writeJobList(c, jobs)
}

// The grouped view is opt-in so polling clients keep the original payload size.
func writeJobList(c *gin.Context, jobs []*worker.Job) {
	if jobs == nil {
		jobs = []*worker.Job{}
	}
	response := gin.H{"jobs": jobs}
	if c.Query("group_by") == "object" {
		results := make([]*benchmark.BenchmarkResult, 0, len(jobs))
		for _, job := range jobs {
			results = append(results, job.Result)
		}
		groups, err := benchmark.GroupResults(results)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		response["results_by_object"] = groups
	}
	c.JSON(http.StatusOK, response)
}

// workerErrStatus 将 worker 领域错误映射为 HTTP 状态码。
func workerErrStatus(err error) int {
	switch {
	case errors.Is(err, worker.ErrWorkerNotFound), errors.Is(err, worker.ErrJobNotFound):
		return http.StatusNotFound
	default:
		return http.StatusBadRequest
	}
}

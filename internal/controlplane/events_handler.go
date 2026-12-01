package controlplane

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// TaskEventReader 是任务事件回放所需的只读集合（*store.Repository 天然满足）。
//
// 只声明用到的两个方法，便于单测用假实现覆盖「DB 报错 / 任务不存在 / 事件为空」全部分支。
type TaskEventReader interface {
	GetTask(id string) (*model.OptimizationTask, error)
	ListTaskEvents(taskID string) ([]model.TaskEvent, error)
}

// TaskEventHandler 提供任务 Agent 事件的历史回放 API：
//
//	GET /api/v1/tasks/{id}/events           → 该任务全部历史事件（按 seq 升序）
//	GET /api/v1/tasks/{id}/events?since=42  → 只返回 seq > 42 的事件（增量轮询）
//
// 与 SSE 通道（/optimization/tasks/{id}/events）互为补充：SSE 负责「正在跑的任务」实时推送，
// 回放 API 负责「历史任务 / 刷新页面 / 断线重连」的完整事件时间线。数据源优先 DB
// （落库为权威事实），DB 不可用或尚无事件时回退内存态快照。
type TaskEventHandler struct {
	store  TaskEventReader
	memory func(taskID string) ([]AgentEvent, bool)
}

// NewTaskEventHandler 创建回放处理器。
//
// store 为 nil 表示 DB 不可用（此时仅能回放内存态任务）；
// memory 为 nil 表示不回退内存态（此时 DB 是唯一数据源）。
func NewTaskEventHandler(s TaskEventReader, memory func(taskID string) ([]AgentEvent, bool)) *TaskEventHandler {
	// 防「typed nil」陷阱：main.go 在 DB 不可用时传入的是 nil *store.Repository，
	// 直接装进接口会得到非 nil 接口，后续调方法会 nil 解引用 panic。
	if repo, ok := s.(*store.Repository); ok && repo == nil {
		s = nil
	}
	return &TaskEventHandler{store: s, memory: memory}
}

// Register 把 API 注册到业务鉴权路由组（`/api/v1` + RequireAuth）。
func (h *TaskEventHandler) Register(api *gin.RouterGroup) {
	api.GET("/tasks/:id/events", h.ListEvents)
}

// ListEvents 返回任务的历史事件时间线。
//
// 响应体：
//
//	{"task_id":"...","source":"db|memory","count":N,"events":[AgentEvent...]}
//
// source 说明这条时间线的来源，便于前端在 DB 不可用时提示「仅内存态」。
func (h *TaskEventHandler) ListEvents(c *gin.Context) {
	taskID := c.Param("id")
	if taskID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少任务 ID", "code": "MISSING_TASK_ID"})
		return
	}
	since, sinceOK := parseSinceSeq(c.Query("since"))
	if !sinceOK {
		c.JSON(http.StatusBadRequest, gin.H{"error": "since 必须是非负整数", "code": "INVALID_SINCE"})
		return
	}

	dbEvents, dbErr := h.listFromStore(taskID)
	if dbErr != nil {
		log.Printf("警告：任务 %s 事件读取失败，尝试内存态兜底: %v", taskID, dbErr)
	}

	inMemoryEvents, inMemory := h.memorySnapshot(taskID)

	// 任务是否存在：DB 有任务行，或内存里有该任务。
	exists := inMemory
	if dbErr == nil && h.store != nil {
		if _, err := h.store.GetTask(taskID); err == nil {
			exists = true
		} else if !errors.Is(err, store.ErrNotFound) {
			log.Printf("警告：任务 %s 元数据读取失败: %v", taskID, err)
		}
	}
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "任务不存在", "code": "TASK_NOT_FOUND"})
		return
	}

	events := dbEvents
	source := "db"
	if len(events) == 0 && inMemory {
		// 落库闭环前的兜底（DB 不可用 / 事件尚未写穿）：仍返回内存态时间线。
		events = inMemoryEvents
		source = "memory"
	}
	events = filterSinceSeq(events, since)
	if events == nil {
		events = []AgentEvent{}
	}

	c.JSON(http.StatusOK, gin.H{
		"task_id": taskID,
		"source":  source,
		"count":   len(events),
		"events":  events,
	})
}

// listFromStore 走 DB 读取事件时间线（store 为 nil 时返回空）。
func (h *TaskEventHandler) listFromStore(taskID string) ([]AgentEvent, error) {
	if h.store == nil {
		return nil, nil
	}
	rows, err := h.store.ListTaskEvents(taskID)
	if err != nil {
		return nil, err
	}
	return taskEventsToDTO(rows), nil
}

// memorySnapshot 取内存态事件快照（memory 回调为 nil 时视为不在内存）。
func (h *TaskEventHandler) memorySnapshot(taskID string) ([]AgentEvent, bool) {
	if h.memory == nil {
		return nil, false
	}
	return h.memory(taskID)
}

// taskEventsToDTO 把持久化行转为前端消费的 AgentEvent（保持 seq 升序语义）。
func taskEventsToDTO(rows []model.TaskEvent) []AgentEvent {
	out := make([]AgentEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, AgentEvent{
			Seq:     r.Seq,
			Round:   r.Round,
			Role:    r.Role,
			Type:    r.Type,
			Stage:   r.Stage,
			Message: r.Message,
			At:      r.At,
		})
	}
	return out
}

// parseSinceSeq 解析 since 查询参数：缺省视为 0（返回全部）；非法返回 ok=false。
func parseSinceSeq(raw string) (int, bool) {
	if raw == "" {
		return 0, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// filterSinceSeq 只保留 seq > since 的事件（since=0 时返回全部）。
func filterSinceSeq(events []AgentEvent, since int) []AgentEvent {
	if since <= 0 {
		return events
	}
	out := make([]AgentEvent, 0, len(events))
	for _, e := range events {
		if e.Seq > since {
			out = append(out, e)
		}
	}
	return out
}

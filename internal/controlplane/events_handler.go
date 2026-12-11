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
// 数据源优先级（source 字段说明来源，便于前端在 DB 不可用时提示「仅内存态」）：
//  1. DB 有事件 → 返回 DB 时间线（source=db）。**不校验任务是否仍在内存**——
//     历史任务的事件已落库就是权威事实，内存里没有不代表任务不存在；
//  2. DB 无事件、内存有 → 返回内存态时间线（source=memory）；
//  3. 两处都无事件 → 任务存在则返回 200 + 空数组，任务不存在才 404。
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

	// ① DB 有事件 → 直接返回「权威事实」。
	//
	// 历史任务的运行态早已从内存释放（进程重启 / 任务结束后被回收），但事件已落库。
	// 早期实现把「内存里没有该任务」当成「任务不存在」直接 404，导致前端对任意
	// 非活跃任务轮询 `/tasks/{id}/events` 时必然拿到 404，界面上报
	// 「事件通道异常，正在重试」。事件存在本身就已经证明任务存在，不必再校验元数据。
	if len(dbEvents) > 0 {
		h.respond(c, taskID, "db", filterSinceSeq(dbEvents, since))
		return
	}

	// ② DB 无事件但内存有 → 返回内存态时间线（落库闭环前的兜底）。
	if len(inMemoryEvents) > 0 {
		h.respond(c, taskID, "memory", filterSinceSeq(inMemoryEvents, since))
		return
	}

	// ③ 两处都没有事件：只有任务确实不存在才 404（存在但尚无事件 → 200 + 空数组）。
	if !h.taskExists(taskID, inMemory, dbErr) {
		c.JSON(http.StatusNotFound, gin.H{"error": "任务不存在", "code": "TASK_NOT_FOUND"})
		return
	}

	source := "db"
	if inMemory {
		// 与旧行为保持一致：内存里有该任务但一条事件都没有时，来源标注为 memory。
		source = "memory"
	}
	h.respond(c, taskID, source, nil)
}

// respond 统一输出回放响应体（events 为 nil 时序列化成 `[]` 而不是 `null`）。
func (h *TaskEventHandler) respond(c *gin.Context, taskID, source string, events []AgentEvent) {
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

// taskExists 判断任务是否真实存在：内存态有，或 DB 任务表有。
//
// dbErr 非 nil 表示事件查询本身失败（DB 不可用），此时不做元数据查询以免二次报错。
func (h *TaskEventHandler) taskExists(taskID string, inMemory bool, dbErr error) bool {
	if inMemory {
		return true
	}
	if dbErr != nil || h.store == nil {
		return false
	}
	if _, err := h.store.GetTask(taskID); err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			log.Printf("警告：任务 %s 元数据读取失败: %v", taskID, err)
		}
		return false
	}
	return true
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
			Seq:        r.Seq,
			Round:      r.Round,
			Role:       r.Role,
			Type:       r.Type,
			Stage:      r.Stage,
			Message:    r.Message,
			At:         r.At,
			Visibility: r.Visibility,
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

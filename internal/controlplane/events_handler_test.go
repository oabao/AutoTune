package controlplane

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// fakeTaskReader 是 TaskEventReader 的假实现（可注入 DB 错误 / 任务缺失）。
type fakeTaskReader struct {
	tasks    map[string]*model.OptimizationTask
	events   map[string][]model.TaskEvent
	getErr   error
	listErr  error
	listCall int
}

func (f *fakeTaskReader) GetTask(id string) (*model.OptimizationTask, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	task, ok := f.tasks[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	return task, nil
}

func (f *fakeTaskReader) ListTaskEvents(taskID string) ([]model.TaskEvent, error) {
	f.listCall++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.events[taskID], nil
}

// newEventsRouter 把回放处理器挂到一个不带鉴权的裸路由组上（隔离测试 API 自身行为）。
func newEventsRouter(h *TaskEventHandler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h.Register(r.Group("/api/v1"))
	return r
}

// doGET 向路由发一个 GET 请求并返回响应记录器。
func doGET(t *testing.T, h *TaskEventHandler, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	newEventsRouter(h).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

// decodeJSON 把响应体解为通用 map。
func decodeJSON(t *testing.T, body []byte) map[string]interface{} {
	t.Helper()
	var out map[string]interface{}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("响应体不是合法 JSON: %v, body=%s", err, string(body))
	}
	return out
}

// 三个测试任务事件样本（Round 覆盖 0 与轮次）。
func sampleTaskEvents() []model.TaskEvent {
	return []model.TaskEvent{
		{ID: "evt_1", TaskID: "t1", Seq: 1, Round: 0, Role: "planner", Type: "status", Stage: "DISCOVERING", Message: "开始发现", At: "2026-01-01T00:00:01Z"},
		{ID: "evt_2", TaskID: "t1", Seq: 2, Round: 1, Role: "optimizer", Type: "status", Stage: "OPTIMIZING", Message: "第 1 轮生成候选", At: "2026-01-01T00:00:02Z"},
		{ID: "evt_3", TaskID: "t1", Seq: 3, Round: 1, Role: "evaluator", Type: "evaluation", Stage: "EVALUATING", Message: "评价完成", At: "2026-01-01T00:00:03Z"},
	}
}

// TestTaskEventHandlerReturnsDBEvents 验证回放 API 从 DB 读事件（按 seq 升序、Round 保留）。
func TestTaskEventHandlerReturnsDBEvents(t *testing.T) {
	src := sampleTaskEvents()
	reader := &fakeTaskReader{
		tasks:  map[string]*model.OptimizationTask{"t1": {ID: "t1", Status: "COMPLETED"}},
		events: map[string][]model.TaskEvent{"t1": src},
	}
	rec := doGET(t, NewTaskEventHandler(reader, nil), "/api/v1/tasks/t1/events")
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", rec.Code, rec.Body.String())
	}
	body := decodeJSON(t, rec.Body.Bytes())
	if body["task_id"] != "t1" {
		t.Errorf("task_id 不符合预期: %v", body["task_id"])
	}
	if body["source"] != "db" {
		t.Errorf("source 应为 db，实际 %v", body["source"])
	}
	if count, _ := body["count"].(float64); count != 3 {
		t.Errorf("count 应为 3，实际 %v", body["count"])
	}
	events, _ := body["events"].([]interface{})
	if len(events) != 3 {
		t.Fatalf("应返回 3 条事件，实际 %d", len(events))
	}
	first, _ := events[0].(map[string]interface{})
	if first["seq"].(float64) != 1 || first["message"] != "开始发现" {
		t.Errorf("首条事件不符合预期: %+v", first)
	}
	if _, has := first["round"]; has {
		t.Errorf("round=0 应被 omitempty 省略，实际存在: %+v", first)
	}
	second, _ := events[1].(map[string]interface{})
	if round, _ := second["round"].(float64); round != 1 {
		t.Errorf("第 2 条事件 round 应为 1，实际 %v", second["round"])
	}
}

// TestTaskEventHandlerSinceFilter 验证增量轮询：只返回 seq > since 的事件。
func TestTaskEventHandlerSinceFilter(t *testing.T) {
	reader := &fakeTaskReader{
		tasks:  map[string]*model.OptimizationTask{"t1": {ID: "t1"}},
		events: map[string][]model.TaskEvent{"t1": sampleTaskEvents()},
	}
	rec := doGET(t, NewTaskEventHandler(reader, nil), "/api/v1/tasks/t1/events?since=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d", rec.Code)
	}
	body := decodeJSON(t, rec.Body.Bytes())
	events, _ := body["events"].([]interface{})
	if len(events) != 2 {
		t.Fatalf("since=1 应返回 2 条事件，实际 %d", len(events))
	}
	first, _ := events[0].(map[string]interface{})
	if first["seq"].(float64) != 2 {
		t.Errorf("首条应为 seq=2，实际 %v", first["seq"])
	}
}

// TestTaskEventHandlerInvalidSince 验证非法 since 返回 400。
func TestTaskEventHandlerInvalidSince(t *testing.T) {
	reader := &fakeTaskReader{tasks: map[string]*model.OptimizationTask{"t1": {ID: "t1"}}}
	rec := doGET(t, NewTaskEventHandler(reader, nil), "/api/v1/tasks/t1/events?since=abc")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("期望 400，实际 %d", rec.Code)
	}
	body := decodeJSON(t, rec.Body.Bytes())
	if body["code"] != "INVALID_SINCE" {
		t.Errorf("错误码应为 INVALID_SINCE，实际 %v", body["code"])
	}
}

// TestTaskEventHandlerTaskNotFound 验证任务不存在返回 404。
func TestTaskEventHandlerTaskNotFound(t *testing.T) {
	reader := &fakeTaskReader{tasks: map[string]*model.OptimizationTask{}}
	rec := doGET(t, NewTaskEventHandler(reader, nil), "/api/v1/tasks/unknown/events")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("期望 404，实际 %d", rec.Code)
	}
	if decodeJSON(t, rec.Body.Bytes())["code"] != "TASK_NOT_FOUND" {
		t.Error("错误码应为 TASK_NOT_FOUND")
	}
}

// TestTaskEventHandlerFallsBackToMemory 验证 DB 不可用（nil store）时回退内存态快照。
func TestTaskEventHandlerFallsBackToMemory(t *testing.T) {
	mem := []AgentEvent{
		{Seq: 1, Role: "planner", Type: "status", Stage: "CREATED", Message: "任务已创建", At: "2026-01-01T00:00:01Z"},
		{Seq: 2, Role: "optimizer", Type: "status", Stage: "ITERATING", Round: 2, Message: "第 2 轮", At: "2026-01-01T00:00:02Z"},
	}
	game := func(taskID string) ([]AgentEvent, bool) {
		if taskID != "live-1" {
			return nil, false
		}
		return mem, true
	}
	rec := doGET(t, NewTaskEventHandler(nil, game), "/api/v1/tasks/live-1/events")
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", rec.Code, rec.Body.String())
	}
	body := decodeJSON(t, rec.Body.Bytes())
	if body["source"] != "memory" {
		t.Errorf("source 应为 memory，实际 %v", body["source"])
	}
	events, _ := body["events"].([]interface{})
	if len(events) != 2 {
		t.Fatalf("应返回 2 条内存态事件，实际 %d", len(events))
	}
	second, _ := events[1].(map[string]interface{})
	if round, _ := second["round"].(float64); round != 2 {
		t.Errorf("内存态事件 round 应保留为 2，实际 %v", second["round"])
	}
}

// TestTaskEventHandlerTypedNilRepoFallsBackToMemory 验证 typed-nil *store.Repository 不会 panic。
func TestTaskEventHandlerTypedNilRepoFallsBackToMemory(t *testing.T) {
	var nilRepo *store.Repository // 模拟 main.go 在 DB 不可用时传入的 nil repo
	game := func(string) ([]AgentEvent, bool) {
		return []AgentEvent{{Seq: 1, Message: "内存事件"}}, true
	}
	rec := doGET(t, NewTaskEventHandler(nilRepo, game), "/api/v1/tasks/live-2/events")
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", rec.Code, rec.Body.String())
	}
	if decodeJSON(t, rec.Body.Bytes())["source"] != "memory" {
		t.Error("source 应为 memory")
	}
}

// TestTaskEventHandlerDBErrorFallsBackToMemory 验证 DB 读错误时回退内存态并可正常返回。
func TestTaskEventHandlerDBErrorFallsBackToMemory(t *testing.T) {
	reader := &fakeTaskReader{listErr: errors.New("db gone")}
	game := func(string) ([]AgentEvent, bool) {
		return []AgentEvent{{Seq: 1, Message: "内存事件"}}, true
	}
	rec := doGET(t, NewTaskEventHandler(reader, game), "/api/v1/tasks/live-3/events")
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", rec.Code, rec.Body.String())
	}
	body := decodeJSON(t, rec.Body.Bytes())
	if body["source"] != "memory" {
		t.Errorf("source 应为 memory，实际 %v", body["source"])
	}
}

// TestTaskEventHandlerEmptyEvents 验证「任务存在但无事件」返回空数组而非 404/null。
func TestTaskEventHandlerEmptyEvents(t *testing.T) {
	reader := &fakeTaskReader{tasks: map[string]*model.OptimizationTask{"t9": {ID: "t9"}}}
	rec := doGET(t, NewTaskEventHandler(reader, nil), "/api/v1/tasks/t9/events")
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d", rec.Code)
	}
	body := decodeJSON(t, rec.Body.Bytes())
	events, ok := body["events"].([]interface{})
	if !ok {
		t.Fatalf("events 应为数组，实际 %T", body["events"])
	}
	if len(events) != 0 {
		t.Errorf("events 应为空，实际 %d", len(events))
	}
}

// TestTaskEventHandlerDBEventsWithoutMemoryTask 验证「DB 有事件、但任务既不在内存也
// 不在 DB 任务表」时仍能回放（200 + source=db）。
//
// 这是前端「事件通道异常，正在重试」告警的根因：任务跑完/进程重启后运行态被回收，
// 早期实现据此判定「任务不存在」返回 404，前端轮询必然失败。事件已落库即证明任务
// 存在，必须优先于元数据校验。
func TestTaskEventHandlerDBEventsWithoutMemoryTask(t *testing.T) {
	reader := &fakeTaskReader{
		// 任务表里查不到该任务（模拟元数据被归档 / 只剩事件表数据）。
		tasks:  map[string]*model.OptimizationTask{},
		events: map[string][]model.TaskEvent{"t-hist": sampleTaskEvents()},
	}
	// 内存态里也没有这个任务。
	memory := func(string) ([]AgentEvent, bool) { return nil, false }

	rec := doGET(t, NewTaskEventHandler(reader, memory), "/api/v1/tasks/t-hist/events")
	if rec.Code != http.StatusOK {
		t.Fatalf("DB 有事件时不应 404，期望 200，实际 %d，body=%s", rec.Code, rec.Body.String())
	}
	body := decodeJSON(t, rec.Body.Bytes())
	if body["source"] != "db" {
		t.Errorf("source 应为 db，实际 %v", body["source"])
	}
	if count, _ := body["count"].(float64); count != 3 {
		t.Errorf("count 应为 3，实际 %v", body["count"])
	}
	events, _ := body["events"].([]interface{})
	if len(events) != 3 {
		t.Fatalf("应返回 3 条 DB 事件，实际 %d", len(events))
	}
}

// TestTaskEventHandlerDBEventsWithoutMemoryTaskSince 验证上述场景下增量轮询（since）
// 同样正常工作（前端重连时会带 since 续传）。
func TestTaskEventHandlerDBEventsWithoutMemoryTaskSince(t *testing.T) {
	reader := &fakeTaskReader{
		tasks:  map[string]*model.OptimizationTask{},
		events: map[string][]model.TaskEvent{"t-hist": sampleTaskEvents()},
	}
	rec := doGET(t, NewTaskEventHandler(reader, nil), "/api/v1/tasks/t-hist/events?since=2")
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", rec.Code, rec.Body.String())
	}
	body := decodeJSON(t, rec.Body.Bytes())
	events, _ := body["events"].([]interface{})
	if len(events) != 1 {
		t.Fatalf("since=2 应返回 1 条事件，实际 %d", len(events))
	}
	first, _ := events[0].(map[string]interface{})
	if first["seq"].(float64) != 3 {
		t.Errorf("唯一一条应为 seq=3，实际 %v", first["seq"])
	}
}

// TestTaskEventHandlerUnknownTaskStill404 验证「DB 无事件 + 内存无任务 + 任务表无记录」
// 依然返回 404（放宽 404 条件不等于取消 404）。
func TestTaskEventHandlerUnknownTaskStill404(t *testing.T) {
	reader := &fakeTaskReader{
		tasks:  map[string]*model.OptimizationTask{},
		events: map[string][]model.TaskEvent{},
	}
	memory := func(string) ([]AgentEvent, bool) { return nil, false }
	rec := doGET(t, NewTaskEventHandler(reader, memory), "/api/v1/tasks/nobody/events")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("期望 404，实际 %d，body=%s", rec.Code, rec.Body.String())
	}
	if decodeJSON(t, rec.Body.Bytes())["code"] != "TASK_NOT_FOUND" {
		t.Error("错误码应为 TASK_NOT_FOUND")
	}
}

// TestReplayRouteCoexistsWithOtherTaskRoutes 验证回放路由与「最终方案」路由、SSE 路由
// 在 /tasks/:id/ 同一前缀下共存（gin 路由冲突会在注册时 panic，构建成功即证明无冲突）。
func TestReplayRouteCoexistsWithOtherTaskRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1")

	NewFinalReportHandler(nil, nil).Register(api) // /tasks/:id/final-config, /tasks/:id/final-patch
	NewTaskEventHandler(nil, func(string) ([]AgentEvent, bool) {
		return []AgentEvent{{Seq: 1, Message: "内存事件"}}, true
	}).Register(api) // /tasks/:id/events
	api.GET("/optimization/tasks/:id/events", func(c *gin.Context) { c.Status(http.StatusOK) })

	// 回放路由实际可达。
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/tasks/t1/events", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("回放路由期望 200，实际 %d，body=%s", w.Code, w.Body.String())
	}
	// 最终方案路由仍然挂在同一前缀下（repo 为 nil → 503，证明路由命中且未冲突）。
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/api/v1/tasks/t1/final-config", nil))
	if w2.Code != http.StatusServiceUnavailable {
		t.Fatalf("最终方案路由期望 503（DB 不可用），实际 %d", w2.Code)
	}
}

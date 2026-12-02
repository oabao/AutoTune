package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/agent"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// fakeAgentCheckpointStore 是内存检查点存储（可注入错误），供续跑单测使用。
type fakeAgentCheckpointStore struct {
	latest map[string]*agent.Checkpoint
	err    error
}

func newFakeAgentCheckpointStore() *fakeAgentCheckpointStore {
	return &fakeAgentCheckpointStore{latest: map[string]*agent.Checkpoint{}}
}

func (f *fakeAgentCheckpointStore) SaveCheckpoint(_ context.Context, ckpt *agent.Checkpoint) error {
	if f.err != nil {
		return f.err
	}
	f.latest[ckpt.TaskID] = ckpt
	return nil
}

func (f *fakeAgentCheckpointStore) LoadLatest(_ context.Context, taskID string) (*agent.Checkpoint, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.latest[taskID], nil
}

// newResumeRunner 构造启用 LLM 的 Runner；execHook 置空执行，避免单测拉起真实优化闭环。
func newResumeRunner(t *testing.T) *Runner {
	t.Helper()
	gw := llm.NewGateway(map[string]llm.Config{
		llm.RoleDefault: {BaseURL: "http://127.0.0.1:9/v1", Model: "test-model", APIFormat: llm.FormatOpenAI},
	})
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), gw, nil, nil)
	r.execHook = func(task *Task, req CreateTaskRequest, ckpt *agent.Checkpoint) {}
	return r
}

// putTask 把任务放入 Runner 内存表（模拟「任务在本进程内被杀掉」的运行态）。
func putTask(r *Runner, task *Task) {
	r.mu.Lock()
	r.tasks[task.TaskID] = task
	r.brokers[task.TaskID] = newEventBroker()
	r.mu.Unlock()
}

// interruptedTask 构造一个被中断的任务（内置程序 go-demo）。
func interruptedTask() *Task {
	return &Task{
		TaskID: "task-1", ProgramID: "go-demo", ProgramName: "Go 示例程序",
		Status: "INTERRUPTED", Error: "服务重启中断", FinishedAt: "2026-01-01T00:00:00Z",
		Goal:      Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 4},
		StartedAt: "2026-01-01T00:00:00Z", Events: []AgentEvent{},
	}
}

// checkpointFor 构造与任务目标匹配的检查点。
func checkpointFor(task *Task, round int) *agent.Checkpoint {
	return &agent.Checkpoint{
		TaskID: task.TaskID,
		Round:  round,
		Evals: []*optimizer.EvaluatedCandidate{
			{
				Candidate:  &optimizer.Candidate{ID: "cand-1", Config: map[string]interface{}{"workers": float64(16)}},
				Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassValid, Metrics: map[string]float64{"cpu_seconds": 1.5}, Correctness: true},
			},
			{
				Candidate:  &optimizer.Candidate{ID: "cand-2", Config: map[string]interface{}{"workers": float64(32)}},
				Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassParetoOptimal, Metrics: map[string]float64{"cpu_seconds": 1.1}, Correctness: true},
			},
		},
		Tested:   []string{`{"workers":16}`, `{"workers":32}`},
		Baseline: map[string]float64{"cpu_seconds": 2.5},
		GoalHash: agent.GoalHash(goalToOptimizer(task.Goal)),
	}
}

// TestResumeTaskSuccess 验证正常续跑：返回续跑信息、任务重置为可运行态并异步执行。
func TestResumeTaskSuccess(t *testing.T) {
	r := newResumeRunner(t)
	task := interruptedTask()
	putTask(r, task)

	cs := newFakeAgentCheckpointStore()
	cs.latest["task-1"] = checkpointFor(task, 1)
	r.SetCheckpointStore(cs)

	var gotCkpt *agent.Checkpoint
	var gotReq CreateTaskRequest
	r.execHook = func(_ *Task, req CreateTaskRequest, ckpt *agent.Checkpoint) {
		gotReq, gotCkpt = req, ckpt
	}

	got, err := r.ResumeTask(context.Background(), "task-1")
	if err != nil {
		t.Fatalf("续跑应成功，got %v", err)
	}
	if got.ResumedFromRound != 1 || got.EvalsRestored != 2 {
		t.Errorf("续跑信息不符: round=%d evals=%d", got.ResumedFromRound, got.EvalsRestored)
	}
	if got.Status != "CREATED" {
		t.Errorf("任务应重置为 CREATED，实际 %s", got.Status)
	}
	if got.Error != "" || got.FinishedAt != "" {
		t.Errorf("中断痕迹应被清除: error=%q finished=%q", got.Error, got.FinishedAt)
	}
	if gotCkpt == nil || gotCkpt.Round != 1 {
		t.Errorf("应以检查点启动执行，实际 %+v", gotCkpt)
	}
	if gotReq.ProgramID != "go-demo" {
		t.Errorf("应重建程序上下文，实际 %s", gotReq.ProgramID)
	}
	// 事件流应记录续跑起点（前端据此展示「从第 N 轮继续」）。
	var joined strings.Builder
	for _, e := range got.Events {
		joined.WriteString(e.Message)
	}
	if !strings.Contains(joined.String(), "检查点续跑") {
		t.Errorf("事件流应记录续跑起点: %s", joined.String())
	}
}

// TestResumeTaskPersistsCreatedStatus 验证续跑会把 CREATED 写回任务台账（避免前端看到状态倒退）。
func TestResumeTaskPersistsCreatedStatus(t *testing.T) {
	r := newResumeRunner(t)
	ts := newFakeTaskStore()
	r.SetTaskStore(ts)
	putTask(r, interruptedTask())
	cs := newFakeAgentCheckpointStore()
	cs.latest["task-1"] = checkpointFor(interruptedTask(), 1)
	r.SetCheckpointStore(cs)

	if _, err := r.ResumeTask(context.Background(), "task-1"); err != nil {
		t.Fatalf("续跑应成功，got %v", err)
	}
	if got := ts.statusWrites["task-1"]; got != "CREATED" {
		t.Fatalf("应把 CREATED 写回台账，实际 %q", got)
	}
}

// TestResumeTaskRejectsUnknownTask 验证未知任务返回 ErrUnknownTask。
func TestResumeTaskRejectsUnknownTask(t *testing.T) {
	r := newResumeRunner(t)
	r.SetCheckpointStore(newFakeAgentCheckpointStore())

	if _, err := r.ResumeTask(context.Background(), "task-missing"); !errors.Is(err, ErrUnknownTask) {
		t.Fatalf("未知任务应返回 ErrUnknownTask，got %v", err)
	}
	if _, err := r.ResumeTask(context.Background(), "  "); !errors.Is(err, ErrUnknownTask) {
		t.Fatalf("空任务 ID 应返回 ErrUnknownTask，got %v", err)
	}
}

// TestResumeTaskRejectsDisallowedStatus 验证只有 INTERRUPTED / FAILED 可续跑。
func TestResumeTaskRejectsDisallowedStatus(t *testing.T) {
	for _, status := range []string{"COMPLETED", "CANCELLED", "OPTIMIZING", "CREATED"} {
		r := newResumeRunner(t)
		task := interruptedTask()
		task.Status = status
		putTask(r, task)
		cs := newFakeAgentCheckpointStore()
		cs.latest["task-1"] = checkpointFor(task, 1)
		r.SetCheckpointStore(cs)

		if _, err := r.ResumeTask(context.Background(), "task-1"); !errors.Is(err, ErrResumeNotAllowed) {
			t.Errorf("状态 %s 应拒绝续跑，got %v", status, err)
		}
		if task.Status != status {
			t.Errorf("拒绝续跑不应改动任务状态: %s → %s", status, task.Status)
		}
	}
}

// TestResumeTaskFailedStatusAllowed 验证 FAILED 任务允许续跑（已完成轮次不该被浪费）。
func TestResumeTaskFailedStatusAllowed(t *testing.T) {
	r := newResumeRunner(t)
	task := interruptedTask()
	task.Status = "FAILED"
	putTask(r, task)
	cs := newFakeAgentCheckpointStore()
	cs.latest["task-1"] = checkpointFor(task, 2)
	r.SetCheckpointStore(cs)

	got, err := r.ResumeTask(context.Background(), "task-1")
	if err != nil {
		t.Fatalf("FAILED 任务应可续跑，got %v", err)
	}
	if got.ResumedFromRound != 2 {
		t.Errorf("应从第 2 轮续跑，实际 %d", got.ResumedFromRound)
	}
}

// TestResumeTaskRequiresCheckpointStore 验证未启用检查点存储时给出明确错误。
func TestResumeTaskRequiresCheckpointStore(t *testing.T) {
	r := newResumeRunner(t)
	putTask(r, interruptedTask())

	if _, err := r.ResumeTask(context.Background(), "task-1"); !errors.Is(err, ErrCheckpointDisabled) {
		t.Fatalf("应返回 ErrCheckpointDisabled，got %v", err)
	}
}

// TestResumeTaskWithoutCheckpoint 验证无检查点时明确提示改用 Rerun。
func TestResumeTaskWithoutCheckpoint(t *testing.T) {
	r := newResumeRunner(t)
	putTask(r, interruptedTask())
	r.SetCheckpointStore(newFakeAgentCheckpointStore())

	_, err := r.ResumeTask(context.Background(), "task-1")
	if !errors.Is(err, ErrNoCheckpoint) {
		t.Fatalf("应返回 ErrNoCheckpoint，got %v", err)
	}
	if !strings.Contains(err.Error(), "Rerun") {
		t.Errorf("错误信息应提示改用 Rerun，got %q", err.Error())
	}
}

// TestResumeTaskRejectsGoalChanged 验证目标变更后拒绝续跑（旧结果不能给新目标背书）。
func TestResumeTaskRejectsGoalChanged(t *testing.T) {
	r := newResumeRunner(t)
	task := interruptedTask()
	putTask(r, task)

	ckpt := checkpointFor(task, 1)
	ckpt.GoalHash = "hash-of-another-goal"
	cs := newFakeAgentCheckpointStore()
	cs.latest["task-1"] = ckpt
	r.SetCheckpointStore(cs)

	_, err := r.ResumeTask(context.Background(), "task-1")
	if !errors.Is(err, agent.ErrGoalChanged) {
		t.Fatalf("目标变更应返回 ErrGoalChanged，got %v", err)
	}
	if task.Status != "INTERRUPTED" {
		t.Errorf("拒绝续跑不应改动任务状态，实际 %s", task.Status)
	}
}

// TestResumeTaskRequiresLLMMode 验证规则化模式（无模型）下不支持续跑。
func TestResumeTaskRequiresLLMMode(t *testing.T) {
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	putTask(r, interruptedTask())
	r.SetCheckpointStore(newFakeAgentCheckpointStore())

	if _, err := r.ResumeTask(context.Background(), "task-1"); !errors.Is(err, ErrResumeNotAllowed) {
		t.Fatalf("无模型时应拒绝续跑，got %v", err)
	}
}

// TestResumeTaskRejectsUnavailableProgram 验证程序不可用时拒绝续跑。
func TestResumeTaskRejectsUnavailableProgram(t *testing.T) {
	r := newResumeRunner(t)
	task := interruptedTask()
	task.ProgramID = "no-such-program"
	putTask(r, task)
	r.SetCheckpointStore(newFakeAgentCheckpointStore())

	if _, err := r.ResumeTask(context.Background(), "task-1"); err == nil || !strings.Contains(err.Error(), "不可用") {
		t.Fatalf("程序不可用应报错，got %v", err)
	}
}

// TestResumeTaskPropagatesCheckpointLoadError 验证检查点读取失败向上返回。
func TestResumeTaskPropagatesCheckpointLoadError(t *testing.T) {
	r := newResumeRunner(t)
	putTask(r, interruptedTask())
	cs := newFakeAgentCheckpointStore()
	cs.err = errors.New("db down")
	r.SetCheckpointStore(cs)

	if _, err := r.ResumeTask(context.Background(), "task-1"); err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("应返回读取错误，got %v", err)
	}
}

// TestRecoverMentionsResumeRound 验证有检查点的中断任务在原因里注明可从第 N 轮续跑。
func TestRecoverMentionsResumeRound(t *testing.T) {
	ts := newFakeTaskStore(&model.OptimizationTask{ID: "task-1", Status: "OPTIMIZING"})
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	r.SetTaskStore(ts)

	cs := newFakeAgentCheckpointStore()
	cs.latest["task-1"] = &agent.Checkpoint{TaskID: "task-1", Round: 2}
	r.SetCheckpointStore(cs)

	if err := r.Recover(context.Background()); err != nil {
		t.Fatalf("Recover 应成功，got %v", err)
	}
	reason := ts.interrupted["task-1"]
	if !strings.Contains(reason, "第 3 轮续跑") {
		t.Fatalf("中断原因应注明可从第 3 轮续跑，实际 %q", reason)
	}
	if !strings.Contains(reason, "重启") {
		t.Errorf("中断原因仍应说明服务重启，实际 %q", reason)
	}
}

// TestRecoverWithoutCheckpointUsesBaseReason 验证无检查点时保持原有中断文案。
func TestRecoverWithoutCheckpointUsesBaseReason(t *testing.T) {
	ts := newFakeTaskStore(&model.OptimizationTask{ID: "task-1", Status: "OPTIMIZING"})
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	r.SetTaskStore(ts)
	r.SetCheckpointStore(newFakeAgentCheckpointStore())

	if err := r.Recover(context.Background()); err != nil {
		t.Fatalf("Recover 应成功，got %v", err)
	}
	if got := ts.interrupted["task-1"]; got != interruptedReason {
		t.Fatalf("无检查点应使用基础中断文案，实际 %q", got)
	}
}

// newCheckpointRouter 构造只挂检查点 API 的测试路由。
func newCheckpointRouter(runner *Runner, repo *store.Repository) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	NewCheckpointHandler(runner, repo).Register(engine.Group("/api/v1"))
	return engine
}

// doRequest 发起一次 JSON 请求并返回状态码与解析后的响应体。
func doRequest(t *testing.T, engine *gin.Engine, method, path string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	var body map[string]interface{}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("响应不是合法 JSON: %s", w.Body.String())
		}
	}
	return w.Code, body
}

// TestCheckpointAPIResumeRejects 验证续跑 API 的错误映射（404 / 400 / 503）。
func TestCheckpointAPIResumeRejects(t *testing.T) {
	// 未知任务 → 404 TASK_NOT_FOUND
	engine := newCheckpointRouter(newResumeRunner(t), nil)
	code, body := doRequest(t, engine, http.MethodPost, "/api/v1/tasks/nope/resume")
	if code != http.StatusNotFound || body["code"] != "TASK_NOT_FOUND" {
		t.Fatalf("未知任务应 404/TASK_NOT_FOUND，got %d %v", code, body)
	}

	// 状态不允许 → 400 TASK_NOT_RESUMABLE
	r := newResumeRunner(t)
	task := interruptedTask()
	task.Status = "COMPLETED"
	putTask(r, task)
	r.SetCheckpointStore(newFakeAgentCheckpointStore())
	code, body = doRequest(t, newCheckpointRouter(r, nil), http.MethodPost, "/api/v1/tasks/task-1/resume")
	if code != http.StatusBadRequest || body["code"] != "TASK_NOT_RESUMABLE" {
		t.Fatalf("状态不允许应 400/TASK_NOT_RESUMABLE，got %d %v", code, body)
	}

	// 无检查点 → 400 NO_CHECKPOINT
	r2 := newResumeRunner(t)
	putTask(r2, interruptedTask())
	r2.SetCheckpointStore(newFakeAgentCheckpointStore())
	code, body = doRequest(t, newCheckpointRouter(r2, nil), http.MethodPost, "/api/v1/tasks/task-1/resume")
	if code != http.StatusBadRequest || body["code"] != "NO_CHECKPOINT" {
		t.Fatalf("无检查点应 400/NO_CHECKPOINT，got %d %v", code, body)
	}

	// 目标已变 → 400 GOAL_CHANGED
	r3 := newResumeRunner(t)
	task3 := interruptedTask()
	putTask(r3, task3)
	cs := newFakeAgentCheckpointStore()
	bad := checkpointFor(task3, 1)
	bad.GoalHash = "hash-of-another-goal"
	cs.latest["task-1"] = bad
	r3.SetCheckpointStore(cs)
	code, body = doRequest(t, newCheckpointRouter(r3, nil), http.MethodPost, "/api/v1/tasks/task-1/resume")
	if code != http.StatusBadRequest || body["code"] != "GOAL_CHANGED" {
		t.Fatalf("目标已变应 400/GOAL_CHANGED，got %d %v", code, body)
	}

	// 未启用检查点存储 → 503 CHECKPOINT_DISABLED
	r4 := newResumeRunner(t)
	putTask(r4, interruptedTask())
	code, body = doRequest(t, newCheckpointRouter(r4, nil), http.MethodPost, "/api/v1/tasks/task-1/resume")
	if code != http.StatusServiceUnavailable || body["code"] != "CHECKPOINT_DISABLED" {
		t.Fatalf("未启用检查点应 503/CHECKPOINT_DISABLED，got %d %v", code, body)
	}
}

// TestCheckpointAPIResumeSuccess 验证续跑 API 成功返回 {task_id, resumed_from_round, evals_restored}。
func TestCheckpointAPIResumeSuccess(t *testing.T) {
	r := newResumeRunner(t)
	task := interruptedTask()
	putTask(r, task)
	cs := newFakeAgentCheckpointStore()
	cs.latest["task-1"] = checkpointFor(task, 2)
	r.SetCheckpointStore(cs)

	code, body := doRequest(t, newCheckpointRouter(r, nil), http.MethodPost, "/api/v1/tasks/task-1/resume")
	if code != http.StatusAccepted {
		t.Fatalf("续跑应 202，got %d %v", code, body)
	}
	if body["task_id"] != "task-1" {
		t.Errorf("task_id 不符: %v", body["task_id"])
	}
	if v, ok := body["resumed_from_round"].(float64); !ok || v != 2 {
		t.Errorf("resumed_from_round 应为 2，实际 %v", body["resumed_from_round"])
	}
	if v, ok := body["evals_restored"].(float64); !ok || v != 2 {
		t.Errorf("evals_restored 应为 2，实际 %v", body["evals_restored"])
	}
}

// TestCheckpointAPIList 验证检查点列表 API：无 DB 降级 503、空列表返回空数组。
func TestCheckpointAPIList(t *testing.T) {
	// 未接线数据库 → 503
	code, body := doRequest(t, newCheckpointRouter(newResumeRunner(t), nil), http.MethodGet, "/api/v1/tasks/task-1/checkpoints")
	if code != http.StatusServiceUnavailable || body["code"] != "DB_UNAVAILABLE" {
		t.Fatalf("无 DB 应 503/DB_UNAVAILABLE，got %d %v", code, body)
	}

	// 接线数据库但无检查点 → 200 且 checkpoints 为空数组
	repo := newCheckpointTestRepo(t)
	code, body = doRequest(t, newCheckpointRouter(newResumeRunner(t), repo), http.MethodGet, "/api/v1/tasks/task-none/checkpoints")
	if code != http.StatusOK {
		t.Fatalf("应 200，got %d %v", code, body)
	}
	list, ok := body["checkpoints"].([]interface{})
	if !ok || len(list) != 0 {
		t.Fatalf("应为空数组，实际 %v", body["checkpoints"])
	}
}

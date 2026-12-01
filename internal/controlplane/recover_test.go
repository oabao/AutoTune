package controlplane

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rsi-platform/internal/model"
)

// fakeTaskStore 是 taskStore 的可控假实现：记录状态/进度/中断写入，可注入错误。
type fakeTaskStore struct {
	running []*model.OptimizationTask

	statusWrites map[string]string
	statusErr    error
	statusCalls  int

	progressWrites map[string]map[string]interface{}
	progressErr    error
	progressCalls  int

	interrupted map[string]string
	listErr     error
	markErr     map[string]error // 按任务 ID 注入中断错误
}

func newFakeTaskStore(running ...*model.OptimizationTask) *fakeTaskStore {
	return &fakeTaskStore{
		running:        running,
		statusWrites:   map[string]string{},
		progressWrites: map[string]map[string]interface{}{},
		interrupted:    map[string]string{},
		markErr:        map[string]error{},
	}
}

func (f *fakeTaskStore) SetTaskStatus(taskID, status string) error {
	f.statusCalls++
	if f.statusErr != nil {
		return f.statusErr
	}
	f.statusWrites[taskID] = status
	return nil
}

func (f *fakeTaskStore) SaveTaskProgress(taskID string, consumed map[string]interface{}) error {
	f.progressCalls++
	if f.progressErr != nil {
		return f.progressErr
	}
	f.progressWrites[taskID] = consumed
	return nil
}

func (f *fakeTaskStore) ListRunningTasks() ([]*model.OptimizationTask, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.running, nil
}

func (f *fakeTaskStore) MarkTaskInterrupted(taskID, reason string) error {
	if err := f.markErr[taskID]; err != nil {
		return err
	}
	f.interrupted[taskID] = reason
	return nil
}

// newRunnerForStoreTest 构造带假任务台账的 Runner，并注入一个内存任务。
func newRunnerForStoreTest(t *testing.T, taskID, status string, ts taskStore) *Runner {
	t.Helper()
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	if ts != nil {
		r.SetTaskStore(ts)
	}
	r.mu.Lock()
	r.tasks[taskID] = &Task{TaskID: taskID, Status: status, Events: []AgentEvent{}}
	r.brokers[taskID] = newEventBroker()
	r.mu.Unlock()
	return r
}

// TestRecoverMarksRunningTasksInterrupted 验证重启恢复把所有非终态任务标记为 INTERRUPTED。
func TestRecoverMarksRunningTasksInterrupted(t *testing.T) {
	running := []*model.OptimizationTask{
		{ID: "task-1", Status: "OPTIMIZING"},
		{ID: "task-2", Status: "EXPERIMENTING"},
	}
	ts := newFakeTaskStore(running...)
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	r.SetTaskStore(ts)

	if err := r.Recover(context.Background()); err != nil {
		t.Fatalf("Recover 应成功，got %v", err)
	}
	if len(ts.interrupted) != 2 {
		t.Fatalf("应中断 2 个任务，实际 %d", len(ts.interrupted))
	}
	for _, id := range []string{"task-1", "task-2"} {
		reason, ok := ts.interrupted[id]
		if !ok {
			t.Errorf("任务 %s 未被标记中断", id)
			continue
		}
		if !strings.Contains(reason, "重启") {
			t.Errorf("中断原因应说明服务重启，实际 %q", reason)
		}
	}
}

// TestRecoverWithoutStoreIsNoop 验证未接线台账时 Recover 为 no-op（内存态部署）。
func TestRecoverWithoutStoreIsNoop(t *testing.T) {
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	if err := r.Recover(context.Background()); err != nil {
		t.Fatalf("无台账时 Recover 应返回 nil，got %v", err)
	}
	if err := r.Recover(nil); err != nil {
		t.Fatalf("ctx 为 nil 时应容忍，got %v", err)
	}
}

// TestRecoverPropagatesListError 验证读取失败会向上返回（供启动日志告警）。
func TestRecoverPropagatesListError(t *testing.T) {
	ts := newFakeTaskStore()
	ts.listErr = errors.New("db down")
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	r.SetTaskStore(ts)

	err := r.Recover(context.Background())
	if err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("应返回读取错误，got %v", err)
	}
}

// TestRecoverContinuesAfterSingleFailure 验证单任务失败不影响其余任务，且返回首个错误。
func TestRecoverContinuesAfterSingleFailure(t *testing.T) {
	running := []*model.OptimizationTask{
		{ID: "task-bad", Status: "OPTIMIZING"},
		{ID: "task-ok", Status: "BASELINING"},
	}
	ts := newFakeTaskStore(running...)
	ts.markErr["task-bad"] = errors.New("write failed")
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	r.SetTaskStore(ts)

	err := r.Recover(context.Background())
	if err == nil || !strings.Contains(err.Error(), "write failed") {
		t.Fatalf("应返回首个错误，got %v", err)
	}
	if _, ok := ts.interrupted["task-ok"]; !ok {
		t.Fatal("失败任务之后的其余任务仍应被标记中断")
	}
}

// TestRecoverRespectsCancelledContext 验证已取消的 ctx 不再继续标记。
func TestRecoverRespectsCancelledContext(t *testing.T) {
	ts := newFakeTaskStore(&model.OptimizationTask{ID: "task-1", Status: "OPTIMIZING"})
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	r.SetTaskStore(ts)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.Recover(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("应返回 context.Canceled，got %v", err)
	}
	if len(ts.interrupted) != 0 {
		t.Fatalf("ctx 已取消时不应写库，实际 %d", len(ts.interrupted))
	}
}

// TestEmitPersistsStatusTransitionOnly 验证只有状态机跃迁才写任务台账（同阶段重复事件不写）。
func TestEmitPersistsStatusTransitionOnly(t *testing.T) {
	ts := newFakeTaskStore()
	r := newRunnerForStoreTest(t, "task-1", "CREATED", ts)

	r.emit("task-1", AgentEvent{Role: "planner", Type: "status", Stage: "DISCOVERING", Message: "开始发现"})
	if got := ts.statusWrites["task-1"]; got != "DISCOVERING" {
		t.Fatalf("跃迁应写库 DISCOVERING，实际 %q", got)
	}
	if ts.statusCalls != 1 {
		t.Fatalf("应只写 1 次状态，实际 %d", ts.statusCalls)
	}

	// 同阶段第二条事件：状态没变 → 不写库。
	r.emit("task-1", AgentEvent{Role: "planner", Type: "status", Stage: "DISCOVERING", Message: "发现完成"})
	if ts.statusCalls != 1 {
		t.Fatalf("同阶段事件不应重复写状态，实际 %d 次", ts.statusCalls)
	}
}

// TestEmitPersistsProgressOnCandidateEvents 验证候选/实验/评价事件累加进度计数并落库。
func TestEmitPersistsProgressOnCandidateEvents(t *testing.T) {
	ts := newFakeTaskStore()
	r := newRunnerForStoreTest(t, "task-1", "OPTIMIZING", ts)

	r.emit("task-1", AgentEvent{Role: "optimizer", Type: "candidate", Stage: "OPTIMIZING", Message: "生成 8 个候选"})
	r.emit("task-1", AgentEvent{Role: "experiment", Type: "experiment", Stage: "EXPERIMENTING", Message: "执行实验"})
	r.emit("task-1", AgentEvent{Role: "evaluator", Type: "evaluation", Stage: "EVALUATING", Message: "评价完成"})

	if ts.progressCalls != 3 {
		t.Fatalf("3 条产出事件应各写 1 次进度，实际 %d", ts.progressCalls)
	}
	got := ts.progressWrites["task-1"]
	if n, ok := got["candidate_events"].(int); !ok || n != 1 {
		t.Errorf("候选计数不符: %v", got["candidate_events"])
	}
	if n, ok := got["experiment_events"].(int); !ok || n != 1 {
		t.Errorf("实验计数不符: %v", got["experiment_events"])
	}
	if n, ok := got["evaluation_events"].(int); !ok || n != 1 {
		t.Errorf("评价计数不符: %v", got["evaluation_events"])
	}
}

// TestEmitStatusWriteFailureDoesNotBreakTask 验证落库失败不改变内存状态、不影响事件流。
func TestEmitStatusWriteFailureDoesNotBreakTask(t *testing.T) {
	ts := newFakeTaskStore()
	ts.statusErr = errors.New("db down")
	ts.progressErr = errors.New("db down")
	r := newRunnerForStoreTest(t, "task-1", "CREATED", ts)

	r.emit("task-1", AgentEvent{Role: "planner", Type: "status", Stage: "BASELINING", Message: "开始采集基线"})
	r.emit("task-1", AgentEvent{Role: "evaluator", Type: "evaluation", Stage: "EVALUATING", Message: "评价完成"})

	task, ok := r.Get("task-1")
	if !ok {
		t.Fatal("任务应仍在内存中")
	}
	if task.Status != "EVALUATING" {
		t.Fatalf("内存状态应照常推进，实际 %s", task.Status)
	}
	if len(task.Events) != 2 {
		t.Fatalf("事件流应完整保留，实际 %d 条", len(task.Events))
	}
}

// TestCancelPersistsStatus 验证取消任务会写库（避免重启后被误判为中断）。
func TestCancelPersistsStatus(t *testing.T) {
	ts := newFakeTaskStore()
	r := newRunnerForStoreTest(t, "task-1", "OPTIMIZING", ts)

	if !r.Cancel("task-1") {
		t.Fatal("运行中任务应可取消")
	}
	if got := ts.statusWrites["task-1"]; got != "CANCELLED" {
		t.Fatalf("取消应写库 CANCELLED，实际 %q", got)
	}
	if r.Cancel("task-1") {
		t.Fatal("已取消任务不应重复取消")
	}
	if r.Cancel("no-such-task") {
		t.Fatal("未知任务不应取消成功")
	}
}

// TestFinishPersistsTerminalStatusWithTaskStore 验证只注入 taskStore 时终态也落库。
func TestFinishPersistsTerminalStatusWithTaskStore(t *testing.T) {
	ts := newFakeTaskStore()
	r := newRunnerForStoreTest(t, "task-1", "OPTIMIZING", ts)

	r.finish("task-1", "FAILED", "boom")

	if got := ts.statusWrites["task-1"]; got != "FAILED" {
		t.Fatalf("终态应写库 FAILED，实际 %q", got)
	}
	task, _ := r.Get("task-1")
	if task.Error != "boom" || task.Status != "FAILED" {
		t.Fatalf("内存终态不符: %+v", task)
	}
}

// TestRerunRejectsUnknownOrUnavailableProgram 验证手动重跑的错误路径。
func TestRerunRejectsUnknownOrUnavailableProgram(t *testing.T) {
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)

	if _, err := r.Rerun("task-missing"); err == nil || !strings.Contains(err.Error(), "未知任务") {
		t.Fatalf("未知任务应报错，got %v", err)
	}

	r.mu.Lock()
	r.tasks["task-2"] = &Task{TaskID: "task-2", ProgramID: "no-such-program", Status: "INTERRUPTED"}
	r.mu.Unlock()
	if _, err := r.Rerun("task-2"); err == nil || !strings.Contains(err.Error(), "不可用") {
		t.Fatalf("程序不可用应报错，got %v", err)
	}
}

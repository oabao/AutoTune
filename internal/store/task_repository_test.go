package store

import (
	"testing"
	"time"

	"rsi-platform/internal/model"
)

// newRunningTask 构造一个非终态（CREATED）任务行，便于恢复/落库类用例复用。
func newRunningTask(id string) *model.OptimizationTask {
	t := model.NewTask("org_default", "prj_default", "prg_go-demo", "pvr_go-demo",
		"goal_1", "wl_1", "cc_1", "任务-"+id)
	t.ID = id
	return t
}

// TestSaveTaskUpsertAndGet 验证 SaveTask 幂等 upsert（重复写不产生重复行、不刷新 created_at）。
func TestSaveTaskUpsertAndGet(t *testing.T) {
	repo := newTestRepo(t)

	task := newRunningTask("task-1")
	if err := repo.SaveTask(task); err != nil {
		t.Fatalf("SaveTask 首次写入失败: %v", err)
	}
	first, err := repo.GetTask("task-1")
	if err != nil {
		t.Fatalf("GetTask 失败: %v", err)
	}
	if first.Status != "CREATED" {
		t.Fatalf("状态应为 CREATED，实际 %s", first.Status)
	}

	// 再次 upsert：状态/基线/错误原因更新，created_at 保持不变。
	task.Status = "EVALUATING"
	task.BaselineMetrics = map[string]interface{}{"cpu_seconds": 1.5}
	task.LastError = ""
	if err := repo.SaveTask(task); err != nil {
		t.Fatalf("SaveTask 二次写入失败: %v", err)
	}
	second, err := repo.GetTask("task-1")
	if err != nil {
		t.Fatalf("GetTask 二次读取失败: %v", err)
	}
	if second.Status != "EVALUATING" {
		t.Errorf("状态未更新，实际 %s", second.Status)
	}
	if got, _ := second.BaselineMetrics["cpu_seconds"].(float64); got != 1.5 {
		t.Errorf("基线未写入，实际 %v", second.BaselineMetrics["cpu_seconds"])
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("created_at 不应被 upsert 刷新: %v → %v", first.CreatedAt, second.CreatedAt)
	}

	all, err := repo.ListAllTasks()
	if err != nil {
		t.Fatalf("ListAllTasks 失败: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("upsert 应只保留 1 行，实际 %d", len(all))
	}
}

// TestSaveTaskEmptyID 验证空 ID 被拒绝（避免写入脏行）。
func TestSaveTaskEmptyID(t *testing.T) {
	repo := newTestRepo(t)
	if err := repo.SaveTask(nil); err == nil {
		t.Fatal("nil 任务应报错")
	}
	if err := repo.SaveTask(&model.OptimizationTask{}); err == nil {
		t.Fatal("空 ID 应报错")
	}
}

// TestListRunningTasks 验证只返回非终态任务（终态集合见 model.TerminalTaskStatuses）。
func TestListRunningTasks(t *testing.T) {
	repo := newTestRepo(t)

	statuses := map[string]string{
		"task-created":     "CREATED",
		"task-baselining":  "BASELINING",
		"task-experiment":  "EXPERIMENTING",
		"task-completed":   "COMPLETED",
		"task-failed":      "FAILED",
		"task-cancelled":   "CANCELLED",
		"task-interrupted": "INTERRUPTED",
	}
	for id, st := range statuses {
		task := newRunningTask(id)
		task.Status = st
		if err := repo.SaveTask(task); err != nil {
			t.Fatalf("写入任务 %s 失败: %v", id, err)
		}
	}

	running, err := repo.ListRunningTasks()
	if err != nil {
		t.Fatalf("ListRunningTasks 失败: %v", err)
	}
	if len(running) != 3 {
		t.Fatalf("应返回 3 个非终态任务，实际 %d", len(running))
	}
	for _, task := range running {
		if model.IsTerminalTaskStatus(task.Status) {
			t.Errorf("终态任务 %s(%s) 不应出现在运行中列表", task.ID, task.Status)
		}
	}
}

// TestMarkTaskInterrupted 验证中断标记写入状态、原因与完成时间。
func TestMarkTaskInterrupted(t *testing.T) {
	repo := newTestRepo(t)
	if err := repo.SaveTask(newRunningTask("task-int")); err != nil {
		t.Fatalf("写入任务失败: %v", err)
	}
	before := time.Now().UTC()
	if err := repo.MarkTaskInterrupted("task-int", "服务重启中断"); err != nil {
		t.Fatalf("MarkTaskInterrupted 失败: %v", err)
	}
	got, err := repo.GetTask("task-int")
	if err != nil {
		t.Fatalf("GetTask 失败: %v", err)
	}
	if got.Status != "INTERRUPTED" {
		t.Errorf("状态应为 INTERRUPTED，实际 %s", got.Status)
	}
	if got.LastError != "服务重启中断" {
		t.Errorf("中断原因未写入，实际 %q", got.LastError)
	}
	if got.CompletedAt == nil || got.CompletedAt.Before(before.Add(-time.Minute)) {
		t.Errorf("完成时间未写入或异常: %v", got.CompletedAt)
	}

	// 中断后不再属于「运行中」。
	running, err := repo.ListRunningTasks()
	if err != nil {
		t.Fatalf("ListRunningTasks 失败: %v", err)
	}
	if len(running) != 0 {
		t.Fatalf("中断后不应残留运行中任务，实际 %d", len(running))
	}
}

// TestSaveTaskProgress 验证进度计数只更新 budget_consumed，不影响其他列。
func TestSaveTaskProgress(t *testing.T) {
	repo := newTestRepo(t)
	task := newRunningTask("task-progress")
	task.Status = "OPTIMIZING"
	if err := repo.SaveTask(task); err != nil {
		t.Fatalf("写入任务失败: %v", err)
	}
	consumed := map[string]interface{}{"candidate_events": 3, "evaluation_events": 2}
	if err := repo.SaveTaskProgress("task-progress", consumed); err != nil {
		t.Fatalf("SaveTaskProgress 失败: %v", err)
	}
	got, err := repo.GetTask("task-progress")
	if err != nil {
		t.Fatalf("GetTask 失败: %v", err)
	}
	if got.Status != "OPTIMIZING" {
		t.Errorf("进度写入不应改变状态，实际 %s", got.Status)
	}
	if n, ok := got.BudgetConsumed["candidate_events"].(float64); !ok || int(n) != 3 {
		t.Errorf("候选进度未写入，实际 %v", got.BudgetConsumed)
	}
	if n, ok := got.BudgetConsumed["evaluation_events"].(float64); !ok || int(n) != 2 {
		t.Errorf("评价进度未写入，实际 %v", got.BudgetConsumed)
	}
}

// TestUpsertCandidateAndExperiment 验证候选/实验幂等 upsert（重写不产生重复行）。
func TestUpsertCandidateAndExperiment(t *testing.T) {
	repo := newTestRepo(t)
	if err := repo.SaveTask(newRunningTask("task-1")); err != nil {
		t.Fatalf("写入任务失败: %v", err)
	}

	cand := model.NewCandidate("task-1", "parameter", map[string]interface{}{"workers": 8})
	cand.ID = "cand-1"
	if err := repo.UpsertCandidate(cand); err != nil {
		t.Fatalf("UpsertCandidate 首次失败: %v", err)
	}
	cand.Status = "PARETO_OPTIMAL"
	cand.Configuration = map[string]interface{}{"workers": 16}
	if err := repo.UpsertCandidate(cand); err != nil {
		t.Fatalf("UpsertCandidate 二次失败: %v", err)
	}
	cands, err := repo.ListCandidates("task-1")
	if err != nil {
		t.Fatalf("ListCandidates 失败: %v", err)
	}
	if len(cands) != 1 {
		t.Fatalf("候选应只有 1 行，实际 %d", len(cands))
	}
	if cands[0].Status != "PARETO_OPTIMAL" {
		t.Errorf("候选状态未更新，实际 %s", cands[0].Status)
	}
	if n, _ := cands[0].Configuration["workers"].(float64); n != 16 {
		t.Errorf("候选配置未更新，实际 %v", cands[0].Configuration)
	}

	exp := model.NewExperiment("task-1", "cand-1", nil, nil)
	exp.ID = "exp-cand-1"
	exp.Status = "PARETO_OPTIMAL"
	exp.ExecutionSummary = map[string]interface{}{"metrics": map[string]interface{}{"cpu_seconds": 0.5}}
	if err := repo.UpsertExperiment(exp); err != nil {
		t.Fatalf("UpsertExperiment 首次失败: %v", err)
	}
	exp.Status = "INVALID"
	if err := repo.UpsertExperiment(exp); err != nil {
		t.Fatalf("UpsertExperiment 二次失败: %v", err)
	}
	exps, err := repo.ListExperiments("task-1")
	if err != nil {
		t.Fatalf("ListExperiments 失败: %v", err)
	}
	if len(exps) != 1 {
		t.Fatalf("实验应只有 1 行，实际 %d", len(exps))
	}
	if exps[0].Status != "INVALID" {
		t.Errorf("实验状态未更新，实际 %s", exps[0].Status)
	}
}

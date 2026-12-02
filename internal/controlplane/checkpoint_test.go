package controlplane

import (
	"context"
	"testing"

	"rsi-platform/internal/agent"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// newCheckpointTestRepo 打开 controlplane 专用测试库并清空（PG 未就绪时 skip）。
func newCheckpointTestRepo(t *testing.T) *store.Repository {
	t.Helper()
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	return store.NewRepository(db)
}

// sampleAgentCheckpoint 构造一个含 2 个候选结果的检查点。
func sampleAgentCheckpoint(taskID string, round int) *agent.Checkpoint {
	return &agent.Checkpoint{
		TaskID: taskID,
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
		GoalHash: "hash-round-" + string(rune('0'+round)),
	}
}

// TestCheckpointStoreSaveAndLoadLatest 验证检查点写入后可完整读回（jsonb 往返无损）。
func TestCheckpointStoreSaveAndLoadLatest(t *testing.T) {
	repo := newCheckpointTestRepo(t)
	cs := NewCheckpointStore(repo)

	for round := 1; round <= 3; round++ {
		if err := cs.SaveCheckpoint(context.Background(), sampleAgentCheckpoint("task-1", round)); err != nil {
			t.Fatalf("保存第 %d 轮检查点失败: %v", round, err)
		}
	}

	got, err := cs.LoadLatest(context.Background(), "task-1")
	if err != nil {
		t.Fatalf("读取最新检查点失败: %v", err)
	}
	if got == nil {
		t.Fatal("应读到检查点")
	}
	if got.Round != 3 {
		t.Fatalf("应取 round 最大的一条，实际 %d", got.Round)
	}
	if len(got.Evals) != 2 || got.Evals[0].Candidate.ID != "cand-1" {
		t.Fatalf("候选快照未正确回读: %+v", got.Evals)
	}
	if got.Evals[1].Evaluation.Classification != optimizer.ClassParetoOptimal {
		t.Errorf("评价分类未回读: %s", got.Evals[1].Evaluation.Classification)
	}
	if len(got.Tested) != 2 {
		t.Errorf("已测配置未回读: %v", got.Tested)
	}
	if got.Baseline["cpu_seconds"] != 2.5 {
		t.Errorf("基线未回读: %+v", got.Baseline)
	}
	if got.TaskID != "task-1" {
		t.Errorf("任务 ID 不符: %s", got.TaskID)
	}
}

// TestCheckpointStoreLoadLatestMissing 验证无检查点时返回 (nil, nil)（不是错误）。
func TestCheckpointStoreLoadLatestMissing(t *testing.T) {
	repo := newCheckpointTestRepo(t)
	cs := NewCheckpointStore(repo)

	got, err := cs.LoadLatest(context.Background(), "task-none")
	if err != nil {
		t.Fatalf("无检查点不应报错，got %v", err)
	}
	if got != nil {
		t.Fatalf("无检查点应返回 nil，实际 %+v", got)
	}
}

// TestCheckpointStoreList 验证列表摘要：按轮次升序、候选/已测数量正确。
func TestCheckpointStoreList(t *testing.T) {
	repo := newCheckpointTestRepo(t)
	cs := NewCheckpointStore(repo).(*checkpointStore)

	for _, round := range []int{2, 1} {
		if err := cs.SaveCheckpoint(context.Background(), sampleAgentCheckpoint("task-1", round)); err != nil {
			t.Fatalf("保存第 %d 轮失败: %v", round, err)
		}
	}

	list, err := cs.List(context.Background(), "task-1")
	if err != nil {
		t.Fatalf("列出检查点失败: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("应有 2 条检查点，实际 %d", len(list))
	}
	if list[0].Round != 1 || list[1].Round != 2 {
		t.Errorf("应按轮次升序: %+v", list)
	}
	for _, s := range list {
		if s.Evals != 2 {
			t.Errorf("第 %d 轮候选数应为 2，实际 %d", s.Round, s.Evals)
		}
		if s.Tested != 2 {
			t.Errorf("第 %d 轮已测配置数应为 2，实际 %d", s.Round, s.Tested)
		}
		if s.CreatedAt == "" {
			t.Errorf("第 %d 轮应带创建时间", s.Round)
		}
	}
}

// TestCheckpointStoreNilRepoDegrades 验证未接线数据库时的降级行为（写报错、读为空）。
func TestCheckpointStoreNilRepoDegrades(t *testing.T) {
	cs := NewCheckpointStore(nil)

	if err := cs.SaveCheckpoint(context.Background(), sampleAgentCheckpoint("task-1", 1)); err == nil {
		t.Fatal("无 repo 时保存应报错")
	}
	got, err := cs.LoadLatest(context.Background(), "task-1")
	if err != nil || got != nil {
		t.Fatalf("无 repo 时读取应返回 (nil, nil)，got (%v, %v)", got, err)
	}
}

// TestCheckpointStoreRejectsInvalidInput 验证空检查点 / 空任务 ID 被拒绝。
func TestCheckpointStoreRejectsInvalidInput(t *testing.T) {
	cs := NewCheckpointStore(nil)
	if err := cs.SaveCheckpoint(context.Background(), nil); err == nil {
		t.Error("nil 检查点应报错")
	}

	repo := newCheckpointTestRepo(t)
	cs2 := NewCheckpointStore(repo)
	if _, err := cs2.LoadLatest(context.Background(), "  "); err == nil {
		t.Error("空任务 ID 读取应报错")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := cs2.SaveCheckpoint(ctx, sampleAgentCheckpoint("task-1", 1)); err == nil {
		t.Error("已取消的 ctx 应报错")
	}
}

// TestCheckpointRoundTripViaAgentResume 验证「存储 → 读回 → ResumeFrom」全链路可用：
// 落库的检查点能被执行器直接恢复（这是续跑的真实路径）。
func TestCheckpointRoundTripViaAgentResume(t *testing.T) {
	repo := newCheckpointTestRepo(t)
	cs := NewCheckpointStore(repo)

	goal := &optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 4}
	ckpt := sampleAgentCheckpoint("task-1", 2)
	ckpt.GoalHash = agent.GoalHash(goal)
	if err := cs.SaveCheckpoint(context.Background(), ckpt); err != nil {
		t.Fatalf("保存检查点失败: %v", err)
	}
	loaded, err := cs.LoadLatest(context.Background(), "task-1")
	if err != nil || loaded == nil {
		t.Fatalf("读取检查点失败: %v", err)
	}
	if err := agent.ValidateResumeGoal(loaded, goal); err != nil {
		t.Fatalf("同目标应可续跑，got %v", err)
	}
	// 目标变更后同一检查点必须被拒绝（不能拿旧结果给新目标背书）。
	changed := &optimizer.Goal{Minimize: []string{"memory_bytes"}, MaxExperiments: 4}
	if err := agent.ValidateResumeGoal(loaded, changed); err == nil {
		t.Fatal("目标变更后应拒绝续跑")
	}
}

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"rsi-platform/internal/optimizer"
)

// fakeCheckpointStore 是内存检查点存储（记录写入、可注入错误），供续跑单测复用。
type fakeCheckpointStore struct {
	saved   []*Checkpoint
	saveErr error
	latest  map[string]*Checkpoint
	loadErr error
}

func newFakeCheckpointStore() *fakeCheckpointStore {
	return &fakeCheckpointStore{latest: map[string]*Checkpoint{}}
}

func (f *fakeCheckpointStore) SaveCheckpoint(_ context.Context, ckpt *Checkpoint) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = append(f.saved, ckpt)
	f.latest[ckpt.TaskID] = ckpt
	return nil
}

func (f *fakeCheckpointStore) LoadLatest(_ context.Context, taskID string) (*Checkpoint, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	return f.latest[taskID], nil
}

// sampleEvals 构造 2 个已完成评价的候选（config 值统一用 float64，便于 JSON 往返比较）。
func sampleEvals() []*optimizer.EvaluatedCandidate {
	return []*optimizer.EvaluatedCandidate{
		{
			Candidate: &optimizer.Candidate{ID: "cand-1", Config: map[string]interface{}{"workers": float64(16)}},
			Evaluation: &optimizer.Evaluation{
				Classification: optimizer.ClassValid,
				Metrics:        map[string]float64{"cpu_seconds": 1.25},
				Correctness:    true,
			},
		},
		{
			Candidate: &optimizer.Candidate{ID: "cand-2", Config: map[string]interface{}{"workers": float64(32)}},
			Evaluation: &optimizer.Evaluation{
				Classification: optimizer.ClassParetoOptimal,
				Metrics:        map[string]float64{"cpu_seconds": 0.75},
				Correctness:    true,
			},
		},
	}
}

func sampleGoal() *optimizer.Goal {
	return &optimizer.Goal{
		Minimize:       []string{"cpu_seconds", "memory_bytes"},
		Constraints:    []optimizer.Constraint{{Metric: "memory_bytes", Operator: "<=", Value: 1e8}},
		MaxExperiments: 12,
	}
}

// TestGoalHash_StableForEquivalentGoals 验证同一目标（含声明顺序不同、多余空白）哈希一致。
func TestGoalHash_StableForEquivalentGoals(t *testing.T) {
	a := sampleGoal()
	b := &optimizer.Goal{
		Minimize:       []string{" memory_bytes", "cpu_seconds ", "cpu_seconds"}, // 顺序不同 + 重复 + 空白
		Constraints:    []optimizer.Constraint{{Metric: " memory_bytes", Operator: "<=", Value: 1e8}},
		MaxExperiments: 12,
	}
	if ha, hb := GoalHash(a), GoalHash(b); ha != hb {
		t.Fatalf("等价目标哈希应一致: %s != %s", ha, hb)
	}
	if GoalHash(a) != GoalHash(a) {
		t.Fatal("同一目标多次计算应稳定")
	}
}

// TestGoalHash_DiffersOnSemanticChange 验证最小化指标/约束/预算任一变化都会改变哈希。
func TestGoalHash_DiffersOnSemanticChange(t *testing.T) {
	base := GoalHash(sampleGoal())

	otherMetric := &optimizer.Goal{
		Minimize:       []string{"cpu_seconds"},
		Constraints:    []optimizer.Constraint{{Metric: "memory_bytes", Operator: "<=", Value: 1e8}},
		MaxExperiments: 12,
	}
	otherConstraint := &optimizer.Goal{
		Minimize:       []string{"cpu_seconds", "memory_bytes"},
		Constraints:    []optimizer.Constraint{{Metric: "memory_bytes", Operator: "<", Value: 1e8}},
		MaxExperiments: 12,
	}
	otherBudget := &optimizer.Goal{
		Minimize:       []string{"cpu_seconds", "memory_bytes"},
		Constraints:    []optimizer.Constraint{{Metric: "memory_bytes", Operator: "<=", Value: 1e8}},
		MaxExperiments: 100,
	}
	for name, g := range map[string]*optimizer.Goal{
		"最小化指标变化": otherMetric,
		"约束操作符变化": otherConstraint,
		"实验预算变化":  otherBudget,
	} {
		if GoalHash(g) == base {
			t.Errorf("%s 应改变目标哈希", name)
		}
	}
	if GoalHash(nil) != "" {
		t.Error("nil 目标哈希应为空串")
	}
}

// TestCheckpointJSONRoundTrip 验证检查点序列化/反序列化往返无损（落库走的就是这条路）。
func TestCheckpointJSONRoundTrip(t *testing.T) {
	ckpt := &Checkpoint{
		TaskID:   "task-1",
		Round:    2,
		Evals:    sampleEvals(),
		Tested:   []string{`{"workers":16}`, `{"workers":32}`},
		Baseline: map[string]float64{"cpu_seconds": 2.5, "memory_bytes": 4096},
		GoalHash: GoalHash(sampleGoal()),
	}

	body, err := json.Marshal(ckpt)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var back Checkpoint
	if err := json.Unmarshal(body, &back); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if !reflect.DeepEqual(ckpt, &back) {
		t.Fatalf("往返不一致:\n got %+v\nwant %+v", &back, ckpt)
	}
}

// TestResumeFrom_RestoresEvalsAndTested 验证续跑状态恢复：evals/tested/baseline 一致，
// 且从检查点的下一轮开始（不重跑已完成轮次、不重测已测配置）。
func TestResumeFrom_RestoresEvalsAndTested(t *testing.T) {
	evals := sampleEvals()
	tested := []string{configKey(evals[0].Candidate.Config), configKey(evals[1].Candidate.Config)}
	baseline := map[string]float64{"cpu_seconds": 2.5}
	ckpt := &Checkpoint{
		TaskID: "task-1", Round: 2, Evals: evals, Tested: tested,
		Baseline: baseline, GoalHash: GoalHash(sampleGoal()),
	}

	r := &Runner{taskID: "task-1"}
	if err := r.ResumeFrom(ckpt, sampleGoal()); err != nil {
		t.Fatalf("ResumeFrom 应成功，got %v", err)
	}

	st := r.takeResume()
	if st == nil {
		t.Fatal("应存在待消费的续跑状态")
	}
	if st.round != 2 {
		t.Errorf("轮次应为 2，实际 %d", st.round)
	}
	if len(st.evals) != 2 || st.evals[0].Candidate.ID != "cand-1" {
		t.Fatalf("候选结果未恢复: %+v", st.evals)
	}
	if got := resumeStartRound(st); got != 3 {
		t.Errorf("续跑应从第 3 轮开始，实际第 %d 轮", got)
	}
	// 不重测已测配置：检查点里的 key 与重新计算的 key 一致。
	for _, cfg := range []map[string]interface{}{evals[0].Candidate.Config, evals[1].Candidate.Config} {
		if !st.tested[configKey(cfg)] {
			t.Errorf("已测配置 %s 应被标记为跳过", configKey(cfg))
		}
	}
	if !reflect.DeepEqual(st.baseline, baseline) {
		t.Errorf("基线未恢复: %+v", st.baseline)
	}
	// 消费后再取应为 nil（一次性，避免后续 Run 重复续跑）。
	if r.takeResume() != nil {
		t.Error("续跑状态应只能被消费一次")
	}
}

// TestResumeFrom_RebuildsTestedWhenMissing 验证历史检查点缺 tested 列表时用候选配置重建，
// 保证「已测过的配置不会在续跑时被再测一遍」这条语义不丢。
func TestResumeFrom_RebuildsTestedWhenMissing(t *testing.T) {
	evals := sampleEvals()
	ckpt := &Checkpoint{TaskID: "task-1", Round: 1, Evals: evals, Baseline: map[string]float64{}}

	r := &Runner{taskID: "task-1"}
	if err := r.ResumeFrom(ckpt); err != nil {
		t.Fatalf("ResumeFrom 应成功，got %v", err)
	}
	st := r.takeResume()
	for _, ev := range evals {
		if !st.tested[configKey(ev.Candidate.Config)] {
			t.Errorf("应从候选配置重建已测 key: %s", configKey(ev.Candidate.Config))
		}
	}
}

// TestResumeFrom_RejectsGoalChanged 验证目标变更时拒绝续跑（不能拿旧结果给新目标背书）。
func TestResumeFrom_RejectsGoalChanged(t *testing.T) {
	ckpt := &Checkpoint{
		TaskID: "task-1", Round: 1, Evals: sampleEvals(),
		GoalHash: GoalHash(sampleGoal()),
	}
	changed := sampleGoal()
	changed.MaxExperiments = 999

	r := &Runner{taskID: "task-1"}
	err := r.ResumeFrom(ckpt, changed)
	if !errors.Is(err, ErrGoalChanged) {
		t.Fatalf("目标变更应返回 ErrGoalChanged，got %v", err)
	}
	if !strings.Contains(err.Error(), "目标") {
		t.Errorf("错误信息应说明目标变更，got %q", err.Error())
	}
	if r.resume != nil {
		t.Error("校验失败时不应改动内部续跑状态")
	}
}

// TestResumeFrom_RejectsInvalid 验证空检查点、非法轮次、任务不匹配均被拒绝。
func TestResumeFrom_RejectsInvalid(t *testing.T) {
	r := &Runner{taskID: "task-1"}
	if err := r.ResumeFrom(nil); !errors.Is(err, ErrNilCheckpoint) {
		t.Fatalf("空检查点应返回 ErrNilCheckpoint，got %v", err)
	}
	if err := r.ResumeFrom(&Checkpoint{TaskID: "task-1", Round: -1}); err == nil {
		t.Fatal("非法轮次应报错")
	}
	err := r.ResumeFrom(&Checkpoint{TaskID: "task-other", Round: 1})
	if err == nil || !strings.Contains(err.Error(), "task-other") {
		t.Fatalf("任务不匹配应报错，got %v", err)
	}
	if r.resume != nil {
		t.Error("非法检查点不应留下续跑状态")
	}
}

// TestSaveCheckpoint_WritesSnapshot 验证每轮结束的检查点快照内容正确（round/evals/tested/baseline/goalhash）。
func TestSaveCheckpoint_WritesSnapshot(t *testing.T) {
	store := newFakeCheckpointStore()
	r := &Runner{taskID: "task-1", ckptStore: store}
	var events []optimizer.Event
	r.SetObserver(func(ev optimizer.Event) { events = append(events, ev) })

	evals := sampleEvals()
	tested := map[string]bool{configKey(evals[0].Candidate.Config): true, "b-key": true, "a-key": true}
	baseline := map[string]float64{"cpu_seconds": 2.5}
	r.saveCheckpoint(sampleGoal(), 2, evals, tested, baseline)

	if len(store.saved) != 1 {
		t.Fatalf("应写入 1 个检查点，实际 %d", len(store.saved))
	}
	got := store.saved[0]
	if got.TaskID != "task-1" || got.Round != 2 {
		t.Errorf("任务/轮次不符: %+v", got)
	}
	if len(got.Evals) != 2 {
		t.Errorf("候选快照应为 2 个，实际 %d", len(got.Evals))
	}
	if !reflect.DeepEqual(got.Tested, []string{"a-key", "b-key", configKey(evals[0].Candidate.Config)}) {
		t.Errorf("已测 key 应按字典序落库: %v", got.Tested)
	}
	if !reflect.DeepEqual(got.Baseline, baseline) {
		t.Errorf("基线快照不符: %+v", got.Baseline)
	}
	if got.GoalHash != GoalHash(sampleGoal()) {
		t.Errorf("目标哈希不符: %s", got.GoalHash)
	}
	// 基线在内存态改动不应影响已落库快照（快照是拷贝）。
	baseline["cpu_seconds"] = 999
	if got.Baseline["cpu_seconds"] != 2.5 {
		t.Error("检查点应持有基线拷贝，不受后续内存改动影响")
	}
	// 检查点事件带轮次且不改写状态机（Stage 为空）。
	if len(events) != 1 || events[0].Round != 2 || events[0].Stage != "" {
		t.Errorf("检查点事件应为「带轮次、无阶段」: %+v", events)
	}
}

// TestSaveCheckpoint_FailureIsNonFatal 验证保存失败只记日志、不 panic、不影响主流程。
func TestSaveCheckpoint_FailureIsNonFatal(t *testing.T) {
	store := newFakeCheckpointStore()
	store.saveErr = errors.New("db down")
	r := &Runner{taskID: "task-1", ckptStore: store}

	r.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{"k": true}, nil) // 不应 panic
	if len(store.saved) != 0 {
		t.Error("失败时不应记录快照")
	}
}

// TestSaveCheckpoint_NoStoreOrNoTaskIDIsNoop 验证未注入存储（或任务 ID 为空）时完全不落库，
// 即「未启用检查点的行为与引入前一致」。
func TestSaveCheckpoint_NoStoreOrNoTaskIDIsNoop(t *testing.T) {
	r := &Runner{}
	r.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{"k": true}, nil)

	store := newFakeCheckpointStore()
	r2 := &Runner{ckptStore: store} // taskID 与 spec.TaskID 均为空
	r2.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{"k": true}, nil)
	if len(store.saved) != 0 {
		t.Error("任务 ID 为空时不应落库")
	}
	if r2.takeResume() != nil {
		t.Error("未调用 ResumeFrom 时不应有待消费的续跑状态")
	}
}

// TestSaveCheckpoint_FallsBackToSpecTaskID 验证未显式 SetTaskID 时回退 RunSpec.TaskID。
func TestSaveCheckpoint_FallsBackToSpecTaskID(t *testing.T) {
	store := newFakeCheckpointStore()
	r := &Runner{ckptStore: store}
	r.spec.TaskID = "task-from-spec"

	r.saveCheckpoint(sampleGoal(), 3, sampleEvals(), map[string]bool{}, nil)
	if len(store.saved) != 1 || store.saved[0].TaskID != "task-from-spec" {
		t.Fatalf("应回退 RunSpec.TaskID: %+v", store.saved)
	}
}

// TestSetCheckpointStoreNilDisablesResume 验证 nil 存储 = 关闭检查点（行为与引入前一致）。
func TestSetCheckpointStoreNilDisablesResume(t *testing.T) {
	r := &Runner{taskID: "task-1"}
	r.SetCheckpointStore(nil)
	r.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{"k": true}, nil)
	if r.ckptStore != nil {
		t.Fatal("nil 注入了非 nil 存储")
	}
}

// TestValidateResumeGoal 验证 controlplane 侧共用的目标校验入口。
func TestValidateResumeGoal(t *testing.T) {
	ckpt := &Checkpoint{GoalHash: GoalHash(sampleGoal())}
	if err := ValidateResumeGoal(ckpt, sampleGoal()); err != nil {
		t.Fatalf("同目标应通过校验，got %v", err)
	}
	if err := ValidateResumeGoal(nil, sampleGoal()); !errors.Is(err, ErrNilCheckpoint) {
		t.Fatalf("空检查点应报错，got %v", err)
	}
	other := sampleGoal()
	other.Minimize = []string{"latency_ms"}
	if err := ValidateResumeGoal(ckpt, other); !errors.Is(err, ErrGoalChanged) {
		t.Fatalf("目标变更应报错，got %v", err)
	}
	// 空 GoalHash 视为未记录，放行（兼容早期无哈希的检查点）。
	if err := ValidateResumeGoal(&Checkpoint{}, other); err != nil {
		t.Fatalf("空哈希应放行，got %v", err)
	}
}

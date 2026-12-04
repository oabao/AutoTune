package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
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
	r.saveCheckpoint(sampleGoal(), 2, evals, tested, baseline, nil, nil)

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

// TestSaveCheckpoint_PersistsBaselineStats 守住「基线采样分布随检查点落库」。
//
// 为什么必须持久化：统计显著判定（D02 §9.4）是双样本检验，续跑若丢掉分布，
// 续跑后的每个候选都会因为「基线样本不足」被判 PROMISING —— 而报告表面完全正常，
// 用户只会觉得「续跑之后判定变差了」。所以这里既断言落库，也断言**深拷贝**
// （切片共用底层数组会让后续排序/追加悄悄改写历史快照）。
func TestSaveCheckpoint_PersistsBaselineStats(t *testing.T) {
	store := newFakeCheckpointStore()
	r := &Runner{taskID: "task-1", ckptStore: store}

	baselineStats := map[string]benchmark.MetricStats{
		"cpu_seconds": {Values: []float64{0.98, 1.0, 1.02}, Mean: 1.0, Median: 1.0, StdDev: 0.0163},
	}
	r.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{"k": true},
		map[string]float64{"cpu_seconds": 1.0}, baselineStats, nil)

	if len(store.saved) != 1 {
		t.Fatalf("应写入 1 个检查点，实际 %d", len(store.saved))
	}
	got := store.saved[0].BaselineStats["cpu_seconds"]
	if len(got.Values) != 3 || got.Mean != 1.0 {
		t.Fatalf("检查点必须保存基线采样分布，实际 %+v", got)
	}

	// 深拷贝：改内存里的切片不得影响已落库快照。
	baselineStats["cpu_seconds"].Values[0] = 999
	if store.saved[0].BaselineStats["cpu_seconds"].Values[0] != 0.98 {
		t.Error("检查点应持有 Values 的拷贝（共用底层数组会让历史快照被后续改动污染）")
	}
}

// TestResumeFromRestoresBaselineStats 验证续跑能读回分布（否则续跑后判定能力静默消失）。
func TestResumeFromRestoresBaselineStats(t *testing.T) {
	r := &Runner{taskID: "task-1"}
	ckpt := &Checkpoint{
		TaskID:   "task-1",
		Round:    1,
		Baseline: map[string]float64{"cpu_seconds": 1.0},
		BaselineStats: map[string]benchmark.MetricStats{
			"cpu_seconds": {Values: []float64{0.98, 1.0, 1.02}, Mean: 1.0},
		},
	}
	if err := r.ResumeFrom(ckpt); err != nil {
		t.Fatalf("ResumeFrom 失败: %v", err)
	}
	if r.resume == nil {
		t.Fatal("续跑状态应被记录")
	}
	if len(r.resume.baselineStats["cpu_seconds"].Values) != 3 {
		t.Fatalf("续跑必须恢复基线采样分布，实际 %+v", r.resume.baselineStats)
	}
}

// TestSaveCheckpoint_FailureIsNonFatal 验证保存失败只记日志、不 panic、不影响主流程。
func TestSaveCheckpoint_FailureIsNonFatal(t *testing.T) {
	store := newFakeCheckpointStore()
	store.saveErr = errors.New("db down")
	r := &Runner{taskID: "task-1", ckptStore: store}

	r.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{"k": true}, nil, nil, nil) // 不应 panic
	if len(store.saved) != 0 {
		t.Error("失败时不应记录快照")
	}
}

// TestSaveCheckpoint_NoStoreOrNoTaskIDIsNoop 验证未注入存储（或任务 ID 为空）时完全不落库，
// 即「未启用检查点的行为与引入前一致」。
func TestSaveCheckpoint_NoStoreOrNoTaskIDIsNoop(t *testing.T) {
	r := &Runner{}
	r.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{"k": true}, nil, nil, nil)

	store := newFakeCheckpointStore()
	r2 := &Runner{ckptStore: store} // taskID 与 spec.TaskID 均为空
	r2.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{"k": true}, nil, nil, nil)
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

	r.saveCheckpoint(sampleGoal(), 3, sampleEvals(), map[string]bool{}, nil, nil, nil)
	if len(store.saved) != 1 || store.saved[0].TaskID != "task-from-spec" {
		t.Fatalf("应回退 RunSpec.TaskID: %+v", store.saved)
	}
}

// TestSetCheckpointStoreNilDisablesResume 验证 nil 存储 = 关闭检查点（行为与引入前一致）。
func TestSetCheckpointStoreNilDisablesResume(t *testing.T) {
	r := &Runner{taskID: "task-1"}
	r.SetCheckpointStore(nil)
	r.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{"k": true}, nil, nil, nil)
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

// TestSaveCheckpointRecordsConfigHash 验证检查点记录了配置哈希。
//
// 没有它，续跑就无法知道「Baseline 是在哪份配置下测出来的」——配置变了还沿用它，
// 回归判定会把配置差异当成优化收益。
func TestSaveCheckpointRecordsConfigHash(t *testing.T) {
	store := newFakeCheckpointStore()
	r := &Runner{taskID: "task-1", ckptStore: store}
	cfg := map[string]interface{}{"workers": 4, "size": 100000}

	r.saveCheckpoint(sampleGoal(), 1, sampleEvals(), map[string]bool{}, nil, nil, cfg)

	if len(store.saved) != 1 {
		t.Fatalf("应写入 1 个检查点，实际 %d", len(store.saved))
	}
	if got := store.saved[0].ConfigHash; got != ConfigHash(cfg) {
		t.Fatalf("检查点应记录配置哈希 %s，实际 %q", ConfigHash(cfg), got)
	}
	if store.saved[0].ConfigHash == "" {
		t.Fatal("配置非空时不应记录空哈希")
	}
}

// TestConfigHashIsStableAndSensitive 验证配置哈希的两个关键性质：
//   - 稳定：键顺序、int/float 表示不同但语义相同的配置，哈希一致；
//   - 敏感：任一字段的值变化，哈希必须变。
func TestConfigHashIsStableAndSensitive(t *testing.T) {
	a := map[string]interface{}{"workers": 4, "size": 100000, "name": "x"}
	b := map[string]interface{}{"name": "x", "size": 100000, "workers": 4} // 顺序不同
	if ConfigHash(a) != ConfigHash(b) {
		t.Fatal("键顺序不同不应影响哈希")
	}

	// 跨存储形态：DB 读出来是 float64，代码里写的是 int
	c := map[string]interface{}{"workers": float64(4), "size": float64(100000), "name": "x"}
	if ConfigHash(a) != ConfigHash(c) {
		t.Fatalf("int 4 与 float64 4 应归一成同一哈希：%s vs %s", ConfigHash(a), ConfigHash(c))
	}

	// 值变了 → 必须变
	d := map[string]interface{}{"workers": 8, "size": 100000, "name": "x"}
	if ConfigHash(a) == ConfigHash(d) {
		t.Fatal("workers 从 4 改成 8，哈希必须变化")
	}

	// 增删键 → 必须变
	e := map[string]interface{}{"workers": 4, "size": 100000, "name": "x", "extra": 1}
	if ConfigHash(a) == ConfigHash(e) {
		t.Fatal("新增字段必须让哈希变化")
	}
}

// TestResumeRejectsConfigChanged 验证续跑时配置变化会被拒绝。
//
// 这是「配置变了不能复用 baseline」的最后一道闸。三组对照：
//   - 哈希相同 → 放行
//   - 哈希不同 → 拒绝，且错误必须可被 errors.Is 识别为 ErrConfigChanged
//   - 空哈希（历史检查点）→ 放行（与 GoalHash 的兼容策略一致）
func TestResumeRejectsConfigChanged(t *testing.T) {
	cfg := map[string]interface{}{"workers": 4}
	other := map[string]interface{}{"workers": 8}

	if err := validateConfigHash(ConfigHash(cfg), cfg); err != nil {
		t.Fatalf("配置未变应放行，实际 %v", err)
	}

	err := validateConfigHash(ConfigHash(cfg), other)
	if err == nil {
		t.Fatal("配置已变必须拒绝续跑")
	}
	if !errors.Is(err, ErrConfigChanged) {
		t.Fatalf("错误应可被识别为 ErrConfigChanged，实际 %v", err)
	}

	// 历史检查点没有 ConfigHash → 放行（否则所有旧检查点都无法续跑）
	if err := validateConfigHash("", other); err != nil {
		t.Fatalf("空哈希应放行（历史检查点兼容），实际 %v", err)
	}
}

// TestResumeFromCarriesConfigHash 验证 ResumeFrom 把检查点里的 ConfigHash 传进续跑状态。
// 少了这一步，Run 里的校验拿到的是空串，等于校验从未生效。
func TestResumeFromCarriesConfigHash(t *testing.T) {
	r := &Runner{taskID: "task-1"}
	ckpt := &Checkpoint{
		TaskID:     "task-1",
		Round:      1,
		ConfigHash: "abc123",
		Evals:      nil,
		Baseline:   map[string]float64{"cpu_seconds": 1},
	}
	if err := r.ResumeFrom(ckpt); err != nil {
		t.Fatalf("ResumeFrom 失败: %v", err)
	}
	if r.resume == nil {
		t.Fatal("应留下续跑状态")
	}
	if r.resume.configHash != "abc123" {
		t.Fatalf("续跑状态应带上配置哈希，实际 %q", r.resume.configHash)
	}
}

// TestRunRejectsResumeWhenConfigChanged 是 R4 的核心验收：**直接驱动 Run**，
// 而不是只测 validateConfigHash 函数。
//
// 为什么必须在 Run 上验：只测函数的话，把 Run 里那行校验删掉测试依然绿 ——
// 而这行才是真正保护 baseline 复用语义的地方（曾经的漏测就是这么发生的）。
//
// 场景：检查点记录的配置是 {workers:4}，当前任务 ctx 的配置是 {workers:8}。
// baseline 是在 workers=4 下测的，配置变了还沿用它，回归判定会把配置差异当成优化收益。
func TestRunRejectsResumeWhenConfigChanged(t *testing.T) {
	store := newFakeCheckpointStore()
	store.latest["task-cfg"] = &Checkpoint{
		TaskID:     "task-cfg",
		Round:      1,
		Baseline:   map[string]float64{"latency_ms": 10},
		GoalHash:   GoalHash(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 2}),
		ConfigHash: ConfigHash(map[string]interface{}{"workers": 4}),
	}

	r := New(multiShapeLLM(t, 2), &flakyAdapter{}, benchmark.NewEngineWithRounds(2),
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-cfg"})
	r.SetTaskID("task-cfg")
	r.SetCheckpointStore(store)

	// 续跑状态必须由 ResumeFrom 注入（Run 只消费，不自己去读 store）。
	if err := r.ResumeFrom(store.latest["task-cfg"]); err != nil {
		t.Fatalf("ResumeFrom 失败: %v", err)
	}

	// 当前配置与检查点不同 → Run 必须在复用 baseline 之前拒绝。
	actx := &adapter.Context{
		ProgramID:     "fake",
		TaskID:        "task-cfg",
		WorkDir:       t.TempDir(),
		Configuration: map[string]interface{}{"workers": 8},
	}
	_, err := r.Run(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 2}, actx)
	if err == nil {
		t.Fatal("配置已变时必须拒绝续跑，实际 Run 成功返回")
	}
	if !errors.Is(err, ErrConfigChanged) {
		t.Fatalf("错误应可被识别为 ErrConfigChanged，实际 %v", err)
	}
}

// TestRunAcceptsResumeWhenConfigUnchanged 是对照组：配置一致时必须正常续跑。
// 少了它，把校验改成「永远拒绝」也能让上一条测试通过。
func TestRunAcceptsResumeWhenConfigUnchanged(t *testing.T) {
	cfg := map[string]interface{}{"workers": 4}
	store := newFakeCheckpointStore()
	store.latest["task-same"] = &Checkpoint{
		TaskID:     "task-same",
		Round:      1,
		Baseline:   map[string]float64{"latency_ms": 10},
		GoalHash:   GoalHash(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 2}),
		ConfigHash: ConfigHash(cfg),
	}

	r := New(multiShapeLLM(t, 2), &flakyAdapter{}, benchmark.NewEngineWithRounds(2),
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-same"})
	r.SetTaskID("task-same")
	if err := r.ResumeFrom(store.latest["task-same"]); err != nil {
		t.Fatalf("ResumeFrom 失败: %v", err)
	}

	actx := &adapter.Context{
		ProgramID:     "fake",
		TaskID:        "task-same",
		WorkDir:       t.TempDir(),
		Configuration: map[string]interface{}{"workers": 4},
	}
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Message) })

	if _, err := r.Run(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 2}, actx); err != nil {
		t.Fatalf("配置未变应允许续跑，实际 %v", err)
	}
	found := false
	for _, m := range events {
		if strings.Contains(m, "从检查点续跑") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("应出现「从检查点续跑」事件")
	}
}

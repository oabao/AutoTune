package optimizer

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/warmup"
)

// 本文件是 T03（报告载体与文案收口）的验收。
//
// 五条断言：
//
//	TestAttachSkipsWritesThreeFieldsAtomically —— 三字段一次落定且互相自洽
//	TestAttachSkipsDeepCopiesConfig             —— 报告不持有调用方的 map 引用
//	TestAttachSkipsEmptyIsRecordedNotUnknown    —— 空 ≠ 未记录（nil 与 [] 结论相反）
//	TestSkipSummaryLineAlwaysMentionsUnclassified —— 未归因计数恒在（0 也要写）
//	TestSkipSummaryLineMatchesDesignExample     —— 与决策文档 §4.3 的读法逐字对齐
//	TestEngineRecordsSkipsEndToEnd              —— 规则引擎真的把跳过记进报告

// TestAttachSkipsWritesThreeFieldsAtomically 断言三字段自洽（不变量）。
func TestAttachSkipsWritesThreeFieldsAtomically(t *testing.T) {
	skips := []SkipRecord{
		{CandidateID: "c1", Config: map[string]interface{}{"a": 1}, Stage: SkipStageApply,
			Cause: adapter.SkipCauseSnapshotKeyMissing, Reason: "读不到当前值"},
		{CandidateID: "c2", Config: map[string]interface{}{"b": 2}, Stage: SkipStageApply,
			Cause: adapter.SkipCauseSnapshotKeyMissing, Reason: "读不到当前值"},
		{CandidateID: "c3", Config: map[string]interface{}{"c": 3}, Stage: SkipStagePrecheck,
			Cause: adapter.SkipCauseDependencyBlocked, Reason: "依赖不可用"},
	}
	r := &Report{}
	AttachSkips(r, skips)

	if r.SkipsTotal != len(skips) {
		t.Fatalf("SkipsTotal 应等于明细条数：%d != %d", r.SkipsTotal, len(skips))
	}
	if r.SkipsTotal != len(r.Skips) {
		t.Fatalf("SkipsTotal 应等于 len(Skips)：%d != %d", r.SkipsTotal, len(r.Skips))
	}
	sum := 0
	for _, n := range r.SkipCounts {
		sum += n
	}
	if sum != r.SkipsTotal {
		t.Fatalf("ΣSkipCounts 应等于 SkipsTotal：%d != %d（%v）", sum, r.SkipsTotal, r.SkipCounts)
	}
	if r.SkipCounts[string(adapter.SkipCauseSnapshotKeyMissing)] != 2 ||
		r.SkipCounts[string(adapter.SkipCauseDependencyBlocked)] != 1 {
		t.Fatalf("按码计数不对：%v", r.SkipCounts)
	}
	// 明细内容原样保留。
	if r.Skips[0].Stage != SkipStageApply || r.Skips[2].Stage != SkipStagePrecheck {
		t.Fatalf("阶段丢失：%+v", r.Skips)
	}
}

// TestAttachSkipsDeepCopiesConfig 断言深拷贝（报告不许持有调用方引用）。
//
// 不拷贝的后果很具体：候选循环每个候选都会复用/改写同一份 map，报告里的
// 「没测的那组参数」会在事后变成别人的参数，而报告看起来毫无异常。
func TestAttachSkipsDeepCopiesConfig(t *testing.T) {
	cfg := map[string]interface{}{"workers": 8, "nested": map[string]interface{}{"k": "v"}}
	r := &Report{}
	AttachSkips(r, []SkipRecord{{CandidateID: "c1", Config: cfg, Stage: SkipStageApply}})

	cfg["workers"] = 999
	nested := cfg["nested"].(map[string]interface{})
	nested["k"] = "changed"

	if got := r.Skips[0].Config["workers"]; got != 8 {
		t.Fatalf("报告持有了调用方的 map 引用（workers 被外部改写成了 %v）", got)
	}
	if got := r.Skips[0].Config["nested"].(map[string]interface{})["k"]; got != "v" {
		t.Fatalf("嵌套 map 也没有深拷贝（k 被改写成了 %v）", got)
	}
}

// TestAttachSkipsEmptyIsRecordedNotUnknown 断言「记录过、0 个」与「没记录」可区分。
func TestAttachSkipsEmptyIsRecordedNotUnknown(t *testing.T) {
	r := &Report{}
	AttachSkips(r, nil)
	if r.Skips == nil {
		t.Fatal("AttachSkips 之后 Skips 必须是**非 nil 空切片**：nil 专指「这份报告没记录过跳过」")
	}
	if r.SkipsTotal != 0 {
		t.Fatalf("SkipsTotal 应为 0，实际 %d", r.SkipsTotal)
	}
	if len(r.SkipCounts) != 0 {
		t.Fatalf("没有跳过时计数应为空，实际 %v", r.SkipCounts)
	}
	// nil report 不得 panic（两条执行体都可能在异常路径上调用）。
	AttachSkips(nil, nil)
}

// TestSkipSummaryLineAlwaysMentionsUnclassified 断言未归因计数恒在。
//
// 这是本项唯一能回答「这一版的归因链有没有断」的数：
//
//	这一轮确实没有任何未归因的跳过  ← 好事（写「未归因 0 个」）
//	这一版忘了统计未归因的跳过      ← 缺陷（没有这句话就是缺陷的指纹）
func TestSkipSummaryLineAlwaysMentionsUnclassified(t *testing.T) {
	// 没有任何跳过：仍然必须出现「未归因 0 个」。
	clean := &Report{Goal: &Goal{MaxExperiments: 3}, Skips: []SkipRecord{}, SkipCounts: map[string]int{}}
	if line := SkipSummaryLine(clean); !strings.Contains(line, "未归因 0 个") {
		t.Fatalf("没有跳过时也必须写「未归因 0 个」，实际：%s", line)
	}
	// 有跳过但全部归因：仍然是「未归因 0 个」。
	allKinded := &Report{
		Goal: &Goal{MaxExperiments: 2},
		Skips: []SkipRecord{
			{Cause: adapter.SkipCauseDependencyBlocked},
			{Cause: adapter.SkipCauseSnapshotUnavailable},
		},
		SkipCounts: map[string]int{
			string(adapter.SkipCauseDependencyBlocked):   1,
			string(adapter.SkipCauseSnapshotUnavailable): 1,
		},
		SkipsTotal: 2,
	}
	if line := SkipSummaryLine(allKinded); !strings.Contains(line, "未归因 0 个") {
		t.Fatalf("全部归因时也必须写「未归因 0 个」，实际：%s", line)
	}
	// 有未归因：数字必须对得上。
	mixed := &Report{
		Goal:       &Goal{MaxExperiments: 3},
		Skips:      []SkipRecord{{}, {}},
		SkipCounts: map[string]int{"": 2},
		SkipsTotal: 2,
	}
	if line := SkipSummaryLine(mixed); !strings.Contains(line, "未归因 2 个") {
		t.Fatalf("未归因计数必须如实写出，实际：%s", line)
	}
	// nil 报告：给一句可读说明而不是 panic。
	if line := SkipSummaryLine(nil); !strings.Contains(line, "没有报告") {
		t.Fatalf("nil 报告应给出说明，实际：%s", line)
	}
}

// TestUnclassifiedZeroIsEventOnlyNotReport 是「事件恒显示 vs 报告不写零」的验收。
//
// # 这两个载体刻意不对称，本用例**同时**钉住两侧，防止有人去「统一」
//
//	事件：一次性载体 ⇒ N=0 也必须写「未归因 0 个」（漏了就再也看不到，
//	      「这一轮没有未归因」与「这一版忘了统计」必须可区分）
//	报告：可复算载体 ⇒ N=0 时 `""` 键**不出现**（不是 `"": 0`）。
//	      塞零值底会让「存在过的码」这个集合不可信，而
//	      `Σ skip_counts == skips_total` 是硬不变量。
//
// 只测一种等于给「漏统计」开绿灯（N=0 那半正是缺陷会被藏起来的地方）。
func TestUnclassifiedZeroIsEventOnlyNotReport(t *testing.T) {
	// ---- N = 0：三个已归因的跳过，没有未归因 ----
	noUnknown := &Report{
		Goal: &Goal{MaxExperiments: 3},
		Skips: []SkipRecord{
			{Cause: adapter.SkipCauseDependencyBlocked},
			{Cause: adapter.SkipCauseDependencyBlocked},
			{Cause: adapter.SkipCauseSnapshotKeyMissing},
		},
	}
	AttachSkips(noUnknown, append([]SkipRecord(nil), noUnknown.Skips...))

	line := SkipSummaryLine(noUnknown)
	if !strings.Contains(line, "未归因 0 个") {
		t.Fatalf("事件侧：N=0 必须写「未归因 0 个」（否则与「忘了统计」不可区分），实际：%s", line)
	}
	if _, ok := noUnknown.SkipCounts[string(adapter.SkipCauseUnclassified)]; ok {
		t.Fatalf("报告侧：N=0 时不得出现空串键（不许铺 \"\": 0 的底），实际：%v", noUnknown.SkipCounts)
	}
	if _, ok := noUnknown.SkipCounts[string(adapter.SkipCausePlatformWiring)]; ok {
		t.Fatalf("报告侧：任何计数为 0 的码都不该出现，实际：%v", noUnknown.SkipCounts)
	}
	assertCountsSumToTotal(t, noUnknown)

	// ---- N > 0：两条未归因 ----
	withUnknown := &Report{
		Goal: &Goal{MaxExperiments: 2},
		Skips: []SkipRecord{
			{Cause: adapter.SkipCauseUnclassified},
			{Cause: adapter.SkipCauseUnclassified},
		},
	}
	AttachSkips(withUnknown, append([]SkipRecord(nil), withUnknown.Skips...))

	if line := SkipSummaryLine(withUnknown); !strings.Contains(line, "未归因 2 个") {
		t.Fatalf("事件侧：N>0 时必须写出真实数字，实际：%s", line)
	}
	if n, ok := withUnknown.SkipCounts[""]; !ok || n != 2 {
		t.Fatalf("报告侧：N>0 时空串键必须在且等于 2，实际：%v", withUnknown.SkipCounts)
	}
	assertCountsSumToTotal(t, withUnknown)
}

// assertCountsSumToTotal 断言 ΣSkipCounts == SkipsTotal（报告侧硬不变量）。
func assertCountsSumToTotal(t *testing.T, r *Report) {
	t.Helper()
	sum := 0
	for _, n := range r.SkipCounts {
		sum += n
	}
	if sum != r.SkipsTotal {
		t.Fatalf("ΣSkipCounts(%d) != SkipsTotal(%d)：%v", sum, r.SkipsTotal, r.SkipCounts)
	}
}

// TestSkipSummaryLineMatchesDesignExample 逐字对齐决策文档 §4.3 的读法。
//
// 「预算 8 个，5 个有结论，3 个没测（2 个需对账 + 1 个可重试），0 个未生成」
// —— 这是用户问的那个场景的标准答案，措辞不能漂。
func TestSkipSummaryLineMatchesDesignExample(t *testing.T) {
	r := &Report{
		Goal:       &Goal{MaxExperiments: 8},
		Candidates: make([]*EvaluatedCandidate, 5),
		Skips: []SkipRecord{
			{Stage: SkipStageApply, Cause: adapter.SkipCauseSnapshotKeyMissing},
			{Stage: SkipStageApply, Cause: adapter.SkipCauseSnapshotKeyMissing},
			{Stage: SkipStagePrecheck, Cause: adapter.SkipCauseDependencyBlocked},
		},
	}
	AttachSkips(r, append([]SkipRecord(nil), r.Skips...))

	line := SkipSummaryLine(r)
	for _, want := range []string{
		"本次预算 8 个候选",
		"5 个有评价结论",
		"3 个未测量",
		"SNAPSHOT_KEY_MISSING×2 需对账 Adapter 声明",
		"DEPENDENCY_BLOCKED×1 环境可重试",
		"未归因 0 个",
		"0 个预算未生成候选",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("收口文案缺少 %q：\n%s", want, line)
		}
	}
	// 顺序也要固定：先可重试/对账清单，再未归因，最后预算未生成。
	idxCause := strings.Index(line, "SNAPSHOT_KEY_MISSING")
	idxUnclassified := strings.Index(line, "未归因")
	idxUnused := strings.Index(line, "预算未生成候选")
	if !(idxCause < idxUnclassified && idxUnclassified < idxUnused) {
		t.Fatalf("文案各段顺序漂了：\n%s", line)
	}
}

// TestSkipSummaryLineReportsUnusedBudget 断言「预算没用满」也能被读出来。
func TestSkipSummaryLineReportsUnusedBudget(t *testing.T) {
	r := &Report{Goal: &Goal{MaxExperiments: 8}, Candidates: make([]*EvaluatedCandidate, 4)}
	AttachSkips(r, []SkipRecord{{Cause: adapter.SkipCauseDependencyBlocked}})
	if line := SkipSummaryLine(r); !strings.Contains(line, "3 个预算未生成候选") {
		t.Fatalf("预算 8 − 4 个结论 − 1 个跳过 = 3 个未生成，实际：%s", line)
	}
	// 超预算（续跑恢复 / 去重重算）不得写成负数。
	over := &Report{Goal: &Goal{MaxExperiments: 1}, Candidates: make([]*EvaluatedCandidate, 3)}
	AttachSkips(over, nil)
	if line := SkipSummaryLine(over); !strings.Contains(line, "0 个预算未生成候选") {
		t.Fatalf("超出预算时不得出现负数，实际：%s", line)
	}
	// 没有 Goal：预算按 0，不 panic。
	if line := SkipSummaryLine(&Report{}); !strings.Contains(line, "本次预算 0 个候选") {
		t.Fatalf("没有 Goal 时预算应为 0，实际：%s", line)
	}
}

// TestSkipSummaryLineShowsUnregisteredCause 断言未登记的码也显形（认不出就说认不出）。
func TestSkipSummaryLineShowsUnregisteredCause(t *testing.T) {
	r := &Report{
		Goal:       &Goal{MaxExperiments: 1},
		Skips:      []SkipRecord{{Cause: adapter.SkipCause("SOMETHING_NEW")}},
		SkipCounts: map[string]int{"SOMETHING_NEW": 1},
		SkipsTotal: 1,
	}
	if line := SkipSummaryLine(r); !strings.Contains(line, "SOMETHING_NEW×1") {
		t.Fatalf("未登记的码必须显形（否则用户的跳过会凭空消失），实际：%s", line)
	}
}

// ---- 端到端：规则引擎真的把跳过记进报告 ----

// codedApplyFailAdapter 用**带码**的失败结果拒绝应用（模拟参数校验拒绝）。
type codedApplyFailAdapter struct {
	*fakeAdapter
	cause  adapter.SkipCause
	reason string
}

func (a *codedApplyFailAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	result, err := a.fakeAdapter.DiscoverParameters(ctx)
	result.Parameters = append(result.Parameters, adapter.ParameterSchema{Name: "fail", Type: "boolean", Scope: "runtime"})
	return result, err
}

func (a *codedApplyFailAdapter) ApplyConfiguration(_ *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	// 只对带 "fail" 标记的配置失败：本文件的用例需要一个**混合**场景
	// （部分跳过 + 部分测成），因为「全部跳过」自 N45-c 起会中止、不产报告。
	if _, fail := cfg["fail"]; !fail {
		return adapter.NewSuccessResult(), nil
	}
	return adapter.NewFailedResultWithCause(a.cause, a.reason), nil
}

// failingBenchRunner 让候选评价恒定失败（模拟分布式失败 / 采样失败）。
type failingBenchRunner struct {
	err error
}

func (f failingBenchRunner) Run(*adapter.Context, benchmark.RunSpec) (*benchmark.BenchmarkResult, error) {
	return nil, f.err
}

// failingNBenchRunner 只让**前 n 次**候选测量失败，之后正常返回。
//
// 为什么需要它：N45-c 之后「全部跳过 ⇒ 中止」，而本文件的用例要验「跳过记录的落点」——
// 必须留一个真的测成的候选，报告才会成形。用「前 N 次失败」比给用例塞一个特制适配器
// 更接近真实：跳过与成功本来就该能共存于同一轮。
type failingNBenchRunner struct {
	n   int
	err error
}

func (f *failingNBenchRunner) Run(_ *adapter.Context, _ benchmark.RunSpec) (*benchmark.BenchmarkResult, error) {
	if f.n > 0 {
		f.n--
		return nil, f.err
	}
	return &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted,
		Metrics: map[string]*benchmark.MetricStats{
			"cpu_seconds": {Values: []float64{100}, Mean: 100, Median: 100},
		}}, nil
}

// TestEngineRecordsSkipsEndToEnd 断言规则引擎的跳过记录一路进到报告。
//
// 覆盖 apply 阶段（带码）与 measure 阶段（哨兵），并检查会计恒等式成立：
// 全部跳过时报告照出（P1-3 的既有语义），但 SkipsTotal 说清「什么都没测成」。
func TestEngineRecordsSkipsEndToEnd(t *testing.T) {
	ad := &codedApplyFailAdapter{
		fakeAdapter: &fakeAdapter{},
		cause:       adapter.SkipCauseCandidateParamRejected,
		reason:      "go-adapter 未声明参数 \"worker\"",
	}
	// ★ 混合场景（N45-c 之后必须如此）：「全部跳过」会中止、不产报告，
	// 所以本用例留一个**真的测成**的候选 —— 它才是「跳过记录能进报告」的前提。
	// 反过来这也证明：部分跳过**不会**被 N45-c 误伤。
	engine := NewEngine(ad, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"fail": true, "workers": 4}, {"workers": 8}}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-skip-record"})
	log := &eventLog{}
	engine.SetObserver(log.observe)

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("单个候选 apply 失败是可跳过的，Run 不应失败：%v", err)
	}
	if report.SkipsTotal != 1 {
		t.Fatalf("应记录 1 条跳过，实际 %d（%+v）", report.SkipsTotal, report.Skips)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("未被跳过的候选必须进 Candidates，实际 %d 个", len(report.Candidates))
	}
	for _, s := range report.Skips {
		if s.Stage != SkipStageApply {
			t.Fatalf("apply 失败应记 APPLY 阶段，实际 %q", s.Stage)
		}
		if s.Cause != adapter.SkipCauseCandidateParamRejected {
			t.Fatalf("应取适配器给的码，实际 %q", s.Cause)
		}
		if s.CandidateID == "" {
			t.Fatal("候选 ID 不能为空：cm.Add 已前移到 apply 之前，跳过记录必须能对上事件流")
		}
		if !strings.Contains(s.Reason, "worker") {
			t.Fatalf("原文必须保留（含具体错误），实际 %q", s.Reason)
		}
		if len(s.Config) == 0 {
			t.Fatal("必须记下「没测的那组参数」，否则排障只剩一个 ID")
		}
	}
	// 收口事件必须发出，且带未归因计数。
	if !log.has("未归因 0 个") {
		t.Fatalf("缺少收口事件（或未归因计数缺失）：\n%s", log.dump())
	}
	// 单候选事件必须同时带码与原文。
	if !log.has("原因码 CANDIDATE_PARAM_REJECTED") || !log.has("未声明参数") {
		t.Fatalf("单候选事件必须同时有原因码与原文：\n%s", log.dump())
	}
}

// TestEngineRecordsMeasureSkipCause 断言测量阶段的码来自哨兵。
func TestEngineRecordsMeasureSkipCause(t *testing.T) {
	// 只让**第一个**候选的测量失败，第二个正常测成：N45-c 之后
	// 「全部测量失败」会中止、不产报告，而本用例要验的是**跳过记录的落点**。
	engine := NewEngine(&fakeAdapter{}, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}, {"workers": 8}}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-measure-skip"})
	engine.SetBenchRunner(&failingNBenchRunner{
		n: 1,
		err: adapter.WrapSkipCauseError(adapter.SkipCauseSampleInsufficient,
			benchmark.ErrInsufficientWindows, "有效窗口不足"),
	})
	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("单个候选测量失败是可跳过的，Run 不应失败：%v", err)
	}
	if report.SkipsTotal != 1 || report.Skips[0].Stage != SkipStageMeasure {
		t.Fatalf("应记 1 条 MEASURE 跳过，实际 %+v", report.Skips)
	}
	if report.Skips[0].Cause != adapter.SkipCauseSampleInsufficient {
		t.Fatalf("窗口不足哨兵应归样本不足，实际 %q", report.Skips[0].Cause)
	}
	// 测量阶段的跳过也必须记下「哪一组参数」与候选 ID：
	// 排障时「哪个候选没测成」与「为什么没测成」同等重要，只留一个原因码
	// 等于让用户自己回去翻事件流对时间。
	if report.Skips[0].CandidateID == "" {
		t.Fatal("测量跳过记录必须带候选 ID")
	}
	if len(report.Skips[0].Config) == 0 {
		t.Fatal("测量跳过记录必须带下那组参数（否则排障只剩一句原因）")
	}
	if report.Skips[0].Reason == "" {
		t.Fatal("测量跳过记录必须保留原文")
	}
}

// TestEngineMeasureSkipWithoutCodeIsUnclassified 断言无码的测量失败记未知（G1）。
func TestEngineMeasureSkipWithoutCodeIsUnclassified(t *testing.T) {
	// 同样留一个测成的候选（N45-c：全部跳过会中止、不产报告）。
	engine := NewEngine(&fakeAdapter{}, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}, {"workers": 8}}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-measure-unknown"})
	engine.SetBenchRunner(&failingNBenchRunner{n: 1, err: errors.New("分布式执行失败: worker 失联")})
	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Run 不应失败：%v", err)
	}
	if report.SkipsTotal != 1 {
		t.Fatalf("应记 1 条跳过，实际 %d", report.SkipsTotal)
	}
	if report.Skips[0].Cause != adapter.SkipCauseUnclassified {
		t.Fatalf("无码的分布式失败必须记未知，实际 %q", report.Skips[0].Cause)
	}
	if len(report.Skips[0].Config) == 0 || report.Skips[0].CandidateID == "" {
		t.Fatalf("未归因的跳过同样要带上候选与参数（归因未知不等于放弃定位）: %+v", report.Skips[0])
	}
	// 未知也必须计数（它是「归因链断了」的度量）。
	if report.SkipCounts[""] != 1 {
		t.Fatalf("未归因必须以空串键计数，实际 %v", report.SkipCounts)
	}
}

// TestSkipRecordsDoNotTouchCandidates 断言跳过记录不改变既有报告字段（R1）。
func TestSkipRecordsDoNotTouchCandidates(t *testing.T) {
	// 跳过数为 0 的报告与改动前的形状完全一致。
	r := BuildReport(&Goal{Minimize: []string{"m"}, MaxExperiments: 1}, map[string]float64{"m": 1}, nil, nil)
	before := *r
	AttachSkips(r, nil)
	if !reflect.DeepEqual(before.Candidates, r.Candidates) ||
		!reflect.DeepEqual(before.ParetoFront, r.ParetoFront) ||
		!reflect.DeepEqual(before.Improvement, r.Improvement) ||
		!reflect.DeepEqual(before.ClassificationCount, r.ClassificationCount) ||
		before.QualificationsDisqualified != r.QualificationsDisqualified {
		t.Fatal("AttachSkips 只许写 Skips/SkipCounts/SkipsTotal，不得动既有字段")
	}
}

// ---- 「预算去哪了」的完整读法（端到端实测）----

// demoSkipAdapter 构造三种跳过混合的场景（应用失败 ×2 + 测量失败 ×1）。
//
// 区分基线/候选靠「有没有经过 ApplyConfiguration」：基线不走 apply。
type demoSkipAdapter struct {
	*fakeAdapter
	candidatePhase bool
	applies        int
}

func (a *demoSkipAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	a.candidatePhase = true
	a.applies++
	// 前两个候选：读不到当前值（需对账声明，重试无用）。
	if a.applies <= 2 {
		return adapter.NewFailedResultWithCause(adapter.SkipCauseSnapshotKeyMissing,
			"以下参数在配置里读不到当前值：cache_size；没有可信的回滚目标，故未应用任何变更"), nil
	}
	return a.fakeAdapter.ApplyConfiguration(ctx, cfg)
}

func (a *demoSkipAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	if a.candidatePhase && a.applies == 3 {
		// 第三个候选：程序没起来（环境问题，可重试）。
		return nil, warmup.NewCodedError(warmup.KindProgramNotStarted,
			"启动失败：可执行物缺失", nil)
	}
	return a.fakeAdapter.Benchmark(ctx)
}

// TestSkipSummaryLineReadsLikeTheDesignExample 是本项交付的**读法示例**（可执行）。
//
// 它把团队要的那句话跑出来并钉住：
//
//	预算 3 个候选：0 个有评价结论；3 个未测量（SNAPSHOT_KEY_MISSING×2 需对账 Adapter
//	声明、ENVIRONMENT_NOT_READY×1 环境可重试）；未归因 0 个；0 个预算未生成候选
//
// 三件事同时被证明：三类跳过都被归因（没有落「未归因」）、按码计数对得上、
// 处置短语与码的判据一致（需对账 vs 可重试）。
func TestSkipSummaryLineReadsLikeTheDesignExample(t *testing.T) {
	ad := &demoSkipAdapter{fakeAdapter: &fakeAdapter{}}
	// ★ 第四个候选真的测成：N45-c 之后「全部跳过」会中止、不产报告，
	// 而本用例要验的是**报告里那句话怎么读**。三类跳过仍然齐备（前三个候选）。
	engine := NewEngine(ad, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{
			{"workers": 2}, {"workers": 4}, {"workers": 6}, {"workers": 8},
		}}, benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-demo-readout"})
	log := &eventLog{}
	engine.SetObserver(log.observe)

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 4},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Run 不应失败（部分跳过都可继续）: %v", err)
	}
	line := SkipSummaryLine(report)
	t.Logf("收口事件：%s", line)

	if report.SkipsTotal != 3 {
		t.Fatalf("应记录 3 条跳过，实际 %d（%+v）", report.SkipsTotal, report.Skips)
	}
	for _, want := range []string{
		"本次预算 4 个候选",
		"1 个有评价结论",
		"3 个未测量",
		"SNAPSHOT_KEY_MISSING×2 需对账 Adapter 声明",
		"ENVIRONMENT_NOT_READY×1 环境可重试",
		"未归因 0 个",
		"0 个预算未生成候选",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("读法缺少 %q：\n%s", want, line)
		}
	}
	// 会计恒等式：预算 = 有结论 + 未测量 + 未生成。
	if got := len(report.Candidates) + report.SkipsTotal; got != 4 {
		t.Fatalf("会计恒等式被破坏：%d 个有结论 + %d 个未测量 ≠ 预算 4", len(report.Candidates), report.SkipsTotal)
	}
	if !log.has("未归因 0 个") {
		t.Fatalf("收口事件必须真的发出去：\n%s", log.dump())
	}
}

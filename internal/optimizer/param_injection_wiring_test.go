package optimizer

// 本文件是 N45-d T05 的接线验收：**新码必须能从适配器一路走到报告**。
//
// 三件事各自钉一条：
//
//	① 注入差集 ⇒ 候选被跳过（不是「测成基线」），且不进入 Benchmark；
//	② 适配器未自报 ⇒ 行为与今天完全一致（安全阀）；
//	③ 新码能进 SkipCounts / DTO（报告的会计恒等式不破）。

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// injectionAdapter 是「声明说可调、注入路径只消费一部分键」的适配器替身。
//
// 形态与 N46 的键级缺陷一致：白名单放行 gc_threads、注入表里只有 workers，
// 程序用默认值跑，apply 却报 SUCCESS。
type injectionAdapter struct {
	*fakeAdapter
	// reported 为 false 时模拟「今天的 8 个 Adapter」：完全不自报。
	reported bool
	// benchCalls 记录候选评价次数（基线另算）。
	benchCalls int
}

func (a *injectionAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Parameters: []adapter.ParameterSchema{
		{Name: "workers", Type: "integer", Scope: "runtime", Default: 4, Minimum: 1, Maximum: 64},
		{Name: "gc_threads", Type: "integer", Scope: "runtime", Default: 2, Minimum: 1, Maximum: 64},
	}}, nil
}

func (a *injectionAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx.Configuration == nil {
		ctx.Configuration = make(map[string]interface{}, len(cfg))
	}
	for k, v := range cfg {
		ctx.Configuration[k] = v
	}
	if !a.reported {
		return adapter.NewSuccessResult(), nil
	}
	// 只自报 workers：gc_threads 声明了却不会被注入（缺陷形态）。
	return adapter.NewSuccessResultWithInjection("workers"), nil
}

func (a *injectionAdapter) Benchmark(*adapter.Context) (*adapter.Result, error) {
	a.benchCalls++
	return adapter.NewSuccessResult(), nil
}

// TestInjectionGapSkipsCandidateInsteadOfMeasuringBaseline 是 T05 的核心验收。
func TestInjectionGapSkipsCandidateInsteadOfMeasuringBaseline(t *testing.T) {
	ad := &injectionAdapter{fakeAdapter: &fakeAdapter{}, reported: true}
	engine := NewEngine(ad, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{
			// 这个候选同时改两个键：workers 会被注入，gc_threads 不会。
			{"workers": 8, "gc_threads": 4},
			// 一个只改 workers 的候选：不受影响，应正常测到。
			{"workers": 16},
		}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45d-injection"})

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "injection", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("单个候选被跳过后本轮应继续，Run 不应失败：%v", err)
	}

	// ① 跳过记录：码 + 点名差集键。
	if report.SkipsTotal != 1 {
		t.Fatalf("应有 1 条跳过记录（注入差集那个候选），实际 %d 条：%+v", report.SkipsTotal, report.Skips)
	}
	skip := report.Skips[0]
	if skip.Cause != adapter.SkipCauseParamAcceptedButIgnored {
		t.Fatalf("注入差集应带 PARAM_ACCEPTED_BUT_IGNORED，实际 %q（Reason：%s）", skip.Cause, skip.Reason)
	}
	if skip.Stage != SkipStageApply {
		t.Fatalf("注入判定发生在 apply 之后、测量之前，阶段应为 APPLY，实际 %q", skip.Stage)
	}
	if !contains(skip.Reason, "gc_threads") {
		t.Fatalf("Reason 必须点名差集里的键（否则用户不知道该改哪个声明）：%q", skip.Reason)
	}
	if skip.CandidateID == "" {
		t.Fatal("跳过记录必须带 candidate_id")
	}

	// ② 差集候选**从未进入 Benchmark**：基线 1 次 + 合法候选 1 次。
	if ad.benchCalls != 2 {
		t.Fatalf("注入差集的候选不得进入 Benchmark：期望 2（基线 1 + 合法候选 1），实际 %d"+
			"（多出来的那次就是「键没生效却被测成结论」）", ad.benchCalls)
	}

	// ③ 只有合法候选进报告。
	if len(report.Candidates) != 1 {
		t.Fatalf("应只有合法候选进入报告，实际 %d 个：%+v", len(report.Candidates), report.Candidates)
	}
	if got, _ := report.Candidates[0].Candidate.Config["workers"].(int); got != 16 {
		t.Fatalf("进入报告的应是那个合法候选（workers=16），实际 %+v", report.Candidates[0].Candidate.Config)
	}

	// ④ 会计恒等式：预算 = 结论 + 跳过 + 从未生成。
	if got := len(report.Candidates) + report.SkipsTotal; got != 2 {
		t.Fatalf("预算 2 = %d 个结论 + %d 个跳过，实际合计 %d", len(report.Candidates), report.SkipsTotal, got)
	}
	// ⑤ 新码进了 SkipCounts（报告层无需新字段，靠动态计数）。
	if report.SkipCounts[string(adapter.SkipCauseParamAcceptedButIgnored)] != 1 {
		t.Fatalf("SkipCounts 应记录新码 1 次，实际 %v", report.SkipCounts)
	}
	// ⑥ 收口事件里该码可读（处置来自码自身的判据，不另写 switch）。
	if line := SkipSummaryLine(report); !contains(line, string(adapter.SkipCauseParamAcceptedButIgnored)) {
		t.Fatalf("收口事件应列出新码，实际 %q", line)
	}
}

// TestInjectionCheckIsNoOpWithoutSelfReport 验证安全阀：未自报 ⇒ 与今天一字不差。
//
// 这是本设计的第二道防线：能力缺失的后果必须是**回到今天的行为**，
// 不是换一个结论。今天的 8 个语言 Adapter 都还没自报，所以这条特别要紧。
func TestInjectionCheckIsNoOpWithoutSelfReport(t *testing.T) {
	ad := &injectionAdapter{fakeAdapter: &fakeAdapter{}, reported: false}
	engine := NewEngine(ad, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 8, "gc_threads": 4}}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45d-noreport"})

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1},
		&adapter.Context{ProgramID: "injection", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("未自报时不应影响 Run：%v", err)
	}
	if report.SkipsTotal != 0 {
		t.Fatalf("未自报不得产生跳过（否则「没报」被当成「一个都没注入」），实际 %+v", report.Skips)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("未自报时候选应照常测到，实际 %d 个", len(report.Candidates))
	}
	if ad.benchCalls != 2 {
		t.Fatalf("未自报时基线 + 候选各测一次，实际 %d 次", ad.benchCalls)
	}
}

// TestClassifyInjectionSkipReportsGap 直接钉住分类函数的三个出口。
func TestClassifyInjectionSkipReportsGap(t *testing.T) {
	// 未自报 ⇒ 无结论。
	if _, _, ok := ClassifyInjectionSkip(adapter.NewSuccessResult(), []string{"workers"}); ok {
		t.Fatal("未自报时不得产生结论")
	}
	// nil 结果 ⇒ 无结论（防御）。
	if _, _, ok := ClassifyInjectionSkip(nil, []string{"workers"}); ok {
		t.Fatal("nil 结果不得产生结论")
	}
	// 全部注入 ⇒ 无结论。
	res := adapter.NewSuccessResultWithInjection("workers")
	if _, _, ok := ClassifyInjectionSkip(res, []string{"workers"}); ok {
		t.Fatal("请求的键都被注入时不应产生结论")
	}
	// 差集 ⇒ 有结论且点名。
	code, detail, ok := ClassifyInjectionSkip(res, []string{"workers", "gc_threads"})
	if !ok || code != adapter.SkipCauseParamAcceptedButIgnored {
		t.Fatalf("差集应给出 PARAM_ACCEPTED_BUT_IGNORED，实际 (%q,%v)", code, ok)
	}
	if !contains(detail, "gc_threads") {
		t.Fatalf("detail 必须点名差集键：%q", detail)
	}
}

// contains 是 strings.Contains 的薄封装（本文件多处用到，避免重复 import 干扰阅读）。
func contains(s, sub string) bool {
	if len(sub) == 0 || len(s) < len(sub) {
		return false
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// warningAdapter 是「apply 成功但带告警」的适配器替身（配置中心式目标的静态参数形态）。
type warningAdapter struct {
	*fakeAdapter
}

func (a *warningAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Parameters: []adapter.ParameterSchema{
		{Name: "workers", Type: "integer", Scope: "runtime", Default: 4, Minimum: 1, Maximum: 64},
	}}, nil
}

func (a *warningAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx.Configuration == nil {
		ctx.Configuration = make(map[string]interface{}, len(cfg))
	}
	for k, v := range cfg {
		ctx.Configuration[k] = v
	}
	res := adapter.NewSuccessResult()
	res.Warnings = []string{
		"参数 workers 在实验前是静态参数：可能未在运行时生效，指标等于基线时不能判定「这个参数没用」",
		"本次变更把参数 workers 从静态提升为动态，这个副作用不可回滚",
	}
	return res, nil
}

// TestApplyWarningsReachTheEventStream 断言「成功但可能不算数」的告警不会被静默丢掉。
//
// N45-d §1.3：告警不拒绝、不放行，但它限定「这份测量结果能不能当证据」。
// 静默丢弃的后果是读者把「可能没生效」当成「已经生效」—— 那正是本项目一直在杀的
// 那类假结论。所以必须进事件流，且必须与候选 ID 对上。
func TestApplyWarningsReachTheEventStream(t *testing.T) {
	engine := NewEngine(&warningAdapter{fakeAdapter: &fakeAdapter{}}, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 8}}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45d-warn"})
	var events []string
	engine.SetObserver(func(e Event) { events = append(events, e.Stage+"|"+e.Message) })

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1},
		&adapter.Context{ProgramID: "warning", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("带告警的成功不应让 Run 失败：%v", err)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("候选必须照常被测到（告警不放行也不拒绝），实际 %d 个", len(report.Candidates))
	}
	joined := strings.Join(events, "\n")
	if !strings.Contains(joined, "不能判定「这个参数没用」") {
		t.Fatalf("告警必须进事件流（否则读者把「可能没生效」当成「已生效」）：\n%s", joined)
	}
	if !strings.Contains(joined, "不可回滚") {
		t.Fatalf("第二条告警（状态不可回滚）也必须进事件流：\n%s", joined)
	}
}

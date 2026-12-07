package optimizer

// 本文件是 N45-c 的验收：**一个候选都没测成 ⇒ 中止，不许产出「成功状的空报告」**。
//
// # 为什么这一格必须存在
//
// 在此之前，只有「依赖门禁全阻断」会中止（P1-3 §4.3.1）。其它原因全跳过时：
//
//	evals 空 ⇒ 前沿空 ⇒ Improvement 全 0、ClassificationCount 空
//	⇒ 上游把「什么都没测」置成 COMPLETED
//	⇒ 用户拿到一份**看起来跑过了、只是没有改善**的报告
//
// 这一族已经禁了两路（SKIPPED 伪装成「无需对账」、PASSED 伪装成「核对过」），
// 而这一格更重：它不是「有保留的报告」，是「看起来跑过的报告」。
//
// # 判据为什么是 `len(evals)==0`
//
// 它问的是「有没有测到东西」，不是「跳过了多少」：
//
//	run.result == nil（窗口不足 / 基础设施失败） ⇒ 进 skips
//	StatusCorrectnessFailed                      ⇒ **照常进 evals**（判 INVALID）
//	有结果                                        ⇒ 进 evals
//
// ⇒ `len(evals)==0` 严格等价于「一个候选都没产出过结果」。
// 「部分跳过 + 部分测成」⇒ evals>0 ⇒ **走原路出报告**（本文件的对照组钉住这一点）。

import (
	"errors"
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// TestNothingMeasuredAbortsInsteadOfEmptyReport 是主用例：全跳过 ⇒ 中止。
//
// 三种原因各跑一遍 —— 它们的处置不同（换候选 / 对账 / 重试），但**结局必须一致**：
// 什么都没测成就不许出报告。
func TestNothingMeasuredAbortsInsteadOfEmptyReport(t *testing.T) {
	cases := []struct {
		name string
		// wantIn 是本例**额外**必须在文案里出现的信息（不同原因看到的东西不同：
		// 有码的看分类计数与处置，无码的只能看「全部未归因」）。
		wantIn []string
		build  func() (*Engine, *Goal)
	}{
		{
			name:   "全部 apply 被拒（候选问题）",
			wantIn: []string{"CANDIDATE_PARAM_REJECTED×2", "候选/声明问题（重试无效）"},
			build: func() (*Engine, *Goal) {
				ad := &codedApplyFailAdapter{fakeAdapter: &fakeAdapter{},
					cause:  adapter.SkipCauseCandidateParamRejected,
					reason: `go-adapter 未声明参数 "worker"`}
				e := NewEngine(ad, benchmark.NewEngineWithRounds(1),
					fixedSearcher{configs: []map[string]interface{}{{"fail": true, "workers": 4}, {"fail": true, "workers": 8}}},
					benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45c-apply"})
				return e, &Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2}
			},
		},
		{
			name:   "全部测量失败（环境可重试）",
			// 全可重试时**可以**说「可重试」—— 这是唯一允许出现的档（第三段按码判据生成）。
			wantIn: []string{"ENVIRONMENT_NOT_READY×1", "环境问题：修好环境后重试"},
			build: func() (*Engine, *Goal) {
				e := NewEngine(&fakeAdapter{}, benchmark.NewEngineWithRounds(1),
					fixedSearcher{configs: []map[string]interface{}{{"workers": 4}}},
					benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45c-measure"})
				e.SetBenchRunner(failingBenchRunner{
					err: adapter.WrapSkipCauseError(adapter.SkipCauseEnvironmentNotReady,
						errors.New("worker 失联"), "分布式执行失败"),
				})
				return e, &Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}
			},
		},
		{
			name:   "全部未归因（无码）",
			wantIn: []string{"未归因×1", "请按各原因分别处置"},
			build: func() (*Engine, *Goal) {
				e := NewEngine(&fakeAdapter{}, benchmark.NewEngineWithRounds(1),
					fixedSearcher{configs: []map[string]interface{}{{"workers": 4}}},
					benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45c-unknown"})
				e.SetBenchRunner(failingBenchRunner{err: errors.New("什么都没有说明")})
				return e, &Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}
			},
		},
	}
	for _, tc := range cases {
		engine, goal := tc.build()
		report, err := engine.Run(goal, &adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
		if err == nil {
			t.Fatalf("%s：什么都没测成时**不许**产出报告（实际拿到 %+v）", tc.name, report)
		}
		if report != nil {
			t.Fatalf("%s：中止时报告必须为 nil（否则上游会把它当成功），实际非 nil", tc.name)
		}
		// ★ 文案必须自带归因摘要：中止时 AttachSkips 走不到、报告不落库，
		// 用户最终看到的就是这一句 error。不写摘要等于 N45 的归因体系在这个界面上消失。
		if !strings.Contains(err.Error(), "未产出任何测量结果，不生成报告") {
			t.Fatalf("%s：文案必须说清「什么都没测成」，实际 %q", tc.name, err.Error())
		}
		// ★ 唯一必须守的旧约束：**中止文案不得声称是依赖问题**。
		// 当年正是为了这句话的正确性才选了机制判据（见 engine.go 的注释）。
		if strings.Contains(err.Error(), "依赖") {
			t.Fatalf("%s：中止文案不得出现「依赖」字样（那是另一个码的语义），实际 %q", tc.name, err.Error())
		}
		for _, want := range tc.wantIn {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%s：文案必须带 %q（否则用户不知道去改候选还是改声明），实际 %q", tc.name, want, err.Error())
			}
		}
		// ★ 不许出现「见下」：中止时没有报告，那是个悬空指针（AGENTS.md 第 4 条）。
		if strings.Contains(err.Error(), "见下") {
			t.Fatalf("%s：中止时不许留下「见下」这种指向不存在报告的指针，实际 %q", tc.name, err.Error())
		}
		t.Logf("%s ⇒ %v", tc.name, err)
	}
}

// TestNothingMeasuredMessageCarriesCauseBreakdownAndFirstReason 钉住文案的三段信息。
//
// 三段缺一，用户就得去翻事件流：分类计数（有几类问题）、处置短语（谁该修）、
// 第一条原文（具体是什么）。
func TestNothingMeasuredMessageCarriesCauseBreakdownAndFirstReason(t *testing.T) {
	ad := &codedApplyFailAdapter{fakeAdapter: &fakeAdapter{},
		cause:  adapter.SkipCauseParamKeyNotFound,
		reason: `参数 typo_key 不在全量参数表里`}
	engine := NewEngine(ad, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"fail": true, "workers": 4}}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45c-msg"})

	_, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
	if err == nil {
		t.Fatal("应中止")
	}
	msg := err.Error()
	for _, want := range []string{
		"全部 1 个候选未产出任何测量结果，不生成报告",
		"PARAM_KEY_NOT_FOUND×1",
		// 第三段由码自身的判据生成（BlamesCandidate=true），不写关键词表
		"这些是候选/声明问题（重试无效）：请按原因修候选或 Adapter 声明，再重跑",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("文案缺少 %q：\n%s", want, msg)
		}
	}
}

// TestPartialSkipsStillProduceReport 是对照组：**部分**跳过 ⇒ 照常出报告。
//
// 没有这条，把判据写成 `SkipsTotal > 0` 也能让主用例通过 —— 而那会误伤
// 「3 个候选里 1 个环境失败、2 个测成」这种完全正常的场景。
func TestPartialSkipsStillProduceReport(t *testing.T) {
	engine := NewEngine(&fakeAdapter{}, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}, {"workers": 8}}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45c-partial"})
	engine.SetBenchRunner(&failingNBenchRunner{n: 1, err: errors.New("第一个候选的测量炸了")})

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("部分跳过不应中止（判据是「有没有测到东西」，不是「跳过了多少」）：%v", err)
	}
	if len(report.Candidates) != 1 || report.SkipsTotal != 1 {
		t.Fatalf("应 1 个有结论 + 1 个跳过，实际 %d + %d", len(report.Candidates), report.SkipsTotal)
	}
}

// TestDependencyAbortIsCheckedBeforeNothingMeasured 钉住两格的**先后**（顺序即语义）。
//
// 依赖门禁全阻断有更具体的语义（可重试）与文案；若「什么都没测成」那格先命中，
// 用户会失去「重试可能有用」这条唯一可执行的信息 —— 而那正是 §4.3.1 当初加那一格的目的。
//
// 为什么用源码顺序断言而不是行为断言：造一个「全阻断」的现场需要完整的依赖快照
// （`dependency_gate_test.go` 已用真适配器覆盖了行为）；这里要守的是**派发顺序**这一条，
// 而顺序在源码里是可见的。行为断言若也要覆盖，就得再写一套依赖夹具，收益不抵成本。
func TestDependencyAbortIsCheckedBeforeNothingMeasured(t *testing.T) {
	src, err := os.ReadFile("engine.go")
	if err != nil {
		t.Fatalf("读取 engine.go 失败: %v", err)
	}
	depIdx := strings.Index(string(src), "depBlocked == depGated")
	emptyIdx := strings.Index(string(src), "if len(evals) == 0 {")
	if depIdx < 0 || emptyIdx < 0 {
		t.Fatalf("两格的判据没有同时出现在 engine.go（dep=%d empty=%d）", depIdx, emptyIdx)
	}
	if depIdx > emptyIdx {
		t.Fatal("依赖门禁那格必须在「什么都没测成」之前 —— 否则用户看不到「可重试」这条唯一可执行的信息")
	}
}

// TestAllInvalidCandidatesStillProduceReport 是判据能成立的**边界**（T03 第 3 条）。
//
// # 「测成了但都算错」≠「一个都没测成」
//
// 正确性失败的候选**照常进 evals**（判 INVALID，`engine.go` 的注释已写明「这是候选自身的
// 正确性问题，按 INVALID 计入报告而不是丢弃」）。所以：
//
//	evals > 0 ⇒ 不进 N45-c 的中止判据 ⇒ 报告照出
//
// 这条边界必须单独钉住：把两者混淆，会把**一条真结论**（这批候选算错了）变成**一次失败**
// （什么都没测成），而用户的下一步动作完全不同 —— 前者要改代码，后者要查环境。
func TestAllInvalidCandidatesStillProduceReport(t *testing.T) {
	// 用 benchRunner 而不是让适配器失败：适配器的 ValidateCorrectness 也会作用在**基线**上，
	// 那样 Run 会在基线阶段就失败（那是另一条规则），验不到本边界。
	engine := NewEngine(&fakeAdapter{}, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}, {"workers": 8}}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45c-all-invalid"})
	engine.SetBenchRunner(correctnessFailRunner{})

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("全部 INVALID 是**有效信息**，不得中止（N45-c 判据的边界）：%v", err)
	}
	if report == nil || len(report.Candidates) != 2 {
		t.Fatalf("两个候选都应进报告（判 INVALID），实际 %+v", report)
	}
	for i, c := range report.Candidates {
		if c.Evaluation.Classification != ClassInvalid {
			t.Fatalf("第 %d 个候选应判 INVALID，实际 %s", i, c.Evaluation.Classification)
		}
	}
	if report.SkipsTotal != 0 {
		t.Fatalf("INVALID 不是「跳过」（它测了），跳过记录应为 0，实际 %d", report.SkipsTotal)
	}
}

// correctnessFailRunner 让每个候选都「测成了、但正确性失败」（INVALID）。
//
// 为什么用 benchRunner 而不是让适配器的 ValidateCorrectness 失败：后者连**基线**一起失败，
// Run 会在基线阶段就中止（另一条规则），验不到本用例要守的边界。
type correctnessFailRunner struct{}

func (correctnessFailRunner) Run(*adapter.Context, benchmark.RunSpec) (*benchmark.BenchmarkResult, error) {
	return &benchmark.BenchmarkResult{
		Status: benchmark.StatusCorrectnessFailed,
		Metrics: map[string]*benchmark.MetricStats{
			"cpu_seconds": {Values: []float64{100}, Mean: 100, Median: 100},
		},
	}, nil
}

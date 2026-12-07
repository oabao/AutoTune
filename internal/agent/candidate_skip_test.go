package agent

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
)

// 本文件是「候选应用失败 / 回滚失败」两条路径的行为验收（审计 R1 / R2）。
//
// 这两条都属于「指标有数、结论有、报错在最后或根本没有」的类型，所以用例不看实现细节，
// 只看两件用户能感知的事：**事件里说清楚了没有**、**脏数据有没有被继续生产**。

// ---- 假适配器：可配置「前 N 次应用失败」与「回滚是否失败」 ----

type flakyAdapter struct {
	adapter.Adapter

	failApplyTimes int  // 前 N 次 ApplyConfiguration 返回失败
	failRollback   bool // RollbackConfig 返回失败
	applyCalls     int
	rollbackCalls  int
	failReason     string
}

// Describe 返回一个「没有声明任何指标」的 Manifest。
//
// 必须显式实现：Describe 属于 Adapter 接口，靠嵌入 nil 接口「继承」会在任何调用处
// panic（nil pointer dereference），而 Runner.Run 入口要读 Manifest 的指标声明（DEC-014）。
// 返回空 Manifest = 没有指标阈值声明 = 全部回落平台缺省，不影响本文件的被测行为。
func (a *flakyAdapter) Describe() *adapter.Manifest { return &adapter.Manifest{} }

// ObserveDependencies 声明「观测过、确认没有外部依赖」（P1-3 T03）。
//
// 为什么这个 fixture 必须实现它：`adapter.Adapter` 接口不含依赖观测，
// 不实现就会被门禁判 UNOBSERVED（「没核对过依赖现状」）并给每个候选挂
// DEPENDENCY_UNOBSERVED —— 于是本文件的断言会看到两条限定，
// 而它要测的只是「回滚未核验」这一条。
//
// 语义上也必须如此：这是一个假适配器（纯计算，没有外部依赖），
// 与 8 个内置 demo 同形。真实的 php/csharp/pulsar/starrocks 都实现了
// DependencyObserver —— 不实现反而不像它们。
func (a *flakyAdapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return adapter.NoExternalDependencyFacts()
}

func (a *flakyAdapter) Discover(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"language": "fake"}}, nil
}

func (a *flakyAdapter) Inspect(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{}}, nil
}

func (a *flakyAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Parameters: []adapter.ParameterSchema{
			{Name: "workers", Type: "integer", Default: 4, Minimum: 1, Maximum: 8,
				Description: "worker 数", Scope: "env", Mutability: "dynamic", Risk: "low"},
		},
	}, nil
}

func (a *flakyAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	a.applyCalls++
	if a.applyCalls <= a.failApplyTimes {
		reason := a.failReason
		if reason == "" {
			reason = "参数 workers=2 不被该程序接受"
		}
		return adapter.NewFailedResult(reason), nil
	}
	adapter.ApplyConfig(ctx, cfg)
	return adapter.NewSuccessResult(), nil
}

func (a *flakyAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (a *flakyAdapter) Benchmark(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"latency_ms": {Value: 10, Unit: "ms"}},
	}, nil
}

// RollbackConfig 让本适配器实现 adapter.ConfigRollbacker（否则回滚是 no-op，测不到 R2）。
func (a *flakyAdapter) RollbackConfig(*adapter.Context) (*adapter.Result, error) {
	a.rollbackCalls++
	if a.failRollback {
		return adapter.NewFailedResult("恢复工程文件失败: permission denied"), nil
	}
	return adapter.NewSuccessResult(), nil
}

// multiShapeLLM 是和五段式提示对接的模型桩：按 system prompt 里的角色名返回对应 JSON。
func multiShapeLLM(t *testing.T, workers int) llm.Resolver {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		sys := ""
		for _, m := range req.Messages {
			if m.Role == "system" {
				sys = m.Content
			}
		}
		var content string
		switch {
		case strings.Contains(sys, "Analyst Agent"):
			content = `{"findings":[{"finding_id":"f1","type":"latency_high","metric":"latency_ms","observation":"o","evidence":"e","confidence":0.8}]}`
		case strings.Contains(sys, "Hypothesis Agent"):
			content = `{"hypotheses":[{"hypothesis":"h","reasoning":"r","confidence":"high","expected":"e","risk":"r","verification":"v"}]}`
		default:
			cfg, _ := json.Marshal(map[string]interface{}{
				"candidates": []map[string]interface{}{{
					"config":          map[string]interface{}{"workers": workers},
					"rationale":       "r",
					"expected_impact": "e",
					"risk":            "r",
					"verification":    "v",
				}},
			})
			content = string(cfg)
		}
		resp, _ := json.Marshal(map[string]interface{}{
			"choices": []map[string]interface{}{{"message": map[string]string{"role": "assistant", "content": content}}},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	}))
	t.Cleanup(srv.Close)
	return llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: srv.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})
}

// runWithAdapter 用给定适配器跑一次 agent.Run（2 轮 × 1 个候选），返回报告、错误与事件。
func runWithAdapter(t *testing.T, ad adapter.Adapter) (*optimizer.Report, error, *[]string) {
	t.Helper()
	return runWithLLMAdapter(t, multiShapeLLM(t, 2), ad, 2)
}

// runWithLLMAdapter 是 runWithAdapter 的可换桩版本。
//
// 为什么需要它：`multiShapeLLM` 每次返回**同一个** config，而 agent 对测量失败的候选
// **不做 Untest** ⇒ 只会有 1 个候选 ⇒ 全部跳过 ⇒ N45-c 中止。凡是要验「跳过记录落在
// 报告里」的用例，都必须有一个真的测成的候选，也就必须能换掉那个桩。
func runWithLLMAdapter(t *testing.T, res llm.Resolver, ad adapter.Adapter, maxExperiments int) (*optimizer.Report, error, *[]string) {
	t.Helper()
	r := New(res, ad, benchmark.NewEngineWithRounds(2), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-skip"})
	r.SetTaskID("task-skip")
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Message) })

	actx := &adapter.Context{ProgramID: "fake", TaskID: "task-skip", WorkDir: t.TempDir()}
	report, err := r.Run(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: maxExperiments}, actx)
	return report, err, &events
}

// ---- R1：应用失败必须 emit，且必须能被后续轮次重试 ----

// TestCandidateApplyFailureIsReportedAndRetryable 是 R1 的核心验收。
//
// 两个缺陷一起验：
//  1. 事件流里必须出现「候选配置应用失败」，且**文案与规则引擎共用同一份**；
//  2. 失败的那次不能占用「已测」标记 —— 下一轮同一配置必须被重新尝试并测出结果。
func TestCandidateApplyFailureIsReportedAndRetryable(t *testing.T) {
	ad := &flakyAdapter{failApplyTimes: 1, failReason: "参数 workers=2 不被该程序接受"}
	report, err, events := runWithAdapter(t, ad)
	if err != nil {
		t.Fatalf("Run 不应整体失败（单个候选应用失败是可跳过的）：%v", err)
	}

	// 1. 事件必须存在，且与共享文案逐字一致。
	//
	// 这个假适配器用 NewFailedResult（不带码）表达失败，所以原因码是「未归因」——
	// 与真实适配器的「无码 ⇒ 未知」完全一致（N45-G5：不因为听起来像环境就归环境）。
	want := optimizer.CandidateApplyFailed(adapter.SkipCauseUnclassified, ad.failReason)
	// 逐字相等而不是 contains：两处执行体的文案必须完全一致，差一个字也算漂移。
	if !hasExactEvent(*events, want) {
		t.Fatalf("缺少应用失败事件（期望文案 %q），实际事件：\n%s", want, strings.Join(*events, "\n"))
	}
	// 1b. 码与原文必须**同时**出现在文案里（N45）。
	//
	// 这里刻意用**字面量**断言而不是拿共享函数的输出对比：上一条断言用的是
	// `want := optimizer.CandidateApplyFailed(...)`，那对「文案里有没有原文」是自证的
	// —— 函数一旦把 reason 丢掉，want 与事件会一起变，断言照样绿。
	// 原文是排障第一手信（bad address / EACCES / 参数名），丢了就只剩一个码。
	if !containsEvent(*events, ad.failReason) {
		t.Fatalf("事件里必须保留失败原文 %q，实际事件：\n%s", ad.failReason, strings.Join(*events, "\n"))
	}
	if !containsEvent(*events, "原因码") {
		t.Fatalf("事件里必须带原因码，实际事件：\n%s", strings.Join(*events, "\n"))
	}
	// 1c. 跳过必须进报告（N45）：这一轮第一次 apply 失败 ⇒ 1 条跳过记录，
	// 第二次成功 ⇒ 1 个候选。两者之和说明预算去向。
	if report != nil && report.SkipsTotal != 1 {
		t.Fatalf("应记录 1 条跳过（第一次 apply 失败），实际 %d", report.SkipsTotal)
	}
	if report != nil && len(report.Skips) == 1 {
		if report.Skips[0].Stage != optimizer.SkipStageApply {
			t.Fatalf("apply 失败的阶段应为 APPLY，实际 %q", report.Skips[0].Stage)
		}
		if report.Skips[0].CandidateID == "" {
			t.Fatal("跳过记录必须带候选 ID（cm.Add 已前移到 apply 之前）")
		}
	}

	// 2. 必须真的重试：第一次失败 + 第二次成功 = 2 次应用。
	if ad.applyCalls != 2 {
		t.Fatalf("失败后应被重试一次（共 2 次应用），实际 %d 次 —— tested 标记没有被撤销", ad.applyCalls)
	}
	// 3. 最终报告里必须有这个候选（它第二次跑成了）。
	if report == nil || len(report.Candidates) != 1 {
		n := 0
		if report != nil {
			n = len(report.Candidates)
		}
		t.Fatalf("重试成功的候选应进入报告，实际 %d 个\n事件：\n%s", n, strings.Join(*events, "\n"))
	}
}

// ---- R2：回滚失败必须中止，不得继续生产脏数据 ----

// TestRollbackFailureAbortsRun 验证「回滚失败 → 立即中止」。
func TestRollbackFailureAbortsRun(t *testing.T) {
	ad := &flakyAdapter{failRollback: true}
	report, err, events := runWithAdapter(t, ad)

	if err == nil {
		t.Fatalf("回滚失败必须中止 Run（否则后续候选都在脏工程上测），实际成功返回")
	}
	if !strings.Contains(err.Error(), "已中止优化") {
		t.Fatalf("错误信息应说明已中止，实际：%v", err)
	}
	if report != nil {
		t.Fatalf("中止时不应返回报告（部分报告会被当成正常结果），实际 %d 个候选", len(report.Candidates))
	}
	// 事件里必须能看到「为什么停」。
	if !containsEvent(*events, "回滚失败") {
		t.Fatalf("缺少回滚失败事件，实际事件：\n%s", strings.Join(*events, "\n"))
	}
	// 中止意味着不再测后续候选：只应有一次应用（第一个候选）。
	if ad.applyCalls != 1 {
		t.Fatalf("回滚失败后应停止测试后续候选，实际应用了 %d 次", ad.applyCalls)
	}
}

// TestRollbackFailureDuringApplyFailureAlsoAborts 覆盖「应用失败 + 回滚也失败」的组合：
// 这条路径同样不能再往下跑。
func TestRollbackFailureDuringApplyFailureAlsoAborts(t *testing.T) {
	ad := &flakyAdapter{failApplyTimes: 99, failRollback: true}
	_, err, events := runWithAdapter(t, ad)
	if err == nil || !strings.Contains(err.Error(), "已中止优化") {
		t.Fatalf("应用失败后回滚也失败时必须中止，实际 err=%v", err)
	}
	if !containsEvent(*events, "回滚失败") {
		t.Fatalf("缺少回滚失败事件，实际：\n%s", strings.Join(*events, "\n"))
	}
}

// hasExactEvent 判断事件流里是否有与 want **逐字相同**的记录。
func hasExactEvent(events []string, want string) bool {
	for _, e := range events {
		if e == want {
			return true
		}
	}
	return false
}

// containsEvent 判断事件流里是否有包含 want 的记录。
func containsEvent(events []string, want string) bool {
	for _, e := range events {
		if strings.Contains(e, want) {
			return true
		}
	}
	return false
}

// TestCandidateApplyFailedMessageIsShared 是「防漂移」的静态守卫。
//
// 审计发现的正是这种漂移：engine 有这条事件、agent 没有。抽出共享文案后，
// 只要有人在 agent 侧内联一个手写字符串（比如改措辞忘了同步），这条就红。
func TestCandidateApplyFailedMessageIsShared(t *testing.T) {
	for _, file := range []string{"agent.go", "../optimizer/engine.go"} {
		src := readSourceFile(t, file)
		if !strings.Contains(src, "CandidateApplyFailed(") {
			t.Errorf("%s 没有使用共享的 CandidateApplyFailed 文案（两处执行体措辞会漂移）", file)
		}
	}
}

// readSourceFile 读取本包/相邻包的源文件（测试 cwd 即包目录）。
func readSourceFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(rel)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", rel, err)
	}
	return string(data)
}

// TestRunKeepsRollbackSemanticsAtTaskEnd 验证任务收尾处「回滚失败不判任务失败」的原语义没被破坏。
//
// 收尾 defer 忽略返回值：即使回滚失败，只要优化本身跑完了，Run 仍返回成功。
// （与候选循环里的「立即中止」是两种刻意不同的语义。）
func TestRunKeepsRollbackSemanticsAtTaskEnd(t *testing.T) {
	// 让回滚只在**最后一次**（任务收尾）失败：第 1 次（候选后）成功。
	ad := &tailFailRollbackAdapter{flakyAdapter: &flakyAdapter{}, failAtCall: 2}
	report, err, _ := runWithAdapter(t, ad)
	if err != nil {
		t.Fatalf("任务收尾回滚失败不得让 Run 失败（原语义），实际：%v", err)
	}
	if report == nil || len(report.Candidates) != 1 {
		t.Fatalf("应正常产出报告，实际 %+v", report)
	}
	if ad.rollbackCalls < 2 {
		t.Fatalf("前置条件不成立：应至少发生 2 次回滚（候选后 + 收尾），实际 %d", ad.rollbackCalls)
	}
}

// tailFailRollbackAdapter 只在第 failAtCall 次回滚时失败（模拟「收尾那次失败」）。
type tailFailRollbackAdapter struct {
	*flakyAdapter
	failAtCall int
}

func (a *tailFailRollbackAdapter) RollbackConfig(ctx *adapter.Context) (*adapter.Result, error) {
	a.rollbackCalls++
	if a.rollbackCalls == a.failAtCall {
		return adapter.NewFailedResult("恢复工程文件失败: permission denied"), nil
	}
	return adapter.NewSuccessResult(), nil
}

// measureFailAdapter 让**候选**的测量失败（基线照常成功）。
//
// 区分手段是「有没有经过 ApplyConfiguration」：基线不走 apply（它直接用 ctx.Configuration
// 起测），候选一定走。这个区分是必须的 —— 基线失败会让 Run 直接中止，测不到跳过路径。
type measureFailAdapter struct {
	*flakyAdapter
	candidateApplied bool
	// benchCalls 只让**第一次**候选测量失败。
	//
	// 为什么必须收窄（N45-c）：全部候选都测量失败 ⇒ 什么都没测成 ⇒ Run 会中止、
	// 不产报告，而本用例要验的是「跳过记录的 Stage 落点」。留一个测成的候选，
	// 顺便证明「部分测量失败不会被中止」。
	benchCalls int
}

func (a *measureFailAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	res, err := a.flakyAdapter.ApplyConfiguration(ctx, cfg)
	if err == nil && res != nil && res.Status == adapter.StatusSuccess {
		a.candidateApplied = true
	}
	return res, err
}

func (a *measureFailAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	if a.candidateApplied {
		a.benchCalls++
		if a.benchCalls == 1 {
			// 无结构化码 ⇒ 归「未归因」（N45-G1：不因为听起来像环境就归环境）。
			return nil, errors.New("采样失败：压测客户端不可达")
		}
	}
	return a.flakyAdapter.Benchmark(ctx)
}

// shiftingShapeLLM 每次被问都返回**不同**的 workers 值。
//
// 为什么不能复用 multiShapeLLM：那个桩每次都返回同一个 config，而 agent 对
// **测量失败**的候选**不做 Untest**（只有 apply 失败 / 注入差集 / 门禁才 Untest），
// 所以同一个 config 不会被重试 ⇒ 只会有一个候选 ⇒ 全部跳过 ⇒ N45-c 中止，报告不出现。
// 本用例需要「一个跳过 + 一个测成」，因此必须让第二轮拿到不同的 config。
func shiftingShapeLLM(t *testing.T) llm.Resolver {
	t.Helper()
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		sys := ""
		for _, m := range req.Messages {
			if m.Role == "system" {
				sys = m.Content
			}
		}
		var content string
		switch {
		case strings.Contains(sys, "Analyst Agent"):
			content = `{"findings":[{"finding_id":"f1","type":"latency_high","metric":"latency_ms","observation":"o","evidence":"e","confidence":0.8}]}`
		case strings.Contains(sys, "Hypothesis Agent"):
			content = `{"hypotheses":[{"hypothesis":"h","reasoning":"r","confidence":"high","expected":"e","risk":"r","verification":"v"}]}`
		default:
			workers := 2 + int(n.Add(1))*2 // 2、4、6…
			cfg, _ := json.Marshal(map[string]interface{}{
				"candidates": []map[string]interface{}{{
					"config":          map[string]interface{}{"workers": workers},
					"rationale":       "r",
					"expected_impact": "e",
					"risk":            "r",
					"verification":    "v",
				}},
			})
			content = string(cfg)
		}
		resp, _ := json.Marshal(map[string]interface{}{
			"choices": []map[string]interface{}{{"message": map[string]string{"role": "assistant", "content": content}}},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	}))
	t.Cleanup(srv.Close)
	return llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: srv.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})
}

// TestMeasureFailureIsRecordedAsMeasureStageSkip 断言测量阶段的跳过被如实记账。
//
// 与 apply 失败分开守的理由：两者的 Stage 不同（APPLY vs MEASURE），而 Stage 是
// 「配置有没有生效」的唯一可见信号 —— 写死成 APPLY 会让用户以为配置没生效，
// 而实际上配置已经生效、测量已经开始（那意味着环境被动过，排障方向完全不同）。
func TestMeasureFailureIsRecordedAsMeasureStageSkip(t *testing.T) {
	ad := &measureFailAdapter{flakyAdapter: &flakyAdapter{}}
	// 换用「每次给不同 config」的桩：第一个候选测量失败被跳过，第二个测成 ⇒ 报告成形
	// （N45-c 之后「全部跳过」会中止，而本用例要验的是跳过记录的落点）。
	// 预算给 3：测量跳过会 `endAttempt(attemptID,false)` **消耗**预算（测量确实发生过），
	// 所以「1 个跳过 + 1 个测成」需要 2 次预算，而基线/轮次可能再占一次 —— 给足即可。
	report, err, events := runWithLLMAdapter(t, shiftingShapeLLM(t), ad, 3)
	if err != nil {
		t.Fatalf("单个候选测量失败是可跳过的，Run 不应整体失败：%v", err)
	}
	if report == nil || report.SkipsTotal != 1 {
		n := 0
		if report != nil {
			n = report.SkipsTotal
		}
		t.Fatalf("应记录 1 条跳过，实际 %d\n事件：\n%s", n, strings.Join(*events, "\n"))
	}
	s := report.Skips[0]
	if s.Stage != optimizer.SkipStageMeasure {
		t.Fatalf("测量失败的阶段必须是 MEASURE，实际 %q（写成 APPLY 会误导排障方向）", s.Stage)
	}
	if s.CandidateID == "" {
		t.Fatal("跳过记录必须带候选 ID")
	}
	if len(s.Config) == 0 {
		t.Fatal("跳过记录必须带下那组参数")
	}
	if s.Cause != adapter.SkipCauseUnclassified {
		t.Fatalf("无码的测量失败必须记未知，实际 %q", s.Cause)
	}
	// 事件里必须同时有码与原文。
	if !containsEvent(*events, "未计入打分") || !containsEvent(*events, "原因码") {
		t.Fatalf("测量跳过事件必须带原因码：\n%s", strings.Join(*events, "\n"))
	}
}

package agentwiring

// 本文件覆盖 P1-3 T03 在 **LLM 执行体（Runner）**上的源码候选门禁。
//
// # 为什么源码候选要单独测
//
// 参数候选与源码候选在代码里是两条路径（候选循环 / RunSourceOptimization）。
// 只给参数候选接门禁，会在同一份报告里出现「参数候选被剥夺资格、源码候选不被剥夺」
// —— 两者用的是**同一环境的同一份依赖事实**，读者无法判断该信哪一个。
// 这类不对称在数据上看不出来，只能靠测试守。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/jsadapter"
	"rsi-platform/internal/agent"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
	"rsi-platform/tests/admissioninput"
)

// missingDepAdapter 包装 js-adapter：声明一条必然缺失的依赖（其它照常转发）。
//
// ★ 内嵌**具体类型** *jsadapter.Adapter 而不是 adapter.Adapter 接口：
// 内嵌接口会把所有可选能力（SourceOptimizationAdapter 等）一起收窄掉，
// 于是 RunSourceOptimization 直接返回「adapter 不支持源码优化」——
// 测试就测不到门禁了。内嵌具体类型会把方法集完整提升，只覆盖我们要改的两个方法。
// （同一坑在本项目已出现三次：回滚 fixture、replay 夹具、这里。）
type missingDepAdapter struct {
	*jsadapter.Adapter
}

// Describe 在真实 manifest 上追加一条缺失的依赖声明。
//
// 拷贝而不是原地改：adapter 的 manifest 是共享指针，改它会影响同一进程里的
// 其他使用者（这条纪律与 SnapshotDependencies 不别名 Expected 是同一条）。
func (a *missingDepAdapter) Describe() *adapter.Manifest {
	base := a.Adapter.Describe()
	copied := adapter.Manifest{}
	if base != nil {
		copied = *base
	}
	copied.Dependencies = []string{"dep-missing"}
	return &copied
}

// ObserveDependencies 声明「观测过、确认没有外部依赖」⇒ 声明的 dep-missing 变成「缺失」。
func (a *missingDepAdapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return adapter.NoExternalDependencyFacts()
}

// TestSourceCandidateBlockedWhenDeclaredDependencyMissing 验证源码候选同样过门禁。
//
// 期望：RunSourceOptimization 返回错误（调用方转成「源码优化跳过: …」事件），
// 且文案说清「未被测量 + 可重试」。
func TestSourceCandidateBlockedWhenDeclaredDependencyMissing(t *testing.T) {
	requireNodeBinary(t)
	repo := realJSDemoRepo(t)

	// 用真实的 patch stub：门禁在**补丁生成之后、测量之前**，
	// 所以补丁生成必须先成功，否则测到的是「没拿到补丁」而不是门禁。
	stub := patchStubWith(t, "sumChunkSync", sumChunkPatch)
	t.Cleanup(stub.Close)
	resolver := llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: stub.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})

	ad := &missingDepAdapter{Adapter: jsadapter.New()}
	r := agent.New(resolver, ad, benchmark.NewEngineWithRounds(2), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-src-dep", ProgramID: "js-demo-copy"}, admissioninput.SourceContract())
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Message) })

	actx := jsDemoContext(repo)
	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate
	err := r.RunSourceOptimization(context.Background(),
		&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 1},
		map[string]float64{"latency_ms": 20}, nil,
		adapter.CloneConfiguration(actx.Configuration), actx, cm, &evals, benchmark.EvalModeOnce)

	if err == nil {
		t.Fatalf("声明了缺失依赖 ⇒ 源码候选必须被跳过\n事件:\n%s", strings.Join(events, "\n"))
	}
	if len(evals) != 0 {
		t.Fatalf("被阻断的源码候选不该进入报告（它没被测量），实际 %d 个", len(evals))
	}
	for _, want := range []string{"未测量该候选", "可重试"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("错误文案缺少 %q: %v", want, err)
		}
	}
	// 门禁结论必须进事件流（用户要能看到「为什么这条路径被跳过」）。
	joined := strings.Join(events, "\n")
	if !strings.Contains(joined, "依赖现状（源码候选）") {
		t.Fatalf("事件里缺少源码候选的依赖现状说明:\n%s", joined)
	}
}

// blockOnSecondObservation 包装真实适配器：基线期不声明依赖，之后声明一条缺失的依赖。
//
// 用「第几次观测」做开关：基线门禁与候选门禁是同一个函数，唯一稳定区分点是调用次序。
// 内嵌具体类型（flakyAdapter 已实现全部所需方法）以保留完整方法集。
type blockOnSecondObservation struct {
	*flakyAdapter
	observations int
}

// ObserveDependencyStatus **只在第 2 次观测**（第一个候选的门禁）打开声明。
//
// 只开一次：「此后一直开」会把整轮候选都阻断，那是 §4.3.1 的「全阻断中止」用例。
func (a *blockOnSecondObservation) ObserveDependencyStatus() adapter.DependencyObservation {
	a.observations++
	return adapter.PureComputeObservation("测试夹具：无外部依赖事实")
}

// Describe 只在第 2 次观测（= 第一个候选）时声明一条必然缺失的依赖。
func (a *blockOnSecondObservation) Describe() *adapter.Manifest {
	m := &adapter.Manifest{}
	if a.observations == 2 {
		m.Dependencies = []string{"dep-missing"}
	}
	return m
}

// TestParameterCandidateGateSkipsBeforeMeasuring 验证参数候选门禁在**测量前**生效。
//
// 与源码候选那条互补：漏了参数候选这一处，最常见的表现是
// 「环境坏了但引擎照常烧构建+压测」，报告里的数字还是「看起来正常」。
//
// 场景是**部分阻断**：一轮 2 个候选，只有第 1 个被阻断 ⇒ 不触发 §4.3.1 的
// 「全阻断中止」；能看到回滚与跳过事件，且第 2 个候选照常进报告。
func TestParameterCandidateGateSkipsBeforeMeasuring(t *testing.T) {
	ad := &blockOnSecondObservation{flakyAdapter: &flakyAdapter{}}

	report, err, events := runAgentProbing(t, ad, 1, 2)
	if err != nil {
		t.Fatalf("依赖不可用属环境问题（可重试），不该让 Run 失败: %v", err)
	}
	if ad.observations < 2 {
		t.Fatalf("候选门禁没有执行（只观测了 %d 次）", ad.observations)
	}
	// 本轮 2 个候选里只有第 1 个被阻断 ⇒ 报告里应有且仅有第 2 个（被真测量过）。
	if report == nil || len(report.Candidates) != 1 {
		t.Fatalf("应只有 1 个候选进入报告（第 1 个被阻断、未测量），实际 %v", report)
	}
	joined := strings.Join(*events, "\n")
	if !strings.Contains(joined, "未测量该候选") {
		t.Fatalf("事件必须说清「未被测量」:\n%s", joined)
	}
	if ad.rollbackCalls == 0 {
		t.Fatal("跳过候选前必须回滚（否则下一个候选跑在脏配置上）")
	}
}

// twoCandidateLLM 每次产出**2 个**候选（worker 1 / worker 3），其余与 multiShapeLLM 同形。
//
// 为什么需要它：`multiShapeLLM` 每轮只给 1 个候选，而「部分阻断」需要一个轮次里
// 有 ≥2 个候选才构造得出来（1 个被阻断、另 1 个照常测量）。
func twoCandidateLLM(t *testing.T) llm.Resolver {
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
			out, _ := json.Marshal(map[string]interface{}{
				"candidates": []map[string]interface{}{
					{"config": map[string]interface{}{"workers": 1}, "rationale": "r", "expected_impact": "e", "risk": "r", "verification": "v"},
					{"config": map[string]interface{}{"workers": 3}, "rationale": "r", "expected_impact": "e", "risk": "r", "verification": "v"},
				},
			})
			content = string(out)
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

// runAgentProbing 用 2 候选/轮的 LLM 跑一次 agent.Run（rounds 轮、预算 maxExp）。
func runAgentProbing(t *testing.T, ad adapter.Adapter, rounds, maxExp int) (*optimizer.Report, error, *[]string) {
	t.Helper()
	r := agent.New(twoCandidateLLM(t), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-dep-probe"})
	r.SetTaskID("task-dep-probe")
	r.SetRounds(rounds)
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Message) })

	actx := &adapter.Context{ProgramID: "fake", TaskID: "task-dep-probe", WorkDir: t.TempDir()}
	report, err := r.Run(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: maxExp}, actx)
	return report, err, &events
}

// blockAllAfterBaselineAgent 基线期不声明，之后一直声明一条缺失依赖（= 全阻断）。
type blockAllAfterBaselineAgent struct {
	*flakyAdapter
	observations int
}

// ObserveDependencyStatus 记录观测次数并把「已声明且缺失」这条路留空事实。
func (a *blockAllAfterBaselineAgent) ObserveDependencyStatus() adapter.DependencyObservation {
	a.observations++
	return adapter.PureComputeObservation("测试夹具：无外部依赖事实")
}

// Describe 基线期（第 1 次观测）不声明，之后一直声明 dep-missing。
func (a *blockAllAfterBaselineAgent) Describe() *adapter.Manifest {
	m := &adapter.Manifest{}
	if a.observations > 1 {
		m.Dependencies = []string{"dep-missing"}
	}
	return m
}

// TestAllCandidatesBlockedInRoundAborts 钉住 §4.3.1 在 LLM 路径上的落地。
//
// 一轮的非空候选集合被**全部**阻断 ⇒ 立即中止，不等后续轮次：
// 后续轮次要烧 LLM 调用，而环境不会在同一秒自己好。
//
// 不中止的后果与规则引擎相同：产出「成功状的空报告」。
func TestAllCandidatesBlockedInRoundAborts(t *testing.T) {
	ad := &blockAllAfterBaselineAgent{flakyAdapter: &flakyAdapter{}}

	report, err, events := runAgentProbing(t, ad, 3, 2)
	if err == nil {
		t.Fatalf("一轮候选全被依赖门禁阻断必须中止（否则产出「成功状的空报告」）\n报告=%+v\n事件:\n%s",
			report, strings.Join(*events, "\n"))
	}
	if report != nil {
		t.Fatalf("中止时不该返回报告，实际 %+v", report)
	}
	for _, want := range []string{"可重试", "全部", "未产出任何测量结果"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("错误文案缺少 %q: %v", want, err)
		}
	}
	if ad.rollbackCalls == 0 {
		t.Fatal("跳过候选前必须回滚（即使马上要中止：脏配置会留在工程里）")
	}
}

// hasQualificationCode 判断候选是否带某个资格码。
func hasQualificationCode(ev *optimizer.EvaluatedCandidate, code string) bool {
	for _, q := range ev.Qualifications {
		if q.Code == code {
			return true
		}
	}
	return false
}

// declaredButUnobservable 声明一条依赖，但**观测不了**（Observed=false）。
//
// 这正是架构师 §4.1.2 边界 2 的 agent 侧形态：能力缺失，不是环境故障。
type declaredButUnobservable struct {
	*flakyAdapter
}

// Describe 声明 dep-a。
func (a *declaredButUnobservable) Describe() *adapter.Manifest {
	return &adapter.Manifest{Dependencies: []string{"dep-a"}}
}

// ObserveDependencyStatus 自报「没法观测」。
//
// 用增强接口（优先级高于 ObserveDependencies）覆盖掉 flakyAdapter 的零事实实现，
// 否则「声明 + 零事实」会被读成「依赖确实缺失」⇒ BLOCKED（假环境故障）。
func (a *declaredButUnobservable) ObserveDependencyStatus() adapter.DependencyObservation {
	return adapter.DependencyObservation{Observed: false, Reason: "测试夹具：不支持依赖观测"}
}

// TestUnobservedQualificationReachesAgentReport 是 agent 侧的**行为**断言。
//
// 补的是双路径结构守卫证明不了的那一半：资格真的挂到候选上、真的影响前沿。
//
// 三件事同时成立才算对：
//
//	① UNOBSERVED 默认**不阻断** ⇒ Run 成功、候选与指标都在（保留事实）
//	② 候选带 DEPENDENCY_UNOBSERVED 且 Qualified()=false（剥夺资格）
//	③ 前沿为空（剥夺的候选不进 Pareto）
//
// ①与③的区分很重要：「被阻断」与「被剥夺资格」是两件事 ——
// 前者没有数据，后者有数据但不可用。混同会让这份报告变成空报告。
func TestUnobservedQualificationReachesAgentReport(t *testing.T) {
	ad := &declaredButUnobservable{flakyAdapter: &flakyAdapter{}}

	report, err, events := runAgentProbing(t, ad, 1, 2)
	if err != nil {
		t.Fatalf("UNOBSERVED 默认不阻断，不该让 Run 失败（否则所有无观测能力的 Adapter 都被拒）: %v\n事件:\n%s",
			err, strings.Join(*events, "\n"))
	}
	if report == nil || len(report.Candidates) == 0 {
		t.Fatalf("候选与指标必须保留（保留事实）\n事件:\n%s", strings.Join(*events, "\n"))
	}
	bars := 0
	for _, ev := range report.Candidates {
		if len(ev.Evaluation.Metrics) == 0 {
			t.Fatalf("候选 %s 的指标不应被丢弃", ev.Candidate.ID)
		}
		// 按码查找而不是取 [0]：这个夹具同时缺回滚核验能力，候选会同时带
		// ROLLBACK_UNVERIFIED 与 DEPENDENCY_UNOBSERVED —— 两条事实都该保留。
		if !hasQualificationCode(ev, optimizer.QualDependencyUnobserved) {
			t.Fatalf("候选 %s 应带 %s，实际 %+v",
				ev.Candidate.ID, optimizer.QualDependencyUnobserved, ev.Qualifications)
		}
		if ev.Qualified() {
			t.Fatalf("候选 %s 未核对依赖却具备评价资格（会污染前沿与知识库）", ev.Candidate.ID)
		}
		bars++
	}
	if bars == 0 {
		t.Fatal("没有一条候选带上剥夺资格，断言等于空转")
	}
	if len(report.ParetoFront) != 0 {
		t.Fatalf("资格剥夺的候选不得进入 Pareto 前沿，实际 %d 个", len(report.ParetoFront))
	}
}

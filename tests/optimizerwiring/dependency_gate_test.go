package optimizerwiring

import (
	"net"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/adapter/starrocks"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件是 P1-3 T03 的**接线级**守门测试：门禁结论 → 资格限定 → Pareto 前沿筛选。
//
// # 为什么这三条必须存在
//
// 判定树本身在 adapter 侧已有 20+ 条测试。但「判定对了」不等于「用户看得懂、
// 数据用得上」：中间还有两层容易断的接线 ——
//
//	GateDependencies 的结论 → DependencyQualifications 的码
//	码 → IsDisqualifying（登记表）→ Qualified() → SelectFrontInputs
//
// 任何一层断了，判定仍然全绿，而报告里的表现是「候选凭空消失」或
// 「明明没问题却被排除」。本文件专门盯这两层。
//
// # 与 TestDependencyQualificationRegistryMatchesAdapter 的分工
//
// 那条测**一致性**（两张登记表不会漂移）；本文件测**语义**（哪些码真的让候选
// 掉出前沿）。两者不能互相替代：一致性测试在两张表**都错成一样**时会绿。
//
// # P1c：本文件是 `internal/optimizer/dependency_gate_test.go` 的**产品半边**
//
// 原文件按规格 §3.4 原地拆成两半：
//
//	留 Core（internal/optimizer/dependency_gate_test.go）：3 条零 Adapter 依赖的用例
//	  TestBlockedProducesNoQualification / TestCandidateDependencyBlockedSaysNotMeasured /
//	  TestBothExecutionPathsUseSharedMapping（读 engine.go 源码的结构守卫，必须留原地）
//	迁本包（本文件）：8 条必须有真实 Adapter 才能成立的用例 + 其全部夹具
//
// 判据：J2（结构判据）—— 这些用例**必须**有真实 Adapter 实例（真实
// `ApplyConfiguration` / 真实 TCP 监听 / 真实工程骨架），换成中性桩会让断言变空。

// validCandidate 造一个「分类有效、指标齐全」的候选（前沿筛选的前置条件）。
func validCandidate(id string) *optimizer.EvaluatedCandidate {
	return &optimizer.EvaluatedCandidate{
		Candidate: &optimizer.Candidate{ID: id, Config: map[string]interface{}{}},
		Evaluation: &optimizer.Evaluation{
			Classification: optimizer.ClassValid,
			Metrics:        map[string]float64{"latency_ms": 10},
			Correctness:    true,
		},
	}
}

// frontContains 判断候选是否进入了前沿输入集。
func frontContains(evs []*optimizer.EvaluatedCandidate, id string) bool {
	for _, ev := range evs {
		if ev.Candidate != nil && ev.Candidate.ID == id {
			return true
		}
	}
	return false
}

// TestPartiallyUnprobedKeepsCandidateInFront 是架构师 §2.5 的守门用例。
//
// 场景：starrocks 声明了 fe+be 两条，但没配 STARROCKS_BE_HTTP（BE 未探测）。
//
// 结论必须是 PARTIALLY_UNPROBED + 非剥夺码 ⇒ 候选**留在 Pareto 前沿内**。
//
// 若这条红了，说明「少配一个环境变量」又变成「所有数据不可用」了 ——
// 那正是 T01 之前的状态（未设该变量 ⇒ 假不健康 ⇒ BLOCKED/剥夺）。
func TestPartiallyUnprobedKeepsCandidateInFront(t *testing.T) {
	t.Setenv("STARROCKS_BE_HTTP", "")
	// FE 指向一个真实监听端口，让「探过的那条」确定健康。
	feAddr := listenOnce(t)
	a := starrocks.New("root@tcp(" + feAddr + ")/")

	snap := adapter.SnapshotDependencies(a)
	gate := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
	if gate.Status != adapter.GatePartiallyUnprobed {
		t.Fatalf("应 PARTIALLY_UNPROBED，实际 %s（%s）", gate.Status, gate.Reason)
	}
	if gate.Block {
		t.Fatal("部分未探测不得阻断（否则每个没设该环境变量的实验都被跳过）")
	}

	qs := optimizer.DependencyQualifications(gate)
	if len(qs) != 1 || qs[0].Code != optimizer.QualDependencyPartiallyUnprobed {
		t.Fatalf("应产出 PARTIALLY_UNPROBED 一条，实际 %v", qs)
	}
	if optimizer.IsDisqualifying(qs[0].Code) {
		t.Fatal("这个码不得剥夺资格（登记表漏了或方向反了）")
	}

	ev := validCandidate("cand-ok")
	ev.AddQualification(qs...)
	if !ev.Qualified() {
		t.Fatal("资格判定把可用数据标成不可用了")
	}
	front := optimizer.SelectFrontInputs([]*optimizer.EvaluatedCandidate{ev})
	if !frontContains(front, "cand-ok") {
		t.Fatal("部分未探测的候选必须留在 Pareto 前沿内（核过的那部分是有效结论）")
	}
	// 事实仍保留在报告里（不进前沿不等于删掉）。
	if len(ev.Evaluation.Metrics) == 0 {
		t.Fatal("资格受限不得清空指标：保留事实、剥夺资格是两件事")
	}
}

// TestUnobservedKeepsFactsButDropsFromFront 是「全部未探测」的另一半。
//
// 场景：starrocks 连 DSN 都没配 ⇒ Observed=false ⇒ UNOBSERVED。
//
// 期望：候选**带剥夺码、不在前沿**，但**指标仍在报告里**。
// 「保留事实、剥夺资格」两件事同时发生 —— 只做前者是「默认 PASSED」，
// 只做后者是「删数据」。
func TestUnobservedKeepsFactsButDropsFromFront(t *testing.T) {
	a := starrocks.New("") // 什么都没配
	snap := adapter.SnapshotDependencies(a)
	gate := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
	if gate.Status != adapter.GateUnobserved {
		t.Fatalf("应 UNOBSERVED，实际 %s", gate.Status)
	}

	qs := optimizer.DependencyQualifications(gate)
	if len(qs) != 1 || qs[0].Code != optimizer.QualDependencyUnobserved {
		t.Fatalf("应产出 UNOBSERVED 一条，实际 %v", qs)
	}
	if !optimizer.IsDisqualifying(qs[0].Code) {
		t.Fatal("全部未探测必须剥夺资格（一条都没核对过，结论没有依据）")
	}

	ev := validCandidate("cand-blind")
	ev.AddQualification(qs...)
	if ev.Qualified() {
		t.Fatal("未核对过依赖的数据不该被当成具备评价资格")
	}
	if front := optimizer.SelectFrontInputs([]*optimizer.EvaluatedCandidate{ev}); frontContains(front, "cand-blind") {
		t.Fatal("未核对依赖的候选不得进入 Pareto 前沿")
	}
	if len(ev.Evaluation.Metrics) == 0 {
		t.Fatal("指标必须保留：资格过滤不是删数据")
	}
	if ev.Evaluation.Classification != optimizer.ClassValid {
		t.Fatalf("资格过滤不得改动 Classification（那是候选质量问题，这是数据可用性问题）: %s",
			ev.Evaluation.Classification)
	}
}

// TestDependencyGateNoticeCarriesSelfRescueInfo 验证事件文案能让用户自救。
//
// 只有 ID 时用户知道「有一项没核对」，但不知道要设哪个环境变量 ——
// 这条断言守的是那句原因文案真的到了事件里。
func TestDependencyGateNoticeCarriesSelfRescueInfo(t *testing.T) {
	t.Setenv("STARROCKS_BE_HTTP", "")
	a := starrocks.New("root@tcp(" + listenOnce(t) + ")/")
	gate := adapter.GateDependencies(adapter.SnapshotDependencies(a), adapter.DependencyPolicy{})

	msg := optimizer.DependencyGateNotice("基线", gate)
	if !strings.Contains(msg, "PARTIALLY_UNPROBED") {
		t.Fatalf("文案应含结论: %q", msg)
	}
	if !strings.Contains(msg, "STARROCKS_BE_HTTP") {
		t.Fatalf("文案必须带出「缺哪个配置」（用户唯一能据以自救的信息）: %q", msg)
	}
	if !strings.Contains(msg, "控制面") {
		t.Fatalf("文案必须标明观测视角（分布式时测量在 worker 上）: %q", msg)
	}
	if !strings.Contains(msg, "事实指纹") {
		t.Fatalf("文案应带事实指纹前 8 位: %q", msg)
	}
}

// listenOnce 起一个真实监听端口并立即保持到测试结束，返回其地址。
//
// 用真实监听而不是 mock：FE 那条事实要证明「探过且健康」，
// 而恒定返回 healthy 的实现也能过单方向断言。
func listenOnce(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().String()
}

// blockOnSecondSnapshot 包装真实适配器：**基线期不声明依赖，之后声明一条必然缺失的依赖**。
//
// 为什么用「第几次观测」而不是别的开关：基线门禁与候选门禁是同一个函数，
// 唯一稳定的区分点就是调用次序（1 = 基线，2+ = 候选）。
// 用 Describe 的调用次数不行 —— AnalyzeProgram 也会调它。
type blockOnSecondSnapshot struct {
	adapter.Adapter
	observations  int
	rollbackCalls int
	declare       bool

	// rollbackAtSkipEvent 记录「发出跳过事件那一刻」的回滚次数（0 = 还没回滚）。
	// 由 Observer 回调在见到跳过文案时快照，用来钉住「回滚先于事件」的时序。
	rollbackAtSkipEvent int
}

// ObserveDependencyStatus **只在第 2 次观测**（= 第一个候选的门禁）打开声明。
//
// 只开一次而不是「此后一直开」：本夹具服务于「部分阻断」场景 ——
// 若一直开，全部候选都会被阻断，就变成 §4.3.1 的「全阻断中止」用例了。
func (a *blockOnSecondSnapshot) ObserveDependencyStatus() adapter.DependencyObservation {
	a.observations++
	a.declare = a.observations == 2
	return adapter.PureComputeObservation("测试夹具：基线期无外部依赖")
}

// Describe 按 declare 决定是否声明依赖（拷贝一份，别改被包裹适配器的 manifest）。
func (a *blockOnSecondSnapshot) Describe() *adapter.Manifest {
	base := a.Adapter.Describe()
	copied := adapter.Manifest{}
	if base != nil {
		copied = *base
	}
	if a.declare {
		copied.Dependencies = []string{"dep-missing"}
	}
	return &copied
}

// RollbackConfig 记录回滚次数并转发。
func (a *blockOnSecondSnapshot) RollbackConfig(ctx *adapter.Context) (*adapter.Result, error) {
	a.rollbackCalls++
	if rb, ok := a.Adapter.(adapter.ConfigRollbacker); ok {
		return rb.RollbackConfig(ctx)
	}
	return adapter.NewSuccessResult(), nil
}

// runEngineProbing 与 runEngineWithAdapter 相同，但观察者额外快照
// 「跳过事件发生时的回滚次数」——runEngineWithAdapter 自带观察者，无法插入。
func runEngineProbing(t *testing.T, dir string, ad adapter.Adapter, configs []map[string]interface{}, max int) (*optimizer.Report, []string, error) {
	t.Helper()
	actx := &adapter.Context{
		ProgramID:     "rust-demo",
		WorkDir:       dir,
		Configuration: map[string]interface{}{"size": 1000, "workers": 2},
	}
	engine := optimizer.NewEngine(
		ad,
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: configs},
		benchmark.Workload{ID: "dep-wl"},
		benchmark.RunSpec{ExperimentID: "exp-dep", TaskID: "task-dep", ProgramID: "rust-demo", AdapterID: "rust-adapter"},
	)
	probe, _ := ad.(*blockOnSecondSnapshot)
	var messages []string
	engine.SetObserver(func(e optimizer.Event) {
		messages = append(messages, e.Stage+"|"+e.Message)
		if probe != nil && strings.Contains(e.Message, "未测量该候选") {
			probe.rollbackAtSkipEvent = probe.rollbackCalls
		}
	})
	report, err := engine.Run(&optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: max}, actx)
	return report, messages, err
}

// TestCandidateGateRollsBackBeforeSkip 钉住「跳过候选前必须先回滚」（P1-3 §4.3）。
//
// # 为什么这条比「省机器时间」重要
//
// 门禁放在测量前，动机是省下构建+压测。但若跳过时不回滚，
// **下一个候选会跑在上一个候选改过的工程上** —— 指标被污染，
// 而那种污染在数据上看不出来（数字仍然「合理」）。
// 两者冲突时永远选回滚。
//
// 这条测试同时证明门禁插在 `cm.Add` 之后、`runCandidate` 之前：
// 候选没有被测量（报告里没有它），但事件能说清是哪一个。
func TestCandidateGateRollsBackBeforeSkip(t *testing.T) {
	dir, _ := newRollbackFixture(t, false)
	ad := &blockOnSecondSnapshot{Adapter: rustadapter.New()}

	report, messages, err := runEngineProbing(t, dir, ad,
		[]map[string]interface{}{{"opt_level": "z"}, {"opt_level": "s"}}, 2)
	if err != nil {
		t.Fatalf("候选被跳过不该让任务失败（那是环境问题，可重试）: %v\n事件:\n%s",
			err, strings.Join(messages, "\n"))
	}
	if ad.observations < 2 {
		t.Fatalf("候选门禁没有执行（只观测了 %d 次）", ad.observations)
	}
	// 2 个候选里只有第 1 个被阻断 ⇒ 报告里应有且仅有第 2 个（它被真的测量了）。
	if report == nil || len(report.Candidates) != 1 {
		t.Fatalf("应只有 1 个候选进入报告（第 1 个被阻断、未测量），实际 %v", report)
	}
	if ad.rollbackCalls == 0 {
		t.Fatal("跳过候选前必须回滚：否则下一个候选跑在脏配置上，指标被污染且看不出来")
	}
	// 时序断言：跳过事件发生时回滚**必须已经发生**。
	// 只断言「总回滚次数 > 0」不够 —— Run 收尾/其他路径也可能回滚，
	// 那样漏掉门禁里的回滚照样能过（变异测试实测：只断言 >0 时漏回滚存活）。
	if ad.rollbackAtSkipEvent == 0 {
		t.Fatalf("跳过事件发出时尚未回滚：回滚必须在 emit 之前完成（否则事件与状态不一致）")
	}
	joined := strings.Join(messages, "\n")
	if !strings.Contains(joined, "未测量该候选") {
		t.Fatalf("事件必须说清「未被测量」（否则用户以为它被淘汰了）:\n%s", joined)
	}
	if !strings.Contains(joined, "可重试") {
		t.Fatalf("事件必须说清「可重试」（环境问题而非候选问题）:\n%s", joined)
	}
}

// TestBaselineGateBlocksRunWithRetryableError 钉住基线门禁的处置（P1-3 §4.3 第 1 条）。
//
// 基线期依赖不可用 ⇒ Run 直接失败（不采基线），且错误文案必须含「可重试」：
//
//	这是环境问题，用户重跑可能成功 —— 与「候选不可用」「配置错误」的处置完全不同。
//	措辞必须与 engine 既有的基线失败文案同构，否则用户会以为是两种问题。
//
// 为什么不能「跳过基线继续跑」：基线是回归判定与改善率的参照物。
// 在坏依赖下采到的基线，会让后面每个候选的结论一起失真，
// 而报告看上去完全正常 —— 那正是这套设计一路在禁的「看起来正常但不可比」。
func TestBaselineGateBlocksRunWithRetryableError(t *testing.T) {
	dir, _ := newRollbackFixture(t, false)
	// 从第一次观测起就声明一条必然缺失的依赖 ⇒ 基线门禁就阻断。
	ad := &blockOnFirstSnapshot{Adapter: rustadapter.New()}

	_, messages, err := runEngineProbing(t, dir, ad,
		[]map[string]interface{}{{"opt_level": "z"}}, 1)
	if err == nil {
		t.Fatalf("基线期依赖不可用必须让 Run 失败\n事件:\n%s", strings.Join(messages, "\n"))
	}
	if !strings.Contains(err.Error(), "可重试") {
		t.Fatalf("错误文案必须含「可重试」（环境问题而非候选问题）: %v", err)
	}
	if !strings.Contains(err.Error(), "基线") {
		t.Fatalf("错误文案应说清是基线无法采集: %v", err)
	}
}

// blockOnFirstSnapshot 包装真实适配器：**从第一次观测起**就声明一条缺失的依赖。
type blockOnFirstSnapshot struct {
	adapter.Adapter
}

// ObserveDependencyStatus 声明「观测过、没有事实」（声明侧另有依赖 ⇒ 缺失）。
func (a *blockOnFirstSnapshot) ObserveDependencyStatus() adapter.DependencyObservation {
	return adapter.PureComputeObservation("测试夹具：无外部依赖事实")
}

// Describe 声明一条必然缺失的依赖。
func (a *blockOnFirstSnapshot) Describe() *adapter.Manifest {
	base := a.Adapter.Describe()
	copied := adapter.Manifest{}
	if base != nil {
		copied = *base
	}
	copied.Dependencies = []string{"dep-missing"}
	return &copied
}

// blockAllAfterBaseline 包装真实适配器：基线期不声明，之后**一直**声明一条缺失依赖。
//
// 用于 §4.3.1 的「全部候选被阻断」场景：只要基线过了，后续每个候选门禁都阻断。
type blockAllAfterBaseline struct {
	adapter.Adapter
	observations int
}

// ObserveDependencyStatus 第 2 次起一直「已声明且缺失」。
func (a *blockAllAfterBaseline) ObserveDependencyStatus() adapter.DependencyObservation {
	a.observations++
	return adapter.PureComputeObservation("测试夹具：无外部依赖事实")
}

// Describe 基线期不声明，之后一直声明 dep-missing。
func (a *blockAllAfterBaseline) Describe() *adapter.Manifest {
	base := a.Adapter.Describe()
	copied := adapter.Manifest{}
	if base != nil {
		copied = *base
	}
	if a.observations > 1 {
		copied.Dependencies = []string{"dep-missing"}
	}
	return &copied
}

// TestAllCandidatesBlockedAbortsRun 钉住「全阻断不许产出空报告」（P1-3 §4.3.1）。
//
// # 不中止会怎样
//
//	evals 空 ⇒ 前沿空 ⇒ Improvement 全 0、ClassificationCount 空
//	⇒ 上游把「什么都没测」置成 COMPLETED ⇒ **用户拿到一份成功形状的报告**
//
// 这一族已经禁了一路（SKIPPED 伪装成无需对账、PASSED 伪装成核对过），
// 而这个更重：它不是「有保留的报告」，是「看起来跑过了的报告」。
//
// # 判据为什么是「全部被依赖门禁阻断」而不是 len(evals)==0
//
// 后者会命中「全部 apply 失败」「全部基础设施失败」等**既有语义**，
// 那些的处置是另一套（P1-3 不许动）。本用例用「全阻断」这个精确判据。
func TestAllCandidatesBlockedAbortsRun(t *testing.T) {
	dir, _ := newRollbackFixture(t, false)
	ad := &blockAllAfterBaseline{Adapter: rustadapter.New()}

	report, messages, err := runEngineProbing(t, dir, ad,
		[]map[string]interface{}{{"opt_level": "z"}}, 1)
	if err == nil {
		t.Fatalf("全部候选被依赖门禁阻断必须中止（否则产出一份「成功状的空报告」）\n报告=%+v\n事件:\n%s",
			report, strings.Join(messages, "\n"))
	}
	if report != nil {
		t.Fatalf("中止时不该返回报告，实际 %+v", report)
	}
	for _, want := range []string{"可重试", "全部", "未产出任何测量结果"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("错误文案缺少 %q（用户要知道这是环境问题且没测到东西）: %v", want, err)
		}
	}
}

// applyFailsAdapter 包装真实适配器：配置应用一律失败。
//
// 内嵌具体类型 *rustadapter.Adapter 而不是 adapter.Adapter 接口：
// 后者会把依赖观测能力一起收窄掉，门禁改判 UNOBSERVED —— 那就测不到
// 「apply 失败与依赖无关」这件事了。
type applyFailsAdapter struct {
	*rustadapter.Adapter
}

// ApplyConfiguration 一律返回 FAILED。
func (a *applyFailsAdapter) ApplyConfiguration(_ *adapter.Context, _ map[string]interface{}) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusFailed, Error: "测试夹具：应用失败"}, nil
}

// TestAllApplyFailuresAbortWithoutClaimingDependency 守住「**不许把 apply 失败冒充成依赖问题**」。
//
// # 用例目的不变，期望变了（N45-c 之后）
//
// 原期望是「报告照出、错误里不得出现依赖字样」—— 当时唯一的中止机制就是依赖中止，
// 为了让文案不撒谎只能用机制判据。N45-c 把判据改成按**结果**（`len(evals)==0`），
// 于是这种情况现在**会中止**；**必须守的约束变成了文案**：
//
//	真实原因（配置应用失败）必须点名，且**不得**出现「依赖」字样
//
// 如果不点名真实原因（或错说成依赖），用户会去查集群，而该改的是那次配置 ——
// 这比不中止更坏，也是原用例存在的全部理由。
func TestAllApplyFailuresAbortWithoutClaimingDependency(t *testing.T) {
	dir, _ := newRollbackFixture(t, false)
	// 每个候选都在应用阶段失败。
	ad := &applyFailsAdapter{Adapter: rustadapter.New()}

	report, messages, err := runEngineProbing(t, dir, ad,
		[]map[string]interface{}{{"opt_level": "z"}}, 1)
	if err == nil {
		t.Fatalf("全部 apply 失败 ⇒ 一个都没测成 ⇒ 必须中止（N45-c）\n事件:\n%s",
			strings.Join(messages, "\n"))
	}
	if report != nil {
		t.Fatal("中止时报告必须为 nil（否则上游会把它当成功）")
	}
	msg := err.Error()
	if strings.Contains(msg, "依赖") {
		t.Fatalf("全部 apply 失败被误报成依赖问题 —— 用户会去查集群，而该改的是那次配置: %v", err)
	}
	// 必须点名真实原因：这条用例的**全部理由**是「不许误归因」，不是「不许中止」。
	//
	// ★ 这里原本是四选一的自指断言，P1c 收口时修掉了：
	//
	//	!Contains(msg,"应用失败") && !Contains(msg,"未声明参数") &&
	//	!Contains(msg,"UNCLASSIFIED") && !Contains(msg,"PARAM_KEY_NOT_FOUND")
	//
	// 「应用失败」来自夹具自己的 Error 文案（applyFailsAdapter，本文件 :435
	// "测试夹具：应用失败"），由生产原样回显 —— **生产对该 token 贡献为零**。
	// 实测：只把夹具文案改成「随便什么」，原断言立刻红 ⇒ 它测的只是「原文被回显」。
	//
	// 另外三个 token 在本用例里**结构上永不可能命中**（实测均为 False）：
	// 夹具返回的 Result **不带 SkipCause** ⇒ 生产正确地判「未归因」，
	// 而 UNCLASSIFIED / 未声明参数 / PARAM_KEY_NOT_FOUND 都是「已归因」场景的码。
	// 所以直接删掉「应用失败」会让断言恒真（永不响），比自指更糟。
	//
	// 改法：断言生产的**未归因路径必须显形**。下面两个片段都是生产侧字面量
	// （skip_report.go:331 的「未归因×%d」与 :302 的「第一条未归因的原因：」），
	// **与夹具文案无关** —— 这正是它不再是自指的证据（N2：夹具文案随便改，本断言仍绿）。
	//
	// 它守的两件事都与用例标题同向：
	//  ① 生产若把 apply 失败误归因成任何**已归因**类 ⇒ 走「码×N」分支 ⇒「未归因×1」消失 ⇒ 红
	//  ② 生产若静默丢掉未归因计数 ⇒ 红（skip_report.go:158 明写的风险：
	//     「这一版忘了统计未归因」不能被「未归因 0 个」的措辞掩盖）
	if !strings.Contains(msg, "未归因×1") {
		t.Fatalf("未归因的 apply 失败必须显形为「未归因×1」——生产把已归因码渲染成「码×N」，"+
			"未归因单独渲染成中文标签。此处没命中说明：apply 失败被误归因成某个已归因类，"+
			"或未归因计数被静默丢弃。实际：%v", err)
	}
	if !strings.Contains(msg, "第一条未归因的原因：") {
		t.Fatalf("未归因时必须带出原文（中止时没有报告可看，原文是唯一可执行信息）：%v", err)
	}
}

// TestMixedApplyFailureAndBlockStillAborts 覆盖 §4.3.1 的**分母漏洞**。
//
// # 场景
//
// 一部分候选在 apply 阶段失败（**不进门禁**），另一部分被依赖门禁阻断，
// 结果 evals 仍为空 —— 但 `depBlocked == len(configs)` 不成立，
// 于是不中止，**照样产出空报告并置 COMPLETED**。
//
// 这是 §4.3.1 想堵的那件事**从旁边漏回去**的形态。
//
// # 判据
//
// 分母必须是「**进过门禁的候选数**」，与 agent 侧的 depGatedThisRound 一致 ——
// 允许的差异只有粒度（轮内 vs 全量），**不允许分母不同**
// （N32：两条执行体必须说同一句话）。
//
// # 两个方向都要守（N45-c 之后：都中止，但**走不同分支、说不同的话**）
//
//	全部 apply 失败（depGated==0）     ⇒ 中止，走「未产出任何测量结果」分支，
//	                                     文案点名 apply 失败、**不得**声称依赖
//	部分 apply 失败 + 其余全被阻断      ⇒ 中止，走**依赖**分支（可重试），
//	                                     因为确实有候选是被门禁挡下的
//
// ⇒ 本用例的价值在 N45-c 之后反而更高了：它现在守的是「两条分支的文案不能串」——
// 同一种终局（什么都没测成），两种原因，两份文案必须各自说自己的事。
func TestMixedApplyFailureAndBlockStillAborts(t *testing.T) {
	dir, _ := newRollbackFixture(t, false)

	// apply 交替成功/失败：4 个候选 ⇒ 2 个 apply 失败（不进门禁）、
	// 2 个进门禁且全被阻断（严格策略 + 不可观测）。
	ad := &alternatingApplyBlockingAdapter{Adapter: rustadapter.New()}
	defer func() { ad.calls = 0 }()

	configs := []map[string]interface{}{
		{"opt_level": "a"}, {"opt_level": "b"}, {"opt_level": "c"}, {"opt_level": "d"},
	}
	report, messages, err := runEngineProbing(t, dir, ad, configs, 4)
	if err == nil {
		n := -1
		if report != nil {
			n = len(report.Candidates)
		}
		t.Fatalf("「部分 apply 失败 + 其余全被阻断」必须中止：否则 evals 仍为空，"+
			"会产出空报告并置 COMPLETED（§4.3.1 的空洞）\n报告候选数=%d\n事件:\n%s",
			n, strings.Join(messages, ""))
	}
	if !strings.Contains(err.Error(), "全部") {
		t.Fatalf("错误应说明「全部候选都被阻断」，实际: %v", err)
	}
}

// alternatingApplyBlockingAdapter 让 apply 交替成功/失败，且进门禁的一律被阻断。
// alternatingApplyBlockingAdapter 内嵌**具体类型**，不是接口。
//
// 这是本仓库第 5 次踩「内嵌 adapter.Adapter 接口」的坑：内嵌 nil 接口时，
// 任何未覆盖的方法（这里是 Discover）都会在调用时 panic，
// 而且 panic 发生在测试里、不在编译期 —— 与 §§8 记的那类「静默丢能力」
// 是同一个动作的两面（接口收窄）。
type alternatingApplyBlockingAdapter struct {
	*rustadapter.Adapter
	calls int
}

func (a *alternatingApplyBlockingAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID: "alternating", Version: "1.0", SDKVersion: "1.0",
		Type: adapter.AdapterTypeLanguage, Language: "go",
		Capabilities: []string{adapter.CapBenchmark},
		Dependencies: []string{"svc-a"},
	}
}

// ObserveDependencyStatus 让基线期**健康**、候选期**缺失**。
//
// 两个约束缺一不可：
//
//	① 不能返回 UNOBSERVED —— 默认策略（宽松）下它**不阻断**、只剥夺资格
//	   （P1-3 既定语义）。用它构造不出 Block 路径。我第一版就是这么错的。
//	② 基线期不能阻断 —— 基线门禁在候选循环之前，先阻断就走不到候选门禁。
//	   本用例要验的是「**基线通过、环境随后中途坏掉**」这条路径
//	   （§4.3.1 注释里说的正是这一格）。
func (a *alternatingApplyBlockingAdapter) ObserveDependencyStatus() adapter.DependencyObservation {
	if a.calls == 0 {
		// 基线期：svc-a 健康
		return adapter.DependencyObservation{
			Observed: true,
			Facts: []adapter.LiveDependencyFact{
				adapter.ProbedFact("svc-a", "tcp", "127.0.0.1:1", true, "", time.Now().UnixMilli()),
			},
		}
	}
	// 候选期：svc-a 消失 ⇒ Missing ⇒ BLOCKED
	return adapter.DependencyObservation{Observed: true}
}

func (a *alternatingApplyBlockingAdapter) ApplyConfiguration(
	_ *adapter.Context, _ map[string]interface{},
) (*adapter.Result, error) {
	a.calls++
	if a.calls%2 == 1 {
		return &adapter.Result{Status: adapter.StatusFailed, Error: "夹具：apply 失败"}, nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

func (a *alternatingApplyBlockingAdapter) Benchmark(_ *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"throughput": {Value: 100}},
	}, nil
}

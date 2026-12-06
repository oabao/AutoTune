package optimizer

import (
	"net"
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/adapter/starrocks"
	"rsi-platform/internal/benchmark"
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

// validCandidate 造一个「分类有效、指标齐全」的候选（前沿筛选的前置条件）。
func validCandidate(id string) *EvaluatedCandidate {
	return &EvaluatedCandidate{
		Candidate: &Candidate{ID: id, Config: map[string]interface{}{}},
		Evaluation: &Evaluation{
			Classification: ClassValid,
			Metrics:        map[string]float64{"latency_ms": 10},
			Correctness:    true,
		},
	}
}

// frontContains 判断候选是否进入了前沿输入集。
func frontContains(evs []*EvaluatedCandidate, id string) bool {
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

	qs := DependencyQualifications(gate)
	if len(qs) != 1 || qs[0].Code != QualDependencyPartiallyUnprobed {
		t.Fatalf("应产出 PARTIALLY_UNPROBED 一条，实际 %v", qs)
	}
	if IsDisqualifying(qs[0].Code) {
		t.Fatal("这个码不得剥夺资格（登记表漏了或方向反了）")
	}

	ev := validCandidate("cand-ok")
	ev.AddQualification(qs...)
	if !ev.Qualified() {
		t.Fatal("资格判定把可用数据标成不可用了")
	}
	front := SelectFrontInputs([]*EvaluatedCandidate{ev})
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

	qs := DependencyQualifications(gate)
	if len(qs) != 1 || qs[0].Code != QualDependencyUnobserved {
		t.Fatalf("应产出 UNOBSERVED 一条，实际 %v", qs)
	}
	if !IsDisqualifying(qs[0].Code) {
		t.Fatal("全部未探测必须剥夺资格（一条都没核对过，结论没有依据）")
	}

	ev := validCandidate("cand-blind")
	ev.AddQualification(qs...)
	if ev.Qualified() {
		t.Fatal("未核对过依赖的数据不该被当成具备评价资格")
	}
	if front := SelectFrontInputs([]*EvaluatedCandidate{ev}); frontContains(front, "cand-blind") {
		t.Fatal("未核对依赖的候选不得进入 Pareto 前沿")
	}
	if len(ev.Evaluation.Metrics) == 0 {
		t.Fatal("指标必须保留：资格过滤不是删数据")
	}
	if ev.Evaluation.Classification != ClassValid {
		t.Fatalf("资格过滤不得改动 Classification（那是候选质量问题，这是数据可用性问题）: %s",
			ev.Evaluation.Classification)
	}
}

// TestBlockedProducesNoQualification 验证 BLOCKED 不产出资格码。
//
// 没有数据就没有「这份数据能不能用」可谈；产出一个码会让下游
// 以为「有个能用的候选被限制了」，而实际它根本没被测量。
func TestBlockedProducesNoQualification(t *testing.T) {
	snap := adapter.DependencySnapshot{
		Observed:   true,
		Expected:   []string{"dep-a", "dep-b"},
		Live:       []adapter.LiveDependencyFact{adapter.ProbedFact("dep-a", "tcp", "h:1", true, "", 1)},
		ProbeScope: adapter.ProbeScopeControlPlane,
	}
	gate := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
	if !gate.Block {
		t.Fatalf("缺 dep-b 应阻断，实际 %s", gate.Status)
	}
	if qs := DependencyQualifications(gate); len(qs) != 0 {
		t.Fatalf("BLOCKED 不该产出资格码: %v", qs)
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

	msg := DependencyGateNotice("基线", gate)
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

// TestCandidateDependencyBlockedSaysNotMeasured 钉住「被跳过」的措辞。
//
// 必须说清「未被测量」，否则用户会以为它被淘汰了（那是对候选的评价，
// 而这里根本没测过它）。
func TestCandidateDependencyBlockedSaysNotMeasured(t *testing.T) {
	msg := CandidateDependencyBlocked("cand-1", "依赖不可用：缺失 dep-b")
	for _, want := range []string{"可重试", "未测量", "cand-1"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("文案缺少 %q: %s", want, msg)
		}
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
func runEngineProbing(t *testing.T, dir string, ad adapter.Adapter, configs []map[string]interface{}, max int) (*Report, []string, error) {
	t.Helper()
	actx := &adapter.Context{
		ProgramID:     "rust-demo",
		WorkDir:       dir,
		Configuration: map[string]interface{}{"size": 1000, "workers": 2},
	}
	engine := NewEngine(
		ad,
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: configs},
		benchmark.Workload{ID: "dep-wl"},
		benchmark.RunSpec{ExperimentID: "exp-dep", TaskID: "task-dep", ProgramID: "rust-demo", AdapterID: "rust-adapter"},
	)
	probe, _ := ad.(*blockOnSecondSnapshot)
	var messages []string
	engine.SetObserver(func(e Event) {
		messages = append(messages, e.Stage+"|"+e.Message)
		if probe != nil && strings.Contains(e.Message, "未测量该候选") {
			probe.rollbackAtSkipEvent = probe.rollbackCalls
		}
	})
	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: max}, actx)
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

// TestBothExecutionPathsUseSharedMapping 是「双路径一致性」的**可执行**守卫（P1-3 T03）。
//
// # 为什么用源码断言而不是行为断言
//
// 真正的风险不是「同一个函数算错了」（那有别的测试），而是**有人给某一条路径
// 单独写了一份映射或文案**：改一行就能让 engine 与 agent 对同一份事实说不同的话，
// 而两边各自的测试都会绿。
//
// 行为断言做不到这一点：要给两条路径各造一套可控依赖状态的夹具（还要求
// benchmark 能跑起来），成本极高且脆。源码断言直接盯「有没有第二份实现」。
//
// 这与本仓库既有的做法一致（`TestKnowledgeSinkSkipsUnqualifiedCandidate`
// 也是读 engine.go 断言调用点在）。
func TestBothExecutionPathsUseSharedMapping(t *testing.T) {
	sources := map[string]string{
		"engine": "engine.go",
		"agent":  "../agent/agent.go",
	}
	for name, path := range sources {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读取 %s 源码失败: %v", path, err)
		}
		text := string(src)
		// 资格映射必须是共享的：两条路径都得调 DependencyQualifications。
		if !strings.Contains(text, "DependencyQualifications(") {
			t.Fatalf("%s 没有调用 DependencyQualifications —— 资格映射被单独实现了一份？"+
				"同一份事实在两条路径上必须是同一个码集合", name)
		}
		// 门禁文案必须是共享的：阻断文案与现状文案都不许各写一份。
		if !strings.Contains(text, "CandidateDependencyBlocked(") {
			t.Fatalf("%s 没有用共享的 CandidateDependencyBlocked 文案", name)
		}
		if !strings.Contains(text, "DependencyGateNotice(") {
			t.Fatalf("%s 没有用共享的 DependencyGateNotice 文案", name)
		}
		// ★ 不许自行拼装资格码：`Qualification{Code: ...}` 是「手写第二份映射」的指纹。
		// 只检查「有没有调用共享函数」不够 —— 基线期那一处调用就能让断言为真，
		// 而附挂路径照样可以自己拼（变异测试实测：只检查调用存在时，重复实现存活）。
		if strings.Contains(text, "Qualification{Code:") {
			t.Fatalf("%s 自行拼装了资格码（Qualification{Code: ...}）："+
				"同一份事实在两条路径上必须由 DependencyQualifications 产出", name)
		}
		if !strings.Contains(text, "attachDependencyQualification(") {
			t.Fatalf("%s 没有走共享的 attachDependencyQualification（附挂逻辑被单独实现了一份）", name)
		}
		// 门禁判定本身也必须是共享的（不许在 optimizer/agent 里重写判定树）。
		if !strings.Contains(text, "adapter.GateDependencies(") {
			t.Fatalf("%s 没有调用 adapter.GateDependencies（判定树不该有第二份实现）", name)
		}
		if !strings.Contains(text, "adapter.SnapshotDependencies(") {
			t.Fatalf("%s 没有调用 adapter.SnapshotDependencies（声明→门禁的映射不该有第二份）", name)
		}
	}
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

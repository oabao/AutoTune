package adapter

import (
	"strings"
	"testing"
)

// 本文件钉住 P1-3 §2.1 的**判定树**（GateDependencies）与 T01 新增的
// `NotProbed` 语义。
//
// # 为什么要有第二层判定
//
// ReconcileDependencies 的第一个判断是 `len(Expected)==0 ⇒ SKIPPED`。
// 没有声明时这个结论是错的（「无需核对」≠「没法核对」），而且它挡住了
// 后面的 `!Observed` 分支 —— 于是「没法核对」永远走不到。
// 下面 TestGateUnobservedBeatsEmptyExpected 就是那个早返回的反向断言。
//
// # 为什么 ② 不写 PASSED
//
// PASSED 的含义是「声明与观测一致」。没有声明时不存在「一致」这个谓词 ——
// 判 PASSED 等于替一个没人核对过的状态盖章，审计上无法与「对过账且一致」
// 区分。NO_DEPENDENCIES 说的是另一件事：「观测确认这里没有外部依赖」。

// --- 构造辅助 --------------------------------------------------------------

// noDecl 是「没有声明」的快照。
func noDecl(observed bool, live ...LiveDependencyFact) DependencySnapshot {
	return DependencySnapshot{Observed: observed, Live: live, ProbeScope: "control_plane"}
}

// withDecl 是「有声明」的快照。
func withDecl(expected []string, live ...LiveDependencyFact) DependencySnapshot {
	return DependencySnapshot{
		Observed:   true,
		Live:       live,
		Expected:   expected,
		ProbeScope: "control_plane",
	}
}

func healthyProbed(id string) LiveDependencyFact {
	return ProbedFact(id, "tcp", "127.0.0.1:1", true, "", 1000)
}

func unhealthyProbed(id string) LiveDependencyFact {
	return ProbedFact(id, "tcp", "127.0.0.1:1", false, "", 1000)
}

func notProbed(id string) LiveDependencyFact {
	return NotProbedFact(id, "tcp", "", "端点未配置", 1000)
}

// --- ① 无观测 --------------------------------------------------------------

// TestGateUnobservedBeatsEmptyExpected 是缺陷 ① 的反向断言。
//
// 适配器自报「没法观测」且**没有声明**时：
//
//	ReconcileDependencies ⇒ SKIPPED「无外部依赖，无需对账」（早返回挡住了 !Observed）
//	GateDependencies      ⇒ UNOBSERVED「未核对」（本条）
//
// 前者把「没法核对」报成了「无需核对」—— 报告上完全看不出这个实验的
// 依赖没人核对过。这是 T01 存在的第一个理由。
func TestGateUnobservedBeatsEmptyExpected(t *testing.T) {
	snap := noDecl(false)

	old := ReconcileDependencies(ReconcileInput{Live: snap.Live, Observed: snap.Observed})
	if old.Status != ReconcileSkipped {
		t.Fatalf("前置事实变了：ReconcileDependencies 对「无声明 + 未观测」应判 SKIPPED"+
			"（这正是 ① 的成因），实际 %s", old.Status)
	}

	v := GateDependencies(snap, DependencyPolicy{})
	if v.Status != GateUnobserved {
		t.Fatalf("无声明且没法观测 ⇒ UNOBSERVED，实际 %s（%s）", v.Status, v.Reason)
	}
	if v.Status == GateNoDependencies {
		t.Fatal("把「没法核对」判成了「观测确认没有依赖」")
	}
	if v.Block {
		t.Fatal("零值策略是宽松：UNOBSERVED 不阻断")
	}
	if len(v.QualificationCodes) != 1 || v.QualificationCodes[0] != QualDependencyUnobserved {
		t.Fatalf("UNOBSERVED 必须剥夺资格（否则报告看不出差异）: %v", v.QualificationCodes)
	}
	if !strings.Contains(v.Reason, "未核对") {
		t.Fatalf("原因应明说没核对过: %q", v.Reason)
	}
}

// TestGateRequireObservableBlocks 验证严格模式。
//
// 严格是**调用方显式立场**，不是缺省立场：一次接线缺口若直接阻断，
// 后果是「平台什么都不能优化」。
func TestGateRequireObservableBlocks(t *testing.T) {
	v := GateDependencies(noDecl(false), DependencyPolicy{RequireObservable: true})
	if v.Status != GateBlocked || !v.Block {
		t.Fatalf("严格模式下无法观测应 BLOCKED 且阻断，实际 %s Block=%v", v.Status, v.Block)
	}
	if len(v.QualificationCodes) != 0 {
		t.Fatalf("BLOCKED 不挂资格码（没有数据可谈「数据能不能用」）: %v", v.QualificationCodes)
	}
}

// --- ② 观测确认无依赖 ------------------------------------------------------

// TestGateNoDependenciesIsNotPassed 钉住「② 不得写 PASSED」。
func TestGateNoDependenciesIsNotPassed(t *testing.T) {
	v := GateDependencies(noDecl(true), DependencyPolicy{})
	if v.Status != GateNoDependencies {
		t.Fatalf("观测过、无声明、零事实 ⇒ NO_DEPENDENCIES，实际 %s", v.Status)
	}
	if v.Status == GatePassed {
		t.Fatal("没有声明就没有「一致」可言，不得判 PASSED")
	}
	if v.Block || len(v.QualificationCodes) != 0 {
		t.Fatalf("NO_DEPENDENCIES 既不阻断也不挂资格: Block=%v codes=%v",
			v.Block, v.QualificationCodes)
	}
}

// --- ③ 无声明但有事实（建议性） --------------------------------------------

// TestGateLiveHealthyIsAdvisory 验证无声明时的存活观测结论是建议性的。
func TestGateLiveHealthyIsAdvisory(t *testing.T) {
	v := GateDependencies(noDecl(true, healthyProbed("dep-a"), healthyProbed("dep-b")), DependencyPolicy{})
	if v.Status != GateLiveHealthy {
		t.Fatalf("探测到的依赖都存活 ⇒ LIVE_HEALTHY，实际 %s", v.Status)
	}
	if v.Block || len(v.QualificationCodes) != 0 {
		t.Fatalf("LIVE_HEALTHY 不阻断不挂资格: Block=%v codes=%v", v.Block, v.QualificationCodes)
	}
}

// TestGateLiveUnhealthyIsAdvisoryNotDisqualifying 钉住 ③ 的「建议性」。
//
// 无声明时平台无法回答「这个不健康是不是真依赖不健康」：可能真是服务挂了，
// 也可能端点本身是平台猜的（T01 之前就是这样）。把来源不明的事实当权威
// 去剥夺资格，就是把缺省值当成事实 —— P0-2 修的病，方向相反。
func TestGateLiveUnhealthyIsAdvisoryNotDisqualifying(t *testing.T) {
	v := GateDependencies(noDecl(true, unhealthyProbed("dep-a")), DependencyPolicy{})
	if v.Status != GateLiveUnhealthy {
		t.Fatalf("探测到不健康 ⇒ LIVE_UNHEALTHY，实际 %s", v.Status)
	}
	if v.Block {
		t.Fatal("无声明时的不健康只能作建议，不得阻断")
	}
	if len(v.QualificationCodes) != 1 || v.QualificationCodes[0] != QualDependencyUnhealthy {
		t.Fatalf("应挂建议性资格码: %v", v.QualificationCodes)
	}
	if len(v.Unhealthy) != 1 || v.Unhealthy[0] != "dep-a" {
		t.Fatalf("不健康列表不对: %v", v.Unhealthy)
	}
	if !strings.Contains(v.Reason, "未做声明") {
		t.Fatalf("建议性结论必须自己说明来源不明: %q", v.Reason)
	}
}

// --- NotProbed 与 Healthy 的区分（T01 的核心） -----------------------------

// TestGateNotProbedIsNotUnhealthy 钉住「没探 ≠ 不健康」。
//
// 三个输入只差在探测状态，结论必须可区分：
//
//	A 探了、健康      ⇒ LIVE_HEALTHY
//	B 探了、不健康    ⇒ LIVE_UNHEALTHY + 建议性资格码
//	C 一条探了健康 + 一条没探（Healthy 甚至留着 false）⇒ 仍是 LIVE_HEALTHY，
//	  但「未探测」列表里必须点名那条，原因里必须写出来
//
// C 故意把没探的那条 Healthy 设成 false：证明判据是 NotProbed，**不是** Healthy。
// 这条防的是「某个 Adapter 忘了用 NotProbedFact，Healthy 留成零值」时，
// 门禁仍然不会把「没探」栽成「不健康」。
func TestGateNotProbedIsNotUnhealthy(t *testing.T) {
	a := GateDependencies(noDecl(true, ProbedFact("dep-a", "tcp", "h:1", true, "", 1)), DependencyPolicy{})
	b := GateDependencies(noDecl(true, ProbedFact("dep-a", "tcp", "h:1", false, "", 1)), DependencyPolicy{})
	c := GateDependencies(noDecl(true,
		ProbedFact("dep-x", "tcp", "h:2", true, "", 1),
		LiveDependencyFact{
			ID: "dep-a", Kind: "tcp", Healthy: false, NotProbed: "端点未配置", ObservedAtMs: 1,
		},
	), DependencyPolicy{})

	if a.Status == b.Status {
		t.Fatalf("健康与不健康判成了同一结论: %s", a.Status)
	}
	if c.Status == b.Status {
		t.Fatalf("「没探」被当成了「不健康」（同判 %s）——这正是 T01 要修的假事实", c.Status)
	}
	if c.Status != GateLiveHealthy {
		t.Fatalf("没探的条目不参与健康判定，其余探过的都健康 ⇒ LIVE_HEALTHY，实际 %s", c.Status)
	}
	if len(c.Unhealthy) != 0 {
		t.Fatalf("没探的依赖不该进不健康列表: %v", c.Unhealthy)
	}
	if len(c.NotProbed) != 1 || c.NotProbed[0] != "dep-a" {
		t.Fatalf("应进「未探测」列表: %v", c.NotProbed)
	}
	if !strings.Contains(c.Reason, "未探测") {
		t.Fatalf("LIVE_HEALTHY 也必须点出未探测的条目（否则好消息说得比事实满）: %q", c.Reason)
	}
}

// TestFactSemanticsProbedVsUnhealthy 钉住事实层的两个访问器。
func TestFactSemanticsProbedVsUnhealthy(t *testing.T) {
	ok := ProbedFact("x", "tcp", "h:1", true, "", 1)
	bad := ProbedFact("x", "tcp", "h:1", false, "", 1)
	miss := NotProbedFact("x", "tcp", "", "未配置", 1)

	if !ok.Probed() || ok.UnhealthyNow() {
		t.Fatalf("探了且健康: Probed=true UnhealthyNow=false，实际 %v/%v", ok.Probed(), ok.UnhealthyNow())
	}
	if !bad.Probed() || !bad.UnhealthyNow() {
		t.Fatalf("探了且不健康: Probed=true UnhealthyNow=true，实际 %v/%v", bad.Probed(), bad.UnhealthyNow())
	}
	if miss.Probed() || miss.UnhealthyNow() {
		t.Fatalf("没探的既不是「探过」也不是「不健康」: Probed=%v UnhealthyNow=%v",
			miss.Probed(), miss.UnhealthyNow())
	}
	if miss.Endpoint != "" {
		t.Fatalf("没探的事实不该带猜测端点: %q", miss.Endpoint)
	}
	if miss.NotProbed == "" {
		t.Fatal("没探的事实必须说明为什么没探")
	}
	// NotProbed 非空时 Healthy 是**占位值 true**：false 这个取值被保留给
	// 「探了且不健康」这一个含义。若这里允许 false，「没配端点」与
	// 「服务挂了」在下游就长得一模一样 —— 排障方向相反的两件事。
	// 真正的安全网是上面 UnhealthyNow()==false + 门禁按 NotProbed 过滤。
	if !miss.Healthy {
		t.Fatal("NotProbed 非空时 Healthy 必须留 true（占位）：false 只能表示「探了且不健康」")
	}
}

// TestGateAllFactsNotProbedIsUnobserved 覆盖 ③ 的第三种子情况。
//
// 整体「观测过」但一条真探测都没有：不能说健康（无根据的好消息），
// 也不能说不健康（把缺省当故障）。唯一诚实的落点是「没核对」。
func TestGateAllFactsNotProbedIsUnobserved(t *testing.T) {
	v := GateDependencies(noDecl(true, notProbed("dep-a")), DependencyPolicy{})
	if v.Status != GateUnobserved {
		t.Fatalf("零条真实探测 ⇒ UNOBSERVED，实际 %s", v.Status)
	}
	if len(v.QualificationCodes) != 1 || v.QualificationCodes[0] != QualDependencyUnobserved {
		t.Fatalf("应剥夺资格: %v", v.QualificationCodes)
	}
	blocked := GateDependencies(noDecl(true, notProbed("dep-a")),
		DependencyPolicy{RequireObservable: true})
	if blocked.Status != GateBlocked || !blocked.Block {
		t.Fatalf("严格模式下应 BLOCKED，实际 %s", blocked.Status)
	}
}

// --- ④ 有声明：委托五态 ----------------------------------------------------

// TestGateDeclaredFiveStatesAreMapped 是 ④ 的映射表（决策文档 §2.4）。
func TestGateDeclaredFiveStatesAreMapped(t *testing.T) {
	cases := []struct {
		name       string
		snap       DependencySnapshot
		wantStatus GateStatus
		wantBlock  bool
		wantCode   string // 空 = 不挂资格码
	}{
		{
			name:       "一致",
			snap:       withDecl([]string{"dep-a"}, healthyProbed("dep-a")),
			wantStatus: GatePassed,
		},
		{
			name:       "缺声明项",
			snap:       withDecl([]string{"dep-a", "dep-b"}, healthyProbed("dep-a")),
			wantStatus: GateBlocked,
			wantBlock:  true,
		},
		{
			name:       "探到不健康（有声明时按环境问题处理）",
			snap:       withDecl([]string{"dep-a"}, unhealthyProbed("dep-a")),
			wantStatus: GateBlocked,
			wantBlock:  true,
		},
		{
			name:       "多出未声明项",
			snap:       withDecl([]string{"dep-a"}, healthyProbed("dep-a"), healthyProbed("dep-b")),
			wantStatus: GateDrifted,
			wantCode:   QualDependencyDrifted,
		},
		{
			name: "版本漂移",
			snap: DependencySnapshot{
				Observed:         true,
				Expected:         []string{"dep-a"},
				ExpectedVersions: map[string]string{"dep-a": "9.9.9"},
				Live: []LiveDependencyFact{
					ProbedFact("dep-a", "tcp", "h:1", true, "1.0.0", 1),
				},
			},
			wantStatus: GateDrifted,
			wantCode:   QualDependencyDrifted,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := GateDependencies(c.snap, DependencyPolicy{})
			if v.Status != c.wantStatus {
				t.Fatalf("结论期望 %s，实际 %s（%s）", c.wantStatus, v.Status, v.Reason)
			}
			if v.Block != c.wantBlock {
				t.Fatalf("Block 期望 %v，实际 %v", c.wantBlock, v.Block)
			}
			if c.wantCode == "" {
				if len(v.QualificationCodes) != 0 {
					t.Fatalf("不该挂资格码: %v", v.QualificationCodes)
				}
				return
			}
			if len(v.QualificationCodes) != 1 || v.QualificationCodes[0] != c.wantCode {
				t.Fatalf("资格码期望 [%s]，实际 %v", c.wantCode, v.QualificationCodes)
			}
		})
	}
}

// TestGatePartiallyUnprobedDoesNotDisqualify 是 ④ 里最重要的一条。
//
// 声明了两条、只核对了一条：结论必须是 PARTIALLY_UNPROBED 且**不剥夺资格**。
//
// 为什么不能按「缺失/BLOCKED」处理：每个没设某个环境变量的实验都会被阻断
// （缺陷 ② 在下沉后会造成的后果）。
// 为什么不能按 UNOBSERVED（剥夺）处理：无声明时（③）同样情形只加一句说明
// 不剥夺 —— 同一份观测不能因为「有没有声明」得出相反的资格结论。
// 为什么不能留 PASSED：剩下那条没人核对过。
func TestGatePartiallyUnprobedDoesNotDisqualify(t *testing.T) {
	v := GateDependencies(withDecl([]string{"dep-a", "dep-b"}, healthyProbed("dep-a"), notProbed("dep-b")),
		DependencyPolicy{})
	if v.Status != GatePartiallyUnprobed {
		t.Fatalf("核对了一部分 ⇒ PARTIALLY_UNPROBED，实际 %s（%s）", v.Status, v.Reason)
	}
	if v.Block {
		t.Fatal("接线缺口不该阻断整轮实验（零值策略是宽松）")
	}
	if len(v.Missing) != 0 {
		t.Fatalf("「没探」不能记成「缺失」（缺失=观测过、确实不在）: %v", v.Missing)
	}
	if len(v.Unhealthy) != 0 {
		t.Fatalf("「没探」不能记成「不健康」: %v", v.Unhealthy)
	}
	if len(v.NotProbed) != 1 || v.NotProbed[0] != "dep-b" {
		t.Fatalf("应进「未探测」列表: %v", v.NotProbed)
	}
	// 资格码必须是 PARTIALLY_UNPROBED，**不能**是 UNOBSERVED。
	// 下游 disqualifyingCodes 里 PARTIALLY_UNPROBED 登记为 false、UNOBSERVED 为 true，
	// 所以这里选错码 = 静默变成剥夺。
	if len(v.QualificationCodes) != 1 ||
		v.QualificationCodes[0] != QualDependencyPartiallyUnprobed {
		t.Fatalf("应挂建议性码 PARTIALLY_UNPROBED（UNOBSERVED 会剥夺资格）: %v", v.QualificationCodes)
	}
	if !strings.Contains(v.Reason, "已核对的 1 条") || !strings.Contains(v.Reason, "未做探测") {
		t.Fatalf("原因应写清「核对了几条、另有几条没探」: %q", v.Reason)
	}
}

// TestGateAllDeclaredUnprobedIsUnobserved 守住「全部未探测」那一格。
//
// 一条都没核对过 ⇒ UNOBSERVED + 剥夺资格。这一格与上面那格只差
// comparable 是否为空，改动时最容易顺手改掉。
func TestGateAllDeclaredUnprobedIsUnobserved(t *testing.T) {
	v := GateDependencies(withDecl([]string{"dep-a"}, notProbed("dep-a")), DependencyPolicy{})
	if v.Status != GateUnobserved {
		t.Fatalf("声明的依赖全部没探 ⇒ UNOBSERVED，实际 %s（%s）", v.Status, v.Reason)
	}
	if v.Block {
		t.Fatal("零值策略是宽松：UNOBSERVED 不阻断")
	}
	if len(v.QualificationCodes) != 1 || v.QualificationCodes[0] != QualDependencyUnobserved {
		t.Fatalf("全未探测应剥夺资格: %v", v.QualificationCodes)
	}
	if !strings.Contains(v.Reason, "全部未做探测") {
		t.Fatalf("原因应说明是一条都没核对: %q", v.Reason)
	}
}

// TestGatePartiallyUnprobedAlignsWithUndeclared 钉住「④ 与 ③ 一致」这条不变量。
//
// 同一份观测（一条探过健康 + 一条没探）：
//
//	无声明 ⇒ LIVE_HEALTHY，不挂任何剥夺码
//	有声明 ⇒ PARTIALLY_UNPROBED，只挂非剥夺码
//
// 两者都不剥夺。若哪天 ④ 改回剥夺，这条会红 —— 而「声明反而被惩罚」
// 正是这种倒退的临床表现。
func TestGatePartiallyUnprobedAlignsWithUndeclared(t *testing.T) {
	live := []LiveDependencyFact{healthyProbed("dep-a"), notProbed("dep-b")}
	undeclared := GateDependencies(noDecl(true, live...), DependencyPolicy{})
	declared := GateDependencies(withDecl([]string{"dep-a", "dep-b"}, live...), DependencyPolicy{})

	if undeclared.Status != GateLiveHealthy {
		t.Fatalf("无声明时应 LIVE_HEALTHY，实际 %s", undeclared.Status)
	}
	if declared.Status != GatePartiallyUnprobed {
		t.Fatalf("有声明时应 PARTIALLY_UNPROBED，实际 %s", declared.Status)
	}
	// 两份结论都不得出现剥夺码；也不得出现阻断。
	for _, v := range []DependencyVerdict{undeclared, declared} {
		if v.Block {
			t.Fatalf("%s 不该阻断", v.Status)
		}
		for _, code := range v.QualificationCodes {
			if code == QualDependencyUnobserved || code == QualDependencyDrifted {
				t.Fatalf("%s 不该挂剥夺码 %s（声明不该让同一份观测变得更不利）",
					v.Status, code)
			}
		}
	}
}

// TestGatePartiallyUnprobedKeepsDriftCode 验证漂移与部分未探测并存时两个码都留。
//
// 漂移是硬事实且剥夺资格，比「部分未核对」更强，所以结论保留 DRIFTED，
// 但「还有一条没核对」也必须说出来 —— 否则报告读者以为核对是完整的。
func TestGatePartiallyUnprobedKeepsDriftCode(t *testing.T) {
	v := GateDependencies(withDecl([]string{"dep-a", "dep-b"},
		healthyProbed("dep-a"), healthyProbed("dep-c"), notProbed("dep-b")),
		DependencyPolicy{})
	if v.Status != GateDrifted {
		t.Fatalf("多出未声明项（dep-c）⇒ 应 DRIFTED，实际 %s（%s）", v.Status, v.Reason)
	}
	if len(v.QualificationCodes) != 2 ||
		v.QualificationCodes[0] != QualDependencyDrifted ||
		v.QualificationCodes[1] != QualDependencyPartiallyUnprobed {
		t.Fatalf("应同时挂漂移与部分未探测两个码: %v", v.QualificationCodes)
	}
	if !strings.Contains(v.Reason, "未做探测") {
		t.Fatalf("原因应提到未探测的部分: %q", v.Reason)
	}
}

// TestGateNotProbedNotesCarryReason 钉住「用户能不能自救」。
//
// 只给 ID 时用户看到「starrocks-be 未探测」，不知道要设哪个环境变量。
// 原因文字只存在于事实的 NotProbed 字段里，必须传出来。
func TestGateNotProbedNotesCarryReason(t *testing.T) {
	fact := NotProbedFact("starrocks-be", "http", "",
		"STARROCKS_BE_HTTP 未配置，无法确定 BE 端点，未做 BE 健康探测", 1)
	for _, v := range []DependencyVerdict{
		GateDependencies(noDecl(true, fact), DependencyPolicy{}),
		GateDependencies(withDecl([]string{"starrocks-be"}, fact), DependencyPolicy{}),
	} {
		if len(v.NotProbedNotes) != 1 {
			t.Fatalf("%s：应带说明文字: %v", v.Status, v.NotProbedNotes)
		}
		if !strings.Contains(v.NotProbedNotes[0], "starrocks-be") ||
			!strings.Contains(v.NotProbedNotes[0], "STARROCKS_BE_HTTP") {
			t.Fatalf("%s：说明应含 ID 与缺哪个配置: %q", v.Status, v.NotProbedNotes[0])
		}
	}
}

// TestGateStatusNeverMoreOptimisticThanCodes 钉住一条**不变量**（架构师裁决）：
//
//	Block == false 且 QualificationCodes 含任一剥夺码 ⇒ Status ∈ {DRIFTED, UNOBSERVED}
//
// 一句话：**Status 不得比 codes 更乐观**。
//
// # 为什么用不变量而不是逐个 case
//
// 逐个 case 只能守住「今天写下的那几格」；这条不变量守的是**未来新增的格子**。
// 这套设计一路在禁的形态就是「结论比事实更乐观」：
//
//	② 无声明时写成 PASSED（NO_DEPENDENCIES 才对）
//	④ 漂移时降成 PARTIALLY_UNPROBED（漂移本身剥夺，降级会让读者以为不剥夺）
//
// 而这三种退化的共同点都是「Status 看起来无害、实际数据被排除在外」。
// 由于剥夺与否**只由码决定**，Status 选错不影响正确性、只影响可读性 ——
// 所以这里没有权衡，只有「别误导」。
//
// 遍历每一格**实际可达**的组合：①（未观测 × 严格/宽松）、②（无声明零事实）、
// ③（无声明有事实：健康 / 不健康 / 全未探测 / 健康+未探测）、
// ④（rc=PASSED/DRIFTED/BLOCKED × 未探测 0/1 × 严格 0/1，以及 rc=SKIPPED 的
// 唯一可达形态「声明项全部未探测」）。
//
// ★ 名字写的是**实际走到的分支**，不是「打算覆盖的分支」：
// 一个名字声称覆盖 X、实际只走了 Y 的用例，比没有这个用例更坏 —— 它给出
// 虚假的覆盖感，与「SKIPPED 伪装成无需对账」「PASSED 伪装成核对过」同族。
//
// 因此这里**没有** ④×「rc=SKIPPED 且无未探测项」这一格：它不可达（Expected
// 非空时 `ReconcileDependencies` 不可能返回 SKIPPED，除非可比对集合为空）。
// 那一格被换成可执行的派发边界断言 `TestGateDispatchBoundaries`。
func TestGateStatusNeverMoreOptimisticThanCodes(t *testing.T) {
	type combo struct {
		name   string
		snap   DependencySnapshot
		policy DependencyPolicy
	}
	strict := DependencyPolicy{RequireObservable: true}

	// withUnverified 追加一条「已声明但未探测」的依赖（dep-z）。
	withUnverified := func(s DependencySnapshot) DependencySnapshot {
		s.Expected = append(s.Expected, "dep-z")
		s.Live = append(s.Live, notProbed("dep-z"))
		return s
	}

	// ④ 三种 rc 落点的基础快照。
	passed := withDecl([]string{"dep-a"}, healthyProbed("dep-a"))
	drifted := withDecl([]string{"dep-a"}, healthyProbed("dep-a"), healthyProbed("dep-extra"))
	blocked := withDecl([]string{"dep-a", "dep-b"}, healthyProbed("dep-a"))

	combos := []combo{
		// ① 未观测：无论有无声明都只有 UNOBSERVED（严格 ⇒ BLOCKED）。
		{"①未观测", noDecl(false), DependencyPolicy{}},
		{"①未观测+严格", noDecl(false), strict},

		// ② 无声明零事实。
		{"②无声明零事实", noDecl(true), DependencyPolicy{}},

		// ③ 无声明有事实（含第三种子情况：一条都没真探）。
		{"③无声明健康", noDecl(true, healthyProbed("dep-a")), DependencyPolicy{}},
		{"③无声明不健康", noDecl(true, unhealthyProbed("dep-a")), DependencyPolicy{}},
		{"③无声明全未探测", noDecl(true, notProbed("dep-a")), DependencyPolicy{}},
		{"③无声明健康+未探测", noDecl(true, healthyProbed("dep-a"), notProbed("dep-b")), DependencyPolicy{}},

		// ④ rc=PASSED（含部分未探测 ⇒ PARTIALLY_UNPROBED）。
		{"④PASSED 全部核对通过", passed, DependencyPolicy{}},
		{"④PASSED+部分未探测", withUnverified(passed), DependencyPolicy{}},
		{"④PASSED+部分未探测+严格", withUnverified(passed), strict},

		// ④ rc=DRIFTED（含部分未探测 ⇒ 保留 DRIFTED + 双码）。
		{"④DRIFTED", drifted, DependencyPolicy{}},
		{"④DRIFTED+部分未探测", withUnverified(drifted), DependencyPolicy{}},
		{"④DRIFTED+部分未探测+严格", withUnverified(drifted), strict},

		// ④ rc=BLOCKED（环境问题优先于严格模式与未探测）。
		{"④BLOCKED", blocked, DependencyPolicy{}},
		{"④BLOCKED+部分未探测", withUnverified(blocked), DependencyPolicy{}},
		{"④BLOCKED+部分未探测+严格", withUnverified(blocked), strict},

		// ④ rc=SKIPPED 的**唯一可达形态**：声明项全部未探测
		// （comparable 为空 ⇒ ReconcileDependencies 返回 SKIPPED ⇒ 被未探测格
		// 改写成 UNOBSERVED）。名字里写清这条路径，别让人以为 ④ 能直接出 SKIPPED。
		{"④全部未探测（rc=SKIPPED 被改写为 UNOBSERVED）",
			withDecl([]string{"dep-a", "dep-b"}, notProbed("dep-a"), notProbed("dep-b")), DependencyPolicy{}},
		{"④全部未探测+严格（BLOCKED 优先）",
			withDecl([]string{"dep-a"}, notProbed("dep-a")), strict},
	}

	for _, c := range combos {
		t.Run(c.name, func(t *testing.T) {
			v := GateDependencies(c.snap, c.policy)
			var disqualifying []string
			for _, code := range v.QualificationCodes {
				if DependencyQualificationDisqualifies(code) {
					disqualifying = append(disqualifying, code)
				}
			}
			if len(disqualifying) == 0 {
				return // 无剥夺码：Status 怎么取都谈不上「比事实乐观」
			}
			if v.Block {
				return // 阻断优先，不发生「乐观」问题
			}
			if v.Status != GateDrifted && v.Status != GateUnobserved {
				t.Fatalf("Status 比 codes 更乐观：带剥夺码 %v，结论却是 %s（%s）—— "+
					"读者会以为不剥夺，而实际数据被排除在 Pareto 外",
					disqualifying, v.Status, v.Reason)
			}
		})
	}
}

// TestGateDispatchBoundaries 把「哪个输入走哪一格」变成可执行断言（可达性守卫）。
//
// # 它守的是什么
//
// 不是某一格的结论，而是 ①②③④ 的**派发边界**：
//
//	① !Observed ⇒ 只有 UNOBSERVED / BLOCKED，与「有没有声明」无关
//	② 无声明 + 零事实 ⇒ 只有 NO_DEPENDENCIES（永不 PASSED）
//	③ 无声明 + 有事实 ⇒ 永不 PASSED、永不 NO_DEPENDENCIES
//	④ 有声明 ⇒ **永不 NO_DEPENDENCIES**
//
// 最后一条最要紧：`gateWithDeclaration` 的 `case ReconcileSkipped` 会给
// `v.Status` 赋 `GateNoDependencies`，但那一支必然随后被「全部未探测」改写成
// UNOBSERVED —— 所以 `NO_DEPENDENCIES` **不可能从 ④ 返回**。若有人照着那一支
// 写下游判断（「④ 也可能是 NO_DEPENDENCIES，那就当没依赖处理」），他会得到一个
// 永远不成立的假设；这条断言就是让那种假设立刻暴露。
//
// 派发顺序（① 必须在 ②③④ 之前）是 GateDependencies 里最容易改坏、又最难在
// review 里看出来的地方 —— 把它做成断言，比在注释里提醒有效。
//
// # 这个文件里最重要的一条
//
// `①未观测+严格 ⇒ 只有 BLOCKED`（下面第 2 个用例）。
//
// 它是把 **P1-3 的立项缺陷原样装回去**的变异体：下沉前
// `controlplane/reconcile_stage.go:155-159` 的早返回
//
//	if len(in.Expected) == 0 { out.Status = SKIPPED; return }   // ← Observed 根本没被看
//
// 就是「无声明分支排在 ① 之前」。那次早返回把「没法核对」报成了「无需核对」，
// 于是没配集群地址的实验在报告上显示为「无外部依赖，无需对账」—— 这正是
// P1-3 要修的东西本身。
//
// 所以：动这条用例之前先读这段。改坏它 = 把立项缺陷装回去，而它不会以
// 编译错误或别的测试失败的形式出现（变异测试跑一次就没了，注释留给下一个人）。
func TestGateDispatchBoundaries(t *testing.T) {
	stub := noDecl(true) // ②：观测过、无声明、零事实

	cases := []struct {
		name    string
		snap    DependencySnapshot
		policy  DependencyPolicy
		allowed []GateStatus
	}{
		{
			name:    "①未观测（有声明）⇒ 仍只报没法核对",
			snap:    DependencySnapshot{Observed: false, Expected: []string{"dep-a"}, ProbeScope: "control_plane"},
			allowed: []GateStatus{GateUnobserved},
		},
		{
			// ★ 最重要的一条：本用例 = 把 P1-3 立项缺陷
			// （`Expected` 为空时早返回 SKIPPED、`Observed` 未被检查）装回去，
			// 必须红。它守的不是一个边界，是这个模块存在的理由。
			name:    "①未观测+严格 ⇒ 只有 BLOCKED",
			snap:    noDecl(false),
			policy:  DependencyPolicy{RequireObservable: true},
			allowed: []GateStatus{GateBlocked},
		},
		{
			name:    "②无声明零事实 ⇒ 只有 NO_DEPENDENCIES（永不 PASSED）",
			snap:    stub,
			allowed: []GateStatus{GateNoDependencies},
		},
		{
			name:    "③无声明有事实 ⇒ 永不 PASSED / NO_DEPENDENCIES",
			snap:    noDecl(true, healthyProbed("dep-a")),
			allowed: []GateStatus{GateLiveHealthy},
		},
		{
			name:    "③无声明探到不健康 ⇒ 永不 PASSED / NO_DEPENDENCIES",
			snap:    noDecl(true, unhealthyProbed("dep-a")),
			allowed: []GateStatus{GateLiveUnhealthy},
		},
		{
			name:    "④有声明、声明项全部未探测 ⇒ 永不 NO_DEPENDENCIES（rc=SKIPPED 被改写）",
			snap:    withDecl([]string{"dep-a"}, notProbed("dep-a")),
			allowed: []GateStatus{GateUnobserved},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := GateDependencies(c.snap, c.policy)
			for _, want := range c.allowed {
				if v.Status == want {
					return
				}
			}
			t.Fatalf("派发边界不对：结论 %s 不在预期集合 %v 内（reason=%q）",
				v.Status, c.allowed, v.Reason)
		})
	}
}

// TestGatePartiallyUnprobedReasonStatesVerdict 钉住「核对的那部分是好的」要说出来。
//
// 「另有 1 条未做探测」单独出现时，读者会以为核对的那部分也有问题。
func TestGatePartiallyUnprobedReasonStatesVerdict(t *testing.T) {
	v := GateDependencies(withDecl([]string{"dep-a", "dep-b"}, healthyProbed("dep-a"), notProbed("dep-b")),
		DependencyPolicy{})
	if !strings.Contains(v.Reason, "均健康") {
		t.Fatalf("部分未探测的结论必须说清「核对的都健康」，否则读者以为核对部分也有问题: %q", v.Reason)
	}
}

// TestGateStrictModeAppendsReason 钉住严格模式**追加**而不是替换文案。
//
// 替换会把漂移这个硬事实从「为什么被跳过」里抹掉：机器可读字段还在，
// 但读事件的人再也看不到「是漂移导致的」。
func TestGateStrictModeAppendsReason(t *testing.T) {
	// 漂移（dep-extra 未声明）+ 部分未探测（dep-z）+ 严格模式 ⇒ BLOCKED
	snap := withDecl([]string{"dep-a", "dep-z"}, healthyProbed("dep-a"), healthyProbed("dep-extra"), notProbed("dep-z"))
	v := GateDependencies(snap, DependencyPolicy{RequireObservable: true})
	if v.Status != GateBlocked || !v.Block {
		t.Fatalf("严格模式下有未探测项 ⇒ BLOCKED，实际 %s", v.Status)
	}
	if !strings.Contains(v.Reason, "未声明的依赖") {
		t.Fatalf("严格模式的原因里丢了漂移事实（被替换而非追加）: %q", v.Reason)
	}
	if !strings.Contains(v.Reason, "未做探测") {
		t.Fatalf("原因应同时说明未探测的部分: %q", v.Reason)
	}
}

// TestGateBlockedOutranksUnverified 验证真的缺依赖时，环境问题优先。
//
// 已经确定「起不来」的时候，未探测的那一项不是更要紧的信息。
func TestGateBlockedOutranksUnverified(t *testing.T) {
	v := GateDependencies(withDecl([]string{"dep-a", "dep-b"}, notProbed("dep-a")), DependencyPolicy{})
	if v.Status != GateBlocked || !v.Block {
		t.Fatalf("dep-b 确实缺失 ⇒ 应 BLOCKED，实际 %s（%s）", v.Status, v.Reason)
	}
	if len(v.QualificationCodes) != 0 {
		t.Fatalf("BLOCKED 不挂资格码: %v", v.QualificationCodes)
	}
}

// TestGateRequireObservableBlocksUnverified 验证严格模式对「有声明却没核对」的处置。
//
// 严格是同一个开关（DependencyPolicy.RequireObservable），
// ① / ③ / ④ 都必须在它下面一致地升级成 BLOCKED。
func TestGateRequireObservableBlocksUnverified(t *testing.T) {
	cases := []struct {
		name string
		snap DependencySnapshot
	}{
		{"全部未探测", withDecl([]string{"dep-a"}, notProbed("dep-a"))},
		{"部分未探测", withDecl([]string{"dep-a", "dep-b"}, healthyProbed("dep-a"), notProbed("dep-b"))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := GateDependencies(c.snap, DependencyPolicy{RequireObservable: true})
			if v.Status != GateBlocked || !v.Block {
				t.Fatalf("严格模式下有声明却没核对 ⇒ BLOCKED，实际 %s Block=%v", v.Status, v.Block)
			}
			if len(v.QualificationCodes) != 0 {
				t.Fatalf("BLOCKED 不挂资格码: %v", v.QualificationCodes)
			}
		})
	}
}

// --- 指纹 ------------------------------------------------------------------

// TestLiveFactsHashSeparatesProbedFromNotProbed 钉住 schema v2。
//
// v1 里没有 not_probed：「探了且健康」与「没探」算出同一个指纹，
// 而这两种状态排障方向相反 —— 指纹必须能分开。
func TestLiveFactsHashSeparatesProbedFromNotProbed(t *testing.T) {
	probed := LiveFactsHash([]LiveDependencyFact{ProbedFact("dep-a", "tcp", "", true, "", 1)})
	unprobed := LiveFactsHash([]LiveDependencyFact{NotProbedFact("dep-a", "tcp", "", "未配置", 1)})
	if probed == "" || unprobed == "" {
		t.Fatal("指纹为空")
	}
	if probed == unprobed {
		t.Fatal("「探了且健康」与「没探」算出同一指纹：v1 的缺陷没修（schema 应升到 v2）")
	}
}

// TestLiveFactsHashStableWithNotProbed 验证新字段不破坏顺序无关性。
func TestLiveFactsHashStableWithNotProbed(t *testing.T) {
	a := ProbedFact("dep-a", "tcp", "h:1", true, "", 1)
	b := NotProbedFact("dep-b", "http", "", "未配置", 1)
	if LiveFactsHash([]LiveDependencyFact{a, b}) != LiveFactsHash([]LiveDependencyFact{b, a}) {
		t.Fatal("加入 NotProbed 后排序不再覆盖全部字段（同一批事实两个指纹）")
	}
}

// TestGateCarriesFactHashAndProbeScope 验证结论带指纹与观测视角。
//
// ProbeScope 是 R4 的机器可读形式：分布式分发时测量在 worker 上，
// 而门禁探的是控制面的网络路径 —— 这件事必须能写进事件文案。
func TestGateCarriesFactHashAndProbeScope(t *testing.T) {
	snap := withDecl([]string{"dep-a"}, healthyProbed("dep-a"))
	v := GateDependencies(snap, DependencyPolicy{})
	if v.FactHash == "" {
		t.Fatal("结论应带事实指纹（它是「依赖长什么样」的唯一证据）")
	}
	if v.ProbeScope != "control_plane" {
		t.Fatalf("观测视角应原样带出，实际 %q", v.ProbeScope)
	}
}

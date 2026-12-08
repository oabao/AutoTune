package optimizer

import (
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件是 P1-3 T03 的**Core 不变量**部分：门禁结论 → 资格限定 → Pareto 前沿筛选。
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
// # P1c：本文件已按规格 §3.4 原地拆成两半
//
// 留下（本文件）—— 三条**零 Adapter** 的用例，纯 Core 不变量：
//
//	TestBlockedProducesNoQualification        直接构造 DependencySnapshot 字面量，零 Adapter
//	TestCandidateDependencyBlockedSaysNotMeasured  纯文案断言，零 Adapter
//	TestBothExecutionPathsUseSharedMapping    读 engine.go / ../agent/agent.go 源码的结构守卫
//
// 迁出 → `tests/optimizerwiring/dependency_gate_test.go` —— 8 条必须有真实 Adapter
// 才能成立的用例（真实 ApplyConfiguration / 真实 TCP 监听 / 真实工程骨架）及其夹具。
//
// **为什么结构守卫必须留原地**：它的判据是**相对路径**（`engine.go`、`../agent/agent.go`）。
// 迁到 `tests/` 就得改成 `../../internal/optimizer/engine.go` —— 那会把一个「盯着 Core
// 源码同包邻居」的守卫变成盯外部路径的守卫，语义漂移。它是唯一能覆盖全场景的那道
// （详见其自身注释），不能在搬迁中被弱化。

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
//
// ★ 本守卫证明的是**接线存在**，不是**接线生效**。
// `DependencyQualifications(...)` 被调用而返回值被丢弃，本测试仍然绿。
// 所以它**不能**替代行为断言：生效性由 optimizer 侧的前沿/资格测试
// （`tests/optimizerwiring` 的 `TestPartiallyUnprobedKeepsCandidateInFront` /
// `TestUnobservedKeepsFactsButDropsFromFront`）
// 与 agent 侧的 `TestUnobservedQualificationReachesAgentReport` 负责。
//
// 记这条是因为本守卫的第一版就是假绿：只检查「有没有调用共享函数」时，
// 把附挂改成自己拼装（变异 M-dup）仍然通过 —— 基线期那一处调用让断言为真。
// 修法是加禁令（`Qualification{Code:`），不是让读者以为它证明了更多。
//
// ★ **不要以「行为测试已覆盖」为由删除本守卫。** 它是唯一能覆盖全场景的那道：
//
//	两处映射的来源不同 —— baseQuals 来自**基线期** verdict，
//	候选期映射来自**候选期** verdict。行为测试的夹具恰好让基线期也带码
//	（同为 UNOBSERVED），所以把候选期那处换掉仍然绿 —— 那是「不可区分」，
//	不是「已覆盖」。
//	若基线期 PASSED（无码）而候选期 DRIFTED，候选期映射就是唯一来源，
//	行为测试能抓到；但当前夹具没覆盖那个组合。
//
// 也就是说：结构守卫覆盖全部场景，行为测试覆盖部分场景。
// 「行为测试绿了所以结构守卫多余」是反的结论 —— 那正是本守卫存在的理由。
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

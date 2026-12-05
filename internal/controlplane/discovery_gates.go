package controlplane

import (
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ①-A 节点 10-11：测试/Benchmark/正确性发现、回滚恢复清理发现。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 10-11
//
// 这两个节点与 6-9 的区别：它们包含**硬门禁**，缺失立即阻断。
//
// 为什么必须在这里阻断，不留给后续节点：
//
//	没有正确性：无法判断候选是否改变了程序行为。
//	  一个「快了 3 倍」但输出错误的候选会被当成优化成果 ——
//	  这是平台最不能犯的错，比优化没效果严重得多。
//
//	没有回滚：候选一旦应用就无法恢复。
//	  程序可能已进入不可用状态，而平台没能力拉回来 ——
//	  直接违约「安全优先」。

// 门禁相关错误码。
const (
	// CodeMissingBenchmark 表示缺少 Benchmark 能力。
	CodeMissingBenchmark = "BLOCKED_MISSING_BENCHMARK"
	// CodeMissingRestore 表示只有清理没有恢复。
	CodeMissingRestore = "BLOCKED_MISSING_RESTORE"
	// CodeMissingCleanup 表示缺少清理能力。
	CodeMissingCleanup = "BLOCKED_MISSING_CLEANUP"
	// CodeTestsPrereq 表示前序发现缺失。
	CodeTestsPrereq = "TESTS_DISCOVERY_PREREQ_MISSING"
)

// TestCapability 是一项测试能力。
type TestCapability struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	// Kind 如 unit / integration / golden / contract。
	Kind string `json:"kind"`
}

// BenchmarkCapability 是一项 Benchmark 能力。
type BenchmarkCapability struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	// Metric 是指标名（如 ops_per_sec / p99_ms）。
	Metric string `json:"metric"`
	// HigherIsBetter 表示指标越大越好。
	//
	// 必须显式声明：延迟是越小越好，吞吐是越大越好。
	// 靠指标名猜（含 "latency" 就当越小越好）在自定义指标上必错，
	// 而方向搞反会让优化器朝着**变差**的方向走。
	HigherIsBetter bool `json:"higher_is_better"`
}

// TestDiscovery 是节点 10 的产出。
type TestDiscovery struct {
	Fact       DiscoveryFact         `json:"fact"`
	Tests      []TestCapability      `json:"tests,omitempty"`
	Benchmarks []BenchmarkCapability `json:"benchmarks,omitempty"`
}

// RollbackCapability 是回滚能力。
type RollbackCapability struct {
	// Kind 如 version-pin / snapshot / git-revert。
	Kind    string `json:"kind"`
	Command string `json:"command"`
}

// RestoreCapability 是恢复能力。
//
// 与回滚的区别（这条区分很关键）：
//
//	回滚：把「程序本体的变更」撤销（换回旧版本、还原文件）
//	恢复：把「程序运行状态」拉回可用（重启、重建连接、清脏数据）
//
// 两者都需要：换回旧版本后若进程还在跑坏的那份内存状态，
// 服务依然不可用。
type RestoreCapability struct {
	Kind    string `json:"kind"`
	Target  string `json:"target,omitempty"`
	Command string `json:"command"`
}

// CleanupCapability 是清理能力。
type CleanupCapability struct {
	Command string `json:"command"`
	// Scope 是清理范围（如 build-artifacts / temp-files）。
	Scope string `json:"scope"`
}

// RollbackDiscovery 是节点 11 的产出。
type RollbackDiscovery struct {
	Fact     DiscoveryFact        `json:"fact"`
	Rollback *RollbackCapability  `json:"rollback,omitempty"`
	Restore  *RestoreCapability   `json:"restore,omitempty"`
	Cleanup  *CleanupCapability   `json:"cleanup,omitempty"`
}

// ============================================================
// 节点 10：发现测试、Benchmark 和正确性能力
// ============================================================

// DiscoverTestsInput 是节点 10 的输入。
type DiscoverTestsInput struct {
	DeclaredCorrectness adapter.CorrectnessMode `json:"declared_correctness"`
	ObservedCorrectness adapter.CorrectnessMode `json:"observed_correctness"`
	Tests               []TestCapability        `json:"tests,omitempty"`
	Benchmarks          []BenchmarkCapability   `json:"benchmarks,omitempty"`
	Evidence            []EvidenceRef           `json:"evidence,omitempty"`
}

// DiscoverTestsOutput 是节点 10 的产出。
type DiscoverTestsOutput struct {
	Tests    TestDiscovery      `json:"tests"`
	Blockers []DiscoveryBlocker `json:"blockers,omitempty"`
}

// runDiscoverTestsNode 是节点 10 的执行器。
func runDiscoverTestsNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_TESTS_INPUT_MISSING",
			Reason: "发现测试能力节点缺少输入",
		}, fmt.Errorf("发现测试能力节点缺少输入")
	}

	in, ok := input.Payload.(*DiscoverTestsInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_TESTS_INPUT_TYPE",
			Reason: "发现测试能力节点输入类型错误：期望 *DiscoverTestsInput",
		}, fmt.Errorf("发现测试能力节点输入类型错误")
	}

	// 前序约束：必须已完成依赖发现（节点 9）。
	//
	// 测试能力往往与外部依赖绑定（集成测试要连队列、数据库）。
	// 依赖未确认就测「测试能不能跑」，跑出来的失败可能只是依赖没起，
	// 会被误判为「测试能力缺失」。
	if input.Context == nil || input.Context.Discovery == nil ||
		input.Context.Discovery.Dependency.Status == "" {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeTestsPrereq,
			Reason: "未完成依赖发现（节点 9）：测试能力可能依赖外部服务，结论会被依赖状态污染",
		}, fmt.Errorf("未完成依赖发现，不可发现测试能力")
	}

	declared := normalizeMode(string(in.DeclaredCorrectness))
	observed := normalizeMode(string(in.ObservedCorrectness))

	fact := arbitrate("correctness", declared, observed)
	fact.Evidence = in.Evidence

	out := DiscoverTestsOutput{}
	var blockers []DiscoveryBlocker

	// 硬门禁 1：正确性为 NONE → 立即阻断
	if fact.Effective == "NONE" {
		out.Tests = TestDiscovery{Fact: fact}
		blockers = append(blockers, DiscoveryBlocker{
			Code:   string(adapter.BlockerMissingCorrectness),
			Node:   string(AccessNodeDiscoverTests),
			Reason: "缺少正确性验证能力：无法判断候选是否改变了程序行为，任何「优化」结论都不可信",
		})
		out.Blockers = blockers
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   string(adapter.BlockerMissingCorrectness),
			Reason: "缺少正确性验证能力：无法判断候选是否改变了程序行为，任何「优化」结论都不可信",
			Output: out,
		}, fmt.Errorf("缺少正确性验证能力")
	}

	// 硬门禁 2：没有 Benchmark → 阻断
	//
	// 没有度量就没有「改进」这个概念本身。
	if len(in.Benchmarks) == 0 {
		out.Tests = TestDiscovery{Fact: fact, Tests: in.Tests}
		blockers = append(blockers, DiscoveryBlocker{
			Code:   CodeMissingBenchmark,
			Node:   string(AccessNodeDiscoverTests),
			Reason: "缺少 Benchmark 能力：没有可重复的度量，就无法判断候选是否真的改进了",
		})
		out.Blockers = blockers
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeMissingBenchmark,
			Reason: "缺少 Benchmark 能力：没有可重复的度量，就无法判断候选是否真的改进了",
			Output: out,
		}, fmt.Errorf("缺少 Benchmark 能力")
	}

	// 正确性声明了、也观测到了，但一份测试都没有 —— 证据不足
	//
	// 声明 OUTPUT_COMPARE 却说不出用哪份测试做比对，
	// 节点 18 验证正确性时无据可依。
	if len(in.Tests) == 0 {
		out.Tests = TestDiscovery{Fact: fact, Benchmarks: in.Benchmarks}
		blockers = append(blockers, DiscoveryBlocker{
			Code:   CodeDiscoveryInsufficient,
			Node:   string(AccessNodeDiscoverTests),
			Reason: "声明了正确性能力但未发现任何测试用例：节点 18 验证时无据可依",
		})
		out.Blockers = blockers
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDiscoveryInsufficient,
			Reason: "声明了正确性能力但未发现任何测试用例：节点 18 验证时无据可依",
			Output: out,
		}, fmt.Errorf("声明了正确性能力但无测试用例")
	}

	out.Tests = TestDiscovery{
		Fact:       fact,
		Tests:      in.Tests,
		Benchmarks: in.Benchmarks,
	}
	return NodeResult{Status: NodeStatusDone, Output: out}, nil
}

// ============================================================
// 节点 11：发现回滚、恢复和清理能力
// ============================================================

// DiscoverRollbackInput 是节点 11 的输入。
type DiscoverRollbackInput struct {
	DeclaredRollback adapter.RollbackMode  `json:"declared_rollback"`
	ObservedRollback adapter.RollbackMode  `json:"observed_rollback"`
	Rollback         *RollbackCapability   `json:"rollback,omitempty"`
	Restore          *RestoreCapability    `json:"restore,omitempty"`
	Cleanup          *CleanupCapability    `json:"cleanup,omitempty"`
	Evidence         []EvidenceRef         `json:"evidence,omitempty"`
}

// DiscoverRollbackOutput 是节点 11 的产出。
type DiscoverRollbackOutput struct {
	Rollback RollbackDiscovery   `json:"rollback"`
	Blockers []DiscoveryBlocker  `json:"blockers,omitempty"`
}

// runDiscoverRollbackNode 是节点 11 的执行器。
func runDiscoverRollbackNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_RB_INPUT_MISSING",
			Reason: "发现回滚能力节点缺少输入",
		}, fmt.Errorf("发现回滚能力节点缺少输入")
	}

	in, ok := input.Payload.(*DiscoverRollbackInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_RB_INPUT_TYPE",
			Reason: "发现回滚能力节点输入类型错误：期望 *DiscoverRollbackInput",
		}, fmt.Errorf("发现回滚能力节点输入类型错误")
	}

	// 前序约束：必须已完成测试/正确性发现（节点 10）。
	if input.Context == nil || input.Context.Discovery == nil ||
		input.Context.Discovery.Tests.Fact.Status == "" {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeTestsPrereq,
			Reason: "未完成测试与正确性发现（节点 10）",
		}, fmt.Errorf("未完成节点 10")
	}

	declared := normalizeMode(string(in.DeclaredRollback))
	observed := normalizeMode(string(in.ObservedRollback))

	fact := arbitrate("rollback", declared, observed)
	fact.Evidence = in.Evidence

	out := DiscoverRollbackOutput{
		Rollback: RollbackDiscovery{
			Fact:     fact,
			Rollback: in.Rollback,
			Restore:  in.Restore,
			Cleanup:  in.Cleanup,
		},
	}

	// 硬门禁 1：回滚为 NONE → 阻断
	if fact.Effective == "NONE" {
		out.Blockers = append(out.Blockers, DiscoveryBlocker{
			Code:   string(adapter.BlockerMissingRollback),
			Node:   string(AccessNodeDiscoverRollback),
			Reason: "缺少回滚能力：候选应用后无法恢复，程序可能进入不可用状态且平台无法拉回",
		})
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   string(adapter.BlockerMissingRollback),
			Reason: "缺少回滚能力：候选应用后无法恢复，程序可能进入不可用状态且平台无法拉回",
			Output: out,
		}, fmt.Errorf("缺少回滚能力")
	}

	// 硬门禁 2：缺恢复 → 阻断
	//
	// 这是最容易被放过的一条：「能删掉候选产物」看起来像有回滚能力，
	// 但清理 ≠ 恢复。只有清理意味着候选应用后程序坏了，
	// 平台只能删掉新文件，回不到那个能正常工作的旧状态。
	if in.Restore == nil {
		out.Blockers = append(out.Blockers, DiscoveryBlocker{
			Code:   CodeMissingRestore,
			Node:   string(AccessNodeDiscoverRollback),
			Reason: "缺少恢复能力：能撤销变更但无法把运行状态拉回可用（清理≠恢复）",
		})
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeMissingRestore,
			Reason: "缺少恢复能力：能撤销变更但无法把运行状态拉回可用（清理≠恢复）",
			Output: out,
		}, fmt.Errorf("缺少恢复能力")
	}

	// 硬门禁 3：缺清理 → 阻断
	//
	// 节点 20 要「验证回滚、恢复和清理」，缺清理则实验产物永久堆积。
	if in.Cleanup == nil {
		out.Blockers = append(out.Blockers, DiscoveryBlocker{
			Code:   CodeMissingCleanup,
			Node:   string(AccessNodeDiscoverRollback),
			Reason: "缺少清理能力：实验产物无法回收，磁盘会随轮次持续堆积",
		})
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeMissingCleanup,
			Reason: "缺少清理能力：实验产物无法回收，磁盘会随轮次持续堆积",
			Output: out,
		}, fmt.Errorf("缺少清理能力")
	}

	return NodeResult{Status: NodeStatusDone, Output: out}, nil
}

// hasCommand 判断能力是否有可执行命令（内部校验用）。
func hasCommand(s string) bool {
	return strings.TrimSpace(s) != ""
}

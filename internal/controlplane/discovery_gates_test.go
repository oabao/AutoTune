package controlplane

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件是 ①-A 节点 10-11（正确性/Benchmark 发现、回滚恢复清理发现）的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 10-11
//
// 节点 10-11 与前面 6-9 的区别：它们包含**硬门禁**。
//
//	节点 10：correctness=NONE → 立即阻断
//	节点 11：rollback=NONE    → 立即阻断
//
// 为什么这两项必须硬阻断，而不是留到后续节点：
//
//	没有正确性：无法判断候选是否改变了程序行为。
//	  一个「快了 3 倍」但输出错误的候选会被当成优化成果，
//	  这是平台最不能犯的错 —— 比优化没效果严重得多。
//
//	没有回滚：候选一旦应用就无法恢复。
//	  优化过程中程序可能已经进入不可用状态，
//	  而平台没有能力把它拉回来 —— 直接违约「安全优先」。

// TestDiscoverTests_CorrectnessNoneIsBlocked 验证缺正确性能力立即阻断。
func TestDiscoverTests_CorrectnessNoneIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode9(t, r)

	status, err := r.Step(AccessNodeDiscoverTests, &DiscoverTestsInput{
		DeclaredCorrectness: adapter.CorrectnessModeNone,
		ObservedCorrectness: adapter.CorrectnessModeNone,
	})
	if err == nil {
		t.Fatal("缺正确性能力应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverTests)
	if res.Code != string(adapter.BlockerMissingCorrectness) {
		t.Errorf("错误码应为 %s，实际 %s", adapter.BlockerMissingCorrectness, res.Code)
	}
}

// TestDiscoverTests_BenchmarkNoneIsBlocked 验证缺 Benchmark 能力阻断。
//
// 没有 Benchmark 就无法测量，优化无从谈起 ——
// 「改进了」这个结论本身就要求有一个可重复的度量。
func TestDiscoverTests_BenchmarkNoneIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode9(t, r)

	status, err := r.Step(AccessNodeDiscoverTests, &DiscoverTestsInput{
		DeclaredCorrectness: adapter.CorrectnessModeOutputCompare,
		ObservedCorrectness: adapter.CorrectnessModeOutputCompare,
		Benchmarks:          nil, // 没有 benchmark
	})
	if err == nil {
		t.Fatal("缺 Benchmark 能力应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverTests)
	if res.Code != CodeMissingBenchmark {
		t.Errorf("错误码应为 %s，实际 %s", CodeMissingBenchmark, res.Code)
	}
}

// TestDiscoverTests_SeparatesTestsBenchmarksCorrectness 验证三者分离记录。
//
// 混在一起会导致：只知道「有测试能力」，无法判断
// 「这个测试能不能用来判正确性」还是「只能测性能」。
// 设计文档 §2 节点 10 明确要求三者都要发现。
func TestDiscoverTests_SeparatesTestsBenchmarksCorrectness(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode9(t, r)

	status, err := r.Step(AccessNodeDiscoverTests, &DiscoverTestsInput{
		DeclaredCorrectness: adapter.CorrectnessModeOutputCompare,
		ObservedCorrectness: adapter.CorrectnessModeOutputCompare,
		Tests: []TestCapability{
			{Name: "unit", Command: "go test ./...", Kind: "unit"},
			{Name: "golden", Command: "make golden", Kind: "golden"},
		},
		Benchmarks: []BenchmarkCapability{
			{Name: "throughput", Command: "bench -mode=throughput", Metric: "ops_per_sec", HigherIsBetter: true},
			{Name: "latency", Command: "bench -mode=latency", Metric: "p99_ms", HigherIsBetter: false},
		},
	})
	if err != nil {
		t.Fatalf("节点 10 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	d := r.Context().Discovery.Tests
	if len(d.Tests) != 2 {
		t.Errorf("应记录 2 个测试能力，实际 %d", len(d.Tests))
	}
	if len(d.Benchmarks) != 2 {
		t.Errorf("应记录 2 个 benchmark 能力，实际 %d", len(d.Benchmarks))
	}
	if d.Fact.Status != DiscoveryConfirmed {
		t.Errorf("正确性状态应为 CONFIRMED，实际 %s", d.Fact.Status)
	}
}

// TestDiscoverTests_CorrectnessConflictBlocked 验证正确性声明与观测冲突时阻断。
func TestDiscoverTests_CorrectnessConflictBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode9(t, r)

	status, err := r.Step(AccessNodeDiscoverTests, &DiscoverTestsInput{
		DeclaredCorrectness: adapter.CorrectnessModeOutputCompare,
		ObservedCorrectness: adapter.CorrectnessModeNone,
		// 声明有正确性能力，但一份测试都没找到
		Tests: []TestCapability{},
	})
	if err == nil {
		t.Fatal("声明有正确性能力但未观测到证据时应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}
}

// ============================================================
// 节点 11：回滚、恢复、清理
// ============================================================

// TestDiscoverRollback_NoneIsBlocked 验证缺回滚能力阻断。
func TestDiscoverRollback_NoneIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode10(t, r)

	status, err := r.Step(AccessNodeDiscoverRollback, &DiscoverRollbackInput{
		DeclaredRollback: adapter.RollbackModeNone,
		ObservedRollback: adapter.RollbackModeNone,
	})
	if err == nil {
		t.Fatal("缺回滚能力应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverRollback)
	if res.Code != string(adapter.BlockerMissingRollback) {
		t.Errorf("错误码应为 %s，实际 %s", adapter.BlockerMissingRollback, res.Code)
	}
}

// TestDiscoverRollback_CleanupOnlyIsStillBlocked 验证只有清理没有恢复仍阻断。
//
// 这是最容易被放过的一条：
// 「能删掉候选产物」看起来像有回滚能力，但清理 ≠ 恢复。
//
//	清理：把候选建的临时文件删掉
//	恢复：把程序拉回改动前的可用状态
//
// 只有清理意味着：候选应用后程序坏了，平台只能删掉新文件，
// 但回不到那个能正常工作的旧状态 —— 服务依然不可用。
func TestDiscoverRollback_CleanupOnlyIsStillBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode10(t, r)

	status, err := r.Step(AccessNodeDiscoverRollback, &DiscoverRollbackInput{
		DeclaredRollback: adapter.RollbackModeSnapshot,
		ObservedRollback: adapter.RollbackModeSnapshot,
		Cleanup: &CleanupCapability{
			Command: "rm -rf /workspace/build/*",
			Scope:   "build-artifacts",
		},
		// 缺 Restore
	})
	if err == nil {
		t.Fatal("只有清理没有恢复应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverRollback)
	if res.Code != CodeMissingRestore {
		t.Errorf("错误码应为 %s，实际 %s", CodeMissingRestore, res.Code)
	}
}

// TestDiscoverRollback_RequiresCleanup 验证缺清理能力阻断。
//
// 节点 20 要「验证回滚、恢复和清理」，缺清理则实验产物永久堆积。
func TestDiscoverRollback_RequiresCleanup(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode10(t, r)

	status, err := r.Step(AccessNodeDiscoverRollback, &DiscoverRollbackInput{
		DeclaredRollback: adapter.RollbackModeVersioned,
		ObservedRollback: adapter.RollbackModeVersioned,
		Restore: &RestoreCapability{
			Kind:    "version-pin",
			Target:  "app:v1.2.3",
			Command: "deploy --version v1.2.3",
		},
		// 缺 Cleanup
	})
	if err == nil {
		t.Fatal("缺清理能力应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverRollback)
	if res.Code != CodeMissingCleanup {
		t.Errorf("错误码应为 %s，实际 %s", CodeMissingCleanup, res.Code)
	}
}

// TestDiscoverRollback_AllThreePresentIsDone 验证三类齐备时通过。
func TestDiscoverRollback_AllThreePresentIsDone(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode10(t, r)

	status, err := r.Step(AccessNodeDiscoverRollback, &DiscoverRollbackInput{
		DeclaredRollback: adapter.RollbackModeVersioned,
		ObservedRollback: adapter.RollbackModeVersioned,
		Rollback: &RollbackCapability{
			Kind:    "version-pin",
			Command: "deploy --version v1.2.3",
		},
		Restore: &RestoreCapability{
			Kind:    "version-pin",
			Target:  "app:v1.2.3",
			Command: "deploy --version v1.2.3",
		},
		Cleanup: &CleanupCapability{
			Command: "rm -rf /workspace/build/*",
			Scope:   "build-artifacts",
		},
	})
	if err != nil {
		t.Fatalf("三类齐备不应报错：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	d := r.Context().Discovery.Rollback
	if d.Rollback == nil || d.Restore == nil || d.Cleanup == nil {
		t.Error("三类能力必须分别记录")
	}
}

// TestDiscoverRollback_RequiresTestsDiscovery 验证前序缺失时阻断。
//
// 断言错误码而不只是「是不是 BLOCKED」：
//
//	第一版只断言 status == BLOCKED，结果删掉前置校验后测试照样通过 ——
//	因为不校验前置时节点会继续往下跑，然后被「缺恢复能力」拦住，
//	返回的也是 BLOCKED。测不出差别。
//
//	必须断言「是被前置缺失拦的」这个具体原因。
func TestDiscoverRollback_RequiresTestsDiscovery(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode9(t, r) // 只到节点 9

	status, err := r.Step(AccessNodeDiscoverRollback, &DiscoverRollbackInput{
		DeclaredRollback: adapter.RollbackModeVersioned,
		ObservedRollback: adapter.RollbackModeVersioned,
	})
	if err == nil {
		t.Fatal("未完成节点 10 时不应发现回滚能力")
	}
	if status != NodeStatusBlocked {
		t.Errorf("前序缺失应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverRollback)
	if res.Code != CodeTestsPrereq {
		t.Errorf("应因前序缺失（%s）被拦，实际 %s：可能跳过了前置校验、被其他规则拦住",
			CodeTestsPrereq, res.Code)
	}
}

// TestDiscoverRollback_BlockedPropagates 验证回滚阻断会传递给后续所有节点。
func TestDiscoverRollback_BlockedPropagates(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode10(t, r)

	_, _ = r.Step(AccessNodeDiscoverRollback, &DiscoverRollbackInput{
		DeclaredRollback: adapter.RollbackModeNone,
		ObservedRollback: adapter.RollbackModeNone,
	})

	// 后续所有节点都不可执行
	for _, id := range []AccessNodeID{
		AccessNodeVerifyBuild,
		AccessNodeVerifyCorrectness,
		AccessNodeVerifyRollback,
		AccessNodeFreezeContract,
		AccessNodeCollectBaseline,
		AccessNodeEnterEvolution,
	} {
		if r.CanProceed(id) {
			t.Errorf("回滚能力缺失后 %s 不应可执行", id)
		}
	}
}

// TestDiscoverTests_HintsCarryToBlockers 验证阻断原因进入 Blockers 汇总。
func TestDiscoverTests_HintsCarryToBlockers(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode9(t, r)

	_, _ = r.Step(AccessNodeDiscoverTests, &DiscoverTestsInput{
		DeclaredCorrectness: adapter.CorrectnessModeNone,
		ObservedCorrectness: adapter.CorrectnessModeNone,
	})

	d := r.Context().Discovery
	if d == nil || len(d.Blockers) == 0 {
		t.Fatal("阻断原因必须进入 Blockers 汇总，供后续节点与前端展示")
	}
	found := false
	for _, b := range d.Blockers {
		if strings.Contains(b.Code, "CORRECTNESS") {
			found = true
		}
	}
	if !found {
		t.Errorf("Blockers 应包含正确性缺失记录，实际 %+v", d.Blockers)
	}
}

// ============================================================
// 测试辅助
// ============================================================

// runToNode9 跑到节点 9（依赖声明为 AllowNone 的合法空）。
func runToNode9(t *testing.T, r *accessRun) {
	t.Helper()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, true)
	if _, err := r.Step(AccessNodeDiscoverParameters, &DiscoverParametersInput{
		Parameters: []ParameterFact{
			{Name: "p1", Type: "int", State: ParameterDeclared},
		},
	}); err != nil {
		t.Fatalf("节点 8 执行失败：%v", err)
	}
	if _, err := r.Step(AccessNodeDiscoverDependency, &DiscoverDependencyInput{}); err != nil {
		t.Fatalf("节点 9 执行失败：%v", err)
	}
}

// runToNode10 跑到节点 10。
func runToNode10(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode9(t, r)
	if _, err := r.Step(AccessNodeDiscoverTests, &DiscoverTestsInput{
		DeclaredCorrectness: adapter.CorrectnessModeOutputCompare,
		ObservedCorrectness: adapter.CorrectnessModeOutputCompare,
		Tests: []TestCapability{
			{Name: "unit", Command: "go test ./...", Kind: "unit"},
		},
		Benchmarks: []BenchmarkCapability{
			{Name: "throughput", Command: "bench", Metric: "ops", HigherIsBetter: true},
		},
	}); err != nil {
		t.Fatalf("节点 10 执行失败：%v", err)
	}
}

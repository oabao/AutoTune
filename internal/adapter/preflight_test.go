package adapter

import (
	"strings"
	"testing"
)

// 本文件是「能力发现预检」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2（①-A 24 节点）、§10.3
//
// 缺口：CapabilityProfile 目前只存在于 adapter 包内部，没有任何流程代码使用它。
// 前面三个 PR 做出了「判定层」：
//   - CapabilityProfile.Blockers()   → 判断能否优化
//   - CapabilityProfile.SkipStep()   → 判断哪些节点跳过
//   - ValidateAdapterCapabilities()  → 判断声明与实现是否一致
//
// 但没人调用它们。判定层不接进流程 = 等于没做。
//
// 本 PR 实现「能力发现预检」：输入一个 Adapter，输出结构化的预检结论
// （可优化 / 阻断原因 / 需跳过的节点），供 ①-A 流程编排消费。

// TestPreflightFullyCapableAdapter 钉住：能力齐全时结论为「可优化」。
func TestPreflightFullyCapableAdapter(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID: "full",
		Version:   "1.0.0",
		Type:      AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build:          BuildModeSource,
			Lifecycle:      LifecycleModeOneShot,
			Params:         ParamsModeDeclared,
			Config:         ConfigModeFile,
			Source:         SourceModeReadable,
			Workload:       WorkloadModeInputArgs,
			Correctness:    CorrectnessModeOutputCompare,
			Rollback:       RollbackModeVersioned,
			Reconciliation: ReconciliationModeNone,
		},
	}}

	r := PreflightCapabilities(a)

	if !r.CanOptimize {
		t.Errorf("能力齐全时应可优化，阻断原因：%v", r.Blockers)
	}
	if len(r.Blockers) != 0 {
		t.Errorf("不应有阻断，实际 %v", r.Blockers)
	}
	// Reconciliation=NONE → 对账节点应被跳过
	if !r.SkippedSteps[StepReconciliation] {
		t.Error("Reconciliation=NONE 时对账节点应记为跳过")
	}
	// Build=SOURCE → 构建节点不应跳过
	if r.SkippedSteps[StepBuild] {
		t.Error("Build=SOURCE 时构建节点不应跳过")
	}
}

// TestPreflightBlocksWithoutCorrectness 钉住：缺正确性必须阻断，且给出可读原因。
//
// 需求文档第 7 节必要条件第 5 条「可判断输出或行为正确」。
// 没有它，任何「优化」结论都不可信。
func TestPreflightBlocksWithoutCorrectness(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID: "no-correctness",
		Version:   "1.0.0",
		Type:      AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeSource,
			Lifecycle:   LifecycleModeOneShot,
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeNone,
			Rollback:    RollbackModeVersioned,
		},
	}}

	r := PreflightCapabilities(a)

	if r.CanOptimize {
		t.Fatal("缺正确性时不应可优化")
	}
	if len(r.Blockers) != 1 {
		t.Fatalf("应有 1 个阻断项，实际 %d：%v", len(r.Blockers), r.Blockers)
	}
	if r.Blockers[0].Code != BlockerMissingCorrectness {
		t.Errorf("阻断码 = %q，想要 %q", r.Blockers[0].Code, BlockerMissingCorrectness)
	}
}

// TestPreflightBlocksBothMissing 钉住：两项都缺时报两项（不要修一个撞一个）。
func TestPreflightBlocksBothMissing(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID: "missing-both",
		Version:   "1.0.0",
		Type:      AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build:     BuildModeSource,
			Lifecycle: LifecycleModeOneShot,
			Workload:  WorkloadModeInputArgs,
		},
	}}

	r := PreflightCapabilities(a)

	if len(r.Blockers) != 2 {
		t.Fatalf("应有 2 个阻断项，实际 %d：%v", len(r.Blockers), r.Blockers)
	}
}

// TestPreflightReportsInconsistentDeclaration 钉住：声明与实现矛盾也要报出来。
//
// 这是与 ValidateAdapterCapabilities 的衔接：预检必须包含一致性校验，
// 否则一个「声明能改源码但没实现接口」的 Adapter 会被认为可优化。
func TestPreflightReportsInconsistentDeclaration(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID: "claims-writable",
		Version:   "1.0.0",
		Type:      AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeSource,
			Lifecycle:   LifecycleModeOneShot,
			Source:      SourceModeWritable, // 声称能改源码
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare,
			Rollback:    RollbackModeVersioned,
		},
	}}

	r := PreflightCapabilities(a)

	if r.CanOptimize {
		t.Fatal("声明与实现矛盾时不应可优化")
	}
	if len(r.Errors) == 0 {
		t.Fatal("应报告一致性错误")
	}
	if !strings.Contains(r.Errors[0], "SourceOptimizationAdapter") {
		t.Errorf("错误信息应指明缺失的接口：%v", r.Errors)
	}
}

// TestPreflightNoProfileIsUnknown 钉住：未声明 Profile 时结论是「未知」而非「可优化」。
//
// 为什么必须区分：
//   - 「可优化」意味着平台向用户承诺了能力
//   - 「未知」只表示没有证据说明不能优化
//
// 把未知当可优化，等于让用户对一个可能完全不可优化的程序启动任务，
// 跑到一半才发现没有正确性能力 —— 浪费的是真实计算资源。
func TestPreflightNoProfileIsUnknown(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID:         "legacy",
		Version:           "1.0.0",
		Type:              AdapterTypeLanguage,
		CapabilityProfile: nil,
	}}

	r := PreflightCapabilities(a)

	if r.Known {
		t.Error("未声明 Profile 时 Known 应为 false")
	}
	if r.CanOptimize {
		t.Error("未声明 Profile 时不应承诺可优化")
	}
	// 但要能继续（兼容），所以不产生阻断
	if len(r.Blockers) != 0 {
		t.Errorf("未声明 Profile 时不应产生阻断，实际：%v", r.Blockers)
	}
}

// TestPreflightSkipsStepsCorrectly 钉住：跳过判定与实际能力一一对应。
func TestPreflightSkipsStepsCorrectly(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID: "artifact-oneshot",
		Version:   "1.0.0",
		Type:      AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build:          BuildModeArtifact, // 不构建
			Lifecycle:      LifecycleModeOneShot,
			Workload:       WorkloadModeFileSet,
			Correctness:    CorrectnessModeOutputCompare,
			Rollback:       RollbackModeSnapshot,
			Reconciliation: ReconciliationModeNone,
		},
	}}

	r := PreflightCapabilities(a)

	if !r.SkippedSteps[StepBuild] {
		t.Error("Build=ARTIFACT 时构建节点应跳过")
	}
	if r.SkippedSteps[StepWorkload] {
		t.Error("Workload 非 NONE 时工作负载节点不应跳过")
	}
	if !r.SkippedSteps[StepReconciliation] {
		t.Error("Reconciliation=NONE 时对账节点应跳过")
	}
}

// TestPreflightRequiresWaitReady 钉住：预检要透出「要不要等 Ready」。
//
// 这是 ①-A 编排需要的：LONG_RUNNING 必须先等就绪，ONE_SHOT 禁止等待。
func TestPreflightRequiresWaitReady(t *testing.T) {
	longRunning := &minimalAdapter{manifest: &Manifest{
		AdapterID: "long", Version: "1.0.0", Type: AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build: BuildModeSource, Lifecycle: LifecycleModeLongRunning,
			Workload:    WorkloadModeRequestStream,
			Correctness: CorrectnessModeBehavioral, Rollback: RollbackModeVersioned,
		},
	}}
	if !PreflightCapabilities(longRunning).RequiresWaitReady {
		t.Error("LONG_RUNNING 时 RequiresWaitReady 应为 true")
	}

	oneShot := &minimalAdapter{manifest: &Manifest{
		AdapterID: "one", Version: "1.0.0", Type: AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build: BuildModeSource, Lifecycle: LifecycleModeOneShot,
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare, Rollback: RollbackModeVersioned,
		},
	}}
	if PreflightCapabilities(oneShot).RequiresWaitReady {
		t.Error("ONE_SHOT 时 RequiresWaitReady 应为 false")
	}
}

// TestPreflightNilAdapter 钉住：nil Adapter 要返回明确错误，不 panic。
func TestPreflightNilAdapter(t *testing.T) {
	r := PreflightCapabilities(nil)

	if r.CanOptimize {
		t.Error("nil Adapter 不应可优化")
	}
	if len(r.Errors) == 0 {
		t.Error("nil Adapter 应报告错误")
	}
}

// TestPreflightSummary 钉住：预检结果能生成可读摘要（供前端与日志用）。
func TestPreflightSummary(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID: "sum", Version: "1.0.0", Type: AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build: BuildModeSource, Lifecycle: LifecycleModeOneShot,
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare, Rollback: RollbackModeVersioned,
		},
	}}

	s := PreflightCapabilities(a).Summary()
	if s == "" {
		t.Fatal("摘要不应为空")
	}
	if !strings.Contains(s, "可优化") {
		t.Errorf("摘要应包含结论：%q", s)
	}
}

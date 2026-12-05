package adapter

import (
	"strings"
	"testing"
)

// 本文件是 Manifest 接入 CapabilityProfile 的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §10
//
// 核心问题：Adapter 同时有两套能力声明（旧的 Capabilities []string 与新的
// CapabilityProfile），它们可以互相矛盾。例如：
//   - Capabilities 声明了 source_patch（能改源码），但 Profile 说 Source=NONE
//   - CapabilityLevel=L3（源码优化），但 Profile 说 Build=NONE（不构建）
//
// 这种矛盾不会让程序崩溃，只会让核心流程走错路径 —— 发现时已经是错误结论了。
// 因此必须在校验期显式报错。

// TestManifestProfileNilAllowed 钉住：没填 Profile 的旧 Adapter 必须继续可用。
//
// 为什么重要：项目里已有多个 Adapter，强制它们立刻填 Profile 会全部编译不过/
// 校验失败。向后兼容是硬要求（AGENTS.md 第 2 条：不得删除已有功能）。
func TestManifestProfileNilAllowed(t *testing.T) {
	m := &Manifest{
		AdapterID:  "legacy-adapter",
		Version:    "1.0.0",
		SDKVersion: "1.0",
		Type:       AdapterTypeLanguage,
		Capabilities: []string{
			CapBuild,
			CapBenchmark,
		},
		CapabilityProfile: nil, // 旧 Adapter 不填
	}

	if err := ValidateCapabilityProfile(m); err != nil {
		t.Fatalf("旧 Adapter（不填 Profile）不应校验失败：%v", err)
	}
}

// TestManifestProfileInvalidModeRejected 钉住：Profile 内部非法枚举要被拦下。
func TestManifestProfileInvalidModeRejected(t *testing.T) {
	m := &Manifest{
		AdapterID:  "bad-profile",
		Version:    "1.0.0",
		SDKVersion: "1.0",
		Type:       AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildMode("NOT_A_MODE"),
			Lifecycle:   LifecycleModeOneShot,
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare,
			Rollback:    RollbackModeVersioned,
		},
	}

	err := ValidateCapabilityProfile(m)
	if err == nil {
		t.Fatal("Profile 含非法枚举时应校验失败")
	}
	if !strings.Contains(err.Error(), "Build") {
		t.Errorf("错误信息应指明字段 Build：%v", err)
	}
}

// TestManifestProfileContradictsCapabilities 钉住：新旧两套声明冲突必须报错。
//
// 关键冲突场景：Capabilities 声明了 source_patch（能生成源码补丁），
// 但 Profile 说 Source=NONE（无源码）。这是自相矛盾：
// 没有源码怎么可能生成补丁？
//
// 如果放过这个矛盾，核心流程会按 Profile 跳过源码路径，
// 而用户以为 Source 能力可用 —— 结果就是「明明声明支持源码优化，却永远不执行」。
func TestManifestProfileContradictsCapabilities(t *testing.T) {
	m := &Manifest{
		AdapterID:  "contradictory",
		Version:    "1.0.0",
		SDKVersion: "1.0",
		Type:       AdapterTypeLanguage,
		Capabilities: []string{
			CapSourcePatch, // 声明能改源码
		},
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeSource,
			Lifecycle:   LifecycleModeOneShot,
			Source:      SourceModeNone, // 却说无源码
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare,
			Rollback:    RollbackModeVersioned,
		},
	}

	err := ValidateCapabilityProfile(m)
	if err == nil {
		t.Fatal("Capabilities 声明 source_patch 但 Profile 说 Source=NONE，应校验失败")
	}
	if !strings.Contains(err.Error(), "Source") {
		t.Errorf("错误信息应指明是 Source 能力冲突：%v", err)
	}
}

// TestManifestProfileConsistentOK 钉住：一致时校验通过。
func TestManifestProfileConsistentOK(t *testing.T) {
	m := &Manifest{
		AdapterID:       "consistent",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            AdapterTypeLanguage,
		CapabilityLevel: CapabilitySourceOptimization,
		Capabilities: []string{
			CapBuild,
			CapBenchmark,
			CapCorrectnessValidation,
			CapSourceAnalysis,
			CapSourcePatch,
		},
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeSource,
			Lifecycle:   LifecycleModeOneShot,
			Source:      SourceModeWritable,
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare,
			Rollback:    RollbackModeVersioned,
		},
	}

	if err := ValidateCapabilityProfile(m); err != nil {
		t.Fatalf("一致的声明不应校验失败：%v", err)
	}
}

// TestManifestProfileLevelContradictsBuild 钉住：能力分级与构建能力冲突。
//
// 场景：CapabilityLevel=L3（源码优化）却 Build=NONE。
// L3 的语义是「源码分析、Patch、构建、测试」，没有构建能力就不可能构成 L3。
func TestManifestProfileLevelContradictsBuild(t *testing.T) {
	m := &Manifest{
		AdapterID:       "l3-no-build",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            AdapterTypeLanguage,
		CapabilityLevel: CapabilitySourceOptimization, // L3
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeNone, // 没有构建能力
			Lifecycle:   LifecycleModeOneShot,
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare,
			Rollback:    RollbackModeVersioned,
		},
	}

	err := ValidateCapabilityProfile(m)
	if err == nil {
		t.Fatal("L3 却 Build=NONE，应校验失败")
	}
	if !strings.Contains(err.Error(), "L3") && !strings.Contains(err.Error(), "Build") {
		t.Errorf("错误信息应指明分级或 Build 冲突：%v", err)
	}
}

// TestManifestBlocksOptimizationWhenNoCorrectness 钉住：Manifest 能透出阻断信息。
//
// 这是核心流程判断「能不能进入优化」的唯一入口。
// 返回 nil 的 Profile 视为「旧 Adapter」，此时不做阻断判断（兼容），
// 但要显式说明 —— 不能静默放行。
func TestManifestBlocksOptimizationWhenNoCorrectness(t *testing.T) {
	m := &Manifest{
		AdapterID:  "no-correctness",
		Version:    "1.0.0",
		SDKVersion: "1.0",
		Type:       AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeSource,
			Lifecycle:   LifecycleModeOneShot,
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeNone, // 缺
			Rollback:    RollbackModeVersioned,
		},
	}

	blocked := m.CapabilityBlockers()
	if len(blocked) != 1 {
		t.Fatalf("期望 1 个阻断项，实际 %d：%v", len(blocked), blocked)
	}
	if blocked[0].Code != BlockerMissingCorrectness {
		t.Errorf("阻断码 = %q，想要 %q", blocked[0].Code, BlockerMissingCorrectness)
	}
}

// TestManifestCapabilityBlockersNilProfile 钉住：nil Profile 时不返回阻断也不 panic。
//
// 为什么这么设计：nil 表示「旧 Adapter 没声明分级能力」，此时平台无法判断
// 它到底能不能做优化。放行是兼容选择，但调用方必须知道这是「未知」而非「已知可优化」。
// 因此返回 nil 而不是返回一个「全部缺失」的假阻断。
func TestManifestCapabilityBlockersNilProfile(t *testing.T) {
	m := &Manifest{
		AdapterID:         "legacy",
		Version:           "1.0.0",
		SDKVersion:        "1.0",
		Type:              AdapterTypeGeneric,
		CapabilityProfile: nil,
	}

	if blocked := m.CapabilityBlockers(); blocked != nil {
		t.Errorf("nil Profile 时不应返回阻断项（应返回 nil 表示「未声明」），实际：%v", blocked)
	}

	// nil receivcer 也不能 panic
	var nilManifest *Manifest
	if blocked := nilManifest.CapabilityBlockers(); blocked != nil {
		t.Errorf("nil Manifest 时不应返回阻断项，实际：%v", blocked)
	}
}

// TestManifestEffectiveProfile 钉住：nil Profile 时返回全 NONE 的安全默认值。
//
// 核心流程用这个方法拿能力，nil 时要能安全降级，而不是到处判空。
func TestManifestEffectiveProfile(t *testing.T) {
	m := &Manifest{AdapterID: "legacy", Version: "1.0.0", Type: AdapterTypeGeneric}

	got := m.EffectiveCapabilityProfile()
	if got.EffectiveBuild() != BuildModeNone {
		t.Errorf("nil Profile 的 EffectiveBuild = %q，想要 NONE", got.EffectiveBuild())
	}
	if got.EffectiveCorrectness() != CorrectnessModeNone {
		t.Errorf("nil Profile 的 EffectiveCorrectness = %q，想要 NONE", got.EffectiveCorrectness())
	}
	if got.EffectiveRollback() != RollbackModeNone {
		t.Errorf("nil Profile 的 EffectiveRollback = %q，想要 NONE", got.EffectiveRollback())
	}
}

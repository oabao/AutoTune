package adapter

import (
	"fmt"
	"strings"
)

// 本文件实现 Manifest 与 CapabilityProfile 的交叉校验。
//
// 不做交叉校验会出什么问题——
//
// 一个 Adapter 有两套能力声明：旧的 Capabilities []string（布尔）和新的
// CapabilityProfile（分级）。它们可以互相矛盾，而且矛盾不会让程序崩溃：
//   - Capabilities 声明 source_patch（能改源码），Profile 却说 Source=NONE
//   - CapabilityLevel=L3（源码优化），Profile 却说 Build=NONE
//
// 矛盾的实际后果是「核心流程走错路径」：按 Profile 跳过源码分支，
// 而用户以为声明了源码能力。这种错误只会在最终报告里表现成
// 「明明支持源码优化却从未执行过」，排查成本极高。
// 因此必须在校验期显式报错，而不是靠运行时发现。

// ValidateCapabilityProfile 交叉校验 Manifest 与 CapabilityProfile 的一致性。
//
// 校验分三层：
//  1. Profile 内部合法性（枚举值、组合自洽性）—— 委托 CapabilityProfile.Validate
//  2. Capabilities 与 Profile 的一致性（声明了某项能力，Profile 必须非 NONE）
//  3. CapabilityLevel 与 Profile 的一致性（分级隐含了能力下限）
//
// Profile 为 nil 时直接通过：旧 Adapter 未声明分级能力，按「未知」放行。
// 这是刻意的兼容选择 —— 强制所有 Adapter 立刻填 Profile 会让现有实现全部校验失败。
func ValidateCapabilityProfile(m *Manifest) error {
	if m == nil {
		return ErrInvalidManifest
	}
	// 旧 Adapter：未声明分级能力，不做交叉校验。
	if m.CapabilityProfile == nil {
		return nil
	}

	// ---- 第 1 层：Profile 内部合法性 ----
	if err := m.CapabilityProfile.Validate(); err != nil {
		return fmt.Errorf("capability_profile 非法: %w", err)
	}

	// ---- 第 2 层：Capabilities 与 Profile 一致 ----
	// source_patch 意味着能生成源码变更，那 Source 至少得是 WRITABLE。
	// 没有可写源码却声明能打补丁，自相矛盾。
	if m.SupportsCapability(CapSourcePatch) {
		switch m.CapabilityProfile.EffectiveSource() {
		case SourceModeWritable:
			// 一致
		case SourceModeReadable:
			return fmt.Errorf(
				"能力声明矛盾: Capabilities 含 %q（生成源码补丁）但 Source=%s（只读）。"+
					"生成补丁需要可写源码，应为 %s",
				CapSourcePatch, m.CapabilityProfile.EffectiveSource(), SourceModeWritable,
			)
		default:
			return fmt.Errorf(
				"能力声明矛盾: Capabilities 含 %q（生成源码补丁）但 Source=%s（无源码）。"+
					"生成补丁需要可写源码，应为 %s",
				CapSourcePatch, m.CapabilityProfile.EffectiveSource(), SourceModeWritable,
			)
		}
	}

	// source_analysis 意味着能读源码，Source 至少得是 READABLE。
	if m.SupportsCapability(CapSourceAnalysis) {
		if m.CapabilityProfile.EffectiveSource() == SourceModeNone {
			return fmt.Errorf(
				"能力声明矛盾: Capabilities 含 %q（源码分析）但 Source=NONE（无源码）",
				CapSourceAnalysis,
			)
		}
	}

	// correctness_validation 意味着有正确性能力。
	if m.SupportsCapability(CapCorrectnessValidation) {
		if m.CapabilityProfile.EffectiveCorrectness() == CorrectnessModeNone {
			return fmt.Errorf(
				"能力声明矛盾: Capabilities 含 %q 但 Correctness=NONE",
				CapCorrectnessValidation,
			)
		}
	}

	// build 意味着有构建能力。
	if m.SupportsCapability(CapBuild) {
		if m.CapabilityProfile.EffectiveBuild() == BuildModeNone {
			return fmt.Errorf(
				"能力声明矛盾: Capabilities 含 %q 但 Build=NONE",
				CapBuild,
			)
		}
	}

	// ---- 第 3 层：CapabilityLevel 隐含的能力下限 ----
	// L3 的定义是「源码分析、Patch、构建、测试」，没有构建就不构成 L3。
	if m.CapabilityLevel == CapabilitySourceOptimization {
		if m.CapabilityProfile.EffectiveBuild() == BuildModeNone {
			return fmt.Errorf(
				"能力分级矛盾: CapabilityLevel=L3（源码优化）但 Build=NONE。" +
					"L3 定义包含构建能力，不构成为 L3",
			)
		}
	}

	return nil
}

// CapabilityBlockers 返回导致「不可进入优化」的能力缺失。
//
// nil Profile 返回 nil（表示「未知」，而非「已知全部缺失」）。
// 这个区分很重要：
//   - 返回 nil  → 旧 Adapter 未声明，平台按兼容放行，但在报告中须标注「能力未声明」
//   - 返回非空  → 明确的能力缺失，必须阻断
//
// 如果把 nil 当成「全部缺失」返回假阻断，现有 Adapter 会全部无法优化。
func (m *Manifest) CapabilityBlockers() []Blocker {
	if m == nil || m.CapabilityProfile == nil {
		return nil
	}
	return m.CapabilityProfile.Blockers()
}

// EffectiveCapabilityProfile 返回可安全使用的 Profile。
//
// nil Profile 时返回零值（全 NONE），让调用方无需判空。
// 注意：返回全 NONE 不等于「不能优化」—— 是否需要阻断仍由 CapabilityBlockers
// 判断（nil 时返回 nil，即不阻断）。两者的语义分工：
//   - EffectiveCapabilityProfile：拿能力位做路径决策，nil 降级为 NONE（跳过节点）
//   - CapabilityBlockers：判断是否阻断，nil 时不阻断（兼容旧 Adapter）
func (m *Manifest) EffectiveCapabilityProfile() CapabilityProfile {
	if m == nil || m.CapabilityProfile == nil {
		return CapabilityProfile{}
	}
	return *m.CapabilityProfile
}

// CapabilityProfileSummary 返回可读的能力摘要（供前端展示与日志）。
func (m *Manifest) CapabilityProfileSummary() string {
	if m == nil || m.CapabilityProfile == nil {
		return "未声明分级能力"
	}
	p := *m.CapabilityProfile
	parts := []string{
		"build=" + string(p.EffectiveBuild()),
		"lifecycle=" + string(p.EffectiveLifecycle()),
		"workload=" + string(p.EffectiveWorkload()),
		"correctness=" + string(p.EffectiveCorrectness()),
		"rollback=" + string(p.EffectiveRollback()),
	}
	return strings.Join(parts, " ")
}

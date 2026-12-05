package adapter

import (
	"fmt"
)

// 本文件实现「能力声明 ↔ 接口实现」的统一校验入口。
//
// 设计依据：docs/design/evolution-core-flow-design.md §10
//
// 解决什么问题——
//
// 一个 Adapter 有三处能力信息，此前彼此没有校验：
//  1. Manifest.Capabilities  —— 声明支持哪些能力模型
//  2. Manifest.CapabilityProfile —— 这些能力做到什么程度
//  3. 实际实现的 Go 接口        —— 到底有没有那个方法
//
// 三者可以完全矛盾。最危险的组合：Profile 声明 Source=WRITABLE（能改源码），
// 但 Adapter 没实现 SourceOptimizationAdapter。核心流程按声明去调 ParseSource，
// 撞上 nil 接口或 panic —— 这类错误往往在任务跑到一半才暴露，
// 那时已经烧掉大量实验预算。
//
// 因此校验必须在注册期执行，不能等运行时。

// MatrixEntry 是一条「能力 → 必需接口」映射。
//
// Reason 不是可选的装饰：如果只写「WRITABLE 需要 SourceOptimizationAdapter」，
// 后来维护者看到某个 Adapter 因此校验失败，会不知道这条约束从哪来，
// 最可能的反应是放宽校验而不是补实现 —— 那就把安全约束拆掉了。
type MatrixEntry struct {
	// CapabilityField 是能力字段名（如 "Source"、"Build"）。
	CapabilityField string
	// Mode 是触发该要求的具体取值（如 "WRITABLE"）。
	Mode string
	// RequiredInterface 是必须实现的接口名（空表示无强制接口）。
	RequiredInterface string
	// Reason 解释为什么这项能力需要这个接口。
	Reason string
}

// CapabilityInterfaceMatrix 返回「能力 → 必需接口」映射表。
//
// 这是该约束的唯一真相来源。测试 TestCapabilityMatrixTable 校验它完备，
// 防止将来加了新能力位却忘了加接口要求。
//
// 注意：只有「声明了某项能力却做不到」才是问题。因此矩阵只收录
// 「语义上必须有对应实现」的能力位，不收录「可选增强」。
func CapabilityInterfaceMatrix() []MatrixEntry {
	return []MatrixEntry{
		{
			CapabilityField:   "Source",
			Mode:              string(SourceModeWritable),
			RequiredInterface: "SourceOptimizationAdapter",
			Reason: "声明可写源码意味着核心流程会调用 ParseSource / AnalyzeSource / " +
				"ApplyPatch / RunTests 等方法；不实现该接口会在源码优化阶段拿到 " +
				"nil 接口或 panic，而此时实验预算已被消耗",
		},
		{
			// 分布式优化不是 Profile 的分级能力位，而是 Capabilities 里的布尔能力。
			// 因此这里用 Capabilities 判定（见 validateByCapabilityList），
			// CapabilityField 填特殊值 "Capabilities" 表示走能力列表查。
			CapabilityField:   capabilityFieldCapabilities,
			Mode:              CapDistributedOptimization,
			RequiredInterface: "DistributedSystemAdapter",
			Reason: "声明分布式优化必需能感知多节点拓扑与跨组件依赖（D03 §3.5）；" +
				"不实现该接口时核心流程只能按单机处理，会漏掉跨节点干扰，" +
				"得出的优化结论在生产拓扑下不成立",
		},
	}
}

// capabilityFieldCapabilities 是特殊字段名：表示该矩阵条目按
// Manifest.Capabilities []string 判定，而不是按 CapabilityProfile 的某个分级位。
//
// 为什么需要这个区分：有些能力只有「有/无」语义，没有程度分级
// （分布式优化就是如此 —— 不存在「半个分布式」）。把它们硬塞进
// CapabilityProfile 会让能力模型变复杂且语义含糊。
const capabilityFieldCapabilities = "Capabilities"

// ValidateAdapterCapabilities 统一校验 Adapter 的能力声明与接口实现。
//
// 校验顺序（顺序即语义，错误信息会由此决定指向哪个方向）：
//  1. Manifest 是否存在
//  2. Profile 与 Capabilities 是否一致（复用 PR #30 的交叉校验）
//  3. 能力位是否都有对应的接口实现
//
// 未声明 Profile 的旧 Adapter 在第 2 步就通过（ValidateCapabilityProfile 对 nil
// 直接返回 nil），第 3 步无能力位可查 —— 因此整体通过。这是刻意的兼容选择。
func ValidateAdapterCapabilities(a Adapter) error {
	if a == nil {
		return fmt.Errorf("adapter 为 nil")
	}

	m := a.Describe()
	if m == nil {
		return fmt.Errorf("adapter %T 的 Describe() 返回 nil Manifest", a)
	}

	// 第 1 步：Profile 与 Capabilities 一致性（PR #30 已有逻辑）
	if err := ValidateCapabilityProfile(m); err != nil {
		return err
	}

	// 第 2 步：能力位 ↔ 接口实现
	//
	// 注意：这里不能因为 Profile 为 nil 就整体跳过。
	// Capabilities 列表里的布尔能力（如 distributed_optimization）与 Profile 无关，
	// 旧 Adapter 也声明了它们，同样需要校验接口实现 —— 否则一个只声明了
	// distributed 能力却没实现接口的老 Adapter 依然能注册通过。

	for _, entry := range CapabilityInterfaceMatrix() {
		if !matchesMatrixEntry(m, entry) {
			continue
		}
		if entry.RequiredInterface == "" {
			continue
		}
		if !implementsNamedInterface(a, entry.RequiredInterface) {
			return fmt.Errorf(
				"能力声明与实现不一致: %s=%s 要求实现 %s，但 adapter %q 未实现。原因: %s",
				entry.CapabilityField, entry.Mode, entry.RequiredInterface,
				m.AdapterID, entry.Reason,
			)
		}
	}

	return nil
}

// matchesMatrixEntry 判断 Adapter 是否命中了某个矩阵条目。
//
// 分两种情况：
//   - CapabilityField == "Capabilities"：按 Manifest.Capabilities 列表查（布尔能力）
//   - 其他：按 CapabilityProfile 的分级位查
//
// 后者在 Profile 为 nil 时一律不命中 —— 旧 Adapter 既然没声明，
// 就不应该因为它「没实现某个接口」而注册失败。
func matchesMatrixEntry(m *Manifest, entry MatrixEntry) bool {
	if entry.CapabilityField == capabilityFieldCapabilities {
		return m.SupportsCapability(entry.Mode)
	}
	if m.CapabilityProfile == nil {
		return false
	}
	return profileMatchesMode(*m.CapabilityProfile, entry.CapabilityField, entry.Mode)
}

// profileMatchesMode 判断 Profile 的某个能力字段是否等于给定模式。
func profileMatchesMode(p CapabilityProfile, field, mode string) bool {
	switch field {
	case "Source":
		return string(p.EffectiveSource()) == mode
	case "Build":
		return string(p.EffectiveBuild()) == mode
	case "Lifecycle":
		return string(p.EffectiveLifecycle()) == mode
	case "Correctness":
		return string(p.EffectiveCorrectness()) == mode
	case "Rollback":
		return string(p.EffectiveRollback()) == mode
	case "Workload":
		return string(p.EffectiveWorkload()) == mode
	case "Reconciliation":
		return string(p.EffectiveReconciliation()) == mode
	}
	return false
}

// implementsNamedInterface 判断 Adapter 是否实现了指定名称的扩展接口。
//
// 用类型断言而非反射字符串匹配：类型断言由编译器保证，接口改名后编译失败，
// 反射字符串匹配则会在改名后静默返回 false（校验静默失效）。
func implementsNamedInterface(a Adapter, name string) bool {
	switch name {
	case "SourceOptimizationAdapter":
		_, ok := a.(SourceOptimizationAdapter)
		return ok
	case "DistributedSystemAdapter":
		_, ok := a.(DistributedSystemAdapter)
		return ok
	case "EvidenceAdapter":
		_, ok := a.(EvidenceAdapter)
		return ok
	}
	return false
}

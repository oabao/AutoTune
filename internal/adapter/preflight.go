package adapter

import (
	"fmt"
	"strings"
)

// 本文件实现「能力发现预检」：把判定层的结论整合成 ①-A 流程可直接消费的结构。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2（①-A 24 节点）、§10.3
//
// 为什么需要这一层——
//
// 前面三个 PR 做出了判定零件：
//   - CapabilityProfile.Blockers()   → 能否优化
//   - CapabilityProfile.SkipStep()   → 哪些节点跳过
//   - ValidateAdapterCapabilities()  → 声明与实现是否一致
//
// 但零件不等于流程。①-A 编排需要一次性拿到「结论 + 原因 + 跳过清单 + 要注意的事」，
// 而不是在三处各调一次再自己拼装 —— 那必然出现「某个调用点漏调了 Blockers」，
// 结果就是带着缺失能力进入优化。
//
// 预检把三处判定收成一个入口，编排侧只认一个返回值。

// PreflightResult 是能力预检结论。
type PreflightResult struct {
	// Known 表示 Adapter 是否声明了分级能力。
	//
	// false 时的语义是「未知」，不是「不能优化」：旧 Adapter 没填 Profile，
	// 平台没有依据判断。此时 CanOptimize 也必须是 false —— 未知不能当成
	// 已证明可优化，那等于向用户承诺了一个没有证据的结论。
	Known bool

	// CanOptimize 表示是否可以进入优化流程。
	//
	// 只有同时满足「Known == true」「无阻断项」「无一致性错误」才为 true。
	CanOptimize bool

	// Blockers 是硬性阻断项（缺正确性 / 缺回滚）。
	Blockers []Blocker

	// Errors 是声明与实现不一致等配置错误。
	//
	// 与 Blockers 分开：Blockers 是「这个程序确实做不到」，
	// Errors 是「这个 Adapter 写错了」。前者要换程序或补能力，
	// 后者要改 Adapter 代码 —— 处理方向完全不同。
	Errors []string

	// SkippedSteps 是需要跳过的核心流程节点。
	SkippedSteps map[Step]bool

	// RequiresWaitReady 表示执行前是否必须先等待就绪。
	RequiresWaitReady bool

	// Profile 是归一化后的能力声明（未声明时为零值）。
	Profile CapabilityProfile
}

// PreflightCapabilities 对 Adapter 做能力预检。
//
// 检查顺序（顺序即语义）：
//  1. Adapter 与 Manifest 是否有效
//  2. 声明与实现是否一致（ValidateAdapterCapabilities）
//  3. 是否存在硬性阻断（Blockers）
//  4. 计算需要跳过的节点与 waitReady 要求
//
// 第 2 步放在第 3 步之前：如果一个 Adapter 声明 Source=WRITABLE 却没实现接口，
// 它的 Profile 本身就不可信 —— 此时再去根据它算阻断/跳过清单，得到的
// 是一份基于错误前提的结论。
func PreflightCapabilities(a Adapter) PreflightResult {
	r := PreflightResult{
		SkippedSteps: map[Step]bool{},
	}

	if a == nil {
		r.Errors = append(r.Errors, "adapter 为 nil")
		return r
	}

	m := a.Describe()
	if m == nil {
		r.Errors = append(r.Errors, fmt.Sprintf("adapter %T 的 Describe() 返回 nil Manifest", a))
		return r
	}

	// 第 2 步：声明 ↔ 实现一致性
	if err := ValidateAdapterCapabilities(a); err != nil {
		r.Errors = append(r.Errors, err.Error())
	}

	// 未声明分级能力：未知，不承诺可优化，也不产生阻断（兼容旧 Adapter）。
	if m.CapabilityProfile == nil {
		return r
	}

	r.Known = true
	r.Profile = *m.CapabilityProfile

	// 第 3 步：硬性阻断
	r.Blockers = m.CapabilityProfile.Blockers()

	// 第 4 步：跳过清单与 waitReady
	for _, s := range []Step{StepBuild, StepWorkload, StepCorrectness, StepReconciliation} {
		if m.CapabilityProfile.SkipStep(s) {
			r.SkippedSteps[s] = true
		}
	}
	r.RequiresWaitReady = m.CapabilityProfile.RequiresWaitReady()

	// 只有「已知 + 无阻断 + 无配置错误」才可优化
	r.CanOptimize = r.Known && len(r.Blockers) == 0 && len(r.Errors) == 0

	return r
}

// Summary 返回可读摘要，供前端展示与日志记录。
//
// 摘要要把「阻塞原因」说清楚，而不是只说「不可优化」——
// 用户看到「不可优化」无从下手，看到「缺少正确性验证能力」才知道该做什么。
func (r PreflightResult) Summary() string {
	var b strings.Builder

	switch {
	case len(r.Errors) > 0:
		b.WriteString("不可优化（能力声明与实现不一致）：")
		b.WriteString(strings.Join(r.Errors, "；"))
	case len(r.Blockers) > 0:
		b.WriteString("不可优化（")
		for i, blk := range r.Blockers {
			if i > 0 {
				b.WriteString("；")
			}
			b.WriteString(blk.Reason)
		}
		b.WriteString("）")
	case !r.Known:
		b.WriteString("能力未知（Adapter 未声明分级能力），无法判断是否可优化")
	default:
		b.WriteString("可优化（")
		parts := []string{
			"build=" + string(r.Profile.EffectiveBuild()),
			"lifecycle=" + string(r.Profile.EffectiveLifecycle()),
			"workload=" + string(r.Profile.EffectiveWorkload()),
			"correctness=" + string(r.Profile.EffectiveCorrectness()),
			"rollback=" + string(r.Profile.EffectiveRollback()),
		}
		b.WriteString(strings.Join(parts, " "))
		b.WriteString("）")
	}

	// 追加跳过信息，让读者知道实际执行几条路径
	if len(r.SkippedSteps) > 0 {
		var skipped []string
		for _, s := range []Step{StepBuild, StepWorkload, StepCorrectness, StepReconciliation} {
			if r.SkippedSteps[s] {
				skipped = append(skipped, string(s))
			}
		}
		b.WriteString("，跳过节点：" + strings.Join(skipped, ","))
	}
	if r.RequiresWaitReady {
		b.WriteString("，需等待就绪")
	}

	return b.String()
}

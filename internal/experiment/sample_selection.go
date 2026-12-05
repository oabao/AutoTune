package experiment

import (
	"fmt"
	"strings"
)

// 本文件实现 ④-5c 的**样本选择策略**：决定哪些样本能进主统计。
//
// 依据：codex 报告 03 的结论
//
//	「预热降级目前只有标记，尚未形成剔除、分层或最小有效样本策略。
//	  若后续评价层直接把所有样本混合计算，降级标记没有实际保护作用，
//	  尤其当降级与候选特征相关时会产生系统偏差。」
//
// 标记只是必要条件，不是保护。本文件把「标记 → 实际排除」接上。
//
// 三条规则（优先级从高到低）：
//
//	① 不可用样本（Unusable）⇒ 永远排除
//	     程序崩溃那轮、正确性失败那轮不是「性能差」，是「没测到」。
//	② 预热降级样本 ⇒ 默认排除
//	     冷启动成本被计入正式指标会**系统性低估候选**，
//	     而当降级与候选特征相关时偏差不是随机噪声（加样本也消不掉）。
//	③ 冷启动首轮 ⇒ 只标记、默认不排除
//	     与降级不同：首轮偏冷是**每轮实验都存在的正常现象**。
//	     默认剔除会让 n=3 永远只剩 2 个 —— 而 2 个低于下限。
//
// 第 ② 与 ③ 的区别是本文件最容易被写错的一处：
// 两者都叫「样本可能偏冷」，但一个是异常（降级）、一个是常态（首轮）。

// StatsVerdict 是样本选择后的统计可用性判定。
type StatsVerdict string

const (
	// StatsUsable 表示主统计样本足够。
	StatsUsable StatsVerdict = "USABLE"
	// StatsNeedSupplement 表示现有样本被污染、排除后不够，**需要补采样**。
	//
	// 与「证据不足」严格区分：
	//
	//	NEEDS_SUPPLEMENT ⇒ 再跑几轮就能判（现有样本被污染，但补干净的能补上）
	//	INCONCLUSIVE     ⇒ 倾向于放弃（证据不够，别浪费时间）
	//
	// 混用会让「预热抖了一下」的候选被直接放弃。
	StatsNeedSupplement StatsVerdict = "NEEDS_SUPPLEMENT"
)

// StatsSelectionPolicy 是样本选择策略。
type StatsSelectionPolicy struct {
	// ExcludeColdStart 表示是否剔除首轮冷启动样本。
	//
	// 默认 false：首轮偏冷是常态，剔除会让 n=3 只剩 2。
	// 需要严格对比（如两组都跑 5 轮以上）时可开启。
	ExcludeColdStart bool
}

// SampleSelection 是样本选择结果。
type SampleSelection struct {
	// Primary 是进入主统计的样本。
	Primary []MetricSample
	// Excluded 是被排除的样本（供报告展示「剔了几个、为什么」）。
	Excluded []MetricSample
	// DegradedExcluded 是被排除的降级样本数。
	//
	// 必须单独计数：报告里要能说清「这轮实验剔了 2 个降级样本」，
	// 而不只是「剔了 2 个」—— 前者指向预热问题，后者指向采集问题。
	DegradedExcluded int
	// UnusableExcluded 是被排除的不可用样本数。
	UnusableExcluded int
	// ColdStartExcluded 是被排除的冷启动样本数。
	ColdStartExcluded int
	// Reason 是给人看的说明（含排除原因）。
	Reason string
}

// SelectSamplesForStats 按策略选择进主统计的样本。
//
// 不原地修改入参：调用方可能还要用原始集合做审计
// （「这一轮到底采了几个」与「几个进了统计」是两个不同的问题）。
func SelectSamplesForStats(samples []MetricSample, policy *StatsSelectionPolicy) SampleSelection {
	excludeCold := policy != nil && policy.ExcludeColdStart

	sel := SampleSelection{
		Primary:  make([]MetricSample, 0, len(samples)),
		Excluded: make([]MetricSample, 0),
	}

	for _, s := range samples {
		switch {
		case s.Unusable:
			// ① 优先级最高：不可用样本永远是「没测到」
			sel.Excluded = append(sel.Excluded, s)
			sel.UnusableExcluded++
			continue
		case s.WarmupDegraded:
			// ② 降级样本默认排除
			sel.Excluded = append(sel.Excluded, s)
			sel.DegradedExcluded++
			continue
		case excludeCold && s.ColdStart:
			// ③ 只在显式要求时排除
			sel.Excluded = append(sel.Excluded, s)
			sel.ColdStartExcluded++
			continue
		}
		sel.Primary = append(sel.Primary, s)
	}

	sel.Reason = buildSelectionReason(sel)
	return sel
}

// buildSelectionReason 生成人类可读的排除说明。
//
// 措辞刻意区分「降级」与「冷启动」：
// 看到「预热降级」要想到查预热，看到「首轮冷启动」要想到
// 「这是正常的，你开了严格对比」。
func buildSelectionReason(sel SampleSelection) string {
	if len(sel.Excluded) == 0 {
		return ""
	}
	var parts []string
	if sel.DegradedExcluded > 0 {
		parts = append(parts, fmt.Sprintf("预热降级 %d 个", sel.DegradedExcluded))
	}
	if sel.UnusableExcluded > 0 {
		parts = append(parts, fmt.Sprintf("不可用 %d 个", sel.UnusableExcluded))
	}
	if sel.ColdStartExcluded > 0 {
		parts = append(parts, fmt.Sprintf("首轮冷启动 %d 个", sel.ColdStartExcluded))
	}
	return "已排除样本：" + strings.Join(parts, "，")
}

// Verdict 判断主统计样本是否足够。
//
// minRequired 是最低样本数（通常传 MinRepeats）。
//
// 不足时的归因很重要：如果不足**主要因为降级排除**，判
// NEEDS_SUPPLEMENT（补采样就能解决）；否则也判
// NEEDS_SUPPLEMENT —— 因为「采集端坏了」与「样本不够」都
// 应该先补一次，而不是直接判证据不足。
//
// 为什么不在样本不足时直接判 INCONCLUSIVE：
// 那是「跑了足够多轮但结论不显著」的语义。用它表示
// 「样本根本不够」，会让上层误以为「这个候选效果不明显」。
func (sel SampleSelection) Verdict(minRequired int) StatsVerdict {
	if len(sel.Primary) >= minRequired {
		return StatsUsable
	}
	return StatsNeedSupplement
}

// SupplementReason 生成「需要补采样」的具体说明。
//
// 与 Verdict 分开：Verdict 只给判定，说明文本要给报告看，
// 两者改动节奏不同（文案会反复调，判定不会）。
func (sel SampleSelection) SupplementReason(minRequired int) string {
	if len(sel.Primary) >= minRequired {
		return ""
	}
	parts := []string{
		fmt.Sprintf("主统计样本 %d 个，低于最低 %d 个", len(sel.Primary), minRequired),
	}
	if sel.DegradedExcluded > 0 {
		parts = append(parts,
			fmt.Sprintf("其中 %d 个因预热降级被排除（补跑干净轮次即可判）", sel.DegradedExcluded))
	}
	if sel.UnusableExcluded > 0 {
		parts = append(parts,
			fmt.Sprintf("%d 个不可用样本（需查崩溃/校验失败原因）", sel.UnusableExcluded))
	}
	return strings.Join(parts, "；")
}

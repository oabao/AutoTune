package optimizer

import "fmt"

// 本文件把统计引擎（BCa / Alpha Spending）接入评价流程。
//
// 设计依据：docs/design/evolution-core-flow-design.md §7.3
//
// 接入前的状态：statistical_engine.go 实现了 BCa / Alpha Spending / BH，
// 但没有任何调用方 —— 二进制大小完全没变（37076482 → 37076482），
// Go 链接器把整段代码裁掉了。
//
// 这已经是第三次「判定层做完但没接进去」（前两次是 PreflightCapabilities
// 和 BudgetLedger）。本文件把统计引擎接到 crossValidate 上。

// DefaultAlpha 是默认显著性水平。
const DefaultAlpha = SignificanceAlpha

// DefaultBootstrapIterations 是 BCa 的重采样次数。
//
// 2000 次：BCa 的 z0 需要足够的分辨率来判断「有多少比例的重采样值
// 小于点估计」。1000 次时单次比例的分辨率为 0.001，对应 z 误差约 0.03，
// 已经会和真实偏差混淆。2000 次把误差压到约 0.015，且计算量仍可接受
// （单次评价 <10ms）。
const DefaultBootstrapIterations = 2000

// bcaSeed 固定随机种子，保证统计结果可复现。
//
// 统计结论必须可复现：同一份数据两次评价给出不同「显著/不显著」，
// 会让用户无法信任任何结论。
const bcaSeed = 0x5EED_BCA

// fillStatisticalInterval 填充 BCa 与 percentile 区间。
//
// 做法：把 base 与 cand 的原始采样值转换成「差值样本」后做 BCa。
//
// 为什么用差值而不是分别对两组做区间：
// 评价关心的是「差值是否偏离 0」，对差值直接建 CI 最直接，
// 也避免了「两个区间是否重叠」这种粗糙判据（重叠不等于不显著）。
func fillStatisticalInterval(sig *Significance, base, cand sampleGroup) {
	diffs, ok := pairedDifferences(base, cand)
	if !ok || len(diffs) < 2 {
		// 无法构造差值样本（样本不足或只有摘要统计）：
		// 不填区间，让调用方从 Decided=false 得知「无法判定」。
		return
	}

	b := newBCa(diffs, DefaultBootstrapIterations, bcaSeed)

	lo, hi := b.ConfidenceInterval(1 - DefaultAlpha)
	sig.BCaLower, sig.BCaUpper = lo, hi

	pLo, pHi := b.PercentileInterval(1 - DefaultAlpha)
	sig.PercentileLower, sig.PercentileUpper = pLo, pHi
}

// pairedDifferences 构造 base/cand 的差值样本。
//
// 两种情形：
//   - 两边都有原始采样值 → 逐个配对求差（成对比较，消除时间漂移）
//   - 只有摘要统计 → 用均值差作为单点样本（无法建 CI，返回 false）
//
// 配对时按较短长度截断：不补齐、不插值。
// 若要补齐就必须假设配对关系，而那个假设往往是错的
// （采样是按时间顺序的，前面几次的共同漂移会污染配对）。
func pairedDifferences(base, cand sampleGroup) ([]float64, bool) {
	if len(base.Values) < 2 || len(cand.Values) < 2 {
		return nil, false
	}

	n := len(base.Values)
	if len(cand.Values) < n {
		n = len(cand.Values)
	}
	if n < 2 {
		return nil, false
	}

	diffs := make([]float64, n)
	for i := 0; i < n; i++ {
		diffs[i] = cand.Values[i] - base.Values[i]
	}
	return diffs, true
}

// crossValidateWithLook 在序贯查看语义下做交叉验证。
//
// look 是「当前是第几次查看」，totalLooks 是「计划总查看次数」。
//
// 与 crossValidate 的差别只在显著性阈值：
//   - crossValidate 用固定 α（等价于只看一次）
//   - 本函数用 alpha spending 的第 look 次增量
//
// 为什么必须这么做——
//
// 搜索阶段会不断「看一眼结果决定要不要继续」。每次都用固定 95% 阈值，
// 看 7 次的实际假阳性率约为 1-(0.95)^7 ≈ 30%，远超 5%。
//
// 这正是 codex 指出的「跑得多就偶然显著」的根源。
func crossValidateWithLook(base, cand sampleGroup, look, totalLooks int) Significance {
	sig := crossValidate(base, cand)

	// 单次查看：阈值就是 α，与 crossValidate 完全一致
	if totalLooks <= 1 {
		sig.AlphaThreshold = DefaultAlpha
		return sig
	}

	if look < 1 {
		look = 1
	}
	if look > totalLooks {
		look = totalLooks
	}

	threshold := alphaSpendingIncrement(look, totalLooks, DefaultAlpha)
	if threshold <= 0 {
		threshold = DefaultAlpha
	}
	sig.AlphaThreshold = threshold

	// 用新的阈值重新判断显著性：BCa 区间按 threshold 重算
	if sig.Decided && sig.Significant {
		diffs, ok := pairedDifferences(base, cand)
		if ok && len(diffs) >= 2 {
			b := newBCa(diffs, DefaultBootstrapIterations, bcaSeed)
			lo, hi := b.ConfidenceInterval(1 - threshold)
			sig.BCaLower, sig.BCaUpper = lo, hi
			// 区间含 0 即不再显著
			if lo <= 0 && hi >= 0 {
				sig.Significant = false
				sig.Reason = fmt.Sprintf(
					"%s（序贯第 %d/%d 次查看，阈值收紧至 %.4f 后区间包含 0，不再显著）",
					sig.Reason, look, totalLooks, threshold)
			}
		}
	}

	return sig
}

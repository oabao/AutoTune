package optimizer

import "math"

// 本文件把包内的统计比较能力暴露给控制面（③ 候选轮评价）。
//
// 为什么需要这个导出入口，而不是让 controlplane 自己再实现一遍——
//
//	统计判定（BCa Bootstrap + Welch 交叉验证 + alpha spending）的语义
//	是客户拍板的（DEC-013），只能有一份实现。controlplane 复制一份时
//	必然出现两套阈值、两种口径，而报告上分不出哪条数据用的哪套。
//
// 只暴露一个函数，不暴露 sampleGroup / Significance 的内部字段：
// 调用方需要的只是「显著吗、方向如何、为什么」，不需要知道 BCa 的
// 偏差校正是怎么算的。

// CompareDistributions 比较两组原始采样是否显著不同。
//
// 返回值语义（与 DEC-013 一致）：
//
//	sig.Decided == false           样本不足或两侧方差均为 0，任何方法都给不出结论
//	sig.Decided && !sig.Significant 两法交叉验证后判不显著（不一致时取保守）
//	sig.Significant                 两法都说显著
//
// sig.Diff 是均值差点估计（cand - base），sign 表明方向。
//
// 刻意不提供 look / totalLooks 参数（序贯查看的 alpha spending）：
// ③ 的候选轮评价是**一次判定**，不是边跑边看。
// 需要序贯语义的路径（搜索期反复查看）走包内的 crossValidateWithLook。
func CompareDistributions(baseline, candidate []float64) Significance {
	return crossValidate(
		newSampleGroup("基线", baseline),
		newSampleGroup("候选", candidate),
	)
}

// newSampleGroup 从原始采样构造可检验的样本组。
//
// SD 必须按**样本**标准差（n-1 为分母）填：crossValidate 用 base.SD==0
// 且 cand.SD==0 判定「两侧方差为 0」。漏填 SD 时两组的 SD 都是 0，
// 任何输入都会被判成零方差 —— 而原因文本会写成「采样值完全相同」，
// 与事实不符，排查时会被彻底误导。
func newSampleGroup(label string, values []float64) sampleGroup {
	n := len(values)
	mean := meanOfValues(values)
	// 样本标准差（n-1 为分母）
	var sd float64
	if n >= 2 {
		var ss float64
		for _, v := range values {
			d := v - mean
			ss += d * d
		}
		sd = math.Sqrt(ss / float64(n-1))
	}
	return sampleGroup{
		Label:  label,
		N:      n,
		Mean:   mean,
		SD:     sd,
		Values: values,
	}
}

// meanOfValues 计算均值（空样本返回 0）。
func meanOfValues(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var sum float64
	for _, x := range v {
		sum += x
	}
	return sum / float64(len(v))
}

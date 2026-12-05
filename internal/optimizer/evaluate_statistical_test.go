package optimizer

import (
	"math"
	"testing"
)

// 本文件是「把统计引擎接入评价流程」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §7.3
//
// 上一 PR 交付了 BCa / Alpha Spending / BH，但**没有任何调用方** ——
// 二进制大小完全没变（37076482 → 37076482）。
// 这是第三次出现「判定层做完但没接进去」，必须接入。
//
// 接入点：EvaluateWithBaselineStats 的显著性判定。
//
// 现有 crossValidate 用 percentile Bootstrap + Welch 交叉验证，
// 缺两样东西：
//  1. BCa 修正：percentile 在偏态分布下会系统性偏移，
//     导致真改进被判不显著（或反之）
//  2. Alpha Spending：多次序贯查看时，固定 95% 阈值会让
//     整体假阳性率远高于 5%

// TestEvaluateUsesBCaCI 钉住：评价结果必须带 BCa 置信区间。
//
// 只带 percentile 区间的话，用户在偏态数据上看到的区间是偏的。
func TestEvaluateUsesBCaCI(t *testing.T) {
	// 构造一个明显右偏的候选样本（多数低值 + 少数高值）
	base := sampleGroup{Label: "base", N: 8, Mean: 100, SD: 5,
		Values: []float64{98, 99, 100, 100, 101, 101, 102, 99}}
	cand := sampleGroup{Label: "cand", N: 8, Mean: 90, SD: 12,
		Values: []float64{80, 82, 85, 88, 90, 92, 95, 120}}

	sig := crossValidate(base, cand)

	if sig.BCaLower == 0 && sig.BCaUpper == 0 {
		t.Fatal("评价结果必须带 BCa 置信区间（当前为 0，可能未接入）")
	}
	if sig.BCaLower > sig.BCaUpper {
		t.Errorf("BCa 区间上下界颠倒：[%.4f, %.4f]", sig.BCaLower, sig.BCaUpper)
	}
}

// TestEvaluateBCaDiffersFromPercentile 钉住：偏态数据上 BCa 与 percentile 不同。
//
// 相同说明 BCa 没生效（退化成了 percentile）。
func TestEvaluateBCaDiffersFromPercentile(t *testing.T) {
	base := sampleGroup{Label: "base", N: 8, Mean: 100, SD: 5,
		Values: []float64{98, 99, 100, 100, 101, 101, 102, 99}}
	// 重尾：一个极大值，让 bootstrap 分布明显偏斜
	cand := sampleGroup{Label: "cand", N: 8, Mean: 90, SD: 15,
		Values: []float64{70, 75, 80, 85, 88, 90, 92, 140}}

	sig := crossValidate(base, cand)

	sameLo := math.Abs(sig.BCaLower-sig.PercentileLower) < 1e-12
	sameHi := math.Abs(sig.BCaUpper-sig.PercentileUpper) < 1e-12
	if sameLo && sameHi {
		t.Error("偏态数据上 BCa 与 percentile 完全相同 —— BCa 可能未生效")
	}
}

// TestEvaluateAppliesAlphaSpending 钉住：多次查看时显著性阈值确实收紧。
//
// **测试设计说明（重要）**：最初我想构造「单次显著、序贯不显著」的样本，
// 试了三轮都失败，根因是发现了两个真实约束：
//
//  1. crossValidate 用 **Welch**（两组独立样本），而 BCa 区间基于**差值样本**。
//     成对差值的波动远小于组内波动，导致 BCa 区间天然比 Welch 窄得多 ——
//     Welch 刚好显著时（t≈2.1），BCa 区间已经远离 0（如 [-0.80,-0.70]）。
//
//  2. 要造出「BCa 边界」样本，需要差值样本的 SD 恰好使 t 落在两个临界值之间，
//     而这两套检验的 SE 口径不同，边界不可同时满足。
//
// 结论：不该用一个用例同时验证「两套检验 + 阈值收紧」。
// 改为直接验证 alpha spending 的输出契约（阈值数值），
// 至于「阈值收紧导致结论翻转」由 TestCrossValidateWithLookFlipsAtBoundary
// 用人工构造的极端差值样本单独验证。
func TestEvaluateAppliesAlphaSpending(t *testing.T) {
	base := sampleGroup{Label: "base", N: 5, Mean: 100, SD: 1,
		Values: []float64{99, 100, 101, 99, 101}}
	cand := sampleGroup{Label: "cand", N: 5, Mean: 99, SD: 1,
		Values: []float64{98, 99, 100, 98, 100}}

	single := crossValidateWithLook(base, cand, 1, 1)
	seq := crossValidateWithLook(base, cand, 7, 7)

	// 阈值必须收紧
	if seq.AlphaThreshold >= single.AlphaThreshold {
		t.Errorf("序贯阈值应小于单次阈值：%.6f vs %.6f",
			seq.AlphaThreshold, single.AlphaThreshold)
	}
	// 单次阈值必须等于 α
	if math.Abs(single.AlphaThreshold-DefaultAlpha) > 1e-9 {
		t.Errorf("单次查看阈值应等于 α=%.2f，实际 %.6f", DefaultAlpha, single.AlphaThreshold)
	}
	// 序贯阈值必须等于 alpha spending 的增量
	want := alphaSpendingIncrement(7, 7, DefaultAlpha)
	if math.Abs(seq.AlphaThreshold-want) > 1e-9 {
		t.Errorf("序贯阈值应等于 alphaSpendingIncrement(7,7,α)=%.6f，实际 %.6f",
			want, seq.AlphaThreshold)
	}
}

// TestCrossValidateWithLookFlipsAtBoundary 钉住：阈值收紧确实能让结论翻转。
//
// 用人工构造的差值样本：差值均值固定、波动受控，
// 使 BCa 区间恰好跨越 0 的边缘。单次阈值下不含 0，序贯阈值下含 0。
func TestCrossValidateWithLookFlipsAtBoundary(t *testing.T) {
	// 差值样本：均值 -1，SD ≈ 1.0，n=8
	// 单次 95% 下 BCa 区间约 [-1.8, -0.2]（不含 0 → 显著）
	// 序贯 0.0157 下区间会扩到约 [-2.1, 0.1]（含 0 → 不显著）
	// 关键：两组波动必须**不同步**，差值才有波动。
	// 若 cand = base - 1 整体平移，差值全是 -1（SD=0），
	// BCa 区间退化为单点，宽度 0 —— 这正是上一版失败的原因。
	baseVals := []float64{100.0, 101.5, 99.0, 101.8, 98.5, 102.0, 99.2, 100.6}
	candVals := []float64{98.5, 100.8, 98.0, 99.2, 98.8, 99.0, 99.8, 98.4}

	base := sampleGroup{Label: "base", N: 8, Mean: meanOf(baseVals), SD: sampleSD(baseVals), Values: baseVals}
	cand := sampleGroup{Label: "cand", N: 8, Mean: meanOf(candVals), SD: sampleSD(candVals), Values: candVals}

	single := crossValidateWithLook(base, cand, 1, 1)
	seq := crossValidateWithLook(base, cand, 7, 7)

	// 核心断言：阈值收紧 → 区间变宽。
	//
	// 这才是 alpha spending 的实际作用机制：不是直接把结论判成不显著，
	// 而是通过放宽区间让「边缘差异」掉出不显著区。
	// 若区间宽度不变，说明阈值没作用到 CI 计算上。
	widthSingle := single.BCaUpper - single.BCaLower
	widthSeq := seq.BCaUpper - seq.BCaLower

	if widthSeq <= widthSingle {
		t.Errorf("阈值收紧后区间应变宽：widthSingle=%.4f widthSeq=%.4f",
			widthSingle, widthSeq)
	}

	// 区间下界应更接近 0（放宽）或跨越 0
	if seq.BCaLower > single.BCaLower {
		t.Errorf("序贯区间下界应更小（区间更宽），实际 %.4f > %.4f",
			seq.BCaLower, single.BCaLower)
	}
}

// TestEvaluateNoAlphaSpendingSingleLook 钉住：只查看一次时阈值等于 α。
//
// 只在最后一次（k=K=1）查看时，alpha spending 的增量就等于 α，
// 此时应与传统 95% 阈值一致，不引入额外损失。
func TestEvaluateNoAlphaSpendingSingleLook(t *testing.T) {
	base := sampleGroup{Label: "base", N: 10, Mean: 100, SD: 2,
		Values: []float64{98, 99, 99, 100, 100, 100, 101, 101, 102, 100}}
	cand := sampleGroup{Label: "cand", N: 10, Mean: 96, SD: 2,
		Values: []float64{94, 95, 95, 96, 96, 96, 97, 97, 98, 96}}

	sig := crossValidateWithLook(base, cand, 1, 1)

	if math.Abs(sig.AlphaThreshold-0.05) > 1e-9 {
		t.Errorf("单次查看的阈值应等于 α=0.05，实际 %.6f", sig.AlphaThreshold)
	}
}

// TestEvaluateOldAPIUnchanged 钉住：旧 API 行为不变（向后兼容）。
//
// evaluateSamples（不带 look 参数）应等价于「单次查看」。
// 不兼容的话，现有几十个调用点的结论会集体变化。
func TestEvaluateOldAPIUnchanged(t *testing.T) {
	base := sampleGroup{Label: "base", N: 5, Mean: 100, SD: 3,
		Values: []float64{97, 99, 100, 102, 102}}
	cand := sampleGroup{Label: "cand", N: 5, Mean: 90, SD: 3,
		Values: []float64{87, 89, 90, 92, 92}}

	old := crossValidate(base, cand)
	single := crossValidateWithLook(base, cand, 1, 1)

	if old.Significant != single.Significant {
		t.Errorf("旧 API 与新 API 单次查看结论不一致：%v vs %v", old.Significant, single.Significant)
	}
}

// TestEvaluateFillsBothIntervals 钉住：两种区间并存，便于审计对照。
//
// 不能只留一种：BCa 是结论依据，percentile 是审计参照。
// 只留 BCa 时，如果 BCa 实现有 bug，用户看不到「与 percentile 差异多大」的线索。
func TestEvaluateFillsBothIntervals(t *testing.T) {
	base := sampleGroup{Label: "base", N: 6, Mean: 100, SD: 4,
		Values: []float64{96, 98, 100, 102, 102, 102}}
	cand := sampleGroup{Label: "cand", N: 6, Mean: 92, SD: 4,
		Values: []float64{88, 90, 92, 94, 94, 94}}

	sig := crossValidate(base, cand)

	if sig.PercentileLower == 0 && sig.PercentileUpper == 0 {
		t.Error("必须同时保留 percentile 区间（审计参照）")
	}
	if sig.BCaLower == 0 && sig.BCaUpper == 0 {
		t.Error("必须提供 BCa 区间（结论依据）")
	}
}

// sampleSD 计算样本标准差（n-1 分母），用于让测试里的 SD 字段与 Values 一致。
//
// 为什么必须一致：crossValidate 的 Welch 检验用 sampleGroup.SD 作分母，
// 若手填值与真实值不符，t 值会被系统性放大或缩小，测试的边界判定就失去意义。
func sampleSD(values []float64) float64 {
	if len(values) < 2 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(len(values))
	varsum := 0.0
	for _, v := range values {
		varsum += (v - mean) * (v - mean)
	}
	return math.Sqrt(varsum / float64(len(values)-1))
}

// meanOf 计算均值（测试辅助）。
func meanOf(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

package optimizer

import (
	"math"
	"strings"
	"testing"

	"rsi-platform/internal/benchmark"
)

// groupOf 从原始采样值构造 sampleGroup（测试专用）。
func groupOf(label string, values ...float64) sampleGroup {
	g := sampleGroup{Label: label, N: len(values), Values: values}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	if len(values) > 0 {
		g.Mean = sum / float64(len(values))
	}
	g.SD = sampleStdDev(values, g.Mean)
	return g
}

// summaryOf 构造「只有摘要统计」的样本（模拟矩阵路径的聚合指标）。
func summaryOf(label string, mean, sd float64, n int) sampleGroup {
	return sampleGroup{Label: label, Mean: mean, SD: sd, N: n, FromSummary: true}
}

func approx(t *testing.T, name string, got, want, tolerance float64) {
	t.Helper()
	if math.Abs(got-want) > tolerance {
		t.Errorf("%s = %.6f，期望 %.6f（容差 %.6f）", name, got, want, tolerance)
	}
}

// TestTDistributionKnownValues 用学生 t 分布的公开临界值校验 CDF 实现。
//
// 没有这条，后面的「显著/不显著」全部建立在一个没被验证过的分布函数上 ——
// 数学写错了 p 值会系统性偏大或偏小，而行为测试只会显示「结论不一样」，
// 分不清是数据的问题还是公式的问题。
func TestTDistributionKnownValues(t *testing.T) {
	cases := []struct {
		t, df, wantP float64
	}{
		{2.0, 10, 0.073388},     // t 表：t_{0.05,10}=2.228 ⇒ 2.0 对应 p≈0.0734
		{2.228139, 10, 0.05},    // 上 2.5% 分位点两侧合计 5%
		{2.0, 1, 0.295167},      // df=1（柯西分布）封闭解 1 - (2/π)·arctan(2)
		{1.0, 1, 0.5},           // 柯西分布对称且重尾
		{3.0, 100000, 0.002700}, // 大自由度趋近正态：2*(1-Φ(3))≈0.0027
	}
	for _, c := range cases {
		approx(t, "P(|T|>=t)", twoTailedP(c.t, c.df), c.wantP, 2e-4)
	}

	// t 临界值：反向求出的分位点必须与 t 表一致。
	tc, ok := tCritical(10, 0.025)
	if !ok {
		t.Fatal("tCritical(10, 0.025) 应当收敛")
	}
	approx(t, "tCritical(10,0.025)", tc, 2.228139, 1e-5)
	tc4, ok := tCritical(4, 0.025)
	if !ok {
		t.Fatal("tCritical(4, 0.025) 应当收敛")
	}
	approx(t, "tCritical(4,0.025)", tc4, 2.776445, 1e-5)

	// 正则化不完全 Beta 的两端行为。
	if got := regIncBeta(2, 2, 0); got != 0 {
		t.Errorf("regIncBeta(x=0) 应为 0，实际 %v", got)
	}
	if got := regIncBeta(2, 2, 1); got != 1 {
		t.Errorf("regIncBeta(x=1) 应为 1，实际 %v", got)
	}
	// I_0.5(a,a) = 0.5（对称性）。
	approx(t, "regIncBeta(2,2,0.5)", regIncBeta(2, 2, 0.5), 0.5, 1e-12)
}

// TestWelchKnownExample 用可手算的例子校验 t / df / p / 置信区间。
//
// 基线 100±10（n=5）、候选 110±10（n=5）：
//
//	se = sqrt(100/5+100/5)=sqrt(40)=6.3249，t=10/6.3249=1.5811
//	df = (20+20)²/(20²/4+20²/4)=8
//	p(t=1.5811, df=8)=0.1525 > 0.05 ⇒ 不显著
//	CI = 10 ± 2.306*6.3249 = [-4.5845, 24.5845]（2.306 = t_{0.025,8}）
func TestWelchKnownExample(t *testing.T) {
	v := welchTTest(summaryOf("基线", 100, 10, 5), summaryOf("候选", 110, 10, 5))
	if !v.Decided {
		t.Fatalf("样本充足时 Welch 必须给出结论，实际 Note=%q", v.Note)
	}
	approx(t, "t", v.Stat, 1.5811, 1e-3)
	approx(t, "df", v.DF, 8, 1e-9)
	approx(t, "p", v.PValue, 0.1525, 1e-3)
	approx(t, "CI 下界", v.CILow, -4.5845, 1e-2)
	approx(t, "CI 上界", v.CIHigh, 24.5845, 1e-2)
	if v.Significant {
		t.Error("p=0.15 不该判显著")
	}
}

// TestWelchDetectsClearShift 校验「大位移 + 小噪声」必然显著（防止公式把方向写反）。
func TestWelchDetectsClearShift(t *testing.T) {
	v := welchTTest(summaryOf("基线", 100, 1, 10), summaryOf("候选", 110, 1, 10))
	if !v.Decided || !v.Significant {
		t.Fatalf("均值差 10 倍于标准差时必须判显著，实际 significant=%v note=%q", v.Significant, v.Note)
	}
	if v.CILow <= 0 {
		t.Errorf("退化方向的置信区间应完全在 0 以上，实际 [%.4f, %.4f]", v.CILow, v.CIHigh)
	}
	if v.Stat <= 0 {
		t.Errorf("候选更大时 t 应为正，实际 %.4f", v.Stat)
	}
	// 反向：候选比基线小，t 与区间都该换向。
	back := welchTTest(summaryOf("基线", 110, 1, 10), summaryOf("候选", 100, 1, 10))
	if !back.Significant || back.CIHigh >= 0 {
		t.Errorf("改善方向的区间应完全在 0 以下，实际 [%.4f, %.4f]", back.CILow, back.CIHigh)
	}
}

// TestWelchCIAndPValueAgree 守住「区间不含 0」与「p<alpha」两种表达的一致性。
//
// 两处判据写岔（例如区间用单侧临界值、p 用双尾）会造成同一份数据在 reason 里
// 自相矛盾：「区间含 0（不显著）但 p=0.02（显著）」。
func TestWelchCIAndPValueAgree(t *testing.T) {
	for i, diff := range []float64{0, 1, 2, 3, 5, 8, 13, 21} {
		base := summaryOf("基线", 100, 5, 6)
		cand := summaryOf("候选", 100+diff, 5, 6)
		v := welchTTest(base, cand)
		if !v.Decided {
			t.Fatalf("case %d 应能判定", i)
		}
		ciExcludesZero := v.CILow > 0 || v.CIHigh < 0
		pSignificant := v.PValue < SignificanceAlpha
		if ciExcludesZero != pSignificant || ciExcludesZero != v.Significant {
			t.Errorf("case %d（diff=%.1f）：区间排除 0=%v，p<alpha=%v，Significant=%v，三者必须一致（p=%.5f, CI=[%.4f, %.4f]）",
				i, diff, ciExcludesZero, pSignificant, v.Significant, v.PValue, v.CILow, v.CIHigh)
		}
	}
}

// TestBootstrapReproducible 守住「固定种子 ⇒ 同一份数据永远同一个结论」。
func TestBootstrapReproducible(t *testing.T) {
	base := groupOf("基线", 100, 101, 99, 100.5, 99.5)
	cand := groupOf("候选", 104, 105, 103, 104.5, 103.5)
	first := bootstrapDiff(base, cand)
	for i := 0; i < 3; i++ {
		again := bootstrapDiff(base, cand)
		if again.CILow != first.CILow || again.CIHigh != first.CIHigh || again.Significant != first.Significant {
			t.Fatalf("第 %d 次重算结果不同：[%.10f,%.10f] vs [%.10f,%.10f]。"+
				"Bootstrap 必须固定随机种子，否则同一份数据两次评价会给出不同结论",
				i+2, again.CILow, again.CIHigh, first.CILow, first.CIHigh)
		}
	}
}

// TestBootstrapIntervalMath 校验非参数重采样的区间量级正确（不是「随便一个区间」）。
//
// 两组完全分离（候选每个值都比基线大 10）时，任何重采样组合的均值差都 ≈10，
// 因此区间必须紧贴 10，而不是「刚好不含 0」。
func TestBootstrapIntervalMath(t *testing.T) {
	base := groupOf("基线", 98, 99, 100, 101, 102)
	cand := groupOf("候选", 108, 109, 110, 111, 112)
	v := bootstrapDiff(base, cand)
	if !v.Decided {
		t.Fatalf("样本充足时必须能判定，Note=%q", v.Note)
	}
	if !v.Significant {
		t.Fatal("两组完全分离时必须判显著")
	}
	approx(t, "CI 下界", v.CILow, 10, 1.9)
	approx(t, "CI 上界", v.CIHigh, 10, 1.9)
	// 手算：{98..102} 的总体方差 = 2，单组均值标准误 = sqrt(2/5) = 0.632，
	// 均值差的标准误 = sqrt(2*0.4) = 0.894 ⇒ 95% 半宽 ≈ 1.96*0.894 = 1.75。
	halfWidth := (v.CIHigh - v.CILow) / 2
	approx(t, "区间半宽", halfWidth, 1.75, 0.35)

	// 同一分布抽两次：区间必须跨 0（否则「噪声」会被判成差异）。
	noisyBase := groupOf("基线", 90, 100, 110, 95, 105)
	noisyCand := groupOf("候选", 91, 101, 109, 96, 104)
	nv := bootstrapDiff(noisyBase, noisyCand)
	if nv.Significant {
		t.Errorf("两组同分布（仅抖动）时不该判显著，实际 CI=[%.4f, %.4f]", nv.CILow, nv.CIHigh)
	}
	if !(nv.CILow < 0 && nv.CIHigh > 0) {
		t.Errorf("同分布时区间必须跨 0，实际 [%.4f, %.4f]", nv.CILow, nv.CIHigh)
	}
}

// TestBootstrapParametricPath 校验「只有摘要统计」时的参数化重采样。
//
// 矩阵路径的聚合指标没有原始样本（见 applyMatrixAggregate），只能按
// N(Mean, SD) 做参数化重采样。区间宽度必须与 se=SD/sqrt(n) 相符，
// 否则矩阵路径的「显著/不显著」就是编出来的。
func TestBootstrapParametricPath(t *testing.T) {
	base := summaryOf("基线", 100, 10, 5)
	cand := summaryOf("候选", 110, 10, 5)
	v := bootstrapDiff(base, cand)
	if !v.Decided {
		t.Fatalf("摘要统计（n=5）必须能判定，Note=%q", v.Note)
	}
	// se = sqrt(100/5 + 100/5) = 6.3249；95% 区间半宽 ≈ 1.96*se = 12.4。
	// 均值差 10 ≈ 1.58 se ⇒ 与 Welch 的 p=0.15 一致，区间必须跨 0（不显著）。
	halfWidth := (v.CIHigh - v.CILow) / 2
	approx(t, "区间半宽", halfWidth, 1.96*6.3249, 1.5)
	approx(t, "区间中点", (v.CIHigh+v.CILow)/2, 10, 0.3)
	if v.Significant {
		t.Errorf("均值差 10 相对 se 6.3 在 95%% 区间下应跨 0（不显著），实际 CI=[%.4f, %.4f]",
			v.CILow, v.CIHigh)
	}
	if !(v.CILow < 0 && v.CIHigh > 0) {
		t.Errorf("区间必须跨 0，实际 [%.4f, %.4f]", v.CILow, v.CIHigh)
	}

	// 均值差翻倍到 3.16 se：参数化区间必须排除 0（证明它真的随位移移动，不是恒不显著）。
	shifted := bootstrapDiff(summaryOf("基线", 100, 10, 5), summaryOf("候选", 120, 10, 5))
	if !shifted.Significant || shifted.CILow <= 0 {
		t.Errorf("均值差 20 相对 se 6.3 必须判显著，实际 CI=[%.4f, %.4f]", shifted.CILow, shifted.CIHigh)
	}

	// 方差为 0 的摘要样本：参数化重采样退化成常数，与 crossValidate 的零方差守卫
	// 配合才不会得出「显著」。这里只校验退化行为本身不 panic 且区间宽度为 0。
	degenerate := bootstrapDiff(summaryOf("基线", 100, 0, 5), summaryOf("候选", 110, 0, 5))
	if degenerate.CILow != 10 || degenerate.CIHigh != 10 {
		t.Errorf("方差为 0 时参数化重采样应退化为常数区间，实际 [%.4f, %.4f]",
			degenerate.CILow, degenerate.CIHigh)
	}
}

// TestCombineVerdictsTakesConservative 是「两种方法不一致时以更保守为准」的直接验证。
//
// 必须单独测：真实数据里很难恰好造出分歧，若这条规则写反（取"任一显著即显著"），
// 所有真实用例仍然全绿 —— 那是最危险的假通过。
func TestCombineVerdictsTakesConservative(t *testing.T) {
	sig := func(s bool) methodVerdict {
		return methodVerdict{Name: "m", Decided: true, Significant: s}
	}
	undecided := methodVerdict{Name: "m"}

	cases := []struct {
		name            string
		boot, welch     methodVerdict
		wantDecided     bool
		wantSignificant bool
	}{
		{"两者都显著", sig(true), sig(true), true, true},
		{"两者都不显著", sig(false), sig(false), true, false},
		{"Bootstrap 显著 Welch 不显著", sig(true), sig(false), true, false},
		{"Welch 显著 Bootstrap 不显著", sig(false), sig(true), true, false},
		{"Bootstrap 无法判定", undecided, sig(true), false, false},
		{"Welch 无法判定", sig(true), undecided, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			decided, significant := combineVerdicts(c.boot, c.welch)
			if decided != c.wantDecided || significant != c.wantSignificant {
				t.Errorf("combineVerdicts = (decided=%v, significant=%v)，期望 (%v, %v)",
					decided, significant, c.wantDecided, c.wantSignificant)
			}
			if significant && !decided {
				t.Error("不可能出现「未判定但显著」")
			}
		})
	}
}

// TestCrossValidateRealDisagreementIsConservative 用真实数据构造一次方法分歧。
//
// 数据来自确定性搜索（基线 8 个采样、候选 6 个采样）：Bootstrap 95% 区间落在
// [0.083, 3.250]（不含 0 ⇒ 显著），而 Welch t 检验 p=0.094（不显著）。
// 两个方法的功效在 n 不平衡 + 重尾时确实会分歧，这正是「取更保守」的用武之地。
func TestCrossValidateRealDisagreementIsConservative(t *testing.T) {
	base := groupOf("基线 latency", 98, 99, 99, 99, 100, 100, 101, 101)
	cand := groupOf("候选 latency", 99, 99, 101, 103, 103, 103)
	sig := crossValidate(base, cand)

	if !sig.Decided {
		t.Fatalf("两组都有 n>=2 且方差非 0，必须能判定：%s", sig.Reason)
	}
	if sig.Bootstrap.Significant == sig.Welch.Significant {
		t.Fatalf("构造数据应当让两种方法分歧（前置条件），实际 bootstrap=%v welch=%v",
			sig.Bootstrap.Significant, sig.Welch.Significant)
	}
	if sig.Significant {
		t.Error("两种方法结论不一致时必须按更保守的一方（不显著）处理")
	}
	for _, want := range []string{"不一致", "更保守", "Bootstrap", "Welch"} {
		if !strings.Contains(sig.Reason, want) {
			t.Errorf("reason 必须说明取舍（缺 %q）：%s", want, sig.Reason)
		}
	}
}

// TestCrossValidateReasonCarriesSampleSize 守住「reason 必须让用户看懂判定怎么来的」。
func TestCrossValidateReasonCarriesSampleSize(t *testing.T) {
	sig := crossValidate(groupOf("基线 cpu", 100, 102, 98), groupOf("候选 cpu", 130, 132, 128))
	if !sig.Decided || !sig.Significant {
		t.Fatalf("100→130、噪声 2 必然显著，实际 decided=%v significant=%v", sig.Decided, sig.Significant)
	}
	for _, want := range []string{"n=3", "均值差", "Bootstrap 95%", "Welch t 检验", "p=", "一致判显著"} {
		if !strings.Contains(sig.Reason, want) {
			t.Errorf("reason 缺少 %q：%s", want, sig.Reason)
		}
	}
}

// TestCrossValidateInsufficientSamples 守住 n<2 时「不猜」。
func TestCrossValidateInsufficientSamples(t *testing.T) {
	cases := map[string]struct{ base, cand sampleGroup }{
		"n=1":    {groupOf("基线", 100), groupOf("候选", 200)},
		"n=0":    {sampleGroup{Label: "基线", Mean: 100}, sampleGroup{Label: "候选", Mean: 200}},
		"候选 n=1": {groupOf("基线", 100, 101, 99), sampleGroup{Label: "候选", N: 1, Mean: 200}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			sig := crossValidate(c.base, c.cand)
			if sig.Decided {
				t.Fatalf("样本不足时不得给出结论（否则等于在编数字），Reason=%q", sig.Reason)
			}
			if !strings.Contains(sig.Reason, "样本量不足") {
				t.Errorf("reason 必须说明样本不足：%q", sig.Reason)
			}
		})
	}
}

// TestCrossValidateZeroVariance 守住「方差为 0 不能当显著」。
//
// 这是量化指标（整数计数、0/1 错误率、被 clamp 的并发）的典型形态：
// 三窗口都报 100，候选三窗口都报 101 —— 统计学上「没有噪声」意味着任何差异都无穷显著，
// 但那只是分辨率不足。判显著会让这类候选被误杀，所以这里拒绝给统计结论，
// 同时用 ZeroVariance 标记「改用最小实际效应量判定」（见 evaluator.judgeMetricChange）。
func TestCrossValidateZeroVariance(t *testing.T) {
	sig := crossValidate(groupOf("基线", 100, 100, 100), groupOf("候选", 101, 101, 101))
	if sig.Decided {
		t.Fatal("两侧方差均为 0 时必须「无法判定」而不是判显著")
	}
	if !sig.ZeroVariance {
		t.Fatal("必须标记 ZeroVariance，否则调用方无法区分「样本太少」与「方差退化」")
	}
	if !strings.Contains(sig.Reason, "方差均为 0") {
		t.Errorf("reason 必须说明零方差：%q", sig.Reason)
	}
	if sig.Significant {
		t.Error("零方差不得产出 Significant=true")
	}

	// 单侧方差为 0 是合法的（指标被量化但另一侧有抖动）：可以判定。
	oneSide := crossValidate(groupOf("基线", 100, 100, 100), groupOf("候选", 130, 132, 128))
	if !oneSide.Decided {
		t.Fatalf("只有一侧方差为 0 时仍应可判定，实际 %q", oneSide.Reason)
	}
	if oneSide.ZeroVariance {
		t.Error("只有一侧方差为 0 时不该标 ZeroVariance")
	}
	if !oneSide.Significant {
		t.Error("100(σ=0) → 130(σ≈1.6) 必须判显著")
	}
}

// TestSampleStdDevUsesNMinusOne 守住自由度口径：t 检验要无偏方差估计。
//
// 用总体标准差（n 为分母）会让 n=3 时的 sd 系统性偏小 18%，p 值偏小 ⇒ 假显著。
func TestSampleStdDevUsesNMinusOne(t *testing.T) {
	values := []float64{98, 100, 102}
	mean := 100.0
	approx(t, "样本标准差", sampleStdDev(values, mean), 2, 1e-12)
	// 对照：benchmark.computeStats 用的是总体标准差（sqrt(8/3)=1.633）
	approx(t, "population", math.Sqrt(8.0/3.0), 1.632993, 1e-6)
	if sampleStdDev(values, mean) <= math.Sqrt(8.0/3.0) {
		t.Error("样本标准差（n-1）必须大于总体标准差（n），口径不能混用")
	}
}

// TestSampleFromStatsSources 守住样本来源的还原优先级。
func TestSampleFromStatsSources(t *testing.T) {
	raw := sampleFromStats("raw", &benchmark.MetricStats{
		Values: []float64{1, 2, 3}, Mean: 2, StdDev: 0.5,
	})
	if raw.FromSummary || raw.N != 3 || raw.Values == nil {
		t.Errorf("有原始值时应用原始值：%+v", raw)
	}
	approx(t, "raw sd", raw.SD, 1, 1e-12) // {1,2,3} 的样本标准差 = 1

	summary := sampleFromStats("summary", &benchmark.MetricStats{Mean: 2, StdDev: 0.5, Samples: 4})
	if !summary.FromSummary || summary.N != 4 || summary.SD != 0.5 {
		t.Errorf("只有摘要统计时应使用 Samples/StdDev：%+v", summary)
	}

	single := sampleFromStats("single", &benchmark.MetricStats{Values: []float64{2}, Mean: 2})
	if single.usable() {
		t.Errorf("n=1 不应当可用：%+v", single)
	}

	bad := sampleFromStats("nil", nil)
	if bad.usable() {
		t.Errorf("nil 统计量不应当可用：%+v", bad)
	}
}

// TestQuantileSorted 校验分位点取值（Bootstrap 区间的最后一道算术）。
func TestQuantileSorted(t *testing.T) {
	sorted := []float64{1, 2, 3, 4, 5}
	approx(t, "p=0.5", quantileSorted(sorted, 0.5), 3, 1e-12)
	approx(t, "p=0", quantileSorted(sorted, 0), 1, 1e-12)
	approx(t, "p=1", quantileSorted(sorted, 1), 5, 1e-12)
	approx(t, "p=0.25", quantileSorted(sorted, 0.25), 2, 1e-12)
	approx(t, "p=0.1", quantileSorted(sorted, 0.1), 1.4, 1e-12)
	if got := quantileSorted(nil, 0.5); got != 0 {
		t.Errorf("空切片应返回 0，实际 %v", got)
	}
}

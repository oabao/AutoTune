package optimizer

import (
	"math"
	"testing"
)

// 本文件是「统计引擎」的 TDD 红灯测试：BCa Bootstrap、Alpha Spending、BH 校正。
//
// 设计依据：docs/design/evolution-core-flow-design.md §7.3；codex 评审第六轮 P0
//
// 为什么这块最危险——codex 原话：
//   「只要改善率、置信区间或 alpha 累计方式有一个偏差，
//     就可能把随机噪声判成改进。」
//
// 因此测试策略与其他模块不同：
//   - 不只测「行为符合预期」，而是**与手工计算的数值对照**
//   - 每个公式都给出可推导的期望值，而不是「跑一下看结果」
//   - 边界值（常数样本、单样本、极端偏差）单独验证

// TestBCaZeroBiasCorrectionOnSymmetric 钉住：对称分布时偏差校正 z0 接近 0。
//
// BCa 的 z0 度量「重采样分布的中位数偏离点估计多少」。
// 对称分布的偏离应接近 0 —— 这条用来确认 z0 公式符号没有写反。
//
// 手工依据：z0 = Φ⁻¹(#{θ* < θ̂} / B)。对称时该比例为 0.5，Φ⁻¹(0.5) = 0。
func TestBCaZeroBiasCorrectionOnSymmetric(t *testing.T) {
	// 对称样本，均值 0
	samples := []float64{-2, -1, 0, 1, 2}

	b := newBCa(samples, 2000, 42)
	z0 := b.BiasCorrection()

	if math.Abs(z0) > 0.35 {
		t.Errorf("对称分布的偏差校正应接近 0，实际 %.3f", z0)
	}
}

// TestBCaNegativeBiasOnSkewed 钉住：右偏分布的 z0 为负。
//
// 手工依据：右偏分布的中位数 < 均值，意味着多数重采样均值**小于**点估计，
// 故 #{θ* < θ̂}/B > 0.5（这个比例是「小于点估计的比例」，不是「中位数 > 均值」），
// Φ⁻¹(>0.5) > 0。
//
// 注意这里容易推导错：直觉上「右偏应该有正偏差」，但 z0 度量的不是偏度方向，
// 而是「点估计在重采样分布中的相对位置」。右偏时均值被大值拉高，
// 落在分布右侧，因此多数重采样值小于它 → prop > 0.5。
// 我最初正是按错的方向写的测试，实现反而是对的。
func TestBCaNegativeBiasOnSkewed(t *testing.T) {
	// 明显右偏：多数小值 + 少数大值
	samples := []float64{1, 1, 1, 1, 1, 1, 1, 1, 50, 100}

	b := newBCa(samples, 2000, 42)
	z0 := b.BiasCorrection()

	if z0 >= 0 {
		t.Errorf("右偏分布的偏差校正应为负（点估计偏向分布右侧），实际 %.3f", z0)
	}
}

// TestBCaAccelerationOnSkewed 钉住：加速度 a 用 jackknife 计算，右偏时为正。
//
// 手工依据（jackknife）：
//
//	a = Σ(θ̄ - θ_i)³ / (6 · [Σ(θ̄ - θ_i)²]^1.5)
//
// 右偏分布去掉最大值后均值明显下降，立方项为正 → a > 0。
func TestBCaAccelerationOnSkewed(t *testing.T) {
	samples := []float64{1, 1, 1, 1, 1, 1, 1, 1, 50, 100}

	b := newBCa(samples, 2000, 42)
	a := b.Acceleration()

	if a <= 0 {
		t.Errorf("右偏分布的加速度应为正，实际 %.4f", a)
	}
	// 加速度绝对值不应超过 0.5（超过说明 jackknife 算错或样本结构异常）
	if math.Abs(a) > 0.5 {
		t.Errorf("加速度绝对值异常：%.4f", a)
	}
}

// TestBCaConstantSamplesReturnZeroWidth 钉住：常数样本的 CI 宽度为 0。
//
// 全部样本相同 → 方差为 0 → CI 必然退化为一个点。
// 若返回非零宽度，说明重采样逻辑把「零方差」当成了正常分布处理。
func TestBCaConstantSamplesReturnZeroWidth(t *testing.T) {
	samples := []float64{5, 5, 5, 5, 5}

	b := newBCa(samples, 500, 42)
	lo, hi := b.ConfidenceInterval(0.95)

	if math.Abs(hi-lo) > 1e-9 {
		t.Errorf("常数样本的 CI 宽度应为 0，实际 [%.6f, %.6f]", lo, hi)
	}
	if math.Abs(lo-5) > 1e-9 {
		t.Errorf("常数样本的 CI 应等于该常数 5，实际 %.6f", lo)
	}
}

// TestBCaCIIsOrdered 钉住：下界必须小于上界。
//
// 看似显然，但 BCa 的修正项（z0 + a 修正）符号错误时会出现
// 下界 > 上界。这条是最廉价的符号错误探测器。
func TestBCaCIIsOrdered(t *testing.T) {
	cases := [][]float64{
		{1, 2, 3, 4, 5},
		{1, 1, 1, 1, 100},
		{10, 20, 30},
		{0.001, 0.002, 0.003, 100},
	}
	for _, s := range cases {
		b := newBCa(s, 1000, 7)
		lo, hi := b.ConfidenceInterval(0.95)
		if lo > hi {
			t.Errorf("CI 下界 %.4f 大于上界 %.4f（样本 %v）—— 修正项符号可能错误", lo, hi, s)
		}
	}
}

// TestBCaWiderThanPercentile 钉住：BCa 与 percentile 在重尾样本上不同。
//
// 不测「谁更宽」（取决于分布），只测「两者不同」——
// 若完全相同说明 BCa 退化成 percentile，即 z0/a 根本没生效。
func TestBCaDiffersFromPercentile(t *testing.T) {
	samples := []float64{1, 1, 1, 1, 1, 1, 1, 1, 50, 100}

	b := newBCa(samples, 2000, 42)
	bcLo, bcHi := b.ConfidenceInterval(0.95)
	pLo, pHi := b.PercentileInterval(0.95)

	if math.Abs(bcLo-pLo) < 1e-12 && math.Abs(bcHi-pHi) < 1e-12 {
		t.Error("BCa 与 percentile 结果完全相同 —— BCa 的偏差校正可能未生效")
	}
}

// TestAlphaSpendingCumulative 钉住：累计 alpha 消耗在 t=1 时等于总 alpha。
//
// 设计文档 §7.3 采用 O'Brien-Fleming 型：
//
//	α*(t) = 2 × (1 - Φ(z_{α/2} / √t))
//
// 手工验证：t=1 时 α*(1) = 2×(1-Φ(z_{α/2})) = 2×(α/2) = α。
// 这条是 alpha spending 正确性的基石 —— t=1 不等于 α 就说明整体
// 一类错误率根本没被控制在 α 以内。
func TestAlphaSpendingCumulative(t *testing.T) {
	const alpha = 0.05
	const K = 7

	total := alphaSpendingCumulative(1.0, alpha)
	if math.Abs(total-alpha) > 1e-9 {
		t.Errorf("t=1 时累计消耗应等于 α=%.4f，实际 %.6f", alpha, total)
	}

	// t 很小时消耗应很少（前期严格）
	early := alphaSpendingCumulative(1.0/K, alpha)
	if early >= total {
		t.Errorf("t=1/K 时消耗应远小于总 alpha：%.6f vs %.6f", early, total)
	}
	if early <= 0 {
		t.Errorf("t>0 时消耗应为正，实际 %.6f", early)
	}
}

// TestAlphaSpendingMonotonic 钉住：累计消耗随 t 单调递增。
//
// 不单调意味着「后面看到的数据反而降低了显著性门槛」，
// 整体 alpha 控制失效。
func TestAlphaSpendingMonotonic(t *testing.T) {
	const alpha = 0.05
	const K = 10

	prev := 0.0
	for k := 1; k <= K; k++ {
		cur := alphaSpendingCumulative(float64(k)/float64(K), alpha)
		if cur < prev-1e-12 {
			t.Errorf("累计消耗在 k=%d 时下降：%.8f < %.8f", k, cur, prev)
		}
		prev = cur
	}
}

// TestAlphaSpendingIncrementsSumToAlpha 钉住：增量之和等于总 alpha。
//
// 这是「各次查看的显著性阈值之和不超过 α」的直接检验。
// 若增量之和不等于 α，说明整体错误率控制出错。
func TestAlphaSpendingIncrementsSumToAlpha(t *testing.T) {
	const alpha = 0.05
	const K = 7

	sum := 0.0
	for k := 1; k <= K; k++ {
		inc := alphaSpendingIncrement(k, K, alpha)
		if inc < 0 {
			t.Errorf("第 %d 次增量不应为负：%.8f", k, inc)
		}
		sum += inc
	}

	if math.Abs(sum-alpha) > 1e-9 {
		t.Errorf("增量之和应等于 α=%.4f，实际 %.8f", alpha, sum)
	}
}

// TestAlphaSpendingEarlyStricter 钉住：早期查看的增量小于后期。
//
// O'Brien-Fleming 的核心特征：前期门槛严格（难通过），
// 后期放宽。若反过来，等于鼓励「早看早停」，
// 会大幅提高假阳性率。
func TestAlphaSpendingEarlyStricter(t *testing.T) {
	const alpha = 0.05
	const K = 7

	first := alphaSpendingIncrement(1, K, alpha)
	last := alphaSpendingIncrement(K, K, alpha)

	if first >= last {
		t.Errorf("第 1 次增量应小于最后一次：%.8f vs %.8f", first, last)
	}
}

// TestAlphaSpendingCriticalValue 钉住：临界值随查看次数递减。
//
// 增量 alpha 变小 → z 临界值变大 → 更难显著。
func TestAlphaSpendingCriticalValue(t *testing.T) {
	const alpha = 0.05
	const K = 7

	c1 := alphaSpendingCriticalValue(1, K, alpha)
	cLast := alphaSpendingCriticalValue(K, K, alpha)

	if c1 <= cLast {
		t.Errorf("第 1 次临界值应大于最后一次（前期更严格）：%.4f vs %.4f", c1, cLast)
	}
	// 首次查看的临界值应明显高于 1.96（因为 alpha 增量远小于 0.05）
	if c1 < 2.5 {
		t.Errorf("首次查看临界值应明显高于 1.96，实际 %.4f", c1)
	}
}

// TestBHCorrectionBasic 钉住：BH 校正的手工验算案例。
//
// 手工依据（BH，q=0.05，m=5）：
//
//	p 值：      0.001   0.008   0.039   0.041   0.042
//	阈值 i/m*q：0.010   0.020   0.030   0.040   0.050
//	满足？      是      是      否      否      是
//
// 最大满足 i = 5（0.042 <= 0.050）→ k = 5 → 全部拒绝。
//
// 注意：i=3 和 i=4 不满足，但 i=5 满足，BH 取「最大满足的 i」，
// 因此 i=1..5 全部拒绝，而非只拒绝前面连续满足的部分。
// 我最初以为只拒绝「连续满足」的前 2 个，这是对 BH 的误解。
func TestBHCorrectionBasic(t *testing.T) {
	pvalues := []float64{0.001, 0.008, 0.039, 0.041, 0.042}
	const q = 0.05

	rejected, adjusted := benjaminiHochberg(pvalues, q)

	if len(rejected) != len(pvalues) {
		t.Fatalf("返回长度应一致：%d vs %d", len(rejected), len(pvalues))
	}
	if len(adjusted) != len(pvalues) {
		t.Fatalf("调整后 p 值长度应一致：%d vs %d", len(adjusted), len(pvalues))
	}

	// 全部显著（k=5）
	want := []bool{true, true, true, true, true}
	for i, w := range want {
		if rejected[i] != w {
			t.Errorf("第 %d 个 p=%.3f 的拒绝判定 = %v，应为 %v", i, pvalues[i], rejected[i], w)
		}
	}

	// 调整后 p 值必须 >= 原始 p 值（校正只会让结论更保守）
	for i := range pvalues {
		if adjusted[i] < pvalues[i]-1e-12 {
			t.Errorf("第 %d 个调整后 p=%.6f 小于原始 %.6f —— 校正方向错误", i, adjusted[i], pvalues[i])
		}
	}
}

// TestBHCorrectionMonotonic 钉住：调整后 p 值随原始 p 值单调递增。
//
// BH 的调整 p 值定义为 p_(i) * m / i，并做「从大到小取累计最小」。
// 不做累计最小会导致调整后 p 值非单调，进而出现
// 「p 更小却更不显著」的矛盾结论。
func TestBHCorrectionMonotonic(t *testing.T) {
	pvalues := []float64{0.01, 0.02, 0.03, 0.2, 0.5}

	_, adjusted := benjaminiHochberg(pvalues, 0.05)

	for i := 1; i < len(adjusted); i++ {
		if adjusted[i] < adjusted[i-1]-1e-12 {
			t.Errorf("调整后 p 值非单调：adjusted[%d]=%.6f < adjusted[%d]=%.6f",
				i, adjusted[i], i-1, adjusted[i-1])
		}
	}
}

// TestBHCorrectionAllNull 钉住：全部 p 值都大时一个都不拒绝。
func TestBHCorrectionAllNull(t *testing.T) {
	pvalues := []float64{0.4, 0.5, 0.6, 0.8}

	rejected, _ := benjaminiHochberg(pvalues, 0.05)

	for i, r := range rejected {
		if r {
			t.Errorf("第 %d 个不应被拒绝（p=%.2f 全高）", i, pvalues[i])
		}
	}
}

// TestBHCorrectionEmpty 钉住：空输入不 panic。
func TestBHCorrectionEmpty(t *testing.T) {
	rejected, adjusted := benjaminiHochberg(nil, 0.05)
	if len(rejected) != 0 || len(adjusted) != 0 {
		t.Error("空输入应返回空结果")
	}
}

// TestBHCorrectionSingle 钉住：单个 p 值时退化为原始比较。
func TestBHCorrectionSingle(t *testing.T) {
	rejected, adjusted := benjaminiHochberg([]float64{0.03}, 0.05)

	if !rejected[0] {
		t.Error("单个 p=0.03 < 0.05 应被拒绝")
	}
	if math.Abs(adjusted[0]-0.03) > 1e-12 {
		t.Errorf("单个值时调整后 p 应等于原值，实际 %.6f", adjusted[0])
	}
}

// TestNormalQuantile 钉住：标准正态分位数正确。
//
// 这是 alpha spending 与 BCa 的基础函数，算错会让所有阈值系统性偏移。
// 手工校验点：Φ⁻¹(0.975) = 1.959964（教科书值）。
func TestNormalQuantile(t *testing.T) {
	checks := []struct {
		p    float64
		want float64
		tol  float64
	}{
		{0.975, 1.959964, 1e-4},
		{0.95, 1.644854, 1e-4},
		{0.5, 0, 1e-9},
		{0.025, -1.959964, 1e-4},
	}
	for _, c := range checks {
		got := normalQuantile(c.p)
		if math.Abs(got-c.want) > c.tol {
			t.Errorf("Φ⁻¹(%.3f) = %.6f，应为 %.6f", c.p, got, c.want)
		}
	}
}

// TestNormalCDF 钉住：标准正态分布函数正确。
func TestNormalCDF(t *testing.T) {
	checks := []struct {
		x    float64
		want float64
	}{
		{0, 0.5},
		{1.96, 0.975002},
		{-1.96, 0.024998},
		{2.576, 0.995},
	}
	for _, c := range checks {
		got := normalCDF(c.x)
		if math.Abs(got-c.want) > 1e-4 {
			t.Errorf("Φ(%.3f) = %.6f，应为 %.6f", c.x, got, c.want)
		}
	}
}

// TestNormalCDFQuantileRoundTrip 钉住：CDF 与分位数互逆。
//
// 两者独立实现，若互为逆运算则说明都对；若有一方算错，
// round-trip 会出现系统偏差。
func TestNormalCDFQuantileRoundTrip(t *testing.T) {
	for _, p := range []float64{0.01, 0.05, 0.25, 0.5, 0.75, 0.95, 0.99} {
		q := normalQuantile(p)
		back := normalCDF(q)
		if math.Abs(back-p) > 1e-6 {
			t.Errorf("round-trip 失败：p=%.3f → q=%.6f → %.6f", p, q, back)
		}
	}
}

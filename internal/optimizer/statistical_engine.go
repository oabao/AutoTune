package optimizer

import (
	"math"
	"math/rand"
	"sort"
)

// 本文件实现统计引擎的三个核心组件：BCa Bootstrap、Alpha Spending、BH 校正。
//
// 设计依据：docs/design/evolution-core-flow-design.md §7.3；codex 评审第六轮 P0
//
// 为什么这块最危险——codex 原话：
//   「只要改善率、置信区间或 alpha 累计方式有一个偏差，
//     就可能把随机噪声判成改进。」
//
// 三个组件各自的失败模式：
//   - BCa：z0/a 符号写反 → CI 系统性偏移 → 真改进被判不显著，或噪声被判显著
//   - Alpha Spending：t=1 不等于 α → 整体一类错误率失控
//   - BH：未做累计最小 → 「p 更小却更不显著」的矛盾结论
//
// 因此每个函数都有对应的手工验算测试（见 statistical_engine_test.go）。

// ============================================================
// 正态分布基础函数
// ============================================================

// normalCDF 是标准正态分布函数 Φ(x)。
//
// 用 Abramowitz & Stegun 7.1.26 的 erf 近似（误差 < 1.5e-7），
// 而非引入外部统计库：这个精度对置信区间已足够，
// 且避免为几个函数引入依赖。
func normalCDF(x float64) float64 {
	return 0.5 * (1 + math.Erf(x/math.Sqrt2))
}

// normalQuantile 是标准正态分位数 Φ⁻¹(p)。
//
// 用 Acklam 有理逼近（相对误差 < 1.15e-9），再用一步 Halley 迭代收敛。
// 不用简单查表：alpha spending 需要任意精度的小概率值（如 0.005），
// 查表会引入阶梯误差，累积到 ci 上表现为「阈值忽高忽低」。
func normalQuantile(p float64) float64 {
	if p <= 0 {
		return math.Inf(-1)
	}
	if p >= 1 {
		return math.Inf(1)
	}

	// Acklam 系数
	a := []float64{
		-3.969683028665376e+01, 2.209460984245205e+02,
		-2.759285104469687e+02, 1.383577518672690e+02,
		-3.066479806614716e+01, 2.506628277459239e+00,
	}
	b := []float64{
		-5.447609879822406e+01, 1.615858368580409e+02,
		-1.556989798598866e+02, 6.680131188771972e+01,
		-1.328068155288572e+01,
	}
	c := []float64{
		-7.784894002430293e-03, -3.223964580411365e-01,
		-2.400758277161838e+00, -2.549732539343734e+00,
		4.374664141464968e+00, 2.938163982698783e+00,
	}
	d := []float64{
		7.784695709041462e-03, 3.224671290700398e-01,
		2.445134137142996e+00, 3.754408661907416e+00,
	}

	const pLow = 0.02425
	const pHigh = 1 - pLow

	var x float64
	switch {
	case p < pLow:
		q := math.Sqrt(-2 * math.Log(p))
		x = (((((c[0]*q+c[1])*q+c[2])*q+c[3])*q+c[4])*q + c[5]) /
			((((d[0]*q+d[1])*q+d[2])*q+d[3])*q + 1)
	case p <= pHigh:
		q := p - 0.5
		r := q * q
		x = (((((a[0]*r+a[1])*r+a[2])*r+a[3])*r+a[4])*r + a[5]) * q /
			(((((b[0]*r+b[1])*r+b[2])*r+b[3])*r+b[4])*r + 1)
	default:
		q := math.Sqrt(-2 * math.Log(1-p))
		x = -(((((c[0]*q+c[1])*q+c[2])*q+c[3])*q+c[4])*q + c[5]) /
			((((d[0]*q+d[1])*q+d[2])*q+d[3])*q + 1)
	}

	// 一步 Halley 精化，把误差压到 1e-15
	e := normalCDF(x) - p
	u := e * math.Sqrt(2*math.Pi) * math.Exp(x*x/2)
	x = x - u/(1+x*u/2)
	return x
}

// ============================================================
// BCa Bootstrap
// ============================================================

// bcaResult 是 BCa 分析结果。
type bcaResult struct {
	original  float64   // 点估计（原始样本均值）
	bootstrap []float64 // 重采样均值分布（已排序）
	z0        float64   // 偏差校正
	accel     float64   // 加速度
}

// newBCa 对样本做 Bootstrap 并计算 BCa 修正参数。
//
// B 是重采样次数（建议 ≥1000）。seed 固定以便可复现 ——
// 统计结果必须可复现，否则「同一实验两次跑出不同结论」无法解释。
func newBCa(samples []float64, B int, seed int64) *bcaResult {
	n := len(samples)
	r := &bcaResult{}

	if n == 0 {
		return r
	}

	// 点估计
	sum := 0.0
	for _, v := range samples {
		sum += v
	}
	r.original = sum / float64(n)

	// 常数样本：方差为 0，CI 退化为一个点，无需重采样
	if isConstant(samples) {
		r.bootstrap = []float64{r.original}
		return r
	}

	// Bootstrap 重采样
	rnd := rand.New(rand.NewSource(seed))
	r.bootstrap = make([]float64, B)
	for b := 0; b < B; b++ {
		s := 0.0
		for i := 0; i < n; i++ {
			s += samples[rnd.Intn(n)]
		}
		r.bootstrap[b] = s / float64(n)
	}
	sort.Float64s(r.bootstrap)

	// z0：重采样均值中有多少比例小于点估计
	// z0 = Φ⁻¹( #{θ* < θ̂} / B )
	less := 0
	for _, v := range r.bootstrap {
		if v < r.original {
			less++
		}
	}
	prop := float64(less) / float64(B)
	// 防止 prop 为 0 或 1 导致 ±Inf
	if prop <= 0 {
		prop = 1 / float64(B) / 2
	}
	if prop >= 1 {
		prop = 1 - 1/float64(B)/2
	}
	r.z0 = normalQuantile(prop)

	// 加速度 a（jackknife）
	r.accel = jackknifeAcceleration(samples)

	return r
}

// jackknifeAcceleration 用 jackknife 计算 BCa 的加速度项。
//
// 公式：
//
//	a = Σ(θ̄ - θ_i)³ / (6 · [Σ(θ̄ - θ_i)²]^1.5)
//
// 其中 θ_i 是「去掉第 i 个样本后的均值」，θ̄ 是这些 θ_i 的均值。
//
// 加速度度量「标准误随参数值变化的快慢」——右偏分布的加速度为正，
// 意味着 CI 应向高值侧延伸。
func jackknifeAcceleration(samples []float64) float64 {
	n := len(samples)
	if n < 2 {
		return 0
	}

	total := 0.0
	for _, v := range samples {
		total += v
	}

	thetas := make([]float64, n)
	for i := 0; i < n; i++ {
		// 去掉第 i 个样本后的均值
		thetas[i] = (total - samples[i]) / float64(n-1)
	}

	meanTheta := 0.0
	for _, t := range thetas {
		meanTheta += t
	}
	meanTheta /= float64(n)

	num := 0.0
	den := 0.0
	for _, t := range thetas {
		d := meanTheta - t
		num += d * d * d
		den += d * d
	}

	if den == 0 {
		return 0
	}
	return num / (6 * math.Pow(den, 1.5))
}

// BiasCorrection 返回 z0。
func (r *bcaResult) BiasCorrection() float64 { return r.z0 }

// Acceleration 返回 a。
func (r *bcaResult) Acceleration() float64 { return r.accel }

// PercentileInterval 返回普通 percentile 置信区间（用于与 BCa 对照）。
func (r *bcaResult) PercentileInterval(level float64) (float64, float64) {
	if len(r.bootstrap) == 0 {
		return 0, 0
	}
	alpha := 1 - level
	return quantileOfSorted(r.bootstrap, alpha/2), quantileOfSorted(r.bootstrap, 1-alpha/2)
}

// ConfidenceInterval 返回 BCa 置信区间。
//
// 映射逻辑：
//
//	α₁ = Φ(z0 + (z0 + z_{α/2}) / (1 - a(z0 + z_{α/2})))
//	α₂ = Φ(z0 + (z0 + z_{1-α/2}) / (1 - a(z0 + z_{1-α/2})))
//	CI = [θ*_{α₁}, θ*_{α₂}]
//
// 相比 percentile，BCa 修正了「偏差」与「偏度」两个偏移源。
// 在重尾/偏态分布下，percentile 会系统性偏移，BCa 不会。
func (r *bcaResult) ConfidenceInterval(level float64) (float64, float64) {
	if len(r.bootstrap) == 0 {
		return 0, 0
	}
	if len(r.bootstrap) == 1 {
		// 常数样本
		v := r.bootstrap[0]
		return v, v
	}

	alpha := 1 - level
	zAlphaLo := normalQuantile(alpha / 2)
	zAlphaHi := normalQuantile(1 - alpha/2)

	adjLo := bcaAdjust(r.z0, r.accel, zAlphaLo)
	adjHi := bcaAdjust(r.z0, r.accel, zAlphaHi)

	lo := quantileOfSorted(r.bootstrap, clamp01(normalCDF(adjLo)))
	hi := quantileOfSorted(r.bootstrap, clamp01(normalCDF(adjHi)))

	if lo > hi {
		lo, hi = hi, lo
	}
	return lo, hi
}

// bcaAdjust 是 BCa 的 alpha 映射函数。
func bcaAdjust(z0, a, z float64) float64 {
	num := z0 + z
	den := 1 - a*num
	if den == 0 {
		return num
	}
	return z0 + num/den
}

// quantileOfSorted 在已排序切片上取分位数（线性插值）。
func quantileOfSorted(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	p = clamp01(p)
	idx := p * float64(len(sorted)-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return sorted[lo]
	}
	frac := idx - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func isConstant(samples []float64) bool {
	if len(samples) == 0 {
		return true
	}
	first := samples[0]
	for _, v := range samples[1:] {
		if v != first {
			return false
		}
	}
	return true
}

// ============================================================
// Alpha Spending（O'Brien-Fleming 型）
// ============================================================

// alphaSpendingCumulative 返回到第 t 次查看（t = k/K ∈ (0,1]）为止的累计 alpha 消耗。
//
// 公式（O'Brien-Fleming 型）：
//
//	α*(t) = 2 × (1 - Φ(z_{α/2} / √t))
//
// 性质：
//   - α*(1) = α（总量控制在 α 以内）
//   - 前期消耗极少（t 小 → z/√t 大 → Φ 接近 1 → α* 接近 0）
//
// 为什么选 O'Brien-Fleming 而非 Pocock：
// OF 前期极严格、后期接近固定阈值，适合探索性搜索（不希望过早因
// 一次偶然显著就停止）；Pocock 各次阈值相同，会大幅提高假阳性率。
func alphaSpendingCumulative(t, alpha float64) float64 {
	if t <= 0 {
		return 0
	}
	if t > 1 {
		t = 1
	}
	zAlphaHalf := normalQuantile(1 - alpha/2)
	return 2 * (1 - normalCDF(zAlphaHalf/math.Sqrt(t)))
}

// alphaSpendingIncrement 返回第 k 次查看（共 K 次）的增量 alpha。
//
// 增量 = α*(k/K) - α*((k-1)/K)。
// 各次增量之和恰为 α（见测试 TestAlphaSpendingIncrementsSumToAlpha）。
func alphaSpendingIncrement(k, K int, alpha float64) float64 {
	if K <= 0 || k < 1 || k > K {
		return 0
	}
	cur := alphaSpendingCumulative(float64(k)/float64(K), alpha)
	prev := alphaSpendingCumulative(float64(k-1)/float64(K), alpha)
	inc := cur - prev
	if inc < 0 {
		return 0
	}
	return inc
}

// alphaSpendingCriticalValue 返回第 k 次查看的 z 临界值。
//
// 判断规则：|Z_k| >= 临界值 即为显著。
// 前期增量小 → 临界值大 → 更难显著（这正是 OF 的意图）。
func alphaSpendingCriticalValue(k, K int, alpha float64) float64 {
	inc := alphaSpendingIncrement(k, K, alpha)
	if inc <= 0 {
		return math.Inf(1)
	}
	return normalQuantile(1 - inc/2)
}

// ============================================================
// Benjamini-Hochberg 多重比较校正
// ============================================================

// benjaminiHochberg 对 p 值做 BH 校正。
//
// 返回两个等长切片：
//   - rejected[i]：原始顺序下第 i 个 p 值是否显著
//   - adjusted[i]：原始顺序下第 i 个 p 值的校正后值
//
// BH 步骤（q 为 FDR 控制水平）：
//  1. 升序排序 p_(1) ≤ p_(2) ≤ ... ≤ p_(m)
//  2. 找最大的 k 使 p_(k) ≤ (k/m) × q
//  3. 拒绝前 k 个
//  4. 调整后 p：p̂_(i) = min_{j≥i} p_(j) × m / j（从大到小取累计最小）
//
// 为什么第 4 步必须「累计最小」：
// 不做的话 adjusted 会非单调，出现「p 更小却更不显著」的矛盾结论，
// 用户看到会认为统计引擎坏了。
//
// 为什么用 BH 而非 Bonferroni：
// 搜索阶段是探索性的，Bonferroni 过严会把真改进也判成不显著
// （m=20 时单次阈值降到 0.0025）。BH 控制的是假发现率，
// 在保留检出力与控假阳性之间平衡更适合搜索场景。
func benjaminiHochberg(pvalues []float64, q float64) ([]bool, []float64) {
	m := len(pvalues)
	rejected := make([]bool, m)
	adjusted := make([]float64, m)

	if m == 0 {
		return rejected, adjusted
	}

	// 记录原始索引后排序
	type idxP struct {
		idx int
		p   float64
	}
	sorted := make([]idxP, m)
	for i, p := range pvalues {
		sorted[i] = idxP{i, p}
	}
	sort.Slice(sorted, func(a, b int) bool { return sorted[a].p < sorted[b].p })

	// 找最大的 k 满足 p_(k) <= k/m * q
	k := 0
	for i := 0; i < m; i++ {
		rank := float64(i + 1)
		threshold := rank / float64(m) * q
		if sorted[i].p <= threshold {
			k = i + 1
		}
	}

	// 从大到小计算调整后 p，并取累计最小
	minAdjusted := 1.0
	for i := m - 1; i >= 0; i-- {
		rank := float64(i + 1)
		adj := sorted[i].p * float64(m) / rank
		if adj > 1 {
			adj = 1
		}
		if adj < minAdjusted {
			minAdjusted = adj
		}
		adjusted[sorted[i].idx] = minAdjusted
	}

	// 拒绝前 k 个（在排序序上）
	for i := 0; i < k; i++ {
		rejected[sorted[i].idx] = true
	}

	return rejected, adjusted
}

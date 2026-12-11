package optimizer

import (
	"fmt"
	"math"
	"math/rand"
	"sort"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件实现 Evaluator 的统计显著判定（D02 §9.4「Bootstrap Confidence Interval 统计显著判定」）。
//
// # 为什么必须换掉固定阈值
//
// Evaluator 早期用固定 30% 阈值判退化（`cand > base*(1+0.30)`），两个方向都错：
//   - 噪声大的指标（go-demo 的 cpu_seconds 量级小、抖动大）退化 20% 可能纯属抖动，
//     却因为没到 30% 被放过 —— 假阴性；
//   - 噪声极小的指标退化 35% 几乎必然是真退化，但同一份数据里 29% 就判不退化 ——
//     阈值在「同一把尺子上量不同噪声的指标」，结论不可比。
//
// 统计检验把「差多少算差」交给分布：差异相对**测量噪声**是否够大（§9.4）。
//
// # 为什么 Bootstrap 与 Welch t 检验都要做，且取更保守的一方
//
//   - Welch t 检验：只假定各组**均值**抽样分布近似正态，不假定两组方差相等。
//     n=3 时方差估计本身抖动很大（自由度只有 2），检验的**功效**低；
//   - Bootstrap（对均值差重采样）：不假定分布形态，但 n=3 时非参数重采样的可用信息
//     只有 3 个取值的组合，百分位区间的实际覆盖率往往低于名义 95%。
//
// 两者在 n 小时的失效方式不同，但**依赖同一批样本**，失效并不独立。所以：
//   - 判定规则：两者都说显著才算显著（任何一个说「不显著 / 无法判定」→ 整体按不显著）；
//   - reason 必须如实写明样本量与两种方法各自的结论，让用户知道这份「显著」有多弱。
//     不能让「两个方法都做了」被误读成「结论很硬」。
//
// # 语义陷阱（写错就是假统计）
//
// 只有**同一测量条件下**的重复采样才是测量噪声：
//   - 普通路径：同一候选的 N 轮采样（benchmark.RunBenchmark 的 computeStats）；
//   - 矩阵路径：同一**用例内部**的 N 个采样窗口（见 benchmark.applyMatrixAggregate 的方差传播）。
//
// 把不同用例（不同并发/请求速率）的取值拼成一个序列做检验，会把「负载差异」当成
// 「测量噪声」—— 那种数据下几乎任何候选都会「显著」。因此本文件**不接受跨用例拼接**，
// 样本的来源由调用方保证（见 sampleFromStats 与 applyMatrixAggregate）。

// 统计判定的固定参数。
//
// # 为什么这三个是常量而「实际效应量门槛」不是（DEC-014）
//
// 判别标准只有一条：**这个数是「客观约定/实现细节」还是「业务判断」**。
// 前者不该开放（开放只会让用户配错，且配错后结论仍然「看起来正常」），
// 后者必须开放（不同指标/业务对「值不值得在意」的答案本来就不同）。
// 实际效应量属于后者，已按指标下放到 MetricSchema.PracticalEffectThreshold。
const (
	// SignificanceAlpha 是双侧显著性水平（95% 置信区间）。
	//
	// # 为什么不开放成配置项（刻意不配）
	//
	// 0.05 是统计学行业约定（95% 置信），不是本平台的业务选择。开放它等于让用户配
	// 「你多怕犯第一类错误」—— 多数用户没有能力判断这个问题的答案，而配错的后果是
	// **静默**的：α 从 0.05 调到 0.20 会让一批噪声被判成显著退化，报告、分类、
	// 事件流全部照常输出，没有任何一处崩溃或告警，只有结论悄悄错了。
	//
	// 反过来说，真有「这里必须更严」的场景，正确做法是**加采样轮次**（缩小置信区间）
	// 而不是放宽/收紧 α：前者提高结论的可靠性，后者只是挪动判决线。
	SignificanceAlpha = adapter.VerificationAlphaV1

	// BootstrapResamples 是 Bootstrap 重采样次数。
	//
	// 取 10000：百分位区间在 2.5% / 97.5% 处的抽样误差约等于 sqrt(p(1-p)/B) ≈ 0.0015，
	// 足以支撑「区间是否跨 0」这种二值判断；再往上加次数只是白烧 CPU（B 到 1e5 的
	// 区间宽度变化远小于 n=3 本身带来的不确定度）。
	//
	// # 为什么不开放成配置项（刻意不配）
	//
	// 这是纯精度/耗时折中，**没有任何业务语义**：用户无法用「我要 20000 次」表达
	// 任何意图，能表达的只有「我愿意多等一会儿」。而它已经是「抽样误差 0.0015」
	// 这个量级之下的无用功 —— 真正的不确定度来自 n=3 的样本本身（见文件头「代价与
	// 已知限制」），把 B 调大不会让结论更可靠，只会更慢。
	BootstrapResamples = adapter.VerificationResamplesV1

	// BootstrapSeed 是 Bootstrap 的固定随机种子。
	//
	// ★ 必须固定：同一个候选重跑评价必须得到同一个结论。否则「同一份数据两次评价，
	// 一次显著一次不显著」会让用户对整份报告失去信任，也会让 CI 里的偶发失败
	// 变成无法复现的幽灵（与 NewRandomSearch(seed) 的可复现性约定一致）。
	// 每次调用都新建 rand.New(NewSource(seed))，不复用全局随机源。
	//
	// 同理**不开放**：它一旦可配，「可复现」就变成「只要你配得和我一样就复现」。
	BootstrapSeed int64 = 20240617
)

// sampleGroup 是一组「同一测量条件下的独立重复采样」。
type sampleGroup struct {
	// Label 是样本来源的可读描述（进 reason，用于说明「哪个指标/哪一方」）。
	Label string
	// N 是独立重复采样次数。
	N int
	// Mean 是样本均值（与报告里展示的均值同一个数）。
	Mean float64
	// SD 是**样本**标准差（n-1 为分母）。
	//
	// 注意与 benchmark.MetricStats.StdDev 的区别：后者是总体标准差（n 为分母），
	// 而 t 检验用的是无偏方差估计。n=3 时两者差 22%，混用会让 p 值系统性偏小。
	SD float64
	// Values 是原始采样值（长度 = N）。为空表示只有摘要统计（矩阵路径的聚合指标）。
	Values []float64
	// FromSummary 为 true 表示没有原始值，SD/N 来自方差传播（参数化重采样）。
	FromSummary bool
}

// usable 表示这组样本能否参与统计检验（至少 2 个独立采样才有方差可言）。
func (s sampleGroup) usable() bool {
	return s.N >= 2 && !math.IsNaN(s.SD) && !math.IsInf(s.SD, 0)
}

// sampleFromStats 从 MetricStats 还原一组可检验的样本。
//
// 优先级：原始值 → 摘要统计（Samples/StdDev）→ 不可用。
// 之所以要退到摘要统计：矩阵路径的聚合指标是「跨用例加权平均」，
// 它无法还原成原始样本（还原就是把不同负载拼成一个序列，见文件头语义陷阱），
// 所以由 benchmark.applyMatrixAggregate 把各用例内部的方差**传播**成
// 「均值的标准误」，再换算回等效的 sd/n 放在这里使用。
func sampleFromStats(label string, st *benchmark.MetricStats) sampleGroup {
	if st == nil {
		return sampleGroup{Label: label}
	}
	if len(st.Values) >= 2 {
		return sampleGroup{
			Label:  label,
			N:      len(st.Values),
			Mean:   st.Mean,
			SD:     sampleStdDev(st.Values, st.Mean),
			Values: append([]float64(nil), st.Values...),
		}
	}
	if st.Samples >= 2 {
		return sampleGroup{
			Label:       label,
			N:           st.Samples,
			Mean:        st.Mean,
			SD:          st.StdDev,
			FromSummary: true,
		}
	}
	n := len(st.Values)
	if st.Samples > n {
		n = st.Samples
	}
	// 只有 1 个（或 0 个）观测：方差不可估，usable() 会是 false。
	return sampleGroup{Label: label, N: n, Mean: st.Mean}
}

// sampleStdDev 计算样本标准差（n-1 为分母），中心用调用方给出的均值。
func sampleStdDev(values []float64, mean float64) float64 {
	n := len(values)
	if n < 2 {
		return 0
	}
	sum := 0.0
	for _, v := range values {
		d := v - mean
		sum += d * d
	}
	return math.Sqrt(sum / float64(n-1))
}

// methodVerdict 是单一统计方法的判定结果。
type methodVerdict struct {
	// Name 是方法名（进 reason）。
	Name string
	// Decided 表示该方法能否给出结论（false = 样本量/方差不足）。
	Decided bool
	// Significant 表示「均值差显著不为 0」。
	Significant bool
	// Stat 是 t 值（Welch）。
	Stat float64
	// DF 是 Welch 自由度（Bootstrap 无此概念，为 0）。
	DF float64
	// PValue 是双侧 p 值（Bootstrap 无此概念，为 0）。
	PValue float64
	// CILow / CIHigh 是 95% 置信区间（均值差 cand - base）。
	CILow  float64
	CIHigh float64
	// Note 是无法判定时的可读原因。
	Note string
}

// Significance 是一次「Bootstrap + Welch 交叉验证」的结论。
type Significance struct {
	// Decided 为 false 表示样本不足或方差退化，任何方法都给不出结论。
	Decided bool
	// Significant 是交叉验证后的最终结论（两者都说显著才算显著）。
	Significant bool
	// ZeroVariance 表示**两侧方差均为 0**（每组 n 个采样值完全相同）。
	//
	// 此时统计检验无法执行（没有噪声可估），但它与「样本太少」是两种不同处境：
	// 确定性 / 量化指标（整数计数、0/1 错误率、被 clamp 的并发）本来就不会抖动，
	// 把这类数据一律判「无法判定」会让确定性的被测程序永远得不到评价
	// （回放台架、规则化 Engine 默认都跑这类程序）。
	// 因此这里如实标注，由调用方改用**最小实际效应量**单独判定，并在 reason 里
	// 明确写「这不是统计结论」—— 判定要能落在数据上，但不能假装它是统计显著。
	ZeroVariance bool
	// Diff 是均值差的点估计（cand - base）。
	Diff float64
	// Base / Cand 是两组的样本摘要（用于 reason 与展示）。
	Base sampleGroup
	Cand sampleGroup
	// Bootstrap / Welch 是两个方法各自的判定。
	Bootstrap methodVerdict
	Welch     methodVerdict
	// Reason 是可直接展示的判定说明（含样本量、两种方法结论、区间/统计量）。
	Reason string

	// ---- 统计引擎接入（BCa + Alpha Spending）----
	//
	// 为什么要同时保留 BCa 与 percentile 两种区间：
	//   - BCa 是**结论依据**（偏态分布下不偏移）
	//   - percentile 是**审计参照**（用户能看到两者差多少，
	//     若差异异常大说明数据分布极端，值得人看一眼）
	//
	// 只留 BCa 的话，BCa 实现若有 bug，用户看不到任何线索。
	BCaLower        float64
	BCaUpper        float64
	PercentileLower float64
	PercentileUpper float64

	// AlphaThreshold 是本次判定实际使用的显著性阈值。
	//
	// 单次查看时等于 α（0.05）；序贯查看时为 alpha spending 的增量。
	// 必须透出：用户看到「不显著」时需要知道是「差异不够」还是
	// 「阈值因为看了很多次而收紧了」。
	AlphaThreshold float64
}

// crossValidate 用 Bootstrap 与 Welch t 检验交叉验证「候选与基线的均值差是否显著」。
//
// 判定规则（客户拍板：不一致时以更保守的为准）：
//   - 任一方法给出了「不显著」→ 整体不显著；
//   - 任一方法**无法判定**（样本不足 / 方差为 0）→ 整体无法判定（不猜）；
//   - 两者都显著 → 显著。
func crossValidate(base, cand sampleGroup) Significance {
	sig := Significance{Base: base, Cand: cand, Diff: cand.Mean - base.Mean}

	// 样本量门槛：1 个观测没有方差，任何检验都只是在编数字。
	if !base.usable() || !cand.usable() {
		sig.Reason = fmt.Sprintf("样本量不足，无法做统计检验（%s n=%d，%s n=%d，至少各需 2 个独立采样）",
			base.Label, base.N, cand.Label, cand.N)
		return sig
	}

	// 方差同时为 0：两组样本各自完全一致。这在压测里通常意味着指标被量化/截断
	// （整数计数、0/1 错误率、被 clamp 的并发），**也可能是**被测程序本身确定性。
	// 两种情况都得不到方差估计，因此任何检验都会把「末位偏差」判成极显著 ——
	// 正是 §9.4 想避免的假显著。如实标注 ZeroVariance，由调用方改用最小实际效应量判定。
	if base.SD == 0 && cand.SD == 0 {
		sig.ZeroVariance = true
		sig.Bootstrap = methodVerdict{Name: "Bootstrap", Note: "两侧样本方差均为 0"}
		sig.Welch = methodVerdict{Name: "Welch t 检验", Note: "两侧样本方差均为 0（无法估计测量噪声）"}
		sig.Reason = fmt.Sprintf(
			"无法判定：%s 与 %s 的样本方差均为 0（各 %d 个采样值完全相同），统计检验无法估计测量噪声",
			base.Label, cand.Label, base.N)
		return sig
	}

	// ---- 统计引擎：BCa 区间 + 单次查看的 alpha 阈值 ----
	//
	// 用 cand 相对 base 的差值做重采样（与 bootstrapDiff 口径一致）。
	fillStatisticalInterval(&sig, base, cand)
	sig.AlphaThreshold = DefaultAlpha

	sig.Bootstrap = bootstrapDiff(base, cand)
	sig.Welch = welchTTest(base, cand)
	sig.Decided, sig.Significant = combineVerdicts(sig.Bootstrap, sig.Welch)
	if !sig.Decided {
		sig.Reason = fmt.Sprintf("无法判定：%s；%s",
			verdictNote(sig.Bootstrap), verdictNote(sig.Welch))
		return sig
	}
	sig.Reason = sig.explain()
	return sig
}

// combineVerdicts 是交叉验证的**唯一**取舍实现（客户拍板：以更保守的为准）。
//
//   - 任一方法无法判定 → 整体无法判定（不猜）；
//   - 两者都显著 → 显著；
//   - 其余（含一显一不显）→ 不显著。
//
// 抽成独立函数的原因是这条规则必须能被**单独**证伪：混在 crossValidate 里就没法
// 构造「两种方法结论不一致」的用例来验证取舍方向（真实数据里很难恰好造出分歧，
// 而规则本身写反了不会让任何真实用例变红 —— 那才是最危险的假通过）。
func combineVerdicts(bootstrap, welch methodVerdict) (decided, significant bool) {
	if !bootstrap.Decided || !welch.Decided {
		return false, false
	}
	return true, bootstrap.Significant && welch.Significant
}

// verdictNote 返回方法的可读说明（无法判定时说明原因，否则给出统计量）。
func verdictNote(v methodVerdict) string {
	if !v.Decided {
		if v.Note != "" {
			return v.Name + " " + v.Note
		}
		return v.Name + " 无法判定"
	}
	return v.describe()
}

// describe 把方法结果写成人可读的一行（区间 + 统计量 + 结论）。
func (v methodVerdict) describe() string {
	verdict := "不显著"
	if v.Significant {
		verdict = "显著"
	}
	switch v.Name {
	case "Welch t 检验":
		return fmt.Sprintf("Welch t 检验 t=%.3f，df=%.2f，p=%.4f，95%% 置信区间 [%.4g, %.4g]（%s）",
			v.Stat, v.DF, v.PValue, v.CILow, v.CIHigh, verdict)
	default:
		return fmt.Sprintf("Bootstrap 95%% 置信区间 [%.4g, %.4g]（%s）", v.CILow, v.CIHigh, verdict)
	}
}

// explain 生成完整的交叉验证说明（含样本量、两种方法结论、不一致时的取舍）。
func (s *Significance) explain() string {
	if !s.Decided {
		return s.Reason
	}
	head := fmt.Sprintf("%s n=%d 均值 %.4g（sd %.4g） vs %s n=%d 均值 %.4g（sd %.4g），均值差 %.4g",
		s.Base.Label, s.Base.N, s.Base.Mean, s.Base.SD,
		s.Cand.Label, s.Cand.N, s.Cand.Mean, s.Cand.SD, s.Diff)

	agreed := s.Bootstrap.Significant == s.Welch.Significant
	tail := fmt.Sprintf("%s；%s", s.Bootstrap.describe(), s.Welch.describe())
	if s.Base.FromSummary || s.Cand.FromSummary {
		// 矩阵路径：没有原始样本，Bootstrap 走参数化重采样（按 N(Mean, SD) 抽）。
		// 必须说出来：它的覆盖率依赖正态假设，用户有权知道这条「显著」的成色。
		tail += "（样本来自聚合摘要/方差传播，无原始采样值，Bootstrap 用参数化重采样，覆盖率依赖正态假设）"
	}
	switch {
	case agreed && s.Significant:
		return head + "：" + tail + "；两种方法一致判显著"
	case agreed:
		return head + "：" + tail + "；两种方法一致判不显著"
	default:
		return head + "：" + tail + "；两种方法结论不一致，按更保守的一方（不显著）处理"
	}
}

// bootstrapDiff 对「候选均值 - 基线均值」做 95% Bootstrap 百分位区间。
//
// 判定：区间不含 0 → 显著。
// 复现性：固定种子 + 每次调用新建随机源 ⇒ 同一份数据永远得到同一个区间。
func bootstrapDiff(base, cand sampleGroup) methodVerdict {
	v := methodVerdict{Name: "Bootstrap"}
	if !base.usable() || !cand.usable() {
		v.Note = fmt.Sprintf("样本量不足（n=%d / n=%d）", base.N, cand.N)
		return v
	}

	rnd := rand.New(rand.NewSource(BootstrapSeed))
	diffs := make([]float64, BootstrapResamples)
	for i := range diffs {
		diffs[i] = resampleMean(cand, rnd) - resampleMean(base, rnd)
	}
	sort.Float64s(diffs)
	v.CILow = quantileSorted(diffs, SignificanceAlpha/2)
	v.CIHigh = quantileSorted(diffs, 1-SignificanceAlpha/2)
	v.Decided = true
	// 区间整体 > 0 或整体 < 0 ⇒ 均值差显著不为 0。
	v.Significant = v.CILow > 0 || v.CIHigh < 0
	return v
}

// resampleMean 从一组样本里重采样出一次「均值的抽样实现」。
//
//   - 有原始值：非参数 Bootstrap（放回抽样 N 次求均值）；
//   - 只有摘要统计（矩阵路径的聚合指标）：参数化 Bootstrap（按 N(Mean, SD) 抽 N 个再求均值）。
//     这不是「假装有数据」——它是标准做法，且 sd 本身是由各用例内部窗口分布传播来的真实量；
//     但覆盖率依赖正态假设，因此 reason 里会标注样本来源为「聚合摘要」。
func resampleMean(s sampleGroup, rnd *rand.Rand) float64 {
	if len(s.Values) > 0 {
		sum := 0.0
		for i := 0; i < s.N; i++ {
			sum += s.Values[rnd.Intn(len(s.Values))]
		}
		return sum / float64(s.N)
	}
	if s.SD <= 0 {
		return s.Mean
	}
	sum := 0.0
	for i := 0; i < s.N; i++ {
		sum += rnd.NormFloat64()*s.SD + s.Mean
	}
	return sum / float64(s.N)
}

// welchTTest 做 Welch 双样本 t 检验（不假定两组方差相等）。
//
// t = (m2-m1)/sqrt(s1²/n1 + s2²/n2)，自由度用 Welch–Satterthwaite 公式。
// 双侧 p = I_{df/(df+t²)}(df/2, 1/2)（正则化不完全 Beta 函数）。
// 置信区间用同一自由度下的 t 临界值反推（二分法求上 2.5% 分位）。
func welchTTest(base, cand sampleGroup) methodVerdict {
	v := methodVerdict{Name: "Welch t 检验"}
	if !base.usable() || !cand.usable() {
		v.Note = fmt.Sprintf("样本量不足（n=%d / n=%d）", base.N, cand.N)
		return v
	}

	v1 := base.SD * base.SD / float64(base.N)
	v2 := cand.SD * cand.SD / float64(cand.N)
	se := math.Sqrt(v1 + v2)
	if se == 0 {
		// 两组方差之和为 0（两侧 sd 都为 0 的极端情形已在 crossValidate 拦下；
		// 这里兜住「一侧 sd=0、另一侧 n 极大导致下溢」这类数值边界）。
		if base.Mean == cand.Mean {
			v.Decided = true
			v.CILow, v.CIHigh = 0, 0
			return v
		}
		v.Note = "标准误为 0（样本方差退化为 0），无法计算 t 统计量"
		return v
	}

	diff := cand.Mean - base.Mean
	t := diff / se

	// Welch–Satterthwaite 自由度。
	num := (v1 + v2) * (v1 + v2)
	den := 0.0
	if base.N > 1 && v1 > 0 {
		den += v1 * v1 / float64(base.N-1)
	}
	if cand.N > 1 && v2 > 0 {
		den += v2 * v2 / float64(cand.N-1)
	}
	if den == 0 {
		v.Note = "自由度无法估计（两组方差均为 0）"
		return v
	}
	df := num / den

	// 双侧 p：P(|T| >= |t|) = I_{df/(df+t²)}(df/2, 1/2)。
	p := regIncBeta(df/2, 0.5, df/(df+t*t))

	// 置信区间：diff ± t_crit(df, alpha/2) * se。
	tcrit, ok := tCritical(df, SignificanceAlpha/2)
	if !ok {
		v.Note = fmt.Sprintf("t 临界值求解失败（df=%.2f）", df)
		return v
	}

	v.Decided = true
	v.Stat = t
	v.DF = df
	v.PValue = p
	v.CILow = diff - tcrit*se
	v.CIHigh = diff + tcrit*se
	v.Significant = p < SignificanceAlpha
	return v
}

// tCritical 用二分法求学生 t 分布的上 tail 分位点（P(T > x) = tail）。
//
// 直接用 CDF 二分而不是实现完全 Beta 的逆函数：t 分布 CDF 单调，
// 60 次二分即可把区间压到 1e-15 量级，代码量与出错面都小得多。
func tCritical(df, tail float64) (float64, bool) {
	if tail <= 0 || tail >= 1 || df <= 0 {
		return 0, false
	}
	// 双侧检验的 CDF 形式：P(|T| >= t) = I_{df/(df+t²)}(df/2, 1/2) = 2*tail
	twoTailed := 2 * tail
	lo, hi := 0.0, 1.0
	for twoTailedP(hi, df) > twoTailed && hi < 1e6 {
		hi *= 2
	}
	if hi >= 1e6 {
		return 0, false
	}
	for i := 0; i < 200; i++ {
		mid := (lo + hi) / 2
		if twoTailedP(mid, df) > twoTailed {
			lo = mid
		} else {
			hi = mid
		}
		if hi-lo < 1e-12 {
			break
		}
	}
	return (lo + hi) / 2, true
}

// twoTailedP 返回 t 分布下 P(|T| >= t)（df 自由度）。
func twoTailedP(t, df float64) float64 {
	if t <= 0 {
		return 1
	}
	return regIncBeta(df/2, 0.5, df/(df+t*t))
}

// regIncBeta 计算正则化不完全 Beta 函数 I_x(a, b)（Numerical Recipes 的连分式实现）。
func regIncBeta(a, b, x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	lgAB, _ := math.Lgamma(a + b)
	lgA, _ := math.Lgamma(a)
	lgB, _ := math.Lgamma(b)
	bt := math.Exp(lgAB - lgA - lgB + a*math.Log(x) + b*math.Log1p(-x))
	if x < (a+1)/(a+b+2) {
		return bt * betaContinuedFraction(a, b, x) / a
	}
	return 1 - bt*betaContinuedFraction(b, a, 1-x)/b
}

// betaContinuedFraction 用 Lentz 算法计算不完全 Beta 的连分式部分。
func betaContinuedFraction(a, b, x float64) float64 {
	const (
		maxIter = 300
		eps     = 3e-14
		fpMin   = 1e-300
	)
	qab := a + b
	qap := a + 1
	qam := a - 1

	c := 1.0
	d := 1 - qab*x/qap
	if math.Abs(d) < fpMin {
		d = fpMin
	}
	d = 1 / d
	h := d
	for m := 1; m <= maxIter; m++ {
		mf := float64(m)
		m2 := 2 * mf

		aa := mf * (b - mf) * x / ((qam + m2) * (a + m2))
		d = 1 + aa*d
		if math.Abs(d) < fpMin {
			d = fpMin
		}
		c = 1 + aa/c
		if math.Abs(c) < fpMin {
			c = fpMin
		}
		d = 1 / d
		h *= d * c

		aa = -(a + mf) * (qab + mf) * x / ((a + m2) * (qap + m2))
		d = 1 + aa*d
		if math.Abs(d) < fpMin {
			d = fpMin
		}
		c = 1 + aa/c
		if math.Abs(c) < fpMin {
			c = fpMin
		}
		d = 1 / d
		del := d * c
		h *= del
		if math.Abs(del-1) < eps {
			break
		}
	}
	return h
}

// quantileSorted 在**已排序**切片上取分位点（线性插值）。
func quantileSorted(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	pos := p * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	if lo+1 >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[lo+1]*frac
}

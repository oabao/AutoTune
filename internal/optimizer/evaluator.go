package optimizer

import (
	"fmt"
	"math"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 候选分类（D02 §9.3）。
const (
	ClassInvalid       = "INVALID"
	ClassInfeasible    = "INFEASIBLE"
	ClassRegression    = "REGRESSION"
	ClassValid         = "VALID"          // 通过前三步，待 Pareto 排序
	ClassParetoOptimal = "PARETO_OPTIMAL" // 非支配成员
	ClassDominated     = "DOMINATED"      // 被其他候选支配
	ClassPromising     = "PROMISING"      // 尚需更多实验（样本不足或差异不显著）
	ClassApproved      = "APPROVED"
)

// defaultPracticalEffect 是「最小实际效应量」的**平台缺省值**（minimum practical effect，5%）。
//
// # 它与「统计显著」是两个独立的问题
//
// 统计显著只回答「差异是不是噪声」，不回答「差异值不值得在意」。n 一大，
// 退化 0.5% 也能统计显著（区间收得足够窄），但压测的复现性（容器调度、CPU 频率漂移、
// 客户端抖动）本身就在这个量级上 —— 把这种候选判成 REGRESSION 等于用统计学的名义
// 扔掉本来正确的候选，用户会认为平台在乱报。所以退化必须**同时**满足：
//
//	① 统计显著（crossValidate）；② 退化幅度 ≥ 该指标的效应量门槛。
//
// 只满足 ① 不满足 ② 的候选不判退化，但**必须**在 reason 里说明（不静默吞掉）。
//
// # 它是**缺省值**，不是唯一门槛（DEC-014 修正）
//
// 上一版注释写着「需要更严/更松时改这一个常量即可（唯一的扩展点）」。那句话是错的：
//
//   - **改代码重编译不算扩展点** —— 能扩展的必须是不改代码就能变的东西；
//   - 这个值是**指标级客观属性**，不是平台级策略。P99 延迟的「有意义变化」和吞吐的
//     「有意义变化」不是一个量级，CPU 秒和内存分配也不是。压成一个全平台数字，
//     等于用同一把尺子量噪声结构完全不同的指标，结论在指标之间不可比。
//
// 现在的解析链（见 practical_effect.go）：指标自己声明的
// `MetricSchema.PracticalEffectThreshold` 优先；**未声明**才回落本常量，
// 且回落这件事会写进判定原因（`阈值来源：平台缺省`），用户不必猜这个数从哪来。
//
// # 为什么是 5%，而不是历史上的 30%
//
// 历史上的 30%（原 regressionThreshold）是**噪声挡板**，不是效应量门槛：那时判据里
// 完全没有方差信息，只能靠「大得离谱」来避免误判，代码注释本身就写明了
// 「后续接入 Bootstrap CI 后收紧为统计显著判定」。既然噪声已经交给统计检验，
// 30% 就只剩「实际效应量」这一个含义 —— 而把「实际效应量」定成 30% 是荒谬的：
// 统计显著、退化 29% 的候选会被判 VALID 进 Pareto 前沿。因此这里收紧到 5%。
//
// # 5% 作为**缺省值**的成色（不要把它当严谨结论）
//
// 它不是测出来的数，只是一个「压测场景里典型可感知量级」的占位。实测（DEC-014 正文
// 有数据）显示 go-demo / js-demo 的轮间相对标准差是 5%~30%，也就是说 5% 对这些
// 指标其实**低于噪声带**。因此缺省值只能当作「没人声明时的兜底」：有实测依据的
// Adapter 应当自己声明，未声明的指标会如实标成「平台缺省」—— 这是刻意保留的
// 信号，不是遗漏。
const defaultPracticalEffect = adapter.VerificationDefaultEffectV1

// minRoundsForStatisticalVerdict 是「初筛最少轮次」（D04 §11.2）。
//
// 它与统计检验的 n≥2 门槛是**两道独立闸门**：n≥2 只保证方差可估，
// 而 3 轮初筛是设计约定的最小可比较粒度。两者都要过，宁可多跑一轮。
//
// # 为什么不开放成可配置项（DEC-014 结论，刻意不配）
//
// 它已经被**任务级的 `Rounds`** 间接控制：用户把 Rounds 配成 2，本常量会让每个候选
// 落在 PROMISING（「采样轮次不足」），而不是偷偷判 VALID。也就是说「想少跑几轮」
// 这个真实需求已经有入口，再开一个配置就变成两个旋钮控制同一件事，且两者冲突时
// （Rounds=5 而 minRounds=6）没有任何合理解释。多一个旋钮不增加控制力，只增加
// 「配了但没用」的可能。
const minRoundsForStatisticalVerdict = adapter.VerificationMinRoundsV1

// Evaluation 是独立评价结果（D02 §9.2 评价六步）。
type Evaluation struct {
	Classification string             `json:"classification"`
	Metrics        map[string]float64 `json:"metrics"`
	Correctness    bool               `json:"correctness"`
	// Reason 是「为什么得到这个分类」的可读原因。
	//
	// 必须透出的理由：只报「INVALID」而不给原因，用户看到的就是「候选无效（无指标）」，
	// 完全无法判断是被测程序的问题、候选配置的问题还是平台注入的问题 ——
	// 真实事故（node 拒绝启动因为 NODE_OPTIONS 里有非法 flag）就是因此被误读成
	// 「模型生成的候选质量差」，实际是平台 bug，白白浪费了几轮实验预算。
	//
	// VALID 一般为空；但**统计显著但效应量不足**这类「不阻断但用户应该知道」的观察
	// 会写在这里（见 defaultPracticalEffect）。因此不能把非空的 Reason 一律当失败原因用。
	Reason string `json:"reason,omitempty"`
}

// Evaluate 按评价六步对单个候选做独立评价（D02 §9.2）。
//
// 前三步（正确性→约束→性能）在此完成，性能步用统计显著判定（§9.4）；
// Pareto 非支配排序由 Candidate Manager 在候选集合层完成。
//
// 本函数是「只有基线均值」的兼容入口：基线没有保留采样分布时无法做双样本检验，
// 性能步会如实判 PROMISING 并在 reason 里说明「基线未保留分布」。
// 生产路径请用 EvaluateWithBaselineStats 把基线分布一起传进来。
func Evaluate(res *benchmark.BenchmarkResult, baseline map[string]float64, goal *Goal) *Evaluation {
	return EvaluateWithBaselineStats(res, baseline, nil, goal)
}

// EvaluateWithBaselineStats 是带基线分布的评价入口（生产路径）。
//
// baseline 是各指标均值（报告/前端契约，保持不变）；baselineStats 是同一批基线结果的
// 每指标采样分布（统计判定用，可为 nil）。两者必须来自**同一次**基线采集，
// 否则均值与其分布讲的不是同一件事。
//
// 效应量门槛取自 goal.PracticalEffects（指标声明优先，未声明回落平台缺省）：
// 调用方（Engine.Run / Runner.Run）在拿到 Adapter 后用
// goal.WithPracticalEffects(manifest.PracticalEffects()) 填好再传进来。
// 传原始 goal（不带声明）也能跑，此时全部按平台缺省判定，且 reason 会写明
// 「阈值来源：平台缺省」—— 少了一层语义但绝不假装是声明过的。
func EvaluateWithBaselineStats(res *benchmark.BenchmarkResult, baseline map[string]float64,
	baselineStats map[string]benchmark.MetricStats, goal *Goal) *Evaluation {
	eval := &Evaluation{
		Correctness: res.Correctness.Passed,
		Metrics:     extractMeans(res),
	}

	// 1. Correctness Check（D02 §9.2）。
	if !res.Correctness.Passed {
		eval.Classification = ClassInvalid
		eval.Reason = strings.TrimSpace(res.Correctness.Reason)
		if eval.Reason == "" {
			// 适配器没给原因：明确说出来，而不是留空让读报告的人以为「没有原因可查」。
			eval.Reason = "正确性校验未通过（适配器未给出具体原因）"
		}
		return eval
	}

	// 2. Constraint Check（硬约束，D02 §9.2 / D07 §2.3）。
	for _, c := range goal.Constraints {
		v, ok := eval.Metrics[c.Metric]
		if !ok {
			// 指标缺失或约束不满足：保守判 INFEASIBLE（不能证明满足硬约束）。
			eval.Classification = ClassInfeasible
			eval.Reason = fmt.Sprintf("缺少约束所需指标 %s（无法证明满足硬约束）", c.Metric)
			return eval
		}
		if !c.Check(v) {
			eval.Classification = ClassInfeasible
			eval.Reason = fmt.Sprintf("约束不满足：%s=%.4f", c.Metric, v)
			return eval
		}
	}

	if v := goal.verification; v != nil {
		if reason := verificationEvidence(v, goal, res, baseline, baselineStats); reason != "" {
			eval.Classification, eval.Reason = ClassPromising, reason
			return eval
		}
	}

	// 3. Performance Comparison（与基线比，D02 §9.2 + §9.4 统计显著判定）。
	notes := make([]string, 0, len(goal.Minimize))
	if baseline != nil {
		class, reason := compareWithBaseline(eval.Metrics, res, baseline, baselineStats, goal, &notes)
		if class != "" {
			eval.Classification = class
			eval.Reason = reason
			return eval
		}
	}

	// 4. Statistical Confidence：轮次不足标记 PROMISING（D02 §9.3 / D04 §11.2 初筛 3 轮）。
	if res.Rounds < minRoundsForStatisticalVerdict {
		eval.Classification = ClassPromising
		eval.Reason = fmt.Sprintf("采样轮次不足（%d < %d），暂无法做统计判定", res.Rounds, minRoundsForStatisticalVerdict)
		return eval
	}

	eval.Classification = ClassValid
	// 走到这里说明性能步没有阻断结论；仍有「显著但效应量不足」这类观察时透出去，
	// 否则用户只看到 VALID，无从知道平台其实测到了一个统计显著的小幅退化。
	if len(notes) > 0 {
		eval.Reason = strings.Join(notes, "；")
	}
	return eval
}

// compareWithBaseline 是性能步（D02 §9.2 第 3 步）的唯一实现。
//
// 返回 (class, reason)：class 为空表示「无阻断结论，继续往下走」，此时 reason 也是空的，
// 补充观察写进 notes（会被挂到 VALID 上）。
//
// 判定规则（客户拍板）：
//   - 统计显著且退化幅度 ≥ 该指标的效应量门槛 → REGRESSION；
//   - 统计显著但退化幅度 < 该指标的效应量门槛 → 不判退化，写进 notes；
//   - 差异不显著 / 样本不足 → PROMISING（宁可多跑一轮也不下错结论）；
//   - 统计显著且改善 → 不阻断（继续后面步骤，不直接判 VALID）。
//
// 门槛按指标名从 goal 解算（指标声明优先，未声明回落平台缺省），解算结果连同**来源**
// 一起传给 judgeMetricChange —— 判定函数是纯函数，不做查表（理由见 practical_effect.go）。
func compareWithBaseline(cand map[string]float64, res *benchmark.BenchmarkResult,
	baseline map[string]float64, baselineStats map[string]benchmark.MetricStats,
	goal *Goal, notes *[]string) (string, string) {

	var (
		regressions []string
		undecided   []string
	)

	for _, m := range goal.Minimize {
		baseMean, baseOK := baseline[m]
		if !baseOK {
			// 基线没有这个指标：无从比较（典型原因：基线走 once 而候选走 serve，
			// 指标名与量纲都不同）。这里不做任何判定，也不臆造基线。
			continue
		}
		candMean, candOK := cand[m]
		if !candOK {
			// 基线有、候选没有：**不能**当成「没退化」静默跳过（那会让明显缺数据的候选
			// 直接变 VALID）。判 PROMISING 并说明缺的是哪个指标。
			undecided = append(undecided, fmt.Sprintf(
				"候选结果缺少目标指标 %s（基线有 %.4g），无法比较，需重跑补齐", m, baseMean))
			continue
		}

		baseSample := sampleFromStats("基线 "+m, baselineSampleStats(baselineStats, m, baseMean))
		candSample := sampleFromStats("候选 "+m, metricStatsOf(res, m, candMean))
		outcome, detail := judgeMetricChange(m, baseMean, candMean, crossValidate(baseSample, candSample),
			goal.practicalEffectFor(m))
		switch outcome {
		case diffRegression:
			regressions = append(regressions, detail)
		case diffUndecided:
			undecided = append(undecided, detail)
		default:
			// 实质改善，或不具实际意义的差异：都不阻断，但都要让用户看到。
			*notes = append(*notes, detail)
		}
	}

	// REGRESSION 优先于 PROMISING：已经确认显著退化，再谈「另一指标不确定」没有意义。
	if len(regressions) > 0 {
		return ClassRegression, strings.Join(regressions, "；")
	}
	if len(undecided) > 0 {
		return ClassPromising, strings.Join(undecided, "；")
	}
	return "", ""
}

// diffOutcome 是单个目标指标差异的判定结果。
type diffOutcome int

const (
	// diffUndecided：证据不足（样本太少 / 差异不显著 / 候选缺指标）⇒ PROMISING。
	diffUndecided diffOutcome = iota
	// diffNoMeaningfulDifference：有足够证据表明差异不具实际意义（含统计显著但效应量 < 门槛）。
	diffNoMeaningfulDifference
	// diffRegression：实质退化。
	diffRegression
	// diffImprovement：实质改善。
	diffImprovement
)

// judgeMetricChange 把一个指标的「统计结论 + 效应量」合成最终判定。
//
// 这里是「统计显著 ≠ 实际重要」这条经典问题的收敛点：
//   - 统计显著只回答「差异是不是噪声」；退化是否值得判 REGRESSION 还要过
//     **该指标的效应量门槛**（eff）这一关；
//   - 两侧方差均为 0 时统计检验不适用，此时**只**用效应量判定，并在 reason 里写明
//     「这不是统计结论」（不做静默降级，也不假装做过统计）。
//
// eff 由调用方解算好传进来（compareWithBaseline 里按指标名查 Goal）。本函数**不做**
// 查表、不读 Goal ⇒ 它可以被单测穷举（任意 Significance × 任意门槛组合），
// 而「阈值来源」也随 eff 一起进来，保证每条 reason 都能追溯到「谁的 10%」。
func judgeMetricChange(metric string, baseMean, candMean float64, sig Significance,
	eff practicalEffect) (diffOutcome, string) {
	rel, relDefined := relativeDelta(baseMean, candMean)

	if sig.Decided {
		if !sig.Significant {
			return diffUndecided, fmt.Sprintf("指标 %s 的差异不显著，无法判定是否退化：%s", metric, sig.Reason)
		}
		if candMean > baseMean {
			if !relDefined {
				// 基线为 0 且候选 > 0：相对幅度无定义，但「从 0 变正」本身已是实质变化。
				return diffRegression, fmt.Sprintf(
					"指标 %s 相对基线退化（基线为 0，相对幅度无定义；候选 %.4g > 0）：%s；判定退化",
					metric, candMean, sig.Reason)
			}
			if rel < eff.Threshold {
				return diffNoMeaningfulDifference, fmt.Sprintf(
					"指标 %s 统计显著退化 %.2f%%，但未达 %s（统计显著 ≠ 实际重要），不判退化：%s",
					metric, rel*100, eff.describe(), sig.Reason)
			}
			return diffRegression, fmt.Sprintf(
				"指标 %s 相对基线退化 %.1f%%（≥ %s）：%s；判定退化",
				metric, rel*100, eff.describe(), sig.Reason)
		}
		return diffImprovement, fmt.Sprintf(
			"指标 %s 相对基线改善 %.1f%%（统计显著）：%s", metric, -rel*100, sig.Reason)
	}

	if sig.ZeroVariance {
		// 没有噪声可估 ⇒ 统计检验不适用；确定性指标（整数计数 / 0/1 错误率 / 被 clamp
		// 的并发 / 完全确定性的被测程序）只能靠效应量回答「差得够不够多」。
		if !relDefined {
			return diffRegression, fmt.Sprintf(
				"指标 %s 由基线 0 变为 %.4g：%s；改用「基线为 0 时任何上升都是实质退化」判定为退化",
				metric, candMean, sig.Reason)
		}
		prefix := fmt.Sprintf("指标 %s 变化 %.2f%%：%s；改用「%s」判定（这不是统计结论）",
			metric, rel*100, sig.Reason, eff.describe())
		switch {
		case math.Abs(rel) < eff.Threshold:
			return diffNoMeaningfulDifference, prefix + fmt.Sprintf("：|%.2f%%| < %.6g%%，不判退化也不判改善",
				rel*100, eff.Threshold*100)
		case candMean > baseMean:
			return diffRegression, prefix + fmt.Sprintf("：退化 %.2f%% ≥ %.6g%%，判定退化",
				rel*100, eff.Threshold*100)
		default:
			return diffImprovement, prefix + fmt.Sprintf("：改善 %.2f%% ≥ %.6g%%",
				-rel*100, eff.Threshold*100)
		}
	}

	return diffUndecided, fmt.Sprintf("指标 %s：%s", metric, sig.Reason)
}

// relativeDelta 返回候选相对基线的变化率（cand/base - 1）。
//
// 第二个返回值为 false 表示相对幅度无定义（基线为 0 而候选非 0）——
// 这时**不能**返回 +Inf 后拿去比阈值，那会让 reason 里出现「退化 +Inf%」，
// 也会把「基线 0、候选 0.0001」这种量化噪声判成退化。
func relativeDelta(base, cand float64) (float64, bool) {
	if base == 0 {
		if cand == 0 {
			return 0, true
		}
		return 0, false
	}
	return cand/base - 1, true
}

// baselineSampleStats 取基线的采样分布；缺失时退回「只有一个均值」的退化表示。
//
// 退回而不是报错：均值本身仍是有效信息，只是无法做统计检验。
// 这条路径最终会被 crossValidate 判 INSUFFICIENT 并把原因写进 reason，
// 因此不会出现「假装做了统计」。
func baselineSampleStats(stats map[string]benchmark.MetricStats, metric string, mean float64) *benchmark.MetricStats {
	if st, ok := stats[metric]; ok {
		return &st
	}
	return &benchmark.MetricStats{Mean: mean}
}

// metricStatsOf 取候选结果的指标统计量；缺失时退回「只有一个均值」的退化表示。
func metricStatsOf(res *benchmark.BenchmarkResult, metric string, mean float64) *benchmark.MetricStats {
	if res != nil {
		if st, ok := res.Metrics[metric]; ok && st != nil {
			return st
		}
	}
	return &benchmark.MetricStats{Mean: mean}
}

// extractMeans 从 BenchmarkResult 提取各指标均值。
func extractMeans(res *benchmark.BenchmarkResult) map[string]float64 {
	out := make(map[string]float64, len(res.Metrics))
	for name, stats := range res.Metrics {
		out[name] = stats.Mean
	}
	return out
}

// ExtractMetricStats 提取 BenchmarkResult 的每指标统计量（值拷贝）。
//
// 供上层把**基线分布**线程化到候选评价里（EvaluateWithBaselineStats）：
// 只有均值而没有分布的基线无法做统计检验，回归判定会退化成「无法判定」。
func ExtractMetricStats(res *benchmark.BenchmarkResult) map[string]benchmark.MetricStats {
	if res == nil || len(res.Metrics) == 0 {
		return nil
	}
	out := make(map[string]benchmark.MetricStats, len(res.Metrics))
	for name, stats := range res.Metrics {
		if stats == nil {
			continue
		}
		copied := *stats
		if len(stats.Values) > 0 {
			copied.Values = append([]float64(nil), stats.Values...)
		}
		out[name] = copied
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

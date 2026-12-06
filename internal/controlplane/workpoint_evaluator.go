package controlplane

// 本文件提供「工作点判定」的**生产默认实现**（N7）。
//
// 背景（N7 缺陷）：
//
//	`VerifyDeps.WorkPointEvaluator` 原先只是一个注入点，
//	生产代码从未给过它一个值。于是「契约声明了目标工作点」⇒
//	`nodeCheckWorkPoint` 直接调 nil 函数 ⇒ **panic**。
//
// 修法有两半，缺一不可：
//
//	① 判定侧：nil ⇒ NodeBlocked + WORKPOINT_EVALUATOR_MISSING（不崩、不假通过）
//	② 供给侧：提供**可用**的默认实现，让「声明了工作点」这件事能被真正判定
//
// 只有 ① 会得到一个「永远 BLOCKED」的假修复；只有 ② 会保留 panic 风险。
//
// 为什么默认实现放在 controlplane 而不是 experiment：
//
//	它读的是 experiment.MetricSample，产出的是「是否达到工作点」，
//	是**控制面的判定策略**，不是领域事实。依赖方向保持
//	controlplane → experiment 单向。

import (
	"math"
	"sort"

	"rsi-platform/internal/experiment"
)

// WorkPointCriteria 是默认工作点判定的**多维判据**。
//
// 「多维」不是装饰：只用吞吐判定会被「单轮峰值」骗 ——
// 一次 GC 暂停刚好躲开测量窗口，或负载没压满时的短暂冲高，
// 都会让吞吐看起来很漂亮，而这个数字不代表程序能**持续承载**。
//
// 因此判定分三层，逐层收紧：
//
//	① 样本量   —— 有效样本数够不够（不够就没有「中位数」可言）
//	② 持续性   —— 吞吐中位数达标 + 达标轮次占比达标（排除单轮离群）
//	③ 契约维度 —— 达标轮次里的延迟/并发度指标必须有效且在界内
//
// **平台不硬编码领域阈值**：`MaxLatency` / `MinConcurrency` 为零时
// 只做「有效性校验」（有限、正数），阈值由领域配置给出。
// 平台凭空定一个「p99 ≤ 50ms 才算好」的常数，等于把某一类程序的
// 经验写成所有程序的硬约束。
type WorkPointCriteria struct {
	// ThroughputMetrics 是按优先级排列的吞吐指标候选名。
	//
	// 取「第一个在样本里出现过的」。用候选列表而不是单一名字：
	// 不同 Adapter 的历史指标名不同（throughput / qps / req_per_sec），
	// 硬编码一个名字会让一半程序「算不出工作点」——
	// 而算不出时的处置是判 FAILED，等于把命名差异变成淘汰理由。
	ThroughputMetrics []string
	// LatencyMetrics 是延迟指标候选名。空切片 = 关闭延迟维度。
	LatencyMetrics []string
	// MaxLatency 是延迟上限（同单位由指标决定）。
	//
	// <=0 表示**不设阈值**，只校验取值有效（有限且为正）。
	MaxLatency float64
	// ConcurrencyMetrics 是并发度指标候选名。空切片 = 关闭并发度维度。
	ConcurrencyMetrics []string
	// MinConcurrency 是并发度下限。<=0 表示不设阈值，只校验取值有效。
	MinConcurrency float64
	// MinRepeats 是判定所需的最少有效样本数。<=0 时取 experiment.MinRepeats。
	MinRepeats int
	// SustainedRatio 是「达标轮次」所需的最低占比（0,1]。
	//
	// <=0 时取默认值 DefaultSustainedRatio。
	// 语义：不是「曾经冲到过目标」，而是「多数轮次都在目标之上」。
	SustainedRatio float64
}

// DefaultSustainedRatio 是达标轮次占比的默认下限。
//
// 取 2/3 的理由：n=3 时要求 2 轮达标 —— 允许一轮离群（GC、页缺失），
// 但不允许「3 轮里只有 1 轮达标」还被算成「达到工作点」。
// 比 1.0 宽松是为了不把「偶发一轮低于目标」的候选直接淘汰，
// 那属于统计噪声而非容量不足。
const DefaultSustainedRatio = 2.0 / 3.0

// DefaultWorkPointCriteria 返回生产默认判据。
//
// 指标名列表覆盖了本项目 Adapter 与常见 benchmark 输出的命名。
// 全部**只做有效性校验**，不设领域阈值 —— 见 WorkPointCriteria 的说明。
func DefaultWorkPointCriteria() WorkPointCriteria {
	return WorkPointCriteria{
		ThroughputMetrics: []string{
			"throughput", "throughput_rps", "qps", "req_per_sec", "ops_per_sec",
		},
		LatencyMetrics: []string{
			"latency_p99", "p99", "latency_p99_ms", "latency",
		},
		MaxLatency: 0, // 领域阈值，平台不猜
		ConcurrencyMetrics: []string{
			"concurrency", "workers", "parallelism",
		},
		MinConcurrency: 0, // 领域阈值，平台不猜
		MinRepeats:     experiment.MinRepeats,
		SustainedRatio: DefaultSustainedRatio,
	}
}

// withDefaults 补齐零值字段。
//
// 为什么必须补：`WorkPointEvaluator` 是注入的函数类型，调用方可能
// 只设一两个字段就想用（例如只改 MaxLatency）。零值的
// MinRepeats=0 会让「0 个样本」也通过判定 —— 那是静默放行。
func (c WorkPointCriteria) withDefaults() WorkPointCriteria {
	out := c
	if len(out.ThroughputMetrics) == 0 {
		out.ThroughputMetrics = DefaultWorkPointCriteria().ThroughputMetrics
	}
	if out.MinRepeats <= 0 {
		out.MinRepeats = experiment.MinRepeats
	}
	if out.SustainedRatio <= 0 || out.SustainedRatio > 1 {
		out.SustainedRatio = DefaultSustainedRatio
	}
	return out
}

// NewWorkPointEvaluator 按判据构造判定函数。
//
// 返回的签名与 `VerifyDeps.WorkPointEvaluator` 一致，
// 可直接赋值注射：`VerifyDeps{WorkPointEvaluator: NewWorkPointEvaluator(c)}`。
func NewWorkPointEvaluator(c WorkPointCriteria) func(target float64, samples []experiment.MetricSample) (bool, float64) {
	c = c.withDefaults()
	return func(target float64, samples []experiment.MetricSample) (bool, float64) {
		return evaluateWorkPoint(c, target, samples)
	}
}

// DefaultWorkPointEvaluator 是**生产默认**工作点判定器。
//
// 语义（「达到目标工作点」的确切含义）：
//
//	达到目标工作点 ⟺ 全部满足
//	  ① 有效样本（!Unusable）数 ≥ MinRepeats
//	  ② 吞吐指标中位数 ≥ target
//	  ③ 吞吐 ≥ target 的轮次占比 ≥ SustainedRatio
//	  ④ 达标轮次里出现的延迟指标有效（有限、正），且不超过 MaxLatency（若配置）
//	  ⑤ 达标轮次里出现的并发度指标有效（有限、正），且不低于 MinConcurrency（若配置）
//
// 返回值 `actual` 是**吞吐中位数**（判不出来时为 0）。
// 中位数而不是均值：均值会被一次离群轮次拉偏，而「工作点」
// 问的是「稳态能承载多少」，中位数才是那个数字。
var DefaultWorkPointEvaluator = NewWorkPointEvaluator(DefaultWorkPointCriteria())

// DefaultVerifyDeps 返回填好生产默认判定器的 VerifyDeps。
//
// 存在的唯一目的：让「组装 VerifyDeps」这件事**不可能忘记注入**。
// 直接写字面量 `VerifyDeps{TargetWorkPoint: x}` 会留下 nil，
// 而 nil 曾经导致 panic（N7）。生产组装点应当从这里起步。
func DefaultVerifyDeps() VerifyDeps {
	return VerifyDeps{
		WorkPointEvaluator: DefaultWorkPointEvaluator,
	}
}

// evaluateWorkPoint 是判定主体。
//
// 纯函数：不读全局、不改入参、对同一输入永远给同一结论。
func evaluateWorkPoint(c WorkPointCriteria, target float64, samples []experiment.MetricSample) (bool, float64) {
	// 目标值非法：没有「目标」就无法判「达到」。
	// 返回 (false, 0) 而不是 (true, 0) —— 判 true 会让非法契约静默通过。
	if !isPositiveFinite(target) {
		return false, 0
	}

	// ① 有效样本
	usable := make([]experiment.MetricSample, 0, len(samples))
	for _, s := range samples {
		if s.Unusable {
			// 不可用 = 「没测到」，不是「测到了但慢」。
			// 混进来会把「崩溃轮次」当成一个 0 吞吐拉低中位数。
			continue
		}
		usable = append(usable, s)
	}
	if len(usable) < c.MinRepeats {
		return false, 0
	}

	// 定位吞吐指标：候选列表里第一个**在样本中出现过**的名字。
	throughputKey := firstPresentKey(c.ThroughputMetrics, usable)
	if throughputKey == "" {
		// 没有任何已知吞吐指标 ⇒ 判不出来。
		// 不能退回「用第一个数值指标」——那会把 latency 当吞吐，
		// 得出「延迟 90 ≥ 目标 50 ⇒ 达标」这种荒诞结论。
		return false, 0
	}

	// ② 吞吐中位数 + ③ 达标占比
	values := make([]float64, 0, len(usable))
	meeting := make([]experiment.MetricSample, 0, len(usable))
	for _, s := range usable {
		v, ok := s.Values[throughputKey]
		if !ok || !isFinite(v) {
			continue
		}
		values = append(values, v)
		if v >= target {
			meeting = append(meeting, s)
		}
	}
	if len(values) == 0 {
		return false, 0
	}
	median := medianOfUnsorted(values)
	if median < target {
		return false, median
	}
	// 占比的分母是**有吞吐取值的轮次**，不是全部样本：
	// 缺取值的轮次已经在上游被判 INCOMPLETE_METRICS，
	// 在这里再算一次会把「缺数据」重复惩罚成「未达标」。
	ratio := float64(len(meeting)) / float64(len(values))
	if ratio < c.SustainedRatio {
		return false, median
	}

	// ④/⑤ 契约维度
	if !dimensionSatisfied(c.LatencyMetrics, meeting, func(v float64) bool {
		return c.MaxLatency <= 0 || v <= c.MaxLatency
	}) {
		return false, median
	}
	if !dimensionSatisfied(c.ConcurrencyMetrics, meeting, func(v float64) bool {
		return c.MinConcurrency <= 0 || v >= c.MinConcurrency
	}) {
		return false, median
	}

	return true, median
}

// dimensionSatisfied 校验一条附加维度。
//
// 规则（刻意保守，避免把命名差异当成容量不足）：
//
//	· 维度未启用（候选名为空）            ⇒ 不约束，视为满足
//	· 指标在所有达标轮次里都**不存在**     ⇒ 视为「未观测」，不约束
//	  （契约完整性由节点 12 的 INCOMPLETE_METRICS 保证；
//	   这里再判一次等于重复惩罚）
//	· 指标存在但取值无效（NaN/Inf/<=0）    ⇒ 不满足（采到脏数据不能当达标）
//	· 指标存在且有界约束，超出            ⇒ 不满足
func dimensionSatisfied(
	keys []string,
	rounds []experiment.MetricSample,
	within func(float64) bool,
) bool {
	if len(keys) == 0 {
		return true
	}
	key := firstPresentKey(keys, rounds)
	if key == "" {
		return true // 未观测
	}
	seen := 0
	for _, s := range rounds {
		v, ok := s.Values[key]
		if !ok {
			continue
		}
		seen++
		if !isPositiveFinite(v) {
			return false
		}
		if !within(v) {
			return false
		}
	}
	return seen > 0
}

// firstPresentKey 返回 keys 里第一个**出现在任一 round 中**的名字。
//
// 按 keys 顺序（配置顺序）扫描，不看样本顺序 ——
// 结论不能依赖样本排列（那是同一类「顺序决定结论」的缺陷）。
func firstPresentKey(keys []string, rounds []experiment.MetricSample) string {
	for _, k := range keys {
		if k == "" {
			continue
		}
		for _, s := range rounds {
			if _, ok := s.Values[k]; ok {
				return k
			}
		}
	}
	return ""
}

// medianOfUnsorted 返回中位数（自行排序，不修改入参）。
//
// 不复用 baseline_entry.go 的 medianOf：那个要求**入参已排序**，
// 名字不体现这个前置条件，误用时得到的是一个静默错误的数值
// （未排序切片的「中位数」只是某个中间元素）。这里自己排序，
// 前置条件由名字消除。
//
// 偶数个取中间两个的均值；奇数个取正中。
func medianOfUnsorted(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := make([]float64, len(values))
	copy(sorted, values)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}

// isFinite 判断取值可用（排除 NaN / ±Inf）。
func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// isPositiveFinite 判断取值是有限正数。
func isPositiveFinite(v float64) bool {
	return isFinite(v) && v > 0
}

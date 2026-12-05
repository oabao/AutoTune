package controlplane

import (
	"fmt"
)

// 本文件实现 ② 的节点 1（汇总历史证据）与节点 2（分析瓶颈和可优化空间）。
//
// 设计依据：docs/design/evolution-core-flow-design.md §4
//
// 为什么这两个节点值得单独做（而不是「顺便看一眼」）：
//
//	节点 2 的输出直接决定「生成什么假设」和「给多少预算」。
//	它判错，后面所有环节都在错误的靶子上花钱 ——
//	而且错得没有痕迹：实验都做了，统计都算了，
//	只是测的方向从来不是真正的瓶颈。
//
// 关键约束（codex 明确，我认同）：
//
//	没有 profiling ≠ 没有瓶颈
//
// 把「接不进来 profiling」当成「无瓶颈」，系统会在真正有优化空间的
// 程序上直接建议停止。正确做法是 ANALYSIS_LIMITED + 降低风险与预算。

// ============================================================
// 证据
// ============================================================

// EvidenceKind 是证据种类。
type EvidenceKind string

const (
	// EvidenceMetric 是直接指标（延迟、吞吐、错误率）。
	EvidenceMetric EvidenceKind = "METRIC"
	// EvidenceProfile 是 profile（CPU/内存火焰图、syscall 分布）。
	EvidenceProfile EvidenceKind = "PROFILE"
	// EvidenceLog 是日志中的信号。
	EvidenceLog EvidenceKind = "LOG"
	// EvidenceTrace 是调用链 trace。
	EvidenceTrace EvidenceKind = "TRACE"
	// EvidenceDependency 是依赖拓扑/容量证据。
	EvidenceDependency EvidenceKind = "DEPENDENCY"
	// EvidenceHistory 是历史实验结果。
	EvidenceHistory EvidenceKind = "HISTORY"
	// EvidenceStatic 是静态分析结论。
	EvidenceStatic EvidenceKind = "STATIC"
)

// BottleneckEvidence 是一条瓶颈证据。
type BottleneckEvidence struct {
	Kind EvidenceKind `json:"kind"`
	// SourceRef 是证据来源引用（文件路径、查询 ID、trace ID）。
	//
	// 必须有：没有来源的证据无法复核，
	// 而「无法复核的判断」在事后复盘时等于没有。
	SourceRef string `json:"source_ref"`
	Metric    string  `json:"metric"`
	Value     float64 `json:"value"`
	Scope     string  `json:"scope"`
	// Confidence 是该条证据本身的可信度（0~1）。
	Confidence float64 `json:"confidence"`
}

// ============================================================
// 约束与机会
// ============================================================

// ConstraintKind 是约束种类。
type ConstraintKind string

const (
	// ConstraintDependencyCapacity 表示依赖的硬容量上限。
	//
	// 这类约束无法通过改程序绕开：瓶颈在下游，程序再快也没用。
	ConstraintDependencyCapacity ConstraintKind = "DEPENDENCY_CAPACITY"
	// ConstraintCorrectness 表示正确性契约限制。
	ConstraintCorrectness ConstraintKind = "CORRECTNESS"
	// ConstraintCapability 表示能力位限制（无构建能力就不能改源码）。
	ConstraintCapability ConstraintKind = "CAPABILITY"
	// ConstraintEnvironment 表示环境限制（CPU 配额、内存上限）。
	ConstraintEnvironment ConstraintKind = "ENVIRONMENT"
)

// OptimizationConstraint 是一条优化约束。
type OptimizationConstraint struct {
	Kind   ConstraintKind `json:"kind"`
	Detail string         `json:"detail"`
	// Hard 表示硬约束：违反则候选不能进入 ③。
	//
	// 区分硬/软约束：软约束可以「违反但记录」，
	// 硬约束违反就是错的。混在一起会让实现者倾向于全部放行。
	Hard bool `json:"hard"`
}

// Direction 是优化方向。
type Direction string

const (
	DirectionLower Direction = "LOWER"
	DirectionHigher Direction = "HIGHER"
)

// OptimizationOpportunity 是一处可优化机会。
type OptimizationOpportunity struct {
	TargetMetric string    `json:"target_metric"`
	Direction    Direction `json:"direction"`
	CurrentValue float64   `json:"current_value"`

	// NoiseFloor 是该指标的噪声底（同一配置重复测量的波动幅度）。
	NoiseFloor float64 `json:"noise_floor"`
	// MinDetectableGain 是能被实验检出的最小增益。
	MinDetectableGain float64 `json:"min_detectable_gain"`

	Feasible    bool     `json:"feasible"`
	Reason      string   `json:"reason"`
	EvidenceRefs []string `json:"evidence_refs,omitempty"`
}

// AnalysisStatus 是分析结论状态。
type AnalysisStatus string

const (
	// AnalysisConclusive 表示证据充分，结论可信。
	AnalysisConclusive AnalysisStatus = "CONCISE"
	// AnalysisLimited 表示证据受限（无 profiling 等），结论只能作为弱依据。
	//
	// 单独一个状态而不并进 Conclusive：
	// 下游要据此降低候选风险等级与预算，
	// 并进之后这个区别就丢了。
	AnalysisLimited AnalysisStatus = "ANALYSIS_LIMITED"
	// AnalysisBlocked 表示连最基本的证据都没有，无法分析。
	AnalysisBlocked AnalysisStatus = "BLOCKED"
)

// ============================================================
// 依赖上下文
// ============================================================

// SaturationSignal 是一条依赖饱和信号。
type SaturationSignal struct {
	Kind  string  `json:"kind"`
	Ref   string  `json:"ref"`
	Value float64 `json:"value"`
}

// DependencyContext 是依赖上下文（来自 ①-A 节点 9 与节点 19）。
type DependencyContext struct {
	TopologyHash      string             `json:"topology_hash"`
	DataFlowHash      string             `json:"data_flow_hash,omitempty"`
	StableWorkPoint   WorkPoint          `json:"stable_work_point"`
	SaturationSignals []SaturationSignal `json:"saturation_signals,omitempty"`
}

// ============================================================
// 节点 1：汇总历史证据
// ============================================================

// HistoryInput 是节点 1 的输入。
type HistoryInput struct {
	Baseline       OriginalBaseline `json:"baseline"`
	GroupBests     []GroupBest      `json:"group_bests"`
	HistoricalBest HistoricalBest   `json:"historical_best"`
	Pareto         []RoundParetoFront `json:"pareto,omitempty"`
}

// HistoryEvidence 是节点 1 的产物。
type HistoryEvidence struct {
	Baseline       OriginalBaseline    `json:"baseline"`
	GroupBests     []GroupBest         `json:"group_bests"`
	HistoricalBest HistoricalBest      `json:"historical_best"`
	Pareto         []RoundParetoFront  `json:"pareto,omitempty"`
}

// AggregateHistoryEvidence 汇总历史证据。
//
// 刻意「不做判断、不筛选」：
// 尤其退步组的历史必须原样保留 —— §4.1 要求
// 「退步组不得覆盖当前最优，但必须保留为历史证据（不得删除）」。
// 在这里过滤掉退步组，搜索模型就学不到「这条方向试过没用」，
// 下一组很可能再试一遍。
func AggregateHistoryEvidence(in HistoryInput) HistoryEvidence {
	out := HistoryEvidence{
		Baseline:       in.Baseline,
		HistoricalBest: in.HistoricalBest,
	}
	// 全量保留（含退步组）
	out.GroupBests = append(out.GroupBests, in.GroupBests...)
	out.Pareto = append(out.Pareto, in.Pareto...)
	return out
}

// ============================================================
// 节点 2：分析瓶颈
// ============================================================

// BottleneckInput 是节点 2 的输入。
type BottleneckInput struct {
	MetricEvidence  []BottleneckEvidence `json:"metric_evidence,omitempty"`
	ProfileEvidence []BottleneckEvidence `json:"profile_evidence,omitempty"`
	OtherEvidence   []BottleneckEvidence `json:"other_evidence,omitempty"`
	Dependency      *DependencyContext   `json:"dependency,omitempty"`
}

// BottleneckAnalysis 是节点 2 的产物。
type BottleneckAnalysis struct {
	Evidence      []BottleneckEvidence      `json:"evidence"`
	Constraints   []OptimizationConstraint  `json:"constraints"`
	Opportunities []OptimizationOpportunity `json:"opportunities"`
	// Confidence 是整体结论的置信度（0~1）。
	Confidence float64        `json:"confidence"`
	Status     AnalysisStatus `json:"status"`

	// SuggestStop 是「建议本组停止」。
	//
	// 只是建议，不是终止：
	// ② 只看到本组视野，可能是本组方向不对而非整个任务没空间。
	// 直接终止会掐掉还没试过的方向。
	SuggestStop bool `json:"suggest_stop"`

	// TerminatesTask 永远为 false。
	//
	// 保留这个字段（而不是干脆没有）是为了让「② 不能终止任务」
	// 这条约束可被测试直接断言，而不是靠读代码推断。
	TerminatesTask bool `json:"terminates_task"`
}

// AnalyzeBottleneck 分析瓶颈与可优化空间。
//
// 置信度计算刻意保守：取「最强证据的置信度 × 证据种类权重」，
// 而不是平均或累加。
//
// 为什么不累加：十条都不可靠的证据累加会得到「非常确信」，
// 而它们可能都错在同一个假设上。证据不是独立事件，不能相加。
func AnalyzeBottleneck(in BottleneckInput) BottleneckAnalysis {
	an := BottleneckAnalysis{TerminatesTask: false}

	// 汇总所有证据
	an.Evidence = append(an.Evidence, in.MetricEvidence...)
	an.Evidence = append(an.Evidence, in.ProfileEvidence...)
	an.Evidence = append(an.Evidence, in.OtherEvidence...)

	if len(an.Evidence) == 0 && in.Dependency == nil {
		an.Status = AnalysisBlocked
		an.Confidence = 0
		return an
	}

	// 依赖约束：饱和是硬约束
	if in.Dependency != nil {
		hasSaturation := len(in.Dependency.SaturationSignals) > 0
		// 工作点不稳定本身也是饱和信号
		if !in.Dependency.StableWorkPoint.Stable && in.Dependency.StableWorkPoint.InputRate > 0 {
			hasSaturation = true
		}
		if hasSaturation {
			an.Constraints = append(an.Constraints, OptimizationConstraint{
				Kind: ConstraintDependencyCapacity,
				Detail: fmt.Sprintf(
					"依赖在输入 %.0f/秒下饱和（队列增长 %.2f）：瓶颈在下游，改程序无法绕开",
					in.Dependency.StableWorkPoint.InputRate, in.Dependency.StableWorkPoint.QueueGrowth),
				Hard: true,
			})
		}
	}

	// 置信度：取最强证据 × 种类权重
	var best float64
	for _, e := range an.Evidence {
		weight := evidenceWeight(e.Kind)
		c := e.Confidence * weight
		if c > best {
			best = c
		}
	}
	an.Confidence = best

	// 状态判定
	hasProfile := len(in.ProfileEvidence) > 0
	switch {
	case len(an.Evidence) == 0:
		an.Status = AnalysisBlocked
	case hasProfile && best >= 0.7:
		an.Status = AnalysisConclusive
	default:
		// 只有指标/日志等弱证据
		an.Status = AnalysisLimited
	}

	// 从证据推导机会
	an.Opportunities = deriveOpportunities(in, an.Evidence)

	// 证据充分但确实没机会 → 建议停止（不是终止）
	if an.Status == AnalysisConclusive && len(an.Opportunities) == 0 {
		an.SuggestStop = true
	}

	return an
}

// evidenceWeight 返回证据种类的权重。
//
// profile 权重最高：它直接指出时间花在哪，是「机制级」证据。
// 指标只说明「慢」，不说明「为什么慢」——
// 拿指标当瓶颈证据等于「病人说疼就开止痛药」。
func evidenceWeight(k EvidenceKind) float64 {
	switch k {
	case EvidenceProfile:
		return 1.0
	case EvidenceTrace:
		return 0.85
	case EvidenceDependency:
		return 0.8
	case EvidenceStatic:
		return 0.7
	case EvidenceHistory:
		return 0.6
	case EvidenceMetric:
		return 0.6
	case EvidenceLog:
		return 0.4
	default:
		return 0.3
	}
}

// deriveOpportunities 从证据推导可优化机会。
//
// 只有 profile 类证据能推导出 Feasible 的机会：
// 指标说「p99 是 100ms」不构成机会 —— 不知道 100ms 花在哪，
// 就无法判断「能降到多少」。凭指标生成候选等于猜。
func deriveOpportunities(in BottleneckInput, evidence []BottleneckEvidence) []OptimizationOpportunity {
	var out []OptimizationOpportunity

	// profile 里占比显著的条目才是机会
	for _, e := range in.ProfileEvidence {
		if e.Confidence < 0.7 {
			continue
		}
		// 占比低于 5% 的项：即便优化掉总收益也有限，
		// 而实验噪声通常就大于这个量级
		if e.Value < 5 {
			continue
		}
		out = append(out, OptimizationOpportunity{
			TargetMetric: e.Metric,
			Direction:    DirectionLower,
			CurrentValue: e.Value,
			Feasible:     true,
			Reason:       fmt.Sprintf("profile 显示 %s 在 %s 中占比 %.1f%%", e.Metric, e.Scope, e.Value),
			EvidenceRefs: []string{e.SourceRef},
		})
	}
	return out
}

// ============================================================
// 机会估计
// ============================================================

// OpportunityInput 是机会估计的输入。
type OpportunityInput struct {
	TargetMetric string    `json:"target_metric"`
	Direction    Direction `json:"direction"`
	CurrentValue float64   `json:"current_value"`
	// NoiseFloor 是噪声底。为 0 表示未提供。
	NoiseFloor float64 `json:"noise_floor"`
	// MinRelGain 是最小相对增益（如 0.02 = 2%）。
	MinRelGain float64 `json:"min_rel_gain"`
}

// EstimateOpportunity 估计一处机会是否值得尝试。
//
// 最小可检测增益 = max(2×噪声底, 当前值×最小相对增益)
//
// 为什么取 2×噪声底：噪声是随机波动，1 倍噪声的差异
// 有一半概率是运气。2 倍才有足够把握区分「真改进」与「抖动」。
//
// 为什么还要和相对增益取大：纯看噪声的话，
// 一个高基数指标（p99=10000ms）噪声 5ms 也「可检测」，
// 但 5ms 的改进在业务上毫无意义。
func EstimateOpportunity(in OpportunityInput) OptimizationOpportunity {
	op := OptimizationOpportunity{
		TargetMetric: in.TargetMetric,
		Direction:    in.Direction,
		CurrentValue: in.CurrentValue,
		NoiseFloor:   in.NoiseFloor,
	}

	if in.NoiseFloor <= 0 {
		op.Feasible = false
		op.Reason = "缺噪声底：无法判断改进是否能被实验检出，凭指标绝对值生成候选等于猜"
		return op
	}

	absGain := 2 * in.NoiseFloor
	relGain := in.CurrentValue * in.MinRelGain
	op.MinDetectableGain = absGain
	if relGain > absGain {
		op.MinDetectableGain = relGain
	}

	// 噪声超过理论提升空间：改进淹没在噪声里
	// 当前值本身就是最多能降到的量（降到 0）
	if op.MinDetectableGain >= in.CurrentValue {
		op.Feasible = false
		op.Reason = fmt.Sprintf(
			"最小可检测增益 %.2f 已达当前值 %.2f：改进会淹没在噪声里，做多少次实验都得不出结论",
			op.MinDetectableGain, in.CurrentValue)
		return op
	}

	op.Feasible = true
	op.Reason = fmt.Sprintf("最小可检测增益 %.2f（当前 %.2f）", op.MinDetectableGain, in.CurrentValue)
	return op
}

// ============================================================
// 依赖上下文构造
// ============================================================

// BuildDependencyContext 从依赖发现结果与工作点构造上下文。
//
// 饱和信号只在「真的饱和」时产出：
// 队列增长是核心信号 —— 队列在涨说明消费跟不上生产，
// 此时程序再快也没用（瓶颈在消费端）。
func BuildDependencyContext(dep DependencyDiscovery, wp WorkPoint) *DependencyContext {
	ctx := &DependencyContext{
		TopologyHash:    dep.Hash,
		StableWorkPoint: wp,
	}

	// 队列持续增长 → 饱和
	if wp.QueueGrowth > 0 {
		ctx.SaturationSignals = append(ctx.SaturationSignals, SaturationSignal{
			Kind:  "QUEUE_GROWTH",
			Ref:   "work_point.queue_growth",
			Value: wp.QueueGrowth,
		})
	}

	// 工作点不稳定且有输入 → 说明在该负载下系统无法稳定
	if !wp.Stable && wp.InputRate > 0 {
		ctx.SaturationSignals = append(ctx.SaturationSignals, SaturationSignal{
			Kind:  "WORK_POINT_UNSTABLE",
			Ref:   "work_point.stable",
			Value: wp.InputRate,
		})
	}

	return ctx
}

// ============================================================
// 对外出口
// ============================================================

// BottleneckRule 是一条分析规则说明。
type BottleneckRule struct {
	Subject string `json:"subject"`
	Rule    string `json:"rule"`
	Why     string `json:"why"`
}

// BottleneckAnalysisPlan 是节点 1-2 的对外说明。
type BottleneckAnalysisPlan struct {
	EvidenceKinds []string         `json:"evidence_kinds"`
	Statuses      []string         `json:"statuses"`
	Constraints   []string         `json:"constraints"`
	Rules         []BottleneckRule `json:"rules"`
}

// BuildBottleneckAnalysisPlan 返回瓶颈分析的规则说明。
func BuildBottleneckAnalysisPlan() BottleneckAnalysisPlan {
	// 引用关键符号，确保实现可达
	_ = AggregateHistoryEvidence(HistoryInput{})
	_ = AnalyzeBottleneck(BottleneckInput{})
	_ = EstimateOpportunity(OpportunityInput{})
	_ = BuildDependencyContext(DependencyDiscovery{}, WorkPoint{})

	return BottleneckAnalysisPlan{
		EvidenceKinds: []string{
			string(EvidenceMetric), string(EvidenceProfile), string(EvidenceLog),
			string(EvidenceTrace), string(EvidenceDependency), string(EvidenceHistory),
			string(EvidenceStatic),
		},
		Statuses: []string{string(AnalysisConclusive), string(AnalysisLimited), string(AnalysisBlocked)},
		Constraints: []string{
			string(ConstraintDependencyCapacity), string(ConstraintCorrectness),
			string(ConstraintCapability), string(ConstraintEnvironment),
		},
		Rules: []BottleneckRule{
			{
				Subject: "无 profiling",
				Rule:    "返回 ANALYSIS_LIMITED，降低候选风险与预算，不阻断任务",
				Why:     "没有 profiling ≠ 没有瓶颈。当成无瓶颈会让系统在真有优化空间的程序上直接建议停止",
			},
			{
				Subject: "证据权重",
				Rule:    "profile 1.0 > trace 0.85 > dependency 0.8 > static 0.7 > history/metric 0.6 > log 0.4",
				Why:     "指标只说明「慢」，profile 才说明「为什么慢」。拿指标当瓶颈证据等于病人说疼就开止痛药",
			},
			{
				Subject: "置信度合成",
				Rule:    "取「最强证据 × 种类权重」的最大值，不平均不累加",
				Why:     "证据不是独立事件。十条都错在同一假设上的证据累加会得到「非常确信」",
			},
			{
				Subject: "只有 profile 能产出可行机会",
				Rule:    "指标/trace 不生成 Feasible=true 的机会；profile 项还需占比 ≥5% 且置信度 ≥0.7",
				Why:     "不知道 100ms 花在哪，就无法判断能降到多少。凭指标生成候选等于猜，而猜出来的候选消耗真实预算",
			},
			{
				Subject: "依赖饱和是硬约束",
				Rule:    "队列增长或工作点不稳定 → CONSTRAINT_DEPENDENCY_CAPACITY（Hard=true）",
				Why:     "瓶颈在下游，改程序无法绕开。混为一谈会让「让程序更快」的改动全部无效，进而得出「优化无效」的错误结论",
			},
			{
				Subject: "最小可检测增益",
				Rule:    "max(2×噪声底, 当前值×最小相对增益)；缺噪声底判不可行",
				Why:     "1 倍噪声的差异有一半概率是运气；只看噪声会让大基数指标上 10ms 的改进被当成有意义",
			},
			{
				Subject: "无机会只建议不终止",
				Rule:    "证据充分但无可行机会 → SuggestStop=true；TerminatesTask 恒为 false",
				Why:     "② 只看到本组视野，可能是本组方向不对而非整个任务没空间。直接终止会掐掉还没试过的方向",
			},
			{
				Subject: "节点 1 不过滤历史",
				Rule:    "退步组历史必须原样保留",
				Why:     "过滤掉退步组，搜索模型学不到「这条方向试过没用」，下一组很可能再试一遍",
			},
		},
	}
}

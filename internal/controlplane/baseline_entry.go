package controlplane

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// 本文件实现 ①-A 节点 23-24：基线采集与进入进化。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 23-24、§7.2
//
// 节点 23 是「比较的起点」，节点 24 是「交接口」。
//
// 基线错的两个方向：
//
//	测松了（只跑 1-2 次、不查漂移）：
//	  基线带噪声，候选只要碰巧比噪声高一点就被判为「改进」——
//	  这是**误报改进**，最伤信任的错误
//
//	测在不同工作点：
//	  基线跑低负载、候选跑高负载，数字根本没可比性 ——
//	  这是**结论作废**，比误报更隐蔽

// 节点 23-24 的错误码与阈值。
const (
	// CodeInsufficientBaselineSamples 表示基线采样次数不足。
	CodeInsufficientBaselineSamples = "BASELINE_INSUFFICIENT_SAMPLES"
	// CodeContractInvalid 表示契约/环境不稳定，基线不可信。
	CodeContractInvalid = "BLOCKED_CONTRACT_INVALID"
	// CodeRollbackNotReady 表示回滚未就绪。
	CodeRollbackNotReady = "ROLLBACK_NOT_READY"
	// CodeBaselineMissing 表示基线缺失。
	CodeBaselineMissing = "BASELINE_MISSING"

	// BaselineMinSamples 是基线最少采样次数。
	//
	// 只跑 1-2 次无法区分「真的稳定」和「碰巧这次一样」。
	BaselineMinSamples = 3

	// DefaultDriftThreshold 是默认漂移阈值（设计文档 §7.2）。
	DefaultDriftThreshold = 0.05
)

// BaselineSample 是一次基线采样。
type BaselineSample struct {
	Metrics map[string]float64 `json:"metrics"`
	At      time.Time          `json:"at,omitempty"`
	// Collected 表示该次采样是否成功。
	Collected bool `json:"collected"`
}

// MetricDrift 是单个指标的漂移记录。
type MetricDrift struct {
	Metric    string    `json:"metric"`
	Samples   []float64 `json:"samples"`
	Median    float64   `json:"median"`
	Min       float64   `json:"min"`
	Max       float64   `json:"max"`
	DriftRate float64   `json:"drift_rate"`
	Stable    bool      `json:"stable"`
}

// BaselineSnapshot 是基线快照。
//
// 必须绑定契约/环境/依赖/数据版本四样东西：
// 不绑定的后果是「契约换了却用旧基线」，
// 后续所有对比建立在不同前提上。
type BaselineSnapshot struct {
	BaselineID         string `json:"baseline_id"`
	ContractHash       string `json:"contract_hash"`
	EnvFingerprint     string `json:"env_fingerprint"`
	DependencyHash     string `json:"dependency_hash"`
	DatasetVersionHash string `json:"dataset_version_hash"`
	// WorkPoint 直接复用节点 19 的结果，不重新摸底。
	WorkPoint WorkPoint `json:"work_point"`
	Samples   []BaselineSample `json:"samples"`
	Drift     []MetricDrift    `json:"drift"`
	Confirmed bool             `json:"confirmed"`
	// ConfirmReason 说明确认或拒绝的原因。
	ConfirmReason string    `json:"confirm_reason,omitempty"`
	ConfirmedAt   time.Time `json:"confirmed_at,omitempty"`
}

// CollectBaselineInput 是节点 23 的输入。
type CollectBaselineInput struct {
	Samples []BaselineSample `json:"samples"`
	// DriftThreshold 为 0 时用 DefaultDriftThreshold。
	DriftThreshold float64 `json:"drift_threshold,omitempty"`
}

// BaselineOutput 是节点 23 的产出。
type BaselineOutput struct {
	Baseline BaselineSnapshot `json:"baseline"`
}

// ComputeDriftRate 计算样本漂移率（设计文档 §7.2）。
//
//	drift = (max - min) / max(|median|, 1)
//
// 分母取 max(|median|, 1) 而不是 |median|：
//
//	指标量级可能接近 0（如错误率 0.001），除以极小的 median
//	会让微小抖动算出巨大漂移率，把稳定误判成不稳定。
//	下限 1 保证「绝对抖动」在小量级时受到保护。
func ComputeDriftRate(samples []float64) float64 {
	if len(samples) == 0 {
		return 0
	}

	sorted := make([]float64, len(samples))
	copy(sorted, samples)
	sort.Float64s(sorted)

	minV := sorted[0]
	maxV := sorted[len(sorted)-1]
	median := medianOf(sorted)

	denom := math.Max(math.Abs(median), 1)
	return (maxV - minV) / denom
}

// medianOf 计算已排序切片的中位数。
func medianOf(sorted []float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

// runCollectBaselineNode 是节点 23 的执行器。
func runCollectBaselineNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return validationFail(23, "BASELINE_INPUT_MISSING", "基线采集节点缺少输入")
	}
	typed, ok := input.Payload.(*CollectBaselineInput)
	if !ok || typed == nil {
		return validationFail(23, "BASELINE_INPUT_TYPE", "基线采集输入类型错误")
	}

	ctx := input.Context
	if ctx == nil || ctx.FrozenContract == nil {
		return validationBlock(23, CodeBaselineMissing,
			"契约尚未冻结：基线必须绑定在已冻结的契约上，否则契约一改基线就失效")
	}

	// 工作点必须来自节点 19
	//
	// 节点 23 不得重新摸底：两次摸底得到不同工作点，
	// 基线与后续实验就不可比。
	if ctx.Validation == nil || ctx.Validation.WorkPoint == nil {
		return validationBlock(23, CodeBaselineMissing,
			"缺少节点 19 确认的工作点：基线必须在固定负载下采集，否则与后续实验不可比")
	}
	wp := *ctx.Validation.WorkPoint

	// 采样次数
	if len(typed.Samples) < BaselineMinSamples {
		return validationBlock(23, CodeInsufficientBaselineSamples,
			fmt.Sprintf("基线采样 %d 次，至少需要 %d 次：次数不足无法区分「真的稳定」与「碰巧这次一样」，基线带噪声会导致误报改进",
				len(typed.Samples), BaselineMinSamples))
	}

	threshold := typed.DriftThreshold
	if threshold <= 0 {
		threshold = DefaultDriftThreshold
	}

	// 按指标聚合
	metricSamples := map[string][]float64{}
	for _, s := range typed.Samples {
		if !s.Collected && s.Metrics == nil {
			continue
		}
		for k, v := range s.Metrics {
			metricSamples[k] = append(metricSamples[k], v)
		}
	}

	if len(metricSamples) == 0 {
		return validationBlock(23, CodeBaselineMissing,
			"未采集到任何指标：基线必须有可量化的度量，否则后续无法判断改进")
	}

	drifts := make([]MetricDrift, 0, len(metricSamples))
	worstMetric := ""
	worstDrift := 0.0

	for _, name := range sortedMetricNames(metricSamples) {
		vals := metricSamples[name]
		rate := ComputeDriftRate(vals)
		stable := rate <= threshold

		sorted := make([]float64, len(vals))
		copy(sorted, vals)
		sort.Float64s(sorted)

		drifts = append(drifts, MetricDrift{
			Metric:    name,
			Samples:   vals,
			Median:    medianOf(sorted),
			Min:       sorted[0],
			Max:       sorted[len(sorted)-1],
			DriftRate: rate,
			Stable:    stable,
		})

		if !stable && rate > worstDrift {
			worstDrift = rate
			worstMetric = name
		}
	}

	snapshot := BaselineSnapshot{
		BaselineID:         "base_" + randomID(),
		ContractHash:       ctx.FrozenContract.ContractHash,
		EnvFingerprint:     ctx.ContractHashes.EnvFingerprint,
		DependencyHash:     ctx.ContractHashes.DependencyHash,
		DatasetVersionHash: ctx.ContractHashes.DatasetVersionHash,
		WorkPoint:          wp,
		Samples:            typed.Samples,
		Drift:              drifts,
	}

	// 有指标漂移超阈值：基线不可信
	//
	// 为什么不重试而是直接阻断：
	// 漂移超阈值说明环境或契约本身不稳定。
	// 重试几次总能碰上一组「看起来稳定」的数字 ——
	// 那不是在测基线，是在挑数据。
	if worstMetric != "" {
		snapshot.Confirmed = false
		snapshot.ConfirmReason = fmt.Sprintf(
			"指标 %s 漂移率 %.4f 超过阈值 %.4f：环境或契约不稳定，基线不可信",
			worstMetric, worstDrift, threshold)

		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeContractInvalid,
			Reason: snapshot.ConfirmReason,
			Output: ValidationOutput{
				Result: ValidationResult{
					Node: 23, Status: NodeStatusBlocked,
					Code: CodeContractInvalid, Reason: snapshot.ConfirmReason,
				},
				Payload: BaselineOutput{Baseline: snapshot},
			},
		}, fmt.Errorf("%s", snapshot.ConfirmReason)
	}

	snapshot.Confirmed = true
	snapshot.ConfirmReason = "所有指标漂移均在阈值内"
	snapshot.ConfirmedAt = time.Now()

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{
			Result:  ValidationResult{Node: 23, Status: NodeStatusDone},
			Payload: BaselineOutput{Baseline: snapshot},
		},
	}, nil
}

// sortedMetricNames 返回指标名有序列表（保证输出稳定）。
func sortedMetricNames(m map[string][]float64) []string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// ============================================================
// 节点 24：进入程序进化控制入口
// ============================================================

// EvolutionEntry 是交给 ①-B 的完整交接物。
//
// ①-B 只消费这份交接物，**不能直接读可变的 Discovery/Validation 原始对象**。
// 否则未来某处改了上下文，已进入进化的任务会读到不同的前提。
type EvolutionEntry struct {
	EntryID      string `json:"entry_id"`
	ContractID   string `json:"contract_id"`
	ContractHash string `json:"contract_hash"`
	// Baseline 是已确认的基线快照（完整副本）。
	Baseline *BaselineSnapshot `json:"baseline"`
	// Dataset 是搜索用数据集版本。
	Dataset DatasetVersion `json:"dataset"`
	// ValidatedParameters 是搜索空间（仅 VALIDATED）。
	ValidatedParameters []SearchableParameter `json:"validated_parameters"`
	WorkPoint           WorkPoint             `json:"work_point"`
	// BudgetPolicy 是预算策略（描述，非占用）。
	BudgetPolicy ResourcePolicy `json:"budget_policy"`
	// BudgetReserved 恒为 false：预占属于实验创建阶段。
	//
	// 在入口处预占的问题：用户进来只是看看也会占掉预算，
	// 而且「计划跑了又取消」的任务会让预算长期悬空。
	BudgetReserved bool `json:"budget_reserved"`
	RollbackReady  bool `json:"rollback_ready"`
	EnteredAt      time.Time `json:"entered_at"`
}

// EnterEvolutionInput 是节点 24 的输入。
type EnterEvolutionInput struct {
	// RollbackReady 为 nil 时由前序结果推导。
	RollbackReady *bool `json:"rollback_ready,omitempty"`
}

// EnterEvolutionOutput 是节点 24 的产出。
type EnterEvolutionOutput struct {
	Entry EvolutionEntry `json:"entry"`
}

// CanEnterEvolution 判断是否允许进入进化。
//
// 这是 ①-A 的最终判定。只有返回 nil，节点 24 才能 DONE。
func CanEnterEvolution(ctx AccessContext) error {
	if ctx.FrozenContract == nil {
		return fmt.Errorf("契约未冻结")
	}
	if ctx.ContractApproval == nil || ctx.ContractApproval.Status != ContractApprovalApproved {
		return fmt.Errorf("契约未获批准")
	}
	if ctx.Baseline == nil {
		return fmt.Errorf("基线缺失")
	}
	if !ctx.Baseline.Confirmed {
		return fmt.Errorf("基线未确认：%s", ctx.Baseline.ConfirmReason)
	}
	if ctx.Validation == nil {
		return fmt.Errorf("缺少验证结果")
	}
	rb, ok := ctx.Validation.Get(20)
	if !ok || rb.Status != NodeStatusDone {
		return fmt.Errorf("节点 20（回滚验证）未完成")
	}
	return nil
}

// runEnterEvolutionNode 是节点 24 的执行器。
func runEnterEvolutionNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return validationFail(24, "ENTER_INPUT_MISSING", "进入进化节点缺少输入")
	}
	typed, ok := input.Payload.(*EnterEvolutionInput)
	if !ok || typed == nil {
		return validationFail(24, "ENTER_INPUT_TYPE", "进入进化输入类型错误")
	}

	ctx := input.Context
	if ctx == nil {
		return validationBlock(24, CodeBaselineMissing, "缺少接入上下文")
	}

	// 前序：节点 23 必须完成
	if ctx.Validation == nil {
		return validationBlock(24, CodeBaselineMissing, "缺少验证结果")
	}
	prev, ok := ctx.Validation.Get(23)
	if !ok {
		return validationBlock(24, CodeBaselineMissing, "节点 23（基线采集）尚未完成")
	}
	if prev.Status != NodeStatusDone {
		return validationBlock(24, CodeBaselineMissing,
			fmt.Sprintf("节点 23 状态为 %s", prev.Status))
	}

	// 最终判定
	if err := CanEnterEvolution(*ctx); err != nil {
		return validationBlock(24, CodeBaselineMissing,
			fmt.Sprintf("不满足进入进化条件：%v", err))
	}

	// 回滚就绪检查
	//
	// 显式传入时以传入为准（防「前面都过了但回滚被悄悄降级」）。
	rollbackReady := true
	if typed.RollbackReady != nil {
		rollbackReady = *typed.RollbackReady
	}
	if !rollbackReady {
		return validationBlock(24, CodeRollbackNotReady,
			"回滚未就绪：进入进化前必须确认候选可被撤销，否则一次失败实验会留下不可恢复的坏状态")
	}

	// 组装交接物
	baseline := *ctx.Baseline
	entry := EvolutionEntry{
		EntryID:             "evo_" + randomID(),
		ContractID:          ctx.FrozenContract.ContractID,
		ContractHash:        ctx.FrozenContract.ContractHash,
		Baseline:            &baseline,
		Dataset:             ctx.Dataset,
		ValidatedParameters: ValidatedParameters(*ctx),
		WorkPoint:           baseline.WorkPoint,
		BudgetPolicy:        ctx.ResourcePolicy,
		BudgetReserved:      false,
		RollbackReady:       true,
		EnteredAt:           time.Now(),
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{
			Result:  ValidationResult{Node: 24, Status: NodeStatusDone},
			Payload: EnterEvolutionOutput{Entry: entry},
		},
	}, nil
}

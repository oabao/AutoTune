package controlplane

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ①-A 节点 16-19：参数生效、测试、正确性、依赖摸底。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 16-19
//
// **节点 16 是 VALIDATED 的唯一产地**，这条独木桥必须守死。
//
// 为什么：
//
//	参数三态里只有 VALIDATED 能进搜索空间（节点 8 定过）。
//	如果节点 16 判得太松 —— 比如「配置写进去了」就判 VALIDATED ——
//	搜索空间会混入一批「改了但程序不读」的参数。
//	后果不是报错，而是**悄悄变差**：
//	预算花在无效维度上，真实信号被稀释，
//	最后结论是「这程序没有优化空间」—— 而实际上根本没试对地方。

// 节点 16-19 的错误码。
const (
	// CodeInsufficientRuns 表示正确性验证运行次数不足。
	CodeInsufficientRuns = "CORRECTNESS_INSUFFICIENT_RUNS"
	// CodeDependencyCapacity 表示依赖容量不足/饱和。
	CodeDependencyCapacity = "BLOCKED_DEPENDENCY_CAPACITY"
	// CodeParamPrereq 表示参数验证前序缺失。
	CodeParamPrereq = "PARAM_VALIDATION_PREREQ_MISSING"
)

// BlockerMissingCorrectnessCode 是正确性缺失阻断码（复用 adapter 的定义）。
const BlockerMissingCorrectnessCode = adapter.BlockerMissingCorrectness

// StabilityStatus 是正确性稳定性结论。
type StabilityStatus string

const (
	// StabilityStable 表示多次结果完全一致。
	StabilityStable StabilityStatus = "STABLE"
	// StabilityStableWithTolerance 表示差异在契约容差内。
	StabilityStableWithTolerance StabilityStatus = "STABLE_WITH_TOLERANCE"
	// StabilityUnstable 表示差异超出容差。
	StabilityUnstable StabilityStatus = "UNSTABLE"
)

// ValidateMinRuns 是正确性验证的最少运行次数。
//
// 为什么是 5：只跑 1-2 次无法区分「真的稳定」和「碰巧这次一样」。
// 3 次仍可能撞上低概率的波动；5 次是「能看出抖动」的最低成本。
const ValidateMinRuns = 5

// ParameterVerification 是单个参数的验证结果。
type ParameterVerification struct {
	ParameterID   string `json:"parameter_id"`
	DeclaredValue any    `json:"declared_value"`
	AppliedValue  any    `json:"applied_value"`
	// ReadbackValue 是从程序/运行时读回来的实际值。
	//
	// 与 AppliedValue 的区别：Applied 是「我们写进去的」，
	// Readback 是「程序认到的」。两者不符说明写入被覆盖或格式错误。
	ReadbackValue     any    `json:"readback_value,omitempty"`
	ApplicationStatus string `json:"application_status"` // APPLIED / REJECTED / UNKNOWN
	EffectStatus      string `json:"effect_status,omitempty"` // EFFECTIVE / NO_EFFECT / UNKNOWN
	// ExecutionPathObserved 表示有证据证明该值进入了实际执行路径。
	//
	// 这一条最容易被省略，也是最关键的一条：
	// 没有它，无法区分「程序读了配置」和「程序读了但没用」。
	ExecutionPathObserved bool `json:"execution_path_observed"`
	// Status 是最终判定。
	Status ParameterState `json:"status"`
}

// VerifyParamsInput 是节点 16 的输入。
type VerifyParamsInput struct {
	Parameters []ParameterVerification `json:"parameters"`
}

// VerifyParamsOutput 是节点 16 的产出。
type VerifyParamsOutput struct {
	// Verified 是判定结果（含最终 Status）。
	Verified []ParameterVerification `json:"verified"`
}

// runVerifyParamsNode 是节点 16 的执行器。
func runVerifyParamsNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return validationFail(16, "VERIFY_PARAMS_INPUT_MISSING", "参数验证节点缺少输入")
	}
	typed, ok := input.Payload.(*VerifyParamsInput)
	if !ok || typed == nil {
		return validationFail(16, "VERIFY_PARAMS_INPUT_TYPE", "参数验证输入类型错误")
	}

	// 前序：节点 15 必须完成（程序得先跑起来才能验证参数生效）
	prev, ok := validationResultOf(input.Context, 15)
	if !ok {
		return validationBlock(16, CodeParamPrereq,
			"节点 15（就绪验证）尚未完成：程序未跑起来无法验证参数生效")
	}
	if prev.Status != NodeStatusDone && prev.Status != NodeStatusSkipped {
		return validationBlock(16, CodeParamPrereq,
			fmt.Sprintf("节点 15 状态为 %s", prev.Status))
	}

	verified := make([]ParameterVerification, 0, len(typed.Parameters))
	for _, p := range typed.Parameters {
		p.Status = judgeParameter(p)
		verified = append(verified, p)
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{
			Result:  ValidationResult{Node: 16, Status: NodeStatusDone},
			Payload: VerifyParamsOutput{Verified: verified},
		},
	}, nil
}

// judgeParameter 判定单个参数的状态。
//
// 只有三项同时成立才给 VALIDATED：
//
//  1. 应用成功（ApplicationStatus == APPLIED）
//  2. 读回值等于目标值（有、且相等）
//  3. 有证据证明进入了执行路径
//
// 缺任一项最多停在 OBSERVED。宁可不给 VALIDATED，
// 也不要让假参数进搜索空间 —— 后者是「悄悄变差」，更难发现。
func judgeParameter(p ParameterVerification) ParameterState {
	if p.ApplicationStatus != "APPLIED" {
		// 应用就失败了：连写入都没成
		return ParameterDeclared
	}

	// 无读回值：只证明「文件改了」，不证明「程序认了」
	if p.ReadbackValue == nil {
		return ParameterObserved
	}

	// 读回值与目标值不符：写进去的没生效
	// （被覆盖 / 格式错误 / 类型不匹配）
	if p.AppliedValue != nil && !valuesEqual(p.AppliedValue, p.ReadbackValue) {
		return ParameterObserved
	}

	// 没有执行路径证据：程序读了，但无法证明用了
	if !p.ExecutionPathObserved {
		return ParameterObserved
	}

	return ParameterValidated
}

// valuesEqual 比较两个值是否相等（支持数值型跨类型比较）。
//
// 为什么要跨类型：JSON 反序列化后数字常变成 float64，
// 而配置里声明的可能是 int。直接 != 比较会把 8 和 8.0 判成不等，
// 导致所有参数都拿不到 VALIDATED。
func valuesEqual(a, b any) bool {
	if a == b {
		return true
	}

	af, aok := parseNum(a)
	bf, bok := parseNum(b)
	if aok && bok {
		return math.Abs(af-bf) < 1e-9
	}

	// 字符串兜底比较（如配置值的文本形式）
	return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
}

// parseNum 尝试把值转成 float64，并报告是否解析成功。
//
// 与 programs.go 的 toFloat 分开：那个函数解析失败时返回 0，
// 无法区分「值就是 0」和「解析失败」。正确性判定必须能区分这两者，
// 否则一个非法输出会被当成 0 参与偏差计算，得出「稳定」的错误结论。
func parseNum(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(n, 64)
		if err != nil {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

// ============================================================
// 节点 17：验证测试能力
// ============================================================

// VerifyTestsInput 是节点 17 的输入。
type VerifyTestsInput struct {
	Passed   bool     `json:"passed"`
	Failures []string `json:"failures,omitempty"`
	// TotalTests 是执行的用例数（辅助判断「零测试也算通过」的陷阱）。
	TotalTests int `json:"total_tests,omitempty"`
}

// runVerifyTestsNode 是节点 17 的执行器。
//
// 除了「测试通过没通过」，还要识别一个隐蔽陷阱：
// **零个测试也算通过**。很多测试框架在「没匹配到任何用例」时退出码是 0，
// 看起来成功，实际什么都没测。
func runVerifyTestsNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return validationFail(17, "VERIFY_TESTS_INPUT_MISSING", "测试验证节点缺少输入")
	}
	typed, ok := input.Payload.(*VerifyTestsInput)
	if !ok || typed == nil {
		return validationFail(17, "VERIFY_TESTS_INPUT_TYPE", "测试验证输入类型错误")
	}

	prev, ok := validationResultOf(input.Context, 16)
	if !ok {
		return validationBlock(17, CodeValidationPrereq,
			"节点 16（参数生效验证）尚未完成")
	}
	if prev.Status != NodeStatusDone && prev.Status != NodeStatusSkipped {
		return validationBlock(17, CodeValidationPrereq,
			fmt.Sprintf("节点 16 状态为 %s", prev.Status))
	}

	// 零用例：看起来「全过了」，实际什么都没验证
	if typed.TotalTests == 0 {
		return validationBlock(17, "NO_TEST_CASES",
			"检测到 0 个测试用例：测试框架在无匹配用例时也会返回成功，这不代表正确性被验证过")
	}

	if !typed.Passed {
		reason := "测试未通过"
		if len(typed.Failures) > 0 {
			reason = fmt.Sprintf("测试未通过：%v", typed.Failures)
		}
		return validationFail(17, "TESTS_FAILED", reason)
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{Result: ValidationResult{Node: 17, Status: NodeStatusDone}},
	}, nil
}

// ============================================================
// 节点 18：验证正确性契约（稳定性检查）
// ============================================================

// VerifyCorrectnessInput 是节点 18 的输入。
type VerifyCorrectnessInput struct {
	// Runs 是多次运行的输出（至少 ValidateMinRuns 个）。
	Runs []string `json:"runs"`
	// Tolerance 是相对容差（0 表示要求完全一致）。
	Tolerance float64 `json:"tolerance"`
	// Numeric 表示输出是数值型（可用相对容差比较）。
	Numeric bool `json:"numeric"`
}

// CorrectnessVerification 是节点 18 的产出。
type CorrectnessVerification struct {
	Stability StabilityStatus `json:"stability"`
	Runs      int             `json:"runs"`
	// MaxDeviation 是最大成对相对偏差（便于审计）。
	MaxDeviation float64 `json:"max_deviation"`
}

// runVerifyCorrectnessNode 是节点 18 的执行器。
func runVerifyCorrectnessNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return validationFail(18, "VERIFY_CORR_INPUT_MISSING", "正确性验证节点缺少输入")
	}
	typed, ok := input.Payload.(*VerifyCorrectnessInput)
	if !ok || typed == nil {
		return validationFail(18, "VERIFY_CORR_INPUT_TYPE", "正确性验证输入类型错误")
	}

	prev, ok := validationResultOf(input.Context, 17)
	if !ok {
		return validationBlock(18, CodeValidationPrereq,
			"节点 17（测试能力验证）尚未完成")
	}
	if prev.Status != NodeStatusDone && prev.Status != NodeStatusSkipped {
		return validationBlock(18, CodeValidationPrereq,
			fmt.Sprintf("节点 17 状态为 %s", prev.Status))
	}

	if len(typed.Runs) < ValidateMinRuns {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeInsufficientRuns,
			Reason: fmt.Sprintf(
				"正确性验证只运行了 %d 次，至少需要 %d 次：次数不足无法区分「真的稳定」与「碰巧这次一样」",
				len(typed.Runs), ValidateMinRuns),
			Output: ValidationOutput{Result: ValidationResult{
				Node: 18, Status: NodeStatusBlocked, Code: CodeInsufficientRuns,
				Reason: fmt.Sprintf("运行次数 %d 不足（需 ≥%d）", len(typed.Runs), ValidateMinRuns),
			}},
		}, fmt.Errorf("运行次数不足")
	}

	maxDev, identical := pairwiseDeviation(typed.Runs, typed.Numeric)

	// 情况 1：完全一致
	if identical {
		return NodeResult{
			Status: NodeStatusDone,
			Output: ValidationOutput{
				Result: ValidationResult{Node: 18, Status: NodeStatusDone},
				Payload: CorrectnessVerification{
					Stability: StabilityStable, Runs: len(typed.Runs), MaxDeviation: 0,
				},
			},
		}, nil
	}

	// 情况 2：不一致，但在契约容差内
	if typed.Tolerance > 0 && maxDev <= typed.Tolerance {
		return NodeResult{
			Status: NodeStatusDone,
			Output: ValidationOutput{
				Result: ValidationResult{Node: 18, Status: NodeStatusDone},
				Payload: CorrectnessVerification{
					Stability: StabilityStableWithTolerance,
					Runs:      len(typed.Runs), MaxDeviation: maxDev,
				},
			},
		}, nil
	}

	// 情况 3：超出容差（含「数值型但未给容差」）
	//
	// 结果不一致意味着程序行为不确定。
	// 此时任何「优化」都无法验证 —— 你分不清「这次快了」
	// 是优化生效还是本来就会波动。
	reason := fmt.Sprintf(
		"多次运行结果不一致（最大相对偏差 %.4f，容差 %g）：程序行为不确定，优化效果无法归因",
		maxDev, typed.Tolerance)
	return NodeResult{
		Status: NodeStatusBlocked,
		Code:   string(BlockerMissingCorrectnessCode),
		Reason: reason,
		Output: ValidationOutput{
			Result: ValidationResult{
				Node: 18, Status: NodeStatusBlocked,
				Code: string(BlockerMissingCorrectnessCode), Reason: reason,
			},
			Payload: CorrectnessVerification{
				Stability: StabilityUnstable, Runs: len(typed.Runs), MaxDeviation: maxDev,
			},
		},
	}, fmt.Errorf("%s", reason)
}

// pairwiseDeviation 计算所有 pairwise 的最大相对偏差，并判断是否完全一致。
//
// 用 pairwise 而非「与第一个比」：第一个可能本身就是异常值，
// 与它比会把「三个一致、一个偏差」误判成「全部偏差」。
func pairwiseDeviation(runs []string, numeric bool) (float64, bool) {
	if len(runs) == 0 {
		return 0, true
	}
	identical := true
	var maxDev float64

	for i := 0; i < len(runs); i++ {
		for j := i + 1; j < len(runs); j++ {
			if runs[i] != runs[j] {
				identical = false
			}
			if !numeric {
				continue
			}
			a, aok := parseNum(runs[i])
			b, bok := parseNum(runs[j])
			if !aok || !bok {
				// 声称数值型但解析不了：按完全不一致处理
				if runs[i] != runs[j] {
					maxDev = math.Max(maxDev, 1)
				}
				continue
			}
			denom := math.Max(math.Abs(a), math.Abs(b))
			if denom == 0 {
				continue
			}
			dev := math.Abs(a-b) / denom
			if dev > maxDev {
				maxDev = dev
			}
		}
	}
	return maxDev, identical
}

// ============================================================
// 节点 19：依赖能力摸底和稳定工作点确认
// ============================================================

// WorkPoint 是确认的稳定工作点。
type WorkPoint struct {
	InputRate    float64       `json:"input_rate"`
	AcceptedRate float64       `json:"accepted_rate"`
	ProducedRate float64       `json:"produced_rate"`
	QueueGrowth  float64       `json:"queue_growth"`
	RejectedRate float64       `json:"rejected_rate"`
	Duration     time.Duration `json:"duration"`
	Stable       bool          `json:"stable"`
}

// CheckDepCapacityInput 是节点 19 的输入。
type CheckDepCapacityInput struct {
	WorkPoint WorkPoint `json:"work_point"`
	// Tolerance 是产出对账的容忍率（设计文档 §7.1）。
	Tolerance float64 `json:"tolerance"`
}

// runCheckDepCapacityNode 是节点 19 的执行器。
func runCheckDepCapacityNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return validationFail(19, "CHECK_DEP_INPUT_MISSING", "依赖摸底节点缺少输入")
	}
	typed, ok := input.Payload.(*CheckDepCapacityInput)
	if !ok || typed == nil {
		return validationFail(19, "CHECK_DEP_INPUT_TYPE", "依赖摸底输入类型错误")
	}

	prev, ok := validationResultOf(input.Context, 18)
	if !ok {
		return validationBlock(19, CodeValidationPrereq,
			"节点 18（正确性验证）尚未完成")
	}
	if prev.Status != NodeStatusDone && prev.Status != NodeStatusSkipped {
		return validationBlock(19, CodeValidationPrereq,
			fmt.Sprintf("节点 18 状态为 %s", prev.Status))
	}

	// 无依赖：跳过依赖摸底
	//
	// 但**仍要记录工作点**：冻结契约时要求必须有固定负载，
	// 否则基线与后续实验的数字不可比。
	// 「无依赖」只意味着不需要做对账（没有下游要压垮），
	// 不意味着不需要固定负载。
	//
	// 第一版这里直接 SKIPPED 且不存 WorkPoint，
	// 导致无依赖的程序永远无法冻结契约 —— 这是个死锁。
	if input.Context != nil && input.Context.Dependencies.AllowNone {
		wp := typed.WorkPoint
		wp.Stable = typed.WorkPoint.InputRate > 0
		return NodeResult{
			Status: NodeStatusSkipped,
			Code:   "NO_EXTERNAL_DEPENDENCY",
			Reason: "程序已声明无外部依赖，跳过依赖对账；已记录固定工作点供基线使用",
			Output: ValidationOutput{
				Result: ValidationResult{
					Node: 19, Status: NodeStatusSkipped,
					Code:   "NO_EXTERNAL_DEPENDENCY",
					Reason: "程序已声明无外部依赖，跳过依赖对账；已记录固定工作点供基线使用",
				},
				Payload: wp,
			},
		}, nil
	}

	wp := typed.WorkPoint

	// 判据 1：队列持续增长 → 消费跟不上生产
	//
	// 此时测出来的性能数字全是「被依赖拖累」的结果，
	// 拿来比较候选等于在测依赖的瓶颈，不是程序本身。
	if wp.QueueGrowth > 0 {
		reason := fmt.Sprintf(
			"依赖队列持续增长 %.2f/窗口：消费跟不上生产，此时测得的性能反映的是依赖瓶颈而非程序本身",
			wp.QueueGrowth)
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDependencyCapacity,
			Reason: reason,
			Output: ValidationOutput{Result: ValidationResult{
				Node: 19, Status: NodeStatusBlocked, Code: CodeDependencyCapacity, Reason: reason,
			}},
		}, fmt.Errorf("%s", reason)
	}

	// 判据 2：拒绝率过高
	//
	// 拒绝率高说明依赖在限流。此时程序看起来「跑完了」，
	// 但大量请求根本没被处理，数据不完整。
	if wp.InputRate > 0 {
		rejectRatio := wp.RejectedRate / wp.InputRate
		if rejectRatio > typed.Tolerance && typed.Tolerance > 0 {
			reason := fmt.Sprintf(
				"依赖拒绝率 %.2f%% 超过容忍 %.2f%%：大量请求未被处理，实验数据不完整",
				rejectRatio*100, typed.Tolerance*100)
			return NodeResult{
				Status: NodeStatusBlocked,
				Code:   CodeDependencyCapacity,
				Reason: reason,
				Output: ValidationOutput{Result: ValidationResult{
					Node: 19, Status: NodeStatusBlocked, Code: CodeDependencyCapacity, Reason: reason,
				}},
			}, fmt.Errorf("%s", reason)
		}
	}

	// 判据 3：产出对账（设计文档 §7.1：accepted >= produced × (1-tolerance)）
	if wp.ProducedRate > 0 && typed.Tolerance > 0 {
		if wp.AcceptedRate < wp.ProducedRate*(1-typed.Tolerance) {
			reason := fmt.Sprintf(
				"产出对账不通过：accepted=%.0f < produced=%.0f×(1-%g)=%.0f",
				wp.AcceptedRate, wp.ProducedRate, typed.Tolerance, wp.ProducedRate*(1-typed.Tolerance))
			return NodeResult{
				Status: NodeStatusBlocked,
				Code:   CodeDependencyCapacity,
				Reason: reason,
				Output: ValidationOutput{Result: ValidationResult{
					Node: 19, Status: NodeStatusBlocked, Code: CodeDependencyCapacity, Reason: reason,
				}},
			}, fmt.Errorf("%s", reason)
		}
	}

	wp.Stable = true
	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{
			Result:  ValidationResult{Node: 19, Status: NodeStatusDone},
			Payload: wp,
		},
	}, nil
}

// ValidatedParameters 返回可进搜索空间的参数（仅 VALIDATED）。
//
// 这是节点 16 存在意义的最终体现：
// 只有经过它确认的参数，才会出现在优化器的搜索空间里。
func ValidatedParameters(ctx AccessContext) []SearchableParameter {
	if ctx.Validation == nil || ctx.Discovery == nil {
		return nil
	}

	var out []SearchableParameter
	for _, p := range ctx.Discovery.Parameters.Params {
		vr, ok := ctx.Validation.ParameterResults[p.Name]
		if !ok || vr.Status != ParameterValidated {
			continue
		}
		out = append(out, SearchableParameter{
			Name:    p.Name,
			Type:    p.Type,
			Default: p.Default,
			Binding: p.Binding,
			State:   ParameterValidated,
		})
	}
	return out
}

package benchmark

import (
	"context"
	"fmt"
	"time"
)

// CaseResult 是单个负载用例的执行结果。
type CaseResult struct {
	// Case 是该结果对应的用例（回填，便于前端按维度分组展示）。
	Case LoadCase `json:"case"`
	// Metrics 是指标取值（key = 指标名）。
	Metrics map[string]float64 `json:"metrics"`
	// MetricStats 是指标的统计量（单用例多轮采集时由 CaseRunner 填充）。
	MetricStats map[string]MetricStats `json:"metric_stats,omitempty"`
	// Correctness 是该用例的正确性检查结果。
	//
	// 注意零值语义：CorrectnessResult{} 的 Passed 为 false，即「未验证」会被视为
	// 正确性失败。CaseRunner 实现应在正确性通过时显式置 Passed=true
	// （可参考 NewCaseResult）。
	Correctness CorrectnessResult `json:"correctness"`
	// Error 是该用例的错误信息（空表示执行成功）。
	Error string `json:"error,omitempty"`
	// DurationMillis 是该用例的执行耗时（毫秒）。
	DurationMillis int64 `json:"duration_ms"`
}

// MatrixResult 是负载矩阵的执行结果。
type MatrixResult struct {
	// Cases 是全部用例的执行结果（含失败用例，按输入顺序）。
	Cases []CaseResult `json:"cases"`
	// Aggregate 是聚合后的指标（key = 指标名，方向已还原为原语义）。
	Aggregate map[string]float64 `json:"aggregate"`
	// Evaluation 是本次使用的聚合方式（已归一化）。
	Evaluation EvalMethod `json:"evaluation"`
	// Failed 是失败用例数。
	Failed int `json:"failed"`
	// Incomplete 表示有用例失败，提示聚合结果不完整。
	Incomplete bool `json:"incomplete,omitempty"`
}

// CaseRunner 由上层（Adapter / Control Plane）提供：
// 负责把 LoadCase.Params 翻译成实际压测参数并执行。
type CaseRunner interface {
	RunCase(ctx context.Context, c LoadCase) (*CaseResult, error)
}

// NewCaseResult 构造一个「默认正确性通过」的用例结果，供 CaseRunner 实现使用。
//
// 之所以需要它：CorrectnessResult 的零值是 Passed=false，
// 若实现方忘记赋值，矩阵会把它当成正确性失败而不计入聚合。
func NewCaseResult(c LoadCase) *CaseResult {
	return &CaseResult{
		Case:        copyCase(c),
		Metrics:     map[string]float64{},
		Correctness: CorrectnessResult{Passed: true},
	}
}

// weightedCase 是聚合阶段的中间结构（结果 + 权重）。
type weightedCase struct {
	result CaseResult
	weight float64
}

// RunMatrix 依次执行所有用例并聚合结果。
//
// 语义约定：
//   - 单个用例的错误 / panic 不会中断整个矩阵（写入 Error、Failed++、继续下一个）；
//     上下文被取消时，剩余用例同样只记录错误而不中断循环；
//   - 成功用例 = 无错误 且 正确性通过；聚合只统计成功用例；
//   - lowerIsBetter 用于统一指标方向（key = 指标名，value = 是否越低越好）；
//     未登记的指标默认按「越高越好」处理；
//   - 全部用例都失败时返回错误（不返回空结果，避免被误当成「零提升」）。
func RunMatrix(ctx context.Context, m LoadMatrix, runner CaseRunner, lowerIsBetter map[string]bool) (*MatrixResult, error) {
	if runner == nil {
		return nil, fmt.Errorf("执行负载矩阵失败: CaseRunner 不能为空")
	}
	if len(m.Cases) == 0 {
		return nil, fmt.Errorf("执行负载矩阵失败: 用例列表为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	evaluation := m.Evaluation.normalized()
	if evaluation != EvalWeightedMean && evaluation != EvalWorstCase {
		return nil, fmt.Errorf("执行负载矩阵失败: 未知聚合方式 %s", m.Evaluation)
	}

	out := &MatrixResult{
		Cases:      make([]CaseResult, 0, len(m.Cases)),
		Evaluation: evaluation,
	}
	successes := make([]weightedCase, 0, len(m.Cases))

	for i := range m.Cases {
		c := copyCase(m.Cases[i])
		res, elapsed := runSingleCase(ctx, runner, c)
		res.Case = c
		if res.DurationMillis <= 0 {
			res.DurationMillis = elapsed
		}
		if res.Metrics == nil {
			res.Metrics = map[string]float64{}
		}
		if !caseSucceeded(res) {
			out.Failed++
		} else {
			successes = append(successes, weightedCase{result: *res, weight: c.Weight})
		}
		out.Cases = append(out.Cases, *res)
	}

	if len(successes) == 0 {
		return nil, fmt.Errorf("执行负载矩阵失败: 全部 %d 个用例均未成功，无法聚合", len(m.Cases))
	}

	// 权重全为 0 时退化为等权平均（否则加权平均无意义）。
	if totalWeight(successes) <= 0 {
		for i := range successes {
			successes[i].weight = 1
		}
	}

	switch evaluation {
	case EvalWorstCase:
		out.Aggregate = aggregateWorstCase(successes, lowerIsBetter)
	default:
		out.Aggregate = aggregateWeightedMean(successes, lowerIsBetter)
	}
	out.Incomplete = out.Failed > 0
	return out, nil
}

// runSingleCase 执行单个用例，捕获 panic 并统计耗时。
func runSingleCase(ctx context.Context, runner CaseRunner, c LoadCase) (*CaseResult, int64) {
	start := time.Now()
	var (
		res *CaseResult
		err error
	)
	func() {
		defer func() {
			if r := recover(); r != nil {
				res = nil
				err = fmt.Errorf("用例 %q 执行 panic: %v", displayCaseName(c, 0), r)
			}
		}()
		res, err = runner.RunCase(ctx, c)
	}()
	elapsed := time.Since(start).Milliseconds()

	if err != nil {
		return &CaseResult{Case: copyCase(c), Metrics: map[string]float64{}, Error: err.Error()}, elapsed
	}
	if res == nil {
		return &CaseResult{Case: copyCase(c), Metrics: map[string]float64{}, Error: "CaseRunner 返回了空结果"}, elapsed
	}
	return res, elapsed
}

// caseSucceeded 判断用例是否成功（无错误且正确性通过）。
func caseSucceeded(res *CaseResult) bool {
	if res == nil {
		return false
	}
	if res.Error != "" {
		return false
	}
	return res.Correctness.Passed
}

// totalWeight 返回全部成功用例的权重之和。
func totalWeight(cases []weightedCase) float64 {
	sum := 0.0
	for i := range cases {
		sum += cases[i].weight
	}
	return sum
}

// aggregateWeightedMean 计算加权平均。
//
// 方向性处理：先把每个指标按 lowerIsBetter 取负（统一成「越大越好」），
// 加权求和后除以权重和，再转回原方向 —— 这样「延迟」和「吞吐」可以用同一套公式混合聚合。
func aggregateWeightedMean(cases []weightedCase, lowerIsBetter map[string]bool) map[string]float64 {
	sums := make(map[string]float64, 8)
	weights := make(map[string]float64, 8)
	for i := range cases {
		w := cases[i].weight
		if w <= 0 {
			continue
		}
		for name, val := range cases[i].result.Metrics {
			normalized := val
			if lowerIsBetter[name] {
				normalized = -val
			}
			sums[name] += w * normalized
			weights[name] += w
		}
	}

	out := make(map[string]float64, len(sums))
	for name, sum := range sums {
		if weights[name] <= 0 {
			continue
		}
		agg := sum / weights[name]
		if lowerIsBetter[name] {
			agg = -agg
		}
		out[name] = agg
	}
	return out
}

// aggregateWorstCase 取最差用例。
//
// 方向性处理：lowerIsBetter 的指标取最大值（最差），否则取最小值（最差）。
func aggregateWorstCase(cases []weightedCase, lowerIsBetter map[string]bool) map[string]float64 {
	out := make(map[string]float64, 8)
	for i := range cases {
		for name, val := range cases[i].result.Metrics {
			prev, seen := out[name]
			if !seen {
				out[name] = val
				continue
			}
			if lowerIsBetter[name] {
				if val > prev {
					out[name] = val
				}
				continue
			}
			if val < prev {
				out[name] = val
			}
		}
	}
	return out
}

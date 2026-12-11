// Package benchmark 实现 Benchmark Engine（D04 §9、§10、§11）。
//
// 负责固定工作负载执行、多轮测试、统计（Mean/Median/StdDev）、正确性前后检查与结果关联。
package benchmark

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
)

// 结果状态。
const (
	StatusCompleted         = "COMPLETED"
	StatusCorrectnessFailed = "CORRECTNESS_FAILED"
)

// Workload 是固定工作负载（D04 §10.1）。
type Workload struct {
	Object          *model.ObjectRef `json:"object,omitempty"`
	ID              string           `json:"workload_id"`
	DurationSeconds int              `json:"duration_seconds"`
	WarmupSeconds   int              `json:"warmup_seconds"`
	Concurrency     int              `json:"concurrency"`
	RequestRate     int              `json:"request_rate"`
}

// MetricStats 是单指标的统计量（D04 §11.3）。
type MetricStats struct {
	Values []float64 `json:"values"`
	Mean   float64   `json:"mean"`
	Median float64   `json:"median"`
	StdDev float64   `json:"stddev"`
	// Samples 是「参与统计的独立重复采样数 n」，仅在 Values **无法**表达 n 时非 0。
	//
	// 普通路径（逐轮 / 逐窗口采样）n 就等于 len(Values)，因此这里留 0（不序列化，
	// 保持既有 JSON 载荷不变）。只有矩阵路径的聚合指标需要它：跨用例加权平均
	// 无法还原成原始样本序列（见 applyMatrixAggregate 的语义陷阱说明），
	// 只能用「传播后的方差 + 等效样本数」表达，此时 Values 为空、Samples 为等效 n。
	//
	// 语义：StdDev 与 Samples 必须成对解释 —— 统计检验按 se = StdDev/sqrt(Samples) 使用，
	// 因此 StdDev 在这一路径下是「等效的单次采样标准差」，不是「n 个样本的标准差」。
	Samples int `json:"samples,omitempty"`
}

// CorrectnessResult 是正确性检查结果（D04 §10.2）。
type CorrectnessResult struct {
	Passed         bool `json:"passed"`
	CheckedRecords int  `json:"checked_records"`
	FailedRecords  int  `json:"failed_records"`
	// Reason 是正确性校验失败时 Adapter 给出的原因（如「dotnet SDK 不可用」）。
	// 必须透出：只报「基线正确性校验失败」会让用户完全无法定位（是代码错还是缺工具链）。
	Reason string `json:"reason,omitempty"`
}

// RunSpec 是执行 Benchmark 的输入上下文（D04 §3.2 关联字段）。
type RunSpec struct {
	Objects        model.ObjectRefs `json:"objects"`
	ExperimentID   string           `json:"experiment_id"`
	CandidateID    string           `json:"candidate_id"`
	TaskID         string           `json:"task_id"`
	ProgramID      string           `json:"program_id"`
	AdapterID      string           `json:"adapter_id"`
	AdapterVersion string           `json:"adapter_version"`
}

// BenchmarkResult 是统一 Benchmark 结果（D04 §10.2）。
type BenchmarkResult struct {
	Object         *model.ObjectRef        `json:"object,omitempty"`
	ID             string                  `json:"benchmark_result_id"`
	ExperimentID   string                  `json:"experiment_id"`
	CandidateID    string                  `json:"candidate_id"`
	TaskID         string                  `json:"task_id"`
	ProgramID      string                  `json:"program_id"`
	AdapterID      string                  `json:"adapter_id"`
	AdapterVersion string                  `json:"adapter_version"`
	WorkloadID     string                  `json:"workload_id"`
	Configuration  map[string]interface{}  `json:"configuration,omitempty"`
	Status         string                  `json:"status"`
	Metrics        map[string]*MetricStats `json:"metrics"`
	Correctness    CorrectnessResult       `json:"correctness"`
	Rounds         int                     `json:"rounds"`
	// Warmup 是预热阶段的结论（是否跳过 / 是否降级 / 失败类别）。
	//
	// 指针 + omitempty：无预热语义的调用方（矩阵、serve）不填，JSON 载荷不变。
	// 但只要有预热且降级，本字段就必须存在 —— 「样本可能偏冷」这件事
	// 不能在最终结论里消失。
	Warmup *WarmupReport `json:"warmup,omitempty"`
}

// Engine 是 Benchmark 执行引擎。
type Engine struct {
	rounds int
}

// NewEngine 创建默认轮次（初筛 3 轮，D04 §11.2）的引擎。
func NewEngine() *Engine {
	return &Engine{rounds: 3}
}

// NewEngineWithRounds 创建指定轮次的引擎。
func NewEngineWithRounds(rounds int) *Engine {
	if rounds <= 0 {
		rounds = 3
	}
	return &Engine{rounds: rounds}
}

// Rounds 返回引擎配置的采集轮次（供分布式分发 JobSpec 组装复用）。
func (e *Engine) Rounds() int {
	if e == nil || e.rounds <= 0 {
		return 3
	}
	return e.rounds
}

// RunBenchmark 执行多轮 Benchmark，包含正确性前后检查（D04 §9.5、§11.1）。
//
// error 仅在基础设施错误（采集执行失败）时返回；正确性失败通过结果状态表达，不返回 error。
func (e *Engine) RunBenchmark(a adapter.Adapter, actx *adapter.Context, workload Workload, spec RunSpec) (*BenchmarkResult, error) {
	spec, err := spec.BindExecution(actx, workload, nil)
	if err != nil {
		return nil, err
	}
	actx = spec.ExecutionContext(actx)
	res := &BenchmarkResult{
		Object:         spec.resultObject(),
		ID:             newID("bench-"),
		ExperimentID:   spec.ExperimentID,
		CandidateID:    spec.CandidateID,
		TaskID:         spec.TaskID,
		ProgramID:      spec.ProgramID,
		AdapterID:      spec.AdapterID,
		AdapterVersion: spec.AdapterVersion,
		WorkloadID:     workload.ID,
		Correctness:    CorrectnessResult{Passed: true},
	}
	if actx != nil {
		res.Configuration = actx.Configuration
	}

	// 前置正确性检查（D04 §9.1 Correctness Validation）。
	pre, err := a.ValidateCorrectness(actx)
	if err != nil {
		return nil, fmt.Errorf("前置正确性检查执行失败: %w", err)
	}
	// (nil, nil) 是 Adapter 的契约违规。与多轮采集里的 m == nil 是**两条独立路径** ——
	// 保护一条不等于保护另一条（这个 bug 是我写测试时实测撞到的，
	// 工程师此前只加了 m == nil 那条）。
	if pre == nil {
		return nil, errors.New("前置正确性检查返回空结果（err 为 nil）：Adapter 违反契约")
	}
	if pre.Status != adapter.StatusSuccess {
		res.Status = StatusCorrectnessFailed
		res.Correctness.Passed = false
		res.Correctness.Reason = correctnessReason(pre)
		return res, nil
	}

	// 预热（D04 §10.1 warmup_seconds / D03 §6.2 Step 7）：正式采集前先跑一轮丢弃结果，
	// 预热 JIT 编译、缓存、连接池，避免首轮冷启动数据污染统计。
	//
	// 预热失败**必须分流**（docs/archive/superseded/phase-4-consensus.md §1.2）：
	//
	//	程序未启动 / 依赖不可达 / 部署失败      ⇒ 阻断（本次实验作废，判 INFRASTRUCTURE_INVALID）
	//	Adapter 声明预热是 readiness gate       ⇒ 阻断
	//	瞬时抖动（正式轮次仍正常）              ⇒ 记 warmup_degraded 告警后继续
	//	Adapter 不支持预热                      ⇒ 跳过，不算失败
	//
	// 为什么不能像以前那样 `_, _ = a.Benchmark(actx)` 忽略错误：
	// 程序根本没起来时，后面 3 轮采到的全是垃圾数据，而报告看起来完全正常。
	warmupReport, warmupErr := e.runWarmup(a, actx, workload)
	res.Warmup = &warmupReport
	if warmupErr != nil {
		return nil, warmupErr
	}

	// 多轮采集（D04 §11.2）。RunBenchmark 语义上执行 Benchmark（而非仅系统指标采集）。
	var owner model.ObjectRef
	if res.Object != nil {
		owner = *res.Object
	}
	metricRounds := MetricSamples{owner: {}}
	for i := 0; i < e.rounds; i++ {
		m, err := a.Benchmark(actx)
		if err != nil {
			return nil, fmt.Errorf("第 %d 轮 Benchmark 失败: %w", i+1, err)
		}
		// nil 结果 + nil error 是 Adapter 的契约违规。必须显式判：
		// 直接读 m.Status 会 panic，把「Adapter 少返回一个值」变成整个 Runner 崩溃，
		// 而调用方拿不到任何可判别的失败原因。
		if m == nil {
			return nil, fmt.Errorf("第 %d 轮 Benchmark 返回空结果（err 为 nil）", i+1)
		}
		if m.Status != adapter.StatusSuccess {
			return nil, fmt.Errorf("第 %d 轮 Benchmark 失败: %s", i+1, m.Error)
		}
		for name, mv := range m.Metrics {
			metricRounds.Add(owner, name, mv.Value)
		}
		res.Rounds++
	}

	// 聚合统计（D04 §11.3）。
	res.Metrics = metricRounds.Stats()[owner]

	// 后置正确性检查（D04 §9.1 Post Correctness Validation）。
	post, err := a.ValidateCorrectness(actx)
	if err != nil {
		return nil, fmt.Errorf("后置正确性检查执行失败: %w", err)
	}
	if post.Status != adapter.StatusSuccess {
		res.Status = StatusCorrectnessFailed
		res.Correctness.Passed = false
		res.Correctness.Reason = correctnessReason(post)
		return res, nil
	}

	res.Status = StatusCompleted
	return res, nil
}

// correctnessReason 从 Adapter 的正确性校验结果里提取「人可读的失败原因」。
//
// 优先用 Result.Error（Adapter 的统一错误字段），其次读 Data["error"]/["reason"]；
// 都取不到时返回空串（调用方据此回退到通用文案）。
func correctnessReason(r *adapter.Result) string {
	if r == nil {
		return ""
	}
	if strings.TrimSpace(r.Error) != "" {
		return strings.TrimSpace(r.Error)
	}
	for _, key := range []string{"error", "reason", "message"} {
		if v, ok := r.Data[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// computeStats 计算 Mean / Median / StdDev（D04 §11.3）。
func computeStats(values []float64) *MetricStats {
	n := len(values)
	if n == 0 {
		return &MetricStats{}
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)

	mean := 0.0
	for _, v := range values {
		mean += v
	}
	mean /= float64(n)

	var median float64
	if n%2 == 1 {
		median = sorted[n/2]
	} else {
		median = (sorted[n/2-1] + sorted[n/2]) / 2
	}

	var variance float64
	for _, v := range values {
		variance += (v - mean) * (v - mean)
	}
	variance /= float64(n) // 总体标准差

	return &MetricStats{Values: values, Mean: mean, Median: median, StdDev: math.Sqrt(variance)}
}

func newID(prefix string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

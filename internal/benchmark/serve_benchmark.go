package benchmark

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
)

// 本文件是 serve 模式的采样引擎（设计 Part C7 / B5 / B6）。
//
// # 与 RunBenchmark 的分工
//
// RunBenchmark（benchmark.go）是 once 语义：把被测程序整跑一次，由程序自报指标。
// 本文件是 serve 语义：长驻实例由调用方启动后把句柄交进来，平台在 client 环境用
// 独立压测客户端发起 N 个采样窗口，把「客户端观测到的延迟/吞吐」与「平台从 cgroup
// 读到的资源消耗」合并成**同一份** *BenchmarkResult.Metrics，因此
// optimizer.Evaluate / extractMeans / ParetoFront 一行都不用改。
//
// # 为什么 serve 生命周期不在这里
//
// StartServe / StopServe 的收口由调用方（optimizer / controlplane）负责，且只有
// 一处 defer（不变量 C10-3：禁止出现第二套 ctx watcher / 清理逻辑）。本引擎只消费
// **已就绪**的 serve 句柄：不创建、不停止容器。这也让矩阵模式可以复用同一个句柄，
// 而不会引入重复的清理分支。
//
// # 不变量：Rounds >= 3（C10-2）
//
// evaluator 对 Rounds < 3 的结果判 PROMISING，而 Pareto 前沿只收 VALID 候选
// ⇒ 窗口数不足时所有候选都进不了前沿、优化器白跑。因此入口处硬失败，
// **不静默提升**（静默提升会把配置错误藏起来：用户以为只跑了 2 轮，实际跑了 3 轮）。

// ErrInsufficientWindows 表示一次 serve 评测的**有效采样窗口不足 3 个**。
//
// 为什么必须是可判别的哨兵：调用方（T03）要对它做「跳过该候选」的特殊处理
// （不是任务失败、不是候选错误，而是「这批数据不可比」），靠字符串匹配错误信息
// 太脆——错误文案一旦调整，分支静默失效。
var ErrInsufficientWindows = errors.New("serve 采样的有效采样窗口不足")

// serve 采样的默认值与门禁（F-补6 定稿值）。
const (
	// defaultServeWindowSeconds 是单窗口采样时长的默认值（RSI_SERVE_WINDOW 可覆盖）。
	defaultServeWindowSeconds = 8
	// minServeWarmupSeconds 是预热时长的下限（程序声明的值低于它时抬到它）。
	minServeWarmupSeconds = 3
	// minServeRounds 是采样窗口数的硬门槛，**不可覆盖**（C10-2）。
	minServeRounds = 3
)

// serve 采样相关环境变量（读取风格对齐 RSI_SERVE_READY_TIMEOUT：非法值回落默认 + log warn）。
//
// 为什么导出：这两个变量是**运维/调试的手动旋钮**（调窗口时长、缩短预热），
// 而 T03 的接线层与跨包真机验证都要能显式设置它们。私有常量会逼调用方写字符串字面量，
// 于是「改常量名」这种重构会静默漏掉外部引用——排查时会看到「设了环境变量但没生效」。
const (
	// ServeWindowEnv 覆盖单窗口采样时长（秒）。
	ServeWindowEnv = "RSI_SERVE_WINDOW"
	// ServeWarmupEnv 覆盖预热时长（秒）。
	ServeWarmupEnv = "RSI_SERVE_WARMUP"
)

// 正确性探针与窗口失败处理常量。
const (
	// serveProbeAttempts 是正确性探针的请求次数。
	//
	// 必须是 2：确定性判据（同参数连续两次的响应体字节相同）本身就是 serve 模式的
	// 一半正确性语义，只请求一次无法验证它。
	serveProbeAttempts = 2
	// serveProbeTimeout 是单次探针请求的超时。
	serveProbeTimeout = 10 * time.Second
	// serveProbeBodyBytes 是错误信息里附带的响应体字节数（排障用）。
	serveProbeBodyBytes = 200
	// serveProbeBodyLimit 是读取响应体的上限（防止异常服务吐无界数据把内存吃满）。
	serveProbeBodyLimit = 1 << 20
	// serveMaxConsecutiveWindowFailures 是连续窗口失败上限：达到即中止本候选。
	//
	// 取 3 的理由：与 minServeRounds 一致——连续 3 个窗口都失败时，即使后面全部成功
	// 也已经拿不到 3 个有效窗口，继续跑只是白白等超时。
	serveMaxConsecutiveWindowFailures = 3
	// serveWorkloadID 是 serve 模式的固定 workload 标识。
	//
	// serve 模式没有 once 语义里那个「固定工作负载 ID」（它的负载由 Concurrency /
	// RequestRate / 窗口时长共同表达），但 BenchmarkResult.WorkloadID 是既有字段，
	// 用固定值标识「这批指标来自 serve 采样」，避免被误读成某个 once 负载。
	serveWorkloadID = "serve"
)

// serve 产出的指标名（Part B4 指标清单 + T02 交付口径）。
//
// ★ 指标名的两个硬要求：
//   - 必须与 Manifest.MetricSchemas[].Name 一致，否则前端展示与 lowerIsBetter 查空；
//   - 进 goal.Minimize 的必须是「越小越好」语义（throughput 只能进 constraints）。
const (
	metricThroughput             = "throughput"
	metricErrorRate              = "error_rate"
	metricCPUSeconds             = "cpu_seconds"
	metricCPUCores               = "cpu_cores"
	metricMemoryPeakBytes        = "memory_peak_bytes"
	metricMemoryPeakSinceBootKey = "memory_peak_since_boot_bytes"
	metricMemoryMeanBytes        = "memory_mean_bytes"
	metricLatencyPrefix          = "latency_"
	metricLatencySuffix          = "_ms"
)

// MetricCPUSeconds 是「资源侧 CPU 时间」的指标名（导出给上层判「资源指标是否可得」）。
//
// 为什么需要导出：F-补4 的第二、三条事件（候选因资源指标不可得被判 INFEASIBLE / 任务级
// 覆盖率告警）由 optimizer / controlplane 侧 emit，而它们判断「本候选到底有没有采到资源」
// 的唯一可靠依据就是「结果里有没有这个指标」——summary.ResourceSrc 为空既可能是
// 「走了 cgroup（正常）」也可能是「一次都没采到（不可得）」，无法区分。
//
// 它由平台侧资源采样产出（不来自客户端），因此是「资源采样是否生效」的直接证据。
const MetricCPUSeconds = metricCPUSeconds

// ServeRunSpec 是一次 serve 评测的输入。
//
// 生命周期（网络 / 租约 / StartServe / StopServe）由调用方负责：本结构里的
// ClientEnv / RuntimeEnv / NetworkName 只是「已解析好的执行参数」，RunServe 不创建
// 也不销毁任何容器。
type ServeRunSpec struct {
	// RunSpec 复用既有输入上下文（ExperimentID / CandidateID / TaskID / ProgramID / ...）。
	RunSpec        RunSpec          `json:"-"`
	WorkloadObject *model.ObjectRef `json:"workload_object,omitempty"`
	// Load 是本次压测的负载参数；Concurrency / RequestRate 由 Workload 填。
	//
	// Target / WorkDir / DurationSeconds 会被 RunServe 覆盖成解析后的值
	// （Target 由 serve 句柄 + ClientEnv 算出，DurationSeconds 由窗口时长决定），
	// 调用方填了也会被忽略——避免出现「命令里打 A 地址、平台以为打了 B 地址」。
	Load adapter.LoadSpec
	// Rounds 是采样窗口数；**必须 >= 3**，否则 RunServe 直接返回 error（C10-2）。
	Rounds int
	// WarmupSeconds 是预热时长（0 → 用 RSI_SERVE_WARMUP / 下限 3s）。
	WarmupSeconds int
	// WindowSeconds 是单窗口采样时长（0 → 用 RSI_SERVE_WINDOW / 默认 8s）。
	WindowSeconds int
	// ProbePath 是正确性探针路径（空 → 取 LoadDriver.ProbePath）。
	ProbePath string
	// ClientEnv 是压测客户端环境（nil = 平台本机）。
	ClientEnv *adapter.Environment
	// RuntimeEnv 是被测程序的运行环境。
	//
	// RunServe 不据它做分支决策（目标可达性由 ResolveLoadTarget 按 serve 句柄 + ClientEnv
	// 判定）；它随 Summary 透出到事件流，让用户能区分「谁跑在哪」。
	RuntimeEnv *adapter.Environment
	// NetworkName 是任务专属网络名（非空时注入客户端环境的网络覆盖）。
	NetworkName string
	// Matrix 是可选的负载矩阵；非 nil 时每个 case 复用同一个 serve 句柄跑 N 个窗口
	// （设计 B6 方案 A：一次 serve 跑所有用例，符合「长驻稳态」本意）。
	Matrix *LoadMatrix
}

// ServeRunSummary 是一次 serve 评测的完整结果。
type ServeRunSummary struct {
	// Benchmark 是可直接喂给 optimizer 的结果（Metrics / Correctness / Rounds 已就绪）。
	Benchmark *BenchmarkResult `json:"benchmark"`
	// ResourceSrc 是资源指标来源："" = cgroup 计数器；
	// "docker_stats_degraded" = 降级到 docker stats（精度低，方向可用）。
	ResourceSrc string `json:"resource_source"`
	// Windows 是实际执行的采样窗口数（矩阵模式下是所有 case 之和）。
	Windows int `json:"windows"`
	// Correctness 是正确的最终判定（与 Benchmark.Correctness 同值，便于事件直接取）。
	Correctness CorrectnessResult `json:"correctness"`
	// Matrix 是矩阵明细（Matrix 未启用时为 nil）。
	Matrix *MatrixResult `json:"matrix,omitempty"`
	// Degraded 是「数据可信度」提示（资源指标不可得 / 降级、单窗口失败、客户端未隔离等）。
	Degraded []string `json:"degraded,omitempty"`
}

// ServeEngine 是 serve 采样的执行引擎。
//
// 用类型别名而不是新类型：采样窗口数、统计函数（computeStats）都来自既有的 Engine，
// 再造一个类型会让调用方在 Engine / ServeEngine 之间来回转换，而 optimizer 侧
// 已经持有 *Engine。
type ServeEngine = Engine

// NewServeEngine 创建 serve 采样引擎（与 NewEngine 同一份配置，轮次由 ServeRunSpec 传入）。
func NewServeEngine() *Engine {
	return NewEngine()
}

// serveRunPlan 汇总一次 serve 评测的「已解析参数」，供窗口循环与矩阵执行器共用。
type serveRunPlan struct {
	// driver 是 Adapter 提供的压测驱动（命令拼装 + 业务正确性判据）。
	driver adapter.LoadDriver
	// actx 是候选的 Adapter 上下文（窗口级 BuildLoadPlan 用它；矩阵用例会用副本覆盖 Environment）。
	actx *adapter.Context
	// target 是客户端可达的被测服务地址。
	target adapter.LoadTarget
	// probeTarget 是**平台侧**正确性探针可达的地址。
	//
	// # 为什么需要两个 target（T05 真机验证发现的 P0 缺口）
	//
	// 探针（checkServeProbe）由平台在自己的进程里用 http.Client 发起，平台主机**不在**
	// 任务网络里；而 client=docker 时 ResolveLoadTarget 给出的是 `http://<容器名>:<port>`
	// （docker 内置 DNS 只对同网络容器有效）。真机实测（T05，OrbStack/arm64）：
	// 宿主按容器名请求得到 `upstream connect failed: failed to resolve the address`
	// ⇒ 正确性前检必然失败 ⇒ **一个采样窗口都不会跑**，整个 serve+client 隔离场景作废。
	//
	// 修法取最小面：C10-1 保证 serve 容器一定把端口发布到 127.0.0.1:<HostPort>，
	// 而那是同一个容器同一个进程，因此探针改走「客户端在宿主」时的那个地址即可；
	// 压测窗口仍走 target（客户端口径）。两者语义等价、互不干扰，且不需要在客户端
	// 容器里起第二个执行器。
	probeTarget adapter.LoadTarget
	// probePath 是正确性探针路径（已归一为 / 开头）。
	probePath string
	// workDir 是客户端可见的工程目录。
	workDir string
	// networkName 是任务专属网络名（空 = 不覆盖客户端环境网络）。
	networkName string
	// clientEnv 是压测客户端环境（nil = 平台本机）。
	clientEnv *adapter.Environment
	// baseLoad 是调用方声明的负载参数（Target / WorkDir / Duration 会在 loadSpecFor 覆盖）。
	baseLoad adapter.LoadSpec
	// windowSeconds 是单窗口采样时长（秒）。
	windowSeconds int
	// warmupSeconds 是预热时长（秒）。
	warmupSeconds int
}

// loadSpecFor 构造某一时长下的压测规格（覆盖调用方可能填错的 Target / WorkDir / Duration）。
func (p *serveRunPlan) loadSpecFor(durationSeconds int) adapter.LoadSpec {
	spec := p.baseLoad
	spec.DurationSeconds = durationSeconds
	spec.Target = p.target
	spec.WorkDir = p.workDir
	return spec
}

// windowRequest 构造一次窗口执行请求（客户端环境 / 网络覆盖 / 超时推导口径一致）。
func (p *serveRunPlan) windowRequest(plan *adapter.LoadPlan, durationSeconds int) adapter.LoadWindowRequest {
	return adapter.LoadWindowRequest{
		Env:             p.clientEnv,
		WorkDir:         p.workDir,
		Plan:            plan,
		Target:          p.target,
		NetworkOverride: p.networkName,
		DurationSeconds: durationSeconds,
	}
}

// loadWindowOutcome 是一个窗口里客户端侧的结果。
type loadWindowOutcome struct {
	report *adapter.LoadReport
	err    error
}

// resourceWindowOutcome 是一个窗口里平台侧的资源采样结果。
type resourceWindowOutcome struct {
	sample *adapter.ServeResourceSample
	err    error
}

// serveResourceSampler 是资源采样的可注入点（仅测试注入用；nil = adapter.SampleServeResources）。
//
// 为什么需要注入点：资源采样的**语义**在于「MemoryPeakSinceBoot 为真时不得写可横向比较的
// 指标名」这类合并规则，而假容器造不出真实的 cgroup 计数器。用一个包级变量替换采样器，
// 才能在不起 docker 的前提下验证合并规则；生产路径恒为 adapter.SampleServeResources。
var serveResourceSampler = adapter.SampleServeResources

// RunServe 执行一次 serve 评测：正确性前后检 → 预热 → N 窗口采样 → 聚合。
//
// 语义（与 RunBenchmark 保持一致）：
//   - 返回的 error 只表示**基础设施/配置**错误（Rounds 不足、句柄为空、adapter 无压测能力、
//     目标地址解析失败、采样中途 serve 不健康、有效窗口不足）；
//   - 正确性失败通过 Correctness.Passed=false + Status=CORRECTNESS_FAILED 表达，不返回 error
//     （与 benchmark.go 的前置/后置正确性失败一致，调用方据此把候选判为「不可比」）。
//
// ★ 调用方（optimizer / T03）对 error 的处置约定：
//
//	errors.Is(err, ErrInsufficientWindows) ⇒ **跳过该候选**（继续下一个），不要当任务失败：
//	    它表示「压测客户端没能产出足够多的有效窗口」，是「这批数据不可比」而不是
//	    「平台或任务坏了」。summary 仍然非 nil，可用于把失败原因透出到事件流。
//	其它 error（Rounds<3、句柄为空、无压测能力、目标不可达、采样中途 serve 不健康）
//	    ⇒ 按基础设施错误上抛，由上层决定是中止任务还是跳过候选。
//
// ★ Rounds < 3 直接返回 error（C10-2），错误信息里说明 Pareto 后果。
func (e *Engine) RunServe(ctx context.Context, a adapter.Adapter, actx *adapter.Context, h *adapter.ServeHandle, spec ServeRunSpec) (*ServeRunSummary, error) {
	bound, err := spec.RunSpec.BindExecution(actx, Workload{Object: spec.WorkloadObject}, nil)
	if err != nil {
		return nil, err
	}
	spec.RunSpec = bound
	actx = bound.ExecutionContext(actx)
	if ctx == nil {
		ctx = context.Background()
	}
	if spec.Rounds < minServeRounds {
		return nil, fmt.Errorf(
			"serve 评测拒绝执行：采样窗口数必须至少 %d 个采样窗口（当前 request.rounds=%d）。"+
				"这不是性能取舍而是正确性门槛：optimizer 会把 Rounds<3 的结果判为 PROMISING，"+
				"而 Pareto 前沿只收 VALID 候选 ⇒ 窗口数不足时**所有**候选都进不了前沿、优化器白跑。"+
				"请把 request.rounds 配到 %d 或更多（本函数不会静默提升窗口数，以免把配置错误藏起来）",
			minServeRounds, spec.Rounds, minServeRounds)
	}
	if h == nil {
		return nil, errors.New("serve 评测拒绝执行：serve 句柄为空（应由调用方 StartServe 成功后传入）")
	}
	if a == nil {
		return nil, errors.New("serve 评测拒绝执行：adapter 为空")
	}
	driver, ok := adapter.LoadDriverOf(a, actx)
	if !ok || driver == nil {
		return nil, fmt.Errorf("serve 评测拒绝执行：%s", ReasonNoLoadDriver)
	}

	plan, err := newServeRunPlan(driver, actx, h, spec)
	if err != nil {
		return nil, err
	}

	summary := &ServeRunSummary{
		Benchmark: &BenchmarkResult{
			Object:         spec.RunSpec.resultObject(),
			ID:             newID("bench-"),
			ExperimentID:   spec.RunSpec.ExperimentID,
			CandidateID:    spec.RunSpec.CandidateID,
			TaskID:         spec.RunSpec.TaskID,
			ProgramID:      spec.RunSpec.ProgramID,
			AdapterID:      spec.RunSpec.AdapterID,
			AdapterVersion: spec.RunSpec.AdapterVersion,
			WorkloadID:     serveWorkloadID,
			Status:         StatusCompleted,
			Metrics:        map[string]*MetricStats{},
			Correctness:    CorrectnessResult{Passed: true},
			Rounds:         spec.Rounds,
		},
		Correctness: CorrectnessResult{Passed: true},
	}
	if actx != nil && actx.Configuration != nil {
		summary.Benchmark.Configuration = actx.Configuration
	}
	summary.Degraded = append(summary.Degraded, isolationWarnings(actx)...)

	// 前置正确性检查（Part B5：两次探针 + 字节确定性 + VerifyProbe）。
	pre := checkServeProbe(ctx, plan.driver, actx, plan.probeTarget, plan.probePath)
	if !pre.Passed {
		summary.Correctness = pre
		summary.Benchmark.Correctness = pre
		summary.Benchmark.Status = StatusCorrectnessFailed
		// 没有采到任何窗口：Rounds 如实置 0（不要留 spec.Rounds，否则报告看起来像跑过）。
		summary.Benchmark.Rounds = 0
		return summary, nil
	}
	summary.Correctness = pre
	summary.Benchmark.Correctness = pre

	// 预热（结果全部丢弃）：把客户端冷启动与新实例的 JIT / 连接池 / 页缓存排除在统计之外。
	if plan.warmupSeconds > 0 {
		if msg := runServeWarmup(ctx, plan); msg != "" {
			summary.Degraded = append(summary.Degraded, msg)
		}
	}

	if spec.Matrix != nil {
		matrix, windows, degraded, mErr := e.runServeMatrix(ctx, a, actx, h, spec, plan)
		summary.Windows = windows
		summary.Degraded = append(summary.Degraded, degraded...)
		if mErr != nil {
			return summary, mErr
		}
		summary.Matrix = matrix
		applyMatrixAggregate(summary.Benchmark, matrix)
		summary.ResourceSrc = matrixResourceSrc(degraded)
		// 矩阵路径下 Rounds 保持 spec.Rounds（构造时已置）：每个用例都跑了 spec.Rounds 个
		// 采样窗口，窗口粒度没有变，只是指标值换了聚合口径（见 applyMatrixAggregate）。
		// 某个用例有效窗口不足时会由 RunCase 返回 error → MatrixResult.Failed>0 + Incomplete，
		// 调用方据此知道这批数据不完整，不需要在 Rounds 上再压缩一次信息。
	} else {
		windows, sErr := e.sampleServeWindows(ctx, h, spec, plan)
		summary.Windows = windows.executed
		summary.Degraded = append(summary.Degraded, windows.degraded...)
		summary.ResourceSrc = windows.resourceSrc
		if sErr != nil {
			return summary, sErr
		}
		summary.Benchmark.Metrics = windows.metrics
		summary.Benchmark.Rounds = windows.valid
	}

	// 后置正确性复查（防「压测把服务压坏」：采样结束后实例必须仍能给出确定性响应）。
	post := checkServeProbe(ctx, plan.driver, actx, plan.probeTarget, plan.probePath)
	if !post.Passed {
		summary.Correctness = post
		summary.Benchmark.Correctness = post
		summary.Benchmark.Status = StatusCorrectnessFailed
		return summary, nil
	}
	summary.Correctness = post
	summary.Benchmark.Correctness = post
	summary.Benchmark.Status = StatusCompleted
	return summary, nil
}

// newServeRunPlan 解析一次评测的全部运行参数（窗口时长 / 预热时长 / 探针路径 / 目标地址）。
func newServeRunPlan(driver adapter.LoadDriver, actx *adapter.Context, h *adapter.ServeHandle, spec ServeRunSpec) (*serveRunPlan, error) {
	windowSeconds := resolveServeWindowSeconds(spec.WindowSeconds)
	warmupSeconds := resolveServeWarmupSeconds(spec.WarmupSeconds)

	probePath := strings.TrimSpace(spec.ProbePath)
	if probePath == "" {
		probePath = strings.TrimSpace(driver.ProbePath(actx))
	}
	if probePath == "" {
		probePath = "/"
	}
	if !strings.HasPrefix(probePath, "/") {
		probePath = "/" + probePath
	}

	target, err := adapter.ResolveLoadTarget(h, spec.ClientEnv)
	if err != nil {
		return nil, fmt.Errorf("serve 评测拒绝执行：%w", err)
	}

	// 平台侧探针的地址（见 serveRunPlan.probeTarget 的长注释）。
	probeTarget := target
	if target.Mode == adapter.LoadTargetModeDockerNetwork {
		if h != nil && h.Container != nil && h.Container.HostPort > 0 {
			probeTarget = adapter.LoadTarget{
				BaseURL: fmt.Sprintf("http://127.0.0.1:%d", h.Container.HostPort),
				Host:    "127.0.0.1",
				Port:    h.Container.HostPort,
				Mode:    adapter.LoadTargetModeLocalLoopback,
			}
		}
		// HostPort 为 0 时不改写：这种情况只可能出现在假执行器/自定义 ServeHandle 的
		// 单测里（真机由 C10-1 保证端口发布）。此时保持原 target，让"探针打容器名"
		// 的失败如实暴露，而不是被这里静默改成另一个地址掩盖过去。
	}

	workDir := strings.TrimSpace(spec.Load.WorkDir)
	if workDir == "" && actx != nil {
		workDir = strings.TrimSpace(actx.WorkDir)
	}

	return &serveRunPlan{
		driver:        driver,
		actx:          actx,
		target:        target,
		probeTarget:   probeTarget,
		probePath:     probePath,
		workDir:       workDir,
		networkName:   strings.TrimSpace(spec.NetworkName),
		clientEnv:     spec.ClientEnv,
		baseLoad:      spec.Load,
		windowSeconds: windowSeconds,
		warmupSeconds: warmupSeconds,
	}, nil
}

// isolationWarnings 生成「客户端与被测程序是否隔离」的可信度提示（Part B1）。
func isolationWarnings(actx *adapter.Context) []string {
	if actx == nil || actx.Environments == nil {
		return []string{"未配置任何执行环境：压测客户端与被测程序都跑在平台本机，两者会争抢同一份 CPU，延迟与吞吐数据可信度下降"}
	}
	if actx.Environments.Isolated() {
		return nil
	}
	return []string{"压测客户端与被测程序未做环境隔离（同一环境 / 同一镜像）：两者会争抢同一份 CPU，延迟与吞吐数据可信度下降"}
}

// resolveServeWindowSeconds 解析单窗口采样时长：显式值 > RSI_SERVE_WINDOW > 默认 8s。
func resolveServeWindowSeconds(explicit int) int {
	if explicit > 0 {
		return explicit
	}
	if v, ok := envPositiveSeconds(ServeWindowEnv); ok {
		return v
	}
	return defaultServeWindowSeconds
}

// resolveServeWarmupSeconds 解析预热时长：>显式值 / RSI_SERVE_WARMUP> 下限 minServeWarmupSeconds。
//
// 语义（F-补6）：
//   - spec 值 > 0 → 用它，但不低于 minServeWarmupSeconds（下限，避免「几乎没预热」）；
//   - spec 值为 0 → 先看 RSI_SERVE_WARMUP：
//   - 环境变量 > 0 → 用它（显式覆盖，允许低于下限：开发调试不想每次多等几秒）；
//   - 环境变量 == 0 / 非法 / 未设置 → minServeWarmupSeconds。
func resolveServeWarmupSeconds(explicit int) int {
	if explicit > 0 {
		if explicit < minServeWarmupSeconds {
			return minServeWarmupSeconds
		}
		return explicit
	}
	if v, ok := envPositiveSeconds(ServeWarmupEnv); ok {
		return v
	}
	return minServeWarmupSeconds
}

// envPositiveSeconds 读取「秒」语义的环境变量：未设置 / 非法 / <=0 → (0,false) 并 log 一次 warn。
//
// 与 container.go 的 serveReadyTimeoutDefault 同一风格：**不 panic**——
// 一个笔误的环境变量不该让整轮优化直接崩掉。
func envPositiveSeconds(name string) (int, bool) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0, false
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		log.Printf("[warn] 环境变量 %s=%q 不是正整数秒数，已回落默认值", name, raw)
		return 0, false
	}
	return value, true
}

// runServeWarmup 执行一次预热窗口（结果丢弃），返回需要透出的降级提示（空 = 无需提示）。
//
// 预热失败不阻断采样：预热只是「让客户端与新实例进入稳态」，它的失败往往正是
// 「首个窗口会失败」的信号，由窗口循环如实记录，不该提前终止候选。
func runServeWarmup(ctx context.Context, plan *serveRunPlan) string {
	loadPlan, err := plan.driver.BuildLoadPlan(plan.actx, plan.loadSpecFor(plan.warmupSeconds))
	if err != nil || loadPlan == nil || strings.TrimSpace(loadPlan.Command) == "" {
		return fmt.Sprintf("预热窗口未能构建压测命令（已跳过预热，首个采样窗口可能含冷启动数据）：%v", err)
	}
	if _, err := adapter.RunLoadWindow(ctx, plan.windowRequest(loadPlan, plan.warmupSeconds)); err != nil {
		return fmt.Sprintf("预热窗口失败（已跳过，首个采样窗口可能含冷启动数据）：%v", err)
	}
	return ""
}

// serveWindows 是一次「非矩阵」采样的聚合结果。
type serveWindows struct {
	// metrics 是逐指标的多窗口统计量（Rounds 个窗口值 → computeStats）。
	metrics map[string]*MetricStats
	// executed 是实际执行的窗口数（含失败窗口）。
	executed int
	// valid 是产出可用指标的窗口数（用于判「有效窗口是否够 3 个」）。
	valid int
	// resourceSrc 是资源指标来源（"" = cgroup，"docker_stats_degraded" = 降级）。
	resourceSrc string
	// degraded 是降级提示。
	degraded []string
}

// sampleServeWindows 执行 N 个采样窗口，并在每个窗口内并发跑「客户端压测 + 平台资源采样」。
//
// 窗口对齐的理由：资源差分必须覆盖与压测完全相同的时段，否则「把一个空闲时段的
// CPU 差分配上一段高压时段的吞吐」会得到一组看起来正常但方向错误的指标。
func (e *Engine) sampleServeWindows(ctx context.Context, h *adapter.ServeHandle, spec ServeRunSpec, plan *serveRunPlan) (*serveWindows, error) {
	loadPlan, err := plan.driver.BuildLoadPlan(plan.actx, plan.loadSpecFor(plan.windowSeconds))
	if err != nil {
		return nil, fmt.Errorf("构建压测计划失败（LoadDriver.BuildLoadPlan）：%w", err)
	}
	if loadPlan == nil || strings.TrimSpace(loadPlan.Command) == "" {
		return nil, errors.New("构建压测计划失败：LoadDriver.BuildLoadPlan 返回了空命令")
	}

	out := &serveWindows{metrics: map[string]*MetricStats{}}
	var owner model.ObjectRef
	if ref := spec.RunSpec.resultObject(); ref != nil {
		owner = *ref
	}
	series := MetricSamples{owner: {}}
	windowDur := time.Duration(plan.windowSeconds) * time.Second
	consecutive := 0

	for i := 1; i <= spec.Rounds; i++ {
		if cerr := ctx.Err(); cerr != nil {
			return out, fmt.Errorf("serve 采样被取消（已完成 %d/%d 个窗口）：%w", out.executed, spec.Rounds, cerr)
		}
		out.executed++
		load, res := runServeWindowPair(ctx, plan.windowRequest(loadPlan, plan.windowSeconds), h, windowDur)

		// serve 死活的检查**每个窗口都做**，而不是只在「窗口失败」时才做。
		//
		// # 为什么（T05 真机验证发现的 P0 缺口）
		//
		// 压测客户端把「连接被拒」记为请求失败，仍会产出合法协议输出（error_rate=1、
		// throughput=0）。于是 `windowFailureReason` 认为窗口成功（它只看协议层错误），
		// 原来的实现只在窗口失败分支里查健康 ⇒ serve 已经死了，3 个窗口却全被记成
		// 「有效」，最后靠**后置探针**才失败，报告里留下 Rounds=3 与一堆零值指标
		// （真机实测：容器被 kill 后 summary.Windows=3 且 err=nil）。
		// 设计 B6 对这个场景的要求是「CheckServeHealth 判 UNHEALTHY → 中止；已完成的
		// 窗口不可比，不进 Pareto」——那要求的是「每窗口都确认它还活着」，不是「失败才查」。
		if status, detail, ok := serveHealthProbe(ctx, h); ok && status == adapter.HealthUnhealthy {
			return out, fmt.Errorf("采样第 %d 个窗口时 serve 已不健康，中止本候选（已完成的窗口不可比，不进 Pareto）：%s", i, detail)
		}

		if reason := windowFailureReason(load); reason != "" {
			consecutive++
			out.degraded = append(out.degraded, fmt.Sprintf("第 %d/%d 个采样窗口失败：%s", i, spec.Rounds, reason))
			if consecutive >= serveMaxConsecutiveWindowFailures {
				return out, fmt.Errorf("连续 %d 个采样窗口失败（第 %d 个起），中止本候选：%s", consecutive, i-consecutive+1, reason)
			}
			continue
		}
		consecutive = 0

		out.valid++
		values, meta := loadWindowMetrics(load.report, loadPlan.Extra)
		for _, note := range meta.notes() {
			out.degraded = appendDegraded(out.degraded, note)
		}
		mergeResourceSample(values, res, out)
		for name, value := range values {
			series.Add(owner, name, value)
		}
	}

	if out.valid < minServeRounds {
		return out, fmt.Errorf(
			"%w：有效窗口只有 %d 个（< %d），本候选不产出可比指标：optimizer 会把 Rounds<3 的结果判 PROMISING，"+
				"而 Pareto 前沿只收 VALID 候选，硬凑一个结果只会污染报告。请检查压测客户端与 serve 的连通性 / 超时配置",
			ErrInsufficientWindows, out.valid, minServeRounds)
	}
	out.metrics = series.Stats()[owner]
	return out, nil
}

// windowFailureReason 判断一个窗口是否失败，返回人可读的原因（空 = 成功）。
func windowFailureReason(load loadWindowOutcome) string {
	if load.err != nil {
		return load.err.Error()
	}
	if load.report == nil {
		return "压测客户端没有返回报告（LoadReport 为空）"
	}
	if msg := strings.TrimSpace(load.report.Error); msg != "" {
		return "压测客户端自报失败：" + msg
	}
	// 全部请求失败的窗口没有任何有效样本，必须算失败窗口。
	//
	// # 为什么（T05 真机验证发现的 P0 缺口）
	//
	// 目标不可达时压测客户端并不报协议错误：它把每次连接失败记为一次错误请求，最后
	// 输出一份**完全合法**的报告（requests=N, errors=N, error_rate=1, throughput=0）。
	// 于是「一个请求都没打通」的窗口被当成有效窗口，`valid` 凑够 3 个后引擎返回 nil
	// error + 一堆零值指标（真机实测：客户端容器不在任务网络里时 summary.Windows=3、
	// err=nil、throughput=0）。这正是设计 B6「客户端不可达 → 有效窗口不足 → 跳过候选」
	// 想拦住的情况，靠 error_rate 当指标是拦不住的（error_rate 只在**部分**失败时才是数据）。
	if load.report.Requests > 0 && load.report.Errors >= load.report.Requests {
		return fmt.Sprintf("窗口内 %d 个请求全部失败（error_rate=1），没有任何有效样本",
			load.report.Requests)
	}
	return ""
}

// windowMeta 是一个窗口里「关于本次执行的事实」，**不是**测量结果。
//
// # 为什么必须结构分离，而不是按名字排除
//
// LoadReport.Extra 有两条来源：客户端上报的补充指标（真指标），以及 LoadPlan.Extra
// 由 RunLoadWindow 的 mergePlanExtra 并入的执行事实。后者若进了 Metrics，就会变成
// 「看起来像测量值」的假指标（concurrency_clamped_from=9000 会被展示成「某项指标 9000」，
// 还能进 extractMeans、被人选进 Pareto 目标——而它与被测程序毫无关系）。
//
// 早先的实现只按名字排除 concurrency_clamped_from 一个键，那要求「以后每加一个执行事实
// 键都必须记得同步维护排除表」——忘记一次就静默产出假指标。现在改成**结构保证**：
// 凡是从 LoadPlan.Extra 来的键，**一律**归到这里，一个都不进指标表。
type windowMeta struct {
	// facts 是来自 LoadPlan.Extra 的执行事实（键 → 值）。
	facts map[string]float64
}

// fact 读取一条执行事实。
func (m windowMeta) fact(key string) (float64, bool) {
	if m.facts == nil {
		return 0, false
	}
	value, ok := m.facts[key]
	return value, ok
}

// concurrencyClampedFrom 返回「并发被收敛前的原始值」（0 = 未收敛）。
//
// 便利读取方法：调用方只关心这一条时不必自己写键名。
func (m windowMeta) concurrencyClampedFrom() float64 {
	value, _ := m.fact(adapter.LoadExtraConcurrencyClampedFrom)
	return value
}

// notes 把执行事实转成人可读的可信度提示（按 key 排序，保证输出稳定可比对）。
//
// ★ 只有**有文案**的事实键才产出提示。未知键静默留在 facts 里（它们仍是执行事实、
// 仍不进指标表），但不进报告文案：驱动新增一个事实键就给每个候选刷一条没人看得懂的
// 噪音，Degraded 很快会被当成无意义输出而无视——告警疲劳比没有告警更糟。
// 要让某个新事实可读，只需在 knownFactNote 里加一条文案（唯一的扩展点）。
func (m windowMeta) notes() []string {
	if len(m.facts) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m.facts))
	for key := range m.facts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	notes := make([]string, 0, len(keys))
	for _, key := range keys {
		if note, ok := knownFactNote(key, m.facts[key]); ok {
			notes = append(notes, note)
		}
	}
	return notes
}

// knownFactNote 返回某条执行事实对应的可读文案（未知键 → ok=false，不要编文案）。
//
// 这里是「执行事实可读化」的唯一扩展点：加一条 case 就多一条提示，
// 忘了加也不会出事（该键仍然不进指标表，只是没有文案）。
func knownFactNote(key string, value float64) (string, bool) {
	switch key {
	case adapter.LoadExtraConcurrencyClampedFrom:
		return clampNote(value), true
	default:
		return "", false
	}
}

// loadWindowMetrics 把一个窗口的客户端报告转成（指标取值, 执行事实）。
//
// execFacts 是本次窗口所用 LoadPlan.Extra（执行事实的来源）。凡是出现在这里的键，
// 即使客户端也在 Extra 里上报了同名键，都**不**进指标表（语义上它仍是执行事实）。
//
// 指标 key 的取值规则：`throughput` / `error_rate` / `latency_<分位>_ms` /
// 客户端 Extra 的补充指标原样并入（key 由 Adapter 保证与 Manifest.MetricSchemas 对齐）。
func loadWindowMetrics(report *adapter.LoadReport, execFacts map[string]float64) (map[string]float64, windowMeta) {
	values := make(map[string]float64, 10)
	meta := windowMeta{}
	if report == nil {
		return values, meta
	}
	values[metricThroughput] = report.Throughput
	values[metricErrorRate] = report.ErrorRate
	// 分位数用独立指标名表达（Part B4 的取舍：不改 MetricStats，零改动面）。
	for name, value := range report.LatencyMS {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" {
			continue
		}
		values[metricLatencyPrefix+key+metricLatencySuffix] = value
	}
	for name, value := range report.Extra {
		key := strings.TrimSpace(name)
		if key == "" {
			continue
		}
		// ★ 结构保证：LoadPlan.Extra 声明的键全部是执行事实，一个都不进指标表。
		if _, isExecFact := execFacts[key]; isExecFact {
			if meta.facts == nil {
				meta.facts = make(map[string]float64, len(execFacts))
			}
			meta.facts[key] = value
			continue
		}
		values[key] = value
	}
	return values, meta
}

// clampNote 把「并发被收敛」这条执行事实转成人能直接行动的提示。
func clampNote(originalConcurrency float64) string {
	return fmt.Sprintf(
		"压测并发度 %g 超过压测器上限 %d，已被驱动收敛（压测实际按上限跑）：调大并发不会让吞吐继续上升，"+
			"这不是被测程序的瓶颈，请以收敛后的并发解释本次结果",
		originalConcurrency, adapter.MaxLoadConcurrency)
}

// mergeResourceSample 把平台侧的资源采样并入同一个窗口的指标集合。
//
// ★ MemoryPeakSinceBoot 为真时**只**写 memory_peak_since_boot_bytes，绝不写
// memory_peak_bytes：cgroup 的 memory.peak 是「容器创建以来的水位」，先跑的候选会因为
// 启动峰值不同而被系统性比较成「更费内存」，一旦进入 Pareto 排序，资源维度会偏向
// 「后跑 / 启动更省」的候选。名字区分开后，横向比较的指标名里永远不会混入这个数。
func mergeResourceSample(values map[string]float64, res resourceWindowOutcome, out *serveWindows) {
	if res.err != nil {
		out.degraded = appendDegraded(out.degraded, fmt.Sprintf("本窗口的资源指标不可得（资源约束可能因此判 INFEASIBLE）：%v", res.err))
		return
	}
	sample := res.sample
	if sample == nil {
		out.degraded = appendDegraded(out.degraded, "本窗口的资源指标不可得（采样器返回空结果）")
		return
	}
	if sample.Residual != "" {
		if out.resourceSrc == "" {
			out.resourceSrc = sample.Residual
			out.degraded = appendDegraded(out.degraded, fmt.Sprintf(
				"资源指标已降级为 docker stats（%s）：CPUPerc 随 daemon 采样点漂移，只能看方向，不宜用于精细比较", sample.Residual))
		}
	}
	values[metricCPUSeconds] = sample.CPUSeconds
	values[metricCPUCores] = sample.CPUCores
	values[metricMemoryMeanBytes] = float64(sample.MemoryMeanBytes)
	if sample.MemoryPeakSinceBoot {
		values[metricMemoryPeakSinceBootKey] = float64(sample.MemoryPeakBytes)
		return
	}
	values[metricMemoryPeakBytes] = float64(sample.MemoryPeakBytes)
}

// appendDegraded 追加一条降级提示，相同文本只保留一条。
//
// 同一原因在 N 个窗口重复出现时逐条罗列只会把事件流刷满，信息量并没有增加
// （每个失败窗口自己的错误仍带窗口号，不受影响）。
func appendDegraded(list []string, msg string) []string {
	for _, existing := range list {
		if existing == msg {
			return list
		}
	}
	return append(list, msg)
}

// runServeWindowPair 在**同一个窗口**内并发执行客户端压测与平台资源采样。
//
// 两个 goroutine 都只写自己的字段，由 WaitGroup 收口；ctx 取消时两个分支都会尽快返回，
// 不会把窗口卡满超时。
func runServeWindowPair(ctx context.Context, req adapter.LoadWindowRequest, h *adapter.ServeHandle, window time.Duration) (loadWindowOutcome, resourceWindowOutcome) {
	var (
		load   loadWindowOutcome
		sample resourceWindowOutcome
	)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		load.report, load.err = adapter.RunLoadWindow(ctx, req)
	}()
	go func() {
		defer wg.Done()
		sample.sample, sample.err = serveResourceSampler(ctx, containerHandleOf(h), window)
	}()
	wg.Wait()
	return load, sample
}

// containerHandleOf 取 serve 句柄里的容器句柄（local 进程 / 合成句柄返回 nil）。
func containerHandleOf(h *adapter.ServeHandle) *adapter.ContainerHandle {
	if h == nil {
		return nil
	}
	return h.Container
}

// serveHealthProbe 是「serve 是否还活着」的采样入口（**可替换的测试缝**）。
//
// 为什么要这层间接：健康判定是「采样中途崩溃」与「矩阵路径与单路径一致」这两条不变量
// 的唯一判据，而它的真实现绑定执行器（docker inspect / 进程 Signal(0)）。没有缝的话，
// 这两条不变量只能靠 RSI_REAL_DOCKER 门禁的真机用例守——CI 的常规 go test 里真机用例
// 是 SKIP，回归可以静默通过（T05 复核实测：禁用每窗口健康检查后，非 docker 测试全绿）。
// 与同文件既有的 serveResourceSampler 采用同一手法，是既有约定。
var serveHealthProbe = serveHealthStatus

// serveHealthStatus 探活 serve（返回 ok=false 表示该句柄没有可探的对象）。
//
// 为什么要判 ok：句柄可能是调用方合成的（例如把进程内服务包成 serve 句柄的测试/嵌入
// 场景），此时既没有 *exec.Cmd 也没有容器，CheckServeHealth 无从判定——这种情况下
// 返回 ok=false，由调用方按「无法探活」处理，而不是把 unknown 当成 unhealthy 中断采样。
func serveHealthStatus(ctx context.Context, h *adapter.ServeHandle) (string, string, bool) {
	if h == nil {
		return "", "", false
	}
	if h.Kind == adapter.EnvDocker {
		if h.Container == nil {
			return "", "", false
		}
		status, detail := adapter.CheckServeHealth(ctx, h)
		return status, detail, true
	}
	if h.Proc == nil || h.Proc.Process == nil {
		return "", "", false
	}
	status, detail := adapter.CheckServeHealth(ctx, h)
	return status, detail, true
}

// checkServeProbe 执行一次平台级正确性检查（Part B5 的 pre / post 同一套判据）。
//
// 判据只有三条，且全部与领域无关：
//  1. 探针必须返回 2xx/3xx；
//  2. 同参数连续两次请求的 body 必须**字节完全相同**（长驻实例的确定性）；
//  3. 业务语义由 LoadDriver.VerifyProbe 判定（serve 模式下唯一的业务判据）。
func checkServeProbe(ctx context.Context, driver adapter.LoadDriver, actx *adapter.Context, target adapter.LoadTarget, probePath string) CorrectnessResult {
	res := CorrectnessResult{Passed: true}
	var first []byte
	for attempt := 1; attempt <= serveProbeAttempts; attempt++ {
		res.CheckedRecords++
		status, body, err := probeServeTarget(ctx, target, probePath)
		if err != nil {
			res.Passed = false
			res.FailedRecords++
			res.Reason = fmt.Sprintf("探针请求失败（第 %d 次 GET %s）：%v", attempt, probePath, err)
			return res
		}
		if status < http.StatusOK || status >= http.StatusBadRequest {
			res.Passed = false
			res.FailedRecords++
			res.Reason = fmt.Sprintf("探针响应状态码 %d 不是 2xx/3xx（GET %s %s），响应体前 %d 字节：%s",
				status, target.BaseURL, probePath, serveProbeBodyBytes, bodyHint(body))
			return res
		}
		if attempt == 1 {
			first = body
			continue
		}
		if !bytes.Equal(first, body) {
			res.Passed = false
			res.FailedRecords++
			res.Reason = fmt.Sprintf("同参数连续两次 GET %s 的响应体不一致（长驻实例必须对同一请求给出相同响应，否则压测数据无法归因）；第二次响应体前 %d 字节：%s",
				probePath, serveProbeBodyBytes, bodyHint(body))
			return res
		}
	}
	if driver == nil {
		res.Passed = false
		res.FailedRecords++
		res.Reason = "业务正确性校验未执行：压测驱动为空（serve 模式下 VerifyProbe 是唯一的业务正确性判据）"
		return res
	}
	if err := driver.VerifyProbe(actx, first); err != nil {
		res.Passed = false
		res.FailedRecords++
		res.Reason = fmt.Sprintf("业务正确性校验未通过（VerifyProbe）：%v；响应体前 %d 字节：%s",
			err, serveProbeBodyBytes, bodyHint(first))
	}
	return res
}

// probeServeTarget 发起一次探针请求，返回状态码与响应体。
func probeServeTarget(ctx context.Context, target adapter.LoadTarget, probePath string) (int, []byte, error) {
	base := strings.TrimSuffix(strings.TrimSpace(target.BaseURL), "/")
	if base == "" {
		return 0, nil, errors.New("压测目标地址为空（LoadTarget.BaseURL 未解析出来）")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+probePath, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("构造探针请求失败: %w", err)
	}
	client := &http.Client{Timeout: serveProbeTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("发起探针请求失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, serveProbeBodyLimit))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("读取探针响应体失败: %w", err)
	}
	return resp.StatusCode, body, nil
}

// bodyHint 把响应体裁成「可放进一行错误信息」的片段。
//
// 为什么要替换换行：失败原因会进事件流与任务错误，多行内容会把一行日志撑成几十行，
// 在日志系统里被截断，反而丢掉关键信息。
func bodyHint(body []byte) string {
	if len(body) == 0 {
		return "<空>"
	}
	trimmed := body
	if len(trimmed) > serveProbeBodyBytes {
		trimmed = trimmed[:serveProbeBodyBytes]
	}
	text := strings.ReplaceAll(string(trimmed), "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	if text == "" {
		return "<空>"
	}
	return text
}

// runServeMatrix 用 serveCaseRunner 驱动 RunMatrix（本仓第一个真正执行负载矩阵的实现）。
//
// 返回 matrix / 实际窗口数 / 降级提示 / 错误。错误只在「矩阵配置非法」或「全部用例失败」
// 时返回（RunMatrix 的既有语义），单个用例失败只记进 MatrixResult.Failed。
func (e *Engine) runServeMatrix(ctx context.Context, a adapter.Adapter, actx *adapter.Context, h *adapter.ServeHandle, spec ServeRunSpec, plan *serveRunPlan) (*MatrixResult, int, []string, error) {
	matrix := *spec.Matrix
	runner := &serveCaseRunner{
		plan:   plan,
		actx:   actx,
		h:      h,
		rounds: spec.Rounds,
	}
	lowerIsBetter := map[string]bool{}
	if a != nil {
		lowerIsBetter = adapter.LowerIsBetterMap(a.Describe())
	}
	result, err := RunMatrix(ctx, matrix, runner, lowerIsBetter)
	if err != nil {
		return nil, runner.windows, runner.degraded, fmt.Errorf("serve 负载矩阵执行失败：%w", err)
	}
	return result, runner.windows, runner.degraded, nil
}

// matrixResourceSrc 从降级提示里推断资源指标来源（矩阵模式下窗口分散在各 case 里）。
//
// 语义与单一路径一致：只要出现过 docker stats 降级，就整体标注为降级
// （宁可让用户对整批数据都打个折扣，也不要只标一部分）。
func matrixResourceSrc(degraded []string) string {
	for _, msg := range degraded {
		if strings.Contains(msg, adapter.ResourceResidualDockerStats) {
			return adapter.ResourceResidualDockerStats
		}
	}
	return ""
}

// applyMatrixAggregate 把矩阵聚合值搬进 BenchmarkResult.Metrics，并**保留分布**。
//
// # 语义陷阱（这是本函数存在的全部理由）
//
// 聚合值（weighted_mean / worst_case）只有**一个数**，但「一个数」不等于「只有一个样本」：
// 每个用例内部都跑了 spec.Rounds 个采样窗口（serveCaseRunner.RunCase，窗口值经 computeStats
// 统计后存进 CaseResult.MetricStats）。统计检验要的是**测量噪声**，而噪声只存在于
// 「同一条件内的重复采样」里：
//
//   - ✅ 用例内部的窗口分布 = 测量噪声（可以传播、可以做检验）；
//   - ❌ 跨用例的取值分布 = 不同负载下的差异（**不是噪声**，拿它做检验会把
//     「负载差异」当成「抖动」，任何候选都会「显著」）。
//
// 因此这里**不**把各用例的值拼成一个序列（那是错的），而是把各用例的内部方差
// **传播**成聚合指标的「均值标准误」，再换算成一个等效的 (StdDev, Samples) 对，
// 交给 optimizer 的统计检验按 se = StdDev/sqrt(Samples) 使用。
//
// 加权平均的方差传播：agg = Σ wᵢ·x̄ᵢ / Σ wᵢ ⇒ Var(agg) = Σ wᵢ²·(sᵢ²/nᵢ) / (Σ wᵢ)²。
// 等效样本数取各贡献用例 nᵢ 的**最小值**（保守：样本最少的用例决定自由度）。
//
// # 原来的实现与它的后果
//
// 早先这里是 `Values: []float64{value}, StdDev: 0` —— 于是 optimizer 拿到的候选是
// 「n=1、方差为 0」的假样本：固定阈值判据下还能凑合，一旦改成统计检验，
// 矩阵路径要么永远判「样本不足」，要么（更糟）因方差为 0 而得出荒谬的显著结论。
// 抹平方差 = 把可做的统计变成不能做，所以必须在这里根本修掉。
func applyMatrixAggregate(res *BenchmarkResult, matrix *MatrixResult) {
	if res == nil || matrix == nil {
		return
	}
	metrics := make(map[string]*MetricStats, len(matrix.Aggregate))
	for name, value := range matrix.Aggregate {
		metrics[name] = aggregateMetricStats(name, value, matrix)
	}
	res.Metrics = metrics
}

// matrixContributor 是一个用例对某个聚合指标的贡献（权重 + 该用例内部的分布）。
type matrixContributor struct {
	weight float64
	// n 是该用例内部的独立采样窗口数（<2 表示这个用例没有可用的分布信息）。
	n int
	// sd 是该用例内部窗口值的**样本**标准差（n-1 为分母）。
	sd float64
	// value 是该用例的指标值（聚合值的组成部分，用于识别 worst_case 的来源用例）。
	value float64
}

// aggregateMetricStats 用矩阵内部各用例的分布还原聚合指标的统计量。
func aggregateMetricStats(name string, value float64, matrix *MatrixResult) *MetricStats {
	contributors := matrixContributors(matrix, name)
	if len(contributors) == 0 {
		// 理论上不可达（aggregate 的每个键必然来自至少一个成功用例）；
		// 兜底仍标注 n=1，让统计检验如实判「样本不足」而不是假装有分布。
		return &MetricStats{Values: []float64{value}, Mean: value, Median: value}
	}

	if matrix.Evaluation == EvalWorstCase {
		// worst_case 的聚合值**就是某一个用例的值** ⇒ 该用例的窗口分布就是聚合指标的分布，
		// 不需要任何传播。找不到来源用例（浮点比较意外失配）时退回加权平均传播。
		if src, ok := worstCaseSource(contributors, value); ok && src.n >= 2 {
			return &MetricStats{Mean: value, Median: value, StdDev: src.sd, Samples: src.n}
		}
	}

	return propagateWeightedMean(value, contributors)
}

// propagateWeightedMean 把各用例的内部方差传播到加权平均上。
//
// 没有可用分布（n<2）的用例对**方差**没有贡献（它的噪声未知），但仍计入权重 ——
// 那会让区间偏窄，所以等效样本数只在「有分布的用例」里取最小值，并在
// 全都没有分布时如实返回 Samples=0（optimizer 会判「样本不足」）。
func propagateWeightedMean(value float64, contributors []matrixContributor) *MetricStats {
	sumWeight := 0.0
	variance := 0.0
	minN := 0
	for _, c := range contributors {
		sumWeight += c.weight
		if c.n < 2 {
			continue
		}
		// Var(wᵢ·x̄ᵢ) = wᵢ²·sᵢ²/nᵢ
		variance += c.weight * c.weight * (c.sd * c.sd / float64(c.n))
		if minN == 0 || c.n < minN {
			minN = c.n
		}
	}
	if sumWeight <= 0 || minN < 2 {
		// 没有任何用例提供分布：如实标注「只有一个聚合值」，回归判定会判样本不足。
		return &MetricStats{Values: []float64{value}, Mean: value, Median: value}
	}
	se := math.Sqrt(variance) / sumWeight
	// 换算回「等效单次采样标准差」：se = sd/sqrt(n) ⇒ sd = se*sqrt(n)。
	sd := se * math.Sqrt(float64(minN))
	return &MetricStats{Mean: value, Median: value, StdDev: sd, Samples: minN}
}

// matrixContributors 收集某个指标在矩阵里的全部「成功用例贡献」。
//
// 必须与 RunMatrix 的聚合口径**逐条对齐**（成功判定、权重退化、缺指标跳过），
// 否则传播出来的方差对应的不是同一个聚合值：
//   - 只有成功用例（无 Error 且正确性通过）参与聚合；
//   - 全部成功用例权重和 ≤0 时，RunMatrix 会退化为等权（weight=1）；
//   - 没有该指标的用例不参与该指标的加权（分子分母都不计）。
func matrixContributors(matrix *MatrixResult, metric string) []matrixContributor {
	successes := make([]CaseResult, 0, len(matrix.Cases))
	for i := range matrix.Cases {
		if caseSucceeded(&matrix.Cases[i]) {
			successes = append(successes, matrix.Cases[i])
		}
	}
	if len(successes) == 0 {
		return nil
	}
	total := 0.0
	for i := range successes {
		total += successes[i].Case.Weight
	}
	equalWeight := total <= 0

	out := make([]matrixContributor, 0, len(successes))
	for i := range successes {
		res := &successes[i]
		val, ok := res.Metrics[metric]
		if !ok {
			continue
		}
		weight := res.Case.Weight
		if equalWeight {
			weight = 1
		}
		if weight <= 0 {
			continue
		}
		c := matrixContributor{weight: weight, value: val}
		if st, ok := res.MetricStats[metric]; ok {
			c.n = len(st.Values)
			if st.Samples > c.n {
				c.n = st.Samples
			}
			if c.n >= 2 {
				c.sd = sampleStdDevOf(st.Values, st.Mean)
				if c.sd == 0 && st.StdDev > 0 {
					// 只有摘要统计的 CaseRunner：用它的 StdDev 兜底
					// （总体标准差 → 样本标准差：×sqrt(n/(n-1))）。
					c.sd = st.StdDev * math.Sqrt(float64(c.n)/float64(c.n-1))
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// worstCaseSource 找出 worst_case 聚合值的来源用例（值等于聚合值的那一个）。
//
// 用值相等来识别而不依赖 lowerIsBetter：聚合值是某个用例值的**直接拷贝**，
// 因此数值上必然相等；这比再传一遍方向表更不容易错（方向表传错会让它永远匹配不上，
// 表现为「矩阵路径永远判样本不足」这种难查的静默降级）。
func worstCaseSource(contributors []matrixContributor, value float64) (matrixContributor, bool) {
	tolerance := math.Abs(value) * 1e-12
	if tolerance == 0 {
		tolerance = 1e-12
	}
	best := matrixContributor{}
	found := false
	for _, c := range contributors {
		if math.Abs(c.value-value) > tolerance {
			continue
		}
		if !found || c.n > best.n {
			best = c
			found = true
		}
	}
	return best, found
}

// sampleStdDevOf 计算样本标准差（n-1 为分母），中心用给定均值。
func sampleStdDevOf(values []float64, mean float64) float64 {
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

// serveCaseRunner 是第一个真正驱动 RunMatrix 的 CaseRunner 实现（设计 A5 / B6）。
//
// # 用例参数怎么传（平台不解释语义）
//
// LoadCase.Params 是 map[string]string 的纯键值，平台**不知道**每个 key 的含义。
// 这里把它原样填进 adapter.LoadSpec.Params，再交给 LoadDriver.BuildLoadPlan ——
// 由驱动自己决定认哪些 key（平台零语义）。
//
// ★ 早期实现曾把 Params 合并进 adapter.Context.Environment，已废弃：那会
// （a）丢失类型语义（一切都是 K=V 字符串）；（b）把用例参数变成被测进程的**真实环境
// 变量**；（c）让 Adapter 的参数契约与「环境变量」绑死。LoadSpec.Params 专门承载
// 这类「只给驱动、不进进程环境」的参数。
//
// # 复用还是重启 serve
//
// 本执行器**复用**调用方传入的同一个 serve 句柄（设计 B6 方案 A）：serve 模式的存在
// 意义就是测长驻稳态，每个 case 重启等于退回「多次短进程」语义。需要隔离的场景由
// 调用方对每个 case 各自调用一次 RunServe（每次传新句柄）来实现。
type serveCaseRunner struct {
	// plan 是已解析的运行参数（驱动 / 目标 / 客户端环境 / 窗口时长）。
	plan *serveRunPlan
	// actx 是候选的 Adapter 上下文（原样传给驱动；用例参数走 LoadSpec.Params，不改它）。
	actx *adapter.Context
	// h 是 serve 句柄（只用于「是否健康」判定，不创建不销毁）。
	h *adapter.ServeHandle
	// rounds 是每个用例的采样窗口数（与候选级一致，>= 3）。
	rounds int

	// windows 是累计执行的窗口数。
	//
	// RunMatrix 是串行执行用例（load_matrix_runner.go 里是 for 循环），
	// 因此这里不需要加锁；若未来改成并发，必须换成原子计数或 mutex。
	windows int
	// degraded 是累计的降级提示。
	degraded []string
}

// RunCase 执行一个负载用例：构建压测计划 → 采样 N 个窗口 → 聚合出该用例的指标。
//
// 返回 error 时 RunMatrix 会把它记为该用例失败（不中断其余用例），这是既有语义。
func (r *serveCaseRunner) RunCase(ctx context.Context, c LoadCase) (*CaseResult, error) {
	if r == nil || r.plan == nil || r.plan.driver == nil {
		return nil, errors.New("serve 矩阵执行器未初始化（缺少压测驱动）")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	loadSpec := r.plan.loadSpecFor(r.plan.windowSeconds)
	loadSpec.Params = copyCaseParams(c.Params)
	loadPlan, err := r.plan.driver.BuildLoadPlan(r.plan.actx, loadSpec)
	if err != nil {
		return nil, fmt.Errorf("用例 %q 的压测计划构建失败：%w", caseDisplayName(c), err)
	}
	if loadPlan == nil || strings.TrimSpace(loadPlan.Command) == "" {
		return nil, fmt.Errorf("用例 %q 的压测计划为空：LoadDriver.BuildLoadPlan 返回了空命令", caseDisplayName(c))
	}

	result := NewCaseResult(c)
	series := make(map[string][]float64, 16)
	valid := 0
	windowDur := time.Duration(r.plan.windowSeconds) * time.Second
	consecutive := 0

	for i := 0; i < r.rounds; i++ {
		if cerr := ctx.Err(); cerr != nil {
			return nil, fmt.Errorf("用例 %q 采样被取消（已完成 %d/%d 个窗口）：%w", caseDisplayName(c), i, r.rounds, cerr)
		}
		r.windows++
		load, sample := runServeWindowPair(ctx, r.plan.windowRequest(loadPlan, r.plan.windowSeconds), r.h, windowDur)

		// serve 死活的检查必须与单一路径**完全一致**（设计 B6：「连续失败**或** serve 不健康
		// → 中止」）。原先矩阵路径只有「连续失败」那一半信号：矩阵模式下 serve 崩了，
		// 压测客户端仍会输出合法协议（error_rate=1），窗口一路「成功」，于是这条链路既不中止
		// 也不报不健康，失败诊断与单路径分叉——同一个故障在两条路径上给出不同的错误文案，
		// 排障的人会以为是两个不同的 bug。
		// 成本：每个窗口一次 docker inspect / 进程存活检查（真机实测 ~34ms），可忽略。
		if status, detail, ok := serveHealthProbe(ctx, r.h); ok && status == adapter.HealthUnhealthy {
			// 降级提示里也留一条：RunMatrix 会把「用例失败」汇总成
			// 「全部 N 个用例均未成功，无法聚合」，那条汇总错误**丢掉了具体原因**。
			// 不在这里留痕的话，矩阵模式下用户只看得到「用例失败」，看不到
			// 「serve 在第 2 个窗口后崩了」——正是单路径与矩阵路径诊断不一致的根源。
			msg := fmt.Sprintf("用例 %q 采样第 %d 个窗口时 serve 已不健康，放弃该用例（已完成的窗口不可比，不进 Pareto）：%s",
				caseDisplayName(c), i+1, detail)
			r.degraded = appendDegraded(r.degraded, msg)
			return nil, errors.New(msg)
		}

		if reason := windowFailureReason(load); reason != "" {
			consecutive++
			r.degraded = append(r.degraded, fmt.Sprintf("用例 %q 第 %d/%d 个采样窗口失败：%s", caseDisplayName(c), i+1, r.rounds, reason))
			if consecutive >= serveMaxConsecutiveWindowFailures {
				return nil, fmt.Errorf("用例 %q 连续 %d 个采样窗口失败，放弃该用例：%s", caseDisplayName(c), consecutive, reason)
			}
			continue
		}
		consecutive = 0
		valid++
		window := &serveWindows{metrics: map[string]*MetricStats{}}
		values, meta := loadWindowMetrics(load.report, loadPlan.Extra)
		for _, note := range meta.notes() {
			window.degraded = appendDegraded(window.degraded, note)
		}
		mergeResourceSample(values, sample, window)
		for _, msg := range window.degraded {
			r.degraded = appendDegraded(r.degraded, msg)
		}
		for name, value := range values {
			series[name] = append(series[name], value)
		}
	}

	if valid < minServeRounds {
		return nil, fmt.Errorf("%w：用例 %q 的有效采样窗口只有 %d 个（< %d），该用例不产出可比指标",
			ErrInsufficientWindows, caseDisplayName(c), valid, minServeRounds)
	}

	stats := make(map[string]MetricStats, len(series))
	for name, values := range series {
		computed := computeStats(values)
		result.Metrics[name] = computed.Mean
		stats[name] = *computed
	}
	result.MetricStats = stats
	result.Correctness = CorrectnessResult{Passed: true, CheckedRecords: valid}
	return result, nil
}

// copyCaseParams 复制用例参数（不直接引用矩阵输入里的 map，避免驱动改动回灌调用方数据）。
func copyCaseParams(params map[string]string) map[string]string {
	if len(params) == 0 {
		return nil
	}
	copied := make(map[string]string, len(params))
	for key, value := range params {
		if strings.TrimSpace(key) == "" {
			continue
		}
		copied[key] = value
	}
	return copied
}

// caseDisplayName 返回用例的可读名（为空时用「未命名用例」兜底，避免日志里出现引号空串）。
func caseDisplayName(c LoadCase) string {
	if name := strings.TrimSpace(c.Name); name != "" {
		return name
	}
	return "未命名用例"
}

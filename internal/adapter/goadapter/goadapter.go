// Package goadapter 实现 Go 语言的 Language Adapter（D03 §6.1）。
//
// 它实现 adapter.Adapter 接口，对 Go 程序提供：程序发现、环境检查、程序结构检查、
// 参数发现、配置应用、启动/停止、健康检查、指标采集、Benchmark、正确性验证。
// 目标程序通过结构化 JSON（stdout）与 Adapter 交互，符合 D03 §3.3 结构化协议原则。
package goadapter

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/sandbox"
)

// GoAdapter 是 Go Language Adapter。
type GoAdapter struct {
	manifest *adapter.Manifest

	// sandbox 用于执行目标程序（D04 §2.2：目标程序必须在 Execution Plane 中运行）。
	sandbox *sandbox.Sandbox

	mu  sync.Mutex
	cmd *exec.Cmd // serve 模式下启动的目标进程
}

// New 创建 Go Adapter。
func New() *GoAdapter {
	return &GoAdapter{
		manifest: defaultManifest(),
		sandbox:  sandbox.NewSandbox(sandbox.Limits{TimeoutSeconds: 30}),
	}
}

// Describe 返回 Go Adapter 的 Manifest（能力声明）。
func (g *GoAdapter) Describe() *adapter.Manifest { return g.manifest }

// SetSandboxLimits 注入 sandbox 限制（供分布式 worker 应用 JobSpec.SandboxLimits）。
// 应在 adapter 并发使用前配置；TimeoutSeconds<=0 时回退默认 30s。
func (g *GoAdapter) SetSandboxLimits(l sandbox.Limits) {
	if l.TimeoutSeconds <= 0 {
		l.TimeoutSeconds = 30
	}
	g.sandbox = sandbox.NewSandbox(l)
}

// Discover 发现程序结构、版本和运行环境（检测 go.mod）。
func (g *GoAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return adapter.NewFailedResult("work_dir 不能为空"), nil
	}
	module, goVer, err := readGoMod(ctx.WorkDir)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"language":     "go",
			"module":       module,
			"go_version":   goVer,
			"build_system": "go",
		},
	}, nil
}

// ValidateEnvironment 检查 go 工具链是否可用。
func (g *GoAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := exec.LookPath("go")
	if err != nil {
		return adapter.NewFailedResult("go 工具链不可用"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"go_path": path},
	}, nil
}

// Inspect 分析程序结构（读取 go.mod 的 module 与 go 版本）。
func (g *GoAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return adapter.NewFailedResult("work_dir 不能为空"), nil
	}
	module, goVer, err := readGoMod(ctx.WorkDir)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"module":     module,
			"go_version": goVer,
			"language":   "go",
		},
	}, nil
}

// DiscoverParameters 发现可调参数（对应 go-demo 的运行参数，D03 §4.3 统一参数模型）。
func (g *GoAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status:     adapter.StatusSuccess,
		Parameters: g.manifest.ParameterSchemas,
	}, nil
}

// ApplyConfiguration 应用候选配置（D03 §3.3 原则二：幂等，覆盖式合并）。
//
// 应用前必须**校验**（N46）：未知参数名不会被 envOf 注入，取值越界/类型不符
// 也只会以错误的形式传给程序。三种情况都必须在这里失败 —— 否则 candidate
// 被「应用成功」，实际跑的却是默认配置，指标等于基线，优化器会把它当成
// 「这个方向没用」的证据（有数、有候选、有结论，全是假的）。
func (g *GoAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	normalized, err := paramValidator.NormalizeConfiguration(cfg)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	// 合并进**新 map**（不原地改 ctx.Configuration，理由见 adapter.ApplyConfig）。
	adapter.ApplyConfig(ctx, normalized)
	// ★ N45-d：成功返回时自报「本次会注入哪些键」，让平台能断言 requested ⊆ injected。
	// 不自报的话，「声明说可调、注入时被静默跳过」这一格在平台上永远不可见。
	return adapter.NewSuccessResultWithInjection(g.injectedKeys()...), nil
}

// Start 启动目标程序（serve 模式）。
func (g *GoAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	cmd := exec.Command(commandOf(ctx), "-mode=serve")
	cmd.Env = envOf(ctx)
	if err := cmd.Start(); err != nil {
		return adapter.NewFailedResult("启动失败: " + err.Error()), nil
	}
	g.cmd = cmd
	return &adapter.Result{
		Status:    adapter.StatusSuccess,
		ProcessID: cmd.Process.Pid,
		Health:    adapter.HealthHealthy,
	}, nil
}

// Stop 停止目标程序。
func (g *GoAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cmd == nil || g.cmd.Process == nil {
		return adapter.NewSuccessResult(), nil
	}
	if err := g.cmd.Process.Kill(); err != nil {
		return adapter.NewFailedResult("停止失败: " + err.Error()), nil
	}
	_ = g.cmd.Wait()
	g.cmd = nil
	return adapter.NewSuccessResult(), nil
}

// HealthCheck 检查目标程序状态。
func (g *GoAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cmd == nil || g.cmd.Process == nil {
		return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnknown}, nil
	}
	if err := g.cmd.Process.Signal(syscall.Signal(0)); err != nil {
		return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnhealthy}, nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthHealthy}, nil
}

// CollectMetrics 运行目标程序单次负载并采集 CPU、Memory 和业务指标。
func (g *GoAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := g.runTarget(ctx, "-mode=once")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{
			"throughput":   {Value: r.Throughput, Unit: "ops_per_sec"},
			"latency_ms":   {Value: r.LatencyMs, Unit: "ms"},
			"cpu_seconds":  {Value: r.CPUSeconds, Unit: "s"},
			"memory_bytes": {Value: float64(r.MemoryBytes), Unit: "bytes"},
		},
	}, nil
}

// Benchmark 运行目标程序 benchmark 模式并采集指标。
func (g *GoAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := g.runTarget(ctx, "-mode=bench")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{
			"throughput":   {Value: r.Throughput, Unit: "ops_per_sec"},
			"latency_ms":   {Value: r.LatencyMs, Unit: "ms"},
			"cpu_seconds":  {Value: r.CPUSeconds, Unit: "s"},
			"memory_bytes": {Value: float64(r.MemoryBytes), Unit: "bytes"},
		},
		Data: map[string]interface{}{"correctness": r.Correctness},
	}, nil
}

// ValidateCorrectness 运行目标程序并验证业务正确性（优先用户契约的多检查项，D06 §4.6；回退 checksum + correctness 标志）。
func (g *GoAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(adapter.ContractWorkDir(ctx), checks), nil
	}
	r, err := g.runTarget(ctx, "-mode=once")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if !r.Correctness {
		return adapter.NewFailedResult("正确性校验失败"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"passed":   true,
			"checksum": r.Checksum,
			// output_hash 是四级证据的**最高级**（B3）：由 Adapter 明确声明
			// 「什么算同一个结果」，而不是让控制面去猜 checksum 的语义。
			//
			// 对 go-demo 而言两者同源（checksum = sha256(求和值)），
			// 但语义不同：checksum 是「程序输出的一个字段」，
			// output_hash 是「本 Adapter 认定的一致性判据」。
			// 后者才是契约 —— 若将来 checksum 的算法变了（比如加了前缀），
			// 一致性判定不该跟着变，output_hash 就是那个稳定的抽象。
			"output_hash": r.Checksum,
		},
	}, nil
}

// runTarget 执行目标程序并解析其结构化 JSON 输出（经 Sandbox 隔离执行）。
func (g *GoAdapter) runTarget(ctx *adapter.Context, args ...string) (*demoResult, error) {
	sb := g.sandbox
	if sb == nil {
		sb = sandbox.NewSandbox(sandbox.Limits{TimeoutSeconds: 30})
	}
	res, err := sb.Run(context.Background(), commandOf(ctx), args, envOf(ctx))
	if err != nil {
		return nil, fmt.Errorf("执行目标程序失败: %w", err)
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("目标程序退出码 %d: %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	var r demoResult
	if err := json.Unmarshal([]byte(res.Stdout), &r); err != nil {
		return nil, fmt.Errorf("解析目标程序输出失败: %w", err)
	}
	return &r, nil
}

// commandOf 决定目标程序二进制路径（ctx.Configuration["command"] > env GODEMO_BIN > 默认 go-demo）。
func commandOf(ctx *adapter.Context) string {
	if ctx != nil {
		if c, ok := ctx.Configuration[cfgKeyCommand].(string); ok && strings.TrimSpace(c) != "" {
			return c
		}
		if ctx.Environment != nil {
			if c := ctx.Environment["GODEMO_BIN"]; strings.TrimSpace(c) != "" {
				return c
			}
		}
	}
	return "go-demo"
}

// envMapping 是「配置键 → 目标程序环境变量」的**唯一**映射表（N45-d）。
//
// # 为什么提成包级变量（而不是留在 envOf 里）
//
// 它现在有两个读者：`envOf`（真正注入）与 `injectedKeys`（自报「本次会注入哪些键」）。
// 两份清单必然漂移，而漂移的方向是最坏的：自报说会注入、代码其实不注入 ⇒ 平台把
// 「键没生效」测成「这个方向没用」（N46 的病根）。共用同一份表是唯一的结构保证。
//
// 映射表只覆盖 paramValidator 白名单内的键，外加只作负载维度的 `size`
// （它不在 ParameterSchemas 里，但**确实**会被注入 —— 「能不能注入」是注入路径的
// 事实，不是搜索空间的事）。
var envMapping = map[string]string{
	paramWorkers:    "GODEMO_WORKERS",
	paramBufferSize: "GODEMO_BUFFER",
	paramSize:       "GODEMO_SIZE",
}

// injectedKeys 返回本适配器在运行路径上**真正会消费**的配置键（N45-d 注入自报）。
//
// # 为什么必须有它
//
// 平台能判定「键通过了声明校验」（N46 白名单），但判定不了「注入路径会不会读它」。
// 这一格今天完全不可见：白名单放行、注入静默跳过、程序用默认值跑、apply 报 SUCCESS
// ⇒ 指标等于基线 ⇒ 平台读成「这个方向没用」。有了自报，平台可以断言
// requested ⊆ injected，差集就是那处空缝（PARAM_ACCEPTED_BUT_IGNORED）。
//
// # 与注入路径同源
//
// 键集 = envMapping 的键 + cfgKeyCommand（由 commandOf 读取）。**不许**另写一份字面量：
// 那会立刻变成第四份会漂移的清单（结构守卫见 injection_same_source_test.go）。
func (g *GoAdapter) injectedKeys() []string {
	keys := make([]string, 0, len(envMapping)+1)
	for key := range envMapping {
		keys = append(keys, key)
	}
	// command 不是可调参数（Reserved），但运行路径确实读它，所以它「会被注入」。
	keys = append(keys, cfgKeyCommand)
	sort.Strings(keys)
	return keys
}

// envOf 将 ctx 中的配置映射为目标程序可识别的环境变量（表见 envMapping）。
func envOf(ctx *adapter.Context) []string {
	env := os.Environ()
	if ctx == nil || ctx.Configuration == nil {
		return env
	}
	for key, envKey := range envMapping {
		if v, ok := ctx.Configuration[key]; ok {
			env = append(env, fmt.Sprintf("%s=%v", envKey, v))
		}
	}
	return env
}

// demoResult 是目标程序输出的结构化结果。
type demoResult struct {
	Status      string  `json:"status"`
	Throughput  float64 `json:"throughput"`
	LatencyMs   float64 `json:"latency_ms"`
	CPUSeconds  float64 `json:"cpu_seconds"`
	MemoryBytes int64   `json:"memory_bytes"`
	Checksum    string  `json:"checksum"`
	Correctness bool    `json:"correctness"`
	Workers     int     `json:"workers"`
	BufferSize  int     `json:"buffer_size"`
	Size        int     `json:"size"`
}

// readGoMod 解析 go.mod 的 module 名与 go 版本。
func readGoMod(workDir string) (module, goVersion string, err error) {
	path := filepath.Join(workDir, "go.mod")
	f, err := os.Open(path)
	if err != nil {
		return "", "", fmt.Errorf("未找到 go.mod（%s），不是 Go 项目", path)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "module "):
			module = strings.TrimSpace(strings.TrimPrefix(line, "module "))
		case strings.HasPrefix(line, "go "):
			goVersion = strings.TrimSpace(strings.TrimPrefix(line, "go "))
		}
	}
	if module == "" {
		return "", "", fmt.Errorf("go.mod 缺少 module 声明")
	}
	return module, goVersion, nil
}

// defaultManifest 返回 Go Adapter 的能力声明。
func defaultManifest() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "go-adapter",
		Name:            "Go Language Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeLanguage,
		Language:        "go",
		CapabilityLevel: adapter.CapabilityBenchmark, // L2：Benchmark + 正确性验证

		// Benchmark runs bench to completion; serve is a separate entry point.
		CapabilityProfile: &adapter.CapabilityProfile{
			Build:          adapter.BuildModeSource,
			Lifecycle:      adapter.LifecycleModeOneShot,
			Params:         adapter.ParamsModeDeclared,
			Config:         adapter.ConfigModeNone,
			Source:         adapter.SourceModeWritable,
			Workload:       adapter.WorkloadModeInputArgs,
			Correctness:    adapter.CorrectnessModeOutputCompare,
			Rollback:       adapter.RollbackModeNone,
			Reconciliation: adapter.ReconciliationModeNone,
			Warmup:         adapter.WarmupModeUnspecified,
		},
		Capabilities: []string{
			adapter.CapProgramDiscovery,
			adapter.CapParameterDiscovery,
			adapter.CapRuntimeTuning,
			adapter.CapBenchmark,
			adapter.CapCorrectnessValidation,
		},
		SupportedProgramTypes: []string{"service", "cli", "library"},
		SupportedLanguages:    []string{"go"},
		SupportedOperations: []string{
			"discover", "validate_environment", "inspect", "discover_parameters",
			"apply_configuration", "start", "stop", "health_check",
			"collect_metrics", "benchmark", "validate_correctness",
		},
		Interfaces: []string{
			"describe", "discover", "validate_environment", "inspect",
			"discover_parameters", "apply_configuration", "start", "stop",
			"health_check", "collect_metrics", "benchmark", "validate_correctness",
		},
		ParameterSchemas: parameterSchemas(),
		// 负载维度声明（领域无关的参数化容器）：只声明本 Adapter 的 Benchmark
		// 运行路径上真正读取的配置键，取值均落在 ParameterSchemas 声明的合法区间内。
		LoadDimensions: loadDimensions(),
		// 指标声明（含「多大变化才算实际有意义」的指标级门槛，DEC-014）。
		//
		// PracticalEffectThreshold 的取值依据是**实测轮间噪声带**（只跑程序本体、
		// 不含容器与发压客户端）。一共测了两轮，取值以**更差的那一轮**为准：
		//
		//	n=10（`for i in $(seq 10); do go-demo --size=1000000; done`）
		//	  throughput   相对标准差 18.5%（极差 56.9%）
		//	  latency_ms   相对标准差 17.5%（极差 56.5%）
		//	  cpu_seconds  相对标准差  8.8%（极差 31.6%）
		//	  memory_bytes 相对标准差 30.4%（2840 / 6040 两档跳变）
		//	n=5（复测，用来确认第一轮的结论没有把噪声低估）
		//	  throughput   相对标准差 17.1%
		//	  latency_ms   相对标准差 18.5%
		//	  memory_bytes 相对标准差 42.5%（仍是 2840 / 6040 两档，相差 113%）
		//
		// 取值规则：**取噪声带上方的第一个 5% 整数点**（ceil(rel_sd / 5%) × 5%），
		// 且必须**高于最差一次实测的噪声带**。理由：门槛低于噪声带时它就不再有约束力 ——
		// 一次 3 轮实验里 3% 的差别根本分辨不出来，把它算作「有实际意义」等于用统计学的
		// 名义给噪声盖章。这也直接回答了「5% 够不够」：对这个程序的吞吐/延迟，5%
		// **在噪声带以下**，所以它必须能被指标自己覆盖掉，而不是靠改常量重编译。
		//
		// 按规则落到具体指标：throughput 20%（最差 18.5%）、latency_ms 20%（最差 18.5%）、
		// cpu_seconds 10%（唯一一轮实测 8.8%）。memory_bytes 是**例外**，取 50%，
		// 理由与它自身的已知缺陷见下面该指标的注释（它的噪声带两次实测就从 30.4% 漂到 42.5%，
		// 按规则应取 45%，但双峰分布下「45% 还是 50%」没有统计依据，客户拍板取 50%）。
		//
		// 已知限制（不要当成严谨的效应量估计）：
		//   - 测的是「能不能分辨」，不是「值不值得在意」。业务上的可感知量级可能更高，
		//     这些数是**下界**，有用户反馈后应当上调；
		//   - 未含容器调度与压测客户端引入的额外抖动 ⇒ 真实噪声只会更大，
		//     因此平台路径上的门槛不应低于这里的值。
		MetricSchemas: []adapter.MetricSchema{
			// 吞吐与延迟在本工作负载下近似互为倒数（固定规模的闭环压测），噪声同源，取值同档。
			{Name: "throughput", Type: "gauge", Unit: "ops_per_sec", Description: "吞吐量", LowerIsBetter: false, PracticalEffectThreshold: 0.20},
			{Name: "latency_ms", Type: "gauge", Unit: "ms", Description: "延迟", LowerIsBetter: true, PracticalEffectThreshold: 0.20},
			// CPU 秒由程序自报（rusage），噪声显著小于墙上时间类指标。
			{Name: "cpu_seconds", Type: "gauge", Unit: "s", Description: "CPU 时间", LowerIsBetter: true, PracticalEffectThreshold: 0.10},
			// 内存分配：实测两档跳变（2840 / 6040，相差 113%），噪声带最宽。
			// 两次实测的相对标准差分别是 30.4%（n=10）与 42.5%（n=5），
			// 阈值取 **50%** —— 必须高于最差一次实测的噪声带（30.4% 的 0.35 是不够的）。
			//
			// ★ 已知缺陷（**不是「已解决」**，后续项见 TASKS.md P4-11）：
			// 这个指标在本程序上**只有两个取值** —— 2840 / 6040，二者相差 3200B，
			// 正好是分配器整块粒度（≈3.1KB）的整数倍对齐。也就是说它是**双峰分布**，
			// 不是连续噪声。因此比例阈值在这里只能压住噪声、**几乎无法区分真实退化**：
			// 一次值得在意的内存退化（例如 2.8KB → 5.9KB）与一次噪声跳变在数值上完全重合，
			// 任何单一比例阈值要么放过真实退化，要么把噪声判成退化。
			// 正确的方向是「按分配块粒度做量化判定」或换更小粒度的测量方式，
			// 那是单独一轮的工作；本轮只做一件事：把阈值抬到噪声带之上，
			// 让判定**不再用一个低于噪声的数字给噪声盖章**。
			{Name: "memory_bytes", Type: "gauge", Unit: "bytes", Description: "内存分配", LowerIsBetter: true, PracticalEffectThreshold: 0.50},
		},
		RuntimeRequirements: adapter.RuntimeRequirements{
			SupportedOS:            []string{"linux", "darwin"},
			SupportedArchitectures: []string{"amd64", "arm64"},
			Tools:                  []string{"go"},
		},
	}
}

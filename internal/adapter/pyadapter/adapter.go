package pyadapter

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 adapter.Adapter 接口（12 个基础方法），使 py-demo 可接入工作台
// 并支持参数优化（workers）+ Benchmark + 正确性验证（叠加 source.go 的源码优化）。

// Describe 返回 Python Adapter 的能力声明。
func (a *Adapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "python-adapter",
		Name:            "Python Language Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeLanguage,
		Language:        "python",
		CapabilityLevel: adapter.CapabilitySourceOptimization, // L3：源码优化
		Capabilities: []string{
			adapter.CapProgramDiscovery,
			adapter.CapParameterDiscovery,
			adapter.CapRuntimeTuning,
			adapter.CapBenchmark,
			adapter.CapCorrectnessValidation,
			adapter.CapSourceAnalysis,
			adapter.CapSourcePatch,
			adapter.CapBuild,
		},
		SupportedProgramTypes: []string{"cli", "service"},
		SupportedLanguages:    []string{"python"},
		SupportedOperations: []string{
			"discover", "validate_environment", "inspect", "discover_parameters",
			"apply_configuration", "benchmark", "validate_correctness",
			"parse_source", "analyze_source", "locate_hotspots", "apply_patch", "build", "run_tests",
		},
		Interfaces: []string{
			"describe", "discover", "validate_environment", "inspect",
			"discover_parameters", "apply_configuration", "benchmark", "validate_correctness",
		},
		ParameterSchemas: []adapter.ParameterSchema{
			{Name: "workers", Type: "integer", Description: "分块求和线程数", Default: 4, Minimum: 1, Maximum: 32, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		},
		// 负载维度声明（领域无关的参数化容器）：只声明本 Adapter 的 Benchmark
		// 运行路径上真正读取的配置键，取值均落在 ParameterSchemas 声明的合法区间内。
		LoadDimensions: []adapter.LoadDimension{
			{Name: "workers", Label: "并发度", Unit: "线程", Values: []string{"1", "4", "8", "16"}, Default: "4", Full: true, Description: "分块求和线程数（以 --workers=N 传给被测程序；合法区间 1-32，默认 4）"},
			{Name: "size", Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "工作负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
		},
		MetricSchemas: []adapter.MetricSchema{
			{Name: "throughput", Type: "gauge", Unit: "ops_per_sec", Description: "吞吐量", LowerIsBetter: false},
			{Name: "latency_ms", Type: "gauge", Unit: "ms", Description: "延迟", LowerIsBetter: true},
			{Name: "cpu_seconds", Type: "gauge", Unit: "s", Description: "CPU 时间", LowerIsBetter: true},
			{Name: "memory_bytes", Type: "gauge", Unit: "bytes", Description: "峰值 RSS", LowerIsBetter: true},
		},
		RuntimeRequirements: adapter.RuntimeRequirements{
			SupportedOS:            []string{"linux", "darwin"},
			SupportedArchitectures: []string{"amd64", "arm64"},
			Tools:                  []string{"python3"},
		},
	}
}

// Discover 发现 py-demo 结构与运行环境。
func (a *Adapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	if _, err := sourcePath(ctx); err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"language":     "python",
			"module":       "py-demo",
			"build_system": "none",
		},
	}, nil
}

// ValidateEnvironment 检查 python3 可用。
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := exec.LookPath(pythonBin())
	if err != nil {
		return adapter.NewFailedResult("python3 工具链不可用"), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"python_path": path}}, nil
}

// Inspect 分析 py-demo 结构。
func (a *Adapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return a.Discover(ctx)
}

// DiscoverParameters 返回可调参数 schema。
func (a *Adapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status:     adapter.StatusSuccess,
		Parameters: a.Describe().ParameterSchemas,
	}, nil
}

// ApplyConfiguration 应用配置（幂等，覆盖式合并）。
func (a *Adapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	// 合并进**新 map**（不原地改 ctx.Configuration）：配置在整轮任务里被多个环节共享，
	// 原地改会让后面的候选 / 源码优化继承前面的值。理由详见 adapter.ApplyConfig。
	adapter.ApplyConfig(ctx, cfg)
	return adapter.NewSuccessResult(), nil
}

// Start/Stop/HealthCheck：py-demo 为一次性 CLI，无常驻进程。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewFailedResult("py-demo 为一次性 CLI，不支持 serve 模式"), nil
}
func (a *Adapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *Adapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnknown}, nil
}

// CollectMetrics 运行单次负载并采集指标。
func (a *Adapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := runPyDemo(ctx, "--mode=once")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return metricsResult(r), nil
}

// Benchmark 运行 benchmark 模式并采集指标。
func (a *Adapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := runPyDemo(ctx, "--mode=bench")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	res := metricsResult(r)
	res.Data = map[string]interface{}{"correctness": r.Correctness}
	return res, nil
}

// ValidateCorrectness 校验业务正确性（优先用户契约的多检查项，D06 §4.6；回退 sum == expected）。
func (a *Adapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(adapter.ContractWorkDir(ctx), checks), nil
	}
	r, err := runPyDemo(ctx, "--mode=once")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if !r.Correctness {
		return adapter.NewFailedResult("正确性校验失败"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"passed": true, "checksum": r.Checksum, "output_hash": r.Checksum},
	}, nil
}

// ---- 内部助手 ----

// pyResult 是 py-demo 输出的结构化结果（对齐 go-demo 的 demoResult）。
type pyResult struct {
	Status      string  `json:"status"`
	Throughput  float64 `json:"throughput"`
	LatencyMs   float64 `json:"latency_ms"`
	CPUSeconds  float64 `json:"cpu_seconds"`
	MemoryBytes int64   `json:"memory_bytes"`
	Checksum    string  `json:"checksum"`
	Correctness bool    `json:"correctness"`
	Workers     int     `json:"workers"`
	Size        int     `json:"size"`
}

// runPyDemo 运行 py-demo 并注入配置，返回解析后的结果。
func runPyDemo(ctx *adapter.Context, args ...string) (*pyResult, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return nil, err
	}
	cmdArgs := append([]string{path}, args...)
	if ctx != nil && ctx.Configuration != nil {
		if v, ok := ctx.Configuration["workers"]; ok {
			cmdArgs = append(cmdArgs, "--workers", fmt.Sprint(v))
		}
		if v, ok := ctx.Configuration["size"]; ok {
			cmdArgs = append(cmdArgs, "--size", fmt.Sprint(v))
		}
	}
	// 运行被优化的目标程序（py-demo）：带超时，避免目标程序 hang（programTimeout = 300s）。
	out, err := runToolTimeout("", nil, programTimeout, pythonBin(), cmdArgs...)
	if err != nil {
		return nil, fmt.Errorf("执行 py-demo 失败: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	var r pyResult
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("解析 py-demo 输出失败: %w", err)
	}
	return &r, nil
}

func metricsResult(r *pyResult) *adapter.Result {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{
			"throughput":   {Value: r.Throughput, Unit: "ops_per_sec"},
			"latency_ms":   {Value: r.LatencyMs, Unit: "ms"},
			"cpu_seconds":  {Value: r.CPUSeconds, Unit: "s"},
			"memory_bytes": {Value: float64(r.MemoryBytes), Unit: "bytes"},
		},
	}
}

// 确保 os 未使用时移除告警（保留 import 以供扩展）。
var _ = os.Getenv

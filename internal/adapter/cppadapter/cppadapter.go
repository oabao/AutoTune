// Package cppadapter 实现 C++ 程序的源码优化（L3，多语言引擎复用）。
//
// 复用 sourceutil.CppLang（无关键字的括号式函数体）+ g++ 编译 + 运行结果正确性校验。
package cppadapter

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
)

// Adapter 是 C++ 源码优化适配器。
type Adapter struct{}

// New 创建 C++ 适配器。
func New() *Adapter { return &Adapter{} }

func sourcePath(ctx *adapter.Context) (string, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return "", fmt.Errorf("源码优化需要 work_dir")
	}
	return filepath.Join(ctx.WorkDir, "examples", "cpp-demo", "main.cpp"), nil
}

// Describe 返回 C++ Adapter 能力声明。
func (a *Adapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "cpp-adapter",
		Name:            "C++ Language Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeLanguage,
		Language:        "cpp",
		CapabilityLevel: adapter.CapabilitySourceOptimization,

		CapabilityProfile: &adapter.CapabilityProfile{
			Build:          adapter.BuildModeSource,
			Lifecycle:      adapter.LifecycleModeOneShot,
			Params:         adapter.ParamsModeNone,
			Config:         adapter.ConfigModeNone,
			Source:         adapter.SourceModeWritable,
			Workload:       adapter.WorkloadModeInputArgs,
			Correctness:    adapter.CorrectnessModeOutputCompare,
			Rollback:       adapter.RollbackModeNone,
			Reconciliation: adapter.ReconciliationModeNone,
			Warmup:         adapter.WarmupModeUnspecified,
		},
		Capabilities: []string{
			adapter.CapProgramDiscovery, adapter.CapBenchmark,
			adapter.CapCorrectnessValidation, adapter.CapSourceAnalysis,
			adapter.CapSourcePatch, adapter.CapBuild,
		},
		SupportedProgramTypes: []string{"cli", "service"},
		SupportedLanguages:    []string{"cpp"},
		// 负载维度声明（领域无关的参数化容器）：只声明本 Adapter 的 Benchmark
		// 运行路径上真正读取的配置键，取值均落在 ParameterSchemas 声明的合法区间内。
		LoadDimensions: loadDimensions(),
		MetricSchemas: []adapter.MetricSchema{
			{Name: "throughput", Type: "gauge", Unit: "ops_per_sec", Description: "吞吐量", LowerIsBetter: false},
			{Name: "cpu_seconds", Type: "gauge", Unit: "s", Description: "CPU 时间", LowerIsBetter: true},
		},
		RuntimeRequirements: adapter.RuntimeRequirements{
			SupportedOS:            []string{"linux", "darwin"},
			SupportedArchitectures: []string{"amd64", "arm64"},
			Tools:                  []string{"g++"},
		},
	}
}

// ParseSource 解析 C++ 源码结构（复用 sourceutil.CppLang）。
func (a *Adapter) ParseSource(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return adapter.NewFailedResult("读取源码失败: " + err.Error()), nil
	}
	src := string(b)
	model := sourceutil.ParseModel(src, sourceutil.CppLang, ctx.ProgramID, "examples/cpp-demo/main.cpp")
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":      "examples/cpp-demo/main.cpp",
			"source":    src,
			"functions": sourceutil.ListFunctions(src, sourceutil.CppLang),
			"model":     model,
		},
	}, nil
}

// AnalyzeSource 分析源码（复用 ParseSource）。
func (a *Adapter) AnalyzeSource(ctx *adapter.Context) (*adapter.Result, error) {
	return a.ParseSource(ctx)
}

// LocateHotspots 用 macOS `sample` 采样定位真实热点函数（回退：命名启发式）。
func (a *Adapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	if res, err := a.CollectProfile(ctx); err == nil && res.Status == adapter.StatusSuccess {
		if hs, ok := res.Data["hotspots"].([]string); ok && len(hs) > 0 {
			return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"hotspots": hs}}, nil
		}
	}
	r, _ := a.ParseSource(ctx)
	funcs, _ := r.Data["functions"].([]string)
	var hotspots []string
	for _, f := range funcs {
		if strings.Contains(f, "sum") || strings.Contains(f, "main") || strings.Contains(f, "run") {
			hotspots = append(hotspots, f)
		}
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"hotspots": hotspots}}, nil
}

// CollectProfile 用 macOS 自带 `sample` 采样热点函数（D03 §10.4）。
func (a *Adapter) CollectProfile(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	dir := filepath.Dir(path)
	bin := filepath.Join(dir, "cpp-demo-bin")
	// -O0 编译，避免热点循环被编译器优化掉（带超时，toolTimeout = 120s）。
	if out, err := runTool("", nil, "g++", "-O0", "-o", bin, path); err != nil {
		return adapter.NewFailedResult("编译失败: " + err.Error() + "\n" + strings.TrimSpace(string(out))), nil
	}
	// 后台启动（大负载让程序运行足够久，供采样）。
	// 保留 `cmd.Start()` 的后台语义，同时附加最长存活时间保护（programTimeout = 300s）。
	cmd, stop, err := startTool("", nil, programTimeout, bin, "--rounds=200000000", "--size=100000000")
	if err != nil {
		return adapter.NewFailedResult("启动失败: " + err.Error()), nil
	}
	defer stop()

	sampleFile := filepath.Join(dir, "sample.txt")
	defer os.Remove(sampleFile)
	// sample 采样：带超时（toolTimeout = 120s）。
	_, _ = runTool("", nil, "sample", strconv.Itoa(cmd.Process.Pid), "4", "-file", sampleFile)

	b, err := os.ReadFile(sampleFile)
	if err != nil {
		return adapter.NewFailedResult("读取 sample 输出失败: " + err.Error()), nil
	}
	hotspots := parseSample(string(b))
	if len(hotspots) == 0 {
		return adapter.NewFailedResult("未从 sample 解析到热点函数"), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"hotspots": hotspots}}, nil
}

// parseSample 从 macOS `sample` 输出的「Sort by top of stack」列表提取热点函数名。
func parseSample(out string) []string {
	idx := strings.Index(out, "Sort by top of stack")
	if idx < 0 {
		return nil
	}
	var hotspots []string
	seen := map[string]bool{}
	for _, line := range strings.Split(out[idx:], "\n") {
		if !strings.Contains(line, "(in ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[0]
		if i := strings.Index(name, "("); i >= 0 {
			name = name[:i] // sum(int) → sum
		}
		if name == "" || name == "main" || name == "start" || strings.HasPrefix(name, "Thread") {
			continue
		}
		if !seen[name] {
			seen[name] = true
			hotspots = append(hotspots, name)
		}
		if len(hotspots) >= 10 {
			break
		}
	}
	return hotspots
}

// ApplyPatch 应用函数级 Patch（复用 sourceutil.CppLang 括号式替换）。
func (a *Adapter) ApplyPatch(ctx *adapter.Context, patch map[string]interface{}) (*adapter.Result, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	b, _ := os.ReadFile(path)
	src := string(b)
	newSrc := src
	if content, ok := patch["content"].(string); ok && strings.TrimSpace(content) != "" {
		newSrc = content
	} else {
		fn, _ := patch["function"].(string)
		code, _ := patch["code"].(string)
		if fn == "" || strings.TrimSpace(code) == "" {
			return adapter.NewFailedResult("patch 需含 function+code 或 content"), nil
		}
		replaced, err := sourceutil.ReplaceFunction(src, fn, code, sourceutil.CppLang)
		if err != nil {
			return adapter.NewFailedResult(err.Error()), nil
		}
		newSrc = replaced
	}
	if err := os.WriteFile(path, []byte(newSrc), 0o644); err != nil {
		return adapter.NewFailedResult("写回源码失败: " + err.Error()), nil
	}
	return adapter.NewSuccessResult(), nil
}

// Build 编译（优先用户契约的构建命令，D03 §3.3；回退 g++ 单文件编译）。
func (a *Adapter) Build(ctx *adapter.Context) (*adapter.Result, error) {
	start := time.Now()
	var log string
	var artifacts []adapter.BuildArtifact

	if ctx != nil && ctx.Build != nil && strings.TrimSpace(ctx.Build.BuildCommand) != "" {
		dir := buildDir(ctx)
		// 走 BuildSpec.Env 声明的编译环境（nil = 本地执行，行为与历史一致）。
		out, err := adapter.RunSpecified(context.Background(), ctx.BuildEnvironment(), dir, ctx.Build.BuildCommand, ctx.Build.BuildTimeout())
		if err != nil {
			return adapter.NewFailedResult("构建失败: " + err.Error() + "\n" + strings.TrimSpace(string(out))), nil
		}
		log = strings.TrimSpace(string(out))
	} else {
		path, err := sourcePath(ctx)
		if err != nil {
			return adapter.NewFailedResult(err.Error()), nil
		}
		bin := filepath.Join(filepath.Dir(path), "cpp-demo-bin")
		// -Wall -Wextra 开启编译期静态告警（D03 §6.2 Step 5）；带超时（toolTimeout = 120s）。
		out, berr := runTool("", nil, "g++", "-O2", "-Wall", "-Wextra", "-o", bin, path)
		if berr != nil {
			return adapter.NewFailedResult("编译失败: " + berr.Error() + "\n" + strings.TrimSpace(string(out))), nil
		}
		log = strings.TrimSpace(string(out))
		artifacts = []adapter.BuildArtifact{adapter.ComputeArtifact(bin)}
	}

	// 静态检查（用户声明命令优先，D03 §6.2 Step 5）。
	scCmd := ""
	if ctx != nil && ctx.Build != nil {
		scCmd = ctx.Build.StaticCheckCmd
	}
	// 静态检查（用户声明命令优先，D03 §6.2 Step 5），在编译环境中执行。
	staticCheck := adapter.RunStaticCheckIn(ctx.BuildEnvironment(), buildDir(ctx), scCmd, adapter.EffectiveBuildTimeout(ctx))

	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"build": adapter.BuildResult{
				Status:      adapter.StatusSuccess,
				Log:         log,
				DurationMs:  time.Since(start).Milliseconds(),
				Artifacts:   artifacts,
				StaticCheck: staticCheck,
			},
		},
	}, nil
}

// buildDir 返回用户契约的源码目录（未指定则 WorkDir）。
func buildDir(ctx *adapter.Context) string {
	if ctx == nil {
		return ""
	}
	if ctx.Build != nil && strings.TrimSpace(ctx.Build.SourceDir) != "" {
		return filepath.Join(ctx.WorkDir, ctx.Build.SourceDir)
	}
	return ctx.WorkDir
}

// RunTests 运行测试/验证（优先用户契约，D06 §4.6；回退运行结果正确性校验）。
func (a *Adapter) RunTests(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(buildDir(ctx), checks), nil
	}
	if ctx != nil && ctx.Build != nil && strings.TrimSpace(ctx.Build.ValidationCmd) != "" {
		// 验证命令通常要运行编译产物，因此在 runtime 环境（回退编译环境）中执行。
		out, err := adapter.RunSpecified(context.Background(), ctx.ValidationEnvironment(), buildDir(ctx), ctx.Build.ValidationCmd, ctx.Build.ValidationTimeout())
		if err != nil {
			return adapter.NewFailedResult("验证失败: " + err.Error() + "\n" + strings.TrimSpace(string(out))), nil
		}
		return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true}}, nil
	}
	r, err := runCppDemo(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if !r.Correctness {
		return adapter.NewFailedResult("正确性校验失败"), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true}}, nil
}

// ---- Adapter 基础方法（接入工作台）----

// Discover 发现程序结构。
func (a *Adapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	if _, err := sourcePath(ctx); err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"language": "cpp", "module": "cpp-demo"}}, nil
}

// ValidateEnvironment 检查 g++。
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	if _, err := exec.LookPath("g++"); err != nil {
		return adapter.NewFailedResult("g++ 工具链不可用"), nil
	}
	return adapter.NewSuccessResult(), nil
}

// Inspect 分析结构（复用 Discover）。
func (a *Adapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) { return a.Discover(ctx) }

// DiscoverParameters 返回可调参数（size：负载规模）。
func (a *Adapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Parameters: []adapter.ParameterSchema{
			{Name: "size", Type: "integer", Description: "负载规模", Default: 1000000, Minimum: 1000, Maximum: 10000000, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		},
	}, nil
}

// ApplyConfiguration 应用配置（幂等）。
func (a *Adapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	// 应用前必须校验（N46）：本 Adapter 只读取 LoadDimensions 声明的键（size），
	// 其余键写进配置也不会有任何消费者 —— 静默接受它们等于让候选「报成功但没生效」。
	normalized, err := paramValidator.NormalizeConfiguration(cfg)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	// 合并进**新 map**（不原地改 ctx.Configuration）：配置在整轮任务里被多个环节共享，
	// 原地改会让后面的候选 / 源码优化继承前面的值。理由详见 adapter.ApplyConfig。
	adapter.ApplyConfig(ctx, normalized)
	// ★ N45-j：成功时自报「本适配器真正会消费的键」。cpp 没有可调参数，
	// 但**仍有注入**（size / command）—— 两者不是一回事，见 injectedConfigKeys 的注释。
	return adapter.NewSuccessResultWithInjection(a.injectedKeys()...), nil
}

// Start/Stop/HealthCheck：一次性 CLI。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewFailedResult("cpp-demo 为一次性 CLI"), nil
}
func (a *Adapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *Adapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnknown}, nil
}

// CollectMetrics 单次负载采集指标。
func (a *Adapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := runCppDemo(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return metrics(r), nil
}

// Benchmark 运行 benchmark。
func (a *Adapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := runCppDemo(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	res := metrics(r)
	res.Data = map[string]interface{}{"correctness": r.Correctness}
	return res, nil
}

// ValidateCorrectness 校验正确性（优先用户契约的多检查项，D06 §4.6；回退运行结果正确性校验）。
func (a *Adapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(buildDir(ctx), checks), nil
	}
	r, err := runCppDemo(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if !r.Correctness {
		return adapter.NewFailedResult("正确性校验失败"), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true, "checksum": r.Checksum, "output_hash": r.Checksum}}, nil
}

// ---- 内部助手 ----

type cppResult struct {
	Status      string  `json:"status"`
	Throughput  float64 `json:"throughput"`
	CPUSeconds  float64 `json:"cpu_seconds"`
	MemoryBytes int64   `json:"memory_bytes"`
	Correctness bool    `json:"correctness"`
	Checksum    string  `json:"checksum"`
}

func runCppDemo(ctx *adapter.Context) (*cppResult, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return nil, err
	}
	bin := filepath.Join(filepath.Dir(path), "cpp-demo-bin")
	// 编译后运行（编译带超时，toolTimeout = 120s）。
	if out, err := runTool("", nil, "g++", "-O2", "-o", bin, path); err != nil {
		return nil, fmt.Errorf("编译失败: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	args := []string{"--rounds=5"}
	if ctx != nil && ctx.Configuration != nil {
		if v, ok := ctx.Configuration[paramSize]; ok {
			args = append(args, fmt.Sprintf("--size=%v", v))
		}
	}
	// 运行被优化的目标程序：带超时（programTimeout = 300s），避免目标 hang 永久阻塞。
	out, err := runToolTimeout("", nil, programTimeout, bin, args...)
	if err != nil {
		return nil, fmt.Errorf("运行失败: %w", err)
	}
	var r cppResult
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("解析输出失败: %w", err)
	}
	return &r, nil
}

func metrics(r *cppResult) *adapter.Result {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{
			"throughput":   {Value: r.Throughput, Unit: "ops_per_sec"},
			"cpu_seconds":  {Value: r.CPUSeconds, Unit: "s"},
			"memory_bytes": {Value: float64(r.MemoryBytes), Unit: "bytes"},
		},
	}
}

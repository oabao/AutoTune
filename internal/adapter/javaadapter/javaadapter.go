// Package javaadapter 实现 Java 程序的源码优化（L3，多语言引擎复用）。
//
// 复用 sourceutil.JavaLang（无关键字的括号式函数体）+ javac 编译 + java 运行正确性校验。
package javaadapter

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
)

// Adapter 是 Java 源码优化适配器。
type Adapter struct{}

// New 创建 Java 适配器。
func New() *Adapter { return &Adapter{} }

func sourcePath(ctx *adapter.Context) (string, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return "", fmt.Errorf("源码优化需要 work_dir")
	}
	return filepath.Join(ctx.WorkDir, "examples", "java-demo", "Main.java"), nil
}

// Describe 返回 Java Adapter 能力声明。
func (a *Adapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "java-adapter",
		Name:            "Java Language Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeLanguage,
		Language:        "java",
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
		SupportedLanguages:    []string{"java"},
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
			Tools:                  []string{"javac", "java"},
		},
	}
}

// ParseSource 解析 Java 源码结构（复用 sourceutil.JavaLang）。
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
	model := sourceutil.ParseModel(src, sourceutil.JavaLang, ctx.ProgramID, "examples/java-demo/Main.java")
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":      "examples/java-demo/Main.java",
			"source":    src,
			"functions": sourceutil.ListFunctions(src, sourceutil.JavaLang),
			"model":     model,
		},
	}, nil
}

// AnalyzeSource 分析源码（复用 ParseSource）。
func (a *Adapter) AnalyzeSource(ctx *adapter.Context) (*adapter.Result, error) {
	return a.ParseSource(ctx)
}

// LocateHotspots 用 JFR 定位真实热点函数（回退：命名启发式）。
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

// CollectProfile 用 JDK 自带 JFR（Java Flight Recorder）采集热点方法（D03 §10.4）。
func (a *Adapter) CollectProfile(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	dir := filepath.Dir(path)
	// javac 编译：带超时（toolTimeout = 120s）。
	if out, err := runTool("", nil, "javac", "-d", dir, path); err != nil {
		return adapter.NewFailedResult("编译失败: " + err.Error() + "\n" + strings.TrimSpace(string(out))), nil
	}
	jfrFile := filepath.Join(dir, "rec.jfr")
	defer os.Remove(jfrFile)
	// JFR 方法采样（settings=profile），大负载让热点方法成为主导。
	// 直接运行目标程序，必须带超时（programTimeout = 300s），否则目标 hang 会永久阻塞。
	_, _ = runToolTimeout("", nil, programTimeout, "java",
		"-XX:StartFlightRecording=filename="+jfrFile+",settings=profile,duration=8s",
		"-cp", dir, "Main", "--size=300000000", "--rounds=8")
	// jfr print 解析：带超时（toolTimeout = 120s）。
	out, err := runTool("", nil, "jfr", "print", jfrFile)
	if err != nil {
		return adapter.NewFailedResult("JFR 解析失败: " + err.Error()), nil
	}
	hotspots := parseJFRMethods(string(out))
	if len(hotspots) == 0 {
		return adapter.NewFailedResult("未从 JFR 解析到热点方法"), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"hotspots": hotspots}}, nil
}

var jfrMethodRe = regexp.MustCompile(`Main\.([A-Za-z_][A-Za-z0-9_]*)`)

// parseJFRMethods 从 `jfr print` 输出统计 Main.xxx 方法出现次数，按降序返回热点方法名。
func parseJFRMethods(out string) []string {
	counts := map[string]int{}
	for _, m := range jfrMethodRe.FindAllStringSubmatch(out, -1) {
		if len(m) > 1 && m[1] != "main" {
			counts[m[1]]++
		}
	}
	type kv struct {
		name string
		n    int
	}
	list := make([]kv, 0, len(counts))
	for name, n := range counts {
		list = append(list, kv{name, n})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n })
	hotspots := make([]string, 0, len(list))
	for _, e := range list {
		hotspots = append(hotspots, e.name)
	}
	return hotspots
}

// ApplyPatch 应用函数级 Patch（复用 sourceutil.JavaLang 括号式替换）。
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
		replaced, err := sourceutil.ReplaceFunction(src, fn, code, sourceutil.JavaLang)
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

// Build 编译（优先用户契约的构建命令，D03 §3.3；回退 javac 单文件编译）。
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
		dir := filepath.Dir(path)
		// javac 编译：带超时（toolTimeout = 120s）。
		out, berr := runTool("", nil, "javac", "-d", dir, path)
		if berr != nil {
			return adapter.NewFailedResult("编译失败: " + berr.Error() + "\n" + strings.TrimSpace(string(out))), nil
		}
		log = strings.TrimSpace(string(out))
		class := filepath.Join(dir, "Main.class")
		artifacts = []adapter.BuildArtifact{adapter.ComputeArtifact(class)}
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

// RunTests 运行测试/验证（优先用户契约的验证命令，D06 §4.6；回退运行结果正确性校验）。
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
	r, err := runJavaDemo(ctx)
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
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"language": "java", "module": "java-demo"}}, nil
}

// ValidateEnvironment 检查 javac/java。
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	if _, err := exec.LookPath("javac"); err != nil {
		return adapter.NewFailedResult("javac 工具链不可用"), nil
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
	// ★ N45-j：成功时自报「本适配器真正会消费的键」。Java 没有可调参数，但**仍有注入**
	// （size）—— 两者不是一回事，见 injectedConfigKeys 的注释。
	return adapter.NewSuccessResultWithInjection(a.injectedKeys()...), nil
}

// Start/Stop/HealthCheck：一次性 CLI。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewFailedResult("java-demo 为一次性 CLI"), nil
}
func (a *Adapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *Adapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnknown}, nil
}

// CollectMetrics 单次负载采集指标。
func (a *Adapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := runJavaDemo(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return metrics(r), nil
}

// Benchmark 运行 benchmark。
func (a *Adapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := runJavaDemo(ctx)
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
	r, err := runJavaDemo(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if !r.Correctness {
		return adapter.NewFailedResult("正确性校验失败"), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true, "checksum": r.Checksum, "output_hash": r.Checksum}}, nil
}

// ---- 内部助手 ----

type javaResult struct {
	Status      string  `json:"status"`
	Throughput  float64 `json:"throughput"`
	CPUSeconds  float64 `json:"cpu_seconds"`
	MemoryBytes int64   `json:"memory_bytes"`
	Correctness bool    `json:"correctness"`
	Checksum    string  `json:"checksum"`
}

func runJavaDemo(ctx *adapter.Context) (*javaResult, error) {
	path, err := sourcePath(ctx)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	// javac 编译：带超时（toolTimeout = 120s）。
	if out, err := runTool("", nil, "javac", "-d", dir, path); err != nil {
		return nil, fmt.Errorf("编译失败: %w\n%s", err, strings.TrimSpace(string(out)))
	}
	args := []string{"-cp", dir, "Main", "--rounds=5"}
	if ctx != nil && ctx.Configuration != nil {
		if v, ok := ctx.Configuration[paramSize]; ok {
			args = append(args, fmt.Sprintf("--size=%v", v))
		}
	}
	// 运行被优化的目标程序：带超时（programTimeout = 300s），避免目标 hang 永久阻塞。
	out, err := runToolTimeout("", nil, programTimeout, "java", args...)
	if err != nil {
		return nil, fmt.Errorf("运行失败: %w", err)
	}
	var r javaResult
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("解析输出失败: %w", err)
	}
	return &r, nil
}

func metrics(r *javaResult) *adapter.Result {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{
			"throughput":   {Value: r.Throughput, Unit: "ops_per_sec"},
			"cpu_seconds":  {Value: r.CPUSeconds, Unit: "s"},
			"memory_bytes": {Value: float64(r.MemoryBytes), Unit: "bytes"},
		},
	}
}

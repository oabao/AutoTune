package csharpadapter

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 C#/.NET 的语言特有能力：统一参数模型（D03 §4.3）与 .NET 运行时/构建调优映射。
//
// C# 的参数维度与 JVM/Go 不同，必须覆盖四类：
//  1. GC 配置：Server GC / 并发 GC / RetainVM / 堆硬上限 / 堆数量（runtimeconfig.json + DOTNET_* 环境变量）；
//  2. JIT 配置：分层编译（TieredCompilation）、分层 PGO、ReadyToRun（启动 vs 峰值权衡）；
//  3. 线程池：最小/最大线程数（IO 密集 vs CPU 密集）；
//  4. 构建参数：Release 配置、自包含发布、PublishReadyToRun、InvariantGlobalization。

// 参数名常量（对前端/实验记录稳定，不要随意改名）。
const (
	// ParamGCServer 对应 System.GC.Server / DOTNET_gcServer。
	ParamGCServer = "gc_server"
	// ParamGCConcurrent 对应 System.GC.Concurrent / DOTNET_gcConcurrent。
	ParamGCConcurrent = "gc_concurrent"
	// ParamGCRetainVM 对应 System.GC.RetainVM / DOTNET_GCRetainVM。
	ParamGCRetainVM = "gc_retain_vm"
	// ParamGCHeapHardLimitMB 对应 System.GC.HeapHardLimit（字节）/ DOTNET_GCHeapHardLimit（十六进制）。
	ParamGCHeapHardLimitMB = "gc_heap_hard_limit_mb"
	// ParamGCHeapCount 对应 System.GC.HeapCount / DOTNET_GCHeapCount（仅 Server GC 生效）。
	ParamGCHeapCount = "gc_heap_count"
	// ParamTieredCompilation 对应 System.Runtime.TieredCompilation / DOTNET_TieredCompilation。
	ParamTieredCompilation = "tiered_compilation"
	// ParamTieredPGO 对应 System.Runtime.TieredPGO / DOTNET_TieredPGO。
	ParamTieredPGO = "tiered_pgo"
	// ParamReadyToRun 对应 System.Runtime.ReadyToRun / DOTNET_ReadyToRun。
	ParamReadyToRun = "ready_to_run"
	// ParamThreadPoolMinThreads 对应 DOTNET_ThreadPool_MinThreads。
	ParamThreadPoolMinThreads = "threadpool_min_threads"
	// ParamThreadPoolMaxThreads 对应 DOTNET_ThreadPool_MaxThreads。
	ParamThreadPoolMaxThreads = "threadpool_max_threads"
	// ParamConfiguration 是构建配置（Debug / Release，Release 开启优化）。
	ParamConfiguration = "configuration"
	// ParamSelfContained 是自包含发布开关（--self-contained）。
	ParamSelfContained = "self_contained"
	// ParamRuntimeIdentifier 是自包含发布的 RID（-r，如 linux-x64 / osx-arm64）。
	ParamRuntimeIdentifier = "runtime_identifier"
	// ParamPublishReadyToRun 是发布期 ReadyToRun 预编译开关（-p:PublishReadyToRun=true）。
	ParamPublishReadyToRun = "publish_ready_to_run"
	// ParamInvariantGlobalization 是 -p:InvariantGlobalization（减小体积、加快启动）。
	ParamInvariantGlobalization = "invariant_globalization"
	// ParamWorkers 是工作负载并发度（传给被测程序）。
	ParamWorkers = "workers"
	// ParamSize 是工作负载规模（传给被测程序）。
	ParamSize = "size"
	// ParamIterations 是工作负载迭代轮数（传给被测程序）。
	ParamIterations = "iterations"
)

// 内部运行期配置键（不属于「可调参数」，由平台/适配器自身写入）。
const (
	// cfgKeyCommand 显式指定可执行入口（apphost 路径或 dotnet 包装脚本）。
	cfgKeyCommand = "command"
	// cfgKeyOutputDir 指定 dotnet publish 输出目录（相对 WorkDir 或绝对路径）。
	cfgKeyOutputDir = "output_dir"
	// cfgKeyAppDLL 指定待运行的应用程序集（.dll）。
	cfgKeyAppDLL = "app_dll"
	// cfgKeyProjectFile 显式指定 .csproj 路径。
	cfgKeyProjectFile = "project_file"
	// cfgKeySourceFile 显式指定待分析/修改的 .cs 源码文件。
	cfgKeySourceFile = "source_file"
)

// parameterSchemas 返回 C#/.NET 的可调参数 Schema（Manifest 与 discover_parameters 共用）。
func parameterSchemas() []adapter.ParameterSchema {
	return []adapter.ParameterSchema{
		{
			Name: ParamGCServer, Type: "boolean",
			Description: "Server GC（每核独立堆，多核高吞吐场景收益明显；单核/低延迟场景可能变差）",
			Default:     false, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true,
		},
		{
			Name: ParamGCConcurrent, Type: "boolean",
			Description: "并发 GC（后台线程回收，降低暂停时长但占用 CPU）",
			Default:     true, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamGCRetainVM, Type: "boolean",
			Description: "RetainVM（保留归还的内存段，减少反复 mmap/munmap 的开销）",
			Default:     false, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true,
		},
		{
			Name: ParamGCHeapHardLimitMB, Type: "integer",
			Description: "GC 堆硬上限（MB，0=不限制；容器内建议设置，避免 OOM Kill）",
			Default:     0, Minimum: 0, Maximum: 1048576, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true,
		},
		{
			Name: ParamGCHeapCount, Type: "integer",
			Description: "GC 堆数量（仅 Server GC 生效，0=按核数自动）",
			Default:     0, Minimum: 0, Maximum: 64, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamTieredCompilation, Type: "boolean",
			Description: "分层编译（关闭可提升长时间运行的峰值性能，牺牲启动速度与首次调用延迟）",
			Default:     true, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true,
		},
		{
			Name: ParamTieredPGO, Type: "boolean",
			Description: "分层 PGO（基于 Profile 的动态优化，.NET 6+ 默认开启）",
			Default:     true, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamReadyToRun, Type: "boolean",
			Description: "允许加载 ReadyToRun 预编译代码（降低启动 JIT 开销，可能抑制部分动态优化）",
			Default:     true, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamThreadPoolMinThreads, Type: "integer",
			Description: "线程池最小线程数（0=运行时默认；IO 密集可上调避免注入延迟）",
			Default:     0, Minimum: 0, Maximum: 32767, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamThreadPoolMaxThreads, Type: "integer",
			Description: "线程池最大线程数（0=运行时默认；过高会增加上下文切换）",
			Default:     0, Minimum: 0, Maximum: 32767, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamConfiguration, Type: "enum",
			Description: "构建配置（Release 开启编译器优化）",
			Default:     "Release", Enum: []string{"Debug", "Release"},
			Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamSelfContained, Type: "boolean",
			Description: "自包含发布（产物携带运行时，目标机无需安装 .NET）",
			Default:     false, Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamRuntimeIdentifier, Type: "string",
			Description: "自包含发布的 RID（如 linux-x64 / osx-arm64；空=框架依赖发布）",
			Default:     "", Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamPublishReadyToRun, Type: "boolean",
			Description: "发布时生成 ReadyToRun 原生代码（改善启动，增加发布耗时与体积）",
			Default:     false, Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamInvariantGlobalization, Type: "boolean",
			Description: "InvariantGlobalization（不加载 ICU，减小体积、加快启动；牺牲全球化行为）",
			Default:     false, Scope: "build", Mutability: "static", Risk: "medium", RestartRequired: true,
		},
		{
			Name: ParamWorkers, Type: "integer",
			Description: "工作负载并发度（传给被测程序）",
			Default:     4, Minimum: 1, Maximum: 256, Scope: "runtime", Mutability: "dynamic", Risk: "low",
		},
		{
			Name: ParamSize, Type: "integer",
			Description: "工作负载规模（传给被测程序）",
			Default:     1000000, Minimum: 1000, Maximum: 100000000, Scope: "runtime", Mutability: "dynamic", Risk: "low",
		},
		{
			Name: ParamIterations, Type: "integer",
			Description: "工作负载迭代轮数（传给被测程序）",
			Default:     5, Minimum: 1, Maximum: 1000, Scope: "runtime", Mutability: "dynamic", Risk: "low",
		},
	}
}

// parameterIndex 是参数名到 Schema 的索引（用于校验，避免每次线性查找）。
var parameterIndex = func() map[string]adapter.ParameterSchema {
	m := make(map[string]adapter.ParameterSchema, len(parameterSchemas()))
	for _, s := range parameterSchemas() {
		m[s.Name] = s
	}
	return m
}()

// defaultParameterValues 返回全部参数的默认值（用于 discover_parameters 的 current 展示）。
func defaultParameterValues() map[string]interface{} {
	out := make(map[string]interface{}, len(parameterIndex))
	for name, s := range parameterIndex {
		out[name] = s.Default
	}
	return out
}

// validateParameter 校验单个参数取值（未知键视为内部运行期配置，透传不校验）。
func validateParameter(name string, value interface{}) error {
	schema, ok := parameterIndex[name]
	if !ok {
		return nil
	}
	switch schema.Type {
	case "boolean":
		if _, ok := asBool(value); !ok {
			return fmt.Errorf("参数 %s 需要布尔值，实际 %v（%T）", name, value, value)
		}
	case "integer":
		n, ok := asInt(value)
		if !ok {
			return fmt.Errorf("参数 %s 需要整数，实际 %v（%T）", name, value, value)
		}
		if min, ok := asInt(schema.Minimum); ok && n < min {
			return fmt.Errorf("参数 %s 取值 %d 小于下界 %d", name, n, min)
		}
		if max, ok := asInt(schema.Maximum); ok && n > max {
			return fmt.Errorf("参数 %s 取值 %d 超过上界 %d", name, n, max)
		}
	case "enum":
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("参数 %s 需要字符串枚举值，实际 %v（%T）", name, value, value)
		}
		for _, candidate := range schema.Enum {
			if str == candidate {
				return nil
			}
		}
		return fmt.Errorf("参数 %s 取值 %q 不在候选 %v 内", name, str, schema.Enum)
	case "string":
		if _, ok := value.(string); !ok {
			return fmt.Errorf("参数 %s 需要字符串，实际 %v（%T）", name, value, value)
		}
	}
	return nil
}

// normalizeValue 把外部传入的宽松取值归一化为 Schema 类型（如 "true"→true、3.0→3）。
func normalizeValue(name string, value interface{}) interface{} {
	schema, ok := parameterIndex[name]
	if !ok {
		return value
	}
	switch schema.Type {
	case "boolean":
		if b, ok := asBool(value); ok {
			return b
		}
	case "integer":
		if n, ok := asInt(value); ok {
			return n
		}
	}
	return value
}

// asBool 把 bool / "true" / "1" / 1 归一化为 bool。
func asBool(v interface{}) (bool, bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true", "1", "yes", "on":
			return true, true
		case "false", "0", "no", "off":
			return false, true
		}
	case float64:
		return t != 0, true
	case float32:
		return t != 0, true
	case int:
		return t != 0, true
	case int64:
		return t != 0, true
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n != 0, true
		}
	}
	return false, false
}

// asInt 把 int / float64 / json.Number / 数字字符串归一化为 int。
func asInt(v interface{}) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int32:
		return int(t), true
	case int64:
		return int(t), true
	case float64:
		return int(t), true
	case float32:
		return int(t), true
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n), true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n, true
		}
	}
	return 0, false
}

// lookupBool 读取布尔参数，返回 (值, 是否显式配置)。
func lookupBool(cfg map[string]interface{}, name string) (bool, bool) {
	if cfg == nil {
		return false, false
	}
	raw, ok := cfg[name]
	if !ok {
		return false, false
	}
	return asBool(raw)
}

// lookupInt 读取整数参数，返回 (值, 是否显式配置)。
func lookupInt(cfg map[string]interface{}, name string) (int, bool) {
	if cfg == nil {
		return 0, false
	}
	raw, ok := cfg[name]
	if !ok {
		return 0, false
	}
	return asInt(raw)
}

// configBool 读取布尔参数，未配置或无法解析时返回 def。
func configBool(cfg map[string]interface{}, name string, def bool) bool {
	if v, ok := lookupBool(cfg, name); ok {
		return v
	}
	return def
}

// configInt 读取整数参数，未配置或无法解析时返回 def。
func configInt(cfg map[string]interface{}, name string, def int) int {
	if v, ok := lookupInt(cfg, name); ok {
		return v
	}
	return def
}

// configString 读取字符串参数，未配置时返回 def。
func configString(cfg map[string]interface{}, name, def string) string {
	if cfg == nil {
		return def
	}
	if raw, ok := cfg[name]; ok {
		if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return def
}

// boolFlag 把布尔值转成 .NET 环境变量约定的 1/0。
func boolFlag(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// runtimeEnvironment 把 GC/JIT/线程池参数映射为 .NET 运行时识别的环境变量。
//
// 只映射「显式配置」的参数：未配置时让运行时使用自身默认值，
// 这样实验记录里的候选配置与实际生效配置一一对应，不会互相污染。
func runtimeEnvironment(cfg map[string]interface{}) []string {
	if cfg == nil {
		return nil
	}
	env := make([]string, 0, 12)
	if v, ok := lookupBool(cfg, ParamGCServer); ok {
		env = append(env, "DOTNET_gcServer="+boolFlag(v))
	}
	if v, ok := lookupBool(cfg, ParamGCConcurrent); ok {
		env = append(env, "DOTNET_gcConcurrent="+boolFlag(v))
	}
	if v, ok := lookupBool(cfg, ParamGCRetainVM); ok {
		env = append(env, "DOTNET_GCRetainVM="+boolFlag(v))
	}
	if v, ok := lookupInt(cfg, ParamGCHeapHardLimitMB); ok && v > 0 {
		// .NET 要求十六进制字节数（0x 前缀）。
		env = append(env, fmt.Sprintf("DOTNET_GCHeapHardLimit=0x%X", int64(v)<<20))
	}
	if v, ok := lookupInt(cfg, ParamGCHeapCount); ok && v > 0 {
		env = append(env, "DOTNET_GCHeapCount="+strconv.Itoa(v))
	}
	if v, ok := lookupBool(cfg, ParamTieredCompilation); ok {
		env = append(env, "DOTNET_TieredCompilation="+boolFlag(v))
	}
	if v, ok := lookupBool(cfg, ParamTieredPGO); ok {
		env = append(env, "DOTNET_TieredPGO="+boolFlag(v))
	}
	if v, ok := lookupBool(cfg, ParamReadyToRun); ok {
		env = append(env, "DOTNET_ReadyToRun="+boolFlag(v))
	}
	if v, ok := lookupInt(cfg, ParamThreadPoolMinThreads); ok && v > 0 {
		env = append(env, "DOTNET_ThreadPool_MinThreads="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamThreadPoolMaxThreads); ok && v > 0 {
		env = append(env, "DOTNET_ThreadPool_MaxThreads="+strconv.Itoa(v))
	}
	// 工作负载参数同样通过环境变量传给被测程序（命令行参数在 workloadArgs 中传）。
	if v, ok := lookupInt(cfg, ParamSize); ok {
		env = append(env, "CSHARP_DEMO_SIZE="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamWorkers); ok {
		env = append(env, "CSHARP_DEMO_WORKERS="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamIterations); ok {
		env = append(env, "CSHARP_DEMO_ITERATIONS="+strconv.Itoa(v))
	}
	sort.Strings(env) // 保证输出确定性（便于单测与实验复现）
	return env
}

// runtimeConfigProperties 把参数映射为 runtimeconfig.json 的 configProperties。
//
// 与 runtimeEnvironment 并存：环境变量是最可靠的运行时覆盖手段，
// runtimeconfig.json 便于「产物级固化调优」（同一个 app 目录再次启动也生效）。
func runtimeConfigProperties(cfg map[string]interface{}) map[string]interface{} {
	props := make(map[string]interface{}, 11)
	if cfg == nil {
		return props
	}
	if v, ok := lookupBool(cfg, ParamGCServer); ok {
		props["System.GC.Server"] = v
	}
	if v, ok := lookupBool(cfg, ParamGCConcurrent); ok {
		props["System.GC.Concurrent"] = v
	}
	if v, ok := lookupBool(cfg, ParamGCRetainVM); ok {
		props["System.GC.RetainVM"] = v
	}
	if v, ok := lookupInt(cfg, ParamGCHeapHardLimitMB); ok && v > 0 {
		props["System.GC.HeapHardLimit"] = int64(v) << 20
	}
	if v, ok := lookupInt(cfg, ParamGCHeapCount); ok && v > 0 {
		props["System.GC.HeapCount"] = v
	}
	if v, ok := lookupBool(cfg, ParamTieredCompilation); ok {
		props["System.Runtime.TieredCompilation"] = v
	}
	if v, ok := lookupBool(cfg, ParamTieredPGO); ok {
		props["System.Runtime.TieredPGO"] = v
	}
	if v, ok := lookupBool(cfg, ParamReadyToRun); ok {
		props["System.Runtime.ReadyToRun"] = v
	}
	if v, ok := lookupInt(cfg, ParamThreadPoolMinThreads); ok && v > 0 {
		props["System.Threading.ThreadPool.MinThreads"] = v
	}
	if v, ok := lookupInt(cfg, ParamThreadPoolMaxThreads); ok && v > 0 {
		props["System.Threading.ThreadPool.MaxThreads"] = v
	}
	return props
}

// runtimeConfigJSON 生成一份最小可用的 runtimeconfig.json（tfm + configProperties）。
//
// 注意：框架依赖应用必须保留原文件的 framework/includedFrameworks，
// 因此真正落地时应使用 mergeRuntimeConfig 合并既有文件；本函数用于无基准文件时的兜底与单测断言。
func runtimeConfigJSON(cfg map[string]interface{}, tfm string) ([]byte, error) {
	if strings.TrimSpace(tfm) == "" {
		tfm = defaultTargetFramework
	}
	root := map[string]interface{}{
		"runtimeOptions": map[string]interface{}{
			"tfm":              tfm,
			"configProperties": runtimeConfigProperties(cfg),
		},
	}
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("runtimeconfig.json 序列化失败: %w", err)
	}
	return append(b, '\n'), nil
}

// mergeRuntimeConfig 把调优参数合并进既有 runtimeconfig.json，保留 framework/其他配置不动。
func mergeRuntimeConfig(base []byte, cfg map[string]interface{}) ([]byte, error) {
	root := map[string]interface{}{}
	if trimmed := strings.TrimSpace(string(base)); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
			return nil, fmt.Errorf("runtimeconfig.json 解析失败: %w", err)
		}
	}
	if root == nil {
		root = map[string]interface{}{}
	}
	opts, _ := root["runtimeOptions"].(map[string]interface{})
	if opts == nil {
		opts = map[string]interface{}{}
	}
	cp, _ := opts["configProperties"].(map[string]interface{})
	if cp == nil {
		cp = map[string]interface{}{}
	}
	for k, v := range runtimeConfigProperties(cfg) {
		cp[k] = v
	}
	opts["configProperties"] = cp
	root["runtimeOptions"] = opts
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("runtimeconfig.json 序列化失败: %w", err)
	}
	return append(b, '\n'), nil
}

// findRuntimeConfig 返回 appDir 下主 runtimeconfig.json（排除 *.dev.json），无则返回空串。
func findRuntimeConfig(appDir string) string {
	if strings.TrimSpace(appDir) == "" {
		return ""
	}
	matches, err := filepath.Glob(filepath.Join(appDir, "*.runtimeconfig.json"))
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	for _, m := range matches {
		if !strings.HasSuffix(m, ".runtimeconfig.dev.json") {
			return m
		}
	}
	return ""
}

// writeRuntimeConfig 把当前配置固化到 appDir 下的 runtimeconfig.json。
//
// 无运行期调优项、或 appDir 下没有 runtimeconfig.json 时返回 ("", nil)：幂等且不产生副作用。
func writeRuntimeConfig(appDir string, cfg map[string]interface{}) (string, error) {
	target := findRuntimeConfig(appDir)
	if target == "" {
		return "", nil
	}
	if len(runtimeConfigProperties(cfg)) == 0 {
		return target, nil
	}
	base, err := os.ReadFile(target)
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败: %w", target, err)
	}
	merged, err := mergeRuntimeConfig(base, cfg)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(target, merged, 0o644); err != nil {
		return "", fmt.Errorf("写入 %s 失败: %w", target, err)
	}
	return target, nil
}

// publishArgs 组装 dotnet publish 参数（构建维度调优）。
func publishArgs(project, outDir string, cfg map[string]interface{}) []string {
	args := []string{"publish", project, "--nologo", "-o", outDir}
	args = append(args, "-c", configString(cfg, ParamConfiguration, "Release"))
	rid := configString(cfg, ParamRuntimeIdentifier, "")
	if rid != "" {
		args = append(args, "-r", rid)
	}
	if configBool(cfg, ParamSelfContained, false) {
		args = append(args, "--self-contained", "true")
	}
	if configBool(cfg, ParamPublishReadyToRun, false) {
		args = append(args, "-p:PublishReadyToRun=true")
	}
	if configBool(cfg, ParamInvariantGlobalization, false) {
		args = append(args, "-p:InvariantGlobalization=true")
	}
	// 分层编译在构建期无法关闭运行时行为，但可在发布时固化默认值（.NET 8+ 支持该 MSBuild 属性）。
	if v, ok := lookupBool(cfg, ParamTieredCompilation); ok && !v {
		args = append(args, "-p:TieredCompilation=false")
	}
	return args
}

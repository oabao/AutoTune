package rustadapter

import (
	"rsi-platform/internal/adapter"
)

// 本文件声明 Rust Adapter 的能力（Manifest）与统一参数模型（D03 §2.2 / §4.3）。
//
// Rust 的调优维度与 Go/Java/C# 不同，必须覆盖四类：
//  1. Cargo profile（写进 Cargo.toml 的 [profile.release]）：
//     opt-level / lto / codegen-units / panic / strip / incremental；
//  2. RUSTFLAGS（编译期代码生成开关）：
//     -C target-cpu=native、-C target-feature=+avx2 等；
//  3. 运行时环境变量：
//     RAYON_NUM_THREADS（rayon 线程池）、TOKIO_WORKER_THREADS（tokio worker）、
//     MALLOC_ARENA_MAX（glibc 分配器 arena 数量）；
//  4. 构建参数：--bin、-j（并行编译度）。

// 参数名常量（对前端/实验记录稳定，不要随意改名）。
const (
	// ParamOptLevel 对应 [profile.release] opt-level（0/1/2/3/s/z）。
	ParamOptLevel = "opt_level"
	// ParamLTO 对应 [profile.release] lto（false/true/thin/fat）。
	ParamLTO = "lto"
	// ParamCodegenUnits 对应 [profile.release] codegen-units。
	ParamCodegenUnits = "codegen_units"
	// ParamPanic 对应 [profile.release] panic（unwind/abort）。
	ParamPanic = "panic"
	// ParamStrip 对应 [profile.release] strip（符号剥离，影响二进制体积）。
	ParamStrip = "strip"
	// ParamIncremental 对应 [profile.release] incremental（关闭可提升优化质量）。
	ParamIncremental = "incremental"
	// ParamTargetCPU 对应 -C target-cpu（如 native / x86-64-v3）。
	ParamTargetCPU = "target_cpu"
	// ParamTargetFeatures 对应 -C target-feature（如 +avx2,+fma）。
	ParamTargetFeatures = "target_features"
	// ParamRayonThreads 对应运行时环境变量 RAYON_NUM_THREADS。
	ParamRayonThreads = "rayon_threads"
	// ParamTokioWorkerThreads 对应运行时环境变量 TOKIO_WORKER_THREADS。
	ParamTokioWorkerThreads = "tokio_worker_threads"
	// ParamMallocArenaMax 对应运行时环境变量 MALLOC_ARENA_MAX（glibc 分配器行为）。
	ParamMallocArenaMax = "malloc_arena_max"
	// ParamJobs 对应 cargo build -j（并行编译任务数）。
	ParamJobs = "jobs"
	// ParamBinName 指定构建/运行的 bin 目标（cargo build --bin <name>）。
	ParamBinName = "bin_name"
	// ParamWorkers 是工作负载并发度（传给被测程序）。
	ParamWorkers = "workers"
	// ParamSize 是工作负载规模（传给被测程序）。
	ParamSize = "size"
	// ParamIterations 是工作负载迭代轮数（传给被测程序）。
	ParamIterations = "iterations"
)

// 内部运行期配置键（不属于「可调参数」，由平台/适配器自身写入）。
const (
	// cfgKeyCommand 显式指定可执行入口（覆盖由构建推导出的二进制路径）。
	cfgKeyCommand = "command"
	// cfgKeyBinPath 记录最近一次构建出的可执行文件绝对路径。
	cfgKeyBinPath = "bin_path"
	// cfgKeyCargoToml 记录被改写/分析的 Cargo.toml 绝对路径。
	cfgKeyCargoToml = "cargo_toml"
	// cfgKeySourceFile 显式指定待分析/修改的 .rs 源码文件。
	cfgKeySourceFile = "source_file"
)

// defaultManifest 返回 Rust Adapter 的能力声明。
func defaultManifest() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "rust-adapter",
		Name:            "Rust Language Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeLanguage,
		Language:        "rust",
		CapabilityLevel: adapter.CapabilitySourceOptimization, // L3：源码分析 + Patch + cargo 构建

		CapabilityProfile: &adapter.CapabilityProfile{
			Build:          adapter.BuildModeSource,
			Lifecycle:      adapter.LifecycleModeOneShot,
			Params:         adapter.ParamsModeDeclared,
			Config:         adapter.ConfigModeFile,
			Source:         adapter.SourceModeWritable,
			Workload:       adapter.WorkloadModeInputArgs,
			Correctness:    adapter.CorrectnessModeOutputCompare,
			Rollback:       adapter.RollbackModeSnapshot,
			Reconciliation: adapter.ReconciliationModeNone,
			Warmup:         adapter.WarmupModeUnspecified,
		},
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
		SupportedProgramTypes: []string{"service", "cli", "library"},
		// 语言键以 "rust" 为主，同时声明常见别名，便于前端按用户输入匹配。
		SupportedLanguages: []string{"rust", "rs", "cargo"},
		SupportedOperations: []string{
			"discover", "validate_environment", "inspect", "discover_parameters",
			"apply_configuration", "start", "stop", "health_check",
			"collect_metrics", "benchmark", "validate_correctness",
			"parse_source", "analyze_source", "locate_hotspots", "apply_patch",
			"build", "run_tests",
		},
		Interfaces: []string{
			"describe", "discover", "validate_environment", "inspect",
			"discover_parameters", "apply_configuration", "start", "stop",
			"health_check", "collect_metrics", "benchmark", "validate_correctness",
			"parse_source", "analyze_source", "locate_hotspots", "apply_patch",
			"build", "run_tests",
		},
		ParameterSchemas: parameterSchemas(),
		// 负载维度声明（领域无关的参数化容器）：只声明本 Adapter 的 Benchmark
		// 运行路径上真正读取的配置键，取值均落在 ParameterSchemas 声明的合法区间内。
		LoadDimensions: loadDimensions(),
		MetricSchemas: []adapter.MetricSchema{
			{Name: "throughput", Type: "gauge", Unit: "ops_per_sec", Description: "吞吐量", LowerIsBetter: false},
			{Name: "latency_ms", Type: "gauge", Unit: "ms", Description: "延迟", LowerIsBetter: true},
			{Name: "cpu_seconds", Type: "gauge", Unit: "s", Description: "CPU 时间", LowerIsBetter: true},
			{Name: "memory_bytes", Type: "gauge", Unit: "bytes", Description: "峰值内存（MaxRSS）", LowerIsBetter: true},
			{Name: "binary_bytes", Type: "gauge", Unit: "bytes", Description: "可执行文件体积（strip/lto 的直接产物）", LowerIsBetter: true},
		},
		RuntimeRequirements: adapter.RuntimeRequirements{
			SupportedOS:            []string{"linux", "darwin", "windows"},
			SupportedArchitectures: []string{"amd64", "arm64"},
			Tools:                  []string{"cargo", "rustc"},
			MemoryMB:               4096,
			CPUCores:               2,
			DiskMB:                 8192, // crate 下载 + target 目录（Rust 中间产物很大）
		},
	}
}

// parameterSchemas 返回 Rust 的可调参数 Schema（Manifest 与 discover_parameters 共用）。
func parameterSchemas() []adapter.ParameterSchema {
	return []adapter.ParameterSchema{
		{
			Name: ParamOptLevel, Type: "enum",
			Description: "优化等级（写进 [profile.release] opt-level；3 最高速度，s/z 最小体积）",
			Default:     "3", Enum: []string{"0", "1", "2", "3", "s", "z"},
			Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamLTO, Type: "enum",
			Description: "链接时优化（fat 跨 crate 全局优化，编译最慢、运行最快；thin 折中；false 关闭）",
			Default:     "false", Enum: []string{"false", "true", "thin", "fat"},
			Scope: "build", Mutability: "static", Risk: "medium", RestartRequired: true,
		},
		{
			Name: ParamCodegenUnits, Type: "integer",
			Description: "代码生成单元数（1 可获得最佳优化但编译最慢；cargo 默认 16）",
			Default:     16, Minimum: 1, Maximum: 256,
			Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamPanic, Type: "enum",
			Description: "panic 策略（abort 体积小、启动快，但无 backtrace；unwind 可捕获 panic）",
			Default:     "unwind", Enum: []string{"unwind", "abort"},
			Scope: "build", Mutability: "static", Risk: "medium", RestartRequired: true,
		},
		{
			Name: ParamStrip, Type: "enum",
			Description: "符号剥离（true 全剥离；debuginfo 仅去调试信息；影响二进制体积）",
			Default:     "false", Enum: []string{"false", "true", "debuginfo", "symbols"},
			Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamIncremental, Type: "boolean",
			Description: "增量编译（关闭可提升优化质量与最终性能，代价是编译变慢）",
			Default:     false, Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamTargetCPU, Type: "string",
			Description: "目标 CPU（RUSTFLAGS -C target-cpu，如 native / x86-64-v3；空=不改）",
			Default:     "", Scope: "build", Mutability: "static", Risk: "high", RestartRequired: true,
		},
		{
			Name: ParamTargetFeatures, Type: "string",
			Description: "目标指令集特性（RUSTFLAGS -C target-feature，如 +avx2,+fma；空=不改）",
			Default:     "", Scope: "build", Mutability: "static", Risk: "high", RestartRequired: true,
		},
		{
			Name: ParamRayonThreads, Type: "integer",
			Description: "rayon 线程池大小（RAYON_NUM_THREADS；0=不改，由 rayon 按核数决定）",
			Default:     0, Minimum: 0, Maximum: 1024,
			Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamTokioWorkerThreads, Type: "integer",
			Description: "tokio worker 线程数（TOKIO_WORKER_THREADS；0=不改，由 tokio 按核数决定）",
			Default:     0, Minimum: 0, Maximum: 1024,
			Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamMallocArenaMax, Type: "integer",
			Description: "glibc malloc arena 上限（MALLOC_ARENA_MAX；0=不改，多线程小对象场景可降低碎片）",
			Default:     0, Minimum: 0, Maximum: 1024,
			Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamJobs, Type: "integer",
			Description: "并行编译任务数（cargo build -j；0=不改，由 cargo 按核数决定）",
			Default:     0, Minimum: 0, Maximum: 256,
			Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamBinName, Type: "string",
			Description: "bin 目标名（cargo build --bin <name>；空=按 Cargo.toml 推导）",
			Default:     "", Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true,
		},
		{
			Name: ParamWorkers, Type: "integer",
			Description: "工作负载并发度（传给被测程序）",
			Default:     4, Minimum: 1, Maximum: 256,
			Scope: "runtime", Mutability: "dynamic", Risk: "low",
		},
		{
			Name: ParamSize, Type: "integer",
			Description: "工作负载规模（传给被测程序）",
			Default:     1000000, Minimum: 1000, Maximum: 100000000,
			Scope: "runtime", Mutability: "dynamic", Risk: "low",
		},
		{
			Name: ParamIterations, Type: "integer",
			Description: "工作负载迭代轮数（传给被测程序）",
			Default:     5, Minimum: 1, Maximum: 1000,
			Scope: "runtime", Mutability: "dynamic", Risk: "low",
		},
	}
}

// loadDimensions 返回 Rust 的负载维度声明（Benchmark 运行路径上真正读取的配置键）。
func loadDimensions() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: ParamWorkers, Label: "并发度", Unit: "线程", Values: []string{"1", "4", "8", "16"}, Default: "4", Full: true, Description: "工作负载并发度（以 --workers=N 传给被测程序，同时注入 RUST_DEMO_WORKERS；合法区间 1-256，默认 4）"},
		{Name: ParamRayonThreads, Label: "并行池线程", Unit: "线程", Values: []string{"1", "4", "8", "16"}, Default: "4", Full: true, Description: "rayon 线程池大小（注入 RAYON_NUM_THREADS，决定数据并行度；合法区间 0-1024，默认 0=按核数）"},
		{Name: ParamTokioWorkerThreads, Label: "异步 worker", Unit: "线程", Values: []string{"1", "4", "8"}, Default: "", Full: false, Description: "tokio worker 线程数（注入 TOKIO_WORKER_THREADS；留空=由 tokio 按核数决定；合法区间 0-1024）"},
		{Name: ParamMallocArenaMax, Label: "malloc arena 上限", Unit: "个", Values: []string{"2", "8", "16"}, Default: "", Full: false, Description: "glibc malloc arena 上限（注入 MALLOC_ARENA_MAX；留空=系统默认；多线程小对象场景影响碎片与锁竞争）"},
		{Name: ParamSize, Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "工作负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
		{Name: ParamIterations, Label: "迭代轮数", Unit: "轮", Values: []string{"1", "5", "10"}, Default: "5", Description: "工作负载迭代轮数（以 --iterations=N 传给被测程序；合法区间 1-1000，默认 5）"},
	}
}

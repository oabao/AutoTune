package jsadapter

import "rsi-platform/internal/adapter"

// 本文件声明 JavaScript/TypeScript 适配器的能力清单（D03 §2.2 Capability Manifest）。
//
// 参数维度是本适配器的核心价值：统一参数模型（D03 §4.3）要求区分
// 「用户可配置参数 / 环境变量 / JVM 参数 / 编译参数 / 运行时动态参数」，
// 下面用 Scope 字段表达这一点：
//   - runtime：V8 引擎参数（通过命令行 --flag 与 NODE_OPTIONS 注入）
//   - env：Node/libuv 进程级环境变量（WORKERS / UV_THREADPOOL_SIZE）
//   - build：TypeScript/打包器编译参数

// 参数名常量，避免调用方与 Adapter 内部实现出现拼写漂移。
const (
	paramMaxOldSpaceSize       = "max_old_space_size"
	paramMaxSemiSpaceSize      = "max_semi_space_size"
	paramGCInterval            = "gc_interval"
	paramOptimizeForSize       = "optimize_for_size"
	paramJitless               = "jitless"
	paramExposeGC              = "expose_gc"
	paramWorkers               = "workers"
	paramUVThreadpoolSize      = "uv_threadpool_size"
	paramEntry                 = "entry"
	paramSource                = "source"
	paramRunArgs               = "run_args"
	paramBenchArgs             = "bench_args"
	paramModeFlag              = "mode_flag"
	paramSize                  = "size"
	paramRounds                = "rounds"
	paramProgramTimeoutSeconds = "program_timeout_seconds"
	paramTSTarget              = "ts_target"
	paramMinify                = "minify"
	paramBundle                = "bundle"
	paramPackageManager        = "package_manager"
	paramInstallDependencies   = "install_dependencies"
)

// defaultManifest 返回适配器的能力声明。
func defaultManifest() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "js-adapter",
		Name:            "JavaScript/TypeScript Language Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeLanguage,
		Language:        "javascript",
		CapabilityLevel: adapter.CapabilitySourceOptimization, // L3：源码分析/补丁/构建 + Profile
		Capabilities: []string{
			adapter.CapProgramDiscovery,
			adapter.CapParameterDiscovery,
			adapter.CapRuntimeTuning,
			adapter.CapProfiling,
			adapter.CapBenchmark,
			adapter.CapCorrectnessValidation,
			adapter.CapSourceAnalysis,
			adapter.CapSourcePatch,
			adapter.CapBuild,
		},
		SupportedProgramTypes: []string{"cli", "service", "library"},
		SupportedLanguages:    []string{"javascript", "typescript", "js", "ts"},
		SupportedOperations: []string{
			"discover", "validate_environment", "inspect", "discover_parameters",
			"apply_configuration", "start", "stop", "health_check",
			"collect_metrics", "benchmark", "validate_correctness",
			"parse_source", "analyze_source", "locate_hotspots", "apply_patch", "build", "run_tests",
		},
		Interfaces: []string{
			"describe", "discover", "validate_environment", "inspect",
			"discover_parameters", "apply_configuration", "start", "stop",
			"health_check", "collect_metrics", "benchmark", "validate_correctness",
		},
		ParameterSchemas: parameterSchemas(),
		// 负载维度声明（领域无关的参数化容器）：只声明本 Adapter 的 Benchmark
		// 运行路径上真正读取的配置键，取值均落在 ParameterSchemas 声明的合法区间内。
		LoadDimensions: []adapter.LoadDimension{
			{Name: "workers", Label: "并发度", Unit: "worker", Values: []string{"1", "4", "8", "16"}, Default: "4", Full: true, Description: "worker 数（注入 WORKERS / WEB_CONCURRENCY 环境变量；合法区间 1-128，默认 4）"},
			{Name: "size", Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "工作负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
			{Name: "uv_threadpool_size", Label: "IO 线程池", Unit: "线程", Values: []string{"1", "4", "8", "16"}, Default: "4", Description: "libuv 线程池大小（注入 UV_THREADPOOL_SIZE，影响 fs/dns/crypto 等 IO 密集路径；合法区间 1-1024，默认 4）"},
			{Name: "rounds", Label: "负载轮数", Unit: "轮", Values: []string{"1", "5", "10"}, Default: "5", Description: "负载轮数（以 --rounds=N 传给被测程序；合法区间 1-1000，默认 5）"},
		},
		// 指标声明（含「多大变化才算实际有意义」的指标级门槛，DEC-014）。
		//
		// 取值依据是**实测轮间噪声带**（n=10，`node index.js --size=1000000`；
		// 只跑程序本体，不含容器与发压客户端）：
		//
		//	throughput   相对标准差 14.2%
		//	latency_ms   相对标准差 16.8%
		//	cpu_seconds  相对标准差  9.6%
		//	memory_bytes 相对标准差 10.0%
		//	wall_ms      相对标准差  5.1%（进程整体墙钟，含 node 启动）
		//
		// 取值规则：**取噪声带上方的第一个 5% 整数点**（ceil(rel_sd / 5%) × 5%）。
		// 理由同 goadapter：门槛低于噪声带就没有约束力，会把噪声盖成「有实际意义」。
		//
		// wall_ms 的门槛比 latency_ms 低，是有意的：它是 Adapter 侧实测的**进程墙钟**
		// （整段运行，包含启动与全部轮次），平均值大且抖动被平均掉；而 latency_ms 是
		// 程序自报的单次延迟，节点上几十毫秒的抖动会直接放大相对变化。
		// 两个指标不是一个量级 —— 这正是「门槛必须按指标声明」的直接证据。
		//
		// 已知限制：这些数是**下界**（「能不能分辨」而非「值不值得在意」），
		// 且未含容器/压测客户端抖动，业务可感知量级更高时应上调。
		MetricSchemas: []adapter.MetricSchema{
			{Name: "throughput", Type: "gauge", Unit: "ops_per_sec", Description: "吞吐量", LowerIsBetter: false, PracticalEffectThreshold: 0.15},
			{Name: "latency_ms", Type: "gauge", Unit: "ms", Description: "单次延迟", LowerIsBetter: true, PracticalEffectThreshold: 0.20},
			{Name: "cpu_seconds", Type: "gauge", Unit: "s", Description: "CPU 时间", LowerIsBetter: true, PracticalEffectThreshold: 0.10},
			{Name: "memory_bytes", Type: "gauge", Unit: "bytes", Description: "峰值内存（RSS）", LowerIsBetter: true, PracticalEffectThreshold: 0.10},
			{Name: "wall_ms", Type: "gauge", Unit: "ms", Description: "Adapter 侧实测运行墙钟耗时", LowerIsBetter: true, PracticalEffectThreshold: 0.10},
		},
		RuntimeRequirements: adapter.RuntimeRequirements{
			SupportedOS:            []string{"linux", "darwin"},
			SupportedArchitectures: []string{"amd64", "arm64"},
			Tools:                  []string{"node", "npm"},
			MemoryMB:               512,
			CPUCores:               1,
		},
	}
}

// parameterSchemas 返回 JS/TS 特有的参数维度（D03 §4.3 统一参数模型）。
//
// 分三类：
//  1. V8 引擎参数（runtime）：堆上限、新生代大小、GC 间隔、省内存模式、禁用 JIT；
//     Node 单线程，堆上限与新生代直接决定 GC 频率与停顿时长，是最关键的性能旋钮。
//  2. 并发模型（env）：Node 主线程单线程，性能靠 cluster / worker_threads 扩展；
//     UV_THREADPOOL_SIZE 控制 libuv 线程池，影响 fs/crypto/dns 等 IO 密集路径。
//  3. 构建参数（build）：TypeScript 编译目标、bundle/minify、包管理器。
func parameterSchemas() []adapter.ParameterSchema {
	return []adapter.ParameterSchema{
		// ---- 1. V8 引擎参数 ----
		{Name: paramMaxOldSpaceSize, Type: "integer", Description: "V8 老生代堆上限（--max-old-space-size，MB）：决定 GC 触发频率与大对象分配能力",
			Default: 2048, Minimum: 64, Maximum: 16384, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramMaxSemiSpaceSize, Type: "integer", Description: "V8 新生代大小（--max-semi-space-size，MB）：越大 GC 次数越少但内存占用与停顿时长上升",
			Default: 16, Minimum: 1, Maximum: 512, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramGCInterval, Type: "integer", Description: "强制 GC 间隔（--gc-interval，分配次数；0 表示交给 V8 自适应）",
			Default: 0, Minimum: 0, Maximum: 10000000, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true},
		{Name: paramOptimizeForSize, Type: "boolean", Description: "V8 优先减小堆占用（--optimize-for-size），以吞吐换内存",
			Default: false, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramJitless, Type: "boolean", Description: "禁用 JIT（--jitless），低内存/安全场景可选，通常显著降低吞吐",
			Default: false, Scope: "runtime", Mutability: "static", Risk: "high", RestartRequired: true},
		{Name: paramExposeGC, Type: "boolean", Description: "暴露 global.gc（--expose-gc），便于程序内部主动触发 GC",
			Default: false, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},

		// ---- 2. 并发模型 ----
		{Name: paramWorkers, Type: "integer", Description: "cluster / worker_threads worker 数（注入 WORKERS 与 WEB_CONCURRENCY 环境变量）",
			Default: 4, Minimum: 1, Maximum: 128, Scope: "env", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		{Name: paramUVThreadpoolSize, Type: "integer", Description: "libuv 线程池大小（UV_THREADPOOL_SIZE），影响 fs/crypto/dns 等 IO 密集路径",
			Default: 4, Minimum: 1, Maximum: 1024, Scope: "env", Mutability: "dynamic", Risk: "low", RestartRequired: true},

		// ---- 3. 运行控制 ----
		{Name: paramEntry, Type: "string", Description: "入口文件（相对工作目录或绝对路径）；留空则按 package.json main / 约定目录自动探测",
			Default: "", Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramSource, Type: "string", Description: "源码分析目标文件（留空则使用入口文件对应的源码）",
			Default: "", Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: false},
		{Name: paramRunArgs, Type: "string", Description: "追加到命令行的自由参数（空格分隔），如 \"--port 8080 --log-level=warn\"",
			Default: "", Scope: "runtime", Mutability: "dynamic", Risk: "medium", RestartRequired: true},
		{Name: paramBenchArgs, Type: "string", Description: "仅在 Benchmark 时追加的自由参数（空格分隔）",
			Default: "", Scope: "runtime", Mutability: "dynamic", Risk: "medium", RestartRequired: true},
		{Name: paramModeFlag, Type: "string", Description: "程序若支持 --mode=once/bench 协议，在此声明 flag 名（如 \"--mode\"）；留空则不传",
			Default: "", Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		{Name: paramSize, Type: "integer", Description: "负载规模（配置后以 --size=N 传入目标程序）",
			Default: 1000000, Minimum: 1000, Maximum: 100000000, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		{Name: paramRounds, Type: "integer", Description: "负载轮数（配置后以 --rounds=N 传入目标程序）",
			Default: 5, Minimum: 1, Maximum: 1000, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		{Name: paramProgramTimeoutSeconds, Type: "integer", Description: "目标程序单次运行超时（秒）",
			Default: defaultProgramTimeoutSeconds, Minimum: 1, Maximum: 3600, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},

		// ---- 4. 构建参数（TypeScript / 打包器） ----
		{Name: paramTSTarget, Type: "enum", Description: "TypeScript/esbuild 编译目标（ES5~ESNext），留空使用 tsconfig.json",
			Default: "", Enum: []string{"", "ES5", "ES2015", "ES2017", "ES2020", "ES2022", "ESNext"}, Scope: "build", Mutability: "static", Risk: "medium", RestartRequired: true},
		{Name: paramMinify, Type: "boolean", Description: "打包时压缩（esbuild --minify），需先启用 bundle",
			Default: false, Scope: "build", Mutability: "static", Risk: "medium", RestartRequired: true},
		{Name: paramBundle, Type: "boolean", Description: "无构建脚本时用本地 esbuild 打包入口（node_modules/.bin/esbuild）",
			Default: false, Scope: "build", Mutability: "static", Risk: "medium", RestartRequired: true},
		{Name: paramPackageManager, Type: "enum", Description: "包管理器（默认按锁文件自动识别 npm/pnpm/yarn）",
			Default: "npm", Enum: []string{"npm", "pnpm", "yarn"}, Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramInstallDependencies, Type: "boolean", Description: "node_modules 缺失时是否自动安装依赖（npm ci / install）",
			Default: true, Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true},
	}
}

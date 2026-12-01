package phpadapter

import "rsi-platform/internal/adapter"

// 本文件声明 PHP 适配器的能力清单（D03 §2.2 Capability Manifest）。
//
// 参数维度是本适配器的核心价值，按统一参数模型（D03 §4.3）的 Scope 分为四类：
//   - runtime：PHP 引擎/OPcache/内存参数，运行时通过 `-d key=value` 注入。
//     这里刻意**不改写任何全局 php.ini**：`-d` 只影响本次进程，最安全且幂等。
//   - runtime（FPM）：php-fpm pool 并发参数（pm / pm.max_children…），
//     只在 serve_mode=fpm 时生成临时 pool 配置，不触碰系统 pool 配置。
//   - env：CLI 内置服务器的 worker 数（PHP_CLI_SERVER_WORKERS），PHP 唯一
//     「官方支持的多进程内置服务器」开关。
//   - build：composer 依赖安装与自动加载优化（影响构建时长与运行时类加载）。

// PHP 特有的参数名常量。使用下划线命名而非 ini 原始键名（opcache.enable），
// 是为了让参数名能安全出现在 JSON / 前端表单 / 配置键中；
// 与 ini 键名的映射集中在 ini.go 的 iniSettingsOf 中（唯一映射点）。
const (
	// OPcache（PHP 性能影响最大的旋钮，生产必开）。
	paramOpcacheEnable              = "opcache_enable"
	paramOpcacheEnableCLI           = "opcache_enable_cli"
	paramOpcacheMemoryConsumption   = "opcache_memory_consumption"
	paramOpcacheMaxAcceleratedFiles = "opcache_max_accelerated_files"
	paramOpcacheValidateTimestamps  = "opcache_validate_timestamps"
	paramOpcacheRevalidateFreq      = "opcache_revalidate_freq"
	paramOpcacheJIT                 = "opcache_jit"
	paramOpcacheJITBufferSizeMB     = "opcache_jit_buffer_size"

	// 内存与执行。
	paramMemoryLimitMB       = "memory_limit"
	paramMaxExecutionTime    = "max_execution_time"
	paramRealpathCacheSizeKB = "realpath_cache_size"
	paramRealpathCacheTTL    = "realpath_cache_ttl"

	// php-fpm 并发（只在 serve_mode=fpm 时生效）。
	paramPM               = "pm"
	paramPMMaxChildren    = "pm_max_children"
	paramPMStartServers   = "pm_start_servers"
	paramPMMinSpareServer = "pm_min_spare_servers"
	paramPMMaxSpareServer = "pm_max_spare_servers"

	// 运行形态。
	paramEntry            = "entry"
	paramDocroot          = "docroot"
	paramRouter           = "router"
	paramServeMode        = "serve_mode"
	paramListenPort       = "listen_port"
	paramPHPIni           = "php_ini"
	paramCLIServerWorkers = "cli_server_workers"

	// 负载与协议。
	paramRunArgs               = "run_args"
	paramBenchArgs             = "bench_args"
	paramModeFlag              = "mode_flag"
	paramSize                  = "size"
	paramRounds                = "rounds"
	paramProgramTimeoutSeconds = "program_timeout_seconds"

	// 源码分析。
	paramSource = "source"

	// 构建（composer）。
	paramInstallDependencies = "install_dependencies"
	paramComposerNoDev       = "composer_no_dev"
	paramOptimizeAutoloader  = "optimize_autoloader"
	paramDumpAutoload        = "dump_autoload"
)

// serve_mode 的候选值：一次性 CLI 执行 / 内置 HTTP 服务器 / php-fpm。
const (
	serveModeCLI     = "cli"
	serveModeBuiltin = "builtin"
	serveModeFPM     = "fpm"
)

// 默认值常量（集中定义，避免 schema 与实现漂移）。
const (
	// defaultJITBufferMB 是开启 JIT 但未显式设置缓冲区时的默认值。
	// 注意：opcache.jit 非 off 而 jit_buffer_size=0 时 JIT 实际不生效，
	// 因此这里必须给出非零默认值。
	defaultJITBufferMB = 64

	// defaultListenPort 是内置服务器/php-fpm 的默认监听端口。
	defaultListenPort = 8080

	// defaultCLIServerWorkers 是 PHP_CLI_SERVER_WORKERS 的默认值（未配置时不注入）。
	defaultCLIServerWorkers = 4

	// opcacheJITOff 是 opcache.jit 的关闭值。
	opcacheJITOff = "off"
)

// defaultManifest 返回适配器的能力声明。
func defaultManifest() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "php-adapter",
		Name:            "PHP Language Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeLanguage,
		Language:        "php",
		CapabilityLevel: adapter.CapabilitySourceOptimization, // L3：源码分析/补丁/构建 + Profiling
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
			adapter.CapDependencyTuning,
		},
		SupportedProgramTypes: []string{"cli", "service", "library"},
		SupportedLanguages:    []string{"php"},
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
			{Name: "size", Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
			{Name: "rounds", Label: "负载轮数", Unit: "轮", Values: []string{"1", "5", "10"}, Default: "5", Description: "负载轮数（以 --rounds=N 传给被测程序；合法区间 1-1000，默认 5）"},
			{Name: "cli_server_workers", Label: "服务器 worker", Unit: "进程", Values: []string{"1", "4", "8"}, Default: "4", Description: "内置服务器 worker 进程数（注入 PHP_CLI_SERVER_WORKERS，仅 serve_mode=builtin 生效；合法区间 1-128，默认 4）"},
		},
		MetricSchemas: []adapter.MetricSchema{
			{Name: "throughput", Type: "gauge", Unit: "ops_per_sec", Description: "吞吐量", LowerIsBetter: false},
			{Name: "latency_ms", Type: "gauge", Unit: "ms", Description: "单次延迟", LowerIsBetter: true},
			{Name: "cpu_seconds", Type: "gauge", Unit: "s", Description: "CPU 时间", LowerIsBetter: true},
			{Name: "memory_bytes", Type: "gauge", Unit: "bytes", Description: "峰值内存（memory_get_peak_usage）", LowerIsBetter: true},
			{Name: "wall_ms", Type: "gauge", Unit: "ms", Description: "Adapter 侧实测运行墙钟耗时", LowerIsBetter: true},
			{Name: "opcache_hit_rate", Type: "gauge", Unit: "percent", Description: "OPcache 命中率（程序通过 opcache_get_status 上报）", LowerIsBetter: false},
		},
		RuntimeRequirements: adapter.RuntimeRequirements{
			SupportedOS:            []string{"linux", "darwin"},
			SupportedArchitectures: []string{"amd64", "arm64"},
			Tools:                  []string{"php", "composer"},
			MemoryMB:               512,
			CPUCores:               1,
			DiskMB:                 512,
		},
	}
}

// parameterSchemas 返回 PHP 特有的参数维度（D03 §4.3 统一参数模型）。
func parameterSchemas() []adapter.ParameterSchema {
	return []adapter.ParameterSchema{
		// ---- 1. OPcache（对 PHP 性能影响最大）----
		{Name: paramOpcacheEnable, Type: "boolean",
			Description: "启用 OPcache（opcache.enable）：编译后的字节码常驻共享内存，省掉每次请求的编译开销，生产必开",
			Default:     true, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramOpcacheEnableCLI, Type: "boolean",
			Description: "CLI SAPI 下启用 OPcache（opcache.enable_cli）：CLI/cli-server 默认关闭 OPcache，调优 CLI 程序必须开启；未显式设置时跟随 opcache_enable",
			Default:     true, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramOpcacheMemoryConsumption, Type: "integer",
			Description: "OPcache 共享内存大小（opcache.memory_consumption，MB）：过小会频繁淘汰脚本，过大浪费常驻内存",
			Default:     128, Minimum: 8, Maximum: 4096, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true},
		{Name: paramOpcacheMaxAcceleratedFiles, Type: "integer",
			Description: "可缓存文件数上限（opcache.max_accelerated_files）：应大于项目 PHP 文件总数，否则缓存被反复冲刷",
			Default:     10000, Minimum: 200, Maximum: 1000000, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramOpcacheValidateTimestamps, Type: "boolean",
			Description: "是否检查脚本时间戳（opcache.validate_timestamps）：生产建议关闭（0）以获得最高性能，代价是改代码后需重载进程",
			Default:     false, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true},
		{Name: paramOpcacheRevalidateFreq, Type: "integer",
			Description: "时间戳检查间隔（opcache.revalidate_freq，秒）：仅当 validate_timestamps 开启时有意义，0 表示每个请求都检查",
			Default:     2, Minimum: 0, Maximum: 3600, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramOpcacheJIT, Type: "enum",
			Description: "OPcache JIT 模式（opcache.jit，PHP 8+）：tracing 对计算密集型最优，function 编译粒度更粗，off 关闭",
			Default:     opcacheJITOff, Enum: []string{opcacheJITOff, "tracing", "function"}, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true},
		{Name: paramOpcacheJITBufferSizeMB, Type: "integer",
			Description: "JIT 缓冲区大小（opcache.jit_buffer_size，MB）：开启 JIT 时自动注入默认 64M，0 表示禁用缓冲区（等价关闭 JIT）",
			Default:     defaultJITBufferMB, Minimum: 0, Maximum: 4096, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true},

		// ---- 2. 内存与执行 ----
		{Name: paramMemoryLimitMB, Type: "integer",
			Description: "单进程内存上限（memory_limit，MB；-1 表示不限制）：太低会 fatal OOM，太高会掩盖内存泄漏",
			Default:     256, Minimum: -1, Maximum: 65536, Scope: "runtime", Mutability: "static", Risk: "high", RestartRequired: true},
		{Name: paramMaxExecutionTime, Type: "integer",
			Description: "最大执行时间（max_execution_time，秒；0 表示不限制，CLI 默认无限制）",
			Default:     30, Minimum: 0, Maximum: 86400, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true},
		{Name: paramRealpathCacheSizeKB, Type: "integer",
			Description: "真实路径缓存大小（realpath_cache_size，KB）：缓存 stat 结果，减少文件系统调用",
			Default:     4096, Minimum: 16, Maximum: 1048576, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramRealpathCacheTTL, Type: "integer",
			Description: "真实路径缓存存活时间（realpath_cache_ttl，秒）：缓存越久 stat 越少，但部署后路径变更感知会延迟",
			Default:     120, Minimum: 0, Maximum: 86400, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},

		// ---- 3. php-fpm 并发（serve_mode=fpm 时生效）----
		{Name: paramPM, Type: "enum",
			Description: "php-fpm 进程管理方式（pm）：static 固定进程（延迟最低、内存占用最高）、dynamic 动态伸缩、ondemand 按需创建",
			Default:     "dynamic", Enum: []string{"static", "dynamic", "ondemand"}, Scope: "runtime", Mutability: "static", Risk: "medium", RestartRequired: true},
		{Name: paramPMMaxChildren, Type: "integer",
			Description: "php-fpm 最大子进程数（pm.max_children）：并发上限，最关键；经验值 = 可用内存 / 单进程内存",
			Default:     50, Minimum: 1, Maximum: 4096, Scope: "runtime", Mutability: "static", Risk: "high", RestartRequired: true},
		{Name: paramPMStartServers, Type: "integer",
			Description: "php-fpm 启动时空闲进程数（pm.start_servers）：仅 dynamic 模式生效",
			Default:     5, Minimum: 1, Maximum: 1024, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramPMMinSpareServer, Type: "integer",
			Description: "php-fpm 最小空闲进程数（pm.min_spare_servers）：空闲低于此值则扩容",
			Default:     5, Minimum: 1, Maximum: 1024, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramPMMaxSpareServer, Type: "integer",
			Description: "php-fpm 最大空闲进程数（pm.max_spare_servers）：空闲高于此值则回收；应小于 pm.max_children",
			Default:     35, Minimum: 1, Maximum: 1024, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},

		// ---- 4. 运行形态 ----
		{Name: paramEntry, Type: "string",
			Description: "入口脚本（相对工作目录或绝对路径）；留空则按 public/index.php、index.php、bin/console、artisan 等约定自动探测",
			Default:     "", Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramDocroot, Type: "string",
			Description: "内置服务器的文档根目录（php -S -t）：留空则使用入口脚本所在目录",
			Default:     "", Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramRouter, Type: "string",
			Description: "内置服务器的路由脚本（php -S 的最后一个位置参数）；Laravel/Symfony 通常指向 public/index.php",
			Default:     "", Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramServeMode, Type: "enum",
			Description: "常驻服务的启动形态：cli 一次性脚本、builtin 内置服务器（php -S）、fpm 用 php-fpm 加载临时 pool 配置",
			Default:     serveModeBuiltin, Enum: []string{serveModeCLI, serveModeBuiltin, serveModeFPM}, Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramListenPort, Type: "integer",
			Description: "内置服务器 / php-fpm 监听端口（绑定 127.0.0.1）",
			Default:     defaultListenPort, Minimum: 1, Maximum: 65535, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: true},
		{Name: paramPHPIni, Type: "string",
			Description: "额外的 php.ini 路径（通过 -c 只读引用）：留空则使用系统默认 ini，绝不改写系统配置",
			Default:     "", Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramCLIServerWorkers, Type: "integer",
			Description: "内置服务器 worker 进程数（PHP_CLI_SERVER_WORKERS）：PHP 唯一官方多进程内置服务器开关，仅 builtin 模式生效",
			Default:     defaultCLIServerWorkers, Minimum: 1, Maximum: 128, Scope: "env", Mutability: "dynamic", Risk: "low", RestartRequired: true},

		// ---- 5. 负载与协议 ----
		{Name: paramRunArgs, Type: "string",
			Description: "追加到命令行的自由参数（空格分隔），如 \"--log-level=warn\"",
			Default:     "", Scope: "runtime", Mutability: "dynamic", Risk: "medium", RestartRequired: true},
		{Name: paramBenchArgs, Type: "string",
			Description: "仅在 Benchmark 时追加的自由参数（空格分隔）",
			Default:     "", Scope: "runtime", Mutability: "dynamic", Risk: "medium", RestartRequired: true},
		{Name: paramModeFlag, Type: "string",
			Description: "程序若支持 --mode=once/bench 协议，在此声明 flag 名（如 \"--mode\"）；留空则不传",
			Default:     "", Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		{Name: paramSize, Type: "integer",
			Description: "负载规模（配置后以 --size=N 传入目标程序）",
			Default:     1000000, Minimum: 1000, Maximum: 100000000, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		{Name: paramRounds, Type: "integer",
			Description: "负载轮数（配置后以 --rounds=N 传入目标程序）",
			Default:     5, Minimum: 1, Maximum: 1000, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		{Name: paramProgramTimeoutSeconds, Type: "integer",
			Description: "目标程序单次运行超时（秒）",
			Default:     defaultProgramTimeoutSeconds, Minimum: 1, Maximum: 3600, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},

		// ---- 6. 源码分析 ----
		{Name: paramSource, Type: "string",
			Description: "源码分析目标文件（留空则使用入口脚本）",
			Default:     "", Scope: "runtime", Mutability: "static", Risk: "low", RestartRequired: false},

		// ---- 7. 构建（composer）----
		{Name: paramInstallDependencies, Type: "boolean",
			Description: "vendor/ 缺失时是否自动执行 composer install（计入构建超时）",
			Default:     true, Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramComposerNoDev, Type: "boolean",
			Description: "composer install 加 --no-dev（不装开发依赖，生产形态更快、依赖更少）",
			Default:     true, Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramOptimizeAutoloader, Type: "boolean",
			Description: "composer install/dump-autoload 加 --optimize-autoloader/-o：生成 classmap，减少运行时类文件查找",
			Default:     true, Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true},
		{Name: paramDumpAutoload, Type: "boolean",
			Description: "构建时是否执行 composer dump-autoload（vendor/ 已存在时也能刷新自动加载映射）",
			Default:     true, Scope: "build", Mutability: "static", Risk: "low", RestartRequired: true},
	}
}

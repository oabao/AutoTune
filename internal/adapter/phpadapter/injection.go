package phpadapter

// 本文件是 N45-j 在 PHP 上的注入自报。
//
// # 探测目标：四个「只读 ctx.Configuration」的构建器
//
//	iniSettingsOf(ctx)         → OPcache / 内存 / 执行 / realpath / php-fpm 池参数（-d 覆盖）
//	phpOptionArgs(ctx)         → -c 自定义 ini + 上面那些 -d
//	composerInstallCommand(ctx) → 依赖安装命令（composer 相关键）
//	staticCheckCommand(ctx)    → 静态检查命令
//	listenPort(ctx)            → serve 端口
//
// 它们都不需要 `*project` ⇒ 探测能给全部声明键定性。少数读点位于
// `ensureDependencies(ctx, proj, …)` 这类需要工程上下文的函数里，进例外清单并写理由。
//
// # 探针值的第一要求：与默认值不同
//
// 探测比较的是「有这个键 / 没有这个键」两次输出的差异。若探针值恰好等于该键的默认值，
// 输出不变 ⇒ 被判成「不注入」⇒ **少报**（rust 的 `configuration` 实测踩过这个坑）。

import (
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
)

// probeValues 是探测用的「一定会触发注入」的值（每键一个）。
//
// ★ 每条都必须**不同于该键的默认值**：布尔默认 true 的用 false（反之亦然），
// 数值默认 128 的用 256 —— 否则「有 / 无」输出相同，键会被误判成不注入。
var probeValues = map[string]interface{}{
	// OPcache
	paramOpcacheEnable:             false, // 默认 true
	paramOpcacheEnableCLI:          false, // 默认 true
	paramOpcacheMemoryConsumption:  256,   // 默认 128
	paramOpcacheMaxAcceleratedFiles: 20000, // 默认 10000
	paramOpcacheValidateTimestamps:  true,  // 默认 false
	paramOpcacheRevalidateFreq:      60,    // 默认 2
	paramOpcacheJIT:                 "tracing",
	paramOpcacheJITBufferSizeMB:     64,
	// 内存 / 执行
	paramMemoryLimitMB:    512,  // 默认 128
	paramMaxExecutionTime: 120,  // 默认 30
	paramRealpathCacheSizeKB: 8192,
	paramRealpathCacheTTL:   300,
	// php-fpm 池
	paramPM:               "static",
	paramPMMaxChildren:    32,
	paramPMStartServers:   8,
	paramPMMinSpareServer: 4,
	paramPMMaxSpareServer: 16,
	// serve
	paramEntry:            "index.php",
	paramDocroot:          "public",
	paramRouter:           "router.php",
	paramServeMode:        "fpm", // 默认/空都回退 builtin：探针必须选一个**映射不同**的值
	paramListenPort:       8099,
	paramPHPIni:           "/tmp/probe.ini",
	paramCLIServerWorkers: 4,
	// 运行参数
	paramRunArgs:              "--probe-run-arg=1",
	paramBenchArgs:            "--probe-bench-arg=1",
	paramModeFlag:             "--probe-mode-flag",
	paramSize:                 1000,
	paramRounds:               3,
	paramProgramTimeoutSeconds: 77,
	// 构建
	paramSource:             "src",
	paramInstallDependencies: false, // 默认 true：跳到 install 分支
	paramComposerNoDev:       false, // 默认 true
	paramOptimizeAutoloader:  false, // 默认 true（未配置时 optimizeAutoloaderOf 返回 true）
	paramDumpAutoload:        false, // 默认 true
}

// unprobeableKeys 是**已知例外**，不是「暂时没探测」。每条必须写理由（测试强制）。
// 若某键因重构变得可探测，应**移出**本清单，否则「为什么它例外」会随时间变成谎话。
var unprobeableKeys = []struct {
	key      string
	inReport bool
	reason   string
}{
	// ---- 需要工程上下文的键（探测拿不到 `*project`）----
	{
		key:      paramEntry,
		inReport: true,
		reason: "由 `entryOf(ctx, proj)` 解析：需要 `*project` 才能相对工程根定位入口脚本。" +
			"**可变得可探测的条件**：把 `entryOf` 改成收 `(cfg, root string)` 两个显式参数，探测传一个假 root 即可",
	},
	{
		key:      paramDocroot,
		inReport: true,
		reason: "由 `docrootOf(ctx, proj)` 解析：需要工程根的静态目录探测结果。" +
			"**可探测条件**：同上，把目录探测结果作为显式参数传入",
	},
	{
		key:      paramRouter,
		inReport: true,
		reason: "由 `routerOf(ctx, proj)` 解析：与 docroot 同源。" +
			"**可探测条件**：同上",
	},
	{
		key:      paramInstallDependencies,
		inReport: true,
		reason: "读点位于 `ensureDependencies(ctx, proj, timeout)`：需要工程锁文件判断装不装依赖。" +
			"**可探测条件**：把「有没有锁文件」抽成显式入参（`ensureDependencies(cfg, hasLock bool, …)`），探测就能覆盖",
	},
	{
		key:      paramDumpAutoload,
		inReport: true,
		reason: "读点位于 `dumpAutoload(ctx, proj, timeout)`：需要工程目录执行 composer dump-autoload。" +
			"**可探测条件**：把「要不要 dump」的判定从执行函数里提到纯函数（收 cfg + 工程标志）",
	},
	{
		key:      paramSource,
		inReport: true,
		reason: "源码目录配置：与 entry 同源，需工程上下文解析路径。" +
			"**可探测条件**：同 entry",
	},
	{
		key:      "command",
		inReport: false,
		reason: "平台注入的内部键（Reserved）：php 以 php/php-fpm 跑入口文件，不读它；" +
			"列出只为「刻意不列入」留痕",
	},
}

// probeInjectedKeys 对候选键逐个做「有 / 无」对比。
func probeInjectedKeys(candidates []string) []string {
	out := make([]string, 0, len(candidates))
	for _, key := range candidates {
		value, ok := probeValues[key]
		if !ok {
			continue
		}
		if joinedInjection(map[string]interface{}{key: value}) != joinedInjection(nil) {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// injectedKeys 返回「本适配器会消费的配置键」（N45-j）。
func (a *Adapter) injectedKeys() []string {
	keys := make([]string, 0, len(probeValues))
	for key := range probeValues {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return a.injectedKeysFrom(keys)
}

// injectedKeysFrom 是真实代码路径（`injectedKeys()` 是它的调用者），候选由调用方给。
//
// ★ 候选做成参数：`probeValues` 里的键全部真的会被注入，「直接返回全部候选」那种假实现
// 在 `injectedKeys()` 上行为不可区分 —— 测试必须能经本函数喂诱饵键（js/rust/csharp 同）。
func (a *Adapter) injectedKeysFrom(candidates []string) []string {
	out := probeInjectedKeys(candidates)
	for _, e := range unprobeableKeys {
		if e.inReport {
			out = append(out, e.key)
		}
	}
	sort.Strings(out)
	return out
}

// joinedInjection 把「只读配置」的构建器产出拼成可比较字符串（全部纯函数、无副作用）。
func joinedInjection(cfg map[string]interface{}) string {
	ctx := &adapter.Context{Configuration: cfg}
	var b strings.Builder
	for _, e := range iniSettingsOf(ctx) {
		b.WriteString(e.String() + "\x00")
	}
	b.WriteString("\x01")
	b.WriteString(strings.Join(phpOptionArgs(ctx), " "))
	b.WriteString("\x01")
	b.WriteString(composerInstallCommand(ctx))
	b.WriteString("\x01")
	b.WriteString(staticCheckCommand(ctx))
	b.WriteString("\x01")
	b.WriteString(strconv.Itoa(listenPort(ctx)))
	// 运行期：工作负载参数（bench_args / run_args / mode_flag / size / rounds）+ 超时预算
	b.WriteString("\x01")
	b.WriteString(strings.Join(runExtras(ctx, "bench"), "\x00"))
	b.WriteString("\x01")
	for _, kv := range runtimeEnv(ctx, "bench") {
		b.WriteString(kv[0] + "=" + kv[1] + "\x00")
	}
	b.WriteString("\x01")
	b.WriteString(strconv.Itoa(programTimeoutSeconds(ctx)))
	b.WriteString("\x01")
	b.WriteString(serveModeOf(ctx))
	b.WriteString("\x01")
	// php-fpm 池配置：pm / pm_max_children / pm_start_servers / pm_min_spare_servers /
	// pm_max_spare_servers 全在这里消费（`fpmPoolConfig(ctx, port)` 只读配置，不需工程上下文）
	b.WriteString(fpmPoolConfig(ctx, listenPort(ctx)))
	b.WriteString("\x01")
	// `cli_server_workers` 只在 serve + builtin 下注入 ⇒ 必须用 serve 模式调一次 runtimeEnv；
	// `optimize_autoloader` 由 optimizeAutoloaderOf 决定（默认 true）。
	for _, kv := range runtimeEnv(ctx, runModeServe) {
		b.WriteString(kv[0] + "=" + kv[1] + "\x00")
	}
	b.WriteString("\x01")
	b.WriteString(strconv.FormatBool(optimizeAutoloaderOf(ctx)))
	return b.String()
}

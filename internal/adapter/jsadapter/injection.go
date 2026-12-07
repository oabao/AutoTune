package jsadapter

// 本文件是 N45-j 在 JS/TS 上的注入自报。
//
// # 为什么不能像 goadapter 那样「共用一张映射表」
//
// js 的注入分成**两处**、而且**由值驱动条件化**：
//
//	CLI flag : v8SettingsOf → v8.flags()（--max-old-space-size=… 等）
//	           runExtras（--size=… / --rounds=… / mode_flag / run_args / bench_args）
//	env      : runtimeEnv（WORKERS / WEB_CONCURRENCY / UV_THREADPOOL_SIZE / NODE_OPTIONS）
//
// 「值不合法就不注入」的条件散落在这些函数里（`configInt` 失败、值为 0、布尔 false ⇒
// 对应 flag/env 不出现）。手写第二份清单去描述它们必然漂移，而漂移的两个方向都疼：
//
//	少报 ⇒ 好候选被判 PARAM_ACCEPTED_BUT_IGNORED 而**跳过**（比漏报疼）
//	多报 ⇒ 假确认（平台以为键被消费了，其实没有）
//
// ⇒ 用**哨兵探测**：对每个候选键，用探针值跑一次**真实构建器**，比较「有这个键」与
// 「没有这个键」的输出；不同 ⇒ 这个键确实会改变注入内容 ⇒ 计入自报。
// 条件逻辑自动跟随，因为走的就是真代码。
//
// # 探测与源码扫描的分工（两层不能互换）
//
//	哨兵探测（行为事实）：回答了「这个键在**这个值**下会不会真的被注入」
//	源码扫描（结构约束）：回答了「有没有哪个被读取的键根本没进探测表」
//
// 用源码扫描代替探测会**多报**（读了的键可能被条件吞掉）；
// 用探测代替源码扫描会**漏掉未来新增的键**（没进探测表就永远探测不到）。

import (
	"sort"
	"strings"

	"rsi-platform/internal/adapter"
)

// probeValues 是探测用的「一定会触发注入」的值（每个键一个）。
//
// 为什么每个键都要有值而不是用 schema 的 Default：Default 可能**不触发**注入
// （`jitless` 默认 false ⇒ flag 不出现；`gc_interval` 默认 0 ⇒ 可能被视为「未设置」）。
// 我们要判断的是「这个键**能不能**被消费」，不是「默认值下是否被消费」。
var probeValues = map[string]interface{}{
	// V8 引擎参数（整型 / 布尔）
	paramMaxOldSpaceSize:  987654321,
	paramMaxSemiSpaceSize: 123456,
	paramGCInterval:       7654321,
	paramOptimizeForSize:  true,
	paramJitless:          true,
	paramExposeGC:         true,
	// 并发模型
	paramWorkers:          4242,
	paramUVThreadpoolSize: 6789,
	// 负载 / 运行参数
	paramSize:     87654,
	paramRounds:   54321,
	paramModeFlag: "--probe-mode-flag",
	paramRunArgs:  "--probe-run-arg=1",
	paramBenchArgs: "--probe-bench-arg=1",
	// ---- N45-k：需要工程上下文的键（场景见 injection_ctx.go）----
	// 探针值的选取原则与上面相同：**一定要能触发**。例如 minify 的探针值必须是
	// true（false 与「不设该键」同效），entry 必须是**另一个**文件（同值等于没设）。
	paramEntry:    "src/probe_entry.js",
	paramSource:   "src/probe_source.ts",
	paramTSTarget: "ES2022",
	paramBundle:   true,
	paramMinify:   true,
}

// unprobeableKeys 是「会被消费、但探测拿不到现场」的键，必须显式列出并写理由。
//
// ★ 这份清单是**例外**，不是「补全」：每加一条都要回答「为什么探测覆盖不到」。
// 团队负责人明确要求：探测覆盖不到就如实列例外，不要硬凑成「探测万能」。
// ★ 本清单是**已知例外**，不是「暂时没探测」。
//
// 每条必须写理由（由 `TestUnprobeableKeysAreInReportOrExplicitlyNot` 强制）。若某个键
// 因为重构（例如把 `buildCommand` 去 `*project` 化）变得可探测，应当**把它移出本清单**，
// 而不是留在这里 —— 留在这里会让「为什么它例外」这句话随时间变成谎话。
//
// 判断一个键该不该在这里：探测能不能观察到「这个键改变了注入内容」？
// 能 ⇒ 进 probeValues；不能 ⇒ 进本清单并写清为什么。
var unprobeableKeys = []struct {
	key string
	// inReport 为 true 表示「会被消费，所以要进自报」，但因为探测拿不到现场，
	// 只能靠**显式声明**把它补进清单 —— 这条理由必须写清。
	//
	// 为 false 表示「列出只为留痕」：它不消费，因此不进自报（否则是多报）。
	inReport bool
	reason   string
}{
	{
		key:      paramProgramTimeoutSeconds,
		inReport: true,
		reason: "影响的是**超时预算**（`run.go` 用它算程序超时），不写进 args/env ⇒ " +
			"「比较注入内容」的探测看不见它。它确实会被消费，所以必须进自报；" +
			"这是探测方法本身的盲区（探测比的是「注入内容是否变化」）",
	},
	// ---- 构建/安装路径（探测方法覆盖不到的一整类）----
	//
	// 下面 5 个键由 `buildCommand` / `bundleCommand` / `ensureDependencies` 读取，
	// 决定的是**编译与依赖安装**怎么做。它们不出现在程序的 args/env 里，
	// 而且那几个构建器都需要 `*project`（工程上下文）—— 探测比不了。
	{
		key:      paramPackageManager,
		inReport: true,
		reason:   "依赖安装配置（`project.go` 用它决定 npm/pnpm/yarn）：不写进 args/env",
	},
	{
		key:      paramInstallDependencies,
		inReport: true,
		reason:   "依赖安装配置（决定是否跳过 install）：同上",
	},
	{
		key:      "command",
		inReport: false,
		reason: "平台注入的内部键（Reserved）：js 以 node/tsx 运行入口文件，**不读**这个键。" +
			"列出只为让「它被考虑过、且刻意不列入」有据可查",
	},
}

// injectedKeys 返回「本适配器在运行路径上会消费的配置键」（N45-j）。
//
// 结果按字典序排序：同一份配置必须产出同一份清单（否则报告里的自报无法比对）。
func (a *Adapter) injectedKeys() []string {
	keys := make([]string, 0, len(probeValues))
	for key := range probeValues {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return a.injectedKeysFrom(keys)
}

// injectedKeysFrom 是**真实代码路径**（`injectedKeys()` 就调它），候选键由调用方给。
//
// ★ 为什么把候选集合做成参数：`injectedKeys()` 的候选只来自 `probeValues`，
// 而那张表里的键**全部真的会被注入** ⇒ 「直接返回全部候选」这种假实现在它身上
// **行为不可区分**（实测：把 `probeInjectedKeys` 换成 `return keys`，用例全绿）。
//
// 让测试能喂一个「绝不会被注入」的诱饵键进**同一个函数**，那条假实现才会红。
// 诱饵只在测试里造，生产代码里没有假键。
func (a *Adapter) injectedKeysFrom(candidates []string) []string {
	out := probeInjectedKeys(candidates)
	// 探测覆盖不到、但确实会被消费的键：显式补进自报（理由见 unprobeableKeys）。
	for _, e := range unprobeableKeys {
		if e.inReport {
			out = append(out, e.key)
		}
	}
	sort.Strings(out)
	return out
}

// probeInjectedKeys 对给定的键逐个做「有 / 无对比」探测，返回**确实会改变注入内容**的键。
//
// 两类探测，走同一个入口（这样测试喂的诱饵键对两类都生效）：
//
//	注入内容（args/env）      : injectionDiffers —— 比较三个构建器的产出
//	需要工程上下文的注入       : ctxProbes      —— 比较「配置 → 路径/命令」这一段的产出
//
// 第二类是 N45-k 新增：在此之前 entry/source/ts_target/bundle/minify 只能靠
// `unprobeableKeys` 人手补进自报，而人写清单会漂移。
//
// 导出给测试用：测试需要喂一个「绝不会被注入」的键进来，验证探测**能区分**——
// 否则「直接把 schema 全部键返回」的假实现也能通过。
func probeInjectedKeys(keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		value, ok := probeValues[key]
		if !ok {
			continue
		}
		if injectionDiffers(contextWith(probeContext(), key, value)) {
			out = append(out, key)
			continue
		}
		// 注入内容没变：交给「需要工程上下文」的场景再判一次。
		// 两类都判不出来 ⇒ 这个键确实没被消费（或探针构造错误，
		// 由 TestProbeValuesActuallyTriggerInjection 兜住）。
		if probe, ok := ctxProbes[key]; ok && probe(key, value) {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// injectionDiffers 比较「带这个键」与「不带这个键」两次构建器的输出。
//
// 为什么用「对比」而不是「在输出里找哨兵字符串」：
// 布尔型键注入的是**裸 flag**（`--jitless`），值不出现在输出里 —— 找字符串会漏掉它们。
func injectionDiffers(withKey *adapter.Context) bool {
	base := joinedInjection(probeContext())
	probe := joinedInjection(withKey)
	return probe != base
}

// joinedInjection 把三个构建器的产出拼成一个可比较的字符串。
//
// 三个构建器都是纯函数（只读 ctx），无副作用 —— 所以可以安全地在自报路径上调用。
func joinedInjection(ctx *adapter.Context) string {
	v8 := v8SettingsOf(ctx)
	var b strings.Builder
	b.WriteString(strings.Join(v8.flags(), "\x00"))
	b.WriteString("\x01")
	// nodeOptions 是 env 形态的 NODE_OPTIONS（白名单内的 flag）
	b.WriteString(strings.Join(v8.nodeOptionsFlags(), "\x00"))
	b.WriteString("\x01")
	b.WriteString(strings.Join(runExtras(ctx, runModeBench), "\x00"))
	b.WriteString("\x01")
	for _, kv := range runtimeEnv(ctx, v8) {
		b.WriteString(kv[0] + "=" + kv[1] + "\x00")
	}
	return b.String()
}

// probeContext 是探测用的空白现场（只带一个临时 WorkDir，不带任何配置键）。
func probeContext() *adapter.Context {
	return &adapter.Context{Configuration: map[string]interface{}{}}
}

// contextWith 返回「只多这一个键」的现场副本。
//
// ★ 每个键**单独**探测，不能把多个键一起塞进去：NODE_OPTIONS 是**拼接**的，
// 一个键的值可能让另一个键看起来被注入（团队负责人点名的 js 特有风险）。
func contextWith(base *adapter.Context, key string, value interface{}) *adapter.Context {
	cfg := make(map[string]interface{}, len(base.Configuration)+1)
	for k, v := range base.Configuration {
		cfg[k] = v
	}
	cfg[key] = value
	return &adapter.Context{Configuration: cfg}
}

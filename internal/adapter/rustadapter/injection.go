package rustadapter

// 本文件是 N45-j 在 Rust 上的注入自报。
//
// # 为什么这里能用哨兵探测而不用例外清单（与 js 的差别）
//
// Rust 的注入面全部落在**收 `cfg map[string]interface{}` 的纯构建器**上，不依赖
// `*adapter.Context`、也不依赖工程上下文：
//
//	参数 ──┬─→ cargoProfile(cfg)        → Cargo.toml [profile.release]
//	       ├─→ rustFlags(cfg)           → RUSTFLAGS（编译期代码生成）
//	       ├─→ cargoBuildArgs(cfg, nil) → cargo build -j N
//	       ├─→ runtimeEnvironment(cfg)  → 运行时环境变量
//	       └─→ workloadArgs(cfg, mode)  → 被测程序的命令行参数
//
// ⇒ 对每个键做「有 / 无」对比（跑同一批构建器两次），输出不同即「会被消费」。
// 条件逻辑（值为 0 / 空 / 非法就不注入）自动跟随，因为走的就是真代码。
//
// # 用「输出对比」而不是「在输出里找哨兵」
//
// 布尔键（`incremental` / `strip`）注入的是 profile 里的键值对或裸 flag，
// 哨兵字符串不一定出现；比较两次输出则对所有类型都成立。
//
// # 例外只有一类：需要工程清单才能判断的键
//
// `bin_name` 由 `buildBinTarget` 决定 `cargo build --bin`，而它要先有 `*CargoManifest`
// （判断是不是纯 lib crate）。探测拿不到清单 ⇒ 进 unprobeableKeys 并写理由。

import (
	"sort"
	"strings"
)

// probeValues 是探测用的「一定会触发注入」的值（每键一个）。
//
// 不用 Schema 的 Default：Default 可能**不触发**注入（`tokio_worker_threads` 默认空、
// `malloc_arena_max` 默认空、`strip` 默认 false）。要判断的是「这个键**能不能**被消费」。
var probeValues = map[string]interface{}{
	// Cargo profile（编译期）
	ParamOptLevel:     "3",
	ParamLTO:          "thin",
	ParamCodegenUnits: 4,
	ParamPanic:        "abort",
	ParamStrip:        "symbols",
	ParamIncremental:  true,
	// RUSTFLAGS
	ParamTargetCPU:      "native",
	ParamTargetFeatures: "+avx2",
	// 构建
	ParamJobs: 4,
	// 运行时环境
	ParamRayonThreads:       4,
	ParamTokioWorkerThreads: 4,
	ParamMallocArenaMax:     2,
	// 负载（同时进 env 与 args）
	ParamWorkers:    4,
	ParamSize:       1000,
	ParamIterations: 5,
}

// unprobeableKeys 是**已知例外**，不是「暂时没探测」。每条必须写理由（测试强制）。
// 若某键因重构（例如让 `buildBinTarget` 收 `cfg` + 显式清单参数）变得可探测，应**移出**本清单。
var unprobeableKeys = []struct {
	key string
	// inReport 为 true：会被消费 ⇒ 必须进自报（探测覆盖不到只能显式声明）。
	inReport bool
	reason   string
}{
	{
		key:      ParamBinName,
		inReport: true,
		reason: "由 `buildBinTarget` 决定 `cargo build --bin`，而它需要 `*CargoManifest` 判断" +
			"「是不是纯 lib crate / 有没有 src/main.rs」—— 探测没有工程清单，且伪造清单会让" +
			"「能不能注入」变成猜。它确实会被消费，所以显式补进自报",
	},
	{
		key:      cfgKeyCommand,
		inReport: false,
		reason: "平台注入的内部键（Reserved）：显式指定可执行入口、覆盖构建推导出的二进制路径。" +
			"它由执行层读取（不在上述构建器里），列出只为「刻意不列入」留痕",
	},
}

// probeInjectedKeys 对给定候选键逐个做「有 / 无」对比，返回确实改变注入内容的键。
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
//
// 候选集合来自 probeValues（排序后保证输出稳定），例外键由 injectedKeysFrom 补入。
func (a *Adapter) injectedKeys() []string {
	keys := make([]string, 0, len(probeValues))
	for key := range probeValues {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return a.injectedKeysFrom(keys)
}

// injectedKeysFrom 是**真实代码路径**（`injectedKeys()` 就是它的调用者），候选由调用方给。
//
// ★ 为什么候选是参数：`injectedKeys()` 的候选只来自 `probeValues`，而那张表里的键
// 全部真的会被注入 ⇒ 「直接返回全部候选」那种假实现在它身上**行为不可区分**。
// 测试经本函数喂一个诱饵键，假实现才会红（js 那边实测过这个坑）。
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

// joinedInjection 把五个构建器的产出拼成一个可比较的字符串。
//
// 全部是纯函数（只读入参），无副作用 —— 所以可以安全地在自报路径上调用。
//
// `cargoBuildArgs(cfg, nil)`：nil 清单下 `buildBinTarget` 返回 false（不带 --bin），
// 但 `jobs` 仍然生效 —— 正是我们想探测的那一半；`bin_name` 因此探测不到（见例外清单）。
func joinedInjection(cfg map[string]interface{}) string {
	var b strings.Builder
	profile := cargoProfile(cfg)
	keys := make([]string, 0, len(profile))
	for k := range profile {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(k + "=" + profile[k] + "\x00")
	}
	b.WriteString("\x01")
	b.WriteString(rustFlags(cfg))
	b.WriteString("\x01")
	b.WriteString(strings.Join(cargoBuildArgs(cfg, nil), " "))
	b.WriteString("\x01")
	b.WriteString(strings.Join(runtimeEnvironment(cfg), "\x00"))
	b.WriteString("\x01")
	b.WriteString(strings.Join(workloadArgs(cfg, "bench"), "\x00"))
	return b.String()
}

package csharpadapter

// 本文件是 N45-j 在 C# 上的注入自报。
//
// # 注入面
//
//	参数 ──┬─→ runtimeConfigProperties(cfg)   → 产物 runtimeconfig.json 的 configProperties
//	       ├─→ runtimeEnvironment(cfg)        → 运行时环境变量
//	       ├─→ workloadArgs(cfg, mode)        → 被测程序的命令行参数
//	       └─→ publishArgs(_, _, cfg)         → dotnet publish 参数（构建维度）
//
// 三个构建器都**收 `cfg map[string]interface{}`**、不依赖工程上下文 ⇒ 哨兵探测能直接打上去：
// 对每个键做「有 / 无」对比，输出不同即「会被消费」。条件逻辑（值为 0 / 空 / 布尔 false
// 就不注入）自动跟随，因为走的就是真代码。
//
// 与 js 的差别值得记住：**构建器的入参形态决定了探测的可行性**。js 的构建器收
// `*adapter.Context` 且要 `*project`，所以只能覆盖运行期一半；这里入参是纯 map ⇒ 全覆盖。

import (
	"encoding/json"
	"sort"
	"strings"
)

// probeValues 是探测用的「一定会触发注入」的值（每键一个）。
//
// 不用 Schema 的 Default：Default 有 false / 0 / 空，那种值**不触发**注入
// （`gc_server` 默认 false ⇒ configProperties 不写；`gc_heap_count` 默认 0 ⇒ 不写）。
var probeValues = map[string]interface{}{
	// configProperties（runtimeconfig.json）
	ParamGCServer:             true,
	ParamGCConcurrent:         true,
	ParamGCRetainVM:           true,
	ParamGCHeapHardLimitMB:    512,
	ParamGCHeapCount:          4,
	ParamTieredCompilation:    true,
	ParamTieredPGO:            true,
	ParamThreadPoolMinThreads: 8,
	ParamThreadPoolMaxThreads: 64,
	// 运行时环境变量
	ParamInvariantGlobalization: true,
	// 构建/发布（决定 dotnet publish 参数与产物形态）
	// ★ 探针值必须**不同于默认值**：`configuration` 的默认是 "Release"，
	// 用 Release 探测会得到「输出没变化」⇒ 误判成不注入（实测踩过）。
	ParamConfiguration:     "Debug",
	ParamSelfContained:     true,
	ParamRuntimeIdentifier: "linux-x64",
	ParamPublishReadyToRun: true,
	ParamReadyToRun:        true,
	// 负载（同时进 env 与 args）
	ParamWorkers:    4,
	ParamSize:       1000,
	ParamIterations: 5,
}

// unprobeableKeys 是**已知例外**，不是「暂时没探测」。每条必须写理由（测试强制）。
var unprobeableKeys = []struct {
	key      string
	inReport bool
	reason   string
}{
	{
		key:      "command",
		inReport: false,
		reason: "平台注入的内部键（Reserved）：C# 以 dotnet 运行产物，不读这个键；" +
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
// ★ 候选做成参数的理由同 js/rust：`probeValues` 里的键全部真的会被注入，
// 「直接返回全部候选」那种假实现在 `injectedKeys()` 上行为不可区分 ——
// 测试必须能经本函数喂诱饵键。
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

// joinedInjection 把三个构建器的产出拼成可比较字符串（全部纯函数、无副作用）。
func joinedInjection(cfg map[string]interface{}) string {
	var b strings.Builder
	props := runtimeConfigProperties(cfg)
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		raw, _ := json.Marshal(props[k])
		b.WriteString(k + "=" + string(raw) + "\x00")
	}
	b.WriteString("\x01")
	b.WriteString(strings.Join(runtimeEnvironment(cfg), "\x00"))
	b.WriteString("\x01")
	b.WriteString(strings.Join(workloadArgs(cfg, "bench"), "\x00"))
	b.WriteString("\x01")
	// `publishArgs` 只要两个占位路径（project / outDir），决定的是 `dotnet publish` 参数：
	// 构建维度的 6 个键（configuration / runtime_identifier / self_contained /
	// publish_ready_to_run / invariant_globalization / tiered_compilation）全在这里消费。
	b.WriteString(strings.Join(publishArgs("probe.csproj", "probe-out", cfg), " "))
	return b.String()
}

package javaadapter

import (
	"sort"

	"rsi-platform/internal/adapter"
)

// 本文件声明 Java Adapter 的负载维度与**候选参数校验器**（N46）。
//
// # 为什么这里没有 ParameterSchemas
//
// Java Adapter 目前**没有声明任何可调参数**：Benchmark 路径不读 JVM 调优配置
// （没有 -Xmx / -XX 维度的消费者），调优手段是源码补丁（CapSourceOptimization）。
// 因此 parameterSchemas 返回空表 —— 不为了「统一」而编造一个没有消费者的参数维度。
//
// 白名单仍然存在（LoadDimensions + Reserved），未知键照样会被点名拒绝。

const (
	// paramSize 是工作负载规模（以 --size=N 传给被测程序）。
	//
	// 只在 LoadDimensions 里声明、**不在 ParameterSchemas 里**：它是负载维度
	// 而不是性能调优维度（把问题规模放进搜索空间会让「改题目」被当成「提性能」）。
	paramSize = "size"

	// cfgKeyCommand 是内部运行期配置键：可执行入口。
	// 由平台在装配 JobSpec 时注入（源码型程序），不属于可调参数。
	cfgKeyCommand = "command"
)

// parameterSchemas 返回 Java 的可调参数 Schema（当前为空，理由见文件头）。
func parameterSchemas() []adapter.ParameterSchema {
	return nil
}

// loadDimensions 返回 Java 的负载维度声明（Benchmark 运行路径上真正读取的配置键）。
func loadDimensions() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: paramSize, Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "工作负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
	}
}

// paramValidator 是 Java Adapter 的候选参数校验器。
//
// 修复的缺陷（N46）：修复前 ApplyConfiguration 零校验，「sizes」这类拼错的键会被
// 静默接受 —— runJavaDemo 读不到 size，程序跑默认规模，指标等于基线却报 SUCCESS。
var paramValidator = adapter.NewParamValidator(parameterSchemas(), adapter.ParamValidatorOptions{
	Subject:  "java-adapter",
	Reserved: []string{cfgKeyCommand},
	Declared: adapter.LoadDimensionNames(loadDimensions()),
})

// injectedConfigKeys 是本适配器在运行路径上**真正会消费**的配置键（N45-j）。
//
// # 与 cpp 同形：`parameterSchemas` 为空，但注入不为空
//
// Java 的调优手段是源码补丁（`CapSourceOptimization`），`parameterSchemas()` 返回 nil。
// 但运行路径仍读 `size`（`runJavaDemo` 里 `ctx.Configuration[paramSize]` → `--size=N`）。
//
// ★ **`parameterSchemas` 为空 ≠ `injectedKeys` 为空**：混为一谈会让用户手写
// ContextConfig 里的每个键都被判 `PARAM_ACCEPTED_BUT_IGNORED` —— 误杀，比不报更糟。
//
// `command` **不列入**：它在 validator 的 `Reserved` 里（平台会写），但 Java 的
// `sourcePath` 硬编码工程内的入口，运行路径不读它 —— 列入就是**多报**（假确认）。
// 这一点与 cpp 一致，`java_injection_test.go` 的源码守卫会在两个方向上强制。
var injectedConfigKeys = []string{paramSize}

// injectedKeys 返回自报清单（排序后返回，输出稳定）。
func (a *Adapter) injectedKeys() []string {
	out := make([]string, len(injectedConfigKeys))
	copy(out, injectedConfigKeys)
	sort.Strings(out)
	return out
}

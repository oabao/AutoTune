package cppadapter

import (
	"sort"

	"rsi-platform/internal/adapter"
)

// 本文件声明 C++ Adapter 的负载维度与**候选参数校验器**（N46）。
//
// # 为什么这里没有 ParameterSchemas
//
// C++ Adapter 目前**没有声明任何可调参数**：它的 Benchmark 路径不读运行时/编译期
// 调优配置（测量的是 -O2 编译后的程序本体，调优手段是源码补丁，走
// CapSourceOptimization 这条路）。因此 parameterSchemas 返回空表 ——
// 不为了「统一」而编造一个没有消费者的参数维度。
//
// 这与「无法校验」是两件事：白名单仍然存在（LoadDimensions + Reserved），
// 未知键照样会被点名拒绝。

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

// parameterSchemas 返回 C++ 的可调参数 Schema（当前为空，理由见文件头）。
func parameterSchemas() []adapter.ParameterSchema {
	return nil
}

// loadDimensions 返回 C++ 的负载维度声明（Benchmark 运行路径上真正读取的配置键）。
func loadDimensions() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: paramSize, Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "工作负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
	}
}

// paramValidator 是 C++ Adapter 的候选参数校验器。
//
// 修复的缺陷（N46）：修复前 ApplyConfiguration 零校验，「szie」这类拼错的键会被
// 静默接受 —— runCppDemo 读不到 size，程序跑默认规模，指标等于基线却报 SUCCESS。
var paramValidator = adapter.NewParamValidator(parameterSchemas(), adapter.ParamValidatorOptions{
	Subject:  "cpp-adapter",
	Reserved: []string{cfgKeyCommand},
	Declared: adapter.LoadDimensionNames(loadDimensions()),
})

// injectedConfigKeys 是本适配器在运行路径上**真正会消费**的配置键（N45-j）。
//
// # 为什么 cpp 需要这份自报（它没有任何可调参数）
//
// `parameterSchemas()` 返回 nil —— C++ 的调优手段是源码补丁，不是参数。但运行路径仍然
// 读两个键：`size`（拼 `--size=N`）与 `command`（解析可执行入口）。
//
// ★ 这条正是本包的价值：**`parameterSchemas` 为空 ≠ `injectedKeys` 为空**。
// 若把两者混为一谈（「没有可调参数 ⇒ 自报空清单」），平台会把用户手写 ContextConfig 里的
// 每一个键都判成 `PARAM_ACCEPTED_BUT_IGNORED` —— 那是**误杀**，比不报更糟。
//
// # 与读取处同源（这条守卫第一次运行就抓到了一处「多报」）
//
// 初版这里写了 `paramSize` + `cfgKeyCommand` —— 照 goadapter 的样板抄的，而那是**错的**：
// cpp 的 `sourcePath` 硬编码 `examples/cpp-demo/main.cpp`，**运行路径根本不读 `command`**。
// `cfgKeyCommand` 只在 `paramValidator` 的 `Reserved` 里（意思是「平台会写它、它不是可调参数」），
// 与「本适配器会消费它」是两件事。
//
// 若照抄成两个键，平台会据此认为 `command` 已被消费 —— 那是**多报**（假确认）。
// ⇒ 只有 `paramSize` 一个键。
//
// `cpp_injection_test.go` 的源码守卫断言「本文件列出的键 == 包内所有 `Configuration[...]`
// 读取的键」，两个方向都强制。
var injectedConfigKeys = []string{paramSize}

// injectedKeys 返回自报清单（排序后返回，输出稳定）。
func (a *Adapter) injectedKeys() []string {
	out := make([]string, len(injectedConfigKeys))
	copy(out, injectedConfigKeys)
	sort.Strings(out)
	return out
}

package pyadapter

import (
	"rsi-platform/internal/adapter"
)

// 本文件声明 Python Adapter 的可调参数、负载维度与**候选参数校验器**（N46）。
//
// 参数名常量对前端与实验记录稳定，不要随意改名。
const (
	// paramWorkers 是分块求和线程数（以 --workers=N 传给被测程序）。
	paramWorkers = "workers"
	// paramSize 是工作负载规模（以 --size=N 传给被测程序）。
	//
	// 只在 LoadDimensions 里声明、**不在 ParameterSchemas 里**：它是负载维度
	// 而不是性能调优维度（把问题规模放进搜索空间会让「改题目」被当成「提性能」）。
	// 但它确实是 runPyDemo 读取的配置键，因此校验时必须接受（见 Declared）。
	paramSize = "size"

	// cfgKeyCommand 是内部运行期配置键：可执行入口。
	// 由平台在装配 JobSpec 时注入（源码型程序），不属于可调参数。
	cfgKeyCommand = "command"
)

// parameterSchemas 返回 Python 的可调参数 Schema（Manifest 与校验共用同一份声明）。
func parameterSchemas() []adapter.ParameterSchema {
	return []adapter.ParameterSchema{
		{Name: paramWorkers, Type: "integer", Description: "分块求和线程数", Default: 4, Minimum: 1, Maximum: 32, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
	}
}

// loadDimensions 返回 Python 的负载维度声明（Benchmark 运行路径上真正读取的配置键）。
func loadDimensions() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: paramWorkers, Label: "并发度", Unit: "线程", Values: []string{"1", "4", "8", "16"}, Default: "4", Full: true, Description: "分块求和线程数（以 --workers=N 传给被测程序；合法区间 1-32，默认 4）"},
		{Name: paramSize, Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "工作负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
	}
}

// paramValidator 是 Python Adapter 的候选参数校验器。
//
// 修复的缺陷（N46）：修复前 ApplyConfiguration 零校验，候选里的 "threads": 8
// 被静默接受 —— runPyDemo 读不到 workers，程序跑默认 4 线程，指标等于基线却报 SUCCESS。
var paramValidator = adapter.NewParamValidator(parameterSchemas(), adapter.ParamValidatorOptions{
	Subject:  "py-adapter",
	Reserved: []string{cfgKeyCommand},
	Declared: adapter.LoadDimensionNames(loadDimensions()),
})

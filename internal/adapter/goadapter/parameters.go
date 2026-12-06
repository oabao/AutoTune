package goadapter

import (
	"rsi-platform/internal/adapter"
)

// 本文件声明 Go Adapter 的可调参数、负载维度与**候选参数校验器**（N46）。
//
// 参数名常量对前端与实验记录稳定，不要随意改名。
const (
	// paramWorkers 是 worker 线程数（注入 GODEMO_WORKERS）。
	paramWorkers = "workers"
	// paramBufferSize 是 channel 缓冲大小（注入 GODEMO_BUFFER）。
	paramBufferSize = "buffer_size"
	// paramSize 是工作负载规模（注入 GODEMO_SIZE）。
	//
	// 只在 LoadDimensions 里声明、**不在 ParameterSchemas 里**：它是负载维度而不是
	// 性能调优维度 —— 把它放进搜索空间，优化器就会靠「改问题规模」拿分，
	// 那不是性能提升（DEC-014 的口径：调优只调程序本身）。
	// 但它确实是适配器读取的配置键，因此校验时必须接受（见 Declared）。
	paramSize = "size"

	// cfgKeyCommand 是内部运行期配置键：可执行入口。
	// 由构建阶段/平台注入（controlplane.JobSpecSource 对源码型程序写它），
	// 不属于可调参数，校验时跳过取值检查。
	cfgKeyCommand = "command"
)

// parameterSchemas 返回 Go 的可调参数 Schema（Manifest 与校验共用同一份声明）。
func parameterSchemas() []adapter.ParameterSchema {
	return []adapter.ParameterSchema{
		{Name: paramWorkers, Type: "integer", Description: "worker 线程数", Default: 4, Minimum: 1, Maximum: 64, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
		{Name: paramBufferSize, Type: "integer", Description: "channel 缓冲大小", Default: 0, Minimum: 0, Maximum: 1024, Scope: "runtime", Mutability: "dynamic", Risk: "low", RestartRequired: false},
	}
}

// loadDimensions 返回 Go 的负载维度声明（Benchmark 运行路径上真正读取的配置键）。
func loadDimensions() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: paramWorkers, Label: "并发度", Unit: "线程", Values: []string{"1", "4", "8", "16", "32"}, Default: "4", Full: true, Description: "worker 线程数（注入 GODEMO_WORKERS；合法区间 1-64，默认 4）"},
		{Name: paramSize, Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "工作负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
		{Name: paramBufferSize, Label: "缓冲大小", Unit: "个", Values: []string{"0", "64", "1024"}, Default: "0", Description: "channel 缓冲大小（注入 GODEMO_BUFFER；合法区间 0-1024，默认 0=无缓冲）"},
	}
}

// paramValidator 是 Go Adapter 的候选参数校验器。
//
// 白名单来自本 Adapter 自己的 Manifest 声明，不是这里另写的一份：
//
//	ParameterSchemas（workers / buffer_size）  ⇒ 校验类型 + 区间
//	LoadDimensions（workers / size / buffer_size）⇒ 只校验「是否声明」
//	Reserved（command）                        ⇒ 平台注入，跳过校验
//
// 修复的缺陷（N46）：修复前 ApplyConfiguration 零校验，候选里的 "worker": 8
// 被静默丢弃 —— 程序跑默认 workers=4，指标等于基线，apply 却报 SUCCESS。
var paramValidator = adapter.NewParamValidator(parameterSchemas(), adapter.ParamValidatorOptions{
	Subject:  "go-adapter",
	Reserved: []string{cfgKeyCommand},
	Declared: adapter.LoadDimensionNames(loadDimensions()),
})

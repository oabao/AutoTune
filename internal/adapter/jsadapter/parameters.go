package jsadapter

import (
	"rsi-platform/internal/adapter"
)

// 本文件声明 JavaScript/TypeScript Adapter 的负载维度与**候选参数校验器**（N46）。
//
// 参数 Schema 本身在 manifest.go 的 parameterSchemas() 里（22 个维度）；
// 本文件只负责「让那份声明在 ApplyConfiguration 上真正生效」。

// loadDimensions 返回 JS/TS 的负载维度声明（Benchmark 运行路径上真正读取的配置键）。
func loadDimensions() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: paramWorkers, Label: "并发度", Unit: "worker", Values: []string{"1", "4", "8", "16"}, Default: "4", Full: true, Description: "worker 数（注入 WORKERS / WEB_CONCURRENCY 环境变量；合法区间 1-128，默认 4）"},
		{Name: paramSize, Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "工作负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
		{Name: paramUVThreadpoolSize, Label: "IO 线程池", Unit: "线程", Values: []string{"1", "4", "8", "16"}, Default: "4", Description: "libuv 线程池大小（注入 UV_THREADPOOL_SIZE，影响 fs/dns/crypto 等 IO 密集路径；合法区间 1-1024，默认 4）"},
		{Name: paramRounds, Label: "负载轮数", Unit: "轮", Values: []string{"1", "5", "10"}, Default: "5", Description: "负载轮数（以 --rounds=N 传给被测程序；合法区间 1-1000，默认 5）"},
	}
}

// paramValidator 是 JS/TS Adapter 的候选参数校验器。
//
// 修复的缺陷（N46）：修复前 ApplyConfiguration 零校验。本 Adapter 的参数维度最多
// （V8 引擎 / libuv / 构建 / 负载共 22 个），拼写空间也最大：候选写
// "max_old_space": 1024 时 V8 堆上限根本不会被设置，指标等于基线却报 SUCCESS。
var paramValidator = adapter.NewParamValidator(parameterSchemas(), adapter.ParamValidatorOptions{
	Subject: "js-adapter",
	// command 由平台注入（源码型程序的可执行入口）；task_id 由执行层写入，
	// 供 serve 生命周期回收使用（见 serveTaskIDKey）——两者都不是可调参数。
	Reserved: []string{"command", serveTaskIDKey},
	Declared: adapter.LoadDimensionNames(loadDimensions()),
})

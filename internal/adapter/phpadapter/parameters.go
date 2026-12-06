package phpadapter

import (
	"rsi-platform/internal/adapter"
)

// 本文件声明 PHP Adapter 的负载维度与**候选参数校验器**（N46）。
//
// 参数 Schema 本身在 manifest.go 的 parameterSchemas() 里（OPcache / 内存 /
// php-fpm / 运行形态 / 负载 / composer 共 20+ 维）；本文件只负责让那份声明
// 在 ApplyConfiguration 上真正生效。

// loadDimensions 返回 PHP 的负载维度声明（Benchmark 运行路径上真正读取的配置键）。
func loadDimensions() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: paramSize, Label: "负载规模", Unit: "元素", Values: []string{"100000", "1000000", "10000000"}, Default: "1000000", Full: true, Description: "负载规模（以 --size=N 传给被测程序；合法区间 1000-100000000，默认 1000000）"},
		{Name: paramRounds, Label: "负载轮数", Unit: "轮", Values: []string{"1", "5", "10"}, Default: "5", Description: "负载轮数（以 --rounds=N 传给被测程序；合法区间 1-1000，默认 5）"},
		{Name: paramCLIServerWorkers, Label: "服务器 worker", Unit: "进程", Values: []string{"1", "4", "8"}, Default: "4", Description: "内置服务器 worker 进程数（注入 PHP_CLI_SERVER_WORKERS，仅 serve_mode=builtin 生效；合法区间 1-128，默认 4）"},
	}
}

// paramValidator 是 PHP Adapter 的候选参数校验器。
//
// 修复的缺陷（N46）：修复前 ApplyConfiguration 零校验，候选里的 "opcache_jitt"
// 会被静默接受并原样写进 ctx.Configuration —— iniOverrides 读不到它，
// OPcache JIT 停留在默认 off，指标等于基线却报 SUCCESS。
var paramValidator = adapter.NewParamValidator(parameterSchemas(), adapter.ParamValidatorOptions{
	Subject: "php-adapter",
	// command 由平台注入（源码型程序的可执行入口）；task_id 由执行层写入，
	// 供 serve 生命周期回收使用（见 serveTaskIDKey）——两者都不是可调参数。
	Reserved: []string{"command", serveTaskIDKey},
	Declared: adapter.LoadDimensionNames(loadDimensions()),
})

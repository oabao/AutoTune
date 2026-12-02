package benchmark

import (
	"rsi-platform/internal/adapter"
)

// 本文件是「候选评价模式」的判定（设计 Part B7 / C8 / F-补1）。
//
// # 为什么不新增配置项
//
// F1 已裁决：不新增 `eval_mode` 配置项（那要动 DB migration + DTO + 前端 + 内置项，
// 收益不成比例）。模式由**能力声明 + 三重条件自动判定**得到：
//
//	1. Adapter 实现了 LoadDriver（能在客户端环境发压）；
//	2. Adapter 声明了 ServeEndpoint（有端口可被打）；
//	3. runtime 环境是 docker（有可被外部访问的长驻实例）；
//	4. 且 worker 分发未启用（serve 不支持分布式，见 Part A9）。
//
// # 为什么判定为 once 时必须给出 reason
//
// 用户配了 docker 环境却没走 serve 时，如果只看到「once 自测量」，无从判断是
// 「能力缺失」还是「配置没生效」。因此这里返回的 reason 必须原样透出到事件流
// （controlplane 侧组装，见 C8）。

// EvalMode 是候选评价的执行模式。
type EvalMode string

const (
	// EvalModeOnce 是被测程序自测量（既有路径，8 个适配器与 6 个内置程序走这里）。
	//
	// 该路径的行为与引入 serve 之前**逐字节一致**（RunBenchmark 零改动）。
	EvalModeOnce EvalMode = "once"
	// EvalModeServe 是平台在 client 环境独立发压（长驻稳态）。
	EvalModeServe EvalMode = "serve"
)

// 判定为 once 的 reason 取值（五种，互斥且可读；每种都对应一个用户可操作的修法）。
//
// 之所以定义成常量而不是散落的字面量：controlplane 的事件文案要带 reason，
// 测试也要按 reason 断言「具体是哪一条不满足」——两边各写一份字符串必然漂移。
const (
	// ReasonNoLoadDriver：Adapter 没有压测能力。
	ReasonNoLoadDriver = "adapter 未实现 LoadDriver（无法在客户端环境发压）"
	// ReasonNoServeEndpoint：Adapter 有压测能力但 serve 不监听端口（心跳型服务）。
	ReasonNoServeEndpoint = "adapter 未声明 ServeEndpoint（无端口可用作压测目标）"
	// ReasonRuntimeNotDocker：runtime 配了但是非容器（跑在本机进程里）。
	ReasonRuntimeNotDocker = "runtime 环境不是 docker（serve 评测要求容器化运行）"
	// ReasonWorkerDispatchEnabled：serve 不支持分布式分发（worker.JobSpec 不携带 Environments）。
	ReasonWorkerDispatchEnabled = "worker 分发已启用（serve 评测不支持分布式）"
	// ReasonNoRuntimeEnv：完全没有配置 runtime 环境。
	ReasonNoRuntimeEnv = "未配置 runtime 环境"
)

// EvalModeDecision 是模式判定结果（含判定理由，供事件透出）。
type EvalModeDecision struct {
	// Mode 是判定出的执行模式。
	Mode EvalMode
	// Reason 是走 once 时的具体原因（五种之一）；走 serve 时为空。
	Reason string
}

// IsServe 报告本次判定是否走 serve 模式。
func (d EvalModeDecision) IsServe() bool {
	return d.Mode == EvalModeServe
}

// ResolveEvalMode 三重条件判定：实现了 LoadDriver && 声明了 ServeEndpoint && runtime 是 docker。
//
// workerDispatchEnabled 是第四道闸：serve 模式必须强制进程内执行——worker.JobSpec
// 不携带 Environments（Part A9），静默把 serve 请求丢给 worker 会得到「worker 上没有
// serve 容器」的二次失败，排障成本极高。因此这里就把它判成 once 并给出明确 reason，
// 而不是让上层的分发逻辑去猜。
//
// 判定顺序即「不满足的第一条」：driver → endpoint → runtime 是否配置 → runtime 是否
// docker → worker 分发。顺序固定，保证同一份配置永远得到同一条 reason（可复现）。
func ResolveEvalMode(a adapter.Adapter, ctx *adapter.Context, workerDispatchEnabled bool) EvalModeDecision {
	driver, ok := adapter.LoadDriverOf(a, ctx)
	if !ok || driver == nil {
		return EvalModeDecision{Mode: EvalModeOnce, Reason: ReasonNoLoadDriver}
	}
	if adapter.ServeEndpointOf(a, ctx) == nil {
		return EvalModeDecision{Mode: EvalModeOnce, Reason: ReasonNoServeEndpoint}
	}
	// RuntimeEnvironment 对 nil Context 安全（context.go 里已做 nil 判定）。
	runtimeEnv := ctx.RuntimeEnvironment()
	if runtimeEnv == nil {
		return EvalModeDecision{Mode: EvalModeOnce, Reason: ReasonNoRuntimeEnv}
	}
	if !adapter.NeedsServeContainer(runtimeEnv) {
		return EvalModeDecision{Mode: EvalModeOnce, Reason: ReasonRuntimeNotDocker}
	}
	if workerDispatchEnabled {
		return EvalModeDecision{Mode: EvalModeOnce, Reason: ReasonWorkerDispatchEnabled}
	}
	return EvalModeDecision{Mode: EvalModeServe}
}

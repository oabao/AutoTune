package goadapter

// 本文件实现 Go Adapter 的执行期依赖采集（对账节点 13）。
//
// # 为什么 go-demo 的正确答案是「空事实 + observed=true」
//
// go-demo 是纯计算程序：入参（size/workers/buffer）+ 环境变量 → 结构化
// stdout，全程不建立任何外部连接。所以执行期观测的结论是**确定的**：
// 「查过了，没有外部依赖」。这个结论的正确表达是
//
//	observed = true, len(facts) == 0
//
// 而不是 observed = false（「没法观测」）。两者的区别不是措辞而是结论：
//
//	observed=false ⇒ 对账判 UNOBSERVED（宽松模式「允许继续但资格受限」），
//	                 报告上写着「本次实验**未核对依赖现状**」
//	observed=true  ⇒ 期望为空时判 SKIPPED（「无外部依赖，无需对账」）
//
// 把「确实没有依赖」报成「不知道有没有依赖」，等于让每一个 go 实验都带上
// 一条永久的资格限制 —— 而它本来完全干净。
//
// # 工具链依赖为什么不算在这里
//
// go 工具链（编译期）由 ValidateEnvironment 检查，属于「能不能跑」的
// 前置条件，不是「跑起来以后连着什么」。对账比对的是运行期外部依赖，
// 把编译器报成依赖会让对账口径与 Discovery 的静态基线无法对齐。

import "rsi-platform/internal/adapter"

// 编译期断言：漏实现就编译不过，而不是运行期退化成 UNOBSERVED。
var (
	_ adapter.DependencyObserver            = (*GoAdapter)(nil)
	_ adapter.DependencyObservationReporter = (*GoAdapter)(nil)
)

// ObserveDependencies 采集执行期外部依赖事实（go-demo 恒为空）。
func (g *GoAdapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return g.ObserveDependencyStatus().Facts
}

// ObserveDependencyStatus 返回带观测结论的结果。
func (g *GoAdapter) ObserveDependencyStatus() adapter.DependencyObservation {
	return adapter.PureComputeObservation(
		"go-demo 是纯计算负载：不连接任何外部服务，执行期无外部依赖可对账")
}

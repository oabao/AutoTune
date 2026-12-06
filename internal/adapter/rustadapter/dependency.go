package rustadapter

// 本文件实现 Rust Adapter 的执行期依赖采集（对账节点 13）。
//
// 内置 rust-demo 是纯计算负载（cargo build --release → 一次运行 → 结构化
// stdout），不建立任何外部连接。因此观测结论是确定的「查过了，没有外部依赖」，
// 正确表达为 observed=true + 空事实切片，而**不是** observed=false
// （「没法观测」）—— 后者会让对账判 UNOBSERVED，在报告上把干净实验记成
// 「未核对依赖」。
//
// # 已知限制（不是「已解决」，如实登记）
//
// 本 Adapter 不做网络探测，也不解析 Cargo.toml：crate 是**构建期**依赖
// （缺了程序编译不过，会被前置节点拦住），与运行期的外部服务依赖不是一回事。
// 若用户程序真的连外部服务并声明了 Expected，对账会判 BLOCKED（偏保守，但不是
// 「观测到了」）。

import "rsi-platform/internal/adapter"

// 编译期断言：漏实现就编译不过，而不是运行期退化成 UNOBSERVED。
var (
	_ adapter.DependencyObserver            = (*Adapter)(nil)
	_ adapter.DependencyObservationReporter = (*Adapter)(nil)
)

// ObserveDependencies 采集执行期外部依赖事实（内置 demo 恒为空）。
func (a *Adapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return a.ObserveDependencyStatus().Facts
}

// ObserveDependencyStatus 返回带观测结论的结果。
func (a *Adapter) ObserveDependencyStatus() adapter.DependencyObservation {
	return adapter.PureComputeObservation(
		"rust-demo 是纯计算负载：不连接任何外部服务，执行期无外部依赖可对账")
}

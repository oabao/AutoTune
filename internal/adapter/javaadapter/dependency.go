package javaadapter

// 本文件实现 Java Adapter 的执行期依赖采集（对账节点 13）。
//
// 内置 java-demo 是纯计算负载（javac 单文件编译 → java -jar 一次运行 →
// 结构化 stdout），不建立任何外部连接。因此观测结论是确定的「查过了，
// 没有外部依赖」，正确表达为 observed=true + 空事实切片，而**不是**
// observed=false（「没法观测」）—— 后者会让对账判 UNOBSERVED，在报告上
// 把干净实验记成「未核对依赖」。
//
// # 已知限制（不是「已解决」，如实登记）
//
// 本 Adapter 不做网络探测。若用户用本 Adapter 跑一个真的连外部服务
// （JDBC、消息队列）的程序并在契约里声明了 Expected，这些依赖不会被观测到，
// 对账会判 BLOCKED。偏保守但不等于「观测到了」。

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
		"java-demo 是纯计算负载：不连接任何外部服务，执行期无外部依赖可对账")
}

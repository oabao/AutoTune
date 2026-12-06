package controlplane

import "rsi-platform/internal/adapter"

// 本文件是 ④-5d **执行期依赖对账**（节点 13）在控制面的**入口层**。
//
// # 判定逻辑已经不在这里了（P1-3 T01）
//
// 真正的判定（五态 + 门禁判定树）在 internal/adapter/dependency_reconcile.go。
// 搬下去的唯一原因是**依赖方向**：
//
//	controlplane 已 import optimizer，而 optimizer / benchmark **不**（也不能）
//	import controlplane —— 判定留在这里，要下沉的消费方根本拿不到它。
//
// 本文件因此只剩**类型别名 + 转发函数**：节点 13
// （stage_nodes_sampling.go:163-193）与 17 个既有测试逐字节不变，
// 下沉对它们是完全透明的。
//
// 别名不是「顺手写的糖」：它保证控制面现有调用点（字面量构造、
// 字段访问、与 ReconcileStatus 常量做 switch）不需要任何改写，
// 而这正是「搬迁不改变行为」可被验证的前提。
//
// # 依据（保留，因为它解释了为什么要「两侧比对」）
//
// codex 报告 04 的 E1 判断：
//
//	「节点 13 与节点 15 的资源事实应来自**执行期重新采集**，
//	  Discovery 只提供静态基线。」
//
// 为什么不能只用 Discovery 的结果 ——
//
//	Discovery 在 ①-A 接入时跑一次。到真正执行实验时可能已经过去
//	几小时到几天：某个依赖可能下线了，某个组件的副本数可能变了，
//	数据源可能换了一版。
//
//	拿接入时的事实判断「这次实验的依赖是否正常」，等于用昨天的
//	体检报告判断今天的身体状况 —— 而这类错误的表现是
//	**「实验结果看起来正常但不可比」**，不是报错。
//
// 为什么也不能「只信执行期」——
//
//	执行期采集只能看到「现在有什么」，不知道「应该有什么」。
//	「少了一个依赖」这个判断需要两侧比对。
//
// 因此对账 = **声明的期望 vs 执行期观测**，两侧都要。

// LiveDependencyFact 是执行期采集到的一条依赖事实。
//
// 结构与观测语义定义在 internal/adapter（实现方所在包），这里是**类型别名**：
//
//	接口与事实结构都由 Adapter 实现/产生，若定义在控制面，Adapter 就要
//	import controlplane 才能声明实现 —— 而 controlplane 已 import adapter，
//	那是循环依赖，只能退化成鸭子类型断言（漏实现到运行期才知道）。
//	别名保证控制面现有调用点（字面量构造、字段访问）逐字节不变。
type LiveDependencyFact = adapter.LiveDependencyFact

// ReconcileStatus 是对账结论（定义见 adapter/dependency_reconcile.go）。
type ReconcileStatus = adapter.ReconcileStatus

// 五态常量转发。用 const 而不是重新声明：
// 重新声明会让 `rc.Status == ReconcilePassed` 在控制面内部成立、
// 在跨包比较时不成立 —— 那是只有换包才发现的 bug。
const (
	// ReconcilePassed 表示期望与观测一致。
	ReconcilePassed = adapter.ReconcilePassed
	// ReconcileSkipped 表示无外部依赖，无需对账。
	ReconcileSkipped = adapter.ReconcileSkipped
	// ReconcileBlocked 表示依赖不可用 —— **环境问题，可重试**。
	ReconcileBlocked = adapter.ReconcileBlocked
	// ReconcileUnobserved 表示**无法观测**（适配器不支持执行期采集）。
	//
	// 为什么不降级为 SKIPPED（codex 评审 B1）：SKIPPED 的语义是
	// 「无需对账」，而 UNOBSERVED 是「该对但没法对」。混同会把
	// 「无法观测」伪装成「无需对账」—— 报告上看不出这个实验的
	// 依赖其实没人核对过。详见 adapter 里的同名常量。
	ReconcileUnobserved = adapter.ReconcileUnobserved
	// ReconcileDrifted 表示观测与期望有差异但依赖基本可用 —— **数据可比性受损**。
	ReconcileDrifted = adapter.ReconcileDrifted
)

// ReconcileInput 是对账输入（定义见 adapter/dependency_reconcile.go）。
type ReconcileInput = adapter.ReconcileInput

// ReconcileOutput 是对账结论（定义见 adapter/dependency_reconcile.go）。
type ReconcileOutput = adapter.ReconcileOutput

// DependencyObserver 是执行期依赖采集能力（最小接口）。
//
// 定义在 internal/adapter（实现方所在包），这里只是别名 —— 详见
// adapter/dependency.go 里「为什么接口定义在实现方」的说明。
type DependencyObserver = adapter.DependencyObserver

// ReconcileDependencies 对账「声明的期望」与「执行期观测」。
//
// 判定规则：
//
//	期望为空                 ⇒ SKIPPED（无外部依赖）
//	有缺失或不健康           ⇒ BLOCKED（环境问题，可重试）
//	仅版本差异 / 多出依赖     ⇒ DRIFTED（能跑但结论可比性受损）
//	完全一致                 ⇒ PASSED
//
// BLOCKED 优先于 DRIFTED：依赖起不来时谈「可比性」没有意义。
//
// ★ 本函数只回答「两侧都有时是否一致」。没有声明时该怎么判，
// 见 adapter.GateDependencies —— 那里的第一格是 UNOBSERVED，
// 而不是这里的第一个 if（Expected 为空 ⇒ SKIPPED）。
func ReconcileDependencies(in ReconcileInput) ReconcileOutput {
	return adapter.ReconcileDependencies(in)
}

// CollectLiveFacts 通过适配器采集执行期依赖事实。
//
// 适配器可选实现 adapter.DependencyObserver；不支持时返回 observed=false ——
// 此时对账会判 UNOBSERVED（或严格模式 BLOCKED），而不是假定「一切正常」。
// 详见 adapter.CollectLiveFacts。
func CollectLiveFacts(observer any) ([]LiveDependencyFact, bool) {
	return adapter.CollectLiveFacts(observer)
}

// liveFactsHash 转发到 adapter.LiveFactsHash。
//
// 保留这个未导出的包装是为了让既有的 live_facts_hash_test.go（N8 的回归
// 基线）逐字节不变。指纹本身已升到 schema v2（含 not_probed），
// 见 adapter.LiveFactsHash 的说明。
func liveFactsHash(facts []LiveDependencyFact) string {
	return adapter.LiveFactsHash(facts)
}

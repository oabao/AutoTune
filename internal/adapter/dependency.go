package adapter

import (
	"net"
	"time"
)

// 本文件定义**执行期依赖采集**能力（对账节点 13 的观测侧）。
//
// # 为什么接口定义在这里，而不是消费方 controlplane
//
// 这是本文件存在的唯一理由，值得写清楚：
//
//	控制面（internal/controlplane）负责对账，它已经 import 了 adapter；
//	而实现方是 8 个语言 Adapter + 2 个 domain Adapter，它们都在 adapter 之下。
//	如果接口定义在 controlplane，实现方就必须 import controlplane 才能声明
//	「我实现了它」—— 那是**循环依赖**。代价是「谁该实现它」这件事在类型
//	系统里完全不可见：某个 Adapter 漏实现，直到运行期才有感觉，而且表现
//	为 UNOBSERVED（「没核对过依赖」），不是编译错误。
//
//	接口下沉到实现方所在的包（本包）之后，每个 Adapter 都可以写
//
//		var _ adapter.DependencyObserver = (*Adapter)(nil)
//
//	漏实现就编译不过。原来 controlplane 侧为了引用 adapter 包凑出来的
//	`var _ = adapter.LifecycleModeNone` 也随之删除。
//
// # 与 Discovery 的 DependencyFact 为什么是两个类型
//
//	Discovery 在①-A 接入时跑一次，它的结果是**静态基线**；本文件描述的是
//	**执行期**重新采集。两者来源不同、时序不同，可信度也不同。混用一个类型
//	会让「这条事实是接入时采的还是执行时采的」无从分辨，而对账的全部价值
//	恰恰在于拿执行期的事实去比对接入时的声明。

// LiveDependencyFact 是执行期采集到的一条依赖事实。
//
// JSON tag 与下沉前逐字段一致：这些事实会落库（ReconcileOutput.FactHash
// 与对账输出），改 tag 等于悄悄改变已存数据的格式。新增的 NotProbed
// 带 omitempty，未探测的事实**不会**多出字段 —— 旧数据读出来仍是原样。
type LiveDependencyFact struct {
	// ID 是组件标识。
	ID string `json:"id"`
	// Kind 是观测方式（tcp / process / http / ...）。
	Kind string `json:"kind"`
	// Endpoint 是观测端点（地址、端口、PID）。
	//
	// 未探测时留空：**不要**把「未配置」之类的说明文字塞进本字段 ——
	// 端点字段一旦混入文字，下游就无法把它与真实端点区分（按端点聚合、
	// 按端点查历史都失效）。说明文字走 NotProbed。
	Endpoint string `json:"endpoint"`
	// Healthy 表示观测时是否健康。
	//
	// 与「存在」分开：进程在但无响应、端口开着但拒绝服务
	// 都是「存在但不健康」，判成健康会让实验在不稳定依赖上跑。
	//
	// ★ 唯一含义：false = **探了，且探到不健康**；true = 探了，没探出不健康。
	// 它**不携带**「有没有探过」的语义 —— 那件事由 NotProbed 表达。
	//
	// 为什么 NotProbed 非空时这里取 true 而不是 false：
	// 取 false 会让「没配端点」和「服务挂了」在下游长得一模一样，
	// 而这两者的排障方向完全相反（一个是接线问题，一个是环境故障）。
	// 这正是 P0-2 修掉的错误形态（「没核验就宣称通过」的反向版本）。
	// 因此本字段在 NotProbed 非空时是**占位值**，消费方必须先看 Probed()
	// 或用 UnhealthyNow()，不得直接读本字段。
	Healthy bool `json:"healthy"`
	// Version 是观测到的版本（可选，用于判断「换版了」）。
	Version string `json:"version,omitempty"`
	// ObservedAtMs 是观测时刻。
	ObservedAtMs int64 `json:"observed_at_ms"`
	// NotProbed 非空表示**这条事实不是探测结果**：端点未配置/无法确定，
	// 平台压根没去看。字段里放的是「为什么没探」的说明。
	//
	// 存在的理由：把「没法核对」报成「不健康」与把「没法核对」报成
	// 「无需核对」是同一种病（P0-2 的两个方向）。没有结论必须能被表达成
	// 没有结论，而不是被迫二选一。
	//
	// 空串 = 这条事实来自一次真实探测（可能是健康也可能是不健康）。
	NotProbed string `json:"not_probed,omitempty"`
}

// Probed 表示这条事实来自一次**真实探测**。
//
// 所有消费方在判断健康之前都必须先问它：NotProbed 非空的事实里
// Healthy 是占位值，读它没有意义。
func (f LiveDependencyFact) Probed() bool { return f.NotProbed == "" }

// UnhealthyNow 表示「探了，且此刻不健康」。
//
// 这是判断健康的**唯一正确入口**：`!f.Healthy` 会把未探测的事实也算进
// 不健康（正是 T01 要修的假事实）。NotProbed 非空时恒为 false ——
// 「没探」既不是健康也不是不健康。
func (f LiveDependencyFact) UnhealthyNow() bool { return f.Probed() && !f.Healthy }

// ProbedFact 构造一条**探测过**的事实。
//
// 用构造函数而不是字面量：领域 Adapter 里「这条事实是探过的还是没探的」
// 必须是一次显式选择，而不是漏填字段的后果。
func ProbedFact(id, kind, endpoint string, healthy bool, version string, observedAtMs int64) LiveDependencyFact {
	return LiveDependencyFact{
		ID:           id,
		Kind:         kind,
		Endpoint:     endpoint,
		Healthy:      healthy,
		Version:      version,
		ObservedAtMs: observedAtMs,
	}
}

// NotProbedFact 构造一条**没探过**的事实（端点未配置/无法确定）。
//
// notProbed 参数是「为什么没探」，会原样进报告；endpoint 传空串，
// 不要传猜测值 —— 猜测值会被下游当成真端点去建连、去聚合。
//
// Healthy 恒为 true：见 LiveDependencyFact.Healthy 的说明。
func NotProbedFact(id, kind, endpoint, notProbed string, observedAtMs int64) LiveDependencyFact {
	return LiveDependencyFact{
		ID:           id,
		Kind:         kind,
		Endpoint:     endpoint,
		Healthy:      true,
		ObservedAtMs: observedAtMs,
		NotProbed:    notProbed,
	}
}

// DependencyObserver 是执行期依赖采集能力（最小接口）。
//
// 返回值只有一个事实切片 —— 它**不携带**「到底观测了没有」这个信息。
// 「实现了本接口」被理解为「观测过了」，因此纯计算程序的正确返回值是
// **空切片**（observed=true 且 len==0），不是 nil + 某种约定（见
// NoExternalDependencyFacts 的说明）。需要表达「连不上、不知道」的实现
// 请改用可选的 DependencyObservationReporter。
type DependencyObserver interface {
	// ObserveDependencies 采集当前时刻的外部依赖事实。
	//
	// 约定：不要返回 error，也不要在这里重试。对账要的是「此刻看到什么」，
	// 一次失败的探测本身就是一条 Health=false 的事实。
	ObserveDependencies() []LiveDependencyFact
}

// DependencyObservation 是一次依赖观测的**带结论**结果。
//
// Observed 字段是全部意义所在，两个方向都会造成误判：
//
//	Observed=true, Facts 为空  ⇒ 「观测过了，确认没有外部依赖」
//	                             期望为空时对账判 SKIPPED，期望非空时判 BLOCKED
//	                              （依赖真的都没了 —— 那是环境问题，可重试）
//	Observed=false, Facts 任意 ⇒ 「没法观测，不知道有没有依赖」
//	                             期望非空时判 UNOBSERVED（严格模式 BLOCKED）
//
//	第三种状态由事实上的 NotProbed 表达：整体观测做了一部分（例如某个端点
//	配了、另一个没配），没配的那条**也要**出现在 Facts 里，但 NotProbed 非空。
//	它既不进「不健康」，也不进「确认没有」—— 它进报告的「未探测」一栏。
//
// 把前者写成后者（或反过来）就是在报告上撒谎：前者说「依赖全下线」，
// 后者说「没人核对过」。排障方向完全不同。
type DependencyObservation struct {
	// Facts 是观测到的事实（Observed=false 时通常为空）。
	Facts []LiveDependencyFact
	// Observed 表示**是否真的做了观测**。
	Observed bool
	// Reason 是给人看的说明（观测不了时尤其重要：要说清缺什么）。
	Reason string
}

// DependencyObservationReporter 是**可选**的增强接口：能区分
// 「观测过但没有依赖」与「根本没法观测」。
//
// 为什么最小接口不直接带 Observed：绝大多数语言 Adapter 对「本 Adapter
// 的运行路径上没有外部依赖」这件事是确定的，多一个字段只是样板；而少数
// 实现（连真实集群的 domain Adapter）确实存在「连不上所以不知道」的状态，
// 它们才需要这个接口。采集方先问增强接口，没有再退回最小接口。
type DependencyObservationReporter interface {
	// ObserveDependencyStatus 采集依赖事实并给出观测结论。
	ObserveDependencyStatus() DependencyObservation
}

// NoExternalDependencyFacts 返回「已观测，确认没有外部依赖」的事实集合。
//
// 返回非 nil 的空切片是刻意的：len==0 才是判据，但读代码的人会盯着 nil 问
// 「是不是漏填了」，空切片是明确的「就是没有」。注意 observed 语义**不由**
// 这里的返回值决定 —— 它由「是否实现了 DependencyObserver」决定（见
// controlplane.CollectLiveFacts），所以本函数绝不能用来表达「无法观测」。
func NoExternalDependencyFacts() []LiveDependencyFact {
	return []LiveDependencyFact{}
}

// PureComputeObservation 构造「纯计算负载、无外部依赖」的观测结论。
//
// 供内置 demo 类 Adapter 复用，让各处的措辞与语义保持一字不差：
// 同一个判断在 8 个 Adapter 里各写一遍，漂移是迟早的事。
func PureComputeObservation(reason string) DependencyObservation {
	return DependencyObservation{
		Facts:    NoExternalDependencyFacts(),
		Observed: true,
		Reason:   reason,
	}
}

// DependencyProbeTimeout 是默认的单次依赖探测超时。
//
// 1.5s：本机/同机房的 TCP 建连与健康端点都在毫秒级，1.5s 足够；
// 又不能更长 —— 执行期采集在候选循环里跑，单次 30s 超时会让整轮实验卡住，
// 而且「探测本身成为被测系统的负载来源」正是对账要避免的事。
const DependencyProbeTimeout = 1500 * time.Millisecond

// ProbeTCPAlive 只做 TCP 建连探测，不读写数据（依赖存活性观测的公共原语）。
//
// 为什么放在这里而不是各 domain Adapter 各写一份：两处（StarRocks FE、
// Pulsar service 端口）语义完全相同，各写一份的下场是超时/错误处理慢慢漂移，
// 于是「同样的故障在两个 Adapter 上判出不同结论」。放到本包还让它可以被
// 单元测试直接钉住（见 dependency_test.go）。
//
// 刻意不在这里做协议握手：MySQL 握手要先等服务端发握手包，读超时会把
// 「端口开着但暂时忙」误判成「不可用」；对账要的是「还在不在」。
func ProbeTCPAlive(addr string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	// 关连接的错误不影响结论：探测已经成功。
	_ = conn.Close()
	return true
}

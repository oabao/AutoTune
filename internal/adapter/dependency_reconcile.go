package adapter

// 本文件是**执行期依赖对账的判定层**（P1-3 T01 下沉目标）。
//
// # 为什么判定放在 adapter（叶包）
//
//	判定原来是 internal/controlplane/reconcile_stage.go 的内部实现。
//	controlplane 已 import optimizer，而 optimizer / benchmark **不**（也不能）
//	import controlplane —— 于是要下沉的消费方（optimizer.Engine.Run、
//	agent.Runner.Run）根本拿不到判定。把它放到最底层的 adapter，
//	两条执行体都能调用，且不引入任何新依赖边。
//
//	controlplane 侧保留**类型别名 + 转发函数**（reconcile_stage.go），
//	节点 13 与 17 个既有测试因此逐字节不变。
//
// # 本文件的两层
//
//	1. ReconcileDependencies：**两侧齐全**的严格判定（五态），语义与下沉前
//	   完全一致，已被 17 个测试钉住。不要往它里面加无声明分支。
//	2. GateDependencies：门禁判定（P1-3 §2.1 判定树）。它多处理两件
//	   ReconcileDependencies 无法表达的事：**没有声明**、**有事实但没探测**。
//
// # 为什么需要第二层（而不是给第一层加参数）
//
//	ReconcileDependencies 的第一个判断是 `len(Expected)==0 ⇒ SKIPPED`。
//	这在「没有声明」时把结论压成了「无需对账」，于是：
//
//		starrocks 不配 DSN ⇒ 适配器自报 Observed=false（没法观测）
//		                   ⇒ 结论却是 SKIPPED「无外部依赖，无需对账」
//
//	把「没法核对」报成了「无需核对」。无声明时的正确用法不是「不做判断」，
//	而是「只报适配器能自证的那部分」：UNOBSERVED / 无依赖 / 存活观测。
//	两者的判定顺序不同，塞进同一个函数只能靠互相覆盖的标志位，那是
//	下面那张表最容易出错的地方 —— 所以分成两个函数，各自顺序固定。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// ReconcileStatus 是对账结论。
type ReconcileStatus string

const (
	// ReconcilePassed 表示期望与观测一致。
	ReconcilePassed ReconcileStatus = "PASSED"
	// ReconcileSkipped 表示无外部依赖，无需对账。
	ReconcileSkipped ReconcileStatus = "SKIPPED"
	// ReconcileBlocked 表示依赖不可用 —— **环境问题，可重试**。
	ReconcileBlocked ReconcileStatus = "BLOCKED"
	// ReconcileUnobserved 表示**无法观测**（适配器不支持执行期采集）。
	//
	// 为什么不降级为 SKIPPED（codex 评审 B1）：
	//
	//	SKIPPED 的语义是「无需对账」，而 UNOBSERVED 是「该对但没法对」。
	//	混同会把「无法观测」伪装成「无需对账」—— 报告上看不出
	//	这个实验的依赖其实没人核对过。
	//
	// 为什么也不能一律 BLOCKED：
	//
	//	现有 Rust/C++ Adapter 都没实现 DependencyObserver，
	//	一律 BLOCKED 会让**所有带依赖的真实程序都无法执行**。
	//	那是「功能不可执行」，不是安全降级。
	//
	// 因此单独一态，由调用方按策略决定：
	//	  · 严格模式 ⇒ BLOCKED
	//	  · 宽松模式 ⇒ PASSED 但带 QUALIFICATION（资格受限）
	ReconcileUnobserved ReconcileStatus = "UNOBSERVED"
	// ReconcileDrifted 表示观测与期望有差异但依赖基本可用 —— **数据可比性受损**。
	//
	// 与 Blocked 区分：Blocked 是「跑不了」，Drifted 是「能跑但结论可能不可比」。
	// 后者更隐蔽：实验会正常产出数字，而那些数字不能和别的实验比。
	ReconcileDrifted ReconcileStatus = "DRIFTED"
)

// ReconcileInput 是对账输入。
type ReconcileInput struct {
	// Expected 是**声明的**依赖清单（来自契约/候选）。
	Expected []string
	// ExpectedVersions 是声明的版本（可选）。
	ExpectedVersions map[string]string
	// Live 是**执行期采集**的观测事实。
	Live []LiveDependencyFact
	// DiscoveryBaseline 是 ①-A 接入时的观测（可选，用于判断资源事实是否过期）。
	DiscoveryBaseline []LiveDependencyFact
	// Observed 表示**是否真的做了执行期采集**。
	//
	// 与「Live 为空」区分：Live 空可能是「采集了但什么都没发现」（依赖确实全下线），
	// 也可能是「根本没法采集」。前者是 BLOCKED，后者是 UNOBSERVED。
	Observed bool
	// AllowUnobserved 表示无观测能力时是否允许继续。
	//
	// 由调用方策略决定，不由本函数猜：
	// 「带依赖的程序一律不能跑」与「宁可无对账也要跑」都是合法立场。
	AllowUnobserved bool
}

// ReconcileOutput 是对账结论。
type ReconcileOutput struct {
	Status ReconcileStatus `json:"status"`
	// Missing 是期望有但观测不到的依赖。
	Missing []string `json:"missing,omitempty"`
	// Unhealthy 是观测到但不健康的依赖。
	Unhealthy []string `json:"unhealthy,omitempty"`
	// VersionDrift 是版本与声明不符的依赖。
	VersionDrift []string `json:"version_drift,omitempty"`
	// Unexpected 是观测到但未声明的依赖。
	//
	// 不判失败：多出来的依赖可能无害。但要记下来 ——
	// 「多了一个 redis 连接」可能正是性能变化的来源。
	Unexpected []string `json:"unexpected,omitempty"`
	// FactHash 是观测事实的指纹（落库对账用）。
	FactHash string `json:"fact_hash,omitempty"`
	// Qualified 表示「可继续但资格受限」。
	//
	// 与 Status 分开：Status 回答「能不能跑」，Qualified 回答
	// 「跑出来的结论能不能直接用」。两者正交 ——
	// DRIFTED 与 UNOBSERVED(allow) 都是「能跑但受限」。
	Qualified bool `json:"qualified,omitempty"`
	// UsedDiscoveryBaseline 表示是否用接入时的基线做了补充判断。
	UsedDiscoveryBaseline bool `json:"used_discovery_baseline"`
	// Reason 是给人看的说明。
	Reason string `json:"reason,omitempty"`
}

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
// ★ 本函数只回答「**两侧都有**时是否一致」。没有声明时该怎么判，
// 见 GateDependencies —— 那里的第一格是 UNOBSERVED，而不是这里的
// 第一个 if（`Expected` 为空 ⇒ SKIPPED）。把无声明场景交给本函数，
// 就等于把「没法核对」压缩成「无需核对」。
func ReconcileDependencies(in ReconcileInput) ReconcileOutput {
	out := ReconcileOutput{}

	// 观测事实指纹：无论结论如何都记录 ——
	// 它是「这次实验时依赖长什么样」的唯一证据。
	out.FactHash = LiveFactsHash(in.Live)

	if len(in.Expected) == 0 {
		out.Status = ReconcileSkipped
		out.Reason = "无外部依赖，无需对账"
		return out
	}

	// 无法观测：单独一态，不伪装成 SKIPPED 也不一律阻断
	if !in.Observed {
		if in.AllowUnobserved {
			out.Status = ReconcileUnobserved
			out.Reason = "适配器不支持执行期依赖采集，本次实验**未核对依赖现状**" +
				"（按策略允许继续，但资格受限）"
			out.Qualified = true
		} else {
			out.Status = ReconcileBlocked
			out.Reason = "适配器不支持执行期依赖采集，无法确认依赖是否可用"
		}
		return out
	}

	live := make(map[string]LiveDependencyFact, len(in.Live))
	for _, f := range in.Live {
		live[f.ID] = f
	}

	var missing, unhealthy, versionDrift []string
	for _, id := range sortedCopy(in.Expected) {
		f, ok := live[id]
		if !ok {
			// 执行期没观测到。若接入时观测到过，说明**它下线了** ——
			// 这比「从来没见过」更值得强调。
			if in.DiscoveryBaseline != nil && baselineHas(in.DiscoveryBaseline, id) {
				missing = append(missing, id+"（接入时存在，现已下线）")
				out.UsedDiscoveryBaseline = true
			} else {
				missing = append(missing, id)
			}
			continue
		}
		// 注意：这里读的是 f.Healthy，而不是 f.UnhealthyNow()。
		// 本函数被 17 个测试逐字钉住，语义不改；未探测的事实必须由
		// 调用方（GateDependencies）在进来之前剔除，不能让 NotProbed
		// 的事实落到这里 —— 否则「没探」会被当「不健康」。
		if !f.Healthy {
			unhealthy = append(unhealthy, id)
		}
		if want, ok := in.ExpectedVersions[id]; ok && want != "" && f.Version != "" && want != f.Version {
			versionDrift = append(versionDrift, fmt.Sprintf("%s（期望 %s，实际 %s）", id, want, f.Version))
		}
	}

	// 多出来的（观测到但未声明）
	declared := make(map[string]bool, len(in.Expected))
	for _, id := range in.Expected {
		declared[id] = true
	}
	var unexpected []string
	for _, f := range in.Live {
		if !declared[f.ID] {
			unexpected = append(unexpected, f.ID)
		}
	}

	out.Missing = missing
	out.Unhealthy = unhealthy
	out.VersionDrift = versionDrift
	out.Unexpected = sortedCopy(unexpected)

	switch {
	case len(missing) > 0 || len(unhealthy) > 0:
		out.Status = ReconcileBlocked
		var parts []string
		if len(missing) > 0 {
			parts = append(parts, "缺失 "+strings.Join(missing, ","))
		}
		if len(unhealthy) > 0 {
			parts = append(parts, "不健康 "+strings.Join(unhealthy, ","))
		}
		out.Reason = "依赖不可用：" + strings.Join(parts, "；")
	case len(versionDrift) > 0 || len(unexpected) > 0:
		// 能跑，但条件与声明不符 —— 结论的可比性受损
		out.Status = ReconcileDrifted
		out.Qualified = true
		var parts []string
		if len(versionDrift) > 0 {
			parts = append(parts, "版本漂移 "+strings.Join(versionDrift, ","))
		}
		if len(unexpected) > 0 {
			parts = append(parts, "未声明的依赖 "+strings.Join(unexpected, ","))
		}
		out.Reason = "依赖条件与声明不符（实验可继续，但结论可比性需标注）：" +
			strings.Join(parts, "；")
	default:
		out.Status = ReconcilePassed
		out.Reason = "依赖与声明一致"
	}
	return out
}

// baselineHas 判断接入时的基线里是否有该组件。
func baselineHas(baseline []LiveDependencyFact, id string) bool {
	for _, f := range baseline {
		if f.ID == id {
			return true
		}
	}
	return false
}

// LiveFactsHash 计算观测事实的指纹。
//
// 排序后序列化：观测顺序不构成事实的一部分。
// 不含 ObservedAtMs：时间戳每次都变，会让「同一批事实」算出
// 不同指纹 —— 而指纹的用途正是「判断是不是同一批事实」。
//
// schema 串是 v2（T01 起）：v1 里没有 not_probed，于是
// 「探了且健康」与「没探」会算出同一个指纹 —— 那两种状态排障方向相反，
// 指纹必须能分开它们。改动后旧指纹不再可比，因此升版本号明示，
// 不要在同一版本号下悄悄改变含义。
func LiveFactsHash(facts []LiveDependencyFact) string {
	if len(facts) == 0 {
		return ""
	}
	type entry struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
		Ep   string `json:"endpoint"`
		OK   bool   `json:"healthy"`
		Ver  string `json:"version,omitempty"`
		NP   string `json:"not_probed,omitempty"`
	}
	list := make([]entry, 0, len(facts))
	for _, f := range facts {
		list = append(list, entry{
			ID: f.ID, Kind: f.Kind, Ep: f.Endpoint,
			OK: f.Healthy, Ver: f.Version, NP: f.NotProbed,
		})
	}
	// 排序必须**覆盖全部字段**，不能只按 ID。
	//
	// N8（codex R5 B4）：同一个依赖 ID 可能被观测多次（多实例、多端点，
	// 如 db 的读写两个地址）。只按 ID 排序时，相同 ID 之间的相对顺序
	// 取决于 sort.Slice 的实现细节与输入顺序 —— 同样的两组事实换个
	// 采集顺序就会算出**两个不同的 FactHash**。
	//
	// 后果不是「算错」而是「不稳定」：FactHash 是「这次实验时依赖长什么样」
	// 的唯一证据，同一种状态却有两个指纹，等于让它无法被比对。
	//
	// 按 (ID, Kind, Endpoint, Healthy, Version, NotProbed) 全字段排序后，
	// 指纹只由**事实集合**决定，与采集顺序无关。
	sort.Slice(list, func(i, j int) bool {
		if list[i].ID != list[j].ID {
			return list[i].ID < list[j].ID
		}
		if list[i].Kind != list[j].Kind {
			return list[i].Kind < list[j].Kind
		}
		if list[i].Ep != list[j].Ep {
			return list[i].Ep < list[j].Ep
		}
		if list[i].OK != list[j].OK {
			// false 在前：给一个确定的全序，不依赖字段的语义优先级
			return !list[i].OK
		}
		if list[i].Ver != list[j].Ver {
			return list[i].Ver < list[j].Ver
		}
		return list[i].NP < list[j].NP
	})
	raw, err := json.Marshal(struct {
		Version string  `json:"version"`
		Facts   []entry `json:"facts"`
	}{Version: "rsi-live-deps-v2", Facts: list})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// sortedCopy 返回排序后的副本（不改入参）。
func sortedCopy(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	sort.Strings(out)
	return out
}

// CollectLiveFacts 通过适配器采集执行期依赖事实。
//
// 适配器可选实现 DependencyObserver；不支持时返回 observed=false ——
// 此时对账会判 UNOBSERVED（或严格模式 BLOCKED），而不是假定「一切正常」。
//
// 为什么不能假定正常：假定正常等于把对账变成摆设，
// 而它的用途正是「发现环境在接入后发生了变化」。
//
// observed 的两个来源，优先级从高到低：
//
//  1. 实现了 DependencyObservationReporter ⇒ 用它自报的 Observed。
//     这是唯一能表达「连不上所以不知道」的通道（例如没配集群地址）。
//  2. 只实现了 DependencyObserver ⇒ observed=true。
//     「实现了接口」就是「观测过了」，零事实的含义是「确实没有依赖」。
//     注意这一条**不能**反向理解：纯计算 Adapter 返回空事实是「查过了没有」，
//     不是「没法查」。
func CollectLiveFacts(observer any) ([]LiveDependencyFact, bool) {
	if isNilObserver(observer) {
		return nil, false
	}
	// 先问增强接口：它能把「观测过但没有依赖」与「无法观测」区分开。
	if reporter, ok := observer.(DependencyObservationReporter); ok {
		obs := reporter.ObserveDependencyStatus()
		return normalizeLiveFacts(obs.Facts), obs.Observed
	}
	o, ok := observer.(DependencyObserver)
	if !ok {
		return nil, false
	}
	return normalizeLiveFacts(o.ObserveDependencies()), true
}

// normalizeLiveFacts 把采集结果统一成**非 nil** 切片。
//
// 非 nil 是刻意的：调用方拿到的 slice 若为 nil，len 判断一样是 0，但
// 「采集过、结果为空」与「没采集」在阅读代码时容易混同；统一成空切片
// 让 observed 标志成为唯一的语义来源。
func normalizeLiveFacts(raw []LiveDependencyFact) []LiveDependencyFact {
	facts := make([]LiveDependencyFact, len(raw))
	copy(facts, raw)
	return facts
}

// isNilObserver 判断观察者是否「真的没有」。
//
// 为什么需要它：observer 以 any 传入，一个类型化的 nil 指针（例如
// (*starrocks.Adapter)(nil)）在 interface 里**不等于 nil** —— 类型断言会成功，
// 随后调用方法可能 panic，或者更糟：返回空事实被当成「观测过、确认无依赖」。
// 把这种输入判成 observed=false（不知道），是唯一诚实的处理。
func isNilObserver(observer any) bool {
	if observer == nil {
		return true
	}
	v := reflect.ValueOf(observer)
	switch v.Kind() {
	case reflect.Ptr, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return v.IsNil()
	default:
		return false
	}
}

// ------------------------------------------------------------
// 门禁层（P1-3 §2.1 判定树）
// ------------------------------------------------------------

// GateStatus 是门禁结论。与 ReconcileStatus 分开命名：
//
//	ReconcileStatus 回答「期望与观测是否一致」（五态）；
//	GateStatus      回答「这份数据能不能用」（含无声明场景与未探测场景）。
//
// 两者有重叠的取值（PASSED/DRIFTED/UNOBSERVED/BLOCKED），故意保持**同字面量**：
// 同一事实在两条链路上应该是同一个词，否则汇总报表里会变成两项。
// 但它们是两个类型 —— 把 GateStatus 当 ReconcileStatus 用（或反过来）
// 是编译错误，这正是我们要的：这两件事的判断依据不同。
type GateStatus string

const (
	// GatePassed 表示声明与观测一致（只在**有声明**时可达）。
	GatePassed GateStatus = "PASSED"
	// GateNoDependencies 表示观测确认没有外部依赖（无声明且零事实）。
	//
	// ★ 绝不写成 PASSED：没有声明就没有「一致」可言。判 PASSED 会让报告
	// 显示「依赖对账通过」，而实际上没有任何东西被核对过 —— 审计无法区分
	// 「对过账且一致」与「压根没账可对」。
	GateNoDependencies GateStatus = "NO_DEPENDENCIES"
	// GateLiveHealthy 表示适配器能自证的存活观测全部通过（无声明，建议性）。
	GateLiveHealthy GateStatus = "LIVE_HEALTHY"
	// GateLiveUnhealthy 表示适配器探到了不健康的依赖（无声明，建议性，不剥夺资格）。
	GateLiveUnhealthy GateStatus = "LIVE_UNHEALTHY"
	// GateUnobserved 表示没法核对依赖现状。
	GateUnobserved GateStatus = "UNOBSERVED"
	// GateDrifted 表示与声明不符但依赖基本可用（可比性受损）。
	GateDrifted GateStatus = "DRIFTED"
	// GatePartiallyUnprobed 表示**核对了一部分**，另有部分声明依赖没做探测。
	//
	// 为什么不并入 UNOBSERVED：那会把「一条都没核对」与「核对了一半」压成
	// 同一句话，而两者的结论强度差一个数量级。也不并入 PASSED：剩下的那部分
	// 没人核对过，「一致」不成立。
	//
	// ★ 这一格**不剥夺资格**，理由与 ③ 的不对称完全一样（见
	// QualDependencyPartiallyUnprobed）：同一份观测不能因为「有没有声明」
	// 得出相反的资格结论 —— 声明只该提高置信度，不该让结论变得不利。
	GatePartiallyUnprobed GateStatus = "PARTIALLY_UNPROBED"
	// GateBlocked 表示依赖不可用 —— 环境问题，可重试（测量前就跳过候选）。
	GateBlocked GateStatus = "BLOCKED"
)

// 资格码（与死路径 controlplane/stage_nodes_sampling.go:184,189 逐字复用）。
//
// 为什么字符串要逐字一致：同一事实在两条链路上必须是同一个码，
// 否则汇总报表里会变成两项（同 optimizer/qualification.go 的理由）。
//
// ★ BLOCKED 没有资格码：候选在测量前就被跳过，没有数据，
// 也就没有「这份数据能不能用」可谈。任何「先跑再判 BLOCKED」的写法
// 都是把「跳过」与「资格」两件事混在一起。
const (
	// QualDependencyUnobserved 表示「未核对依赖现状」—— **剥夺资格**。
	QualDependencyUnobserved = "DEPENDENCY_UNOBSERVED"
	// QualDependencyDrifted 表示「与声明不符」—— **剥夺资格**。
	QualDependencyDrifted = "DEPENDENCY_DRIFTED"
	// QualDependencyUnhealthy 表示「探到不健康但未做声明对账」—— **不剥夺**。
	//
	// 无声明时平台无法回答「这个不健康是不是真依赖不健康」：可能真是服务
	// 挂了，也可能端点本身是平台猜的（T01 之前就是这样）。把来源不明的
	// 事实当权威去剥夺资格，就是把缺省值当成事实。
	QualDependencyUnhealthy = "DEPENDENCY_UNHEALTHY"
	// QualDependencyPartiallyUnprobed 表示「声明的一部分依赖没做探测，其余已核对」。
	//
	// ★ 与 QualDependencyUnobserved **必须**区分开，且**不剥夺资格**：
	//
	//	UNOBSERVED          = 一条都没核对 ⇒ 没有可用的核对结论 ⇒ 剥夺
	//	PARTIALLY_UNPROBED  = 核对了一部分，剩余是接线缺口 ⇒ 结论仍可用 ⇒ 不剥夺
	//
	// 更要紧的是**与 ③ 保持一致**：无声明时「探了一部分、其余没探」只加一句
	// 说明（notProbedSuffix），不剥夺。若声明之后同一种观测反而被剥夺，
	// 「声明」就变成了惩罚 —— 而它本该只是提高置信度。
	//
	// ★ 必须在下游的 disqualifyingCodes 里**显式登记为 false**：
	// 未登记的码默认被当成剥夺，漏登记会让「未探测」静默变成「剥夺」且不报错。
	QualDependencyPartiallyUnprobed = "DEPENDENCY_PARTIALLY_UNPROBED"
)

// dependencyQualificationDisqualifies 记录依赖门禁四个码的「是否剥夺评价资格」。
//
// 为什么这里也有一份（optimizer 侧还有一张 disqualifyingCodes）：门禁必须能
// 自己回答「我给出的 Status 与资格码是否自相矛盾」。那条不变量（**Status 不得
// 比 codes 更乐观**）只能在产生结论的地方断言；交给消费者断言就成了
// 「消费者替生产者保证正确性」，两边都会以为对方在管。
//
// 两处必然要一致，因此由测试交叉校验（optimizer 侧
// TestDependencyQualificationRegistryMatchesAdapter 断言逐码相同）——
// 漂移不能靠人记，得靠红测试。
var dependencyQualificationDisqualifies = map[string]bool{
	// 一条都没核对过 ⇒ 没有可用的核对结论。
	QualDependencyUnobserved: true,
	// 环境与声明不符 ⇒ 结论不可比。
	QualDependencyDrifted: true,
	// 核对了一部分、其余是接线缺口 ⇒ 核过的那部分是有效结论。
	QualDependencyPartiallyUnprobed: false,
	// 未做声明对账时探到的不健康 ⇒ 端点来源未经确认，来源不明的事实不能当权威。
	QualDependencyUnhealthy: false,
}

// DependencyQualificationDisqualifies 返回依赖资格码是否**剥夺**评价资格。
//
// 未登记的码按剥夺处理（与 optimizer.IsDisqualifying 同向）：
// 新增码忘登记时，后果应该是「多判」而不是「把未核对的数据放进结论」。
func DependencyQualificationDisqualifies(code string) bool {
	if code == "" {
		return false
	}
	if known, ok := dependencyQualificationDisqualifies[code]; ok {
		return known
	}
	return true
}

// DependencyPolicy 是门禁的策略位。零值 = 宽松（可运行，但如实标注）。
type DependencyPolicy struct {
	// RequireObservable 为 true 时，无法观测直接 BLOCKED。
	//
	// 零值 false = 宽松：判 UNOBSERVED 并带剥夺资格的码（可见但不阻断）。
	//
	// 为什么零值取宽松（与死路径 ReconcileInput.AllowUnobserved 的 false 相反）：
	// 一次接线缺口（某个 Adapter 没实现观测、或某端点没配）若直接 BLOCKED，
	// 后果是「平台什么都不能优化」；而 UNOBSERVED + 剥夺资格是可运行、
	// 可见、可排障的。严格是调用方显式立场，不是缺省立场。
	RequireObservable bool
}

// DependencySnapshot 是门禁的输入：一次观测 + 一侧声明。
//
// Expected 与 Live 必须**同源**（同一个主体声明、同一个主体观测）。
// 一旦把不同主体的事实合池，每一方的事实都会变成对方的 Unexpected，
// 全部实验判 DRIFTED。
type DependencySnapshot struct {
	// Observed 表示适配器是否真的做了执行期采集。
	Observed bool
	// Live 是采集到的事实（可能含 NotProbed 的条目）。
	Live []LiveDependencyFact
	// Expected 是声明的依赖 ID 清单；空 = **未声明**（不是「没有依赖」）。
	Expected []string
	// ExpectedVersions 是声明的版本（可选）。
	//
	// 生产 Adapter **不得**填：它无从知道用户集群在跑哪个版本，
	// 硬编码会变成「每个真实集群都漂移」的假报警源。只供测试用。
	ExpectedVersions map[string]string
	// DiscoveryBaseline 是接入时的观测（生产恒为 nil，见决策文档 §5）。
	DiscoveryBaseline []LiveDependencyFact
	// ProbeScope 说明事实是从哪一侧网络看到的（例如 "control_plane"）。
	//
	// 分布式分发时测量在 worker 上，而门禁探的是控制面的网络路径 ——
	// 这个字段就是那句「依赖现状由控制面视角观测」的机器可读形式。
	ProbeScope string
}

// DependencyVerdict 是门禁结论。
type DependencyVerdict struct {
	// Status 是结论本身。
	Status GateStatus
	// Block 表示**在测量前就该跳过这个候选/本次运行**。
	// 与 Status 分离：Block 是「别测了」，Status 是「测出来的数能不能用」。
	Block bool
	// QualificationCodes 是要挂到候选上的资格码（Block 时恒为空）。
	QualificationCodes []string
	// Missing / Unhealthy / VersionDrift / Unexpected 对齐五态的四类差异。
	Missing      []string
	Unhealthy    []string
	VersionDrift []string
	Unexpected   []string
	// NotProbed 是**没探到**（不是不健康）的依赖 ID。
	//
	// 单独一列而不是并进 Unhealthy：两者的处置相反 —— 不健康是环境问题，
	// 未探测是接线缺口。合成一列会让「配了没通」和「压根没配」在下游
	// 长得一模一样。
	NotProbed []string
	// NotProbedNotes 是 NotProbed 的**说明文字**（形如 "starrocks-be：STARROCKS_BE_HTTP 未配置…"）。
	//
	// 为什么不能只留 ID：未探测的唯一可行动信息是「缺哪个配置」，
	// 而那句话只存在于事实的 NotProbed 字段里。只把 ID 传下去，用户
	// 看到的会是「starrocks-be 未探测」—— 然后他不知道该设哪个环境变量。
	// 事件文案要原样输出本字段。
	NotProbedNotes []string
	// FactHash 是观测事实指纹（含 NotProbed，见 LiveFactsHash 的 v2 说明）。
	FactHash string
	// ProbeScope 原样带出，供事件文案标注观测视角。
	ProbeScope string
	// Reason 是给人看的说明。
	Reason string
}

// ProbeScopeControlPlane 说明依赖事实是从**控制面进程**的网络视角观测的。
//
// 为什么是常量而不是 `DependencySnapshot.ProbeScope` 的入参：
//
//	门禁**永远**在控制面进程里跑 —— 即使分布式分发把测量放到 worker 上，
//	依赖门禁仍在控制面执行。一旦允许调用方传入，调用方就能声称 "worker"，
//	而那句话**无法被证伪**：没有任何事实能反驳它。
//
// 将来真要做 worker 侧探测，必须同时处理「分发请求不携带执行环境」
// （optimizer/engine.go 的分发分支），届时再加参数；在那之前，这里的取值
// 是唯一诚实的答案。
const ProbeScopeControlPlane = "control_plane"

// SnapshotDependencies 构造一次门禁输入：Adapter 的声明（期望侧）+ 执行期观测（事实侧）。
//
// # 为什么这个函数在 adapter 而不是 optimizer
//
// 与 P0-2 严格同构：`adapter.AssessRollback` 产结论、`optimizer.RollbackQualifications`
// 只做翻译。P1-3 对称——`SnapshotDependencies` + `GateDependencies` 在 adapter 产结论，
// `optimizer.DependencyQualifications` 只翻译 + 接线。判定层拆成一半在 adapter、
// 一半在 optimizer，下一个人问"为什么"时答案会是"当时没想清"。
//
// 另外 `Dependencies → Expected` 的映射必须贴着字段定义，否则字段改了映射不知道 ——
// 与「声明侧与观测侧共用 ID 常量」是同一条理由：让漂移**写不出来**。
//
// # 两条边界（各有测试，见 dependency_gate_e2e_test.go / dependency_snapshot_e2e_test.go）
//
// ① `Describe()` 可能返回 nil（或 Adapter 本身是 typed nil）⇒ `Expected` 为空，
// 但**仍然要采集事实**。nil 的含义是「未声明」，不是「没有依赖」，也不是「没法观测」：
//
//	不采集 ⇒ 8 个纯计算 Adapter 会从 NO_DEPENDENCIES 变成 UNOBSERVED（凭空多出一堆剥夺）；
//	当成没有依赖 ⇒ 领域 Adapter 的零事实会被误读成「确认没有外部依赖」。
//
// ② `Observed` 只取 `CollectLiveFacts` 的返回值，**不从 manifest 推**。
// 「有没有声明」与「能不能观测」是两条独立的事实，任何一方都推不出另一方。
//
// 若 `Observed` 从「有声明」推出，一个「声明了依赖但不可观测」的 Adapter 会被读成
// 「观测过、事实为零」⇒ 全部声明依赖判 Missing ⇒ BLOCKED（假环境故障），
// 而不是正确的 UNOBSERVED（能力缺失）。排障方向会从「这个 Adapter 没实现观测」
// 偏到「集群挂了」，而且会反复重试。这是 `TestSnapshotDeclaredWithoutObserverIsUnobservedNotBlocked`
// 的另一面 —— 两条边界其实是同一件事的两个入口。
//
// # 关于两次 isNilObserver 的分工（别把它们混成一次）
//
//	CollectLiveFacts 内部那次 → 决定 `Observed`（**语义**判断：typed nil 不可观测）
//	本函数里这次         → 防止 `a.Describe()` 在 nil 接收者上 panic（**内存安全**）
//
// 两处目的不同，所以早退时返回的是**已填好 Observed 与 ProbeScope 的 snapshot**，
// 不是零值结构体：零值会把 ProbeScope 丢掉（Observed 对 typed nil 恰好也是 false，
// 但那是「碰巧对」，不能依赖）。
func SnapshotDependencies(a Adapter) DependencySnapshot {
	// CollectLiveFacts 内部已处理 nil 与 typed nil（isNilObserver）。
	live, observed := CollectLiveFacts(a)
	snap := DependencySnapshot{
		Observed:   observed,
		Live:       live,
		ProbeScope: ProbeScopeControlPlane,
	}
	if isNilObserver(a) {
		// typed nil 不能调 Describe()：会 panic，或者更糟——返回零值 manifest
		// 被当成「声明过、清单为空」。
		return snap
	}
	if m := a.Describe(); m != nil {
		// 拷贝而不是别名：这是本仓库对「不持有调用方引用」的成文规矩，两侧必须对称 ——
		// Live 侧已经拷贝过（normalizeLiveFacts）、pinned practical effects 也深拷贝过
		// （「引擎不该持有调用方的引用」）。Expected 若直接引用 m.Dependencies，
		// 就是同一条规矩只守了一半。
		//
		// 后果是那种「在数据上看不出来」的污染：判定链上任何原地排序/去重都会改到
		// Adapter 的共享 manifest，而报告完全正常。
		//
		// append 到 nil 会把「空切片」归一成 nil，正好与「nil/空 = 未声明」一致。
		snap.Expected = append([]string(nil), m.Dependencies...)
	}
	return snap
}

// GateDependencies 是判定树的**唯一实现**（P1-3 §2.1）。顺序不可调换。
//
//	①  !Observed                        ⇒ UNOBSERVED（剥夺资格）
//	①' !Observed && RequireObservable   ⇒ BLOCKED（跳过）
//	②  Observed && 无声明 && 零事实      ⇒ NO_DEPENDENCIES（不写 PASSED）
//	③  Observed && 无声明 && 有事实      ⇒ LIVE_HEALTHY / LIVE_UNHEALTHY（建议性）
//	④  Observed && 有声明                ⇒ 委托五态；若声明里有未探测项：
//	    核对了一部分 ⇒ PARTIALLY_UNPROBED（不剥夺）
//	    一条都没核对 ⇒ UNOBSERVED（剥夺）
//
// 每条顺序都有理由，尤其 ① 必须在 ②③④ 之前：把「没法观测」放到任何一格
// 之后，都会被那一格解释成「观测了什么」——而它什么都没观测。
//
// ④ 里的那两格见 gateWithDeclaration 的说明：不对称是有意的，
// 与 ③ 保持一致 —— 声明只提高置信度，不该让同一份观测变得更不利。
func GateDependencies(cur DependencySnapshot, policy DependencyPolicy) DependencyVerdict {
	v := DependencyVerdict{
		FactHash:   LiveFactsHash(cur.Live),
		ProbeScope: cur.ProbeScope,
	}

	// ① / ①'：没法观测。**没有结论 ≠ 一切正常**。
	if !cur.Observed {
		unobserved := DependencyVerdict{
			Status:             GateUnobserved,
			QualificationCodes: []string{QualDependencyUnobserved},
			FactHash:           v.FactHash,
			ProbeScope:         v.ProbeScope,
			Reason: "适配器无法完成执行期依赖采集，本次实验**未核对依赖现状**" +
				"（按策略继续执行，但资格受限）",
		}
		if policy.RequireObservable {
			unobserved.Status = GateBlocked
			unobserved.Block = true
			// BLOCKED 不挂资格：没有数据可谈「数据能不能用」。
			unobserved.QualificationCodes = nil
			unobserved.Reason = "适配器无法完成执行期依赖采集，而策略要求依赖必须可观测"
		}
		return unobserved
	}

	if len(cur.Expected) == 0 {
		return gateWithoutDeclaration(cur, policy, v)
	}
	return gateWithDeclaration(cur, policy, v)
}

// gateWithoutDeclaration 处理 ② ③：**没有声明**时的判定。
//
// 这两个分支只报适配器能自证的事，不做任何「一致」判断 ——
// 一致是两侧的事，只有一侧时判「一致」等于自己给自己盖章。
func gateWithoutDeclaration(
	cur DependencySnapshot, policy DependencyPolicy, v DependencyVerdict,
) DependencyVerdict {
	probed, notProbed, notes := splitByProbed(cur.Live)
	v.NotProbed = dedupeSorted(notProbed)
	v.NotProbedNotes = dedupeSorted(notes)

	// ② 观测确认没有依赖。
	//
	// 注意判据是 len(cur.Live)==0（整体零事实），不是 len(probed)==0：
	// 有未探测条目说明「有依赖但没探」，那是 ③ 的第三种子情况，不是「没有依赖」。
	if len(cur.Live) == 0 {
		v.Status = GateNoDependencies
		v.Reason = "观测确认该能力没有外部依赖（**未做声明**，因此不判「一致」）"
		return v
	}

	// ③ 第三种子情况：有事实，但没有一条来自真实探测。
	//
	// 理论上不该出现（领域 Adapter 在完全没配置时自报 Observed=false），
	// 但它是「两次撒谎」之间唯一诚实的落点：判 LIVE_HEALTHY 是无根据的
	// 好消息，判 LIVE_UNHEALTHY 是把「没探」栽成环境故障。
	if len(probed) == 0 {
		v.Status = GateUnobserved
		v.QualificationCodes = []string{QualDependencyUnobserved}
		v.Reason = "观测结果中没有任何一条来自真实探测（端点均未配置），不判健康与否"
		if policy.RequireObservable {
			v.Status = GateBlocked
			v.Block = true
			v.QualificationCodes = nil
			v.Reason = "策略要求依赖必须可观测，而本次没有任何一条事实来自真实探测"
		}
		return v
	}

	// ③ 只对**探过**的事实判健康。未探测的条目既不进 Unhealthy，
	// 也不被当成健康的证据。
	var unhealthy []string
	for _, f := range probed {
		if f.UnhealthyNow() {
			unhealthy = append(unhealthy, f.ID)
		}
	}
	v.Unhealthy = dedupeSorted(unhealthy)

	if len(unhealthy) > 0 {
		v.Status = GateLiveUnhealthy
		// 建议性：不剥夺资格（见 QualDependencyUnhealthy 的说明）。
		v.QualificationCodes = []string{QualDependencyUnhealthy}
		v.Reason = "观测到不健康的依赖：" + strings.Join(v.Unhealthy, ",") +
			"（**未做声明对账**，端点来源未经声明确认，此结论只作建议，不剥夺资格）"
	} else {
		v.Status = GateLiveHealthy
		v.Reason = fmt.Sprintf("已探测的 %d 项外部依赖均存活（**未做声明**，此结论只作建议）", len(probed))
	}
	v.Reason += notProbedSuffix(v.NotProbed)
	return v
}

// gateWithDeclaration 处理 ④：两侧齐全，委托五态判定。
//
// 与 ReconcileDependencies 的区别只有一处，但很关键：**未探测的事实必须先剔除**。
// 它们在结构上「有事实」，在语义上「没有结论」；若原样传进去，
// ReconcileInput.Live 的 `!f.Healthy` 会把它们记成 Unhealthy ⇒ BLOCKED，
// 于是「没配某个环境变量」就被判成「集群挂了」。
func gateWithDeclaration(
	cur DependencySnapshot, policy DependencyPolicy, v DependencyVerdict,
) DependencyVerdict {
	probed, notProbedFacts, notes := splitByProbed(cur.Live)
	v.NotProbed = dedupeSorted(notProbedFacts)
	v.NotProbedNotes = dedupeSorted(notes)

	declared := make(map[string]bool, len(cur.Expected))
	for _, id := range cur.Expected {
		declared[id] = true
	}

	// 只有未探测事实的**已声明**依赖：声明了却没核对。
	// 与「缺失」区分：缺失是「观测过、确实不在」，未探测是「没去看」。
	var unverified []string
	unverifiedSet := make(map[string]bool, len(cur.Expected))
	for _, f := range cur.Live {
		if f.Probed() || !declared[f.ID] || unverifiedSet[f.ID] {
			continue
		}
		unverifiedSet[f.ID] = true
		unverified = append(unverified, f.ID)
	}
	v.NotProbed = dedupeSorted(append(v.NotProbed, unverified...))

	// 未探测的已声明依赖不参与五态比对（它俩不是「一致/不一致」，是「不知道」）。
	comparable := make([]string, 0, len(cur.Expected))
	for _, id := range cur.Expected {
		if unverifiedSet[id] {
			continue
		}
		comparable = append(comparable, id)
	}

	// Observed=true，AllowUnobserved 这一位在本调用里不起作用；
	// 传严格值让「如果将来有人把 Observed 改回 false，行为是明面上的」。
	rc := ReconcileDependencies(ReconcileInput{
		Expected:          comparable,
		ExpectedVersions:  cur.ExpectedVersions,
		Live:              probed,
		DiscoveryBaseline: cur.DiscoveryBaseline,
		Observed:          true,
		AllowUnobserved:   false,
	})

	v.Missing = rc.Missing
	v.Unhealthy = rc.Unhealthy
	v.VersionDrift = rc.VersionDrift
	v.Unexpected = rc.Unexpected

	switch rc.Status {
	case ReconcilePassed:
		v.Status = GatePassed
		v.Reason = rc.Reason
	case ReconcileSkipped:
		// 决策文档 §2.4 的映射：SKIPPED ⇒ NO_DEPENDENCIES（不是 PASSED）。
		//
		// ★ 本支**只提供 reason**：它只在「可比对集合为空」时可达（声明项全部
		// 未探测），随后必然被下面的未探测格改写。也就是说
		// **`NO_DEPENDENCIES` 不可能从本函数返回**（有声明就没有「没有依赖」可言）。
		// 下游不要照着这一支写「④ 也可能没有依赖」的判断 ——
		// TestGateDispatchBoundaries 把这条边界钉成了断言。
		v.Status = GateNoDependencies
		v.Reason = rc.Reason
	case ReconcileDrifted:
		v.Status = GateDrifted
		v.QualificationCodes = []string{QualDependencyDrifted}
		v.Reason = rc.Reason
	case ReconcileUnobserved:
		// 本分支不可达（Observed 恒为 true），保留以防将来放宽。
		v.Status = GateUnobserved
		v.QualificationCodes = []string{QualDependencyUnobserved}
		v.Reason = rc.Reason
	default:
		// BLOCKED：依赖不可用是环境问题，可重试。
		// 由门禁在**测量前**决定跳过；不挂资格码。
		v.Status = GateBlocked
		v.Block = true
		v.QualificationCodes = nil
		v.Reason = rc.Reason
	}

	// 声明了却没核对 ⇒ 「一致」不成立。处置按**可比对集合是否为空**分两格：
	//
	//	comparable 非空（核对了一部分）⇒ PARTIALLY_UNPROBED，**不剥夺**
	//	comparable 为空（一条都没核对）⇒ UNOBSERVED，剥夺
	//
	// 为什么部分未探测不剥夺：
	//
	//	① 无声明时（③）「探了一部分、其余没探」本来就不剥夺（notProbedSuffix
	//	   只加一句说明）。同一份观测不能因为「有没有声明」得出相反的资格
	//	   结论 —— 声明只该提高置信度，不该让结论变得不利。
	//	② 不升级成 BLOCKED：一次接线缺口（某端点没配）若直接阻断，
	//	   后果是「平台什么都不能优化」，那是功能不可执行，不是安全降级。
	//	③ 也不留 PASSED：剩下的那部分没人核对过，盖章就是撒谎。
	//
	// 已经 DRIFTED 的保留漂移结论（漂移是硬事实且剥夺资格，比"部分未核对"
	// 更强）；此时两个码都挂，报告里能同时看到两类问题。
	if len(unverified) > 0 && !v.Block {
		allUnprobed := len(comparable) == 0
		switch {
		case allUnprobed:
			v.Status = GateUnobserved
			v.QualificationCodes = dedupeSorted(append(
				v.QualificationCodes, QualDependencyUnobserved))
			v.Reason += fmt.Sprintf("；声明的依赖**全部未做探测**（%s），本次未核对",
				strings.Join(dedupeSorted(unverified), ","))
		case v.Status == GateDrifted:
			// 漂移优先，但「部分未核对」也要说出来。
			v.QualificationCodes = dedupeSorted(append(
				v.QualificationCodes, QualDependencyPartiallyUnprobed))
			v.Reason += fmt.Sprintf("；另有 %d 条已声明依赖未做探测（%s）",
				len(unverified), strings.Join(dedupeSorted(unverified), ","))
		default:
			v.Status = GatePartiallyUnprobed
			v.QualificationCodes = dedupeSorted(append(
				v.QualificationCodes, QualDependencyPartiallyUnprobed))
			// 本格必然 rc==PASSED（DRIFTED/BLOCKED 各自在上面分行处理），
			// 所以「核对的那部分」是**已确认一致**的。必须写出来：
			// 只说「另有 M 条未探测」会让读者以为核对的那部分也有问题。
			v.Reason = fmt.Sprintf("已核对的 %d 条声明依赖均健康；另有 %d 条**未做探测**（%s）",
				len(comparable), len(unverified), strings.Join(dedupeSorted(unverified), ","))
		}
	}
	// v.Block 为真时（真的缺/不健康）优先保留环境问题的结论：
	// 已经确定「起不来」的时候，「还有一项没探」不是更要紧的信息。
	if policy.RequireObservable && len(unverified) > 0 && !v.Block {
		// 严格模式下「有声明却没核对」同样不可接受（与 ① / ③ 同一个开关）。
		v.Status = GateBlocked
		v.Block = true
		v.QualificationCodes = nil
		// ★ 追加而不是替换：rc==DRIFTED 时 v.Reason 是漂移的原文案，
		// 替换掉它会让「为什么被跳过」只剩一半原因 —— 机器可读字段还在，
		// 但读事件的人再也看不到「是漂移导致的」。
		v.Reason += "；策略要求声明的依赖必须全部可观测，而有 " +
			strings.Join(dedupeSorted(unverified), ",") + " 未做探测"
	}
	return v
}

// splitByProbed 把事实分成「探过的」与「没探的」两组，并保留没探的原因。
//
// 三个返回值都不能丢：probed 是判定依据，notProbed 是报告里「未探测」那一栏，
// notes 是用户唯一能据以自救的信息（缺哪个配置）。
func splitByProbed(
	facts []LiveDependencyFact,
) (probed []LiveDependencyFact, notProbed, notes []string) {
	probedFacts := make([]LiveDependencyFact, 0, len(facts))
	notProbed = make([]string, 0, len(facts))
	notes = make([]string, 0, len(facts))
	for _, f := range facts {
		if f.Probed() {
			probedFacts = append(probedFacts, f)
			continue
		}
		notProbed = append(notProbed, f.ID)
		notes = append(notes, f.ID+"："+f.NotProbed)
	}
	return probedFacts, notProbed, notes
}

// dedupeSorted 去重并排序（报告里同一 ID 只该出现一次）。
func dedupeSorted(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// notProbedSuffix 生成「另有未探测项」的说明片段。
//
// 为什么必须说出来：结论是 LIVE_HEALTHY 时，报告读者会以为「依赖都好」。
// 未探测的条目恰恰是「不知道」的那部分，不说出来就是把一个好消息
// 说得比事实更满。
func notProbedSuffix(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return "；另有未探测项：" + strings.Join(ids, ",") + "（端点未配置或无法确定，未做探测）"
}

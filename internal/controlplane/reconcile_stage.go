package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ④-5d 的**执行期依赖对账**（节点 13）。
//
// 依据：codex 报告 04 的 E1 判断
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
// 与 Discovery 的 DependencyFact 分开命名：两者来源不同、
// 时序不同，混用会让「这条是接入时采的还是执行时采的」无从分辨，
// 而它们的可信度完全不同。
//
// 结构本身定义在 internal/adapter（实现方所在包），这里是**类型别名**：
//
//	接口与事实结构都由 Adapter 实现/产生，若定义在控制面，Adapter 就要
//	import controlplane 才能声明实现 —— 而 controlplane 已 import adapter，
//	那是循环依赖，只能退化成鸭子类型断言（漏实现到运行期才知道）。
//	别名保证控制面现有调用点（字面量构造、字段访问）逐字节不变。
type LiveDependencyFact = adapter.LiveDependencyFact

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
func ReconcileDependencies(in ReconcileInput) ReconcileOutput {
	out := ReconcileOutput{}

	// 观测事实指纹：无论结论如何都记录 ——
	// 它是「这次实验时依赖长什么样」的唯一证据。
	out.FactHash = liveFactsHash(in.Live)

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

// liveFactsHash 计算观测事实的指纹。
//
// 排序后序列化：观测顺序不构成事实的一部分。
// 不含 ObservedAtMs：时间戳每次都变，会让「同一批事实」算出
// 不同指纹 —— 而指纹的用途正是「判断是不是同一批事实」。
func liveFactsHash(facts []LiveDependencyFact) string {
	if len(facts) == 0 {
		return ""
	}
	type entry struct {
		ID     string `json:"id"`
		Kind   string `json:"kind"`
		Ep     string `json:"endpoint"`
		OK     bool   `json:"healthy"`
		Ver    string `json:"version,omitempty"`
	}
	list := make([]entry, 0, len(facts))
	for _, f := range facts {
		list = append(list, entry{ID: f.ID, Kind: f.Kind, Ep: f.Endpoint, OK: f.Healthy, Ver: f.Version})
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
	// 按 (ID, Kind, Endpoint, Healthy, Version) 全字段排序后，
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
		return list[i].Ver < list[j].Ver
	})
	raw, err := json.Marshal(struct {
		Version string  `json:"version"`
		Facts   []entry `json:"facts"`
	}{Version: "rsi-live-deps-v1", Facts: list})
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
// 适配器可选实现 adapter.DependencyObserver；不支持时返回 observed=false ——
// 此时对账会判 UNOBSERVED（或严格模式 BLOCKED），而不是假定「一切正常」。
//
// 为什么不能假定正常：假定正常等于把对账变成摆设，
// 而它的用途正是「发现环境在接入后发生了变化」。
//
// observed 的两个来源，优先级从高到低：
//
//  1. 实现了 adapter.DependencyObservationReporter ⇒ 用它自报的 Observed。
//     这是唯一能表达「连不上所以不知道」的通道（例如 StarRocks 没配 DSN）。
//  2. 只实现了 adapter.DependencyObserver ⇒ observed=true。
//     「实现了接口」就是「观测过了」，零事实的含义是「确实没有依赖」。
//     注意这一条**不能**反向理解：纯计算 Adapter 返回空事实是「查过了没有」，
//     不是「没法查」。
func CollectLiveFacts(observer any) ([]LiveDependencyFact, bool) {
	if isNilObserver(observer) {
		return nil, false
	}
	// 先问增强接口：它能把「观测过但没有依赖」与「无法观测」区分开。
	if reporter, ok := observer.(adapter.DependencyObservationReporter); ok {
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

// DependencyObserver 是执行期依赖采集能力（最小接口）。
//
// 定义在 internal/adapter（实现方所在包），这里只是别名 —— 详见
// adapter/dependency.go 里「为什么接口定义在实现方」的说明。
type DependencyObserver = adapter.DependencyObserver

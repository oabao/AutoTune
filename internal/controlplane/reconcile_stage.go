package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
type LiveDependencyFact struct {
	// ID 是组件标识。
	ID string `json:"id"`
	// Kind 是观测方式（tcp / process / http / ...）。
	Kind string `json:"kind"`
	// Endpoint 是观测端点（地址、端口、PID）。
	Endpoint string `json:"endpoint"`
	// Healthy 表示观测时是否健康。
	//
	// 与「存在」分开：进程在但无响应、端口开着但拒绝服务
	// 都是「存在但不健康」，判成健康会让实验在不稳定依赖上跑。
	Healthy bool `json:"healthy"`
	// Version 是观测到的版本（可选，用于判断「换版了」）。
	Version string `json:"version,omitempty"`
	// ObservedAtMs 是观测时刻。
	ObservedAtMs int64 `json:"observed_at_ms"`
}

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
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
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
// 适配器可选实现 DependencyObserver；不支持时返回空 ——
// 此时对账会判「缺失」（若期望非空），而不是假定「一切正常」。
//
// 为什么不能假定正常：假定正常等于把对账变成摆设，
// 而它的用途正是「发现环境在接入后发生了变化」。
func CollectLiveFacts(observer any) ([]LiveDependencyFact, bool) {
	o, ok := observer.(DependencyObserver)
	if !ok || o == nil {
		return nil, false
	}
	raw := o.ObserveDependencies()
	facts := make([]LiveDependencyFact, 0, len(raw))
	for _, f := range raw {
		facts = append(facts, LiveDependencyFact{
			ID:           f.ID,
			Kind:         f.Kind,
			Endpoint:     f.Endpoint,
			Healthy:      f.Healthy,
			Version:      f.Version,
			ObservedAtMs: f.ObservedAtMs,
		})
	}
	return facts, true
}

// DependencyObserver 是执行期依赖采集能力（最小接口）。
type DependencyObserver interface {
	ObserveDependencies() []LiveDependencyFact
}

// 让编译器确认 adapter 包被引用（Context 用于将来的采集上下文）。
var _ = adapter.LifecycleModeNone

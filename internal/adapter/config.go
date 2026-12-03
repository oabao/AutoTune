package adapter

import (
	"encoding/json"
	"fmt"
	"sort"
)

// 本文件是「候选配置合并」的唯一实现，供所有适配器的 ApplyConfiguration 调用。
//
// # 为什么必须收口到一个函数（真实事故）
//
// 历史实现里，每个适配器的 ApplyConfiguration 都是这段：
//
//	for k, v := range cfg {
//		ctx.Configuration[k] = v      // ← 原地改共享 map
//	}
//
// `ctx.Configuration` 在整轮任务里被**所有环节共享**：基线、每一个候选、源码优化的
// worktree 副本、规则化引擎的每一次 apply。原地改的后果有两层：
//
//  1. **别名污染**：任何持有同一个 map 引用的地方（回放快照之外的读者、复制出来的 ctx）
//     都会看到后面的候选写进去的值；
//  2. **累积污染**：下一个候选是在「上一个候选改过的 map」上继续 merge，于是
//     「未指定的参数保持程序当前值」这条语义被悄悄改成了「保持上一个候选的值」。
//
// 两层叠加的效果在源码优化上最致命：worktree 副本继承的是**最后一个参数候选**的配置，
// 却拿去和「原始配置测出来的基线」比较 ⇒ 收益被高估。这个错误极隐蔽 ——
// 指标有数、候选标 PROMISING、事件流完整，只有追问「这个收益是谁带来的」时才暴露。
//
// 因此这里只做一件事：**合并不改入参，产出新 map**。调用方（适配器）把它写回自己的
// ctx 字段即可；跨候选的「回到原始配置」由上层负责（它才是原始配置的持有者，见
// agent.Run 的 baselineConfig）。

// ApplyConfig 把 cfg 合并进 ctx.Configuration，**不修改 ctx 当前持有的旧 map**。
//
// 语义与历史实现保持一致（cfg 覆盖同名键、未提到的键保持原值），差别只有一条：
// 合并结果写进一个全新的 map 并赋给 ctx.Configuration。
//
// 为什么不做成「返回新 Context」：接口 `Adapter.ApplyConfiguration` 的签名是返回
// `(*Result, error)`，要返回新 Context 就得改 SDK 接口 + 9 个适配器 + 全部调用点
// （含 worker 侧执行体）。而「换掉 ctx 里的 map 对象」已经能消除别名污染，
// 改动面小一个数量级，语义收益相同；累积污染的根在「合并基座」，由上层重置解决。
func ApplyConfig(ctx *Context, cfg map[string]interface{}) {
	if ctx == nil {
		return
	}
	merged := CloneConfiguration(ctx.Configuration)
	for k, v := range cfg {
		// 值也要深拷贝：候选配置可能被上层持久化 / 复用，适配器后续若改到嵌套值，
		// 会反向污染候选记录本身（表现为「报告里的配置和实际跑的不一样」）。
		merged[k] = cloneConfigValue(v)
	}
	ctx.Configuration = merged
}

// CloneConfiguration 深拷贝一份配置 map（nil 返回空 map，便于直接写入）。
//
// 深拷贝而不是浅拷贝：配置值可能是 map / slice（例如环境变量表、参数组），
// 浅拷贝会让两份配置共享同一份嵌套数据，抵消本文件存在的意义。
func CloneConfiguration(src map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(src)+1)
	for k, v := range src {
		out[k] = cloneConfigValue(v)
	}
	return out
}

// cloneConfigValue 递归复制配置值（支持 map[string]interface{} / []interface{} / []string）。
//
// 只覆盖配置里真实会出现的容器类型，其余（数字/字符串/布尔/nil）按值复制即可。
// 不追求「万能深拷贝」：为不存在的类型写反射分支只会增加不可测的代码。
func cloneConfigValue(v interface{}) interface{} {
	switch val := v.(type) {
	case nil:
		return nil
	case map[string]interface{}:
		return CloneConfiguration(val)
	case []interface{}:
		out := make([]interface{}, len(val))
		for i := range val {
			out[i] = cloneConfigValue(val[i])
		}
		return out
	case []string:
		out := make([]string, len(val))
		copy(out, val)
		return out
	default:
		return v
	}
}

// DiffConfiguration 比较两份配置，返回不一致项的说明（空表示逐字段相同）。
//
// 存在意义是「让污染可见」：源码优化的压测口径必须与基线完全一致，而这件事此前
// 没有任何断言，只能靠人肉发现。有了它，调用点可以在压测前直接拦下不一致的上下文。
//
// 比较方式：两侧都先归一化成 JSON（键有序、数字统一为 float64 语义）再逐字段比对。
// 直接用 reflect.DeepEqual 会踩类型坑 —— 同一个配置从 JSON 读出来是 float64、
// 代码里写成 int，值相等但类型不等，会被误判成「不一致」。
func DiffConfiguration(baseline, current map[string]interface{}) []string {
	var diffs []string
	keys := make(map[string]struct{}, len(baseline)+len(current))
	for k := range baseline {
		keys[k] = struct{}{}
	}
	for k := range current {
		keys[k] = struct{}{}
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	for _, k := range sorted {
		bv, bok := baseline[k]
		cv, cok := current[k]
		switch {
		case bok && !cok:
			diffs = append(diffs, fmt.Sprintf("%s 缺失（基线为 %s）", k, jsonOf(bv)))
		case !bok && cok:
			diffs = append(diffs, fmt.Sprintf("%s 多出（值为 %s）", k, jsonOf(cv)))
		default:
			if jsonOf(bv) != jsonOf(cv) {
				diffs = append(diffs, fmt.Sprintf("%s 不一致（基线 %s → 当前 %s）", k, jsonOf(bv), jsonOf(cv)))
			}
		}
	}
	return diffs
}

// jsonOf 把配置值归一化成可比较的 JSON 文本（失败时退回 %v，保证不 panic）。
func jsonOf(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// ResetConfiguration 把 ctx.Configuration 恢复成 base 的深拷贝。
//
// 每个候选开始前必须调用它：候选配置是「相对**程序原始状态**的一组覆盖」，
// 而不是「相对上一个候选的增量」。没有这一步，第二个候选就在第一个候选改过的 map 上
// 继续合并，「未指定 = 保持程序当前值」会悄悄变成「保持上一个候选的值」——
// 候选之间的差异被稀释，回归判定与改善率都会失真。
//
// base 通常是任务开始时拍下的快照（agent.Run / optimizer.Engine.Run 的 baselineConfig）。
func ResetConfiguration(ctx *Context, base map[string]interface{}) {
	if ctx == nil {
		return
	}
	ctx.Configuration = CloneConfiguration(base)
}

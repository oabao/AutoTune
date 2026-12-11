package adapter

import (
	"encoding/json"
	"fmt"
	"slices"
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

// CanonicalConfigJSON 是 jsonOf 的导出形式，供 agent 等上层计算配置哈希。
//
// 为什么导出而不是让上层自己 json.Marshal：跨存储形态的归一化规则只能有一份。
// 配置从 DB 读出来数值是 float64，从代码写进去可能是 int；两边各自实现一遍，
// 迟早会漂成「同一份配置算出两个哈希」，于是续跑被误拒（或更糟：该拒的没拒）。
func CanonicalConfigJSON(cfg map[string]interface{}) string {
	return jsonOf(cfg)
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

// CloneBuildSpec 深拷贝一份构建契约（nil 返回 nil）。
//
// # 为什么 ctx.Build 必须拷贝才能交给任务（埋雷，不是已发生的 bug）
//
// controlplane.Registry.Context 历史上直接把注册表里的 *BuildSpec 交给任务 ctx：
//
//	return &adapter.Context{ Build: r.buildSpecs[programID], Environments: p.Environments }
//
// 目前全仓没有任何地方写 ctx.Build.<字段>，所以还没有出错。但这个指针**指回注册表本身** ——
// 只要将来有人为了「给这一个任务单独调超时/加环境」写一句
//
//	ctx.Build.BuildTimeoutSeconds = 120
//
// 就会**永久改掉注册表**：之后该程序的所有任务都用被改过的契约，重启后若被持久化则更久。
// 这类 bug 极难排查（只有某些任务表现异常，且「重启就好了」的直觉是错的）。
//
// 拷贝成本可以忽略（一个结构体 + 一个 slice + 一个 map），所以直接拷贝，
// 把「注册表对象只读」这条约束交给类型系统保证，而不是靠人记得。
func CloneBuildSpec(spec *BuildSpec) *BuildSpec {
	if spec == nil {
		return nil
	}
	cp := *spec // 其余字段都是 string / int，值拷贝即可
	cp.Env = CloneEnvironment(spec.Env)
	if spec.Checks != nil {
		cp.Checks = make([]CorrectnessCheck, len(spec.Checks))
		copy(cp.Checks, spec.Checks)
		for i, check := range spec.Checks {
			cp.Checks[i].Rules = slices.Clone(check.Rules)
		}
	}
	return &cp
}

// CloneEnvironments 深拷贝一份程序环境声明（nil 返回 nil）。
//
// 与 CloneBuildSpec 同一理由：Registry.Context 把 p.Environments 的指针直接交给任务，
// 而 ProgramEnvironments 内部还有三个 *Environment，修改任何一个子字段都会回写注册表。
// 典型触发：某个任务想单独给 runtime 加一个环境变量 → ctx.Environments.Runtime.Env["X"]=...
// → 该程序后续所有任务都带上这个变量。
func CloneEnvironments(envs *ProgramEnvironments) *ProgramEnvironments {
	if envs == nil {
		return nil
	}
	return &ProgramEnvironments{
		Build:   CloneEnvironment(envs.Build),
		Runtime: CloneEnvironment(envs.Runtime),
		Client:  CloneEnvironment(envs.Client),
	}
}

// CloneEnvironment 深拷贝一份环境声明（nil 返回 nil）。
//
// Mounts 与 Env 必须逐元素复制：它们是 slice / map，浅拷贝会让两份 Environment
// 共享同一份底层数组 / 哈希表，加了挂载或环境变量会同时出现在两边。
func CloneEnvironment(env *Environment) *Environment {
	if env == nil {
		return nil
	}
	cp := *env // Kind / Image / WorkDir / CPULimit / MemLimitMB / Network / Host 都是值类型
	if env.Mounts != nil {
		cp.Mounts = make([]EnvMount, len(env.Mounts))
		copy(cp.Mounts, env.Mounts)
	}
	if env.Env != nil {
		cp.Env = make(map[string]string, len(env.Env))
		for k, v := range env.Env {
			cp.Env[k] = v
		}
	}
	return &cp
}

package adapter

import (
	"reflect"
	"strings"
	"testing"
)

// 本文件守住「候选配置合并不得原地改共享 map」。
//
// # 为什么这条要求值得单独一组用例
//
// ctx.Configuration 在整轮任务里被所有环节共享（基线 / 每个候选 / 源码优化 / 规则引擎）。
// 原地改会让「跑完候选 A」的配置残留到后续所有环节，而源码优化还要拿它去和原始基线比 ——
// 真实事故就发生在那里：源码候选看起来快了 20 倍，其实是蹭到了上一个候选的 workers=1。
// 这类错误的共同特征是「有数、有结论、没有报错」，只能靠用例钉住。

// TestApplyConfigDoesNotMutateCallerMap 验证合并后旧 map 原封不动。
func TestApplyConfigDoesNotMutateCallerMap(t *testing.T) {
	original := map[string]interface{}{"workers": 4, "size": 100000}
	ctx := &Context{Configuration: original}

	ApplyConfig(ctx, map[string]interface{}{"workers": 1})

	// 1. 旧引用必须还是原值（任何持有它的地方都不该被影响）。
	if got := original["workers"]; got != 4 {
		t.Fatalf("入参 map 被原地改了：workers=%v（应为 4）", got)
	}
	if _, ok := original["uv_threadpool_size"]; ok {
		t.Fatalf("入参 map 被写入了新键：%v", original)
	}
	// 2. ctx 必须看到合并结果。
	if got := ctx.Configuration["workers"]; got != 1 {
		t.Fatalf("ctx.Configuration 未更新：%v", ctx.Configuration)
	}
	if got := ctx.Configuration["size"]; got != 100000 {
		t.Fatalf("未提到的键应保持原值：%v", ctx.Configuration)
	}
	// 3. ctx 持有的必须是**新对象**（指针不同），否则下次改动仍会传染给旧引用持有者。
	ctxMap := reflect.ValueOf(ctx.Configuration).Pointer()
	origMap := reflect.ValueOf(original).Pointer()
	if ctxMap == origMap {
		t.Fatalf("ctx.Configuration 仍是同一个 map 对象，别名污染未消除")
	}
}

// TestApplyConfigDoesNotAliasNestedValues 验证嵌套值与候选配置之间没有共享引用。
//
// 值也要深拷贝：候选配置可能被持久化 / 复用，适配器后续若改到嵌套值，
// 会反向污染候选记录（表现为「报告里的配置和实际跑的不一样」）。
func TestApplyConfigDoesNotAliasNestedValues(t *testing.T) {
	nested := map[string]interface{}{"a": 1}
	list := []interface{}{"x", "y"}
	ctx := &Context{}
	ApplyConfig(ctx, map[string]interface{}{"env": nested, "args": list})

	// 改原始嵌套对象 → ctx 里不应变化。
	nested["a"] = 999
	list[0] = "MUTATED"
	if ctx.Configuration["env"].(map[string]interface{})["a"] != 1 {
		t.Fatalf("嵌套 map 被共享引用：%v", ctx.Configuration["env"])
	}
	if ctx.Configuration["args"].([]interface{})[0] != "x" {
		t.Fatalf("嵌套 slice 被共享引用：%v", ctx.Configuration["args"])
	}

	// 反向：改 ctx 里的嵌套对象 → 原始对象也不应变。
	ctx.Configuration["env"].(map[string]interface{})["a"] = 42
	if nested["a"] != 999 {
		t.Fatalf("ctx 与入参之间发生了双向别名：%v", nested)
	}
}

// TestApplyConfigSequentialApplications 验证连续应用两次不会互相污染。
//
// 注意语义边界：ApplyConfig 的职责是「在 ctx 当前配置之上合并」，所以 ctx 上的累积是
// **预期行为**（第二个候选确实能看到第一个候选写进去的键）。真正要保证的是：
// 每次合并都产出新 map，不篡改调用方手里已有的任何 map。
// 跨候选「回到原始配置」由上层负责（agent.Run / Engine.Run 的 baselineConfig）。
func TestApplyConfigSequentialApplications(t *testing.T) {
	base := map[string]interface{}{"workers": 4}
	ctx := &Context{Configuration: base}

	ApplyConfig(ctx, map[string]interface{}{"workers": 1})
	first := ctx.Configuration // 持有第一次的结果
	ApplyConfig(ctx, map[string]interface{}{"size": 2000})

	if first["size"] != nil {
		t.Fatalf("第二次合并改写了第一次的结果：%v", first)
	}
	if ctx.Configuration["size"] != 2000 || ctx.Configuration["workers"] != 1 {
		t.Fatalf("ctx 未正确累积：%v", ctx.Configuration)
	}
}

// TestApplyConfigNilContext 不得 panic（防御性：适配器已在入口判空，这里是第二道）。
func TestApplyConfigNilContext(t *testing.T) {
	ApplyConfig(nil, map[string]interface{}{"a": 1})
}

// TestDiffConfiguration 覆盖第 3 层断言所需的比较能力。
func TestDiffConfiguration(t *testing.T) {
	// 1. 完全一致（含 int / float64 的类型归一：同一配置从 JSON 读出来是 float64，
	//    代码里写成 int，值相等就必须判「一致」）。
	if diffs := DiffConfiguration(
		map[string]interface{}{"workers": 4, "size": 100000},
		map[string]interface{}{"workers": float64(4), "size": float64(100000)},
	); len(diffs) != 0 {
		t.Fatalf("应判为一致，实际 %v", diffs)
	}

	// 2. 值不同 / 缺失 / 多出 都要报出来。
	diffs := DiffConfiguration(
		map[string]interface{}{"workers": 4, "size": 1},
		map[string]interface{}{"workers": 1, "mode_flag": "--mode"},
	)
	joined := strings.Join(diffs, "；")
	for _, want := range []string{"workers 不一致", "size 缺失", "mode_flag 多出"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("缺少报告项 %q，实际：%s", want, joined)
		}
	}

	// 3. 空 vs 空 视为一致（没有配置的程序不该被判成污染）。
	if diffs := DiffConfiguration(nil, map[string]interface{}{}); len(diffs) != 0 {
		t.Fatalf("空配置应判为一致，实际 %v", diffs)
	}
}

// TestResetConfiguration 验证「每个候选开始前恢复到原始配置」的语义。
func TestResetConfiguration(t *testing.T) {
	base := map[string]interface{}{"workers": 4, "size": 1000}
	ctx := &Context{Configuration: CloneConfiguration(base)}

	ApplyConfig(ctx, map[string]interface{}{"workers": 1})
	ApplyConfig(ctx, map[string]interface{}{"uv_threadpool_size": 8})
	if ctx.Configuration["uv_threadpool_size"] == nil {
		t.Fatalf("前置条件：累积应当发生（这是 ApplyConfig 的既定语义）")
	}

	ResetConfiguration(ctx, base)
	if diffs := DiffConfiguration(base, ctx.Configuration); len(diffs) != 0 {
		t.Fatalf("恢复后应与原始配置一致，实际差异：%v", diffs)
	}
	// 恢复出来的必须是独立副本：之后改 ctx 不能改到 base（base 是任务级快照，被多处复用）。
	ctx.Configuration["workers"] = 99
	if base["workers"] != 4 {
		t.Fatalf("ResetConfiguration 未深拷贝，base 被污染：%v", base)
	}
	// nil 上下文不得 panic。
	ResetConfiguration(nil, base)
}

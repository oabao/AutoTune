package optimizer

import "testing"

// 本文件守住「注入侧的口径」：`SetPracticalEffectsPinned` 的非法值（<=0、空键）必须被
// 整体丢弃，而不是当成「任何变化都有意义」的阈值塞进判定。
//
// # 为什么本用例留在包内，而不是随文件迁往 tests/optimizerwiring（P1c）
//
// 它直接读写未导出字段 `Engine.pinnedPracticalEffects`（engine.go:193），
// 而该字段只能经未导出的 `resolvePracticalEffects` 观测 —— 外移无法在
// **不削弱断言**的前提下进行。这是规格 §3.1 的 J3（可行性判据），
// 优先级 J3 > J2 > J1，处置是「拆」而不是「迁」：
//
//	engine_pinned_practical_effect_test.go 拆成两半
//	  TestEnginePinnedPracticalEffectsOverrideManifest（需真 rustadapter 夹具，J2）
//	    → tests/optimizerwiring/engine_pinned_practical_effect_test.go
//	  本用例（零产品依赖，只 &Engine{} + 导出 setter）
//	    → 留在本文件
//
// # 曾考虑给 Engine 加一个导出只读访问器 —— 否掉了
//
// 两条理由：
//
//  1. **它没有生产消费点。** `pinnedPracticalEffects` 的全部非测试引用都在
//     engine.go 自己内部：
//
//	engine.go:193  字段定义
//	engine.go:442  置 nil
//	engine.go:452  置 nil
//	engine.go:455  赋值
//	engine.go:465  读（resolvePracticalEffects 内部）
//
//     加一个导出访问器就是**只为测试服务的公开 API**，违反 AGENTS.md
//     「不允许新增没有消费方的字段/常量」。
//
//  2. **它把实现细节永久固化。** 一旦导出，将来想改
//     `pinnedPracticalEffects` 的存储形式（例如换成有序结构）就成了破坏性变更。
//
// 也就是说：**留在包内的测试能直接读未导出字段，正是它该留在包内的理由**
// —— 不是缺陷，是包内测试的价值。
//
// 本用例本身零产品依赖（只 `&Engine{}` + 导出的 setter），正好是纯 Core 不变量。
//
// # 三个断言不许合并
//
// 下面的三处检查是**三个独立方向**，合并会掩盖其中之一：
//
//	第 1 处  非法值全丢（0 / -1 / 空键 ⇒ 整体回到 nil）
//	第 2 处  只留合法值（同一个 map 里合法项仍要保留，不能「一个非法就全丢」）
//	第 3 处  nil 解除钉住（nil 与「非空但全非法」是两条不同输入）
//
// 「顺手优化成一次断言」= 让上面某一方向失去覆盖，且改动后测试仍会绿。

// TestSetPracticalEffectsPinnedFiltersInvalid 守住注入侧的口径（<=0 视为未记录）。
//
// 为什么重要：如果 <=0 被当成「任何变化都有意义」的阈值塞进判定，退化判定会全线失效
// （reason 还会写「回放工件记录 0%」）。这里要求它被丢弃、回到平台缺省。
func TestSetPracticalEffectsPinnedFiltersInvalid(t *testing.T) {
	e := &Engine{}
	e.SetPracticalEffectsPinned(map[string]float64{"a": 0, "b": -1, "": 0.5})
	if e.pinnedPracticalEffects != nil {
		t.Fatalf("非法钉住值应被整体丢弃（回到按 Adapter 声明解算），实际 %v", e.pinnedPracticalEffects)
	}

	e.SetPracticalEffectsPinned(map[string]float64{"a": 0, "cpu_seconds": 0.2})
	if len(e.pinnedPracticalEffects) != 1 || e.pinnedPracticalEffects["cpu_seconds"] != 0.2 {
		t.Fatalf("应只保留合法值，实际 %v", e.pinnedPracticalEffects)
	}
	e.SetPracticalEffectsPinned(nil)
	if e.pinnedPracticalEffects != nil {
		t.Errorf("传 nil 应解除钉住，实际 %v", e.pinnedPracticalEffects)
	}
}

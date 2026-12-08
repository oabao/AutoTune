package optimizer

import "testing"

// 本文件守住「注入侧的口径」：`SetPracticalEffectsPinned` 的非法值（<=0、空键）必须被
// 整体丢弃，而不是当成「任何变化都有意义」的阈值塞进判定。
//
// # 为什么它留在 Core 包（P1c）
//
// 本用例原本住在 `engine_pinned_practical_effect_test.go` 里。P1c 把那半个文件
// （`TestEnginePinnedPracticalEffectsOverrideManifest`，需要真实 rustadapter 夹具）
// 迁到了 `tests/optimizerwiring/`，但**本用例没有跟着走**：
//
//	它直接读写 `Engine.pinnedPracticalEffects`（未导出字段，engine.go），
//	包边界之外无法观测 —— 这是规格 §3.1 的 J3（可行性判据），优先级 J3 > J2 > J1，
//	处置是「拆」而不是「迁」。
//
// 迁走它只有两条路，两条都不可接受：
//   - 把 `pinnedPracticalEffects` 导出 ⇒ 为测试扩大生产 API 面（错的方向）；
//   - 弱化成「只看不 panic」⇒ 断言变空、真正的口径（<=0 被丢弃）无人守。
//
// 而它本身**零产品依赖**（只 `&Engine{}` + 导出的 setter），正好是纯 Core 不变量 ——
// 留在 Core 包是它该在的位置，不是妥协。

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

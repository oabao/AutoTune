package controlplane

import "testing"

// 本文件覆盖 N8：`liveFactsHash` 在**重复 ID** 时不稳定。
//
// codex R5 B4 指出该问题，④-6 登记，一直挂到 ④-10（两轮）。
//
// # 症状（已实测复现）
//
//	同样的两条事实（ID 都是 "db"，端点不同），
//	只是输入顺序不同，FactHash 就不同：
//	  6c61ffbe3d2267dc... vs d7c63b3bbdac3e58...
//
// # 根因
//
// 原实现 `sort.Slice(list, func(i,j) { return list[i].ID < list[j].ID })`
// 只按 ID 排序。相同 ID 之间的相对顺序由输入顺序决定 ⇒ 非确定性。
//
// # 为什么这不是小事
//
// FactHash 是「这次实验时依赖长什么样」的**唯一证据**（落库比对用）。
// 同一种依赖状态算出两个指纹，等于让这份证据无法被比对 ——
// 它不会报错，只会让「依赖变了吗」这个问题永远答不上来。

// twoFactsWithSameID 返回 {ID:"db", Endpoint 不同} 的两条事实，顺序可调。
func twoFactsWithSameID(reversed bool) []LiveDependencyFact {
	a := LiveDependencyFact{ID: "db", Kind: "tcp", Endpoint: "1.1.1.1:5432", Healthy: true}
	b := LiveDependencyFact{ID: "db", Kind: "tcp", Endpoint: "2.2.2.2:5432", Healthy: true}
	if reversed {
		return []LiveDependencyFact{b, a}
	}
	return []LiveDependencyFact{a, b}
}

// TestLiveFactsHashStableWithDuplicateIDs 是 N8 的核心断言。
//
// 同一组事实（重复 ID）不管以什么顺序传入，FactHash 必须相同。
func TestLiveFactsHashStableWithDuplicateIDs(t *testing.T) {
	h1 := liveFactsHash(twoFactsWithSameID(false))
	h2 := liveFactsHash(twoFactsWithSameID(true))

	if h1 == "" {
		t.Fatal("hash 为空")
	}
	if h1 != h2 {
		t.Fatalf("同一组事实（重复 ID）因输入顺序不同得到两个指纹：\n  %s\n  %s\n"+
			"⇒ FactHash 是「依赖长什么样」的唯一证据，同一种状态两个指纹则无法比对。\n"+
			"   根因：排序只按 ID，相同 ID 之间的顺序取决于输入顺序。", h1, h2)
	}
}

// TestLiveFactsHashSameIDSameEndpointDifferentHealth 验证只差 Healthy 也能区分。
//
// 排除「全字段排序把事实压成了同一个 key」这种过度归一化。
func TestLiveFactsHashSameIDSameEndpointDifferentHealth(t *testing.T) {
	ok := liveFactsHash([]LiveDependencyFact{
		{ID: "db", Kind: "tcp", Endpoint: "1.1.1.1:5432", Healthy: true},
	})
	bad := liveFactsHash([]LiveDependencyFact{
		{ID: "db", Kind: "tcp", Endpoint: "1.1.1.1:5432", Healthy: false},
	})
	if ok == bad {
		t.Fatal("健康与不健康算出同一指纹：对账的核心区分被抹掉了")
	}
}

// TestLiveFactsHashSameIDDifferentVersion 验证版本差异也能区分。
func TestLiveFactsHashSameIDDifferentVersion(t *testing.T) {
	v1 := liveFactsHash([]LiveDependencyFact{
		{ID: "db", Kind: "tcp", Endpoint: "1.1.1.1:5432", Healthy: true, Version: "1.0"},
	})
	v2 := liveFactsHash([]LiveDependencyFact{
		{ID: "db", Kind: "tcp", Endpoint: "1.1.1.1:5432", Healthy: true, Version: "2.0"},
	})
	if v1 == v2 {
		t.Fatal("版本不同算出同一指纹：版本漂移无法被发现")
	}
}

// TestLiveFactsHashOrderIndependentForDistinctIDs 是对照组（这条原本就该通过）。
//
// 不同 ID 的事实顺序无关 —— 原实现已满足，留作回归基线：
// 修 N8 时不能把这条弄坏。
func TestLiveFactsHashOrderIndependentForDistinctIDs(t *testing.T) {
	a := LiveDependencyFact{ID: "aaa", Kind: "tcp", Endpoint: "1.1.1.1", Healthy: true}
	b := LiveDependencyFact{ID: "zzz", Kind: "tcp", Endpoint: "2.2.2.2", Healthy: true}
	if liveFactsHash([]LiveDependencyFact{a, b}) != liveFactsHash([]LiveDependencyFact{b, a}) {
		t.Fatal("不同 ID 的事实顺序不应影响指纹")
	}
}

// TestLiveFactsHashEmptyIsEmpty 空事实返回空串（与 Observed=false 区分）。
func TestLiveFactsHashEmptyIsEmpty(t *testing.T) {
	if h := liveFactsHash(nil); h != "" {
		t.Fatalf("空事实的 hash = %q，期望空串", h)
	}
}

package controlplane

import (
	"strings"
	"testing"
)

// 本文件测试 ④-5d 的执行期依赖对账。
//
// 依据：codex 报告 04 E1 —— 资源事实应来自**执行期重新采集**，
// Discovery 只提供静态基线。

// ------------------------------------------------------------
// 1. 无依赖 ⇒ SKIPPED
// ------------------------------------------------------------

// TestReconcileSkippedWhenNoExpected 验证无期望依赖时跳过。
//
// 判 PASSED 会让报告显示「对账通过」，而实际没对 ——
// 审计无法区分「对过账」与「没对账」。
func TestReconcileSkippedWhenNoExpected(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{})
	if out.Status != ReconcileSkipped {
		t.Fatalf("无依赖应 SKIPPED，实际 %s", out.Status)
	}
	if out.Reason == "" {
		t.Fatal("应说明为什么跳过")
	}
}

// ------------------------------------------------------------
// 2. 缺失 / 不健康 ⇒ BLOCKED
// ------------------------------------------------------------

// TestReconcileBlockedOnMissing 验证期望有但观测不到 ⇒ BLOCKED。
//
// BLOCKED 而非 FAILED：依赖不可用是**环境问题**，可重试；
// 判 FAILED 会让候选被淘汰。
func TestReconcileBlockedOnMissing(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"redis", "postgres"},
		Live: []LiveDependencyFact{
			{ID: "redis", Kind: "tcp", Endpoint: "127.0.0.1:6379", Healthy: true},
		},
	})
	if out.Status != ReconcileBlocked {
		t.Fatalf("缺 postgres 应 BLOCKED，实际 %s", out.Status)
	}
	if len(out.Missing) != 1 || !strings.Contains(out.Missing[0], "postgres") {
		t.Fatalf("缺失列表不对: %v", out.Missing)
	}
}

// TestReconcileBlockedOnUnhealthy 验证「存在但不健康」也 BLOCKED。
//
// 「端口开着」不等于「可用」：进程在但无响应、拒绝服务，
// 判成健康会让实验跑在不稳定依赖上，而数字看起来完全正常。
func TestReconcileBlockedOnUnhealthy(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"redis"},
		Live: []LiveDependencyFact{
			{ID: "redis", Kind: "tcp", Endpoint: "127.0.0.1:6379", Healthy: false},
		},
	})
	if out.Status != ReconcileBlocked {
		t.Fatalf("依赖不健康应 BLOCKED，实际 %s（「存在」不等于「可用」）", out.Status)
	}
	if len(out.Unhealthy) != 1 {
		t.Fatalf("不健康列表不对: %v", out.Unhealthy)
	}
}

// TestReconcileMarksDowntimeSinceDiscovery 验证「接入时存在、现已下线」被特别标注。
//
// 与「从来没见过」区别很大：前者是**环境在接入后变了**，
// 后者可能是「契约写错了依赖名」。两者处置不同。
func TestReconcileMarksDowntimeSinceDiscovery(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"redis"},
		Live:     nil, // 执行期什么都没观测到
		DiscoveryBaseline: []LiveDependencyFact{
			{ID: "redis", Kind: "tcp", Endpoint: "127.0.0.1:6379", Healthy: true},
		},
	})
	if out.Status != ReconcileBlocked {
		t.Fatalf("应 BLOCKED，实际 %s", out.Status)
	}
	if len(out.Missing) != 1 || !strings.Contains(out.Missing[0], "下线") {
		t.Fatalf("应标明「接入时存在、现已下线」: %v", out.Missing)
	}
	if !out.UsedDiscoveryBaseline {
		t.Fatal("用了接入基线却没标出来")
	}
}

// ------------------------------------------------------------
// 3. 漂移 ⇒ DRIFTED（能跑但可比性受损）
// ------------------------------------------------------------

// TestReconcileDriftedOnVersionMismatch 验证版本不符 ⇒ DRIFTED。
//
// 与 BLOCKED 区分：依赖能用，但换了版本 —— 实验能跑出数字，
// 而那些数字不能和声明条件下的实验比。这是**最隐蔽**的一类问题：
// 报告里它看起来完全正常。
func TestReconcileDriftedOnVersionMismatch(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Observed:         true,
		Expected:         []string{"redis"},
		ExpectedVersions: map[string]string{"redis": "7.0"},
		Live: []LiveDependencyFact{
			{ID: "redis", Kind: "tcp", Endpoint: "127.0.0.1:6379", Healthy: true, Version: "6.2"},
		},
	})
	if out.Status != ReconcileDrifted {
		t.Fatalf("版本不符应 DRIFTED，实际 %s", out.Status)
	}
	if len(out.VersionDrift) != 1 {
		t.Fatalf("版本漂移列表不对: %v", out.VersionDrift)
	}
	if !strings.Contains(out.VersionDrift[0], "7.0") || !strings.Contains(out.VersionDrift[0], "6.2") {
		t.Fatalf("应同时指出期望与实际: %v", out.VersionDrift)
	}
}

// TestReconcileDriftedOnUnexpectedDependency 验证多出的依赖 ⇒ DRIFTED。
//
// 不判失败：多出来的可能无害。但要记下来 ——
// 「多了一个 redis 连接」可能正是性能变化的来源。
func TestReconcileDriftedOnUnexpectedDependency(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"postgres"},
		Live: []LiveDependencyFact{
			{ID: "postgres", Kind: "tcp", Endpoint: "127.0.0.1:5432", Healthy: true},
			{ID: "redis", Kind: "tcp", Endpoint: "127.0.0.1:6379", Healthy: true},
		},
	})
	if out.Status != ReconcileDrifted {
		t.Fatalf("多出依赖应 DRIFTED，实际 %s", out.Status)
	}
	if len(out.Unexpected) != 1 || out.Unexpected[0] != "redis" {
		t.Fatalf("未声明依赖列表不对: %v", out.Unexpected)
	}
}

// TestBlockedOutranksDrifted 验证 BLOCKED 优先于 DRIFTED。
//
// 依赖起不来时谈「可比性」没有意义 —— 先让它跑起来。
func TestBlockedOutranksDrifted(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Observed:         true,
		Expected:         []string{"postgres", "redis"},
		ExpectedVersions: map[string]string{"postgres": "15"},
		Live: []LiveDependencyFact{
			{ID: "postgres", Kind: "tcp", Endpoint: "x", Healthy: true, Version: "14"},
			// 缺 redis
		},
	})
	if out.Status != ReconcileBlocked {
		t.Fatalf("缺依赖时 BLOCKED 应优先，实际 %s", out.Status)
	}
	// 但漂移信息不应丢失（报告要能同时看到两类问题）
	if len(out.VersionDrift) != 1 {
		t.Fatalf("BLOCKED 时也应记录版本漂移: %v", out.VersionDrift)
	}
}

// ------------------------------------------------------------
// 4. 完全一致 ⇒ PASSED
// ------------------------------------------------------------

// TestReconcilePassedOnExactMatch 是对照组：完全一致 ⇒ PASSED。
func TestReconcilePassedOnExactMatch(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Observed:         true,
		Expected:         []string{"redis", "postgres"},
		ExpectedVersions: map[string]string{"redis": "7.0"},
		Live: []LiveDependencyFact{
			{ID: "redis", Kind: "tcp", Endpoint: "127.0.0.1:6379", Healthy: true, Version: "7.0"},
			{ID: "postgres", Kind: "tcp", Endpoint: "127.0.0.1:5432", Healthy: true},
		},
	})
	if out.Status != ReconcilePassed {
		t.Fatalf("完全一致应 PASSED，实际 %s（%s）", out.Status, out.Reason)
	}
	if len(out.Missing) != 0 || len(out.Unhealthy) != 0 || len(out.VersionDrift) != 0 {
		t.Fatalf("一致时不该有差异项: %+v", out)
	}
}

// ------------------------------------------------------------
// 5. 事实指纹
// ------------------------------------------------------------

// TestFactHashStableAcrossOrder 验证事实指纹不受观测顺序影响。
func TestFactHashStableAcrossOrder(t *testing.T) {
	a := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"a", "b"},
		Live: []LiveDependencyFact{
			{ID: "a", Kind: "tcp", Endpoint: "x", Healthy: true},
			{ID: "b", Kind: "tcp", Endpoint: "y", Healthy: true},
		},
	})
	b := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"a", "b"},
		Live: []LiveDependencyFact{
			{ID: "b", Kind: "tcp", Endpoint: "y", Healthy: true},
			{ID: "a", Kind: "tcp", Endpoint: "x", Healthy: true},
		},
	})
	if a.FactHash == "" {
		t.Fatal("事实指纹为空")
	}
	if a.FactHash != b.FactHash {
		t.Fatal("观测顺序不同导致指纹不同（同一批事实应同指纹）")
	}
}

// TestFactHashIgnoresTimestamp 验证时间戳不参与指纹。
//
// 时间戳每次都变，若参与指纹，同一批事实每次都算出不同指纹 ——
// 而指纹的用途正是「判断是不是同一批事实」。
func TestFactHashIgnoresTimestamp(t *testing.T) {
	a := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"a"},
		Live: []LiveDependencyFact{
			{ID: "a", Kind: "tcp", Endpoint: "x", Healthy: true, ObservedAtMs: 1000},
		},
	})
	b := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"a"},
		Live: []LiveDependencyFact{
			{ID: "a", Kind: "tcp", Endpoint: "x", Healthy: true, ObservedAtMs: 9999},
		},
	})
	if a.FactHash != b.FactHash {
		t.Fatal("时间戳参与了指纹（同一批事实每次不同指纹，指纹失去意义）")
	}
}

// TestFactHashReflectsHealthChange 验证健康状态变化改变指纹。
func TestFactHashReflectsHealthChange(t *testing.T) {
	ok := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"a"},
		Live:     []LiveDependencyFact{{ID: "a", Kind: "tcp", Endpoint: "x", Healthy: true}},
	})
	bad := ReconcileDependencies(ReconcileInput{
		Observed: true,
		Expected: []string{"a"},
		Live:     []LiveDependencyFact{{ID: "a", Kind: "tcp", Endpoint: "x", Healthy: false}},
	})
	if ok.FactHash == bad.FactHash {
		t.Fatal("健康状态变化未改变指纹（无法判断依赖是否变过）")
	}
}

// ------------------------------------------------------------
// 6. 执行期采集
// ------------------------------------------------------------

// TestCollectLiveFactsRequiresObserver 验证适配器不支持采集时返回 false。
//
// 返回 false 让上层知道「没采到」，从而判「缺失」而不是
// 假定「一切正常」—— 假定正常等于把对账变成摆设。
func TestCollectLiveFactsRequiresObserver(t *testing.T) {
	facts, ok := CollectLiveFacts(struct{}{})
	if ok {
		t.Fatal("不支持采集却返回 true")
	}
	if len(facts) != 0 {
		t.Fatalf("不支持采集却返回了事实: %v", facts)
	}
}

// observerAdapter 是支持依赖采集的适配器。
type observerAdapter struct{ facts []LiveDependencyFact }

func (o *observerAdapter) ObserveDependencies() []LiveDependencyFact { return o.facts }

// TestCollectLiveFactsFromObserver 验证能采集到事实。
func TestCollectLiveFactsFromObserver(t *testing.T) {
	o := &observerAdapter{facts: []LiveDependencyFact{
		{ID: "redis", Kind: "tcp", Endpoint: "127.0.0.1:6379", Healthy: true, ObservedAtMs: 123},
	}}
	facts, ok := CollectLiveFacts(o)
	if !ok {
		t.Fatal("应支持采集")
	}
	if len(facts) != 1 || facts[0].ID != "redis" {
		t.Fatalf("采集结果不对: %v", facts)
	}
}

// ------------------------------------------------------------
// 7. 无法观测（codex B1：真实 Adapter 都没实现 DependencyObserver）
// ------------------------------------------------------------

// TestUnobservedBlockedByDefault 验证默认（严格）下无观测能力判 BLOCKED。
//
// 不降级为 SKIPPED：那是「无需对账」，而这里是「该对但没法对」。
// 混同会把「无法观测」伪装成「无需对账」。
func TestUnobservedBlockedByDefault(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Expected: []string{"redis"},
		Observed: false, // 没法采集
	})
	if out.Status != ReconcileBlocked {
		t.Fatalf("严格模式应 BLOCKED，实际 %s", out.Status)
	}
	if out.Qualified {
		t.Fatal("BLOCKED 不该标 Qualified")
	}
}

// TestUnobservedQualifiedWhenAllowed 验证宽松模式判 UNOBSERVED + 资格受限。
//
// 为什么不一律 BLOCKED：现有 Rust/C++ Adapter 都没实现
// DependencyObserver，一律阻断会让**所有带依赖的真实程序
// 都无法执行** —— 那是「功能不可执行」，不是安全降级。
func TestUnobservedQualifiedWhenAllowed(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Expected:        []string{"redis"},
		Observed:        false,
		AllowUnobserved: true,
	})
	if out.Status != ReconcileUnobserved {
		t.Fatalf("宽松模式应 UNOBSERVED，实际 %s", out.Status)
	}
	if !out.Qualified {
		t.Fatal("UNOBSERVED 必须标资格受限（否则报告看不出依赖没核对过）")
	}
	if !strings.Contains(out.Reason, "未核对") {
		t.Fatalf("原因应明说未核对: %q", out.Reason)
	}
}

// TestObservedEmptyIsBlockedNotUnobserved 验证「采集了但什么都没发现」
// 与「没法采集」区分。
//
// 前者是依赖全下线（BLOCKED），后者是平台能力缺失（UNOBSERVED）。
// 混同会让前者被当成「允许继续但受限」—— 而实际依赖真的没了。
func TestObservedEmptyIsBlockedNotUnobserved(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Expected:        []string{"redis"},
		Observed:        true, // 采集了
		Live:            nil,  // 什么都没发现
		AllowUnobserved: true,
	})
	if out.Status != ReconcileBlocked {
		t.Fatalf("采集到空应 BLOCKED（依赖真没了），实际 %s", out.Status)
	}
}

// TestDriftedIsQualified 验证漂移也标资格受限。
func TestDriftedIsQualified(t *testing.T) {
	out := ReconcileDependencies(ReconcileInput{
		Observed:         true,
		Expected:         []string{"redis"},
		ExpectedVersions: map[string]string{"redis": "7.0"},
		Live: []LiveDependencyFact{
			{ID: "redis", Kind: "tcp", Endpoint: "x", Healthy: true, Version: "6.2"},
		},
	})
	if !out.Qualified {
		t.Fatal("DRIFTED 应标资格受限（结论可比性受损）")
	}
}

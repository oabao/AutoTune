package agent

import (
	"testing"

	"rsi-platform/internal/optimizer"
)

// 本文件是「预算账本接入 agent 主循环」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §8
//
// 上一 PR 交付了 BudgetLedger，但没有调用方 —— 二进制大小完全没变
// （37075202 → 37075202），证明 Go 链接器把它裁掉了。
// 判定层不接进执行路径 = 等于没做。
//
// 本 PR 在候选执行循环里接入：执行前预占、结束后按实际用量释放。
//
// 为什么必须接在这里——
//
// 现有循环用 `len(evals) < goal.MaxExperiments` 控制预算。这个判断在
// 单线程顺序执行下是对的，但有两个缺口：
//  1. 实验中途失败被 delete(tested) 后重试，evals 没增加但实验次数增加了
//     → 实际跑的次数超过上限
//  2. 续跑（resume）时 evals 从检查点恢复，但「已经烧掉几次实验」无法还原
//     → 续跑后又能跑满一整个预算，总次数翻倍
//
// 账本记录的是「预占/消耗」，比 len(evals) 更接近真实资源使用。

// TestBudgetGateAllowsWithinLimit 钉住：额度内正常放行。
func TestBudgetGateAllowsWithinLimit(t *testing.T) {
	g := newBudgetGate(optimizer.BudgetLimits{MaxExperiments: 3})

	for i := 0; i < 3; i++ {
		id := g.beginAttempt("cand-" + string(rune('a'+i)))
		if id == "" {
			t.Fatalf("第 %d 次应放行", i+1)
		}
		g.endAttempt(id, true) // 成功消耗
	}

	if !g.exhausted() {
		t.Error("用完 3 次后应标记耗尽")
	}
}

// TestBudgetGateBlocksBeyondLimit 钉住：超限必须拒绝。
func TestBudgetGateBlocksBeyondLimit(t *testing.T) {
	g := newBudgetGate(optimizer.BudgetLimits{MaxExperiments: 2})

	g.endAttempt(g.beginAttempt("c1"), true)
	g.endAttempt(g.beginAttempt("c2"), true)

	if id := g.beginAttempt("c3"); id != "" {
		t.Error("超出上限时不应放行")
	}
}

// TestBudgetGateFailedAttemptStillConsumed 钉住：失败的实验也消耗预算。
//
// 为什么：失败的实验同样占用了机器时间、构建资源、数据准备。
// 不记账的话「失败重试」可以无限循环烧资源，而账本显示「还很宽裕」。
//
// 这正是现有 `len(evals)` 判断的漏洞：失败候选被 delete(tested) 后重试，
// evals 不增加，但实验实际跑了。
func TestBudgetGateFailedAttemptStillConsumed(t *testing.T) {
	g := newBudgetGate(optimizer.BudgetLimits{MaxExperiments: 2})

	id1 := g.beginAttempt("c1")
	g.endAttempt(id1, false) // 失败

	if g.usage().ExperimentsConsumed != 1 {
		t.Errorf("失败实验也应消耗预算：已消耗 %d，应为 1", g.usage().ExperimentsConsumed)
	}

	// 只剩 1 次
	g.endAttempt(g.beginAttempt("c2"), true)
	if id := g.beginAttempt("c3"); id != "" {
		t.Error("失败实验已消耗额度，第 3 次不应放行")
	}
}

// TestBudgetGateEmptyIDMeansSkip 钉住：未接入时（无上限）始终放行。
//
// 为什么：现有任务可能不设 MaxExperiments（0）。此时账本应为「不限制」，
// beginAttempt 每次返回非空 ID，不阻塞任何候选。
func TestBudgetGateNoLimitAlwaysAllows(t *testing.T) {
	g := newBudgetGate(optimizer.BudgetLimits{MaxExperiments: 0})

	for i := 0; i < 100; i++ {
		if id := g.beginAttempt("c"); id == "" {
			t.Fatalf("不限制时第 %d 次不应阻塞", i+1)
		}
	}
	if g.exhausted() {
		t.Error("不限制时永不应耗尽")
	}
}

// TestBudgetGateBeginReturnsEmptyWhenNil 钉住：nil gate 不 panic 且放行。
//
// 为什么需要 nil gate：现有大量测试与调用点在不关心预算的场景下构造 Runner，
// 强制它们都传账本会让几十个测试都要改。nil 表示「不做预算控制」。
func TestBudgetGateNilSafe(t *testing.T) {
	var g *budgetGate

	if id := g.beginAttempt("c"); id == "" {
		t.Error("nil gate 应返回非空 ID（放行）")
	}
	g.endAttempt("any", true) // 不应 panic
	if g.exhausted() {
		t.Error("nil gate 不应耗尽")
	}
	_ = g.usage()
}

// TestBudgetGateReleaseReturnsUnused 钉住：预占 1 但未执行时归还。
//
// 场景：beginAttempt 成功后、真正执行前被取消/跳过。
// 此时应归还，否则额度白扣。
func TestBudgetGateReleaseUnstarted(t *testing.T) {
	g := newBudgetGate(optimizer.BudgetLimits{MaxExperiments: 2})

	id := g.beginAttempt("c1")
	if id == "" {
		t.Fatal("应放行")
	}
	g.cancelAttempt(id) // 未执行

	if g.usage().ExperimentsConsumed != 0 {
		t.Errorf("取消的尝试不应消耗：已消耗 %d", g.usage().ExperimentsConsumed)
	}

	// 额度应还在：能连做 2 次
	g.endAttempt(g.beginAttempt("c2"), true)
	g.endAttempt(g.beginAttempt("c3"), true)
	if id := g.beginAttempt("c4"); id != "" {
		t.Error("取消未消耗，第 3 次应被拒绝")
	}
}

// TestBudgetGateRetryUsesRetryPool 钉住：重试走独立池。
func TestBudgetGateRetryUsesRetryPool(t *testing.T) {
	g := newBudgetGate(optimizer.BudgetLimits{MaxExperiments: 2, MaxRetries: 2})

	rid := g.beginRetry("c1")
	if rid == "" {
		t.Fatal("重试池有额度时应放行")
	}
	g.endAttempt(rid, true)

	// 重试不消耗实验池
	if g.usage().ExperimentsConsumed != 0 {
		t.Errorf("重试不应消耗实验池：%d", g.usage().ExperimentsConsumed)
	}
	if g.usage().RetriesConsumed != 1 {
		t.Errorf("重试应消耗重试池：%d", g.usage().RetriesConsumed)
	}
}

// TestBudgetGateResumeFromUsage 钉住：续跑时从已有消耗恢复账本。
//
// 这是本 PR 的关键价值之一。现有 resume 从检查点恢复 evals，
// 但「已经烧掉几次实验」无法还原 —— 续跑后又能跑满一整个预算，总次数翻倍。
//
// 恢复方式：用已完成的候选数作为消耗量重建账本。
func TestBudgetGateResumeFromUsage(t *testing.T) {
	g := newBudgetGateFromUsage(
		optimizer.BudgetLimits{MaxExperiments: 5},
		3, // 已完成 3 次
	)

	if g.usage().ExperimentsConsumed != 3 {
		t.Errorf("恢复后已消耗应为 3，实际 %d", g.usage().ExperimentsConsumed)
	}

	// 只剩 2 次
	g.endAttempt(g.beginAttempt("c1"), true)
	g.endAttempt(g.beginAttempt("c2"), true)
	if id := g.beginAttempt("c3"); id != "" {
		t.Error("续跑后只剩 2 次，第 3 次应被拒绝")
	}
}

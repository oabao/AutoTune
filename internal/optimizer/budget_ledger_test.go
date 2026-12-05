package optimizer

import (
	"sync"
	"testing"
)

// 本文件是「实验预算账本」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §8；codex 评审风险四
//
// 现状：只有一个 MaxExperiments 整数，传给 Propose 当数量上限。
// 问题：
//   - 没有预占：多个候选并发申请实验时，各自看到「还有余额」，
//     一起通过，实际超出上限（超卖）
//   - 没有释放：实验失败/取消后额度不回来，后续永远跑不满
//   - 没有分账：重试和首次实验消耗同一个池，重试烧光预算后
//     再也没机会试新候选
//
// 这些都不报错，只表现为「预算莫名超了」或「明明还有预算却不跑了」。
//
// 本 PR 实现五级预算账本的判定层（预占/释放/分账），不碰存储。
// 持久化（行锁、事务）留给后续 PR —— 与状态机 PR 的分层理由相同。

// TestLedgerReserveConsumes 钉住：预占会消耗额度。
func TestLedgerReserveConsumes(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{MaxExperiments: 10})

	if err := l.Reserve(Reservation{ID: "r1", Experiments: 3}); err != nil {
		t.Fatalf("预占失败：%v", err)
	}

	got := l.Usage()
	if got.ExperimentsReserved != 3 {
		t.Errorf("已预占应为 3，实际 %d", got.ExperimentsReserved)
	}
	if got.ExperimentsAvailable != 7 {
		t.Errorf("剩余应为 7，实际 %d", got.ExperimentsAvailable)
	}
}

// TestLedgerReserveFailsWhenInsufficient 钉住：额度不足时预占失败，不超卖。
//
// 这是本 PR 的核心。如果没有这条，两个候选各自看到「还剩 2 个」，
// 都预占 2 个，实际用掉 4 个 —— 超卖。
func TestLedgerReserveFailsWhenInsufficient(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{MaxExperiments: 5})

	if err := l.Reserve(Reservation{ID: "r1", Experiments: 3}); err != nil {
		t.Fatalf("首次预占应成功：%v", err)
	}

	err := l.Reserve(Reservation{ID: "r2", Experiments: 3})
	if err == nil {
		t.Fatal("额度不足时预占应失败（否则超卖）")
	}

	// 失败的预占不能留下痕迹
	got := l.Usage()
	if got.ExperimentsReserved != 3 {
		t.Errorf("失败的预占不应改变账目：已预占 %d，应为 3", got.ExperimentsReserved)
	}
}

// TestLedgerReleaseReturnsUnused 钉住：释放只归还未使用的部分。
//
// 场景：预占 5 个实验，实际用了 2 个。释放时应归还 3 个。
// 如果全归还，额度会被虚增；如果全不归还，额度永久损失。
func TestLedgerReleaseReturnsUnused(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{MaxExperiments: 10})
	_ = l.Reserve(Reservation{ID: "r1", Experiments: 5})

	l.Release("r1", Reservation{ID: "r1", Experiments: 2}) // 实际用了 2

	got := l.Usage()
	if got.ExperimentsConsumed != 2 {
		t.Errorf("已消耗应为 2，实际 %d", got.ExperimentsConsumed)
	}
	if got.ExperimentsReserved != 2 {
		t.Errorf("预占应降为 2（实际消耗），实际 %d", got.ExperimentsReserved)
	}
	if got.ExperimentsAvailable != 8 {
		t.Errorf("剩余应为 8，实际 %d", got.ExperimentsAvailable)
	}
}

// TestLedgerReleaseFullWhenNothingUsed 钉住：完全没用时全归还。
func TestLedgerReleaseFullWhenNothingUsed(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{MaxExperiments: 10})
	_ = l.Reserve(Reservation{ID: "r1", Experiments: 4})

	l.Release("r1", Reservation{ID: "r1", Experiments: 0})

	got := l.Usage()
	if got.ExperimentsConsumed != 0 {
		t.Errorf("未使用时应消耗 0，实际 %d", got.ExperimentsConsumed)
	}
	if got.ExperimentsAvailable != 10 {
		t.Errorf("应全部归还（剩余 10），实际 %d", got.ExperimentsAvailable)
	}
}

// TestLedgerSeparatePools 钉住：重试与首次实验分属不同池。
//
// 设计文档 §8.2 的成本分账：重试消耗「实验尝试预算」，不消耗「候选逻辑预算」。
// 为什么必须分开：重试烧光同一池的话，一个卡在正确性重试的候选
// 会把整组预算耗尽，其他候选再也没机会试 —— 搜索直接停滞。
func TestLedgerSeparatePools(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{
		MaxExperiments: 10,
		MaxRetries:     4,
	})

	_ = l.Reserve(Reservation{ID: "first", Experiments: 2})
	if l.Usage().RetriesAvailable != 4 {
		t.Error("首次实验不应消耗重试池")
	}

	_ = l.Reserve(Reservation{ID: "retry", Experiments: 1, IsRetry: true})
	if l.Usage().RetriesAvailable != 3 {
		t.Error("重试应消耗重试池")
	}
}

// TestLedgerConcurrentReserveNoOversell 钉住：并发预占不会超卖。
//
// 这是「预占」存在的根本理由。若用「读剩余 → 判断 → 写」的非原子序列，
// 并发下必然超卖。用 mutex 或 CAS 保证。
//
// 测试方式：100 个 goroutine 各预占 1 个，上限 50。
// 必须恰好成功 50 个。
func TestLedgerConcurrentReserveNoOversell(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{MaxExperiments: 50})

	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0

	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			err := l.Reserve(Reservation{ID: "r" + string(rune('a'+n%26)) + string(rune('a'+n/26)), Experiments: 1})
			if err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if success != 50 {
		t.Errorf("并发预占应恰好成功 50 次（上限），实际 %d —— 超卖或漏算", success)
	}
	if got := l.Usage().ExperimentsReserved; got != 50 {
		t.Errorf("已预占应为 50，实际 %d", got)
	}
}

// TestLedgerDuplicateReserveRejected 钉住：同一 ID 重复预占被拒。
//
// 为什么：重试恢复、消息重复投递会产生重复预占请求。
// 不拦的话一次申请扣两次额度。
func TestLedgerDuplicateReserveRejected(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{MaxExperiments: 10})

	if err := l.Reserve(Reservation{ID: "dup", Experiments: 2}); err != nil {
		t.Fatalf("首次预占应成功：%v", err)
	}
	if err := l.Reserve(Reservation{ID: "dup", Experiments: 2}); err == nil {
		t.Fatal("重复 ID 预占应被拒绝")
	}

	if got := l.Usage().ExperimentsReserved; got != 2 {
		t.Errorf("重复预占不应重复扣减：已预占 %d，应为 2", got)
	}
}

// TestLedgerReleaseUnknownIsNoop 钉住：释放不存在的预占不报错也不改账。
//
// 为什么宽容：释放可能被重试（实验进程崩溃后重启会重新释放），
// 报错会让重试路径复杂化，也会产生大量噪音日志。
func TestLedgerReleaseUnknownIsNoop(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{MaxExperiments: 10})

	before := l.Usage()
	l.Release("never-reserved", Reservation{ID: "never-reserved", Experiments: 3})
	after := l.Usage()

	if before != after {
		t.Errorf("释放不存在的预占不应改变账目：before=%+v after=%+v", before, after)
	}
}

// TestLedgerExhausted 钉住：额度耗尽能被明确查询（供编排判断终止）。
func TestLedgerExhausted(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{MaxExperiments: 2})

	if l.Exhausted() {
		t.Error("初始不应耗尽")
	}

	_ = l.Reserve(Reservation{ID: "r1", Experiments: 2})

	if !l.Exhausted() {
		t.Error("用完额度后应标记耗尽")
	}
}

// TestLedgerZeroLimitsMeansUnlimited 钉住：0 表示不限制（向后兼容）。
//
// 为什么：现有任务创建时可能不设上限（MaxExperiments=0），
// 若 0 被当成「一个都不许」，所有旧任务立即无法运行。
func TestLedgerZeroLimitsMeansUnlimited(t *testing.T) {
	l := NewBudgetLedger(BudgetLimits{MaxExperiments: 0})

	if err := l.Reserve(Reservation{ID: "big", Experiments: 1000}); err != nil {
		t.Fatalf("0 应表示不限制，实际拒绝：%v", err)
	}
	if l.Exhausted() {
		t.Error("不限制时永不应耗尽")
	}
}

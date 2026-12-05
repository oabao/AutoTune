package optimizer

import (
	"fmt"
	"sync"
)

// 本文件实现「实验预算账本」的判定层：预占、释放、分池。
//
// 设计依据：docs/design/evolution-core-flow-design.md §8；codex 评审风险四
//
// 解决什么问题——
//
// 现状只有一个 MaxExperiments 整数当上限。它有三个漏洞：
//
//  1. 没有预占 → 超卖
//     多个候选并发申请时各自看到「还有余额」，一起通过。
//     上限是 50，实际跑了 63 次。
//
//  2. 没有释放 → 额度永久损失
//     实验失败/取消后额度不回来，后续永远跑不满上限。
//     表现为「明明还有预算却不跑了」。
//
//  3. 没有分池 → 重试烧光整组预算
//     一个卡在正确性重试的候选会把搜索预算耗尽，
//     其他候选再也没机会试，搜索直接停滞。
//
// 三者都不报错，只表现为「预算莫名超了」或「预算莫名不够」。
//
// 本 PR 只做判定层（内存账本 + 并发安全），不碰存储。
// 持久化（数据库事务、跨进程一致性）留给后续 PR —— 与状态机 PR 的分层理由相同：
// 判定层能脱离数据库单测，且存储层改动不破坏判定语义。

// BudgetLimits 是预算上限。0 表示不限制。
//
// 为什么 0 = 不限制而不是 0 = 一个都不许：
// 现有任务创建时可能不设置上限（MaxExperiments 默认 0）。
// 若 0 被当成「禁用」，所有旧任务立即无法运行。
type BudgetLimits struct {
	// MaxExperiments 是首次实验次数上限（不含重试）。
	MaxExperiments int
	// MaxRetries 是重试次数上限。
	//
	// 与 MaxExperiments 分池：重试不占用首次实验额度。
	// 理由见 §8.2 —— 一个卡在重试的候选不应拖死其他候选。
	MaxRetries int
}

// Reservation 是一次预算预占请求。
type Reservation struct {
	// ID 是预占标识（用于释放时匹配）。
	//
	// 必须由调用方保证唯一（通常是「候选 ID + 尝试序号」）。
	// 用 ID 而不是引用计数，是为了让释放动作幂等：
	// 重复释放同一个 ID 只生效一次。
	ID string
	// Experiments 是本次预占的实验次数。
	Experiments int
	// IsRetry 表示这是重试消耗（从重试池扣）。
	IsRetry bool
}

// BudgetUsage 是账本当前状态快照。
type BudgetUsage struct {
	ExperimentsReserved  int // 已预占（含已消耗部分）
	ExperimentsConsumed  int // 已确认消耗
	ExperimentsAvailable int // 剩余可用（不限制时为 -1）
	RetriesReserved      int
	RetriesConsumed      int
	RetriesAvailable     int
}

// BudgetLedger 是实验预算账本（内存态，并发安全）。
//
// 并发安全由 mutex 保证，而不是「乐观读取+重试」：
// 预算预占是一次性的原子决策，重试会引入「读到旧值 → 判断通过 → 写入失败 → 再判断」
// 的复杂路径，而 mutex 让它成为简单的临界区。
type BudgetLedger struct {
	mu     sync.Mutex
	limits BudgetLimits

	// 已预占（含已消耗）
	expReserved int
	expConsumed int
	// 重试池
	retryReserved int
	retryConsumed int

	// 活跃预占：ID → 预占量。释放时按 ID 查回，避免「释放了不属于自己的额度」
	active map[string]Reservation
}

// NewBudgetLedger 创建账本。
func NewBudgetLedger(limits BudgetLimits) *BudgetLedger {
	return &BudgetLedger{
		limits: limits,
		active: make(map[string]Reservation),
	}
}

// Reserve 预占预算。额度不足或 ID 重复时返回错误，且不改变账目。
//
// 原子性要求：检查余量与扣减必须在同一临界区内完成。
// 分开写（先查后扣）在并发下必然超卖 —— 两个 goroutine 都通过检查，
// 然后都扣减。
func (l *BudgetLedger) Reserve(r Reservation) error {
	if r.ID == "" {
		return fmt.Errorf("预占 ID 不能为空")
	}
	if r.Experiments < 0 {
		return fmt.Errorf("预占数量不能为负：%d", r.Experiments)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	// 重复 ID 拒绝：重试恢复、消息重复投递会产生重复请求。
	// 不拦的话一次申请扣两次额度。
	if _, exists := l.active[r.ID]; exists {
		return fmt.Errorf("预占 ID 重复：%s", r.ID)
	}

	if r.IsRetry {
		if l.limits.MaxRetries > 0 && l.retryReserved+r.Experiments > l.limits.MaxRetries {
			return fmt.Errorf("重试预算不足：已预占 %d，本次 %d，上限 %d",
				l.retryReserved, r.Experiments, l.limits.MaxRetries)
		}
		l.retryReserved += r.Experiments
	} else {
		if l.limits.MaxExperiments > 0 && l.expReserved+r.Experiments > l.limits.MaxExperiments {
			return fmt.Errorf("实验预算不足：已预占 %d，本次 %d，上限 %d",
				l.expReserved, r.Experiments, l.limits.MaxExperiments)
		}
		l.expReserved += r.Experiments
	}

	l.active[r.ID] = r
	return nil
}

// Release 释放预占，只把未使用的部分归还。
//
// used 表示实际消耗量：
//   - 预占 5，用了 2 → 消耗记 2，归还 3
//   - 预占 5，用了 0 → 消耗记 0，归还 5（实验未开始就被取消）
//
// 释放不存在的 ID 是 no-op 而非报错：
// 实验进程崩溃后重启会重新释放，报错只会让重试路径变复杂并产生噪音日志。
func (l *BudgetLedger) Release(id string, used Reservation) {
	l.mu.Lock()
	defer l.mu.Unlock()

	orig, exists := l.active[id]
	if !exists {
		return
	}
	delete(l.active, id)

	// 实际消耗不能超过预占（防止调用方传错数据导致账目为负）
	consumed := used.Experiments
	if consumed < 0 {
		consumed = 0
	}
	if consumed > orig.Experiments {
		consumed = orig.Experiments
	}

	if orig.IsRetry {
		l.retryConsumed += consumed
		l.retryReserved -= orig.Experiments - consumed
	} else {
		l.expConsumed += consumed
		l.expReserved -= orig.Experiments - consumed
	}
}

// Usage 返回账本快照。
func (l *BudgetLedger) Usage() BudgetUsage {
	l.mu.Lock()
	defer l.mu.Unlock()

	u := BudgetUsage{
		ExperimentsReserved: l.expReserved,
		ExperimentsConsumed: l.expConsumed,
		RetriesReserved:     l.retryReserved,
		RetriesConsumed:     l.retryConsumed,
	}

	// 不限制时用 -1 表示，避免调用方把「剩余 0」误判为已耗尽
	if l.limits.MaxExperiments > 0 {
		u.ExperimentsAvailable = l.limits.MaxExperiments - l.expReserved
	} else {
		u.ExperimentsAvailable = -1
	}
	if l.limits.MaxRetries > 0 {
		u.RetriesAvailable = l.limits.MaxRetries - l.retryReserved
	} else {
		u.RetriesAvailable = -1
	}

	return u
}

// Exhausted 表示实验预算是否已耗尽（供编排判断终止）。
//
// 只看实验池，不看重试池：重试耗尽不代表搜索该停 ——
// 只是这个候选不能再重试，仍可继续试新候选。
func (l *BudgetLedger) Exhausted() bool {
	if l.limits.MaxExperiments <= 0 {
		return false // 不限制
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.expReserved >= l.limits.MaxExperiments
}

// HasPendingReservations 表示是否还有未释放的预占（供崩溃恢复审计）。
func (l *BudgetLedger) HasPendingReservations() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.active) > 0
}

// PendingReservations 返回未释放的预占列表（供崩溃恢复时核对）。
func (l *BudgetLedger) PendingReservations() []Reservation {
	l.mu.Lock()
	defer l.mu.Unlock()

	out := make([]Reservation, 0, len(l.active))
	for _, r := range l.active {
		out = append(out, r)
	}
	return out
}

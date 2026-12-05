package agent

import (
	"fmt"

	"rsi-platform/internal/optimizer"
)

// 本文件实现 budgetGate：在 agent 主循环里接入 BudgetLedger 的薄封装。
//
// 设计依据：docs/design/evolution-core-flow-design.md §8
//
// 为什么要在 BudgetLedger 之上再包一层——
//
// BudgetLedger 的接口是「Reserve(id, n) / Release(id, used)」，
// 而 agent 主循环的心智是「这次候选能不能跑？跑完了/没跑成」。
// 直接调账本会让循环里塞满 ID 拼装、重复释放防护、nil 判断。
//
// gate 只做三件事：
//  1. beginAttempt 返回一个 ID（空 = 拒绝），把「能不能跑」变成一次调用
//  2. endAttempt(id, ok) 按实际结果释放
//  3. nil 安全 —— 现有大量测试不关心预算，强制都传账本会让几十个测试要改
//
// 为什么现有 len(evals) 判断不够——
//
//  1. 实验中途失败被 delete(tested) 后重试：evals 没增加，但实验跑了
//     → 实际次数超过上限
//  2. 续跑时 evals 从检查点恢复，「已经烧掉几次实验」无法还原
//     → 续跑后又能跑满一整个预算，总次数翻倍
//
// 账本记的是「预占/消耗」，比 len(evals) 更接近真实资源使用。

// budgetGate 是预算门（nil 安全）。
type budgetGate struct {
	ledger *optimizer.BudgetLedger
	// seq 用于生成唯一的预占 ID（同一候选可能重试多次）
	seq int
}

// newBudgetGate 创建预算门。
func newBudgetGate(limits optimizer.BudgetLimits) *budgetGate {
	return &budgetGate{ledger: optimizer.NewBudgetLedger(limits)}
}

// newBudgetGateFromUsage 从已有消耗创建预算门（续跑用）。
//
// consumed 是「已经完成的实验次数」（从检查点的 evals 数量得到）。
// 先预占后立即由相等数量释放为消耗，等价于「起始消耗 = consumed」。
func newBudgetGateFromUsage(limits optimizer.BudgetLimits, consumed int) *budgetGate {
	g := newBudgetGate(limits)
	if consumed <= 0 {
		return g
	}
	// 用一次预占+释放把消耗基线写进账本。
	// 不直接改 ledger 内部字段：账本不暴露 setter，避免外部绕过预占规则。
	const baselineID = "__resume_baseline__"
	r := optimizer.Reservation{ID: baselineID, Experiments: consumed}
	if err := g.ledger.Reserve(r); err == nil {
		g.ledger.Release(baselineID, r) // 全部记为已消耗
	}
	return g
}

// beginAttempt 申请一次实验。返回空串表示预算不足，调用方应停止。
//
// 返回的 ID 必须交给 endAttempt 或 cancelAttempt，否则额度永不归还
// （账本会在 PendingReservations 里留着，便于崩溃恢复审计）。
func (g *budgetGate) beginAttempt(candidateKey string) string {
	if g == nil || g.ledger == nil {
		return "no-budget-control"
	}
	g.seq++
	id := fmt.Sprintf("attempt-%s-%d", candidateKey, g.seq)

	err := g.ledger.Reserve(optimizer.Reservation{ID: id, Experiments: 1})
	if err != nil {
		return ""
	}
	return id
}

// beginRetry 申请一次重试（走独立池）。
func (g *budgetGate) beginRetry(candidateKey string) string {
	if g == nil || g.ledger == nil {
		return "no-budget-control"
	}
	g.seq++
	id := fmt.Sprintf("retry-%s-%d", candidateKey, g.seq)

	err := g.ledger.Reserve(optimizer.Reservation{ID: id, Experiments: 1, IsRetry: true})
	if err != nil {
		return ""
	}
	return id
}

// endAttempt 结束一次尝试。succeeded 为 false 时同样记为已消耗。
//
// 为什么失败也消耗：失败的实验同样占用了机器时间、构建资源、数据准备。
// 不记账的话「失败重试」可以无限循环烧资源，而账本显示「还很宽裕」。
func (g *budgetGate) endAttempt(id string, succeeded bool) {
	if g == nil || g.ledger == nil || id == "" {
		return
	}
	// 无论成败都记为消耗 1（预占量 1）
	g.ledger.Release(id, optimizer.Reservation{ID: id, Experiments: 1})
	_ = succeeded // 保留参数以表达意图；当前两种结果都全额消耗
}

// cancelAttempt 取消一次尚未执行的尝试（归还额度）。
//
// 与 endAttempt 的区别：这是「没跑」，所以消耗记 0。
func (g *budgetGate) cancelAttempt(id string) {
	if g == nil || g.ledger == nil || id == "" {
		return
	}
	g.ledger.Release(id, optimizer.Reservation{ID: id, Experiments: 0})
}

// exhausted 表示实验预算是否已耗尽。
func (g *budgetGate) exhausted() bool {
	if g == nil || g.ledger == nil {
		return false
	}
	return g.ledger.Exhausted()
}

// usage 返回账本快照（nil 时返回零值）。
func (g *budgetGate) usage() optimizer.BudgetUsage {
	if g == nil || g.ledger == nil {
		return optimizer.BudgetUsage{}
	}
	return g.ledger.Usage()
}

// describe 返回可读摘要（供事件流展示）。
func (g *budgetGate) describe() string {
	if g == nil || g.ledger == nil {
		return "预算：未启用控制"
	}
	u := g.usage()
	avail := "不限"
	if u.ExperimentsAvailable >= 0 {
		avail = fmt.Sprintf("%d", u.ExperimentsAvailable)
	}
	return fmt.Sprintf("预算：已用 %d，剩余 %s", u.ExperimentsConsumed, avail)
}

// errBudgetExhausted 表示实验预算耗尽，搜索应正常结束而非失败。
//
// 与真正的错误区分：预算耗尽是**预期内的正常终止**，调用方应把
// 已有结果照常产出（报告里写「预算耗尽」），而不是当作失败丢弃全部成果。
var errBudgetExhausted = fmt.Errorf("实验预算已耗尽")

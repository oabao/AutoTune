package controlplane

import (
	"fmt"
	"sort"
)

// 本文件实现 ①-B 预算账本的快照与恢复。
//
// 为什么需要它：
//
//	BudgetPool 之前只活在内存里。进程重启后归零，
//	已花的钱「消失」，账面显示预算还很充足 ——
//	后续组按满额继续跑，实际早已超额。
//
// 恢复的正确性依赖「快照包含全部账目状态」：
// Limit / Reserved / Consumed / 活跃预占 / 子池 / 冻结标记，
// 少任何一项都会让恢复后的账面与重启前不一致。

// ReservationSnapshot 是一条活跃预占的快照。
//
// 必须包含 ID：不恢复活跃预占的话，重启后这些预占永远无法释放 ——
// 「预占量」还在账上，但没有任何 ID 可以引用它。
// 结果是预算永久悬空，且账面查不出原因。
type ReservationSnapshot struct {
	ID     string       `json:"id"`
	Amount BudgetVector `json:"amount"`
}

// BudgetSnapshot 是预算池的完整快照（含递归子池）。
type BudgetSnapshot struct {
	PoolID   string       `json:"pool_id"`
	Name     string       `json:"name"`
	Limit    BudgetVector `json:"limit"`
	Reserved BudgetVector `json:"reserved"`
	Consumed BudgetVector `json:"consumed"`
	Frozen   bool         `json:"frozen"`

	Children []BudgetSnapshot      `json:"children,omitempty"`
	Active   []ReservationSnapshot `json:"active,omitempty"`
}

// Snapshot 生成预算池的递归快照。
//
// 子池按 ID 排序：不排序的话 map 遍历顺序随机，
// 同一账本两次快照的内容顺序不同 —— 做哈希比对时永远不相等，
// 而人工 diff 又看不出差别。
func (p *BudgetPool) Snapshot() BudgetSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()

	snap := BudgetSnapshot{
		PoolID:   p.id,
		Name:     p.name,
		Limit:    p.limit,
		Reserved: BudgetVector{Experiments: p.reserved, Retries: p.reservedR},
		Consumed: BudgetVector{Experiments: p.consumed, Retries: p.consumedR},
		Frozen:   p.frozen,
	}

	// 活跃预占
	ids := make([]string, 0, len(p.active))
	for id := range p.active {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		snap.Active = append(snap.Active, ReservationSnapshot{
			ID:     id,
			Amount: p.active[id].Amount,
		})
	}

	// 子池（按 ID 排序保证确定性）
	childIDs := make([]string, 0, len(p.children))
	for id := range p.children {
		childIDs = append(childIDs, id)
	}
	sort.Strings(childIDs)
	for _, id := range childIDs {
		snap.Children = append(snap.Children, p.children[id].Snapshot())
	}

	return snap
}

// RestoreBudgetPool 从快照重建预算池。
//
// 恢复前先校验一致性。静默接受矛盾快照等于让账本失去约束力：
// Consumed > Limit 被接受后，后续所有可用量计算都是负数，
// 而「可用量为负」在业务上会被当成「预算充足」的反面 ——
// 实际是数据坏了，不是预算不够。
func RestoreBudgetPool(snap BudgetSnapshot) (*BudgetPool, error) {
	p, err := restoreBudgetPool(snap)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func restoreBudgetPool(snap BudgetSnapshot) (*BudgetPool, error) {
	// 一致性校验
	if snap.Consumed.Experiments > snap.Limit.Experiments {
		return nil, fmt.Errorf("快照损坏：池 %s 已消耗 %d 超过上限 %d",
			snap.PoolID, snap.Consumed.Experiments, snap.Limit.Experiments)
	}
	if snap.Consumed.Retries > snap.Limit.Retries {
		return nil, fmt.Errorf("快照损坏：池 %s 已消耗重试 %d 超过上限 %d",
			snap.PoolID, snap.Consumed.Retries, snap.Limit.Retries)
	}
	if snap.Reserved.Experiments > snap.Limit.Experiments {
		return nil, fmt.Errorf("快照损坏：池 %s 预占 %d 超过上限 %d",
			snap.PoolID, snap.Reserved.Experiments, snap.Limit.Experiments)
	}
	if snap.Reserved.Retries > snap.Limit.Retries {
		return nil, fmt.Errorf("快照损坏：池 %s 预占重试 %d 超过上限 %d",
			snap.PoolID, snap.Reserved.Retries, snap.Limit.Retries)
	}

	// 子池额度之和不能超过父池
	var childSum BudgetVector
	for _, c := range snap.Children {
		childSum.Experiments += c.Limit.Experiments
		childSum.Retries += c.Limit.Retries
	}
	// 子池额度记在父池的 reserved 里（「划走」），所以
	// 子池 Limit 之和不应超过父池 Limit。
	if childSum.Experiments > snap.Limit.Experiments {
		return nil, fmt.Errorf("快照损坏：池 %s 子池额度合计 %d 超过父池上限 %d",
			snap.PoolID, childSum.Experiments, snap.Limit.Experiments)
	}
	if childSum.Retries > snap.Limit.Retries {
		return nil, fmt.Errorf("快照损坏：池 %s 子池额度重试合计 %d 超过父池上限 %d",
			snap.PoolID, childSum.Retries, snap.Limit.Retries)
	}

	p := &BudgetPool{
		id:        snap.PoolID,
		name:      snap.Name,
		limit:     snap.Limit,
		reserved:  snap.Reserved.Experiments,
		reservedR: snap.Reserved.Retries,
		consumed:  snap.Consumed.Experiments,
		consumedR: snap.Consumed.Retries,
		frozen:    snap.Frozen,
		children:  map[string]*BudgetPool{},
		active:    map[string]*budgetReservation{},
	}

	// 恢复活跃预占
	for _, r := range snap.Active {
		p.active[r.ID] = &budgetReservation{
			ID:     r.ID,
			Amount: r.Amount,
		}
	}

	// 恢复子池，并重新挂上父指针
	//
	// 父指针必须重挂：不挂的话子池消耗不会向上传播，
	// 任务级总账本永远显示「没花」，直到某刻突然发现超额。
	for _, c := range snap.Children {
		child, err := restoreBudgetPool(c)
		if err != nil {
			return nil, fmt.Errorf("恢复子池 %s 失败：%w", c.PoolID, err)
		}
		child.parent = p
		p.children[c.PoolID] = child
	}

	return p, nil
}

// Children 返回子池映射（只读用途，不要直接改）。
func (p *BudgetPool) Children() map[string]*BudgetPool {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[string]*BudgetPool, len(p.children))
	for id, c := range p.children {
		out[id] = c
	}
	return out
}

// Parent 返回父池（nil 表示任务级根池）。
func (p *BudgetPool) Parent() *BudgetPool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.parent
}

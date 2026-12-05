package controlplane

import (
	"errors"
	"fmt"
	"sync"
)

// 本文件实现 ①-B 的层级预算账本。
//
// 设计依据：docs/design/evolution-core-flow-design.md §8
//
// 为什么必须分五级而不是一个总账本：
//
//	一个总账本无法回答「这组假设花掉多少」。
//	而 ② 在组级决策时必须知道「本组预算是否耗尽」——
//	否则它会一直生成候选直到全局预算用完，
//	第一组就把整个任务的预算吃掉，后面几组无预算可用。
//
// 层级结构：
//
//	①-B 任务级总账本
//	  └── ② 假设组预算池
//	       └── ③ 候选逻辑预算池
//	            └── ④ 实验尝试预算池
//	                 └── retry 重试预算池
//
// 与 optimizer.BudgetLedger 的关系：
//
//	那个是二级账本（实验/重试），面向单次优化任务。
//	本文件是五级账本，面向多组假设的进化任务。
//	两者不合并：合并会让「组」这个概念渗进 optimizer 包，
//	而那是个纯粹的统计/搜索包，不该知道假设组的存在。

// BudgetVector 是预算向量（多维额度）。
//
// 用向量而不是单个数字：
// 实验次数、重试次数、token 消耗、wall-clock 时间
// 这几类预算的消耗速率完全不同，合成一个数字无法约束其中任意一个。
type BudgetVector struct {
	Experiments int `json:"experiments"`
	Retries     int `json:"retries"`
}

// Sub 逐项相减。
func (v BudgetVector) Sub(o BudgetVector) BudgetVector {
	return BudgetVector{
		Experiments: v.Experiments - o.Experiments,
		Retries:     v.Retries - o.Retries,
	}
}

// Add 逐项相加。
func (v BudgetVector) Add(o BudgetVector) BudgetVector {
	return BudgetVector{
		Experiments: v.Experiments + o.Experiments,
		Retries:     v.Retries + o.Retries,
	}
}

// Gte 判断 v 是否逐项 >= o。
func (v BudgetVector) Gte(o BudgetVector) bool {
	return v.Experiments >= o.Experiments && v.Retries >= o.Retries
}

// IsNegative 判断是否有负分量。
func (v BudgetVector) IsNegative() bool {
	return v.Experiments < 0 || v.Retries < 0
}

// BudgetUsage 是账本状态快照。
type BudgetUsage struct {
	ExperimentsReserved  int
	ExperimentsConsumed  int
	ExperimentsAvailable int
	RetriesReserved      int
	RetriesConsumed      int
	RetriesAvailable     int
}

// budgetReservation 是一次预占记录。
type budgetReservation struct {
	ID     string
	Amount BudgetVector
	// released 标记已释放：重复释放只生效一次。
	//
	// 必须显式标记而不是靠「从 map 里删除」：
	// 删除后第二次释放查不到记录，就可能被当成「新预占」再扣一次。
	released bool
}

// BudgetPool 是一个层级的预算池。
type BudgetPool struct {
	mu   sync.Mutex
	id   string
	name string

	// parent 是父池（nil 表示任务级）。
	//
	// 消耗要向上传播：父池必须看到子池实际花了多少，
	// 否则任务级总账本永远显示「没花」，
	// 直到某一刻突然发现超额。
	parent *BudgetPool

	limit BudgetVector
	// reserved 是当前已预占（含已消耗部分）。
	//
	// 语义：预占时增加，释放时按「预占量 - 实际用量」归还。
	// 用「含已消耗」而非「未消耗部分」：这样 available = limit - reserved，
	// 计算简单且不会出现「消耗了但预占已清」的中间态。
	reserved int
	reservedR int
	consumed int
	consumedR int

	// children 是子池。
	children map[string]*BudgetPool

	// active 是活跃预占，释放时按 ID 查回。
	active map[string]*budgetReservation

	// frozen 表示池被冻结（任务暂停）。
	//
	// 冻结不释放已有预占，只禁止新增 —— 这两个动作不能混：
	//   释放 = 钱回到池子，别的组可以拿走
	//   冻结 = 钱还在，但不许再花
	//
	// 暂停后要恢复。若把预占释放掉，恢复时额度可能已被别的组拿走，
	// 直接「预算不足」失败 —— 暂停就变成了取消。
	frozen bool
}

// ErrBudgetPoolFrozen 表示预算池被冻结，拒绝新增预占。
var ErrBudgetPoolFrozen = errors.New("预算池已冻结（任务暂停中），禁止新增预占")

// NewBudgetPool 创建预算池。
func NewBudgetPool(id, name string, limit BudgetVector) *BudgetPool {
	return &BudgetPool{
		id:       id,
		name:     name,
		limit:    limit,
		children: map[string]*BudgetPool{},
		active:   map[string]*budgetReservation{},
	}
}

// ID 返回池标识。
func (p *BudgetPool) ID() string { return p.id }

// Name 返回池名称。
func (p *BudgetPool) Name() string { return p.name }

// Depth 返回层级深度（任务级为 1）。
func (p *BudgetPool) Depth() int {
	d := 1
	for cur := p.parent; cur != nil; cur = cur.parent {
		d++
	}
	return d
}

// Limit 返回总额度。
func (p *BudgetPool) Limit() BudgetVector {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.limit
}

// Available 返回剩余可用额度。
func (p *BudgetPool) Available() BudgetVector {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.availableLocked()
}

// availableLocked 是 Available 的无锁版本（调用方已持锁）。
//
// 只减 p.reserved，**不再减子池预占**。
//
// 为什么：AllocateChild 时已经把子池额度记进父池的 p.reserved（「划走」）。
// 若这里再减一遍子池的 reserved，就是重复扣减 ——
// 子池每预占一次，父池可用会被扣两次。
//
// 修正前实测：父池 10、划给子池 6 后 available=4（对）；
// 子池再预占 2，父池 available 变成 2（错，应为 4）。
func (p *BudgetPool) availableLocked() BudgetVector {
	return BudgetVector{
		Experiments: p.limit.Experiments - p.reserved,
		Retries:     p.limit.Retries - p.reservedR,
	}
}

// Usage 返回使用情况快照。
func (p *BudgetPool) Usage() BudgetUsage {
	p.mu.Lock()
	defer p.mu.Unlock()
	avail := p.availableLocked()
	return BudgetUsage{
		ExperimentsReserved:  p.reserved,
		ExperimentsConsumed:  p.consumed,
		ExperimentsAvailable: avail.Experiments,
		RetriesReserved:      p.reservedR,
		RetriesConsumed:      p.consumedR,
		RetriesAvailable:     avail.Retries,
	}
}

// AllocateChild 创建子池。
//
// 分配时立即从父池「划走」额度（记入父池 reserved），
// 而不是等到子池真正预占时再扣 ——
// 那样两个子池可能各自看到「父池还有 8」然后各要 8，合计 16 超额。
func (p *BudgetPool) AllocateChild(id string, amount BudgetVector) (*BudgetPool, error) {
	if amount.IsNegative() {
		return nil, fmt.Errorf("子池额度不能为负：%+v", amount)
	}
	if p.IsFrozen() {
		return nil, ErrBudgetPoolFrozen
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	// 检查与划扣在同一临界区完成。
	//
	// 分开写（先查后扣）在并发下必然超卖 ——
	// 两个 goroutine 都通过检查，然后都划扣。
	avail := p.availableLocked()
	if !avail.Gte(amount) {
		return nil, fmt.Errorf("父池 %s 余量不足：需要 %+v，可用 %+v", p.id, amount, avail)
	}

	if _, exists := p.children[id]; exists {
		return nil, fmt.Errorf("子池 %s 已存在", id)
	}

	child := &BudgetPool{
		id:       id,
		name:     id,
		parent:   p,
		limit:    amount,
		children: map[string]*BudgetPool{},
		active:   map[string]*budgetReservation{},
	}
	p.children[id] = child
	// 从父池「划走」：记入父池的 reserved
	p.reserved += amount.Experiments
	p.reservedR += amount.Retries

	return child, nil
}

// Reserve 预占额度。
//
// 检查余量与扣减在同一临界区内完成 —— 分开写必然超卖。
func (p *BudgetPool) Reserve(amount BudgetVector) (*BudgetReservation, error) {
	if amount.IsNegative() {
		return nil, fmt.Errorf("预占额度不能为负：%+v", amount)
	}
	if p.IsFrozen() {
		return nil, ErrBudgetPoolFrozen
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	avail := p.availableLocked()
	if !avail.Gte(amount) {
		return nil, fmt.Errorf("预算池 %s 余量不足：需要 %+v，可用 %+v", p.id, amount, avail)
	}

	p.reserved += amount.Experiments
	p.reservedR += amount.Retries

	res := &budgetReservation{
		ID:     fmt.Sprintf("%s-%d", p.id, len(p.active)+1),
		Amount: amount,
	}
	p.active[res.ID] = res

	return &BudgetReservation{ID: res.ID, Amount: amount, pool: p}, nil
}

// BudgetReservation 是一次预占的句柄。
type BudgetReservation struct {
	ID     string       `json:"id"`
	Amount BudgetVector `json:"amount"`
	pool   *BudgetPool
}

// Release 释放预占，used 是实际消耗量。
//
// 未使用的部分归还给池，已使用的部分记为 consumed。
// 重复释放同一个 ID 只生效一次 —— 否则一次误调用就能把额度「刷」回来，
// 账本完全失去约束力。
func (p *BudgetPool) Release(id string, used BudgetVector) {
	p.mu.Lock()
	res, ok := p.active[id]
	if !ok || res.released {
		p.mu.Unlock()
		return
	}
	res.released = true

	// 实际用量不能超过预占量：超了说明调用方在「用完再报」，
	// 那会把账目扣成负数。
	useE, useR := used.Experiments, used.Retries
	if useE > res.Amount.Experiments {
		useE = res.Amount.Experiments
	}
	if useR > res.Amount.Retries {
		useR = res.Amount.Retries
	}
	if useE < 0 {
		useE = 0
	}
	if useR < 0 {
		useR = 0
	}

	// 归还「预占 - 已用」
	p.reserved -= res.Amount.Experiments - useE
	p.reservedR -= res.Amount.Retries - useR
	p.consumed += useE
	p.consumedR += useR
	p.mu.Unlock()

	// 消耗向上传播
	//
	// 父池必须知道子池实际花了多少，否则任务级总账本永远显示「没花」。
	// 注意：只传播 consumed，不传播 reserved ——
	// 子池的 reserved 已经在 AllocateChild 时计入父池了，
	// 再传播一次会重复计算。
	if useE != 0 || useR != 0 {
		p.propagateConsumed(BudgetVector{Experiments: useE, Retries: useR})
	}
}

// propagateConsumed 把消耗向上传播给所有祖先池。
func (p *BudgetPool) propagateConsumed(used BudgetVector) {
	for cur := p.parent; cur != nil; cur = cur.parent {
		cur.mu.Lock()
		cur.consumed += used.Experiments
		cur.consumedR += used.Retries
		cur.mu.Unlock()
	}
}

// ReleaseAll 释放本池全部未释放的预占。
//
// 任务终止时调用。不释放的话，那份额度会永久悬空 ——
// 重启后新任务拿不到，而老任务已经不在了，没人会去释放它。
func (p *BudgetPool) ReleaseAll() {
	p.mu.Lock()
	ids := make([]string, 0, len(p.active))
	for id, r := range p.active {
		if !r.released {
			ids = append(ids, id)
		}
	}
	p.mu.Unlock()

	for _, id := range ids {
		// 视为「全部未使用」直接归还
		p.Release(id, BudgetVector{})
	}

	// 递归处理子池
	p.mu.Lock()
	children := make([]*BudgetPool, 0, len(p.children))
	for _, c := range p.children {
		children = append(children, c)
	}
	p.mu.Unlock()

	for _, c := range children {
		c.ReleaseAll()
	}
}

// Freeze 冻结预算池：保留已有预占，禁止新增。
//
// 用于任务暂停。为什么不释放预占：
//
//	释放后额度回到池子，其他组会把它拿走；
//	恢复时按原计划继续跑，却发现额度不足 ——
//	暂停变成了取消，只是延迟到恢复时才报错。
//
// 冻结期间真正要防的是「预算在无人监督时被花掉」，
// 所以只禁止新增，不动已有账目。
func (p *BudgetPool) Freeze() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.frozen {
		return nil // 幂等
	}
	p.frozen = true
	// 子池同步冻结：只冻结父池的话，子池仍可预占，
	// 而子池的预占会记账到父池 —— 冻结形同虚设。
	for _, c := range p.children {
		if err := c.Freeze(); err != nil {
			return err
		}
	}
	return nil
}

// Unfreeze 解冻预算池。
func (p *BudgetPool) Unfreeze() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.frozen {
		return nil // 幂等
	}
	p.frozen = false
	for _, c := range p.children {
		if err := c.Unfreeze(); err != nil {
			return err
		}
	}
	return nil
}

// IsFrozen 返回是否被冻结。
func (p *BudgetPool) IsFrozen() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.frozen
}

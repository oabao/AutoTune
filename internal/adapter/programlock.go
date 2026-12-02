package adapter

import (
	"fmt"
	"reflect"
	"sync"
)

// 本文件解决「并发任务共享同一个 Adapter 实例」带来的状态竞态。
//
// 背景（真机事故 + 代码取证）：Adapter 是进程级单例（bootstrap 只 New() 一次，
// Registry.Get / controlplane.Resolve 返回的都是同一个指针）。而「参数实验」需要
// 把候选配置落到工程里，这依赖适配器实例上的**可变状态**：
//   - rustadapter.snapshot / snapshotValid（回滚要恢复的配置快照）
//   - rustadapter.tomlBackups（被改写的 Cargo.toml 原文）
//
// 两个任务并发跑同一个 Adapter 时，这套状态会互相覆盖：
//
//	A: apply(opt_level=z)   → 快照=A 之前的配置，备份=A 的 Cargo.toml
//	B: apply(lto=fat)       → 认为已有快照，不再快照（快照仍是 A 的）
//	A: rollback             → 恢复「所有」备份并清空整个 tomlBackups + 快照
//	B: 此时工程文件已被改回原样 → B 的实验其实在测基线配置（假数据）
//	B: rollback             → 没有快照/备份了 → rolled_back=false，B 的改动无人负责
//
// 结果比「跑不通」更糟：用户工程被静默污染，且实验数据失真。
//
// 因此需要一把「同一个 Adapter 实例上，apply → 实验 → rollback 串行」的锁。
//
// 为什么锁粒度是 Adapter 实例而不是 workDir：竞态状态挂在实例上，而不是目录上。
// 按 workDir 加锁只能防「同一工程」，防不住「同一实例服务的两个不同工程」
// （同一语言的两个程序共用 rustadapter 单例，快照一样会被踩）。
// 不同语言适配器是不同实例，因此**不同程序（不同语言）仍然并行**。

// adapterLockEntry 是一把适配器独占锁及其引用计数。
type adapterLockEntry struct {
	mu   sync.Mutex
	refs int
}

var (
	adapterLocksMu sync.Mutex
	adapterLocks   = make(map[string]*adapterLockEntry, 8)
)

// LockAdapter 取得该 Adapter 实例的独占执行权，返回幂等的释放函数。
//
// 语义：
//   - 同一 Adapter 实例上「apply → 实验 → rollback」串行（保证快照不被别的任务清掉）；
//   - 不同 Adapter 实例之间互不阻塞（不同语言的程序仍可真正并行）；
//   - 返回的 unlock 可重复调用（内部 sync.Once），也可直接 defer（含 panic 路径）。
//
// 调用方必须在**注册 rollback 之前**注册 defer unlock，保证「先回滚、后放锁」
// （LIFO：先注册的先执行… 见 agent.Runner.Run 的 defer 顺序注释）。
func LockAdapter(a Adapter) (unlock func()) {
	key, ok := adapterLockKey(a)
	if !ok {
		// nil 或非指针实现：没有可共享的实例状态，退化为无锁。
		return func() {}
	}
	adapterLocksMu.Lock()
	e, exists := adapterLocks[key]
	if !exists {
		e = &adapterLockEntry{}
		adapterLocks[key] = e
	}
	e.refs++
	adapterLocksMu.Unlock()

	e.mu.Lock()
	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Unlock()
			// 先放锁再减引用：等待者已经在 LockAdapter 里加过引用（refs ≥ 1），
			// 因此不会出现「删表项的同时有等待者持有旧表项」的 ABA 问题。
			adapterLocksMu.Lock()
			e.refs--
			if e.refs <= 0 {
				delete(adapterLocks, key)
			}
			adapterLocksMu.Unlock()
		})
	}
}

// adapterLockKey 返回 Adapter 实例的身份键（类型名 + 指针地址）。
//
// 用字符串键而不是把 Adapter 放进 map：接口值只在动态类型可比较时才能做 map 键，
// 且以 Adapter 作键会让锁表长期持有实例引用；字符串键没有这两个问题。
func adapterLockKey(a Adapter) (string, bool) {
	if a == nil {
		return "", false
	}
	v := reflect.ValueOf(a)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return "", false
	}
	return fmt.Sprintf("%s@%x", reflect.TypeOf(a).String(), v.Pointer()), true
}

// adapterLockCount 返回当前仍被引用的锁条目数（仅用于测试断言「无泄漏」）。
func adapterLockCount() int {
	adapterLocksMu.Lock()
	defer adapterLocksMu.Unlock()
	return len(adapterLocks)
}

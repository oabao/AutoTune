package worker

import (
	"sort"
	"time"
)

// 本文件实现 Lease 的快照与恢复，补齐「重启后租约丢失」的缺口。
//
// 设计依据：docs/design/evolution-core-flow-design.md §11；
// codex 评审指出的「执行平面最明显缺口」。
//
// 问题现状——
//
// Hydrate() 只恢复 Worker，Lease 完全在内存里。进程重启后：
//   - 正在运行的 Job 变成孤儿（没人知道它还占着资源）
//   - Worker 的 CPU/内存占用账消失 → 调度器看到「全空闲」→ 资源超卖
//   - Job 不知道自己已失去租约 → 继续跑，结果无人接收
//
// 这些都不会报错，只表现为「任务卡住」或「资源莫名耗尽」——
// 是最难排查的一类问题。
//
// 本文件不改变「内存权威」的既有设计，只补「重启恢复」这条路径：
// 内存仍是运行时权威，DB 快照用于重启后重建。

// LeaseSnapshot 返回当前所有 Lease 的副本，按 LeaseID 稳定排序。
//
// 为什么返回副本而不是内部指针：
// 调用方拿到快照后通常要序列化落库，若共享底层对象，
// 序列化过程中的任何修改都会污染 Manager 内部状态。
//
// 为什么排序：
// 快照会被哈希/比对（判断「重启前后状态是否一致」）。
// map 遍历顺序不确定会让同一状态产生不同输出，导致
// 状态指纹永远不匹配，且测试随机失败。
func (m *Manager) LeaseSnapshot() []Lease {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]Lease, 0, len(m.leases))
	for _, l := range m.leases {
		out = append(out, *l) // 值拷贝
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].LeaseID < out[j].LeaseID
	})
	return out
}

// RestoreLeases 从快照恢复 Lease。
//
// 三条丢弃规则（顺序即语义）：
//  1. 已过期的 Lease 丢弃 —— 对应 Job 已失去执行权，
//     恢复后会让调度器以为资源仍被占用，永远不释放
//  2. Worker 不存在的 Lease 丢弃 —— Worker 已下线（可能被移出集群），
//     恢复后调度器会一直等一个永远不回来的 Worker
//  3. 已存在的 LeaseID 覆盖而非累加 —— 保证幂等，
//     避免重试恢复时资源占用翻倍
//
// 恢复后必须同步更新 Worker 的资源占用账，否则调度器
// 看到全空闲会把资源再分配一遍（超卖）。
func (m *Manager) RestoreLeases(snapshot []Lease) {
	if len(snapshot) == 0 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()

	// 先清空现有 Lease 的资源账，再按快照重建。
	// 这样重复调用 RestoreLeases 是幂等的（不会累加）。
	for _, l := range m.leases {
		if w, ok := m.workers[l.WorkerID]; ok && w != nil {
			releaseWorkerResources(w, l.CPU, l.MemoryMB)
		}
	}
	m.leases = make(map[string]*Lease, len(snapshot))

	for i := range snapshot {
		l := snapshot[i]

		// 规则 1：过期丢弃
		if !l.ExpiresAt.After(now) {
			continue
		}

		// 规则 2：Worker 不存在丢弃
		w, ok := m.workers[l.WorkerID]
		if !ok || w == nil {
			continue
		}

		// 规则 3：占用资源账
		lease := l // 值拷贝，避免调用方后续修改快照污染内部
		m.leases[lease.LeaseID] = &lease
		occupyWorkerResources(w, lease.CPU, lease.MemoryMB)
	}
}

// GetLease 查一个 Lease。
func (m *Manager) GetLease(leaseID string) (Lease, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	l, ok := m.leases[leaseID]
	if !ok {
		return Lease{}, false
	}
	return *l, true
}

// ResourceUsage 返回某个 Worker 当前的资源占用。
type ResourceUsage struct {
	CPUUsed      int
	MemoryUsedMB int
}

// ResourceUsage 汇总某个 Worker 上所有 Lease 的资源占用。
//
// 从 Lease 反算而不是单独维护计数器：单一真相来源。
// 如果另存一个计数器，Lease 释放与计数器扣减之间任何一处漏写
// 都会造成账目漂移，且漂移后表现为「资源越用越少」，无法自愈。
func (m *Manager) ResourceUsage(workerID string) ResourceUsage {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var u ResourceUsage
	for _, l := range m.leases {
		if l.WorkerID == workerID {
			u.CPUUsed += l.CPU
			u.MemoryUsedMB += l.MemoryMB
		}
	}
	return u
}

// occupyWorkerResources 把 Lease 占用的资源从 Worker 可用量里扣掉。
//
// Worker.Resources 记录的是**可用量**（CPUAvailable / MemoryAvailableMB），
// 不是已用量。因此占用 = 可用量减少。
//
// 为什么从可用量反推而另存一个「已用」计数器：
// 单一真相来源。若另存计数器，Lease 释放与计数器回加之间任何一处漏写
// 都会造成账目漂移，漂移后表现为「可用量越用越少」，无法自愈。
func occupyWorkerResources(w *Worker, cpu, memMB int) {
	w.Resources.CPUAvailable -= cpu
	if w.Resources.CPUAvailable < 0 {
		w.Resources.CPUAvailable = 0
	}
	w.Resources.MemoryAvailableMB -= memMB
	if w.Resources.MemoryAvailableMB < 0 {
		w.Resources.MemoryAvailableMB = 0
	}
}

// releaseWorkerResources 归还资源（不超过总量上限）。
//
// 上限保护的理由：历史上若有 Lease 未经 occupy 就 release，
// 直接加会让可用量超过总量，调度器因此超额派单。
func releaseWorkerResources(w *Worker, cpu, memMB int) {
	w.Resources.CPUAvailable += cpu
	if w.Resources.CPUAvailable > w.Resources.CPUTotal {
		w.Resources.CPUAvailable = w.Resources.CPUTotal
	}
	w.Resources.MemoryAvailableMB += memMB
	if w.Resources.MemoryAvailableMB > w.Resources.MemoryTotalMB {
		w.Resources.MemoryAvailableMB = w.Resources.MemoryTotalMB
	}
}

// LeaseIsExpired 判断 Lease 是否已过期（供 Reconciler 使用）。
func LeaseIsExpired(l Lease, now time.Time) bool {
	return !l.ExpiresAt.After(now)
}

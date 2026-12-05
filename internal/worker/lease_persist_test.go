package worker

import (
	"testing"
	"time"
)

// 本文件是「Lease 持久化与恢复」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §11；
// codex 评审指出的「执行平面最明显缺口」。
//
// 现状：Hydrate() 只恢复 Worker，**Lease 完全没持久化**。
// 进程重启后：
//   - 所有 Lease 丢失 → 正在运行的 Job 变成孤儿
//   - Worker 上的 CPU/内存占用记录消失 → 资源被重复分配（超卖）
//   - Job 不知道自己的租约已失效 → 继续跑，结果无人接收
//
// 这些都不会报错，只会表现为「任务卡住」或「资源莫名耗尽」。

// TestHydrateRestoresLeases 钉住：Hydrate 必须恢复 Lease，不只是 Worker。
//
// 这是本 PR 的核心。如果只恢复 Worker，重启后调度器看到一个「空闲」的 Worker，
// 会继续往上派新 Job —— 而那个 Worker 上其实还有跑着的旧 Job，
// 结果是资源超卖 + 两个 Job 互相干扰。
func TestHydrateRestoresLeases(t *testing.T) {
	m := NewManager(time.Minute)
	_ = m.Register(&Worker{ID: "worker-1", Status: StatusReady,
		Resources: Resources{CPUTotal: 8, CPUAvailable: 8, MemoryTotalMB: 4096, MemoryAvailableMB: 4096}})

	// 模拟重启前状态：一个有效 Lease
	future := m.now().Add(30 * time.Second)
	m.leases["lease-1"] = &Lease{
		LeaseID:   "lease-1",
		JobID:     "job-1",
		WorkerID:  "worker-1",
		CPU:       4,
		MemoryMB:  1024,
		ExpiresAt: future,
	}

	// 模拟重启：把 Lease 快照取出、清空、再恢复
	snapshot := m.LeaseSnapshot()
	if len(snapshot) != 1 {
		t.Fatalf("LeaseSnapshot 应有 1 条，实际 %d", len(snapshot))
	}

	// 模拟重启：先恢复 Worker（Hydrate 职责），再恢复 Lease
	m2 := NewManager(time.Minute)
	_ = m2.Register(&Worker{ID: "worker-1", Status: StatusReady,
		Resources: Resources{CPUTotal: 8, CPUAvailable: 8, MemoryTotalMB: 4096, MemoryAvailableMB: 4096}})
	m2.RestoreLeases(snapshot)

	got, ok := m2.GetLease("lease-1")
	if !ok {
		t.Fatal("RestoreLeases 后应能查到 lease-1")
	}
	if got.JobID != "job-1" || got.WorkerID != "worker-1" {
		t.Errorf("Lease 内容错误：%+v", got)
	}
	if got.CPU != 4 || got.MemoryMB != 1024 {
		t.Errorf("资源占用未恢复：cpu=%d mem=%d", got.CPU, got.MemoryMB)
	}
}

// TestRestoreLeasesSkipsExpired 钉住：过期 Lease 不应恢复。
//
// 为什么不能恢复过期 Lease：它对应的 Job 已经失去执行权，
// 恢复后会让调度器误以为资源仍被占用，永远不释放。
func TestRestoreLeasesSkipsExpired(t *testing.T) {
	m := NewManager(time.Minute)
	for _, id := range []string{"w1", "w2"} {
		_ = m.Register(&Worker{ID: id, Status: StatusReady,
			Resources: Resources{CPUTotal: 8, CPUAvailable: 8, MemoryTotalMB: 4096, MemoryAvailableMB: 4096}})
	}

	past := m.now().Add(-10 * time.Second)
	snapshot := []Lease{
		{LeaseID: "expired", JobID: "j1", WorkerID: "w1", ExpiresAt: past},
		{LeaseID: "valid", JobID: "j2", WorkerID: "w2", ExpiresAt: m.now().Add(30 * time.Second)},
	}

	m.RestoreLeases(snapshot)

	if _, ok := m.GetLease("expired"); ok {
		t.Error("过期 Lease 不应被恢复")
	}
	if _, ok := m.GetLease("valid"); !ok {
		t.Error("有效 Lease 应被恢复")
	}
}

// TestResourceUsageAccountsRestoredLeases 钉住：恢复的 Lease 必须计入资源占用。
//
// 这条是防「超卖」的关键。如果恢复 Lease 但不恢复资源账，
// 调度器看到 Worker 全空闲，会把所有 CPU 再分配一遍。
func TestResourceUsageAccountsRestoredLeases(t *testing.T) {
	m := NewManager(time.Minute)

	w := &Worker{
		ID:     "worker-1",
		Status: StatusReady,
		Resources: Resources{
			CPUTotal:          8,
			CPUAvailable:      8,
			MemoryTotalMB:     4096,
			MemoryAvailableMB: 4096,
		},
	}
	if err := m.Register(w); err != nil {
		t.Fatalf("注册失败：%v", err)
	}

	snapshot := []Lease{
		{
			LeaseID: "l1", JobID: "j1", WorkerID: "worker-1",
			CPU: 4, MemoryMB: 2048,
			ExpiresAt: m.now().Add(30 * time.Second),
		},
	}
	m.RestoreLeases(snapshot)

	usage := m.ResourceUsage("worker-1")
	if usage.CPUUsed != 4 {
		t.Errorf("恢复的 Lease 应计入 CPU 占用：想要 4，实际 %d", usage.CPUUsed)
	}
	if usage.MemoryUsedMB != 2048 {
		t.Errorf("恢复的 Lease 应计入内存占用：想要 2048，实际 %d", usage.MemoryUsedMB)
	}
	// 同时验证 Worker 可用量已扣减（调度器读的是这个字段）
	w2, _ := m.Get("worker-1")
	if w2.Resources.CPUAvailable != 4 {
		t.Errorf("Worker 剩余 CPU 应为 8-4=4，实际 %d", w2.Resources.CPUAvailable)
	}
}

// TestRestoreLeasesIsIdempotent 钉住：重复恢复不应叠加资源占用。
//
// 场景：进程启动时重试 Hydrate，或恢复逻辑被调用两次。
// 若每次恢复都累加资源，第二次就会超额。
func TestRestoreLeasesIsIdempotent(t *testing.T) {
	m := NewManager(time.Minute)
	w := &Worker{ID: "w1", Status: StatusReady, Resources: Resources{CPUTotal: 8, CPUAvailable: 8, MemoryTotalMB: 4096, MemoryAvailableMB: 4096}}
	_ = m.Register(w)

	snapshot := []Lease{
		{LeaseID: "l1", JobID: "j1", WorkerID: "w1", CPU: 4, MemoryMB: 2048,
			ExpiresAt: m.now().Add(30 * time.Second)},
	}

	m.RestoreLeases(snapshot)
	m.RestoreLeases(snapshot) // 第二次

	usage := m.ResourceUsage("w1")
	if usage.CPUUsed != 4 {
		t.Errorf("重复恢复不应累加：想要 4，实际 %d", usage.CPUUsed)
	}
}

// TestRestoreLeasesRejectsUnknownWorker 钉住：Worker 不存在的 Lease 应被丢弃。
//
// 为什么：Worker 已下线（可能被移出集群），它的 Lease 恢复后
// 会让调度器一直等一个永远不回来的 Worker。
func TestRestoreLeasesRejectsUnknownWorker(t *testing.T) {
	m := NewManager(time.Minute)

	snapshot := []Lease{
		{LeaseID: "l1", JobID: "j1", WorkerID: "gone-worker",
			CPU: 4, MemoryMB: 1024, ExpiresAt: m.now().Add(30 * time.Second)},
	}
	m.RestoreLeases(snapshot)

	if _, ok := m.GetLease("l1"); ok {
		t.Error("Worker 不存在的 Lease 应被丢弃")
	}
}

// TestLeaseSnapshotIsCopy 钉住：LeaseSnapshot 返回副本，不是内部指针。
//
// 为什么：调用方拿到快照后可能修改（如序列化后再反序列化），
// 若共享底层对象，修改会污染 Manager 内部状态。
func TestLeaseSnapshotIsCopy(t *testing.T) {
	m := NewManager(time.Minute)
	w := &Worker{ID: "w1", Status: StatusReady, Resources: Resources{CPUTotal: 8, CPUAvailable: 8, MemoryTotalMB: 4096, MemoryAvailableMB: 4096}}
	_ = m.Register(w)

	m.leases["l1"] = &Lease{
		LeaseID: "l1", JobID: "j1", WorkerID: "w1",
		CPU: 4, MemoryMB: 1024, ExpiresAt: m.now().Add(30 * time.Second),
	}

	snap := m.LeaseSnapshot()
	if len(snap) != 1 {
		t.Fatalf("快照应有 1 条，实际 %d", len(snap))
	}

	// 修改快照不应影响内部
	snap[0].CPU = 999

	got, _ := m.GetLease("l1")
	if got.CPU != 4 {
		t.Errorf("快照被修改后污染了内部状态：CPU=%d", got.CPU)
	}
}

// TestLeaseSnapshotSortsByLeaseID 钉住：快照按 LeaseID 稳定排序。
//
// 为什么：快照要落库/序列化，map 遍历顺序不确定会导致
// 同样的状态每次产生不同输出 —— 无法做「状态指纹」比对，
// 也让测试出现随机失败。
func TestLeaseSnapshotSortsByLeaseID(t *testing.T) {
	m := NewManager(time.Minute)
	w := &Worker{ID: "w1", Status: StatusReady, Resources: Resources{CPUTotal: 64, CPUAvailable: 64, MemoryTotalMB: 65536, MemoryAvailableMB: 65536}}
	_ = m.Register(w)

	for _, id := range []string{"c", "a", "b"} {
		m.leases[id] = &Lease{
			LeaseID: id, JobID: "j-" + id, WorkerID: "w1",
			CPU: 1, MemoryMB: 128, ExpiresAt: m.now().Add(30 * time.Second),
		}
	}

	snap := m.LeaseSnapshot()
	if len(snap) != 3 {
		t.Fatalf("快照应有 3 条，实际 %d", len(snap))
	}
	want := []string{"a", "b", "c"}
	for i, id := range want {
		if snap[i].LeaseID != id {
			t.Errorf("快照第 %d 项 = %q，想要 %q（应按 LeaseID 排序）", i, snap[i].LeaseID, id)
		}
	}
}

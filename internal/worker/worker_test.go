package worker

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func testWorker(id string) *Worker {
	return &Worker{
		ID:            id,
		WorkerVersion: CurrentWorkerVersion,
		Status:        StatusReady,
		Resources: Resources{
			CPUTotal:          8,
			CPUAvailable:      8,
			MemoryTotalMB:     16384,
			MemoryAvailableMB: 16384,
		},
		Capabilities: ExecutorCapabilities("GO_BUILD", "BENCHMARK"),
		Labels:       map[string]string{"os": "darwin", "arch": "arm64"},
	}
}

func TestRegisterAndGet(t *testing.T) {
	m := NewManager(time.Minute)
	if err := m.Register(testWorker("w1")); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	got, err := m.Get("w1")
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if got.ID != "w1" || got.Status != StatusReady {
		t.Errorf("Worker 信息错误: %+v", got)
	}
}

func TestRegisterSetsHeartbeat(t *testing.T) {
	m := NewManager(time.Minute)
	base := time.Now()
	m.now = func() time.Time { return base }
	_ = m.Register(testWorker("w1"))
	w, _ := m.Get("w1")
	if !w.LastHeartbeat.Equal(base) {
		t.Errorf("注册应初始化心跳时间")
	}
}

func TestHeartbeatUpdatesTimestamp(t *testing.T) {
	m := NewManager(time.Minute)
	base := time.Now()
	m.now = func() time.Time { return base }
	_ = m.Register(testWorker("w1"))
	m.now = func() time.Time { return base.Add(time.Minute) }
	if err := m.Heartbeat("w1"); err != nil {
		t.Fatalf("心跳失败: %v", err)
	}
	w, _ := m.Get("w1")
	if !w.LastHeartbeat.Equal(base.Add(time.Minute)) {
		t.Errorf("心跳应更新时间戳")
	}
}

func TestHeartbeatUnknownWorker(t *testing.T) {
	m := NewManager(time.Minute)
	if err := m.Heartbeat("nope"); !errors.Is(err, ErrWorkerNotFound) {
		t.Errorf("未知 worker 心跳应返回 ErrWorkerNotFound，实际: %v", err)
	}
}

func TestDetectFailures(t *testing.T) {
	m := NewManager(time.Minute)
	base := time.Now()
	m.now = func() time.Time { return base }
	_ = m.Register(testWorker("w1"))
	_ = m.Register(testWorker("w2"))
	// 时间推进超过 TTL，w2 心跳，w1 失联。
	m.now = func() time.Time { return base.Add(2 * time.Minute) }
	_ = m.Heartbeat("w2")

	offline := m.DetectFailures()
	if len(offline) != 1 || offline[0] != "w1" {
		t.Fatalf("应检测到 w1 失联，实际: %v", offline)
	}
	w1, _ := m.Get("w1")
	if w1.Status != StatusOffline {
		t.Errorf("失联 worker 应置 OFFLINE，实际 %s", w1.Status)
	}
}

func TestListByCapability(t *testing.T) {
	m := NewManager(time.Minute)
	_ = m.Register(testWorker("w1"))
	w2 := testWorker("w2")
	w2.Capabilities = []string{"PERF"}
	_ = m.Register(w2)

	list := m.ListByCapability("PERF")
	if len(list) != 1 || list[0].ID != "w2" {
		t.Errorf("ListByCapability(PERF) 应只返回 w2，实际 %d 个", len(list))
	}
}

func TestAssignCapabilityMismatch(t *testing.T) {
	m := NewManager(time.Minute)
	_ = m.Register(testWorker("w1")) // 未声明 PERF
	_, err := m.Assign("w1", "job1", Requirements{CPU: 1, MemoryMB: 100, Capabilities: []string{"PERF"}})
	if !errors.Is(err, ErrCapabilityMismatch) || !strings.Contains(err.Error(), "PERF") {
		t.Errorf("能力不匹配应返回 ErrCapabilityMismatch，实际: %v", err)
	}
}

func TestAssignResourceInsufficient(t *testing.T) {
	m := NewManager(time.Minute)
	_ = m.Register(testWorker("w1"))
	_, err := m.Assign("w1", "job1", Requirements{CPU: 100, MemoryMB: 100})
	if !errors.Is(err, ErrResourceInsufficient) {
		t.Errorf("资源不足应返回 ErrResourceInsufficient，实际: %v", err)
	}
}

func TestAssignSuccessDeductsResources(t *testing.T) {
	m := NewManager(time.Minute)
	base := time.Now()
	m.now = func() time.Time { return base }
	_ = m.Register(testWorker("w1"))

	lease, err := m.Assign("w1", "job1", Requirements{CPU: 2, MemoryMB: 1024, Capabilities: []string{"BENCHMARK"}})
	if err != nil {
		t.Fatalf("分配失败: %v", err)
	}
	if lease.JobID != "job1" || lease.WorkerID != "w1" {
		t.Errorf("Lease 关联错误: %+v", lease)
	}
	if lease.ExpiresAt.IsZero() || !lease.ExpiresAt.Equal(base.Add(time.Minute)) {
		t.Errorf("Lease 过期时间错误: %v", lease.ExpiresAt)
	}
	w, _ := m.Get("w1")
	if w.Resources.CPUAvailable != 6 || w.Resources.MemoryAvailableMB != 15360 {
		t.Errorf("资源未正确扣减: %+v", w.Resources)
	}
}

func TestAssignOfflineWorkerRejected(t *testing.T) {
	m := NewManager(time.Minute)
	_ = m.Register(testWorker("w1"))
	w1, _ := m.Get("w1")
	w1.Status = StatusOffline
	_, err := m.Assign("w1", "job1", Requirements{CPU: 1, MemoryMB: 100})
	if err == nil {
		t.Errorf("离线 worker 不应被分配任务")
	}
}

func TestRenewLease(t *testing.T) {
	m := NewManager(time.Minute)
	base := time.Now()
	m.now = func() time.Time { return base }
	_ = m.Register(testWorker("w1"))
	lease, _ := m.Assign("w1", "job1", Requirements{CPU: 1, MemoryMB: 100})

	m.now = func() time.Time { return base.Add(30 * time.Second) }
	if err := m.RenewLease(lease.LeaseID); err != nil {
		t.Fatalf("续期失败: %v", err)
	}
	got := m.leases[lease.LeaseID]
	if !got.ExpiresAt.Equal(base.Add(90 * time.Second)) {
		t.Errorf("续期后过期时间应为 now+TTL=%v，实际 %v", base.Add(90*time.Second), got.ExpiresAt)
	}
}

func TestExpiredLeases(t *testing.T) {
	m := NewManager(time.Minute)
	base := time.Now()
	m.now = func() time.Time { return base }
	_ = m.Register(testWorker("w1"))
	_ = m.Register(testWorker("w2"))
	l1, _ := m.Assign("w1", "job1", Requirements{CPU: 1, MemoryMB: 100})
	_, _ = m.Assign("w2", "job2", Requirements{CPU: 1, MemoryMB: 100})

	m.now = func() time.Time { return base.Add(2 * time.Minute) }
	_ = m.RenewLease(l1.LeaseID) // 续期 job1，仅 job2 过期

	expired := m.ExpiredLeases()
	if len(expired) != 1 || expired[0].JobID != "job2" {
		t.Fatalf("应只有 job2 过期，实际: %+v", expired)
	}
}

// B1 修复回归：ReleaseLease 应按量归还 CPU 与内存。
func TestReleaseLeaseRestoresResources(t *testing.T) {
	m := NewManager(time.Minute)
	_ = m.Register(testWorker("w1"))
	lease, _ := m.Assign("w1", "job1", Requirements{CPU: 2, MemoryMB: 1024})
	w, _ := m.Get("w1")
	if w.Resources.CPUAvailable != 6 || w.Resources.MemoryAvailableMB != 15360 {
		t.Fatalf("扣减后应 CPU=6 Mem=15360，实际 %+v", w.Resources)
	}
	if err := m.ReleaseLease(lease.LeaseID); err != nil {
		t.Fatalf("释放失败: %v", err)
	}
	w, _ = m.Get("w1")
	if w.Resources.CPUAvailable != 8 || w.Resources.MemoryAvailableMB != 16384 {
		t.Errorf("归还后应 CPU=8 Mem=16384，实际 %+v", w.Resources)
	}
}

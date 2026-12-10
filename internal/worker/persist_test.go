package worker

import (
	"testing"
	"time"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// TestWorkerRecordRoundTrip 验证领域 Worker → model.WorkerRecord 转换无损。
func TestWorkerRecordRoundTrip(t *testing.T) {
	w := &Worker{
		ID:            "w1",
		WorkerVersion: CurrentWorkerVersion,
		Status:        StatusBusy,
		Resources:     Resources{CPUTotal: 4, CPUAvailable: 2, MemoryTotalMB: 8192, MemoryAvailableMB: 4096},
		Capabilities:  []string{"go", "cpp"},
		Labels:        map[string]string{"host": "local", "role": "worker"},
		LastHeartbeat: time.Now(),
	}
	rec := workerToRecord(w)
	if rec.ID != w.ID || rec.WorkerVersion != w.WorkerVersion || rec.Status != string(StatusBusy) {
		t.Errorf("workerToRecord 标量字段不一致: %+v", rec)
	}
	if rec.Resources.CPUTotal != 4 || rec.Resources.CPUAvailable != 2 {
		t.Errorf("workerToRecord 资源不一致: %+v", rec.Resources)
	}
	if len(rec.Capabilities) != 2 || rec.Labels["role"] != "worker" {
		t.Errorf("workerToRecord 能力/标签不一致: %+v", rec)
	}
}

// TestWorkerFromRecordForcesOffline 验证还原时兜底强制 OFFLINE，字段保留。
func TestWorkerFromRecordForcesOffline(t *testing.T) {
	row := model.WorkerRecord{
		ID:            "w1",
		WorkerVersion: CurrentWorkerVersion,
		Status:        "READY", // DB 快照里是 READY，还原后必须 OFFLINE
		Resources:     model.WorkerResources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
		Capabilities:  []string{"go"},
		Labels:        map[string]string{"host": "local"},
	}
	w := workerFromRecord(row)
	if w.Status != StatusOffline {
		t.Errorf("还原后应强制 OFFLINE，实际 %s", w.Status)
	}
	if w.WorkerVersion != row.WorkerVersion || w.Resources.CPUTotal != 4 || w.Capabilities[0] != "go" || w.Labels["host"] != "local" {
		t.Errorf("还原后字段应保留: %+v", w)
	}
}

// TestWorkerHydrateNilRepo 验证 repo==nil 时 Hydrate 直接返回。
func TestWorkerHydrateNilRepo(t *testing.T) {
	m := NewManager(time.Minute)
	if err := m.Hydrate(); err != nil {
		t.Fatalf("nil repo Hydrate 应返回 nil，实际 %v", err)
	}
}

// TestWorkerSnapshotAndHydrate 验证快照落库 + 重启 Hydrate 标记 OFFLINE（PG 集成，skip）。
func TestWorkerSnapshotAndHydrate(t *testing.T) {
	db, err := store.Open(store.TestDSNDomain)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	// 只迁移/清空本包关心的表，避免与 knowledge/artifact 包并行时互相 TRUNCATE。
	if err := db.AutoMigrate(&model.WorkerRecord{}); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := db.Exec("TRUNCATE TABLE worker_registry").Error; err != nil {
		t.Fatalf("TRUNCATE worker_registry 失败: %v", err)
	}
	repo := store.NewRepository(db)

	m := NewManager(time.Minute, repo)
	if err := m.Register(testWorker("w1")); err != nil {
		t.Fatalf("Register 失败: %v", err)
	}
	if err := m.Register(testWorker("w2")); err != nil {
		t.Fatalf("Register 失败: %v", err)
	}
	if err := m.Heartbeat("w1"); err != nil {
		t.Fatalf("Heartbeat 失败: %v", err)
	}

	// DB 中应存在两行快照。
	rows, err := repo.ListWorkers()
	if err != nil {
		t.Fatalf("ListWorkers 失败: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("应有 2 行 worker 快照，实际 %d", len(rows))
	}

	// 模拟重启：新建实例 Hydrate，应返回 2 条且全 OFFLINE。
	m2 := NewManager(time.Minute, repo)
	if err := m2.Hydrate(); err != nil {
		t.Fatalf("Hydrate 失败: %v", err)
	}
	list := m2.List()
	if len(list) != 2 {
		t.Fatalf("Hydrate 后应返回 2 个 worker，实际 %d", len(list))
	}
	for _, w := range list {
		if w.Status != StatusOffline {
			t.Errorf("Hydrate 后 worker %s 应为 OFFLINE，实际 %s", w.ID, w.Status)
		}
	}
	// 心跳后恢复 READY 并写穿 DB。
	if err := m2.Heartbeat("w1"); err != nil {
		t.Fatalf("重启后心跳失败: %v", err)
	}
	w1, _ := m2.Get("w1")
	if w1.Status != StatusReady {
		t.Errorf("心跳后 w1 应恢复 READY，实际 %s", w1.Status)
	}
}

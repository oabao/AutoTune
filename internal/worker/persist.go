package worker

import (
	"log"
	"time"

	"rsi-platform/internal/model"
)

// Hydrate 启动时从 DB 重建 Worker 名单（DB 仅为重启名单来源）。
//
// 语义：先把 DB 中所有非 OFFLINE 记录统一置 OFFLINE（幂等），再全量加载进内存；
// 进内存后兜底强制 StatusOffline（进程死后在线性即失效，等待重新心跳）。
// repo==nil 时直接返回；重建失败返回 error，不动旧 map（保持空态/降级态）。
func (m *Manager) Hydrate() error {
	if m.repo == nil {
		return nil
	}
	if err := m.repo.MarkWorkersOffline(); err != nil {
		return err
	}
	rows, err := m.repo.ListWorkers()
	if err != nil {
		return err
	}
	workers := make(map[string]*Worker, len(rows))
	for _, row := range rows {
		workers[row.ID] = workerFromRecord(row)
	}
	m.mu.Lock()
	m.workers = workers
	m.mu.Unlock()
	return nil
}

// snapshotWorker 尽力将 Worker 快照落库（liveness 优先，失败仅记录日志，不影响调用方）。
func (m *Manager) snapshotWorker(rec *model.WorkerRecord) {
	if rec == nil || m.repo == nil {
		return
	}
	if err := m.repo.UpsertWorker(rec); err != nil {
		log.Printf("worker 快照落库失败（忽略，liveness 优先）: id=%s err=%v", rec.ID, err)
	}
}

// workerToRecord 将领域 Worker 转为持久化快照。
func workerToRecord(w *Worker) *model.WorkerRecord {
	now := time.Now()
	return &model.WorkerRecord{
		ID:            w.ID,
		WorkerVersion: w.WorkerVersion,
		Status:        string(w.Status),
		Resources: model.WorkerResources{
			CPUTotal:          w.Resources.CPUTotal,
			CPUAvailable:      w.Resources.CPUAvailable,
			MemoryTotalMB:     w.Resources.MemoryTotalMB,
			MemoryAvailableMB: w.Resources.MemoryAvailableMB,
		},
		Capabilities:  w.Capabilities,
		Labels:        w.Labels,
		LastHeartbeat: w.LastHeartbeat,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

// workerFromRecord 将持久化快照还原为领域 Worker。
// 兜底强制 OFFLINE（重启后在线性失效），保留 id/能力/标签/资源/最后心跳。
func workerFromRecord(row model.WorkerRecord) *Worker {
	return &Worker{
		ID:            row.ID,
		WorkerVersion: row.WorkerVersion,
		Status:        StatusOffline,
		Resources: Resources{
			CPUTotal:          row.Resources.CPUTotal,
			CPUAvailable:      row.Resources.CPUAvailable,
			MemoryTotalMB:     row.Resources.MemoryTotalMB,
			MemoryAvailableMB: row.Resources.MemoryAvailableMB,
		},
		Capabilities:  row.Capabilities,
		Labels:        row.Labels,
		LastHeartbeat: row.LastHeartbeat,
	}
}

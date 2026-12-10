// Package worker 实现 Worker Manager（D04 §5、§16.3）。
//
// 负责 Worker 注册、心跳、能力识别、调度（Assign/Lease）、故障检测与任务恢复。
package worker

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// WorkerStatus 是 Worker 运行状态（D04 §5.3 心跳 status 字段）。
type WorkerStatus string

const (
	StatusReady     WorkerStatus = "READY"
	StatusBusy      WorkerStatus = "BUSY"
	StatusOffline   WorkerStatus = "OFFLINE"
	StatusUnhealthy WorkerStatus = "UNHEALTHY"
)

// Resources 是 Worker 上报的资源（D04 §5.3 心跳 resources 字段）。
type Resources struct {
	CPUTotal          int `json:"cpu_total"`
	CPUAvailable      int `json:"cpu_available"`
	MemoryTotalMB     int `json:"memory_total_mb"`
	MemoryAvailableMB int `json:"memory_available_mb"`
}

// Worker 是实际执行实验的计算节点（D04 §5.1）。
type Worker struct {
	ID            string            `json:"worker_id"`
	WorkerVersion int               `json:"worker_version,omitempty"`
	Status        WorkerStatus      `json:"status"`
	Resources     Resources         `json:"resources"`
	Capabilities  []string          `json:"capabilities"`
	Labels        map[string]string `json:"labels"`
	LastHeartbeat time.Time         `json:"last_heartbeat"`
}

// Lease 是 Worker 认领任务的租约（D04 §16.3）。
type Lease struct {
	LeaseID   string    `json:"lease_id"`
	JobID     string    `json:"job_id"`
	WorkerID  string    `json:"worker_id"`
	CPU       int       `json:"cpu"`       // 分配时占用的 CPU，用于归还
	MemoryMB  int       `json:"memory_mb"` // 分配时占用的内存，用于归还
	ExpiresAt time.Time `json:"expires_at"`
}

// Requirements 是任务对 Worker 的能力与资源需求（D04 §6.2）。
type Requirements struct {
	CPU          int      `json:"cpu"`
	MemoryMB     int      `json:"memory_mb"`
	Capabilities []string `json:"capabilities"`
}

// CapRemoteExec 是远端 worker 判别能力：仅独立 rsi-worker 进程声明；
// 进程内 local-worker / replay-worker 不声明，保证 HasOnlineWorker() 不误判。
const CapRemoteExec = "remote_exec"

var (
	ErrWorkerNotFound       = errors.New("worker not found")
	ErrCapabilityMismatch   = errors.New("worker capability mismatch")
	ErrResourceInsufficient = errors.New("worker resource insufficient")
	ErrWorkerUnavailable    = errors.New("worker unavailable")
	ErrLeaseNotFound        = errors.New("lease not found")
	errClaimProtocol        = fmt.Errorf("%w: incompatible worker protocol", ErrCapabilityMismatch)
)

// Manager 管理 Worker 注册表与 Lease。
type Manager struct {
	mu       sync.RWMutex
	workers  map[string]*Worker
	leases   map[string]*Lease
	leaseTTL time.Duration
	now      func() time.Time  // 可注入时钟，便于测试
	repo     *store.Repository // 可为 nil（纯内存态）；非 nil 时仅尽力快照，非权威
}

// NewManager 创建 Worker Manager。leaseTTL 既是租约有效期，也是心跳超时阈值。
// repo 可选：nil（或不传）时回归纯内存行为；非 nil 时 Register/Heartbeat 尽力落库快照。
func NewManager(leaseTTL time.Duration, repo ...*store.Repository) *Manager {
	m := &Manager{
		workers:  make(map[string]*Worker),
		leases:   make(map[string]*Lease),
		leaseTTL: leaseTTL,
		now:      time.Now,
	}
	if len(repo) > 0 {
		m.repo = repo[0]
	}
	return m
}

// Register 注册或更新 Worker（幂等，Worker 重启重注册是正常行为）。
//
// 内存权威：先写内存保证 liveness；DB 仅尽力快照，快照失败不向调用方返回错误。
func (m *Manager) Register(w *Worker) error {
	if w == nil || w.ID == "" {
		return fmt.Errorf("worker 与 worker id 不能为空")
	}
	m.mu.Lock()
	w.LastHeartbeat = m.now()
	if w.Status == "" {
		w.Status = StatusReady
	}
	m.workers[w.ID] = w
	var rec *model.WorkerRecord
	if m.repo != nil {
		rec = workerToRecord(w)
	}
	m.mu.Unlock()
	m.snapshotWorker(rec)
	return nil
}

// Heartbeat 更新 Worker 心跳时间。
//
// 内存权威：先更新内存；DB 仅尽力快照。仅对「worker 不存在」返回 ErrWorkerNotFound。
func (m *Manager) Heartbeat(workerID string) error {
	m.mu.Lock()
	w, ok := m.workers[workerID]
	if !ok {
		m.mu.Unlock()
		return ErrWorkerNotFound
	}
	w.LastHeartbeat = m.now()
	// 心跳恢复在线（若之前被标记离线）。
	if w.Status == StatusOffline {
		w.Status = StatusReady
	}
	var rec *model.WorkerRecord
	if m.repo != nil {
		rec = workerToRecord(w)
	}
	m.mu.Unlock()
	m.snapshotWorker(rec)
	return nil
}

// Get 返回指定 Worker。
func (m *Manager) Get(workerID string) (*Worker, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	w, ok := m.workers[workerID]
	if !ok {
		return nil, ErrWorkerNotFound
	}
	return w, nil
}

// List 返回所有 Worker（按 ID 排序保证确定性）。
func (m *Manager) List() []*Worker {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := make([]string, 0, len(m.workers))
	for id := range m.workers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*Worker, 0, len(ids))
	for _, id := range ids {
		out = append(out, m.workers[id])
	}
	return out
}

// ListByCapability 返回具备指定能力的 Worker。
func (m *Manager) ListByCapability(cap string) []*Worker {
	out := make([]*Worker, 0)
	for _, w := range m.List() {
		if hasCapability(w.Capabilities, cap) {
			out = append(out, w)
		}
	}
	return out
}

// DetectFailures 检测心跳超时的 Worker，将其置为 OFFLINE 并返回其 ID 列表。
//
// 内存权威：先标记内存 OFFLINE；对被置离线的 worker 尽力落库快照（失败不返回错误）。
func (m *Manager) DetectFailures() []string {
	m.mu.Lock()
	now := m.now()
	var offline []string
	var recs []*model.WorkerRecord
	for id, w := range m.workers {
		if w.Status == StatusOffline {
			continue
		}
		if now.Sub(w.LastHeartbeat) > m.leaseTTL {
			w.Status = StatusOffline
			offline = append(offline, id)
			if m.repo != nil {
				recs = append(recs, workerToRecord(w))
			}
		}
	}
	sort.Strings(offline)
	m.mu.Unlock()
	for _, rec := range recs {
		m.snapshotWorker(rec)
	}
	return offline
}

// CheckClaimProtocol checks the registered executor independently of any
// job-specific capabilities. Missing worker_version decodes to zero.
func (w *Worker) CheckClaimProtocol() error {
	if w.WorkerVersion < MinWorkerVersion {
		return fmt.Errorf("%w: worker_version=%d min_worker_version=%d", errClaimProtocol, w.WorkerVersion, MinWorkerVersion)
	}
	required := prerecheckCapability
	if !hasCapability(w.Capabilities, required) {
		return fmt.Errorf("%w: worker_version=%d 声明了 %d 项能力，缺少 %s", errClaimProtocol, w.WorkerVersion, len(w.Capabilities), required)
	}
	return nil
}

// Assign 将任务分配给满足能力与资源需求的 Worker，返回租约。
func (m *Manager) Assign(workerID, jobID string, req Requirements) (*Lease, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	w, ok := m.workers[workerID]
	if !ok {
		return nil, ErrWorkerNotFound
	}
	if w.Status == StatusOffline {
		return nil, ErrWorkerUnavailable
	}
	if err := w.CheckClaimProtocol(); err != nil {
		return nil, err
	}
	for _, cap := range req.Capabilities {
		if !hasCapability(w.Capabilities, cap) {
			return nil, fmt.Errorf("%w: 缺少 %s", ErrCapabilityMismatch, cap)
		}
	}
	if w.Resources.CPUAvailable < req.CPU || w.Resources.MemoryAvailableMB < req.MemoryMB {
		return nil, ErrResourceInsufficient
	}

	// 扣减资源。
	w.Resources.CPUAvailable -= req.CPU
	w.Resources.MemoryAvailableMB -= req.MemoryMB

	lease := &Lease{
		LeaseID:   newID("lease-"),
		JobID:     jobID,
		WorkerID:  workerID,
		CPU:       req.CPU,
		MemoryMB:  req.MemoryMB,
		ExpiresAt: m.now().Add(m.leaseTTL),
	}
	m.leases[lease.LeaseID] = lease
	return lease, nil
}

// RenewLease 续期租约（Worker 心跳续约）。
func (m *Manager) RenewLease(leaseID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.leases[leaseID]
	if !ok {
		return ErrLeaseNotFound
	}
	l.ExpiresAt = m.now().Add(m.leaseTTL)
	return nil
}

// ExpiredLeases 返回已过期的租约（供上层恢复任务）。
func (m *Manager) ExpiredLeases() []Lease {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := m.now()
	out := make([]Lease, 0)
	for _, l := range m.leases {
		if now.After(l.ExpiresAt) {
			out = append(out, *l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LeaseID < out[j].LeaseID })
	return out
}

// ReleaseLease 释放租约并归还 Worker 资源（任务完成/失败/恢复时调用）。
func (m *Manager) ReleaseLease(leaseID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.leases[leaseID]
	if !ok {
		return ErrLeaseNotFound
	}
	if w, ok := m.workers[l.WorkerID]; ok {
		// 按分配量归还资源。
		w.Resources.CPUAvailable += l.CPU
		w.Resources.MemoryAvailableMB += l.MemoryMB
		if w.Resources.CPUAvailable > w.Resources.CPUTotal {
			w.Resources.CPUAvailable = w.Resources.CPUTotal
		}
		if w.Resources.MemoryAvailableMB > w.Resources.MemoryTotalMB {
			w.Resources.MemoryAvailableMB = w.Resources.MemoryTotalMB
		}
	}
	delete(m.leases, leaseID)
	return nil
}

// LeaseTTLSeconds 返回租约有效期（秒），供控制面 register 契约返回 lease_ttl_seconds。
func (m *Manager) LeaseTTLSeconds() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	secs := int(m.leaseTTL / time.Second)
	if secs <= 0 {
		secs = 1
	}
	return secs
}

// SetStatus 幂等设置 Worker 状态。
func (m *Manager) SetStatus(workerID string, s WorkerStatus) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.workers[workerID]
	if !ok {
		return ErrWorkerNotFound
	}
	w.Status = s
	return nil
}

// ActiveLeaseCount 返回指定 Worker 当前持有的活跃租约数量。
func (m *Manager) ActiveLeaseCount(workerID string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := 0
	for _, l := range m.leases {
		if l.WorkerID == workerID {
			n++
		}
	}
	return n
}

// LeasesForWorker 返回指定 Worker 的全部租约（按 LeaseID 排序，保证确定性）。
func (m *Manager) LeasesForWorker(workerID string) []Lease {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Lease, 0)
	for _, l := range m.leases {
		if l.WorkerID == workerID {
			out = append(out, *l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LeaseID < out[j].LeaseID })
	return out
}

// UpdateResources 刷新 Worker 上报的资源（heartbeat 可选字段）。
//
// 容量（CPUTotal / MemoryTotalMB）由上报值权威覆盖；可用量由 Manager 的
// Assign/ReleaseLease 权威维护，仅在 worker 无活跃租约时同步上报的可用量，
// 避免心跳把「已扣减的租约资源」错误地冲回满额。
func (m *Manager) UpdateResources(workerID string, res Resources) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.workers[workerID]
	if !ok {
		return ErrWorkerNotFound
	}
	if res.CPUTotal > 0 {
		w.Resources.CPUTotal = res.CPUTotal
	}
	if res.MemoryTotalMB > 0 {
		w.Resources.MemoryTotalMB = res.MemoryTotalMB
	}
	hasLease := false
	for _, l := range m.leases {
		if l.WorkerID == workerID {
			hasLease = true
			break
		}
	}
	if !hasLease {
		w.Resources.CPUAvailable = res.CPUAvailable
		w.Resources.MemoryAvailableMB = res.MemoryAvailableMB
	}
	if w.Resources.CPUAvailable > w.Resources.CPUTotal {
		w.Resources.CPUAvailable = w.Resources.CPUTotal
	}
	if w.Resources.MemoryAvailableMB > w.Resources.MemoryTotalMB {
		w.Resources.MemoryAvailableMB = w.Resources.MemoryTotalMB
	}
	return nil
}

func hasCapability(caps []string, want string) bool {
	for _, c := range caps {
		if c == want {
			return true
		}
	}
	return false
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

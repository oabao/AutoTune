package experiment

import (
	"rsi-platform/internal/worker"
)

// Reconciler 是实验执行的最小编排/对账器（D04 §16.3 Worker Lease + 任务恢复）。
//
// 它周期性串联 Worker 故障检测、租约回收与任务重试，确保 Worker 故障不会造成任务永久卡住。
// MVP 由调用方周期性调用 Reconcile（生产接定时调度器）。
type Reconciler struct {
	workers *worker.Manager
	exps    *Manager
}

// NewReconciler 创建对账器。
func NewReconciler(wm *worker.Manager, em *Manager) *Reconciler {
	return &Reconciler{workers: wm, exps: em}
}

// Reconcile 执行一次对账，返回本次恢复（重试）的任务数。
func (r *Reconciler) Reconcile() int {
	// 1. 检测心跳超时的 Worker，置为 OFFLINE（D04 §5 心跳）。
	r.workers.DetectFailures()

	// 2. 回收过期租约（D04 §16.3：Lease 过期 → 隔离原执行 → 决定重调度）。
	recovered := 0
	for _, lease := range r.workers.ExpiredLeases() {
		// 释放租约并归还资源。
		_ = r.workers.ReleaseLease(lease.LeaseID)

		job, err := r.exps.GetJob(lease.JobID)
		if err != nil {
			continue
		}
		// 按当前状态标记异常态。
		switch job.Status {
		case JobClaimed:
			_ = r.exps.TransitionJob(job.ID, JobLeaseExpired)
		case JobRunning:
			_ = r.exps.TransitionJob(job.ID, JobLost)
		default:
			continue
		}
		// 重试恢复（可重试态重置为 PENDING，attempt 递增）。
		if err := r.exps.RetryJob(job.ID); err == nil {
			recovered++
		}
	}
	return recovered
}

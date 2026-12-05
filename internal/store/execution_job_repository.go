package store

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"rsi-platform/internal/model"
)

// 本文件实现执行 Job 事实的持久化（backlog N17）。
//
// 依据 codex 评审：回滚事实原先只存在 Dispatcher 内存里，
// 进程重启即丢失，而隔离 Worker/Adapter 实例的决定依据正是它。

// SaveExecutionJob 保存（或幂等更新）一次执行事实。
//
// 用 upsert 而不是纯 Create：at-least-once 投递下同一个 Job
// 会被回传多次（worker 重试、lease 过期后接管）。若第二次插入
// 报唯一键冲突，那么「第一次是回滚失败、第二次是补报的成功」
// 就会**丢掉前一条事实**。upsert 让最后一次的观测成为权威。
//
// 但注意：upsert 对「回滚事实」有个反直觉的性质 ——
// 第二次回传若说回滚成功，会覆盖第一次的失败。这是刻意的：
// 同一 Job 的补报是对同一事实的更新观测，而不是两次独立实验。
// 若需要保留历史，应由审计日志承担，不应在这里做双写。
func (r *Repository) SaveExecutionJob(rec *model.ExecutionJob) error {
	if rec == nil {
		return errors.New("执行记录为空")
	}
	if rec.JobID == "" {
		return errors.New("JobID 不能为空")
	}
	if rec.ID == "" {
		rec.ID = model.ExecutionJobID(rec.JobID)
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "job_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"experiment_id", "candidate_id", "task_id", "worker_id",
			"status", "err",
			"rollback_attempted", "rollback_succeeded", "rollback_error",
			"updated_at",
		}),
	}).Create(rec).Error
}

// LoadExecutionJob 按 JobID 读取执行事实。
//
// 读不到时返回错误而不是零值：返回零值 + nil 会让调用方把
// 「没有记录」当成「记录存在但回滚没发生」—— 后者意味着可以
// 放心继续，而前者意味着「不知道」，两者的后续动作完全相反。
func (r *Repository) LoadExecutionJob(jobID string) (*model.ExecutionJob, error) {
	var rec model.ExecutionJob
	err := r.db.Where("job_id = ?", jobID).First(&rec).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("执行记录 %s 不存在", jobID)
		}
		return nil, err
	}
	return &rec, nil
}

// ListJobsRequiringIsolation 返回所有要求隔离实例的执行记录。
//
// 这是「回滚失败 ⇒ 隔离」这条用户拍板的**查询出口**：
// 没有它，隔离决定只存在于一次性的内存判断里，
// Worker 调度方无从知道哪些实例必须避开。
func (r *Repository) ListJobsRequiringIsolation(limit int) ([]model.ExecutionJob, error) {
	if limit <= 0 {
		limit = 100
	}
	var out []model.ExecutionJob
	err := r.db.
		Where("rollback_attempted = ? AND rollback_succeeded = ?", true, false).
		Order("updated_at DESC").
		Limit(limit).
		Find(&out).Error
	return out, err
}

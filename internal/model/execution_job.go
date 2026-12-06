package model

// ExecutionJob 是一次 Worker 执行的**不可变事实记录**（backlog N17）。
//
// 为什么必须落库（codex 评审 2026-12-06）：
//
//	原先回滚事实只写进 Dispatcher 的内存 Job 对象，而 Job 明确是
//	「控制面内存态」。进程重启后回滚失败事实全部丢失。
//
// 丢失的后果不是「少一条日志」：
//
//	回滚失败意味着环境可能仍是候选状态。这个事实一旦丢失，
//	后续实验会在脏环境上继续跑，而那些数字**看起来完全正常** ——
//	这是最危险的一类污染，因为没有任何异常信号。
//	更直接的是：隔离 Worker/Adapter 实例的决定依据就在这里，
//	事实丢了，隔离就不会发生，同一个脏实例会被反复使用。
type ExecutionJob struct {
	ID string `gorm:"primaryKey;size:160" json:"id"`
	// JobID 是 Worker 协议里的任务号（一次派发一个）。
	JobID string `gorm:"size:128;not null;uniqueIndex:uk_ejob_job" json:"job_id"`
	// ExperimentID 关联到 ④ 的实验（可为空：早期 Job 未必带）。
	ExperimentID string `gorm:"size:160;index:idx_ejob_exp" json:"experiment_id,omitempty"`
	// CandidateID / TaskID 用于按候选/任务归集。
	CandidateID string `gorm:"size:160;index:idx_ejob_cand" json:"candidate_id,omitempty"`
	TaskID      string `gorm:"size:160;index:idx_ejob_task" json:"task_id,omitempty"`
	// WorkerID 是执行该 Job 的 worker。
	//
	// 隔离是按**实例**而非按 Job：同一个 worker 在脏环境上执行过，
	// 它后续派发的任务都不可信。没有这一列，隔离清单只能列出
	// 「哪些 Job 出过问题」，却无法回答「哪个实例必须避开」。
	WorkerID string `gorm:"size:128;index:idx_ejob_worker" json:"worker_id,omitempty"`

	// Status 取 SUCCEEDED / FAILED（与 worker.JobStatus 一致）。
	Status string `gorm:"size:32;not null;index:idx_ejob_status" json:"status"`
	// Err 是失败原因文本（给人看）。
	Err string `gorm:"type:text" json:"err,omitempty"`

	// ---------- 回滚事实 ----------
	//
	// 四个字段**必须分开存**，不能合并成一个 bool：
	//
	//	Attempted=false                  ⇒ 适配器无回滚能力，无需隔离
	//	Attempted=true, Succeeded=false  ⇒ 环境可能仍是候选状态，**必须隔离**
	//	Attempted=true, Succeeded=true   ⇒ 回滚函数报成功（**不等于环境已恢复**）
	//	Verified=true                    ⇒ 核验按事实确认环境已恢复到实验前
	//	Dirty=true                       ⇒ 有证据表明环境仍是候选状态
	//
	// 合并后「没尝试」与「尝试了但失败」同义，而两者的后续动作完全相反。
	// Verified / Dirty（N32 P0-2 新增）同理：它们把「适配器自述」与
	// 「按事实核对」分开存，否则「报成功但没恢复」在记录里与真回滚无法区分。
	RollbackAttempted bool `gorm:"not null;default:false" json:"rollback_attempted"`
	RollbackSucceeded bool `gorm:"not null;default:false" json:"rollback_succeeded"`
	// RollbackVerified 表示核验确认环境已恢复（含「显式声明无状态变更」）。
	RollbackVerified bool `gorm:"not null;default:false" json:"rollback_verified"`
	// RollbackDirty 表示核验发现有证据表明环境仍是候选状态。
	RollbackDirty bool `gorm:"not null;default:false" json:"rollback_dirty"`
	// RollbackError 是回滚失败的具体原因（如「磁盘只读」）。
	RollbackError string `gorm:"type:text" json:"rollback_error,omitempty"`

	// Timestamps 由 GORM 维护。
	CreatedAt int64 `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt int64 `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName 固定表名。
func (ExecutionJob) TableName() string { return "execution_jobs" }

// ExecutionJobID 生成主键。
//
// 用 JobID 直接作主键前缀而不是自增：JobID 本身已是全局唯一，
// 再加一层自增会让「按 job 查」必须先查 ID 表。
func ExecutionJobID(jobID string) string { return "ejob_" + jobID }

// RollbackRequiresIsolation 判断本次执行是否要求隔离 Worker/Adapter 实例。
//
// 两个条件，任一成立即隔离（N32 P0-2 补了第二条）：
//
//	① 尝试了回滚但没成功 —— 环境可能仍是候选状态；
//	② 核验**发现有证据**表明环境仍脏（含「适配器报成功但核验没通过」）——
//	   这是最危险的一类：Succeeded=true，没有任何 error 可看，
//	   只有核验能给证据。之前没有第二条，所以「假成功」永远不会触发隔离。
//
// 刻意不用「有回滚错误」作为条件：错误文本可能为空但失败（适配器
// 返回失败状态而无 error），那是更危险的情形。判据必须是结构化字段。
//
// 也刻意**不**用「未核验」作为条件：没有核验能力是能力缺失，不是发现污染。
// 把它当隔离条件会让所有纯参数化适配器的实例都被隔离，
// 隔离门禁随即退化成噪音 —— 真正脏的那一次会被淹没。
func (j *ExecutionJob) RollbackRequiresIsolation() bool {
	if j == nil {
		return false
	}
	if j.RollbackAttempted && !j.RollbackSucceeded {
		return true
	}
	return j.RollbackDirty
}

// RollbackStatusInput 是回滚事实的输入（与 worker.RollbackStatus 同形）。
//
// 不直接依赖 worker 包：model 被 store 与 worker 共同依赖，
// 反向引用会造成 import cycle。用同形结构体 + 显式转换。
type RollbackStatusInput struct {
	// Attempted 表示是否真的尝试了回滚（适配器无能力时为 false）。
	Attempted bool
	// Succeeded 表示回滚**函数**是否报成功。
	Succeeded bool
	// Verified 表示核验是否确认环境已恢复到实验前状态（N32 P0-2）。
	//
	// 与 Succeeded 分开：Succeeded 是「适配器说它做成了」，
	// Verified 是「按事实核对过」。后者才允许把这份指标放进有效评价。
	Verified bool
	// Dirty 表示有证据表明环境仍是候选状态。
	//
	// 与「未核验」严格区分：未核验是没有证据（能力缺失），
	// Dirty 是有反证（核验读回文件发现没恢复）。隔离门禁只认后者。
	Dirty bool
	// ErrText 是回滚失败的文本原因（可为空）。
	ErrText string
}

// ApplyRollback 把回滚事实写进记录。
//
// 各字段必须分开写：合并成一个 bool 会让「没尝试」「尝试了但失败」
// 「尝试成功但没核验」「确认还是脏的」四种情形互相混同，
// 而它们的后续动作完全不同（前两者分别是不需隔离与必须隔离；
// 「没核验」剥夺资格但不必隔离；「确认脏」资格与实例一起处理）。
func (j *ExecutionJob) ApplyRollback(in RollbackStatusInput) {
	if j == nil {
		return
	}
	j.RollbackAttempted = in.Attempted
	j.RollbackSucceeded = in.Succeeded
	j.RollbackVerified = in.Verified
	j.RollbackDirty = in.Dirty
	j.RollbackError = in.ErrText
}

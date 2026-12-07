package store

import (
	"errors"
	"fmt"
	"time"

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
	if err := r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "job_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"experiment_id", "candidate_id", "task_id", "worker_id",
			"status", "err",
			// P4 F10 T01：rollback_verified / rollback_dirty 必须一起更新。
			//
			// 漏这两列的后果不是「少同步一个字段」，而是**补报会把核验证据抹成 false**：
			// 首次回传只带 attempted/succeeded（核验尚未做），补报才带 verified/dirty；
			// 若这两列不在 DoUpdates 里，补报写不进去 —— 于是「适配器报成功、
			// 核验发现有证据仍是脏的」这一格（Succeeded=true + Dirty=true）永远存不下来，
			// 而它正是没有任何 error 可看、最危险的那一类污染。
			"rollback_verified", "rollback_dirty",
			"rollback_attempted", "rollback_succeeded", "rollback_error",
			"updated_at",
		}),
	}).Create(rec).Error; err != nil {
		return err
	}
	return r.stampIsolationSince(rec)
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

// nowMillis 返回当前 Unix 毫秒。
//
// 隔离相关的时间列统一走毫秒（见 model.ExecutionJob 的字段注释）。
// 刻意不复用 time.Now().Unix()：本结构体的 CreatedAt/UpdatedAt 是 GORM
// autoCreateTime 的**秒**，两者混用会造成 1000 倍偏差。
func nowMillis() int64 { return time.Now().UnixMilli() }

// stampIsolationSince 为处于隔离状态、但还没有起算时刻的记录补上 now（P4 F10 T03）。
//
// 规则只有一条：**只在「由非隔离转为隔离」时置位一次，之后不可变。**
//
// # 为什么必须是「一条带 WHERE 的 UPDATE」而不是「先查再赋值给 rec」
//
// 四列刻意不在 DoUpdates 里（补报会冲掉起算时刻 / 清空解除标记），
// 所以对一个**已存在**的行，把值赋给 rec.IsolationSince 是无效的 ——
// upsert 走 UPDATE 分支时根本不会写这一列，值留在内存里就丢了。
// （这正是 T03 断言 4「非隔离 → 隔离」最先暴露的问题：新行能靠 INSERT 带上，
//   老行变脏时没有任何语句去写它。）
//
// 所以置位走一条独立语句，且把「只置一次」做成**原子条件**而不是读后判断：
//
//	UPDATE execution_jobs SET isolation_since = ? WHERE job_id = ? AND isolation_since = 0
//
// `AND isolation_since = 0` 一次干掉了三件事：
//   1. 已有起算时刻 ⇒ 不匹配 ⇒ 天然不可变（补报刷新不了它）
//   2. 两个并发补报同时决定置位 ⇒ 只有一条能匹配，不会互相覆盖
//   3. 非隔离记录 ⇒ 不影响（本函数开头就返回了）
//
// 用 UpdateColumn 而不是 Update：前者不触碰 updated_at。
// updated_at 已被 upsert 的 DoUpdates 写过，这里再刷一次只会让
// 「隔离清单按 updated_at 排序」莫名跳动。
//
// 时序说明：本条语句在 upsert **之后**执行。新插入的行此时 isolation_since=0，
// 于是被这条语句置位；老行同理。两条路径共用同一判据，不需要分支。
func (r *Repository) stampIsolationSince(rec *model.ExecutionJob) error {
	if !rec.RollbackRequiresIsolation() {
		return nil
	}

	stamp := nowMillis()
	res := r.db.Model(&model.ExecutionJob{}).
		Where("job_id = ? AND isolation_since = 0", rec.JobID).
		UpdateColumn("isolation_since", stamp)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		// 让调用方手里的 rec 与库内一致（同一事务外读回没必要，值就是 stamp）。
		rec.IsolationSince = stamp
	} else {
		// 没匹配到 ⇒ 库里已有起算时刻，保持不变。
		var prior model.ExecutionJob
		if err := r.db.Select("isolation_since").
			Where("job_id = ?", rec.JobID).Take(&prior).Error; err != nil {
			return err
		}
		rec.IsolationSince = prior.IsolationSince
	}
	return nil
}

// ListJobsRequiringIsolation 返回所有要求隔离实例的执行记录。
//
// 这是「回滚失败 ⇒ 隔离」这条用户拍板的**查询出口**：
// 没有它，隔离决定只存在于一次性的内存判断里，
// Worker 调度方无从知道哪些实例必须避开。
//
// 判据必须与 model.ExecutionJob.RollbackRequiresIsolation() **逐字一致**：
//
//	(rollback_attempted AND NOT rollback_succeeded) OR rollback_dirty
//
// 之前这里只写了前半个条件（P4 F10 T02），于是漏掉了最危险的一格：
// `attempted=true, succeeded=true, dirty=true` —— 适配器自述回滚成功、
// **没有任何 error 可看**，只有核验能给证据。那一格不进隔离清单，
// 脏实例会被继续派发任务，而指标看起来完全正常。
//
// 刻意**不**在这里加 `isolation_released_at = 0` 过滤：解除语义属于 T04，
// 混进这条查询会让「补漏判」与「加解除」两件事在同一个 diff 里看不清。
func (r *Repository) ListJobsRequiringIsolation(limit int) ([]model.ExecutionJob, error) {
	if limit <= 0 {
		limit = 100
	}
	var out []model.ExecutionJob
	err := r.db.
		Where("((rollback_attempted = ? AND rollback_succeeded = ?) OR rollback_dirty = ?)", true, false, true).
		Order("updated_at DESC").
		Limit(limit).
		Find(&out).Error
	return out, err
}

// isolationPredicate 是「这条记录本身构成污染事实」的 SQL 判据。
//
// 与 model.ExecutionJob.RollbackRequiresIsolation() 逐字一致，三处查询共用一份字符串，
// 避免「同一个判据在三个函数里各抄一遍、某天只改了两处」。
//
// 参数顺序固定：attempted=true, succeeded=false, dirty=true。
const isolationPredicate = "((rollback_attempted = ? AND rollback_succeeded = ?) OR rollback_dirty = ?)"

// isolationPredicateArgs 返回 isolationPredicate 的绑定值。
func isolationPredicateArgs() []interface{} {
	return []interface{}{true, false, true}
}

// ListActiveIsolation 返回**当前生效**的隔离记录（P4 F10 T04，供调度门禁）。
//
// 与 ListJobsRequiringIsolation 的区别只有两点：只算**未解除**、且**未过期**。
//
// # sinceAfter 为什么是参数而不是在这里读配置
//
// 「生效超时」（如 24h）是部署配置，属于调用方（worker 门禁 / 接口层）的知识；
// store 层知道它就意味着「改超时值要改 SQL」。所以下界由调用方算好传进来：
//
//	sinceAfter = time.Now().Add(-timeout).UnixMilli()   // 开启自动解除
//	sinceAfter = 0                                     // 关闭自动解除（不设下界）
//
// ★ 单位必须是 **Unix 毫秒**，与 isolation_since 一致（见 model 字段注释）。
// 传秒会得到 `isolation_since(1.79e12) > 下界(1.79e9)` 恒成立 ⇒ 永远未过期
// ⇒ 自动解除静默失效，而一切看起来都正常。
//
// # 为什么 isolation_since = 0 也要算「生效中」
//
// 0 表示**不知道何时开始脏**（T03 之前落库的历史行，迁移后就是 0）。
// 「不知道起算时刻」不等于「已经过期」：把它当过期会直接放行一个可能仍脏的实例，
// 这是不安全方向。所以 0 的记录一直保留在生效集合里，等人工解除。
//
// 这也让 sinceAfter = 0（关闭自动解除）天然退化为「全部未解除记录」——
// 条件里 `isolation_since > 0` 覆盖所有已置位的记录，0 的记录照样命中。
func (r *Repository) ListActiveIsolation(sinceAfter int64, limit int) ([]model.ExecutionJob, error) {
	if limit <= 0 {
		limit = 1000
	}
	var out []model.ExecutionJob
	err := r.db.
		Where(isolationPredicate, isolationPredicateArgs()...).
		Where("isolation_released_at = ?", 0).
		// (非 0 且未过期) 或 (0：起算时刻未知，保守地继续隔离)
		Where("(isolation_since = ? OR isolation_since > ?)", 0, sinceAfter).
		Order("isolation_since DESC").
		Limit(limit).
		Find(&out).Error
	return out, err
}

// ListIsolationRecordsByWorker 返回该 worker 的**全部**隔离记录（含已解除）。
//
// 与 ListActiveIsolation 刻意不同：**不**过滤 released_at，也**不**过滤时间下界。
// 它服务的是「展示与追溯」——解除弹窗要列出证据、Worker 池要显示隔离历史，
// 这些场景恰恰需要看到**已经解除的**那些，否则「为什么解除过」无从证明。
//
// 按 isolation_since 倒序（最近的污染排最前），同刻用 job_id 兜底以保证顺序稳定：
// 没有确定的次序，分页与「最新一条」的判定都会随数据库返回顺序漂移。
func (r *Repository) ListIsolationRecordsByWorker(workerID string) ([]model.ExecutionJob, error) {
	if workerID == "" {
		return nil, errors.New("workerID 不能为空")
	}
	var out []model.ExecutionJob
	err := r.db.
		Where("worker_id = ?", workerID).
		Where(isolationPredicate, isolationPredicateArgs()...).
		Order("isolation_since DESC, job_id ASC").
		Find(&out).Error
	return out, err
}

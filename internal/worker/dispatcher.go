// 控制面 Dispatcher：Job 队列 + 租约连通 + 结果回写 + 幂等去重 + 过期重排。
//
// Dispatcher 是 worker.Manager 之上的一层薄能力：Manager 仍是调度权威
// （Assign/ReleaseLease/ExpiredLeases），Dispatcher 只负责把 Job 与租约生命周期连起来。
package worker

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"log"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
)

var (
	// ErrJobNotFound 表示 Job 不存在。
	ErrJobNotFound = errors.New("job not found")
)

// DefaultDispatchTimeout 是 DispatchAndWait 在调用方未提供 deadline 时的默认超时。
// 防止「入队后无匹配 worker 认领」导致优化循环永久挂起，超时后由上层回退进程内执行。
const DefaultDispatchTimeout = 30 * time.Second

// Dispatcher 维护控制面内存态 Job 队列。
//
// ============================================================
// ⚠️ 与 controlplane.WorkerExperimentDispatcher 同名不同物（N34）
// ============================================================
//
//	本类型 —— **执行面**：Job 队列、租约、结果回写、幂等去重、过期重排。
//	    输入是 JobSpec，输出是 BenchmarkResult。它**不认识** ExperimentRequest，
//	    也**不产出** ExperimentResult（那一层转换在 controlplane 侧）。
//
//	controlplane.WorkerExperimentDispatcher —— **转换器**：ExperimentRequest →
//	    JobSpec → 等结果 → ExperimentResult（含 Stage/Facts）。它不排队、不持租约，
//	    底层调用的正是本类型（经 `workerDispatcherBackend` 接口）。
//
// 一句话：**本类型管「怎么跑到 worker 上」，那个类型管「实验请求怎么变成 job」**。
// 读代码时若看到「Dispatcher」而不确定是哪一个，先看它有没有 jobs map ——
// 有的就是本类型。
type Dispatcher struct {
	AdmissionSink   adapter.AdmissionSink
	mgr             *Manager
	mu              sync.Mutex
	jobs            map[string]*Job
	queue           []string // FIFO 队列，存 JobID
	dispatchTimeout time.Duration
	// persist 是执行事实的落库出口（可为 nil：纯内存态）。
	//
	// 从 Manager 的 repo 推导而不是新增构造参数：
	// 两者指向同一个库，分成两个参数只会让调用方有机会漏配一个。
	persist JobPersister
}

// JobPersister 是执行事实的落库能力（只声明用到的一步）。
//
// 用最小接口而不是 *store.Repository：Dispatcher 只用到
// SaveExecutionJob 一个方法，依赖全量 Repository 会让
// 测试必须准备整套仓储。
type JobPersister interface {
	SaveExecutionJob(rec *model.ExecutionJob) error
	// ListJobsRequiringIsolation 返回要求隔离的执行记录（含已解除，供诊断）。
	ListJobsRequiringIsolation(limit int) ([]model.ExecutionJob, error)
	// ListActiveIsolation 返回**当前生效**的隔离记录（未解除 且 未过期）。
	//
	// sinceAfter 是调用方算好的时间下界（**Unix 毫秒**）：
	// 「生效超时」是部署配置，不该让 store 层知道。传 0 表示不设下界
	// （关闭自动解除，隔离只能人工解除）。
	//
	// 单位必须是毫秒，与 model.ExecutionJob.IsolationSince 一致 ——
	// 传秒会让比较恒成立，自动解除静默失效。
	ListActiveIsolation(sinceAfter int64, limit int) ([]model.ExecutionJob, error)
	// ListIsolationRecordsByWorker 返回该 worker 的全部隔离记录（含已解除）。
	//
	// 服务于展示与追溯（解除弹窗的证据列表、Worker 池的隔离历史），
	// 因此刻意**不**过滤 released_at —— 恰恰要看到已解除的那些。
	ListIsolationRecordsByWorker(workerID string) ([]model.ExecutionJob, error)
	// LoadExecutionJob 用于判断「这个 Job 是否已回过结果」。
	//
	// 需要读因为重排时不能覆盖已回传的事实：
	// 把「回滚成功」改成「结果未知」会让正常的 worker 被误锁进隔离池。
	LoadExecutionJob(jobID string) (*model.ExecutionJob, error)
}

// NewDispatcher 创建 Dispatcher。
//
// 若 Manager 带库（NewManager(ttl, repo)），Dispatcher 自动获得
// 执行事实落库能力（backlog N17）。纯内存态（未传 repo）时
// persist 为 nil，行为与之前一致 —— 但那时**回滚事实只在内存**，
// 只适用于测试。
func NewDispatcher(mgr *Manager) *Dispatcher {
	d := &Dispatcher{
		mgr:             mgr,
		jobs:            make(map[string]*Job),
		dispatchTimeout: DefaultDispatchTimeout,
	}
	if mgr != nil && mgr.repo != nil {
		d.persist = mgr.repo
	}
	return d
}

// enqueueLocked 在持有 d.mu 的前提下入队一个 JobSpec（JobID 留空则生成）。
func (d *Dispatcher) enqueueLocked(spec JobSpec) (*Job, error) {
	if spec.JobID == "" {
		spec.JobID = newID("job-")
	}
	if _, ok := d.jobs[spec.JobID]; ok {
		return nil, fmt.Errorf("job %s 已存在", spec.JobID)
	}
	if spec.CandidateID == "" {
		spec.CandidateID = adapter.AdmissionCandidateID(spec.ProgramID)
	}
	spec.Requirements = spec.Requirements.ForVerification(spec.FrozenContract)
	spec.Attempt = 1
	spec.IdempotencyKey = fmt.Sprintf("%s-attempt-1", spec.JobID)
	job := &Job{
		Spec:           spec.snapshot(),
		Status:         JobPending,
		Attempt:        1,
		IdempotencyKey: spec.IdempotencyKey,
		done:           make(chan struct{}),
	}
	d.jobs[spec.JobID] = job
	d.queue = append(d.queue, spec.JobID)
	return job, nil
}

// Enqueue 将单个 JobSpec 入队（FIFO）。
func (d *Dispatcher) Enqueue(spec JobSpec) (*Job, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := spec.bindObjects(); err != nil {
		return nil, err
	}
	return d.enqueueLocked(spec)
}

// EnqueueBatch 批量入队，保持输入顺序 FIFO。
func (d *Dispatcher) EnqueueBatch(specs []JobSpec) ([]*Job, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	prepared := make([]JobSpec, len(specs))
	seen := make(map[string]bool, len(specs))
	for i, spec := range specs {
		if err := spec.bindObjects(); err != nil {
			return nil, err
		}
		if spec.JobID != "" && (d.jobs[spec.JobID] != nil || seen[spec.JobID]) {
			return nil, fmt.Errorf("job %s 已存在", spec.JobID)
		}
		seen[spec.JobID] = true
		prepared[i] = spec
	}
	out := make([]*Job, 0, len(specs))
	for _, spec := range prepared {
		job, err := d.enqueueLocked(spec)
		if err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	return out, nil
}

// Claim 为指定 worker 领取一个可调度 Job（FIFO + 能力/资源匹配）。
//
// 按队列顺序尝试 Assign；协议不兼容直接返回错误，任务能力/资源不匹配时跳过该 Job（留给其它
// worker），继续尝试下一个，直到找到可调度 Job 或队列耗尽。返回 assigned=false
// 表示当前无该 worker 可认领的任务（不是错误）。
func (d *Dispatcher) Claim(workerID string) (*JobSpec, *Lease, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	// 隔离门禁（N17 第三缺口，codex 评审指出「查询结果不会改变生产调度」）。
	//
	// 有未清除隔离记录的 worker **不得派新活**：它在脏环境上执行过，
	// 后续任务的结果不可信。只记录标记而不拦调度，等于
	// 「知道有问题但还是继续用」。
	//
	// 返回 ok=false 而不是 error：被隔离是**正常状态**，
	// 调度方应当换一个 worker 试，而不是把整次派发判失败。
	if d.isQuarantined(workerID) {
		return nil, nil, false, nil
	}

	for i := 0; i < len(d.queue); i++ {
		jobID := d.queue[i]
		job, ok := d.jobs[jobID]
		if !ok || job.Status != JobPending {
			continue
		}
		lease, err := d.mgr.Assign(workerID, jobID, job.Spec.Requirements)
		if err != nil {
			switch {
			case errors.Is(err, errClaimProtocol):
				// Changing jobs cannot make an incompatible executor eligible.
				return nil, nil, false, err
			case errors.Is(err, ErrCapabilityMismatch),
				errors.Is(err, ErrResourceInsufficient),
				errors.Is(err, ErrWorkerUnavailable),
				errors.Is(err, ErrWorkerNotFound):
				continue
			default:
				return nil, nil, false, err
			}
		}
		job.Status = JobClaimed
		job.WorkerID = workerID
		job.LeaseID = lease.LeaseID
		_ = d.mgr.SetStatus(workerID, StatusBusy)
		spec := job.Spec.snapshot()
		d.queue = append(d.queue[:i], d.queue[i+1:]...)
		return &spec, lease, true, nil
	}
	return nil, nil, false, nil
}

// Complete 回写 worker 结果：校验 lease 归属 + Job 状态去重 + ReleaseLease + 唤醒等待方。
func (d *Dispatcher) Complete(rep ResultReport) (ResultAck, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	job, ok := d.jobs[rep.JobID]
	if !ok {
		return ResultAck{}, ErrJobNotFound
	}
	// 幂等去重：已终态不再二次处理，不二次 ReleaseLease。
	if job.Status == JobSucceeded || job.Status == JobFailed {
		return ResultAck{Acknowledged: true, Duplicate: true}, nil
	}
	// 校验 lease 归属（worker + lease 双重对账）。
	if job.LeaseID == "" || rep.LeaseID != job.LeaseID || rep.WorkerID != job.WorkerID {
		return ResultAck{Acknowledged: false, StaleLease: true}, nil
	}
	if rep.Rejection != nil {
		// Attribute the remote observation to the leased job, including when
		// the claim payload was damaged in transit.
		event := *rep.Rejection
		event.CandidateID = job.Spec.CandidateID
		if d.AdmissionSink != nil {
			if err := d.AdmissionSink(event); err != nil {
				return ResultAck{}, err
			}
		}
		job.Rejection = &event
		rep.Error = event.Error()
	}
	switch {
	case rep.Error != "":
		job.Status = JobFailed
		job.Err = rep.Error
		job.Facts = rep.Facts
	case rep.Result == nil:
		// 异常 worker 既未回传 error 也未回传 result：判失败，避免 nil 结果流向下游
		// optimizer.Evaluate 触发空指针（P1-2）。
		job.Status = JobFailed
		job.Err = "worker 未回传结果（result 为空）"
		job.Facts = rep.Facts
	default:
		result, err := rep.Result.ForProgram(job.Spec.ProgramID)
		if err != nil {
			job.Status, job.Err = JobFailed, err.Error()
		} else {
			job.Status, job.Result = JobSucceeded, result
		}
	}

	// 回滚事实落库 + 影响终态（backlog B5）。
	//
	// 用户拍板（phase-4-consensus §1）：回滚失败时**保留原始指标，
	// 但禁止进有效评价 + 隔离 Worker/Adapter 实例**。
	// 所以这里两件事都要做，不能只做一件：
	//
	//	① 保留 job.Result（上面已赋值）—— 丢弃指标等于丢掉「出现了什么问题」的证据
	//	② 状态改 JobFailed 并把原因写进 job.Err —— 否则那份指标会照常进入评价
	//
	// 只有 Attempted && !Succeeded 才算失败：
	// 「没尝试」（适配器无回滚能力）不是失败，把两者合并会让所有
	// 纯参数化程序都被判失败。
	job.Rollback = rep.Rollback
	if rep.Rollback.Attempted && !rep.Rollback.Succeeded {
		job.Status = JobFailed
		if job.Err == "" {
			job.Err = "回滚失败，环境可能仍是候选状态（需隔离该适配器实例）：" + rollbackReason(rep.Rollback)
		}
	}

	// 落库（backlog N17）。
	//
	// 只写内存是不够的：进程重启后回滚失败事实全部丢失，
	// 而「隔离 Worker/Adapter 实例」的决定依据正是它。事实丢了，
	// 隔离就不会发生，同一个脏实例会被反复使用 —— 后续实验
	// 在脏环境上跑出的数字**看起来完全正常**。
	//
	// 落库失败**不改变 Job 终态**：内存判定已经完成，且回滚事实
	// 已通过 Complete 的返回值告知调用方。把它升级成错误会让
	// 「库暂时不可用」变成「实验被判失败」，那是把存储故障
	// 记账到候选头上。只记日志，由 ListJobsRequiringIsolation
	// 的调用方在下次能连库时补查。
	if d.persist != nil {
		rec := &model.ExecutionJob{
			JobID:        job.Spec.JobID,
			ExperimentID: job.Spec.ExperimentID,
			CandidateID:  job.Spec.CandidateID,
			TaskID:       job.Spec.TaskID,
			// WorkerID 必须写：隔离门禁（Claim → isQuarantined）
			// 按**实例**匹配，没有这一列就匹配不到任何人。
			//
			// 这里曾经漏写（PR #106 只给 persistUnknownOutcomeLocked
			// 补了 WorkerID，漏了这条正常回传路径）。而这条路径
			// 才是「回滚失败」最常见的情形 —— 结果是隔离门禁
			// 在最需要它的时候失效。
			WorkerID: rep.WorkerID,
			Status:   string(job.Status),
			Err:      job.Err,
		}
		rec.ApplyRollback(model.RollbackStatusInput{
			Attempted: rep.Rollback.Attempted,
			Succeeded: rep.Rollback.Succeeded,
			Verified:  rep.Rollback.Verified,
			Dirty:     rep.Rollback.Dirty(),
			ErrText:   rollbackReason(rep.Rollback),
		})
		if perr := d.persist.SaveExecutionJob(rec); perr != nil {
			log.Printf("worker: 执行事实落库失败 job=%s（回滚事实仅存内存，进程重启会丢）: %v",
				job.Spec.JobID, perr)
		}
	}

	d.releaseLeaseLocked(rep.WorkerID, rep.LeaseID)
	close(job.done)
	return ResultAck{Acknowledged: true}, nil
}

// rollbackReason 取回滚失败的稳定描述。
func rollbackReason(st RollbackStatus) string {
	if st.ErrText != "" {
		return st.ErrText
	}
	return "适配器未给出原因"
}

// RequeueExpiredJobs 把过期 lease 对应的 Job 重置为 PENDING、attempt+1、重新入队。
// 返回被重排的 JobID（按 ID 排序，保证确定性）。
func (d *Dispatcher) RequeueExpiredJobs() []string {
	expired := d.mgr.ExpiredLeases()
	d.mu.Lock()
	defer d.mu.Unlock()
	requeued := make([]string, 0, len(expired))
	for _, lease := range expired {
		job, ok := d.jobs[lease.JobID]
		if !ok {
			// 孤儿 lease：归还资源即可。
			d.releaseLeaseLocked(lease.WorkerID, lease.LeaseID)
			continue
		}
		if job.Status != JobClaimed || job.LeaseID != lease.LeaseID {
			// 已被完成/接管，忽略（lease 可能已释放，此处兜底）。
			d.releaseLeaseLocked(lease.WorkerID, lease.LeaseID)
			continue
		}
		// 重排前先留下「上一 attempt 结果未知」的事实（N17 第二缺口）。
		//
		// 场景：worker 执行完实验、回滚失败、但在**回传结果之前**崩溃。
		// lease 过期后 Job 被重排给另一个 worker。此时环境可能仍是
		// 候选状态，而 execution_jobs 里什么都没有 —— 没有任何人知道，
		// 新 worker 会在脏环境上跑出「看起来完全正常」的数字。
		//
		// 所以这里必须记一条 UNKNOWN_OUTCOME 并要求隔离该 worker：
		// 它执行过，但没告诉我们结果。
		d.persistUnknownOutcomeLocked(job, &lease)

		job.Status = JobPending
		job.WorkerID = ""
		job.LeaseID = ""
		job.Attempt++
		job.Spec.Attempt = job.Attempt
		job.IdempotencyKey = fmt.Sprintf("%s-attempt-%d", lease.JobID, job.Attempt)
		job.Spec.IdempotencyKey = job.IdempotencyKey
		d.queue = append(d.queue, lease.JobID)
		d.releaseLeaseLocked(lease.WorkerID, lease.LeaseID)
		requeued = append(requeued, lease.JobID)
	}
	sort.Strings(requeued)
	return requeued
}

// releaseLeaseLocked 释放 lease 并协调 worker 状态（无活跃 lease 则回 READY）。
func (d *Dispatcher) releaseLeaseLocked(workerID, leaseID string) {
	_ = d.mgr.ReleaseLease(leaseID)
	if d.mgr.ActiveLeaseCount(workerID) == 0 {
		if w, err := d.mgr.Get(workerID); err == nil && w.Status != StatusOffline {
			_ = d.mgr.SetStatus(workerID, StatusReady)
		}
	}
}

// HasOnlineWorker 报告是否存在「在线」且声明 remote_exec 能力的远端 worker。
// 进程内 local-worker / replay-worker 不声明 remote_exec，故不会误判。
func (d *Dispatcher) HasOnlineWorker() bool {
	for _, w := range d.mgr.List() {
		if w.Status == StatusOffline {
			continue
		}
		if hasCapability(w.Capabilities, CapRemoteExec) {
			return true
		}
	}
	return false
}

// CanDispatch 报告是否存在「在线且能力 + 资源都满足需求」的远端 worker。
//
// 比 HasOnlineWorker 更严谨：只有存在真正能认领该需求的远端 worker 才返回 true，
// 避免「在线 worker 能力不匹配导致入队后无人认领」的永久挂起。
func (d *Dispatcher) CanDispatch(req Requirements) bool {
	for _, w := range d.mgr.List() {
		if w.Status == StatusOffline || !hasCapability(w.Capabilities, CapRemoteExec) {
			continue
		}
		if w.CheckClaimProtocol() != nil || !hasAllCapabilities(w.Capabilities, req.Capabilities) {
			continue
		}
		if w.Resources.CPUAvailable < req.CPU || w.Resources.MemoryAvailableMB < req.MemoryMB {
			continue
		}
		return true
	}
	return false
}

// ListJobs 返回 Job 视图（可按 workerID / status 过滤；空值表示不过滤）。
// 返回浅拷贝，避免调用方与内部状态并发读写竞态。
func (d *Dispatcher) ListJobs(workerID string, status JobStatus) []*Job {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]*Job, 0)
	for _, j := range d.jobs {
		if workerID != "" && j.WorkerID != workerID {
			continue
		}
		if status != "" && j.Status != status {
			continue
		}
		copyJob := *j
		copyJob.Spec = j.Spec.snapshot()
		out = append(out, &copyJob)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Spec.JobID < out[j].Spec.JobID })
	return out
}

// DispatchAndWait 入队并按 JobID 阻塞等待终端态，返回结果或 error。
//
// 等待键是 JobID（非 leaseID）：lease 过期重排后，等待方继续等同一 JobID，
// 由接管 worker 完成。ctx 超时仅中断本地等待，Job 仍留在队列（At-least-once）。
// 若调用方传入的 ctx 无 deadline，则兜底使用 d.dispatchTimeout，避免「入队后无
// 匹配 worker 认领」导致永久挂起（P1-1）。
func (d *Dispatcher) DispatchAndWait(ctx context.Context, spec JobSpec) (*benchmark.BenchmarkResult, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d.dispatchTimeout)
		defer cancel()
	}
	job, err := d.Enqueue(spec)
	if err != nil {
		return nil, err
	}
	done := job.done
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-done:
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	switch job.Status {
	case JobSucceeded:
		return job.Result, nil
	case JobFailed:
		// ★ N36 P3：返回**结构化**错误，不再 `fmt.Errorf` 拍平。
		//
		// 文案保持原样（`RemoteFailure.Error()` 就是 "远端执行失败: " + 原文），
		// 但类型变成了能实现 adapter.SkipCauser / warmup.Coder 的载体 ——
		// 于是 optimizer.Classify*Skip 一行不改就能在跨进程场景下拿到码。
		//
		// 只加字段不修这一处，协议上的 Facts 永远用不上：控制面在这里就把它丢了。
		if job.Rejection != nil {
			return nil, job.Rejection
		}
		return nil, NewRemoteFailure(job.Spec.JobID, job.Err, job.Facts)
	default:
		return nil, fmt.Errorf("远端执行未完成（状态 %s）", job.Status)
	}
}

// hasAllCapabilities 判断 caps 是否包含 req 要求的全部能力。
func hasAllCapabilities(caps, req []string) bool {
	for _, want := range req {
		if !hasCapability(caps, want) {
			return false
		}
	}
	return true
}

// persistUnknownOutcomeLocked 记录「上一 attempt 执行过但结果未知」。
//
// 只在**从未落过终态记录**时写：若已有记录（说明结果已回传），
// 不得覆盖 —— 那会把「回滚成功」改成「结果未知」，
// 导致正常的 worker 被误锁进隔离池。
//
// 「要求隔离」的判据是 Attempted=true && Succeeded=false：
//
//	我们不知道它有没有回滚（结果没回来），所以必须假设
//	「尝试过但没成功」—— 这是安全的一侧。若它其实没改环境，
//	隔离的代价是多起一个 worker 实例；若它改了而没隔离，
//	代价是后续实验全部建在脏环境上。两者不对等。
func (d *Dispatcher) persistUnknownOutcomeLocked(job *Job, lease *Lease) {
	if d.persist == nil || job == nil {
		return
	}
	// 已有记录的：说明这个 Job 的结果已经回过一次，不动。
	if _, err := d.persist.LoadExecutionJob(job.Spec.JobID); err == nil {
		return
	}

	rec := &model.ExecutionJob{
		JobID:        job.Spec.JobID,
		ExperimentID: job.Spec.ExperimentID,
		CandidateID:  job.Spec.CandidateID,
		TaskID:       job.Spec.TaskID,
		// WorkerID 必须记：隔离是按**实例**的，不是按 Job。
		// 漏了这一列，隔离清单只能回答「哪个 Job 出过问题」，
		// 却回答不了「哪个实例必须避开」—— 门禁就没有依据。
		WorkerID: lease.WorkerID,
		Status:   "UNKNOWN_OUTCOME",
		Err: fmt.Sprintf("worker %s 在回传结果前失效（lease %s 过期，attempt %d）：环境状态未知",
			lease.WorkerID, lease.LeaseID, job.Attempt),
		RollbackAttempted: true,
		RollbackSucceeded: false,
		RollbackError:     "结果未回传，无法确认是否回滚",
	}
	if perr := d.persist.SaveExecutionJob(rec); perr != nil {
		log.Printf("worker: 重排时记录结果未知失败 job=%s（隔离依据会缺失）: %v",
			job.Spec.JobID, perr)
	}
}

// isQuarantined 判断 worker 是否有未清除的隔离记录。
//
// 判据：该 worker 名下存在 `RollbackAttempted && !RollbackSucceeded`
// 的执行记录。这正是「尝试过回滚但没成功」—— 环境可能仍是
// 候选状态。
//
// 查询失败时**按隔离处理**（保守方向）：库不可用时无法证明
// 它是干净的，而「误隔离」的代价是多起一个实例，
// 「误放行」的代价是后续所有实验建在脏环境上。
func (d *Dispatcher) isQuarantined(workerID string) bool {
	if d.persist == nil || workerID == "" {
		return false
	}
	recs, err := d.persist.ListJobsRequiringIsolation(1000)
	if err != nil {
		log.Printf("worker: 查询隔离清单失败，按隔离处理 worker=%s: %v", workerID, err)
		return true
	}
	for _, r := range recs {
		if r.WorkerID == workerID {
			return true
		}
	}
	return false
}

package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/agent"
	"rsi-platform/internal/artifact"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/codingagent"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/replay"
	"rsi-platform/internal/worker"
)

// eventStore 是任务事件落库的持久化 seam（*store.Repository / *Persister 均满足）。
//
// 之所以抽成接口而非直接依赖 *Persister：① 让「落库失败不影响优化任务」这条铁律
// 可以用一个必定报错的假实现单测覆盖；② 允许未来换成批量/异步写入实现而不改 Runner。
type eventStore interface {
	CreateTaskEvent(row *model.TaskEvent) error
}

// taskStore 是任务状态 / 进度 / 恢复的持久化 seam（*Persister 满足，测试可注入假实现）。
//
// 与 eventStore 分开是为了让「事件落库」与「任务台账落库」各自演进：
// 任务台账只写状态机跃迁与候选/实验产出，事件写每一条 stream，两者频率差一个量级。
type taskStore interface {
	// SetTaskStatus 更新任务状态（单列轻量 UPDATE）。
	SetTaskStatus(taskID, status string) error
	// SaveTaskProgress 更新进度计数（budget_consumed，单列 jsonb UPDATE）。
	SaveTaskProgress(taskID string, consumed map[string]interface{}) error
	// ListRunningTasks 返回全部非终态任务（启动恢复用）。
	ListRunningTasks() ([]*model.OptimizationTask, error)
	// MarkTaskInterrupted 标记任务为 INTERRUPTED 并记录原因。
	MarkTaskInterrupted(taskID, reason string) error
}

// evalNetworkRemoveTimeout 是任务结束时删除专属压测网络的超时。
//
// 与 adapter 内部的 rm 超时（20s）取同一量级：阻塞更久没有收益（删不掉就是有容器连着，
// 再等也不会自己消失），而任务已经产出结果，收尾不应拖慢任务状态跃迁。
const evalNetworkRemoveTimeout = 20 * time.Second

// interruptedReason 是服务重启后对遗留运行中任务的中断原因（写 last_error 与事件流）。
const interruptedReason = "服务重启中断：进程退出时任务仍在运行，执行器已丢失，需要手动重跑"

// defaultOptimizationRounds 是请求未指定轮次时的默认优化迭代轮数。
//
// 单独提成常量是因为它现在有四个出口：压测引擎采样轮数、agent 迭代轮数、
// 内存态任务、落库任务行。散落的字面量 3 很容易只改一处，导致「界面显示 3 轮、
// 实际跑 2 轮」这类说不清的问题。
const defaultOptimizationRounds = 3

// 续跑（断点续跑）相关的错误哨兵：HTTP 层据此映射 400/404/503 与稳定的 code。
var (
	// ErrUnknownTask 表示任务不存在。
	ErrUnknownTask = errors.New("任务不存在")
	// ErrNoCheckpoint 表示任务没有可用检查点（从未存过检查点，或检查点已丢失）。
	ErrNoCheckpoint = errors.New("该任务没有可用检查点，无法续跑，请使用 Rerun 从头重跑")
	// ErrResumeNotAllowed 表示任务当前状态不允许续跑（只有 INTERRUPTED / FAILED 可以）。
	ErrResumeNotAllowed = errors.New("任务当前状态不允许续跑")
	// ErrCheckpointDisabled 表示本进程未启用检查点存储（数据库未接线）。
	ErrCheckpointDisabled = errors.New("本进程未启用检查点存储（数据库未接线）")
)

// resumeStatuses 是允许续跑的任务状态集合。
//
// INTERRUPTED 是进程重启/人工中断后的自然状态；FAILED 允许续跑是因为失败可能发生在
// 某一轮之后的收尾阶段（如源码优化或落库），已完成的轮次结果不该被浪费。
var resumeStatuses = map[string]bool{"INTERRUPTED": true, "FAILED": true}

// eventBroker 是单任务的 Agent 事件广播（用于 SSE 实时推送）。
type eventBroker struct {
	mu   sync.Mutex
	subs map[chan AgentEvent]struct{}
}

func newEventBroker() *eventBroker {
	return &eventBroker{subs: make(map[chan AgentEvent]struct{})}
}

// publish 向所有订阅者广播事件；订阅者消费过慢时丢弃（不阻塞优化主流程）。
func (b *eventBroker) publish(e AgentEvent) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- e:
		default: // 丢弃，避免阻塞
		}
	}
}

// subscribe 注册一个订阅者，返回事件通道与取消函数。
func (b *eventBroker) subscribe() (chan AgentEvent, func()) {
	ch := make(chan AgentEvent, 64)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
		close(ch)
	}
}

// Runner 是优化任务的编排器：状态机、事件流与结果存储。
type Runner struct {
	admissionSink adapter.AdmissionSink
	reg           *Registry
	resolver      llm.Resolver          // 可选：配置后启用 LLM Agent 自回归，否则规则化搜索
	persister     *Persister            // 可选：任务/候选/评价落库（nil 时仅内存态）
	strategies    *meta.Registry        // 可选：Meta-Optimizer 策略回灌
	knowledge     *KnowledgeService     // 可选：实验后沉淀知识（nil 时跳过）
	artifacts     *artifact.Manager     // 可选：候选 metrics 产物落盘（nil 时跳过）
	workerMgr     *worker.Manager       // 可选：实验执行经 Worker 调度（nil 时单机直连 benchmark）
	workerID      string                // 执行实验的 Worker ID
	dispatcher    *worker.Dispatcher    // 可选：候选评价分布式分发通道（nil=进程内）
	codingAgent   *codingagent.Client   // 可选：本地 coding agent（源码优化编码环节委托）
	recorder      *replay.Recorder      // 可选：可回放工件采集（nil 时 no-op，不阻断在线主链路）
	eventStore    eventStore            // 可选：Agent 事件落库（nil 时仅内存态，回放 API 依赖它）
	taskStore     taskStore             // 可选：任务台账落库（nil 时仅内存态，启动恢复依赖它）
	ckptStore     agent.CheckpointStore // 可选：检查点存储（nil 时关闭断点续跑，行为与之前一致）
	// execHook 是异步执行入口的测试 seam（nil = 生产路径，真的起 goroutine 跑优化闭环）。
	// 仅用于单测覆盖 ResumeTask 的状态重置与返回契约，不必拉起真实闭环。
	execHook func(task *Task, req CreateTaskRequest, ckpt *agent.Checkpoint)
	mu       sync.RWMutex
	tasks    map[string]*Task
	brokers  map[string]*eventBroker
	progress map[string]map[string]int // 任务的候选/实验/评价进度计数（按事件累加）
	seq      int
}

// NewRunner 创建任务编排器。resolver 为 nil 或未启用时使用规则化搜索兜底；persister 为 nil 时仅内存态。
//
// persister 非 nil 时同时作为事件落库通道与任务台账落库通道（两者是同一个 DB），
// 保证「创建任务即有事件回放」与「进程重启后能识别遗留运行中任务」。
func NewRunner(reg *Registry, resolver llm.Resolver, persister *Persister, strategies *meta.Registry) *Runner {
	var sink adapter.AdmissionSink
	var es eventStore
	var ts taskStore
	if persister != nil {
		sink = AdmissionEventSink(persister.repo)
		es = persister
		ts = persister
	}
	return &Runner{
		admissionSink: sink,
		reg:           reg,
		resolver:      resolver,
		persister:     persister,
		strategies:    strategies,
		eventStore:    es,
		taskStore:     ts,
		tasks:         make(map[string]*Task),
		brokers:       make(map[string]*eventBroker),
		progress:      make(map[string]map[string]int),
	}
}

// SetEventStore 覆盖事件落库通道（nil = 关闭落库，仅内存态）。
// 供 composition root 显式接线与测试注入（含故意报错的实现）使用。
func (r *Runner) SetEventStore(s eventStore) { r.eventStore = s }

// SetTaskStore 覆盖任务台账落库通道（nil = 仅内存态，启动恢复将 no-op）。
// 供测试注入假实现与未来替换存储实现使用。
func (r *Runner) SetTaskStore(s taskStore) { r.taskStore = s }

// SetCheckpointStore 注入检查点存储（nil = 关闭断点续跑：不落检查点、Recover 不提示续跑）。
//
// 检查点按轮次落库，使「跑了两天的长任务」在进程退出后能从上一轮继续，而不是从头再来。
func (r *Runner) SetCheckpointStore(s agent.CheckpointStore) { r.ckptStore = s }

// LLMEnabled 报告当前是否启用 LLM Agent 模式。
func (r *Runner) LLMEnabled() bool { return r.resolver != nil && r.resolver.Enabled() }

// SetKnowledgeService 注入知识服务（实验完成后沉淀知识）。
func (r *Runner) SetKnowledgeService(ks *KnowledgeService) { r.knowledge = ks }

// SetArtifactManager 注入产物管理器（实验完成后落盘候选 metrics）。
func (r *Runner) SetArtifactManager(m *artifact.Manager) { r.artifacts = m }

// SetWorkerScheduler 注入 Worker 调度（实验执行经 Worker 领取/租约/归还，D04 §16.3）。
func (r *Runner) SetWorkerScheduler(mgr *worker.Manager, workerID string) {
	r.workerMgr = mgr
	r.workerID = workerID
}

// SetDispatcher 注入候选评价分布式分发通道（nil=进程内执行）。
func (r *Runner) SetDispatcher(d *worker.Dispatcher) {
	r.dispatcher = d
	if d != nil {
		d.AdmissionSink = r.admissionSink
	}
}

// SetCodingAgent 注入本地 coding agent（源码优化「编码」环节委托给它自主改码）。
func (r *Runner) SetCodingAgent(c *codingagent.Client) { r.codingAgent = c }

// SetRecorder 注入可回放工件采集器（nil 时采集 no-op，不影响在线优化主链路）。
func (r *Runner) SetRecorder(rec *replay.Recorder) { r.recorder = rec }

func (r *Runner) nextID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	return fmt.Sprintf("task-%d", r.seq)
}

// Create 校验并创建优化任务，异步启动执行。
func (r *Runner) Create(req CreateTaskRequest) (*Task, error) {
	req.Goal.Minimize = slices.Clone(req.Goal.Minimize)
	req.Goal.Constraints = slices.Clone(req.Goal.Constraints)
	if err := req.bindObjects(); err != nil {
		return nil, err
	}
	goal := goalToOptimizer(req.Goal)
	if err := goal.Validate(); err != nil {
		return nil, err
	}
	var err error
	req.frozenContract, err = r.freezeTaskVerification(req.ProgramID, goal)
	if err != nil {
		return nil, err
	}

	// 搜索策略在入口归一化 + 校验，非法值直接拒绝。
	//
	// 绝不能静默回落 grid：本次修复要消灭的正是「用户选了但不生效」，
	// 用一个静默回落去兜住脏值，等于把同一个病换个地方再犯。空值 = auto（没偏好）。
	strategy, err := optimizer.NormalizeSearchStrategy(req.SearchStrategy)
	if err != nil {
		return nil, err
	}
	req.SearchStrategy = strategy
	if req.Rounds <= 0 {
		// 归一化到实际会跑的轮数：内存态、落库、重跑三处必须看到同一个值。
		req.Rounds = defaultOptimizationRounds
	}
	// 产出量上下限（每轮候选数、假设数）同样在入口归一化 + 校验。
	//
	// 在这里拒绝非法配置（负数、下限 > 上限、超过硬上限）而不是执行时截断：
	// 截断会让用户以为「我配的 8~2 / 每轮 200 个」生效了，实际跑的是别的数 ——
	// 与搜索策略那个缺陷同一类（操作看起来成功、语义已经变了）。
	limits, err := optimizer.NormalizeGenerationLimits(req.GenerationLimits)
	if err != nil {
		return nil, err
	}
	req.GenerationLimits = limits

	id := r.nextID()

	// 落库（可选）：确保资源链 + 创建持久化任务，成功则用 DB 生成的任务 ID。
	if r.persister != nil {
		// program_type / source_type 直接问注册表：内置程序（含 Composition Root 注入的
		// 领域程序）与用户程序都从各自声明取值。原先的 programMeta 只查内置程序，
		// 用户程序永远拿到空值 —— 那是缺陷，不是现状（p1b-design §2.2）。
		pt, st := r.reg.ProgramType(req.ProgramID), r.reg.SourceType(req.ProgramID)
		if refs, err := r.persister.EnsureBaseResources(req.ProgramID, r.reg.Name(req.ProgramID), pt, st); err == nil {
			if mt, err := r.persister.createTask(refs, req.Goal, r.reg.Name(req.ProgramID), req.frozenContract); err == nil {
				id = mt.ID
				// 运行参数落库：不落库则「一键重跑」拿不到用户选的策略、轮次与产出量配置，
				// 会静默用默认值跑出一个看起来正常、实则不是同一个实验的新任务。
				if perr := r.persister.SaveTaskRunParams(mt.ID, req.SearchStrategy, req.Rounds, req.GenerationLimits); perr != nil {
					log.Printf("警告：任务 %s 的运行参数落库失败（不影响执行）: %v", mt.ID, perr)
				}
			} else {
				return nil, err
			}
		} else {
			return nil, err
		}
	}

	now := time.Now().Format(time.RFC3339)
	task := &Task{
		TaskID:           id,
		verificationHash: req.frozenContract.VerificationHash,
		Object:           req.Goal.Object,
		ProgramID:        req.ProgramID,
		ProgramName:      r.reg.Name(req.ProgramID),
		Status:           "CREATED",
		Goal:             req.Goal,
		StartedAt:        now,
		SearchStrategy:   req.SearchStrategy,
		Rounds:           req.Rounds,
		// 存一份副本的指针：Task 是对外 DTO，后续 req 若被复用不应连带改掉已创建任务的配置。
		GenerationLimits: &req.GenerationLimits,
		Events:           []AgentEvent{},
	}

	r.mu.Lock()
	r.tasks[id] = task
	r.brokers[id] = newEventBroker()
	r.mu.Unlock()

	r.emit(id, AgentEvent{Role: "planner", Type: "status", Stage: "CREATED", Message: "优化任务已创建，准备启动"})

	go r.run(task, req)
	return task, nil
}

// Get 返回任务状态（内存优先，否则从 DB 重建历史任务）。
func (r *Runner) Get(id string) (*Task, bool) {
	r.mu.RLock()
	t, ok := r.tasks[id]
	r.mu.RUnlock()
	if ok {
		return t, true
	}
	if r.persister != nil {
		if ht, err := r.persister.GetHistoricalTask(id); err == nil {
			return ht, true
		}
	}
	return nil, false
}

// List 返回全部任务：内存态 + DB 历史（去重，内存优先）。
func (r *Runner) List() []Task {
	r.mu.RLock()
	out := make([]Task, 0, len(r.tasks))
	seen := make(map[string]bool, len(r.tasks))
	for _, t := range r.tasks {
		out = append(out, *t)
		seen[t.TaskID] = true
	}
	r.mu.RUnlock()

	if r.persister != nil {
		if hist, err := r.persister.ListHistoricalTasks(); err == nil {
			for _, t := range hist {
				if !seen[t.TaskID] {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

// Cancel 取消一个运行中的任务（尽力而为，引擎当前为同步执行，取消在下一次检查点生效）。
//
// 取消也必须写库：否则进程重启后该任务仍是非终态，会被恢复流程误判为「中断」。
func (r *Runner) Cancel(id string) bool {
	r.mu.Lock()
	t, ok := r.tasks[id]
	if !ok {
		r.mu.Unlock()
		return false
	}
	if t.Status == "COMPLETED" || t.Status == "FAILED" || t.Status == "CANCELLED" {
		r.mu.Unlock()
		return false
	}
	t.Status = "CANCELLED"
	r.mu.Unlock()

	r.persistStatus(id, "CANCELLED")
	return true
}

// Subscribe 返回任务的已积累事件快照 + 实时事件通道 + 取消函数。
func (r *Runner) Subscribe(id string) ([]AgentEvent, <-chan AgentEvent, func(), bool) {
	r.mu.RLock()
	t, ok := r.tasks[id]
	b, bok := r.brokers[id]
	var hist []AgentEvent
	if ok {
		hist = append([]AgentEvent(nil), t.Events...)
	}
	r.mu.RUnlock()
	if !ok || !bok {
		return nil, nil, nil, false
	}
	ch, cancel := b.subscribe()
	return hist, ch, cancel, true
}

// emit 记录事件到任务历史并广播（供引擎 observer 回调与 runner 自身使用）。
//
// 顺序固定为「内存态 → 事件落库 → 状态/进度落库 → SSE 广播」：
//   - 落库在广播之前，保证前端一旦看到某事件，回放 API 一定能读到它；
//   - 落库是 best-effort（见 persistEvent / persistStatus / persistProgress），
//     失败只记日志，不影响优化主流程；
//   - 只有「状态机跃迁」与「候选/实验/评价产出」两类事件才写任务台账，
//     避免每条事件都写整行任务（事件量级是岗位数的十倍以上）。
func (r *Runner) emit(taskID string, e AgentEvent) {
	r.mu.Lock()
	t := r.tasks[taskID]
	if t == nil {
		r.mu.Unlock()
		return
	}
	prevStatus := t.Status
	e.Seq = len(t.Events) + 1
	if e.At == "" {
		e.At = time.Now().Format(time.RFC3339)
	}
	if e.Stage != "" {
		t.Status = e.Stage
	}
	t.Events = append(t.Events, e)
	statusChanged := e.Stage != "" && e.Stage != prevStatus
	newStatus := t.Status
	progress := r.bumpProgressLocked(taskID, e)
	r.mu.Unlock()

	// 落库放在锁外：DB 写不占据 Runner 的全局锁，避免拖慢并发任务的 SSE 推送。
	r.persistEvent(taskID, e)
	if statusChanged {
		r.persistStatus(taskID, newStatus)
	}
	if progress != nil {
		r.persistProgress(taskID, progress)
	}

	if b, ok := func() (*eventBroker, bool) {
		r.mu.RLock()
		defer r.mu.RUnlock()
		b, ok := r.brokers[taskID]
		return b, ok
	}(); ok {
		b.publish(e)
	}
}

// bumpProgressLocked 累加候选/实验/评价事件计数，返回待落库的进度快照。
//
// 调用方必须持有 r.mu 写锁。仅这三类事件返回非 nil，其余事件不产生写库。
func (r *Runner) bumpProgressLocked(taskID string, e AgentEvent) map[string]interface{} {
	if r.taskStore == nil {
		return nil
	}
	var key string
	switch e.Type {
	case "candidate":
		key = "candidate_events"
	case "experiment":
		key = "experiment_events"
	case "evaluation":
		key = "evaluation_events"
	default:
		return nil
	}
	if r.progress == nil {
		r.progress = make(map[string]map[string]int)
	}
	counter := r.progress[taskID]
	if counter == nil {
		counter = make(map[string]int, 3)
		r.progress[taskID] = counter
	}
	counter[key]++
	out := make(map[string]interface{}, len(counter))
	for k, v := range counter {
		out[k] = v
	}
	return out
}

// persistStatus 把状态机跃迁写入任务台账（best-effort，失败只记日志）。
func (r *Runner) persistStatus(taskID, status string) {
	if r.taskStore == nil {
		return
	}
	if err := r.taskStore.SetTaskStatus(taskID, status); err != nil {
		log.Printf("警告：任务 %s 状态 %s 落库失败（不影响优化主流程）: %v", taskID, status, err)
	}
}

// persistProgress 把候选/实验/评价进度计数写入任务台账（best-effort，失败只记日志）。
func (r *Runner) persistProgress(taskID string, consumed map[string]interface{}) {
	if r.taskStore == nil {
		return
	}
	if err := r.taskStore.SaveTaskProgress(taskID, consumed); err != nil {
		log.Printf("警告：任务 %s 进度落库失败（不影响优化主流程）: %v", taskID, err)
	}
}

// clearProgress 释放任务的进度计数（终态后不再需要，避免长时间运行累积内存）。
func (r *Runner) clearProgress(taskID string) {
	r.mu.Lock()
	delete(r.progress, taskID)
	r.mu.Unlock()
}

// persistEvent 把一条事件写入事件表（best-effort）。
//
// 落库策略：同步单条 insert。理由见 docs 与回报说明——单任务事件量在数十到数百条量级，
// 单条 insert 相对秒级的 benchmark 可忽略；同步写入换来「事件顺序确定 + 进程退出不丢事件 +
// 回放读取零延迟」，且天然规避异步队列的 goroutine 泄漏与关停 flush 问题。
// 唯一代价是 DB 抖动会给 emit 带来毫秒级延迟，故必须保证失败不向上抛。
func (r *Runner) persistEvent(taskID string, e AgentEvent) {
	if r.eventStore == nil {
		return
	}
	row := model.NewTaskEvent(taskID, e.Seq, e.Round, e.Role, e.Type, e.Stage, e.Message, e.At)
	row.Visibility = e.Visibility
	if err := r.eventStore.CreateTaskEvent(row); err != nil {
		// 绝不因事件丢失而让优化任务失败：仅记日志，继续推 SSE。
		log.Printf("警告：任务 %s 事件 seq=%d 落库失败（不影响优化主流程）: %v", taskID, e.Seq, err)
	}
}

// EventHistory 返回内存态任务的事件快照（按 seq 升序）。
//
// 供回放 API 在 DB 不可用（或事件尚未落库）时兜底；第二个返回值表示任务是否在内存中。
func (r *Runner) EventHistory(taskID string) ([]AgentEvent, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tasks[taskID]
	if !ok {
		return nil, false
	}
	return append([]AgentEvent(nil), t.Events...), true
}

// observer 把引擎事件桥接到 Runner 事件通道（Round 透传，0 表示非轮次阶段）。
func (r *Runner) observer(taskID string) optimizer.Observer {
	return func(ev optimizer.Event) {
		r.emit(taskID, AgentEvent{
			Role: ev.Role, Type: ev.Type, Stage: ev.Stage, Round: ev.Round, Message: ev.Message,
			Visibility: (*model.CandidateVisibility)(ev.Visibility),
		})
	}
}

// run 在后台执行一次完整的优化闭环（无续跑）。
func (r *Runner) run(task *Task, req CreateTaskRequest) { r.execute(task, req, nil) }

// execute 执行优化闭环；ckpt 非 nil 时从该检查点续跑（在 LLM 多 Agent 路径上生效）。
//
// 已配置 LLM 时走多 Agent 自回归（agent.Runner）；否则回退规则化 Engine。
// 状态机：CREATED → DISCOVERING → BASELINING → ANALYZING → OPTIMIZING → EXPERIMENTING → EVALUATING → COMPLETED/FAILED。
func (r *Runner) execute(task *Task, req CreateTaskRequest, ckpt *agent.Checkpoint) {
	defer func() {
		if rec := recover(); rec != nil {
			r.finish(task.TaskID, "FAILED", fmt.Sprintf("panic: %v", rec))
		}
	}()

	if err := req.bindObjects(); err != nil {
		r.finish(task.TaskID, "FAILED", err.Error())
		return
	}
	a := r.reg.Adapter(req.ProgramID)
	if a == nil {
		r.finish(task.TaskID, "FAILED", fmt.Sprintf("程序 %s 无可用 Adapter（未注册适配器）", req.ProgramID))
		return
	}
	actx := r.reg.Context(req.ProgramID)
	if v := req.frozenContract.Verification; v != nil {
		actx.Build = adapter.CloneBuildSpec(v.Build)
	}
	// 任务 ID 必须写进 ctx：适配器的 taskIDOf(ctx) 用它给 serve 容器打 rsi.task 标签
	// （精确回收 ReapServe{TaskID} 依赖它），ServeEvaluator 也用它派生任务专属网络名。
	// Registry.Context 是按程序塑造的（program_id + work_dir + environments），不含任务维度，
	// 因此漏了这一行时标签会静默为空，回收退化成「只有 owner/TTL」。
	actx.TaskID = strings.TrimSpace(task.TaskID)
	// 任务结束后恢复领域配置（消除参数优化对长驻服务的配置副作用，对齐 L3 worktree 隔离原则）。
	defer restoreComponentConfig(a, actx)
	goal := goalToOptimizer(req.Goal)

	// 回放工件采集（可选，Recorder 为 nil 时 no-op）：必须在 engine 执行前深拷贝初始配置，
	// 因为候选会逐次改写 actx.Configuration（每次合并产出一个新 map 并替换掉旧的），
	// 执行完的 ctx 已不是「初始配置」。
	var initSnapshot *replayConfigSnapshot
	if r.recorder != nil {
		initSnapshot = &replayConfigSnapshot{
			config:  replay.CloneConfig(actx.Configuration),
			env:     replay.CloneEnv(actx.Environment),
			build:   replay.CloneBuildSpec(actx.Build),
			version: actx.ProgramVersion,
			workDir: actx.WorkDir,
			source:  replay.CaptureSourceSnapshot(a, actx),
		}
	}

	rounds := req.Rounds
	if rounds <= 0 {
		rounds = defaultOptimizationRounds
	}
	be := benchmark.NewEngineWithRounds(rounds)

	spec := benchmark.RunSpec{
		Objects:      req.Objects,
		ExperimentID: task.TaskID + "-exp",
		TaskID:       task.TaskID,
		ProgramID:    req.ProgramID,
		AdapterID:    req.ProgramID + "-adapter",
	}
	wl := benchmark.Workload{Object: req.Goal.Object, ID: "wl-1", WarmupSeconds: r.reg.WarmupSeconds(req.ProgramID)}

	var report *optimizer.Report
	var err error

	// 候选评价模式判定（设计 C8 / F-补1）。
	//
	// serveCapable 用「忽略分发闸」的判定：它的用途是识别「有 serve 能力但被分发挡下」这个
	// 冲突并显式告警。真正的模式用 evalDecision（含第四道闸）。
	// 为什么两条判定都在这里：network / ServeRunner 注入 / 事件都要用到同一个结论，
	// 三处各判一次必然分叉（而分叉的后果是「判定 serve、却按 once 组装」——报告不可比）。
	serveCapable := benchmark.ResolveEvalMode(a, actx, false)
	evalDecision := benchmark.ResolveEvalMode(a, actx, r.dispatcher != nil)
	if serveCapable.IsServe() && !evalDecision.IsServe() {
		// 禁止静默丢弃：serve 能力成立却被分发挡下，必须让用户看到原因与修法。
		r.emit(task.TaskID, AgentEvent{Role: "experiment", Type: "error", Stage: "",
			Message: fmt.Sprintf("检测到 serve 评测能力，但 worker 分发已启用（%s）→ 强制回退 once 自测量。serve 请求不携带执行环境，发到 worker 上会得到「目标起不来」的二次失败；如需 serve 评测请关闭 worker 分发", benchmark.ReasonWorkerDispatchEnabled)})
	}

	// serve 资源回收（容器 + 任务网络）：注册在 if/else **之前** = 两条执行路径的汇合点。
	//
	// 为什么必须在这里而不是只在 agent 里：任务执行有两条互斥路径 —— LLM 路径（ar.Run）
	// 与无模型回退路径（engine.Run）。只在 agent.Runner.Run 里做 defer 的话，**没配模型时
	// （默认兜底路径）serve 资源永远不会被回收**，而这正是大多数部署的默认路径。
	// 用 defer 而不是在 if/else 后面直接调：这样 err 早退、panic、以及上面几处 return 也全覆盖。
	// 回收本身失败只 log / emit，不会影响任务结果（见 releaseTaskServeResources）。
	defer r.releaseTaskServeResources(actx, task.TaskID, evalDecision.IsServe())

	if r.resolver != nil && r.resolver.Enabled() {
		// LLM 多 Agent 自回归（D02 §5/§6）。
		r.emit(task.TaskID, AgentEvent{Role: "planner", Type: "status", Stage: "CREATED", Message: "已启用 LLM 多 Agent 自回归模式"})
		ar := agent.New(r.resolver, a, be, wl, spec, req.frozenContract)
		if r.knowledge != nil {
			ar.SetKnowledgeStore(r.knowledge.store)
		}
		ar.Admission.Sink = r.admissionSink
		ar.SetObserver(r.observer(task.TaskID))
		ar.SetStrategyRegistry(r.strategies)
		// req.Rounds 同时是两个东西：压测引擎的采样轮数（已在上面 NewEngineWithRounds 设过）
		// 与优化迭代轮数。不设后者的话，Runner 会停在构造时的默认 3 轮 —— 用户传 rounds=1
		// 却跑满 3 轮、调用 3 次 agent，任务耗时翻数倍且毫无提示。见 SetRounds 的说明。
		ar.SetRounds(rounds)
		// 用户的搜索策略必须真正传进 agent：此前这条分支完全没读 req.SearchStrategy，
		// 于是界面上的 Grid/Random 在 LLM 主路径上静默失效（详见 agent.SetSearchStrategy）。
		// 优先级由 agent 侧统一解析：用户显式指定 > ACTIVE 策略 > 默认 grid。
		ar.SetSearchStrategy(req.SearchStrategy)
		// 产出量上下限（每轮候选数 / 假设数）必须传进 agent：这是「防模型偷懒」的唯一
		// 生效点 —— 提示词里的数字从它来，事后校验（少于下限 / 多于上限）也用它。
		// 不接线的后果与搜索策略那次一样：界面上配了 3~5 条假设，实际提示词还是写死的 2~4。
		ar.SetGenerationLimits(req.GenerationLimits)
		ar.SetWorkerScheduler(r.workerMgr, r.workerID)
		ar.SetDispatcher(r.dispatcher)
		ar.SetCodingAgent(r.codingAgent)
		ar.SetArtifactManager(r.artifacts)
		ar.SetTaskID(task.TaskID)
		// serve 分流的接线：采样实现就是 be 本身（*benchmark.Engine 实现了 optimizer.ServeRunner）。
		// 只在判定为 serve 时注入：注入 nil 会让引擎回退 once 并报「未注入 ServeRunner」，
		// 那是接线缺陷的语义，不该在「本该 once」的任务上出现。
		if evalDecision.IsServe() {
			ar.SetEvalMode(benchmark.EvalModeServe)
			ar.SetServeRunner(be)
		}
		if r.ckptStore != nil {
			// 每轮结束落库检查点（nil 时不启用，行为与之前完全一致）。
			ar.SetCheckpointStore(r.ckptStore)
		}
		if ckpt != nil {
			// 续跑：目标哈希在这里校验（目标变了必须拒绝，不能拿旧结果给新目标背书）。
			if rerr := ar.ResumeFrom(ckpt, goal); rerr != nil {
				r.finish(task.TaskID, "FAILED", "续跑失败: "+rerr.Error())
				return
			}
			r.emit(task.TaskID, AgentEvent{Role: "planner", Type: "status", Stage: "CREATED",
				Message: fmt.Sprintf("已从检查点恢复状态：第 %d 轮、%d 个候选结果（不重跑已完成实验）",
					ckpt.Round, len(ckpt.Evals))})
		}
		report, err = ar.Run(goal, actx)
	} else {
		// 规则化搜索兜底（无模型时）。
		//
		// 算法解析与 agent 路径共用 optimizer.ResolveSearchStrategy（用户显式指定 >
		// ACTIVE 策略 > 默认 grid）：两条路径各写一套判断，迟早会分叉成
		// 「有模型时你选 random 生效、没模型时又不生效」这种更难查的形态。
		alg := optimizer.ResolveSearchStrategy(req.SearchStrategy, r.activeSearchAlgorithm())
		// 让用户看到这条路径用的是哪个算法、谁定的 —— 无模型部署下这是唯一的分支，
		// 不说清就只能靠猜。
		r.emit(task.TaskID, AgentEvent{Role: "optimizer", Type: "status", Stage: "CREATED",
			Message: fmt.Sprintf("未启用模型，使用规则化搜索：%s（%s）",
				alg, optimizer.DescribeSearchStrategySource(req.SearchStrategy, r.activeSearchAlgorithm()))})
		// 产出量上下限是本路径**不适用**的配置（规则化 Engine 一次性生成 max_experiments 个
		// 候选，既没有轮次也没有模型），用户改过就必须说清它在这条路径上不生效 ——
		// 否则「我配了每轮 3~5 个，怎么没用」会变成又一个说不清的问题。
		if !req.GenerationLimits.IsDefault() {
			r.emit(task.TaskID, AgentEvent{Role: "optimizer", Type: "status", Stage: "CREATED",
				Message: fmt.Sprintf("注意：本条路径不适用「%s」配置（规则化搜索一次性生成 %d 个候选，不分组轮次）；该配置只在启用模型后的多 Agent 路径上生效",
					req.GenerationLimits.Describe(), goal.MaxExperiments)})
		}
		searcher := optimizer.NewSearcher(alg, time.Now().UnixNano())
		engine := optimizer.NewEngine(a, be, searcher, wl, spec, req.frozenContract)
		engine.Admission.Sink = r.admissionSink
		engine.SetObserver(r.observer(task.TaskID))
		if evalDecision.IsServe() {
			// serve 必须进程内执行：判定为 serve 时 dispatcher 必为 nil（第四道闸），
			// 因此这里与 SetBenchRunner 天然互斥，不存在「两个 seam 同时生效」的组合。
			engine.SetEvalMode(benchmark.EvalModeServe)
			engine.SetServeRunner(be)
		} else if r.dispatcher != nil {
			engine.SetBenchRunner(r.distributedBenchRunner(task.TaskID, a, be, wl))
		}
		report, err = engine.Run(goal, actx)
	}

	if err != nil {
		r.finish(task.TaskID, "FAILED", err.Error())
		return
	}

	dto := reportFromOptimizer(report)
	hypothesis := r.hypothesisText(task.TaskID) // 需在读锁外计算，避免与写锁嵌套死锁

	// 采集可回放工件（report 产出后、任务置 COMPLETED 前；best-effort，失败不阻断主链路）。
	r.captureReplayArtifact(task, req, a, goal, wl, rounds, report, initSnapshot)

	// Publish measurements before exposing completion. A task started in
	// response to COMPLETED can immediately retrieve this run's usable priors.
	r.persistKnowledgeAndArtifacts(task.TaskID, req.ProgramID, report)

	r.mu.Lock()
	t := r.tasks[task.TaskID]
	t.Report = dto
	t.Baseline = report.Baseline
	t.Candidates = dto.Candidates
	t.Hypothesis = hypothesis
	t.FinishedAt = time.Now().Format(time.RFC3339)
	t.Status = "COMPLETED"
	r.mu.Unlock()

	// 结果摘要与终态落库（可选，失败不影响内存态结果）。
	if r.persister != nil {
		_ = r.persister.SaveTaskResult(task.TaskID, report.Baseline, report.Improvement, hypothesis)
		_ = r.persister.FinishTask(task.TaskID, "COMPLETED")
	}

	r.emit(task.TaskID, AgentEvent{Role: "evaluator", Type: "status", Stage: "COMPLETED",
		Message: fmt.Sprintf("优化完成：%d 个候选，%d 个 Pareto 最优", len(dto.Candidates), len(dto.ParetoFront))})
	r.clearProgress(task.TaskID)
}

// 任务级 serve 资源回收的两个动作。
//
// 做成包级变量而不是直接调用，只有**测试注入**这一个理由（与 adapter 侧的
// loadWindowExecutor 同一风格）：回收顺序是「先容器、后网络」，而顺序错了的表现是
// 「网络删不掉 + 一条 warn」，在真实环境里几乎不可观测。把动作做成可替换的，
// 才能用一个纯单测把顺序钉死。
var (
	// reapTaskServeContainers 是容器回收（生产实现：agent.ReapServeContainers，只 log 不返回错误）。
	reapTaskServeContainers = agent.ReapServeContainers
	// removeTaskEvalNetwork 是任务专属压测网络回收（生产实现：adapter.EvalNetwork.Remove）。
	removeTaskEvalNetwork = func(ctx context.Context, name string) error {
		return (&adapter.EvalNetwork{Name: name}).Remove(ctx)
	}
)

// releaseTaskServeResources 是任务结束时 serve 相关资源的唯一回收入口。
//
// # 顺序是硬编码的，不靠 defer 的注册顺序
//
// 正确顺序是「先回收容器、再删网络」：网络里有容器的活跃端点时 `docker network rm`
// 必然失败（error while removing network: has active endpoints），网络就留下来了，
// 只能等 TTL 兜底。用两个 defer 的相对注册顺序来表达这个约束是脆弱的——任何人日后
// 在两者之间插入一行 defer 就会悄悄换掉执行顺序（LIFO），而症状只是日志里一条 warn。
// 写在一个函数里，顺序就是看得见的代码，也能被单测直接断言。
//
// # 只在 serve 模式删网络
//
// once 模式不会建网络，多删一次虽然只会得到「no such network」（Remove 视为成功），
// 但会给每个 once 任务平白加一次 docker CLI 往返，没有必要。
func (r *Runner) releaseTaskServeResources(actx *adapter.Context, taskID string, serveMode bool) {
	// 容器先走：这一步同时覆盖「正常已 Stop」与「异常残留」两种情况。
	reapTaskServeContainers(actx, taskID)
	if !serveMode {
		return
	}
	netName := adapter.EvalNetworkName(taskID)
	if netName == "" {
		return
	}
	rctx, cancel := context.WithTimeout(context.Background(), evalNetworkRemoveTimeout)
	defer cancel()
	if err := removeTaskEvalNetwork(rctx, netName); err != nil {
		// 只告警不阻塞：任务结果已经产出，残留网络由 adapter.ReapEvalNetworks 按 TTL 兜底。
		log.Printf("警告：任务 %s 的压测网络 %s 回收未成功（不影响任务结果）: %v", taskID, netName, err)
		r.emit(taskID, AgentEvent{Role: "system", Type: "warn", Stage: "",
			Message: fmt.Sprintf("任务专属压测网络 %s 回收未成功（不影响任务结果，孤儿网络回收会按 TTL 兜底）：%v", netName, err)})
	}
}

// benchRunnerFunc 把闭包适配为 optimizer.BenchRunner 接口。
type benchRunnerFunc func(actx *adapter.Context, spec benchmark.RunSpec) (*benchmark.BenchmarkResult, error)

func (f benchRunnerFunc) Run(actx *adapter.Context, spec benchmark.RunSpec) (*benchmark.BenchmarkResult, error) {
	return f(actx, spec)
}

// distributedBenchRunner 返回注入 optimizer.Engine 的候选评价执行 seam。
//
// 回退判断点（设计 §回退路径）：无 dispatcher / 无在线远端 worker → 进程内
// be.RunBenchmark；分发 error → emit 后回退进程内（保证 6 程序回归不变）。
func (r *Runner) distributedBenchRunner(taskID string, a adapter.Adapter, be *benchmark.Engine, wl benchmark.Workload) optimizer.BenchRunner {
	return benchRunnerFunc(func(actx *adapter.Context, spec benchmark.RunSpec) (*benchmark.BenchmarkResult, error) {
		if r.dispatcher == nil {
			return be.RunBenchmark(a, actx, wl, spec)
		}
		js, jerr := remoteJobSpec(r.reg, actx, spec, wl, be.Rounds(), a)
		if jerr != nil {
			// 组装不出合法的 JobSpec 意味着远端必然失败（例如适配器没有 AdapterID、
			// 轮数非法）。与「分发失败」同一处置：回退进程内执行，
			// 保证任务不因分发链路的装配缺陷而失败（6 程序回归不变）。
			r.emit(taskID, AgentEvent{Role: "experiment", Type: "status", Stage: "EXPERIMENTING",
				Message: "分布式任务组装失败，回退进程内: " + jerr.Error()})
			return be.RunBenchmark(a, actx, wl, spec)
		}
		// 只有存在「能力 + 资源都匹配」的在线远端 worker 才走分布式（P1-1）。
		if !r.dispatcher.CanDispatch(js.Requirements) {
			return be.RunBenchmark(a, actx, wl, spec)
		}
		res, err := r.dispatcher.DispatchAndWait(context.Background(), js)
		if err != nil {
			var denied *adapter.AdmissionRejection
			if errors.As(err, &denied) {
				return nil, denied
			}

			r.emit(taskID, AgentEvent{Role: "experiment", Type: "status", Stage: "EXPERIMENTING",
				Message: "分布式执行失败，回退进程内: " + err.Error()})
			return be.RunBenchmark(a, actx, wl, spec)
		}
		return res, nil
	})
}

// remoteJobSpec 组装远程分发的 JobSpec（③ Runner 场景）。
//
// RegistryJobSpecSource.BuildJobSpecForRun 装配基础任务并解析适配器身份；
// 本入口把 G2 冻结的候选执行输入与准入证据一起交给该任务。
//
// 保留这一层而不是在调用点直接构造 source，是为了把两件 Runner 特有的事固定在
// 一处：资源需求用 defaultRunRequirements()，AdapterID 的兜底来自本 Runner 的注册表。
//
// 注意 AdapterID 的取值顺序：真实适配器 Describe() 优先（调用方手里的实例比
// 注册表声明更权威），取不到才回落到 RunSpec / 注册表声明。
func remoteJobSpec(reg *Registry, actx *adapter.Context, spec benchmark.RunSpec, wl benchmark.Workload, rounds int, a adapter.Adapter) (worker.JobSpec, error) {
	jobCtx, candidate := worker.SplitJobCandidate(actx)
	src := &RegistryJobSpecSource{Registry: reg}
	job, err := src.BuildJobSpecForRun(jobCtx, spec, wl, rounds, defaultRunRequirements(), a)
	if err != nil {
		return job, err
	}
	if candidate != nil {
		job.BindCandidateExecution(candidate, worker.JobAdmission{
			FrozenContract: candidate.Request.Contract,
			AdmissionFacts: candidate.Request.Facts,
			PayloadBinding: candidate.Request.Binding,
		})
	}
	return job, nil
}

// persistKnowledgeAndArtifacts 在任务完成后沉淀知识并落盘候选 metrics 产物（可选，不阻断主流程）。
func (r *Runner) persistKnowledgeAndArtifacts(taskID, programID string, report *optimizer.Report) {
	if report == nil {
		return
	}
	var outcomeErr error
	if r.persister != nil {
		outcomeErr = r.persister.SaveOutcome(taskID, report)
		if outcomeErr != nil {
			r.emit(taskID, AgentEvent{Role: "planner", Type: "status", Message: "产物落库失败: " + outcomeErr.Error()})
		}
	}
	for _, ec := range report.Candidates {
		if ec == nil || ec.Candidate == nil || ec.Evaluation == nil {
			continue
		}
		experimentID := report.ExperimentID
		if r.persister != nil && outcomeErr == nil {
			experimentID = candidateExperimentID(ec.Candidate.ID)
		}
		archiveID := experimentID
		if archiveID == "" {
			archiveID = taskID // historical grouping only
		}
		var artifactIDs []string
		if r.artifacts != nil {
			b, err := json.Marshal(ec.Evaluation.Metrics)
			if err == nil {
				var art *artifact.Artifact
				art, err = r.artifacts.Save(archiveID, ec.Candidate.ID, artifact.ArtifactMetrics, b)
				if err == nil && experimentID != "" {
					artifactIDs = []string{art.ID}
				}
			}
			if err != nil {
				log.Printf("候选 %s 指标制品写入失败: %v", ec.Candidate.ID, err)
			}
		}
		if r.knowledge != nil && outcomeErr == nil {
			r.knowledge.persistCandidate(taskID, experimentID, r.reg.Language(programID), report, ec, artifactIDs)
		}
	}
}

// replayConfigSnapshot 是任务启动时（engine 执行前）的初始配置快照，用于组装可回放工件。
type replayConfigSnapshot struct {
	config  map[string]interface{}
	env     map[string]string
	build   *adapter.BuildSpec
	version string
	workDir string
	source  *replay.SourceSnapshot
}

// activeSearchAlgorithm 返回 ACTIVE search_algorithm 策略指定的算法（无则空）。
//
// 与 agent.searchAlgorithm 读的是同一张注册表、同一个 key；区别只是本方法的调用方是
// 「无模型 → 规则化 Engine」这条路径。优先级解析不在两处重复实现：
// 两边都把 (用户选择, 本方法返回值) 交给 optimizer.ResolveSearchStrategy。
func (r *Runner) activeSearchAlgorithm() string {
	if r.strategies == nil {
		return ""
	}
	if s := r.strategies.GetActive(string(meta.StrategySearchAlgorithm)); s != nil {
		if alg, ok := s.Config["algorithm"].(string); ok {
			return alg
		}
	}
	return ""
}

// activeStrategies 返回当前策略注册表中各策略类型的 ACTIVE 版本（审计用）。
func (r *Runner) activeStrategies() map[string]int {
	out := map[string]int{}
	if r.strategies == nil {
		return out
	}
	for _, typ := range []meta.StrategyType{
		meta.StrategyPrompt, meta.StrategySearchAlgorithm, meta.StrategyBudgetAllocation,
		meta.StrategyCandidateRanking, meta.StrategyKnowledgeRetrieval,
	} {
		if s := r.strategies.GetActive(string(typ)); s != nil {
			out[string(typ)] = s.Version
		}
	}
	return out
}

// captureReplayArtifact 在任务完成后采集可回放工件（Recorder 为 nil 时 no-op；失败 best-effort）。
func (r *Runner) captureReplayArtifact(
	task *Task, req CreateTaskRequest, a adapter.Adapter, goal *optimizer.Goal,
	wl benchmark.Workload, rounds int, report *optimizer.Report, snap *replayConfigSnapshot,
) {
	if r.recorder == nil {
		return
	}

	adapterVersion := ""
	if a != nil {
		if m := a.Describe(); m != nil {
			adapterVersion = m.Version
		}
	}

	spec := replay.CaptureSpec{
		TaskID:           task.TaskID,
		ProgramID:        req.ProgramID,
		AdapterID:        req.ProgramID + "-adapter",
		AdapterVersion:   adapterVersion,
		SourceType:       r.reg.SourceType(req.ProgramID),
		Rounds:           rounds,
		SourceSnapshot:   nil,
		BuildSpec:        nil,
		Workload:         wl,
		Goal:             goal,
		Baseline:         nil,
		ActiveStrategies: r.activeStrategies(),
	}
	if snap != nil {
		spec.SourceSnapshot = snap.source
		spec.BuildSpec = snap.build
		spec.ConfigSnapshot = replay.ConfigSnapshot{
			ProgramVersion: snap.version,
			WorkDir:        snap.workDir,
			Environment:    snap.env,
			Configuration:  snap.config,
		}
	}
	if report != nil {
		spec.Baseline = replay.CloneFloatMap(report.Baseline)
	}
	// 生效门槛必须随工件落盘（否则 Adapter 版本一变，同一工件的重放结论就会变，
	// 而工件内容一个字都没改 —— 回放就不再「可复现」）。
	spec.PracticalEffects = practicalEffectsForArtifact(report, goal, a)
	if req.frozenContract.Verification != nil {
		spec.Verification = &req.frozenContract
	}

	if _, err := r.recorder.Capture(spec); err != nil {
		r.emit(task.TaskID, AgentEvent{
			Role: "planner", Type: "status", Stage: "COMPLETED",
			Message: "回放工件采集失败: " + err.Error(),
		})
	}
}

// practicalEffectsForArtifact 取本次任务**实际生效**的指标门槛表（写进回放工件用）。
//
// 两个来源，优先级固定：
//  1. report.PracticalEffects —— 判定时真正用的那份（引擎从评价用的 goal 解算），
//     用它最忠实：报告怎么判的，工件就记什么，两者不会分叉；
//  2. 报告缺失（如采集发生在未产出报告的路径）时，按「当前 Adapter 声明 + 平台缺省」
//     重算 —— 采集点与判定点跑在同一个进程、同一个 Adapter 实例上，重算结果与判定时一致。
//
// 两者都拿不到时返回 nil：工件不带该字段（老工件形态），回放侧会 emit 回落说明，
// 不在这里编一个假值。
func practicalEffectsForArtifact(
	report *optimizer.Report, goal *optimizer.Goal, a adapter.Adapter,
) map[string]float64 {
	if report != nil && len(report.PracticalEffects) > 0 {
		return replay.CloneFloatMap(report.PracticalEffects)
	}
	if goal == nil {
		return nil
	}
	var declared map[string]float64
	if a != nil {
		declared = a.Describe().PracticalEffects()
	}
	return goal.WithPracticalEffects(declared).EffectivePracticalEffects()
}

// hypothesisText 从任务事件中提取 AI 生成的假设（finding/hypothesis 事件），拼接为展示文本。
func (r *Runner) hypothesisText(taskID string) string {
	r.mu.RLock()
	t := r.tasks[taskID]
	var lines []string
	if t != nil {
		for _, e := range t.Events {
			if e.Type == "hypothesis" || e.Type == "finding" {
				lines = append(lines, e.Message)
			}
		}
	}
	r.mu.RUnlock()

	if len(lines) == 0 {
		return "未产生 AI 假设（规则化搜索，未启用 LLM）。"
	}
	return strings.Join(lines, "\n")
}

// finish 将任务置为终态并记录错误。
func (r *Runner) finish(taskID, status, errMsg string) {
	r.mu.Lock()
	t := r.tasks[taskID]
	if t != nil {
		t.Status = status
		t.Error = errMsg
		t.FinishedAt = time.Now().Format(time.RFC3339)
	}
	r.mu.Unlock()

	if r.persister != nil {
		_ = r.persister.FinishTask(taskID, status)
	} else if r.taskStore != nil {
		// 无 Persister（仅注入 taskStore 的场景）也要保证终态落库。
		if err := r.taskStore.SetTaskStatus(taskID, status); err != nil {
			log.Printf("警告：任务 %s 终态 %s 落库失败（不影响优化主流程）: %v", taskID, status, err)
		}
	}
	r.clearProgress(taskID)
	r.emit(taskID, AgentEvent{Role: "planner", Type: "status", Stage: status, Message: errMsg})
}

// Recover 在进程启动时处理「上次进程退出时仍在运行」的任务。
//
// 背景：执行器（optimizer.Engine / agent.Runner）跑在进程内，进程退出后 goroutine 立即消失，
// 但 DB 里的任务状态会永久停留在中间态（前端看到「永远在跑」）。因此启动时必须把
// 全部非终态任务标记为 INTERRUPTED，并记录中断原因 + 追加一条系统事件（回放可见）。
//
// 恢复策略分两级：
//   - 有检查点：标记 INTERRUPTED，并在原因里注明「可从第 N 轮续跑」——用户调用
//     POST /api/v1/tasks/:id/resume（见 ResumeTask）即可接着上一轮继续，不必从头重跑；
//   - 无检查点：保持原有语义，标记 INTERRUPTED 并提示手动重跑（见 Rerun）。
//
// 两者都不自动拉起执行：重启瞬间同时续跑一批长任务会把机器打满，交给用户/上游调度决定。
//
// 单任务失败不影响其他任务：逐个尽力标记，返回首个错误供调用方告警（不阻断启动）。
func (r *Runner) Recover(ctx context.Context) error {
	if r.taskStore == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	list, err := r.taskStore.ListRunningTasks()
	if err != nil {
		return fmt.Errorf("读取未完成任务失败: %w", err)
	}
	if len(list) == 0 {
		return nil
	}

	var firstErr error
	for _, row := range list {
		if row == nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.taskStore.MarkTaskInterrupted(row.ID, r.interruptedReasonFor(ctx, row.ID)); err != nil {
			log.Printf("警告：任务 %s 标记 INTERRUPTED 失败（继续处理其余任务）: %v", row.ID, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		log.Printf("任务 %s（状态 %s）已标记为 INTERRUPTED：服务重启中断", row.ID, row.Status)
	}
	return firstErr
}

// Rerun 用已存在任务的目标（程序 + 优化目标）重新发起一次同参数的新任务。
//
// 供「服务重启中断」或「任务失败」后人工一键重跑：不修改原任务行，而是创建新任务，
// 保证原任务的事件流与结论不被覆盖（审计可追溯）。
//
// 「同参数」包含搜索策略、优化迭代轮数与产出量上下限：三者已随任务落库
// （model.OptimizationTask 的 search_strategy / rounds / *_min / *_max），重跑时原样复用。
// 此前它们不落库，重跑会静默换回默认 grid + 3 轮 —— 用户以为在复现同一个实验，
// 实际跑的是另一个配置。
func (r *Runner) Rerun(id string) (*Task, error) {
	old, ok := r.Get(id)
	if !ok {
		return nil, fmt.Errorf("未知任务: %s", id)
	}
	programID, err := old.executionProgram()
	if err != nil {
		return nil, err
	}
	if programID == "" {
		return nil, fmt.Errorf("任务 %s 缺少程序信息，无法重跑", id)
	}
	if !r.reg.Exists(programID) {
		return nil, fmt.Errorf("任务 %s 的程序 %s 已不可用，无法重跑", id, programID)
	}
	req := CreateTaskRequest{
		ProgramID:      programID,
		Goal:           old.Goal,
		SearchStrategy: old.SearchStrategy,
		Rounds:         old.Rounds,
	}
	// 历史任务（或未经 Create 构造的 DTO）可能没有这份配置 —— 零值 = 用默认值，
	// 与「用户没配」语义一致，不需要在这里编一个值出来。
	if old.GenerationLimits != nil {
		req.GenerationLimits = *old.GenerationLimits
	}
	return r.Create(req)
}

// interruptedReasonFor 生成任务的中断原因：有检查点时注明可从第 N 轮续跑。
//
// 检查点读取失败不影响恢复流程（降级为「需要手动重跑」的原有文案）。
func (r *Runner) interruptedReasonFor(ctx context.Context, taskID string) string {
	if r.ckptStore == nil {
		return interruptedReason
	}
	ckpt, err := r.ckptStore.LoadLatest(ctx, taskID)
	if err != nil || ckpt == nil {
		return interruptedReason
	}
	return fmt.Sprintf("%s；已保存第 %d 轮检查点（%d 个候选结果），可从第 %d 轮续跑（POST /api/v1/tasks/%s/resume）",
		interruptedReason, ckpt.Round, len(ckpt.Evals), ckpt.Round+1, taskID)
}

// ResumeTask 从最新检查点续跑一个被中断（或失败）的优化任务。
//
// 与 Rerun 的区别（两者互补，不可互相替代）：
//   - Rerun   ：新建一个同参数任务从头跑，原任务行与事件流保持冻结（审计可追溯）；
//   - ResumeTask：原地续跑，复用同一任务行与事件流，从检查点记录的第 N 轮之后继续，
//     已完成的候选结果与已测配置直接恢复，不再重跑实验（长任务省下的是天级时间）。
//
// 前置校验（任一不满足直接返回错误，不改动任务状态）：
//   - 任务存在，且状态 ∈ {INTERRUPTED, FAILED}；
//   - 程序仍可用、目标仍合法；
//   - 本进程启用了检查点存储，且任务有检查点；
//   - 检查点记录的 GoalHash 与任务目标一致（目标变了不能复用旧结果）。
//
// 校验通过后把任务重置为可运行态（CREATED）并异步执行，立即返回任务（含续跑信息）。
func (r *Runner) ResumeTask(ctx context.Context, taskID string) (*Task, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("%w：任务 ID 不能为空", ErrUnknownTask)
	}

	task, ok := r.Get(taskID)
	if !ok || task == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownTask, taskID)
	}
	if !resumeStatuses[task.Status] {
		return nil, fmt.Errorf("%w：当前状态 %s（仅 INTERRUPTED / FAILED 可续跑）", ErrResumeNotAllowed, task.Status)
	}
	programID, err := task.executionProgram()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(programID) == "" {
		return nil, fmt.Errorf("任务 %s 缺少程序信息，无法续跑", taskID)
	}
	if !r.reg.Exists(programID) {
		return nil, fmt.Errorf("任务 %s 的程序 %s 已不可用，无法续跑", taskID, programID)
	}
	if !r.LLMEnabled() {
		// 检查点只由 LLM 多 Agent 自回归路径写（规则化 Engine 无轮次检查点语义）。
		return nil, fmt.Errorf("%w：续跑需要启用 LLM 多 Agent 模式", ErrResumeNotAllowed)
	}
	if r.ckptStore == nil {
		return nil, ErrCheckpointDisabled
	}

	ckpt, err := r.ckptStore.LoadLatest(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("读取检查点失败: %w", err)
	}
	if ckpt == nil {
		return nil, ErrNoCheckpoint
	}

	goal := goalToOptimizer(task.Goal)
	if err := goal.Validate(); err != nil {
		return nil, fmt.Errorf("任务 %s 的目标非法，无法续跑: %w", taskID, err)
	}
	if err := agent.ValidateResumeGoal(ckpt, goal); err != nil {
		return nil, err
	}

	// 续跑必须沿用原任务的运行参数：策略决定兜底算法、轮次决定还要迭代几轮、
	// 产出量上下限决定每轮还要模型给几个候选/假设。
	// 只传 Program+Goal 会让续跑悄悄换算法/轮次/产出量，而检查点里存的是旧参数下的结果，
	// 续出来的报告与「同一个实验」不是一回事。
	req := CreateTaskRequest{
		ProgramID:      programID,
		Goal:           task.Goal,
		SearchStrategy: task.SearchStrategy,
		Rounds:         task.Rounds,
	}
	if task.GenerationLimits != nil {
		req.GenerationLimits = *task.GenerationLimits
	}

	if err := req.bindObjects(); err != nil {
		return nil, err
	}
	req.frozenContract = ckpt.ContractSnapshot()
	if err := req.frozenContract.CheckVerification(); err != nil {
		return nil, err
	}
	if task.verificationHash != req.frozenContract.VerificationHash {
		return nil, fmt.Errorf("checkpoint verification hash differs from task %s", taskID)
	}

	// 重置内存态为可运行：Get 可能返回 DB 历史任务（不在 r.tasks 里），需要先落进内存表，
	// 否则 goroutine 里 emit 找不到任务、事件流会整段丢失。
	r.mu.Lock()
	live := r.tasks[taskID]
	if live == nil {
		live = task
		r.tasks[taskID] = live
	}
	live.Status = "CREATED"
	live.Error = ""
	live.FinishedAt = ""
	live.StartedAt = time.Now().Format(time.RFC3339)
	live.ResumedFromRound = ckpt.Round
	live.EvalsRestored = len(ckpt.Evals)
	if _, ok := r.brokers[taskID]; !ok {
		r.brokers[taskID] = newEventBroker()
	}
	r.mu.Unlock()

	r.emit(taskID, AgentEvent{Role: "planner", Type: "status", Stage: "CREATED",
		Message: fmt.Sprintf("从第 %d 轮检查点续跑（恢复 %d 个候选结果，不重跑已完成实验）",
			ckpt.Round, len(ckpt.Evals))})
	// 显式把 CREATED 写回台账：内存态已在上面重置，emit 的同阶段事件不再触发状态跃迁落库。
	// 否则 DB 会短暂停留在 INTERRUPTED，前端轮询可能看到「状态倒退」。
	r.persistStatus(taskID, "CREATED")

	if r.execHook != nil {
		r.execHook(live, req, ckpt)
		return live, nil
	}
	go r.execute(live, req, ckpt)
	return live, nil
}

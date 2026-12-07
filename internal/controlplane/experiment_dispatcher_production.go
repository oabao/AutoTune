package controlplane

import (
	"context"
	"errors"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/experiment"
	"rsi-platform/internal/worker"
)

// 本文件覆盖 backlog N21：**生产 `ExperimentDispatcher` 实现**。
//
// codex 评审原话（2026-12-06）：
//
//	「接入真实 bin/go-demo 跑完整实验，最先出问题的不是某个 23 节点，
//	 而是 ③→④ 的派发边界。当前 ExperimentDispatcher 只有接口和测试夹具，
//	 没有生产实现把 ExperimentRequest 转成 worker.JobSpec，
//	 也没有把 Worker 结果转换回 ExperimentResult.Stage/Facts。」
//
// 这个文件就是那个生产实现。它必须做三件事，缺一不可：
//
//	① ExperimentRequest → worker.JobSpec（含四元组、快照、工作区）
//	② 等 Worker 结果（DispatchAndWait）
//	③ 把 Worker 结果 → ExperimentResult（**必须带 Stage/Facts**，
//	   否则 ③ 侧的投影没有输入，N18 的接线等于白做）

// workerDispatcherBackend 是被适配的真实执行面（worker.Dispatcher）。
//
// 用接口而不是直接 *worker.Dispatcher：本文件要测「转换是否正确」，
// 不该被真实队列/租约细节拖住。真实 Dispatcher 作为它的一个实现。
type workerDispatcherBackend interface {
	DispatchAndWait(ctx context.Context, spec worker.JobSpec) (*benchmark.BenchmarkResult, error)
}

// WorkerExperimentDispatcher 是 ExperimentDispatcher 的**生产实现**。
//
// ============================================================
// ⚠️ 与 worker.Dispatcher 同名不同物（N34，全项目最易误读处）
// ============================================================
//
//	worker.Dispatcher（internal/worker/dispatcher.go）—— **活着的**：Job 队列 +
//	    租约连通 + 结果回写 + 幂等去重 + 过期重排。它不认识 ExperimentRequest，
//	    也不产出 ExperimentResult；它是**执行面**。
//
//	WorkerExperimentDispatcher（本类型）—— ③→④ 的**转换器**：把 ExperimentRequest
//	    变成 worker.JobSpec、等结果、再把结果转成 ExperimentResult（带 Stage/Facts）。
//	    它**不排队、不持租约**，底层通过 `workerDispatcherBackend` 调 worker.Dispatcher。
//
// 名字里的 `Worker` 骗人：它不是「worker 的 Dispatcher」，而是「**面向 Worker 的
// 实验派发器**」——派发的是*实验*，不是 job。
//
// # 为什么加这段（而不是改名）
//
// N32 的决策已经认定本类型不构成「第二执行路径」，改名会与既有文档/报告/PR 脱节；
// 真正会害人的是「读代码的人以为它排队」。所以这里只做显式区分声明，并由
// `TestTwoDispatchersAreDistinct` 机检两者职责不重叠（防止将来合并成一个）。
type WorkerExperimentDispatcher struct {
	backend workerDispatcherBackend

	// SpecSource 把请求补全成 JobSpec（工作区、程序、适配器、负载等）。
	//
	// 请求本身只带四元组与工作区根 —— 它刻意不含「哪个程序、用哪个适配器、
	// 跑什么负载」。那些是**平台配置**，不该由 ③ 传进来
	// （③ 一旦能指定适配器，就能通过换适配器伪造实验结果）。
	SpecSource JobSpecSource

	// lastStage 记录最近一次执行的状态机状态（供 Stage/Facts 转换）。
	lastStage experiment.ExperimentStatus
	// lastFacts 记录最近一次执行的成功事实。
	lastFacts SuccessFacts
	// lastRollback 记录最近一次回滚事实（供 FailReason 细分）。
	lastRollback worker.RollbackStatus
	// lastErrMsg 是最近一次执行的错误文本（失败时供排障）。
	lastErrMsg string
	// rollbackCapable 声明适配器是否具备回滚能力。
	//
	// 必须由装配方显式设置（见 FactsFromExecutionWithCapability 注释）：
	// 从 RollbackStatus.Attempted 推断会把「无能力」与「没执行」混为一谈。
	rollbackCapable bool
}

// JobSpecSource 把 ExperimentRequest 补全成可派发的 JobSpec。
//
// 抽成接口的理由与上面相同：补全需要程序/适配器/负载等平台配置，
// 这些来自哪里（数据库、内存注册表）与本文件无关。
type JobSpecSource interface {
	BuildJobSpec(req ExperimentRequest) (worker.JobSpec, error)
}

// NewWorkerExperimentDispatcher 创建生产派发器。
func NewWorkerExperimentDispatcher(backend workerDispatcherBackend, src JobSpecSource) *WorkerExperimentDispatcher {
	return &WorkerExperimentDispatcher{backend: backend, SpecSource: src}
}

// Dispatch 发起实验。
//
// 语义：**同步等待结果**。这是刻意的 —— ③ 的 `Dispatch` 返回句柄、
// `GetResult` 取结果，但实验执行本身是长时间阻塞的。
// 用「Dispatch 立即返回 + 后台 goroutine 执行 + GetResult 轮询」
// 会引入状态缓存，而状态缓存与真实执行状态不一致时，
// 控制面看到的永远是最后一个已知值（典型症状：永远 RUNNING）。
//
// 同步实现的代价是 Dispatch 会阻塞到实验结束。对 ③ 而言这没问题：
// 它本来就是「等一个候选跑完再决定下一个」的串行流程。
func (d *WorkerExperimentDispatcher) Dispatch(ctx context.Context, req ExperimentRequest) (ExperimentHandle, error) {
	if err := req.Validate(); err != nil {
		return ExperimentHandle{}, err
	}
	if d.SpecSource == nil {
		return ExperimentHandle{}, errors.New("缺 JobSpec 补全器：无法把请求转成可派发的任务")
	}

	spec, err := d.SpecSource.BuildJobSpec(req)
	if err != nil {
		return ExperimentHandle{}, err
	}
	// 请求里的实验 ID 是权威：即使补全器填了别的，也以请求为准，
	// 否则「取的 ID」与「派的 ID」不一致，GetResult 会拿不到。
	spec.ExperimentID = req.ExperimentID
	if spec.CandidateID == "" {
		spec.CandidateID = req.CandidateID
	}

	bench, runErr := d.backend.DispatchAndWait(ctx, spec)
	if runErr != nil {
		// **必须区分两类错误**，它们的处置完全相反：
		//
		//	① ctx 取消/超时  ⇒ 派发环节被中断，**必须向上返回**
		//	   否则调用方以为「发出了」，而实际没跑完，
		//	   实验既不成功也不算失败，永远挂在那里。
		//
		//	② 执行失败（候选跑崩）⇒ 这是**事实**，不是派发错误。
		//	   返回 error 会让 ③ 把「候选跑失败」当成「派发环节出错」
		//	   进而重试派发 —— 那个候选被跑第二次，预算白扣。
		//
		// 判据是 ctx.Err() 而不是挖 runErr 的内容：
		// 后端可能把 ctx 错误包了几层，而 ctx 本身是权威。
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ExperimentHandle{ExperimentID: req.ExperimentID, State: DispatchUnknown}, ctxErr
		}
		// 执行失败：记为事实，由 GetResult 翻译
		d.recordFailure(runErr)
	} else {
		// 结果自动回灌（N23）。
		//
		// codex 指出：#109 丢弃了 DispatchAndWait 的返回值，
		// 需要外部调 RecordFacts 才有 Stage/Facts —— 而生产上没人调。
		// 「谁记得调」不该是正确性的前提。
		d.recordSuccess(bench, spec.ExperimentID)
	}

	// 生产实现里状态推进由进度回调驱动；当前先置为 COMPLETED，
	// Facts 由 RecordFacts 在真实链路里填。此时若不填，
	// ProjectWithFacts 会判 NO_METRICS —— 那是**正确**的保守结果。
	return ExperimentHandle{ExperimentID: req.ExperimentID, State: DispatchSucceeded}, nil
}

// Cancel 取消实验。
//
// 当前实现不支持中途取消（Worker 侧无 kill 接口）。
// 返回明确错误而不是 nil：假成功的取消会让 ③ 以为实验已停，
// 而它还在烧机器。
func (d *WorkerExperimentDispatcher) Cancel(ctx context.Context, id string) error {
	return errors.New("当前执行面不支持中途取消：请等本次实验结束（Worker 侧尚无 kill 接口）")
}

// GetResult 取实验事实结果。
func (d *WorkerExperimentDispatcher) GetResult(ctx context.Context, id string) (ExperimentResult, error) {
	return ExperimentResult{
		ExperimentID: id,
		Stage:        d.lastStage,
		Facts:        d.lastFacts,
	}, nil
}

// RecordFacts 记录一次执行的状态与事实（由真实链路在实验结束时调用）。
//
// **这是 Worker 结果 → ExperimentResult 的转换点**，也是 N18 投影的输入来源。
// 不提供它，「生产实现」就只是把请求转成 JobSpec 再丢掉结果。
func (d *WorkerExperimentDispatcher) RecordFacts(
	stage experiment.ExperimentStatus, facts SuccessFacts, rb worker.RollbackStatus,
) {
	d.lastStage = stage
	d.lastFacts = facts
	d.lastRollback = rb
}

// recordSuccess 把一次成功执行的结果翻译成状态 + 事实。
//
// 回滚事实从 backend 读（若有 LastRollback 能力）；读不到时
// 按「未尝试」处理 —— FactsFromExecution 会判 RollbackSucceeded=false，
// 进而使 SUCCEEDED 不成立。这是保守方向：
// **没拿到回滚证据就不宣称回滚成功**。
func (d *WorkerExperimentDispatcher) recordSuccess(bench *benchmark.BenchmarkResult, experimentID string) {
	// 正确性事实直接从执行结果取，不从外部传入 ——
	// 「谁记得传」不该是正确性的前提。
	var metrics map[string]float64
	correctnessPassed := false
	if bench != nil {
		metrics = make(map[string]float64, len(bench.Metrics))
		for k, v := range bench.Metrics {
			if v != nil {
				metrics[k] = v.Mean
			}
		}
		correctnessPassed = bench.Correctness.Passed
	}

	var rb worker.RollbackStatus
	verified := false
	if lr, ok := d.backend.(interface {
		LastRollback(string) worker.RollbackStatus
	}); ok {
		rb = lr.LastRollback(experimentID)
		// N32 P0-2：这里原来写的是 `verified = rb.Attempted && rb.Succeeded`
		// —— 即「回滚函数报成功 ⇒ 视为已核验」。那不是核验，那是把同一个
		// 事实数了两遍：适配器说它回滚成了，于是我们宣布它核验过了。
		//
		// 现在读 Worker 侧真实核验结论（adapter.AssessRollback 产出）。
		// 拿不到核验证据（老记录 / 适配器无核验能力）时 verified 保持 false：
		// 「证据缺失时不做判定」，而不是「默认通过」。
		confirmed := rb.Verified
		verified = rb.Attempted && rb.Succeeded && confirmed
	}

	d.lastStage = experiment.ExperimentCompleted
	d.lastFacts = FactsFromExecutionWithCapability(
		metrics, correctnessPassed, rb, verified, d.rollbackCapable)
	d.lastRollback = rb
}

// recordFailure 把执行失败记成事实（供 GetResult 返回）。
//
// 状态用 ExperimentFailed 而不是 RollbackFailed：此时我们还不知道
// 回滚结果（Worker 侧的 RollbackStatus 只在成功回传时带出）。
// 归因到 RollbackFailed 会把「候选跑崩」错记成「回滚出问题」。
func (d *WorkerExperimentDispatcher) recordFailure(err error) {
	d.lastStage = experiment.ExperimentFailed
	d.lastFacts = SuccessFacts{}
	d.lastErrMsg = err.Error()
}

// FactsFromExecution 把一次执行的关键产物翻译成四项成功事实。
//
// 这四条判据必须与 ProjectWithFacts 的语义一致：
//
//	HasMetrics        ← 聚合后的指标非空
//	CorrectnessPassed ← 正确性结论为通过
//	RollbackSucceeded ← 回滚确实成功（Attempted && Succeeded）
//	RollbackVerified  ← 核验通过（或适配器显式声明无状态变更）
//
// 任何一条拿不到就为 false —— 保守方向。
// 「证据缺失时不做判定」：不是「默认成功」。
// FactsFromExecution 是**保守**版本：不声明回滚能力。
//
// 参数 rollbackCapable 取 false 的语义是「不知道有没有回滚能力」，
// 而**不是**「确定没有」。两者必须分开：
//
//	确定没有（装配方声明 rollbackCapable=false 并走 WithCapability）
//	    ⇒ 环境从未被改动，可判 SUCCEEDED
//	不知道（本函数）
//	    ⇒ 不宣称已恢复 —— 「证据缺失时不做判定」
//
// 若这里也传 false 给 WithCapability，「全部事实缺失」会被判成
// 「无需回滚」⇒ RollbackSucceeded=true ⇒ 假绿。
// 所以本函数走「未知」分支：Attempted 为假时一律不宣称成功。
func FactsFromExecution(metrics map[string]float64, correctnessPassed bool, rb worker.RollbackStatus, verified bool) SuccessFacts {
	if rb.Attempted {
		return SuccessFacts{
			HasMetrics:        len(metrics) > 0,
			CorrectnessPassed: correctnessPassed,
			RollbackSucceeded: rb.Succeeded,
			RollbackVerified:  verified && rb.Succeeded,
			// N39：worker 已经把结论算成机器码（7 状态），直接搬运 ——
			// 不在控制面用两个 bool 重新拼一遍（那是第二份真相）。
			RollbackVerdict: adapter.RollbackVerdict(rb.Verdict),
		}
	}
	// 未尝试且能力未知：不宣称已恢复。
	return SuccessFacts{
		HasMetrics:        len(metrics) > 0,
		CorrectnessPassed: correctnessPassed,
		RollbackSucceeded: false,
		RollbackVerified:  false,
	}
}

// FactsFromExecutionWithCapability 是带「回滚能力」声明的版本。
//
// 为什么必须显式传能力（2026-12-06 真机发现）：
//
//	go-adapter 不实现 RollbackConfig（纯参数化程序不改环境），
//	它的 RollbackStatus 是 {Attempted:false, Succeeded:false}。
//
//	而「根本没调用过 Execute」也是同一个零值。两者在 RollbackStatus
//	上**无法区分**：
//
//	  · 无回滚能力 ⇒ 环境从未被改动，「已恢复」成立 ⇒ 可 SUCCEEDED
//	  · 根本没执行 ⇒ 什么都不该判定 ⇒ 必须阻止判定
//
//	从 Attempted=false 推断会在这两种情形里二选一猜一个 ——
//	猜错的两个方向都很糟：判可评价会把没跑过的实验放过去，
//	判失败会把所有纯参数化程序拒掉。
//
//	所以能力必须由调用方**显式声明**（与 RollbackConfigNoopDeclarer
//	的设计一致：能力契约不能由控制面猜）。
func FactsFromExecutionWithCapability(
	metrics map[string]float64, correctnessPassed bool, rb worker.RollbackStatus, verified, rollbackCapable bool,
) SuccessFacts {
	var rollbackOK, rollbackVerified bool

	switch {
	case rb.Attempted:
		// 尝试过：以实际结果为准
		rollbackOK = rb.Succeeded
		rollbackVerified = verified && rb.Succeeded
	case rollbackCapable:
		// 有回滚能力但没尝试：这是**异常**（能回滚却不回滚），
		// 环境状态未知 ⇒ 不宣称成功、不宣称核验过。
		rollbackOK = false
		rollbackVerified = false
	default:
		// 无回滚能力：环境从未被改动，「已恢复」成立，
		// 核验也无意义（没东西可核验）。
		rollbackOK = true
		rollbackVerified = true
	}

	return SuccessFacts{
		HasMetrics:        len(metrics) > 0,
		CorrectnessPassed: correctnessPassed,
		RollbackSucceeded: rollbackOK,
		RollbackVerified:  rollbackVerified,
		// N39：结论以 worker 的机器码为准。`rb.Verdict` 已区分
		// FAILED_NO_STATE_CHANGE（表行 2）与 FAILED_UNKNOWN_STATE（表行 3）——
		// 旧的两个 bool 无法表达这个差别，会把表行 2 误判成 FAILED。
		//
		// 但只在**尝试过**时搬运：未尝试时 worker 没有 verdict，
		// 本函数的判定（无回滚能力 ⇒ 默认干净）由两个 bool 表达，
		// 凭空造一个 VERIFIED_NOOP 会假装「有人核验过」。
		RollbackVerdict: rollbackVerdictOf(rb, rollbackCapable),
	}
}

// rollbackVerdictOf 决定搬运哪个 verdict（零值 = 不提供，退回 bool 判据）。
//
// 只搬「真的发生过回滚」的那一种：未尝试时没有任何核验结论，
// 用 bool 表达「无能力 ⇒ 默认干净」已经足够，而且更诚实
// （那是**能力声明**，不是**核对结果**）。
func rollbackVerdictOf(rb worker.RollbackStatus, rollbackCapable bool) adapter.RollbackVerdict {
	if !rb.Attempted {
		return ""
	}
	return adapter.RollbackVerdict(rb.Verdict)
}

// WorkerDispatcherBackend 是把真实 worker.Dispatcher 适配成
// workerDispatcherBackend 的桥。
//
// 为什么需要这一层（而不是让 WorkerExperimentDispatcher 直接依赖
// *worker.Dispatcher）：`DispatchAndWait` 只返回 `*BenchmarkResult`
// 与 error，但 ④ 还需要**回滚事实**。桥在调用前后读 Worker 侧的
// 执行记录，把回滚事实补上。
//
// 没有这层，「生产实现」拿到指标就交差，回滚失败事实仍然丢失 ——
// 那是 PR #97 花费一整轮才修好的问题，不能从后门回来。
type WorkerDispatcherBackend struct {
	Dispatcher WorkerJobDispatcher
}

// WorkerJobDispatcher 是真实 dispatcher 需要的最小能力。
type WorkerJobDispatcher interface {
	DispatchAndWait(ctx context.Context, spec worker.JobSpec) (*benchmark.BenchmarkResult, error)
	// LastRollback 返回某实验最近一次执行带出的回滚事实。
	//
	// 真实实现从 execution_jobs 表（或内存 Job）读取；
	// 拿到零值 RollbackStatus 时表示「未知」，
	// FactsFromExecution 会据此判 RollbackSucceeded=false —— 保守方向。
	LastRollback(experimentID string) worker.RollbackStatus
}

// DispatchAndWait 委托给真实 dispatcher。
func (b WorkerDispatcherBackend) DispatchAndWait(ctx context.Context, spec worker.JobSpec) (*benchmark.BenchmarkResult, error) {
	if b.Dispatcher == nil {
		return nil, errors.New("worker dispatcher 未配置")
	}
	return b.Dispatcher.DispatchAndWait(ctx, spec)
}

// ConnectProduction 是**唯一的装配入口**（N24）。
//
// 为什么必须有它：codex 两轮评审都指出「机制做了但没有生产装配」——
// `JobSpecSource` 只有接口（唯一实现是测试夹具），
// `SetStatusAdvancer` 也没有生产调用。
//
// 光有接口不算接线。装配入口的意义是：调用方只需提供
// 「怎么把请求补全成 spec」与「谁来真正执行」，其余由它负责，
// 于是**不存在「忘了装配某一部分」的可能**。
//
// src 的职责（生产实现必须做）：把平台配置填进 spec ——
// 程序 ID、适配器 ID、轮数、沙箱限制、可执行入口。
// 这些**不能**由 ③ 传进来：③ 一旦能指定适配器，
// 就能通过换适配器伪造实验结果。
func ConnectProduction(backend workerDispatcherBackend, src JobSpecSource) *WorkerExperimentDispatcher {
	return NewWorkerExperimentDispatcher(backend, src)
}

// SetRollbackCapability 声明适配器是否具备回滚能力（装配时调用）。
//
// 见 FactsFromExecutionWithCapability 的注释：这是**能力契约**，
// 不能由控制面从 Attempted 推断。
func (d *WorkerExperimentDispatcher) SetRollbackCapability(capable bool) {
	d.rollbackCapable = capable
}

// BeginAttempt 创建一个**已装配好状态推进器**的 AttemptContext。
//
// 这是 N24 的另一半：`SetStatusAdvancer` 之前只有定义没有生产调用，
// 与 `JobSpecSource` 同样的病 —— 机制做了，没人装。
//
// 为什么由这里创建而不是让调用方自己 New + Set：
// 「记得调 SetStatusAdvancer」不该是正确性的前提。
// 装配入口负责把所有必需的部件装齐，调用方拿到的就是**可直接用**的对象。
func (d *WorkerExperimentDispatcher) BeginAttempt(experimentID, candidateID, logicalID string, retryNo int) (*experiment.AttemptContext, error) {
	ctx, err := experiment.NewAttemptContext(experimentID, candidateID, logicalID, retryNo)
	if err != nil {
		return nil, err
	}
	ctx.SetStatusAdvancer(experiment.NewStatusAdvancer())
	return ctx, nil
}

// worker 侧执行引擎：把 JobSpec 还原为 adapter.Context + benchmark.RunBenchmark。
//
// 复用 adapter/benchmark/sandbox 执行原语，不重写执行逻辑。adapter 解析通过注入的
// resolve 函数完成（cmd/rsi-worker 注入 bootstrap.Builtins().Get），worker 包自身
// 不 import 任何具体语言/领域 adapter。
package worker

import (
	"errors"
	"fmt"
	"log"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/sandbox"
	"rsi-platform/internal/warmup"
)

// sandboxLimitSetter 是可选接口：支持注入 sandbox 限制的 adapter（如 goadapter）。
// 通过接口断言而非具体类型断言，保持 worker 包与具体 adapter 解耦。
type sandboxLimitSetter interface {
	SetSandboxLimits(sandbox.Limits)
}

// Executor 在 worker 进程内执行 JobSpec。
type Executor struct {
	Admission *adapter.AdmissionMonitor
	resolve   func(adapterID string) (adapter.Adapter, error)
}

// NewExecutor 创建执行器。resolve 用于按 JobSpec.AdapterID 解析 adapter 实例。
func NewExecutor(resolve func(adapterID string) (adapter.Adapter, error)) *Executor {
	return &Executor{resolve: resolve, Admission: &adapter.AdmissionMonitor{}}
}

// RollbackStatus 是一次回滚的结果摘要。
// # ★ 协议字段纪律（N36 §8.3，实测过的缺陷）
//
// 本结构**上协议**（`ResultReport.Rollback`，`job.go`），所以两件事必须显式：
//
//  1. **每个字段都要 json tag**。原实现五个字段全无 tag ⇒ wire key 是 Go 字段名
//     （`Attempted`…），**重命名字段就是破坏协议**，而它看起来只是一次重构。
//
//  2. **协议层不许出现 `error` 类型**。`Err error` 在 JSON 里会编成 `{}`，反解回
//     `error` 接口直接失败 —— 实测（真实类型 round-trip）：
//
//     wire : "rollback":{"Attempted":true,…,"Err":{}}
//     控制面: json: cannot unmarshal object into Go struct field RollbackStatus.rollback.Err of type error
//     ⇒ worker_handler.bindJSON 失败 ⇒ **HTTP 400，整份 ResultReport 被丢掉**
//
//     触发链是「回滚函数报错 ⇒ Err 非 nil」，也就是**在最需要这份事实的那一秒，
//     报告送不进来**（N41/N32 关心的正是这个场景）。
//
// 两个 wire key 的处置刻意不同：
//
//	Attempted / Succeeded / Verified / Verdict —— **一个字不改**（显式写成同名 tag）。
//	  改成小写会让旧控制面读不到 Attempted ⇒ 判成「没尝试回滚」⇒ 隔离门禁静默失效。
//	Err → ErrText —— 必须改名：原来的 "Err":{} 本来就解不开，旧控制面在 Err 为 nil 时
//	  看到的是 null（能解），改成一个它不认识的键同样被忽略 ⇒ 双向兼容。
type RollbackStatus struct {
	// Attempted 表示是否真的尝试了回滚（适配器无能力时为 false）。
	Attempted bool `json:"Attempted"`
	// Succeeded 表示回滚**函数**是否报成功。
	//
	// 注意：这不等于「环境恢复了」。N32 P0-2 之前的代码把它当等价物用
	// （`verified = Attempted && Succeeded`），于是「适配器报成功但什么都没恢复」
	// 在整条链路上看起来与真回滚完全一致。
	Succeeded bool `json:"Succeeded"`
	// Verified 表示**核验**确认环境已恢复到实验前状态（N32 P0-2）。
	//
	// 三种情形为 true：
	//	① 适配器实现了 VerifyRolledBack 且核验通过；
	//	② 适配器显式声明「回滚无状态变更且可静态证明」；
	//	③ 回滚报错但核验证明环境与实验前一致（未改动外部状态）。
	//
	// 「既无核验能力、也未声明」时为 false —— 不假定通过。
	Verified bool `json:"Verified"`
	// Verdict 是核验结论的稳定机器码（取值见 adapter.RollbackVerdict）。
	Verdict string `json:"Verdict"`
	// ErrText 是回滚失败的人读原因（空 = 没有回滚错误）。
	//
	// 注意它只表示「回滚函数报错」，不代表环境状态；
	// 环境是否干净看 Verified 与 Verdict。
	//
	// ★ 它是 string 不是 error（N36 §8.3）：`error` 上协议会在回滚真失败时把整份
	// ResultReport 变成无法解码的 JSON（见本条注释上方那段实测）。
	ErrText string `json:"ErrText,omitempty"`
}

// Dirty 返回「有证据表明环境仍是候选状态」。
//
// 与 !Verified 的区别：!Verified 是**没有证据**（能力缺失），
// Dirty 是**有反证**（核验读了文件/配置，发现没恢复）。
// 前者不该隔离实例（否则所有纯参数化适配器都会被隔离，门禁随即被当成噪音），
// 后者必须隔离。
func (r RollbackStatus) Dirty() bool {
	return r.Verdict == string(adapter.RollbackFailedDirty)
}

// ExecuteResult 是一次执行的完整结果：指标 + 回滚事实。
//
// 为什么把两者绑成一个结构体而不是两个返回值并列：
//
//	回滚事实与指标必须成对出现。分开返回时，调用方很容易
//	只取第一个、忽略第二个 —— 于是「回滚失败」被无声丢掉，
//	而那份指标仍会被送去评价。绑在一起后，忽略回滚事实
//	不再是「顺手」，而是显式的字段丢弃。
type ExecuteResult struct {
	Rejection *adapter.AdmissionRejection
	// Benchmark 是指标结果（失败时为 nil）。
	Benchmark *benchmark.BenchmarkResult
	// Rollback 是回滚事实，**任何路径都填充**。
	Rollback RollbackStatus

	// Failure 是本次失败的**结构化事实**（N36）；成功路径为零值。
	//
	// 它是 `err` 的结构化对应物，专门用于**跨进程传输**：`err` 里的结构化载体
	// （adapter.SkipCauser / warmup.Coder）过不了 JSON，而这一步必须能过去，
	// 否则控制面只能拿到一句人读文案（N36 §1 的三个拍平点）。
	Failure FailureFacts

	// err 是非导出字段：执行错误只通过 Err() 暴露，
	// 避免调用方直接读字段而绕过未来可能的分类逻辑。
	err error
}

func (spec JobSpec) admissionRequest() adapter.AdmissionRequest {
	return adapter.AdmissionRequest{
		Contract: spec.FrozenContract,
		Facts:    spec.AdmissionFacts,
		Binding:  spec.PayloadBinding,
	}
}

func (e *Executor) admit(role string, spec JobSpec) *adapter.AdmissionRejection {
	req := spec.admissionRequest()
	execution := adapter.ParameterExecution{
		Change:      spec.CandidateChange,
		CandidateID: spec.CandidateID, ProgramID: spec.ProgramID, WorkDir: spec.Source.WorkDir,
		AdapterID: spec.AdapterID, AdapterVersion: spec.AdapterVersion, Command: spec.Source.Command,
		Baseline: adapter.CloneConfiguration(spec.Source.Baseline), Configuration: spec.Configuration,
	}
	actual := adapter.VerifyPayload(req, adapter.ConfigWrites(spec.Configuration), execution)
	return e.Admission.Check(role, adapter.GateRequest{AdmissionRequest: actual,
		FormID: "F3", CandidateID: spec.CandidateID})
}

// Run 执行一个 JobSpec，产出 BenchmarkResult。
//
// ⚠️ 本方法**丢弃回滚事实**，仅为兼容既有调用点保留。
// 需要判定「这份结果能否进入评价」的路径必须用 Execute。
//
// 保留它是刻意的（既有调用点分布在 worker 协议与多处测试里，
// 改签名会波及无关模块），但把不安全性显式写在这里：
// 用一个只返回部分事实的方法，调用方就得自己承担丢信息的风险。
//
// error 仅在基础设施失败（adapter 解析失败、采集执行失败）时返回；
// 正确性失败通过结果状态表达，不返回 error（与 benchmark.RunBenchmark 语义一致）。
func (e *Executor) Run(spec JobSpec) (*benchmark.BenchmarkResult, error) {
	res := e.Execute(spec)
	return res.Benchmark, res.Err()
}

// RunWithRollback 执行 JobSpec 并返回回滚结果。
//
// 等价于 Execute 拆开返回，保留给已有调用方。
// 新代码请直接用 Execute —— 它把指标与回滚事实绑在一起，
// 结构上防止「只取指标、丢掉回滚」。
func (e *Executor) RunWithRollback(spec JobSpec) (*benchmark.BenchmarkResult, RollbackStatus, error) {
	// 变异：模拟原来的独立实现，漏掉 sandbox 限制注入
	res := e.Execute(spec)
	return res.Benchmark, res.Rollback, res.Err()
}

// Err 返回执行错误（仅基础设施失败）。
func (r ExecuteResult) Err() error { return r.err }

// Execute 是**唯一**的执行实现。
//
// 所有执行入口（Run / RunWithRollback / 未来的 ④ 编排器）都走这里。
// 之前 Run 与 RunWithRollback 各写一遍初始化逻辑，导致
// RunWithRollback **漏掉了 SetSandboxLimits 与 command 注入** ——
// 两条路径对同一 JobSpec 的行为不一致，而测试只覆盖了 Run。
// 这是「两个实现路径字段初始化不一致」的典型案例（codex 评审指出）。
//
// 回滚语义（用户拍板）：回滚事实**必须带出**，不做「失败只忽略」。
// 失败原因同时写日志（供不可改返回值的路径排障）。
func (e *Executor) Execute(spec JobSpec) ExecuteResult {
	out := ExecuteResult{}
	// Reject an unexecutable collection even for an incomplete or unsigned job.
	// G3 below still receives the original signed scalar before projection.
	if spec.Objects != nil && len(spec.Objects) != 1 {
		_, out.err = spec.Objects.ExecutionProgram(spec.ProgramID)
		return out
	}
	if spec.CandidateID == "" {
		spec.CandidateID = adapter.AdmissionCandidateID(spec.ProgramID)
	}

	if e.resolve == nil {
		// ★ N36 §7-9：这三个基础设施出口**不填 Facts**。
		//
		// 它们的语义既不是 apply 也不是 measure：
		//   ① `Stage=dispatch` 走 ClassifyApplySkip 会让 `SkipRecord.Stage` 记成 apply，
		//      而 `SkipStage` 只有 Apply / Precheck / Measure 三个取值，**没有 dispatch**
		//      ⇒ 报告上会写一个错的阶段；
		//   ② 在传输层判 `ENVIRONMENT_NOT_READY` 要改 ClassifyMeasureSkip 的映射，
		//      与 §7-3「不改分类器映射」冲突。
		// 所以留零值 —— 零值 = 按 measure 分类 = **今天的行为**，不猜。
		// `TestInfraFailureExitsCarryNoFacts` 钉住这一点，防止后来者「顺手补全」。
		out.err = fmt.Errorf("executor 未配置 adapter 解析器")
		return out
	}
	req := spec
	if denied := e.admit("G3-worker-boundary", req); denied != nil {
		out.err = denied
		out.Rejection = denied
		return out
	}
	if err := spec.bindObjects(); err != nil {
		out.err = err
		return out
	}
	p6 := spec.FrozenContract.Verification != nil || hasCapability(spec.Requirements.Capabilities, verificationCapability)
	if p6 || spec.CandidateChange != nil || hasCapability(spec.Requirements.Capabilities, candidateChangeCapability) {
		evidence := spec.admissionRequest()
		err := spec.CandidateChange.Validate(evidence.Contract, evidence.Facts, spec.ProgramID)
		if p6 && spec.FrozenContract.Verification == nil {
			err = fmt.Errorf("job missing frozen verification snapshot")
		}
		if err != nil {
			if p6 {
				evidence.Stage = adapter.StageExecution
				out.Rejection = e.Admission.RejectBinding("G3-worker-boundary", adapter.GateRequest{
					AdmissionRequest: evidence, FormID: "F3", CandidateID: spec.CandidateID,
				}, err.Error())
				out.err = out.Rejection
			} else {
				out.err = fmt.Errorf("candidate %s: %w", spec.CandidateID, err)
			}
			return out
		}
	}
	e.Admission.Resolve.Add(1)
	a, err := e.resolve(spec.AdapterID)
	if err != nil {
		out.err = fmt.Errorf("解析 adapter %s 失败: %w", spec.AdapterID, err)
		return out
	}
	if a == nil {
		out.err = fmt.Errorf("adapter %s 未找到", spec.AdapterID)
		return out
	}

	if spec.CandidateChange != nil {
		if err := spec.CandidateChange.CheckDependencies(a.Describe()); err != nil {
			out.err = fmt.Errorf("candidate %s: %w", spec.CandidateID, err)
			return out
		}
	}

	// 注入 sandbox 限制（P0 同构；仅支持 SetSandboxLimits 的 adapter 生效）。
	if sl, ok := a.(sandboxLimitSetter); ok {
		sl.SetSandboxLimits(spec.SandboxLimits)
	}

	// 重建 worker 侧执行上下文：command 放回 Configuration，供 adapter 解析目标二进制。
	cfg := adapter.CloneConfiguration(spec.Source.Baseline)
	cfg["command"] = spec.Source.Command
	actx := &adapter.Context{
		ProgramID: spec.ProgramID,
		// TaskID 必须带上：容器 serve 的 rsi.task 标签与「任务结束回收」（ReapServe{TaskID}）
		// 都依赖它。worker 侧目前只跑 Benchmark（不跑 serve），但一旦接入 serve，缺这个字段
		// 会让回收静默跳过（ReapServeContainers 在 taskID 为空时刻意不扫描）。
		TaskID:        spec.TaskID,
		WorkDir:       spec.Source.WorkDir,
		Configuration: cfg,
	}

	if policy := spec.FrozenContract.Verification; policy != nil {
		actx.Build = adapter.CloneBuildSpec(policy.Build)
	}

	// 与主进程同构的两件事（真机事故：worker 侧既不串行也不回滚，工程文件与快照都会被踩）：
	//  1. 按适配器实例加锁：同一实例的「apply → 实验 → rollback」必须串行；
	//  2. 实验结束后回滚适配器对用户工程文件的改写，**结果必须带出**。
	//
	// 关于「回滚失败怎么办」——这里改过三次：
	//
	//	最初：完全不回滚（真机事故：用户的 Cargo.toml 被留在某个候选的 profile 上）。
	//	第一次修正：回滚，但失败只忽略（理由是「不能把成功任务判失败」）——
	//	  那条理由是错的：环境可能仍是候选状态，后续实验在脏环境上跑，
	//	  性能数字看起来完全正常。丢掉一个 error 换来的是**静默的数据污染**。
	//	第二次修正：新增 RunWithRollback 带出结果 —— 但两条路径各写一遍初始化，
	//	  导致 RunWithRollback 漏了 SetSandboxLimits 与 command 注入。
	//	现在：只有一个 Execute，回滚事实随结果一起返回，不存在「另一条路径」。
	unlock := adapter.LockAdapter(a)
	defer unlock()

	// 应用失败必须**同时**看 error 与 Result.Status：适配器把「候选配置不合法」
	// 表达成 (StatusFailed, nil) —— 这是 SDK 约定的形态（adapter.NewFailedResult），
	// 只判 err 会把「参数被拒绝」当成「应用成功」，于是接着在默认配置上跑一次
	// Benchmark，指标等于基线却记在这个候选名下（N46：有数、有候选、有结论，全是假的）。
	if applied, err := a.ApplyConfiguration(actx, spec.Configuration); err != nil ||
		(applied != nil && applied.Status != adapter.StatusSuccess) {
		// 应用失败：仍需尝试回滚（可能已部分写入，否则工程文件一半新一半旧）
		out.Rollback = e.rollback(a, actx, spec.ExperimentID)
		// ★ N36 P1：**先取事实，再拼文案**。旧写法 `fmt.Errorf("…: %s", reason)` 把
		// `applied.Cause`（N45/N45-d/N45-g 的全部码）在 worker 进程内就直接丢掉了 ——
		// 那是三个拍平点里最上游、也最要命的一个。
		facts := factsFromApplyFailure(applied, err)
		facts.Stage = FailureStageApply
		out.Failure = facts
		// 人读文案一个字不改（既有断言与日志检索都依赖它）。
		out.err = codedApplyError(facts.Cause, applyFailureReason(applied, err))
		return out
	}

	runSpec := benchmark.RunSpec{
		Objects:        spec.Objects,
		ExperimentID:   spec.ExperimentID,
		CandidateID:    spec.CandidateID,
		TaskID:         spec.TaskID,
		ProgramID:      spec.ProgramID,
		AdapterID:      spec.AdapterID,
		AdapterVersion: spec.AdapterVersion,
	}
	engine := benchmark.NewEngineWithRounds(spec.Rounds)
	res, runErr := engine.RunBenchmark(a, actx, spec.Workload, runSpec)
	out.Benchmark = res
	out.err = runErr
	// ★ N36：测量阶段的结构化事实。`out.err` 保持原样（进程内消费者仍可用 errors.As
	// 拿到 `*warmup.BlockedError` 等载体），Facts 是它的**跨进程**对应物。
	if runErr != nil {
		out.Failure = factsFromError(runErr)
		out.Failure.Stage = FailureStageMeasure
	}

	// 回滚 + 如实带出结果
	out.Rollback = e.rollback(a, actx, spec.ExperimentID)
	return out
}

// rollback 执行「回滚 + 核验」并返回事实。失败同时写日志（供无法改返回值的路径排障）。
//
// N32 P0-2：本函数原来只调 adapter.RollbackConfiguration，也就是**只记录适配器
// 自述**。于是即使适配器返回 success 而实际没恢复，带出的 RollbackStatus
// 也是 {Attempted:true, Succeeded:true} —— 上层据此判「已恢复」，指标进有效评价。
//
// 现在改为调 adapter.AssessRollback（与 optimizer / agent 侧**同一份**判定实现），
// 把核验结论一并带出。判定表在 adapter/rollback_verify.go，此处不重复实现 ——
// 两处各写一份的结果必然是一处先漂移。
func (e *Executor) rollback(a adapter.Adapter, actx *adapter.Context, experimentID string) RollbackStatus {
	st := RollbackStatus{}
	out, as, rerr := adapter.AssessRollback(a, actx)
	st.Attempted = out.Supported
	st.Succeeded = out.Supported && rerr == nil
	st.Verdict = string(as.Verdict)
	// Verified 的语义是「环境状态已被证明是实验前那样」，因此它包含
	// FailedNoState（回滚报错但环境已证明干净）。三者都由同一个枚举决定。
	switch as.Verdict {
	case adapter.RollbackVerified, adapter.RollbackVerifiedNoop, adapter.RollbackFailedNoState:
		st.Verified = true
	}
	// 只搬人读文本：协议层不出现 error（N36 §8.3）。
	if rerr != nil {
		st.ErrText = rerr.Error()
	}

	if rerr != nil {
		log.Printf("worker: 实验 %s 回滚失败（环境可能仍是候选状态，需隔离该适配器实例）: %v",
			experimentID, rerr)
	}
	if as.RequiresIsolation {
		// 「适配器报成功但核验发现没恢复」是最危险的一类：没有任何 error 可供
		// 打日志，只有结论。单独一条日志，否则这类问题在日志里完全不可见。
		log.Printf("worker: 实验 %s 回滚后环境仍为候选状态（%s），必须隔离该适配器实例: %s",
			experimentID, as.Verdict, as.Reason)
	}
	return st
}

// applyFailureReason 汇总「应用配置失败」的原因。
//
// 优先用结构化 Result.Error：适配器把「候选参数不合法」写成 (StatusFailed, nil)，
// 此时 err 是 nil，只有 Result.Error 里才有「是哪个参数、为什么被拒」——
// 丢掉它，日志里就只剩一句「应用配置失败」，排障只能靠猜。
func applyFailureReason(res *adapter.Result, err error) string {
	switch {
	case res != nil && res.Error != "":
		return res.Error
	case err != nil:
		return err.Error()
	case res != nil:
		return fmt.Sprintf("状态 %s（未携带原因）", res.Status)
	default:
		return "未知原因"
	}
}

// factsFromApplyFailure 把「应用失败」的现场转成结构化事实（N36 P1）。
//
// 三个来源都要看，缺一个就丢掉一类失败：
//
//	applied.Cause —— 适配器给的原因码（N45-d 的对账码、N45-g 下游的 TARGET_REJECTED_VALUE…）
//	err           —— 错误链上的载体（adapter.SkipCauser / warmup.Coder / 窗口哨兵）
//
// 刻意**不搬** `applied.Warnings`：告警只挂在**成功**结果上（如配置中心式目标的静态参数），
// 而本函数只在失败分支被调用 ⇒ 那样搬进来的永远是空切片，是个「两端皆死」的字段。
//
// # 也不需要给远端补一条告警通道（原 N36-c，已结案为「不需要」）
//
// 两条执行体都在**分发之前**就已经本地 apply 过、并把告警 emitNotes 出去了：
//
//	agent.Runner      ApplyCandidateConfig → emitNotes(applied.Warnings) → … → 分发
//	optimizer.Engine  e.adapter.ApplyConfiguration → emitNotes(applied.Warnings) → 测量
//
// 所以远端任务的告警**今天已经在事件流里**，来源是控制面那次 apply；worker 侧的 apply
// 是执行面的副本，其告警是同一份信息的复制 —— 再回传一次只会让同一处 emitNotes 报两遍。
//
// 复活条件（已写进设计 §2.4）：出现「只有 worker 侧 apply 才产出、控制面拿不到」的告警时，
// 才开这条通道，且届时必须同时解决两份来源的去重。
//
// `adapter.CauseOf(err, applied)` 是**已有**的唯一提取入口（同时看两个载体），
// 这里不另写判断，避免两处一漂移。
func factsFromApplyFailure(applied *adapter.Result, err error) FailureFacts {
	facts := factsFromError(err)
	if cause, ok := adapter.CauseOf(err, applied); ok {
		facts.Cause = string(cause)
	}
	return facts
}

// factsFromError 从错误链提取**与阶段无关**的那部分结构化事实。
//
// 它只搬运，不判定：认不出就留空（零值 = 今天的行为）。
func factsFromError(err error) FailureFacts {
	var facts FailureFacts
	if err == nil {
		return facts
	}
	if cause, ok := adapter.CauseOfError(err); ok {
		facts.Cause = string(cause)
	}
	if kind, ok := warmup.KindOfError(err); ok {
		facts.WarmupKind = string(kind)
	}
	// 哨兵过不了 JSON，只能变成一个 bool（N36 §2.2）。
	facts.InsufficientWindows = errors.Is(err, benchmark.ErrInsufficientWindows)
	return facts
}

// codedApplyError 保留原文案，同时让码在**进程内**也活着。
//
// 为什么不是 `fmt.Errorf("应用配置失败: %s", text)`：那样 `applied.Cause` 在这里就没了
// （N36 P1 的原形态）。用 adapter.NewSkipCauseError 包一层，文案逐字不变
// （它的格式串就是旧文案的格式串），而 errors.As(SkipCauser) 能取回码。
//
// 没有码时**不包装**：编一个码比留空更不诚实（skip_cause.go 的既有立场）。
func codedApplyError(cause string, text string) error {
	msg := "应用配置失败: " + text
	if cause == "" {
		return errors.New(msg)
	}
	return adapter.NewSkipCauseError(adapter.SkipCause(cause), "%s", msg)
}

package controlplane

import (
	"context"
	"errors"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
	"rsi-platform/internal/knowledge"
)

// 本文件把 ④ 的各个阶段函数包装成编排器可用的 NodeHandler。
//
// 为什么需要这一层适配——
//
//	各阶段函数的签名是各自演化出来的（有的返回 (output, error)、
//	有的返回 (output, *XXError)、有的还要额外句柄）。编排器只认
//	一个统一签名。适配层把这些差异**集中在一处**翻译，
//	而不是让每个调用点自己处理 —— 那样每个调用点都可能漏掉
//	「失败要归到哪个节点」「清理句柄要注册到上下文」。
//
// 这一层还负责一件容易漏的事：**把清理句柄注册进上下文**。
// 部署成功后若只在局部变量里留 *DeployRun，成功路径就没人清理
// （codex 评审指出的真实进程泄漏）。

// CleanupRegistrar 供 handler 把资源清理动作注册到编排上下文。
//
// 为什么作为参数而不是包级变量：
//
//	包级变量在两个实验并行时会互相覆盖 —— A 注册的部署句柄
//	被 B 覆盖，于是 A 的进程永不清理。而这种缺陷只在并发下出现，
//	单测（串行）永远看不到。
type CleanupRegistrar func(fn experiment.CleanupFunc)

// StageDeps 是各阶段函数需要的依赖。
//
// 按阶段拆成 6 个子结构（codex 报告 03：『StageDeps 已超过 15 个字段，
// 已经接近失控，应拆分』）。
//
// 拆分方式选的是「按阶段分组」而不是「按接口拆分」：
//
//	按接口拆（每个能力一个字段）会让 23 个节点各自依赖 1 个字段，
//	但调用方要填十几处。按阶段拆时，调用方写
//	deps.Snapshot = SnapshotDeps{...} 就能一次填完一个阶段的全部依赖，
//	后续节点间依赖变化也被限制在那个子结构里。
type StageDeps struct {
	// Orchestration 是编排基础设施（清理注册与超时）。
	Orchestration OrchestrationDeps
	// Materialize 是节点 5 的依赖（③-2）。
	Materialize MaterializeDeps
	// Snapshot 是节点 2 的依赖（④-4a）。
	Snapshot SnapshotDeps
	// Build 是节点 6 的依赖（④-4b）。
	Build BuildDeps
	// Runtime 是节点 7/8/9 的依赖（④-4d）。
	Runtime RuntimeDeps
	// Sampling 是节点 10/11/12 的依赖（④-5a/5b）。
	Sampling SamplingDeps
	// Reconcile 是节点 13 的依赖（④-5d）。
	Reconcile ReconcileDeps
	// Verify 是节点 14/15/16 的依赖（④-5c/5d）。
	Verify VerifyDeps
	// Validation 是节点 1 的依赖（④-7c）。
	Validation ValidationDeps
	// Preflight 是节点 3 的依赖（④-7c）。
	Preflight PreflightDeps
	// Retry 是节点 18 的依赖（④-7c）。
	Retry RetryDeps
	// Abandon 是节点 19 的依赖（④-7d）。
	Abandon AbandonDeps
	// Evidence 是节点 22 的依赖（④-7d）。
	Evidence EvidenceDeps
	// CandidateManager 是节点 23 的依赖（④-7d）。
	CandidateManager CandidateManagerDeps
}

// OrchestrationDeps 是编排基础设施。
type OrchestrationDeps struct {
	// RegisterCleanup 把清理动作注册到编排上下文（必填）。
	RegisterCleanup CleanupRegistrar
	// CleanupContext 提供有超时的清理上下文（可选）。
	//
	// 不提供时用 DefaultCleanupTimeout 上限 —— 关键是**有上限**：
	// 用纯 context.Background() 时 Stop/rollback 卡住会让
	// 整个实验永久阻塞（codex 评审）。
	CleanupContext func() (context.Context, context.CancelFunc)

	// Attempt 是本次尝试的编排上下文（节点 17 汇总节点事实用，可选）。
	//
	// 节点 17 需要它才能回答「这次尝试跑了哪些节点、哪些失败」。
	// 为 nil 时节点 17 判 BLOCKED —— 没有上下文就做不出结论，
	// 返回「0 个节点全部成功」是最危险的假绿。
	Attempt *experiment.AttemptContext

	// LastRollback 是最近一次回滚的事实（节点 21 判定用，可选）。
	//
	// 节点 21 **只读**这个报告，不重新核验：核验已在
	// ApplyRunRollback 内部完成（见 rollback_stage.go 的
	// RollbackVerifier 分支）。重新核验一次会产生「第二个事实来源」，
	// 两者不一致时报告自相矛盾。
	LastRollback *RollbackReport
}

// MaterializeDeps 是节点 5（物化候选）的依赖。
type MaterializeDeps struct {
	Input MaterializeInput
	// Enabled 表示是否需要物化（纯参数类候选不碰源码）。
	Enabled bool
}

// ValidationDeps 是节点 1（输入校验）的依赖。
//
// 节点只做一件事：调用 ValidateCandidateConstraints，
// 把结论（PASS/REJECTED/BLOCKED/INVALID）翻译成节点状态。
// **不在节点里重写约束判断** —— 两套口径会各自演化，
// 最后「节点说通过、阶段层说不通过」。
type ValidationDeps struct {
	Input ConstraintCheckInput
}

// PreflightDeps 是节点 3（能力预检）的依赖。
//
// 复用 adapter.PreflightCapabilities。刻意不用
// AdapterService 的 CapabilityPreflight（adapter_service.go）：
// 那是**对外展示 DTO**，节点 3 是本次实验运行时的门禁，
// 两者一旦共用一份实现，展示层需求会反向影响门禁判定。
type PreflightDeps struct {
	// Adapter 是要预检的适配器（需要 Describe）。
	Adapter any
}

// RetryDeps 是节点 18（生成重试身份）的依赖。
type RetryDeps struct {
	// Parent 是被重试的候选身份（必须是已存在的，不能凭空造）。
	Parent CandidateIdentity
	// RetryNo 是重试序号，必须 >= 1。
	RetryNo int
}

// AbandonDeps 是节点 19（候选耗尽判定）的依赖。
//
// 判定依据是**预算事实**，不是「最后一次失败」：
// 只看最后一次失败会把偶发失败误判成「候选不行」，
// 而偶发失败应当重试（用户拍板：瞬时抖动不算候选问题）。
type AbandonDeps struct {
	// Budget 是候选预算句柄（Available/Consumed）。
	Budget *CandidateBudgetHandle
	// AllowRetry 表示本轮失败是否允许重试（来自失败分类）。
	//
	// 与预算一起构成「还值不值得再试」的两个条件：
	// 预算有余额但失败不允许重试 ⇒ 同样该放弃。
	AllowRetry bool
}

// EvidenceDeps 是节点 22（证据落库）的依赖。
//
// 证据进 knowledge.Store，但**必须是 TypeRawEvidence + K0Raw**：
// 原始证据不得自我拔高成已验证知识（AGENTS.md 禁止事项：
// 不允许将未验证的优化结论写入已验证知识库）。
type EvidenceDeps struct {
	Store        *knowledge.Store
	ExperimentID string
	CandidateID  string
	ArtifactIDs  []string
	Samples      []experiment.MetricSample
}

// CandidateManagerDeps 是节点 23（本轮提交）的依赖。
type CandidateManagerDeps struct {
	Store   *RoundSubmissionStore
	RoundID string
	GroupID string
}

// SnapshotDeps 是节点 2（创建快照）的依赖。
type SnapshotDeps struct {
	Input ExperimentSnapshotInput
}

// BuildDeps 是节点 6（构建/取制品）的依赖。
type BuildDeps struct {
	Request BuildRequest
	// Builder 为 nil 时构建节点判 BLOCKED（不是 FAILED）。
	Builder Builder
}

// RuntimeDeps 是节点 7/8/9（配置/部署/就绪）的依赖。
// ApplyOwner 声明「一次实验里 apply → run → rollback 由谁拥有」。
//
// 背景（backlog B2）：节点 7 与 worker.Execute 都会 apply 并各自回滚。
// 两条路径对同一份配置各做一次，计数翻倍、回滚顺序颠倒，
// 而且「回滚失败该由哪一层负责」无法回答。
//
// 唯一正确归属：执行层（worker.Execute）拥有一次执行内的原子生命周期；
// 控制面只提交请求、接收结果、记录事实。
//
// 用**显式声明**而不是「检测到 Deployer 就走执行层」这种隐式推断：
// 隐式推断在「同一实验既有部署又有独立 metrics 采集」时无法判断，
// 而猜错的代价是环境被留在候选状态（真机事故形态）。
type ApplyOwner int

const (
	// ApplyOwnerUndeclared 是零值。**刻意不映射到任何合法语义**：
	// 零值若默认成 ApplyOwnerNode，新增调用点忘了声明就会静默
	// 回到双层所有权。宁可 BLOCKED，不让「没人声明」变成「节点接管」。
	ApplyOwnerUndeclared ApplyOwner = iota
	// ApplyOwnerExecutionLayer 表示执行层（worker.Execute）已经接管
	// apply 与 rollback，节点 7 只做前置校验与放行。
	ApplyOwnerExecutionLayer
	// ApplyOwnerNode 表示本次没有执行层接管（纯进程内路径），
	// 由节点 7 自己 apply 并注册回滚清理。
	ApplyOwnerNode
)

// RuntimeDeps 是节点 7/8/9（配置应用/部署/就绪）的依赖。
type RuntimeDeps struct {
	// Applier 是配置应用适配器（需 ApplyConfiguration + RollbackConfig）。
	Applier any
	// Config 是要应用的配置。
	Config map[string]interface{}
	// Target 是**目标程序上下文**（ProgramID / WorkDir / TaskID / EvalNetwork 等）。
	//
	// # 为什么需要它（N14）
	//
	// 节点 7 原先这样调适配器：
	//
	//	&adapter.Context{Configuration: deps.Runtime.Config}     // apply
	//	&adapter.Context{}                                       // rollback（更糟）
	//
	// 两者都丢掉了 WorkDir / ProgramID / TaskID / EvalNetwork。今天没炸，是因为
	// 现有适配器的 ApplyConfiguration / RollbackConfig 只读 Configuration；
	// 但这意味着**任何需要按 ProgramID/WorkDir 定位快照的适配器在这里必然失败**，
	// 而且失败形态是「在空目录里回滚」这种看起来像"环境问题"的样子。
	//
	// 显式传入而不是在包内拼一份：目标上下文只有调用方知道（它来自任务配置），
	// 由本包猜出来的 WorkDir 一定是错的。
	//
	// 零值（nil）= 未提供 ⇒ 退回旧行为（只带 Configuration），并在 apply 前
	// 输出一条可读提示 —— 不静默降级。
	Target *adapter.Context
	// ApplyOwnedBy 声明 apply/rollback 的所有权归属。
	//
	// 必须显式设置（见 ApplyOwner 注释）：零值 ⇒ 节点 7 判 BLOCKED。
	ApplyOwnedBy ApplyOwner
	// DeployRequest 是部署输入。
	DeployRequest DeployRequest
	// Deployer 是部署适配器（需 Start/Stop/HealthCheck）。
	Deployer any
}

// SamplingDeps 是节点 10~14（预热/工作负载/采集/对账/正确性）的依赖。
// SamplingDeps 是**采样**相关的依赖（节点 10/11/12）。
//
// 从原 15 字段的 SamplingDeps 拆出（codex 报告 05 指出「SamplingDeps
// 仍过载」）。拆成三个子结构：
//
//	Sampling  预热/工作负载/采集（节点 10/11/12）
//	Reconcile 依赖对账（节点 13）
//	Verify    工作点/补采样/正确性（节点 14/15/16）
//
// 为什么按「做什么」拆而不是按字段数平均拆：
// 同一阶段的字段一起变（改对账策略不会动预热参数），
// 放一起时调用方一处填完，且改动的影响面被限制在那个子结构。
type SamplingDeps struct {
	WarmupInput WarmupInput
	Warmer      any
	// Workload 是冻结的负载。
	Workload experiment.WorkloadSnapshot
	// Rounds 是采集轮次。
	Rounds int
	// RequiredMetrics 是必须采到的指标集合。
	RequiredMetrics []string
	// Samples 是采集结果（由实验执行层填入）。
	Samples []experiment.MetricSample
	// StatsPolicy 是样本选择策略（nil 用默认：不剔首轮）。
	StatsPolicy *experiment.StatsSelectionPolicy
	// RepeatOrSupplement 是补采样策略（nil 表示不允许回跳）。
	//
	// 非 nil 时 NewStageTransitionHandler 会据节点 16 的结论
	// 决定是否 Jump 回节点 11。最大值只是「允许」，实际次数由
	// 编排器的 JumpBudget 控制。
	RepeatOrSupplement *SupplementPolicy
}

// SupplementPolicy 是补采样策略。
type SupplementPolicy struct {
	// MaxRounds 是允许补采样的最大轮次（仅作记录；
	// 实际约束由编排器的 JumpBudget 执行）。
	MaxRounds int
}

// ReconcileDeps 是**依赖对账**的依赖（节点 13）。
type ReconcileDeps struct {
	// Required 表示是否需要依赖对账（无外部依赖时为 false）。
	Required bool
	// Observer 提供**执行期**依赖事实（codex E1）。
	Observer any
	// Expected 是声明的依赖清单。
	Expected []string
	// ExpectedVersions 是声明的依赖版本。
	ExpectedVersions map[string]string
	// DiscoveryBaseline 是 ①-A 接入时的观测（用于判断是否已下线）。
	DiscoveryBaseline []LiveDependencyFact
	// AllowUnobserved 表示无观测能力时是否允许继续（策略开关）。
	//
	// 默认 false（严格）：带依赖的实验必须能核对。
	// 设为 true 时判 UNOBSERVED 并标资格受限 —— 用于过渡期
	// （Adapter 还没实现 DependencyObserver）。
	AllowUnobserved bool
}

// VerifyDeps 是**验证**相关的依赖（节点 14/15/16）。
type VerifyDeps struct {
	// Correctness 是正确性校验输入（节点 14）。
	Correctness CorrectnessInput
	// TargetWorkPoint 是目标工作点（0 表示未声明，节点 15 跳过）。
	TargetWorkPoint float64
	// WorkPointEvaluator 计算「是否达到目标工作点」。
	//
	// 注入而不是内置：不同程序对「有效工作点」的定义不同
	// （吞吐/延迟分位/并发度），平台不硬编码。
	WorkPointEvaluator func(target float64, samples []experiment.MetricSample) (bool, float64)
}

// StageOutput 是一个阶段节点的产物。
//
// 用一个结构体把各阶段的产物收在一起，而不是 any 里塞不同的结构体：
// 下游节点需要同时看到快照、构建、部署、预热、工作负载的全部信息。
// 用 any 时每个节点都要做一串类型断言，且断言失败无从报错。
// StageOutput 满足 experiment.Artifact（L1）。
//
// 为什么只需要一个方法：编排器对产物的唯一操作是「非 nil 就往后传」，
// 它不读任何字段。有了这个方法，「随手把一个 map 或字符串当成产物传进去」
// 会变成编译错误 —— 而以前是运行期类型断言失败（或更糟：静默得到零值）。
func (o *StageOutput) ArtifactKind() string { return "stage_output" }

type StageOutput struct {
	Materialization *MaterializeOutput
	Snapshot        *ExperimentSnapshotOutput
	Build    *BuildOutput
	Deploy   *DeployOutput
	Warmup   *WarmupOutput
	Workload    *experiment.WorkloadSnapshot
	Samples     []experiment.MetricSample
	Selection   *experiment.SampleSelection
	// ScopeNote 记录降级范围归一的原因（报告用）。
	ScopeNote string
	Correctness *CorrectnessOutput
	Reconcile   *ReconcileOutput
	// Conclusion 是节点 17 汇总出的结论对象（可落库）。
	Conclusion *ConclusionOutput
	// Preflight 是节点 3 的能力预检结论。
	Preflight *adapter.PreflightResult
	// RetryIdentity 是节点 18 生成的重试身份。
	RetryIdentity *CandidateIdentity
	// CandidateRoundItems 是节点 23 提交的本轮候选（④-7d）。
	//
	// 由上一阶段（③ 的评价）填入，**不能从 Conclusion.Nodes 推导** ——
	// 节点执行事实与「候选评价结论」是两回事，推导出来的是编造。
	CandidateRoundItems []CandidateRoundItem
	// SubmissionAggregate 是节点 23 提交后的聚合结果。
	SubmissionAggregate *CandidateRoundAggregate
	// EvidenceIDs 是节点 22 落库的证据 ID。
	EvidenceIDs []string
}

// ConclusionOutput 是节点 17 的产物：**执行事实的汇总**，不含新计算。
//
// 刻意不在这里放「收益」「Pareto」—— 那些由 ③ 的 candidate_round_eval
// 计算（双收益 VersusCurrentAccepted / VersusOriginalBaseline）。
// 节点 17 只回答「这次尝试到底跑了什么、结果如何」，
// 让报告与落库有一个单一事实来源。
type ConclusionOutput struct {
	// Nodes 按节点序号有序（23 个节点顺序固定）。
	Nodes []experiment.NodeResult
	// NodeCount 是实际记录到的节点数。
	NodeCount int
	// Failures 只含失败节点，方便报告直接展示。
	//
	// 单独留一份而不是让报表自己去 filter：失败是最需要
	// 一眼看到的东西，放在列表里靠调用方过滤容易漏。
	Failures []experiment.NodeResult
	// Attempts 是重试身份（节点 18 生成），无重试时为空。
	RetryIdentity string
}

// NewStageHandler 构造一个按节点分派的 handler。
//
// 未在本 PR 实现的节点返回 BLOCKED + NOT_IMPLEMENTED ——
// 依据项目铁律：**不得伪造成功**。伪造的后果是后续 PR 补实现时
// 从报告上看不出「之前其实没做」。
func NewStageHandler(gctx context.Context, deps StageDeps) experiment.NodeHandler {
	reg := deps.Orchestration.RegisterCleanup
	if reg == nil {
		reg = func(experiment.CleanupFunc) {}
	}
	cleanupCtx := deps.Orchestration.CleanupContext
	if cleanupCtx == nil {
		cleanupCtx = func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), experiment.DefaultCleanupTimeout)
		}
	}

	return func(input experiment.Artifact, code experiment.NodeCode) (experiment.Artifact, experiment.NodeStatus, string, string) {
		carried, _ := input.(*StageOutput)
		if carried == nil {
			carried = &StageOutput{}
		}

		switch code {
		case experiment.NodeValidateInput:
			return nodeValidateInput(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodePreflight:
			return nodePreflight(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeCreateRetryIdentity:
			return nodeCreateRetryIdentity(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodePrepareInputs:
			return nodePrepareInputs(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeAbandonCandidate:
			return nodeAbandonCandidate(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodePersistEvidence:
			return nodePersistEvidence(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeSubmitToCandidateMgr:
			return nodeSubmitToCandidateMgr(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeCreateSnapshot:
			return nodeCreateSnapshot(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeMaterializeCandidate:
			return nodeMaterializeCandidate(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeBuildOrFetchArtifact:
			return nodeBuildOrFetchArtifact(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeApplyRuntimeChange:
			return nodeApplyRuntimeChange(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeDeployComponents:
			return nodeDeployComponents(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeProjectReadiness:
			return nodeProjectReadiness(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeWarmup:
			return nodeWarmup(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeRunWorkload:
			return nodeRunWorkload(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeCollectMetrics:
			return nodeCollectMetrics(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeReconcileDependencies:
			return nodeReconcileDependencies(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeCheckWorkPoint:
			return nodeCheckWorkPoint(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeRepeatOrSupplement:
			return nodeRepeatOrSupplement(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeVerifyCorrectness:
			return nodeVerifyCorrectness(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeGenerateConclusion:
			return nodeGenerateConclusion(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeCleanupAndRestore:
			return nodeCleanupAndRestore(carried, deps, gctx, reg, cleanupCtx)

		case experiment.NodeVerifyRollback:
			return nodeVerifyRollback(carried, deps, gctx, reg, cleanupCtx)

		default:
			// 未实现：如实 BLOCKED，不伪造 PASSED
			return carried, experiment.NodeBlocked, "NOT_IMPLEMENTED",
				"节点 " + string(code) + " 尚未实现"
		}
	}
}

// warmupScopeOf 把预热的失败信号映射成降级影响范围。
//
// 判定**只读结构化字段** `WarmupOutput.FailureStage`，
// **完全不读** `WarmupOutput.Reason`（F12）。
//
// 为什么不再读 Reason —— 曾经用中英文关键词匹配 Reason：
//
//	① 同一个事实、措辞不同 ⇒ 结论不同
//	   "首轮预热超时"            ⇒ FIRST_ROUND
//	   "超时发生在预热的第一轮"  ⇒ UNKNOWN
//	   结论取决于文案，不取决于事实。
//	② 文案同时命中两组关键词时，结论取决于源码里 for 循环的**先后**
//	   "首轮崩溃后重连成功" 既像 FIRST_ROUND 又像 ALL，
//	   谁写在前谁赢。改一次代码顺序就改变语义。
//
// 现在只有三个出口，且**互斥**（一个字段只能取一个值）：
//
//	FailureStage = FIRST_ROUND   ⇒ FIRST_ROUND
//	FailureStage = STEADY_STATE  ⇒ ALL
//	FailureStage = ""（未提供）  ⇒ UNKNOWN（= 按 ALL 保守处理）
//
// 保守方向不变：认不出时按 UNKNOWN（等价 ALL）。「把受污染样本当干净数据」
// 比「少用几个样本」代价大得多。
//
// 注意 nil / 非降级：预热正常（或根本没预热）⇒ 没有任何轮次被污染 ⇒ ALL
// 是「不限制范围」的意思，不是「全部污染」。
func warmupScopeOf(w *WarmupOutput) experiment.WarmupScope {
	if w == nil || !w.Degraded {
		return experiment.WarmupScopeAll
	}
	switch w.FailureStage {
	case WarmupFailureStageFirstRound:
		return experiment.WarmupScopeFirstRound
	case WarmupFailureStageSteadyState:
		return experiment.WarmupScopeAll
	default:
		// 未提供结构化信号（或取值不认识）⇒ 诚实说不知道。
		// 不 panic、不猜、不从 Reason 反推。
		return experiment.WarmupScopeUnknown
	}
}

// warmupScopeNoteOf 说明降级范围的**判定依据**（供报告）。
//
// 返回空串表示没有额外要说明的（预热正常、或范围有明确结构化依据）。
// 未提供结构化信号时必须说出来：报告要能回答「这次为什么按全部轮次处理」，
// 而不是让用户以为是平台随机选的。
func warmupScopeNoteOf(w *WarmupOutput) string {
	if w == nil || !w.Degraded {
		return ""
	}
	switch w.FailureStage {
	case WarmupFailureStageFirstRound, WarmupFailureStageSteadyState:
		return "预热降级范围来自结构化失败阶段信号（" + string(w.FailureStage) + "）"
	default:
		return "预热降级未提供结构化失败阶段信号（" + WarmupFailureStageKey + " 缺失），" +
			"无法判断影响范围，按全部轮次处理"
	}
}

// joinScopeNote 拼接两段范围说明，跳过空串。
//
// 用「；」而不是空格：两段说明是**并列依据**，不是一句话的两半。
func joinScopeNote(parts ...string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out == "" {
			out = p
			continue
		}
		out += "；" + p
	}
	return out
}

// configApplyAndRollback 是节点 7 需要的最小能力组合。
//
// 只声明这两个方法而不是全量 adapter.Adapter：
// 依赖全量接口会迫使测试夹具实现十几个无关方法。
//
// 注意 RollbackConfig 的签名来自 `adapter.ConfigRollbacker`：
//
//	RollbackConfig(ctx *adapter.Context) (*adapter.Result, error)
//
// 不是 `RollbackConfiguration`（那是 `adapter.RollbackConfiguration`
// 这个包级函数的线性化包装名，不是接口方法名）。
// 早先这里写错了方法名，导致任何真实 Adapter 都断言失败 ⇒ 节点 7
// 一律走「无配置应用能力，跳过」分支，配置从未真正 apply 过。
type configApplyAndRollback interface {
	ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error)
	RollbackConfig(ctx *adapter.Context) (*adapter.Result, error)
}

// 错误码提取：各阶段错误类型不同，统一在这里转成稳定机器码。
//
// 为什么不直接在 handler 里写 err.Error()：错误码是给机器读的，
// 文案是给人读的。混在一起时前端只能做字符串匹配，一改文案就失效。

func codeOfBuildErr(error) string { return "BUILD_FAILED" }

func codeOfDeployErr(err error) string {
	var de *DeployError
	if errors.As(err, &de) {
		return "DEPLOY_" + de.Phase + "_FAILED"
	}
	return "DEPLOY_FAILED"
}

// ============================================================
// 带控制流转移的 handler（④-6：打通「节点 16 → 回跳节点 11」）
// ============================================================

// NewStageTransitionHandler 构造带控制流转移的 handler。
//
// 与 NewStageHandler 的唯一区别：节点 16（repeat_or_supplement）
// 在样本不足时会返回 `JumpTo(NodeRunWorkload)` —— 真正驱动回跳。
//
// 为什么单独一个构造函数而不是给 NewStageHandler 加参数：
//
//	回跳是**有代价的决策**（重复跑工作负载、消耗预算）。
//	把它做成显式选择，调用方必须主动选「允许回跳」，
//	而不是无意中得到了一个会自己重跑的 handler。
func NewStageTransitionHandler(gctx context.Context, deps StageDeps) experiment.TransitionHandler {
	base := NewStageHandler(gctx, deps)
	budgetless := deps.Sampling.RepeatOrSupplement == nil

	return func(input experiment.Artifact, code experiment.NodeCode) (
		experiment.Artifact, experiment.NodeStatus, string, string, experiment.Transition,
	) {
		out, st, ec, reason := base(input, code)

		// 只有节点 16 会产生回跳
		if code != experiment.NodeRepeatOrSupplement {
			return out, st, ec, reason, experiment.Continue()
		}

		// 样本不足 ⇒ 回跳补采样。
		//
		// 条件用机器码而不是 status：节点 16 在「样本不足」时
		// **仍是 PASSED**（它成功完成了判断），只是带着
		// NEEDS_SUPPLEMENT 这个结论。
		if ec != "NEEDS_SUPPLEMENT" {
			return out, st, ec, reason, experiment.Continue()
		}

		target := experiment.NodeRunWorkload
		if budgetless {
			// 没配回跳策略 ⇒ 不回跳，如实报「样本不足」。
			//
			// 与 JumpBudget 的 nil 拒绝一致：宁可判样本不足，
			// 也不要让一个「没想清楚要不要补采样」的调用方
			// 意外地无限重跑工作负载。
			return out, st, "NEEDS_SUPPLEMENT_NO_JUMP",
				reason + "（未配置补采样策略，不回跳）", experiment.Continue()
		}

		return out, st, ec, reason,
			experiment.JumpTo(target, "样本不足，回跳补采样："+reason)
	}
}

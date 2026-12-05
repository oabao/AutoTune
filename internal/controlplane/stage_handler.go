package controlplane

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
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
	// Sampling 是节点 10~14 的依赖（④-5a/5b/5c）。
	Sampling SamplingDeps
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
}

// MaterializeDeps 是节点 5（物化候选）的依赖。
type MaterializeDeps struct {
	Input MaterializeInput
	// Enabled 表示是否需要物化（纯参数类候选不碰源码）。
	Enabled bool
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
type RuntimeDeps struct {
	// Applier 是配置应用适配器（需 ApplyConfiguration + RollbackConfiguration）。
	Applier any
	// Config 是要应用的配置。
	Config map[string]interface{}
	// DeployRequest 是部署输入。
	DeployRequest DeployRequest
	// Deployer 是部署适配器（需 Start/Stop/HealthCheck）。
	Deployer any
}

// SamplingDeps 是节点 10~14（预热/工作负载/采集/对账/正确性）的依赖。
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
	// Correctness 是正确性校验输入（节点 14）。
	Correctness CorrectnessInput
	// ReconcileRequired 表示是否需要依赖对账（节点 13）。
	ReconcileRequired bool
	// DependencyObserver 提供**执行期**依赖事实（codex E1）。
	DependencyObserver any
	// ExpectedDependencies 是声明的依赖清单。
	ExpectedDependencies []string
	// ExpectedVersions 是声明的依赖版本。
	ExpectedVersions map[string]string
	// DiscoveryBaseline 是 ①-A 接入时的观测（用于判断是否已下线）。
	DiscoveryBaseline []LiveDependencyFact
	// AllowUnobservedDeps 表示无观测能力时是否允许继续（策略开关）。
	//
	// 默认 false（严格）：带依赖的实验必须能核对。
	// 设为 true 时判 UNOBSERVED 并标资格受限 —— 用于过渡期
	// （Adapter 还没实现 DependencyObserver）。
	AllowUnobservedDeps bool
	// TargetWorkPoint 是目标工作点（0 表示未声明，节点 15 跳过）。
	TargetWorkPoint float64
	// WorkPointEvaluator 计算「是否达到目标工作点」。
	//
	// 注入而不是内置：不同程序对「有效工作点」的定义不同
	// （吞吐/延迟分位/并发度），平台不硬编码。
	WorkPointEvaluator func(target float64, samples []experiment.MetricSample) (bool, float64)
	// StatsPolicy 是样本选择策略（nil 用默认：不剔首轮）。
	StatsPolicy *experiment.StatsSelectionPolicy
}

// StageOutput 是一个阶段节点的产物。
//
// 用一个结构体把各阶段的产物收在一起，而不是 any 里塞不同的结构体：
// 下游节点需要同时看到快照、构建、部署、预热、工作负载的全部信息。
// 用 any 时每个节点都要做一串类型断言，且断言失败无从报错。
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

	return func(input any, code experiment.NodeCode) (any, experiment.NodeStatus, string, string) {
		carried, _ := input.(*StageOutput)
		if carried == nil {
			carried = &StageOutput{}
		}

		switch code {
		case experiment.NodeCreateSnapshot:
			out, err := MaterializeExperimentSnapshot(deps.Snapshot.Input)
			if err != nil {
				return carried, experiment.NodeFailed, "SNAPSHOT_FAILED", err.Error()
			}
			carried.Snapshot = &out
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeMaterializeCandidate:
			// 节点 5 复用 ③-2 的物化器（已合入），不重新实现。
			//
			// 不启动物化时如实 SKIPPED：有些候选只改运行时参数，
			// 不碰源码文件。判 PASSED 会让报告显示「已物化 1 个候选」，
			// 而实际一个文件都没写。
			if !deps.Materialize.Enabled {
				return carried, experiment.NodeSkipped, "", "本次候选无源码变更，跳过物化"
			}
			out, err := MaterializeCandidate(deps.Materialize.Input)
			if err != nil {
				return carried, experiment.NodeFailed, "MATERIALIZE_FAILED", err.Error()
			}
			_ = out
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeBuildOrFetchArtifact:
			if deps.Build.Builder == nil {
				return carried, experiment.NodeBlocked, "BUILDER_MISSING",
					"未配置构建器"
			}
			out, err := ExecuteBuild(gctx, deps.Build.Request, deps.Build.Builder)
			carried.Build = &out
			if err != nil {
				return carried, experiment.NodeFailed, codeOfBuildErr(err), err.Error()
			}
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeApplyRuntimeChange:
			// 节点 7：应用配置与运行时变更。
			//
			// 与 worker/executor.go 里的 apply 是同一件事，但这里
			// **不重复实现**——它复用同一个 Adapter 方法。
			// 区别在于编排器路径要显式注册回滚（④-4c 的
			// ApplyRunRollback 才能接管），而不是依赖 defer。
			applier, ok := deps.Runtime.Applier.(configApplyAndRollback)
			if !ok {
				// 没有配置应用能力：纯参数化的程序可能不需要 apply。
				// 如实 SKIPPED，不判失败。
				return carried, experiment.NodeSkipped, "", "适配器无配置应用能力，跳过"
			}
			if _, err := applier.ApplyConfiguration(gctx, deps.Runtime.Config); err != nil {
				f := ClassifyFailure(err)
				code := "APPLY_FAILED"
				if f.CandidateProblem {
					code = "APPLY_REJECTED_BY_CANDIDATE"
				}
				return carried, experiment.NodeFailed, code, err.Error()
			}
			// 注册回滚：节点 20 的清理会执行它
			r := applier
			reg(func(any) error {
				ctx2, cancel := cleanupCtx()
				defer cancel()
				rep := ApplyRunRollback(ctx2, r, deps.Runtime.Config)
				if !rep.Succeeded {
					return fmt.Errorf("回滚未成功：%s", rep.Reason)
				}
				return nil
			})
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeDeployComponents:
			if deps.Runtime.DeployRequest.Lifecycle == adapter.LifecycleModeNone {
				// 无长驻组件：如实跳过，不算失败
				out := DeployOutput{Skipped: true, SkippedReadiness: true}
				carried.Deploy = &out
				return carried, experiment.NodeSkipped, "", "生命周期模式 NONE，无需部署"
			}
			out, run, err := DeployAndWait(gctx, deps.Runtime.Deployer, deps.Runtime.DeployRequest)
			carried.Deploy = &out
			// 关键：成功还是失败都要把句柄注册进上下文。
			// 只在成功时注册的话，失败路径里「启动中途留下的进程」
			// 就没人停了 —— 而失败路径恰恰最可能留下残留。
			if run != nil {
				r := run
				reg(func(any) error {
					ctx2, cancel := cleanupCtx()
					defer cancel()
					return r.Cleanup(ctx2)
				})
			}
			if err != nil {
				return carried, experiment.NodeFailed, codeOfDeployErr(err), err.Error()
			}
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeCheckReady:
			// 就绪检查已在 DeployAndWait 内完成（LONG_RUNNING 轮询）。
			// 这里如实反映结果：跳过就 SKIPPED，就绪就 PASSED。
			if carried.Deploy == nil {
				return carried, experiment.NodeBlocked, "DEPLOY_MISSING",
					"缺部署结果，无法判断就绪"
			}
			if carried.Deploy.Skipped || carried.Deploy.SkippedReadiness {
				return carried, experiment.NodeSkipped, "",
					"未做就绪检查（ONE_SHOT 或 NONE）"
			}
			if !carried.Deploy.Ready {
				return carried, experiment.NodeFailed, "NOT_READY", "部署未就绪"
			}
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeWarmup:
			out, err := RunWarmup(gctx, deps.Sampling.Warmer, deps.Sampling.WarmupInput)
			carried.Warmup = &out
			if err != nil {
				return carried, experiment.NodeFailed, "WARMUP_BLOCKED", err.Error()
			}
			return carried, experiment.NodePassed, "", out.Reason

		case experiment.NodeRunWorkload:
			// 采集轮次校验：低于下限只能报错（不能压到下限，
			// 否则「配置 1 轮」的实验悄悄变成 3 轮，报告里写的是 1 轮）。
			if _, err := experiment.ValidateRepeatCount(deps.Sampling.Rounds); err != nil {
				return carried, experiment.NodeFailed, "INVALID_REPEATS", err.Error()
			}
			if _, err := deps.Sampling.Workload.Fingerprint(); err != nil {
				return carried, experiment.NodeFailed, "INVALID_WORKLOAD", err.Error()
			}
			ws := deps.Sampling.Workload
			carried.Workload = &ws
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeCollectMetrics:
			if carried.Warmup == nil {
				return carried, experiment.NodeBlocked, "WARMUP_MISSING",
					"缺预热结果，无法确定样本是否可信"
			}
			// 采集结果有两个来源：
			//   ① deps.Sampling.Samples —— 执行层（worker）跑完工作负载后填入
			//   ② carried.Samples —— 上游节点显式传入（如补充采样节点）
			// 两者都为空才算「没采到」。只看 carried 会让
			// 执行层填的结果被忽略 —— 表现为「明明跑了却报没采到」。
			samples := carried.Samples
			if len(samples) == 0 {
				samples = deps.Sampling.Samples
			}
			carried.Samples = samples
			if len(samples) == 0 {
				// 「成功但指标为空」会让统计层判 INCONCLUSIVE，
				// 真实原因是根本没采到数据。
				return carried, experiment.NodeFailed, "NO_SAMPLES", "未采到任何样本"
			}
			// 按策略选择进主统计的样本（④-5c）。
			//
			// 不可用样本永远排除；预热降级样本默认排除
			// （codex：标记本身不构成保护，必须真的排除）；
			// 冷启动首轮只标记不排除（剔了 n=3 只剩 2）。
			// 用**统一入口**完成「标记 + 选择」。
			//
			// 不再分两步（先标记再 SelectSamplesForStats）：那样
			// 「标记必须早于选择」只是一个隐含前置条件，写反了就
			// 让降级样本进主统计（本阶段真实犯过）。合成一个函数后
			// 这个顺序由**结构**保证。
			warmup := &experiment.WarmupState{
				Degraded: carried.Warmup.Degraded,
				Reason:   carried.Warmup.Reason,
				Scope:    warmupScopeOf(carried.Warmup),
			}
			prep := experiment.PrepareSamplesForStats(samples, warmup, deps.Sampling.StatsPolicy)
			carried.Samples = prep.Samples
			carried.Selection = &prep.Selection
			carried.ScopeNote = prep.ScopeNote
			samples = prep.Samples
			sel := prep.Selection

			if len(sel.Primary) == 0 && sel.UnusableExcluded == len(samples) {
				// 全部不可用：要看崩溃/校验失败的原因，不是补采样
				return carried, experiment.NodeFailed, "ALL_SAMPLES_UNUSABLE",
					"所有样本都被标记为不可用"
			}
			if sel.Verdict(experiment.MinRepeats) != experiment.StatsUsable {
				// 需要补采样，不是「证据不足」——
				// 判 INCONCLUSIVE 会让「预热抖了一下」的候选被直接放弃。
				return carried, experiment.NodeFailed, "NEEDS_SUPPLEMENT",
					sel.SupplementReason(experiment.MinRepeats)
			}
			usable := sel.Primary
			// 逐轮检查，不只看第 1 轮（codex 评审指出的真实缺陷：
			// 「第 1 轮完整、第 2 轮缺 throughput」会照样通过，
			// 而统计层随后会把缺指标的样本混进计算）。
			if gaps := experiment.SampleMetricGaps(deps.Sampling.RequiredMetrics, usable); len(gaps) > 0 {
				msgs := make([]string, 0, len(gaps))
				for _, g := range gaps {
					msgs = append(msgs, g.String())
				}
				return carried, experiment.NodeFailed, "INCOMPLETE_METRICS",
					fmt.Sprintf("样本指标不完整（%s）：无法与其它候选对比", strings.Join(msgs, "；"))
			}
			// 按指标分别计数：某指标的有效样本数低于最低要求时，
			// 那个指标的统计结论不成立 —— 即使总样本数够。
			counts := experiment.MetricSampleCount(deps.Sampling.RequiredMetrics, usable)
			for _, name := range deps.Sampling.RequiredMetrics {
				if counts[name] < experiment.MinRepeats {
					return carried, experiment.NodeFailed, "INSUFFICIENT_SAMPLES",
						fmt.Sprintf("指标 %s 只有 %d 个有效样本（最低 %d）：该指标的统计结论不成立",
							name, counts[name], experiment.MinRepeats)
				}
			}
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeReconcileDependencies:
			// 节点 13：依赖/数据流对账（④-5d）。
			//
			// 事实来源是**执行期采集**（DependencyObserver），
			// 不是 ①-A 的 Discovery —— codex E1：
			// 「Discovery 只提供静态基线」。接入时的观测到执行时
			// 可能已过去几天，依赖下线/换版都可能发生。
			if !deps.Sampling.ReconcileRequired {
				return carried, experiment.NodeSkipped, "", "无外部依赖，跳过对账"
			}
			live, observed := CollectLiveFacts(deps.Sampling.DependencyObserver)
			rc := ReconcileDependencies(ReconcileInput{
				Expected:          deps.Sampling.ExpectedDependencies,
				ExpectedVersions:  deps.Sampling.ExpectedVersions,
				Live:              live,
				DiscoveryBaseline: deps.Sampling.DiscoveryBaseline,
				Observed:          observed,
				AllowUnobserved:   deps.Sampling.AllowUnobservedDeps,
			})
			carried.Reconcile = &rc
			switch rc.Status {
			case ReconcilePassed:
				return carried, experiment.NodePassed, "", rc.Reason
			case ReconcileSkipped:
				return carried, experiment.NodeSkipped, "", rc.Reason
			case ReconcileDrifted:
				// 能跑，但可比性受损 —— 判 PASSED 并附机器码。
				// 编排器会把该码记进 AttemptContext 的限定条件（codex B2）。
				return carried, experiment.NodePassed, "DEPENDENCY_DRIFTED", rc.Reason
			case ReconcileUnobserved:
				// 无法观测但策略允许继续 —— 判 PASSED 并标资格受限。
				// 与 DRIFTED 用不同机器码：一个是「条件变了」，
				// 一个是「没核对过」，排障方向完全不同。
				return carried, experiment.NodePassed, "DEPENDENCY_UNOBSERVED", rc.Reason
			default:
				// BLOCKED：依赖不可用是环境问题，可重试
				return carried, experiment.NodeBlocked, "DEPENDENCY_BLOCKED", rc.Reason
			}

		case experiment.NodeCheckWorkPoint:
			// 节点 15：有效工作点判定（④-5d）。
			//
			// 需要「有效吞吐」与「目标工作点」两侧事实：
			// 前者来自采集，后者来自契约。缺任一侧都不能假装判过。
			if deps.Sampling.TargetWorkPoint <= 0 {
				return carried, experiment.NodeSkipped, "", "未声明目标工作点，跳过"
			}
			ok, actual := deps.Sampling.WorkPointEvaluator(deps.Sampling.TargetWorkPoint, carried.Samples)
			if !ok {
				return carried, experiment.NodeFailed, "WORKPOINT_NOT_REACHED",
					fmt.Sprintf("有效工作点未达目标 %.2f（实际 %.2f）：负载没有把程序压到目标区间",
						deps.Sampling.TargetWorkPoint, actual)
			}
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeRepeatOrSupplement:
			// 节点 16：判断是否需要补采样。
			//
			// 本节点只**判断**，不执行回跳 —— 回跳由编排器的
			// Transition 表达（节点返回 JumpTo）。这样「判断」与
			// 「控制流」分离：判断逻辑可单测，执行由编排器统一管。
			if carried.Selection == nil {
				return carried, experiment.NodeBlocked, "SELECTION_MISSING",
					"缺样本选择结果，无法判断是否需补采样"
			}
			if carried.Selection.Verdict(experiment.MinRepeats) == experiment.StatsUsable {
				return carried, experiment.NodePassed, "", "样本充足，无需补采样"
			}
			return carried, experiment.NodePassed, "NEEDS_SUPPLEMENT",
				carried.Selection.SupplementReason(experiment.MinRepeats)

		case experiment.NodeVerifyCorrectness:
			// 节点 14：正确性验证（含五次同输入一致性）。
			//
			// 复用 adapter.ValidateCorrectness（benchmark.Engine 已用它做
			// run 前后校验），只补引擎没做的「多次一致性」。
			out := ValidateCorrectnessRuns(deps.Sampling.Correctness)
			carried.Correctness = &out
			switch out.Status {
			case CorrectnessPassed:
				return carried, experiment.NodePassed, "", out.Reason
			case CorrectnessBlocked:
				// 环境问题：BLOCKED 而非 FAILED —— 判 FAILED 会淘汰正常候选
				return carried, experiment.NodeBlocked, "CORRECTNESS_UNAVAILABLE", out.Reason
			default:
				return carried, experiment.NodeFailed, "CORRECTNESS_FAILED", out.Reason
			}

		default:
			// 未实现：如实 BLOCKED，不伪造 PASSED
			return carried, experiment.NodeBlocked, "NOT_IMPLEMENTED",
				"节点 " + string(code) + " 尚未实现"
		}
	}
}

// warmupScopeOf 把预热的失败信号映射成影响范围。
//
// 判定依据是**失败发生在哪个阶段**：
//
//	预热第一轮就失败，后续轮次未受影响 ⇒ FIRST_ROUND
//	  典型：首轮连接建立慢、首轮 JIT 编译超时
//	预热失败且原因指向「程序不稳定 / 环境抖动」⇒ ALL
//	  典型：预热时进程崩溃、依赖间歇不可达
//	其余（无法判断）⇒ UNKNOWN（按 ALL 处理但标明）
//
// 保守方向：认不出时按 UNKNOWN（=ALL），因为「把受污染样本
// 当干净数据」比「少用几个样本」代价大得多。
func warmupScopeOf(w *WarmupOutput) experiment.WarmupScope {
	if w == nil || !w.Degraded {
		return experiment.WarmupScopeAll
	}
	reason := strings.ToLower(w.Reason)
	// 明确指向「整体不稳定」的
	for _, k := range []string{
		"crash", "crashed", "panic", "restart", "flapping",
		"崩溃", "不稳定", "重连", "抖动",
	} {
		if strings.Contains(reason, k) {
			return experiment.WarmupScopeAll
		}
	}
	// 明确指向「只在首轮」的
	for _, k := range []string{
		"first round", "first-round", "initial", "cold",
		"首轮", "第一次", "首次", "冷启动",
	} {
		if strings.Contains(reason, k) {
			return experiment.WarmupScopeFirstRound
		}
	}
	// 认不出 ⇒ 拿不准影响范围
	return experiment.WarmupScopeUnknown
}

// configApplyAndRollback 是节点 7 需要的最小能力组合。
//
// 只声明这两个方法而不是全量 adapter.Adapter：
// 依赖全量接口会迫使测试夹具实现十几个无关方法。
type configApplyAndRollback interface {
	ApplyConfiguration(ctx context.Context, cfg map[string]interface{}) (*adapter.Result, error)
	RollbackConfiguration(ctx context.Context) (*adapter.Result, error)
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

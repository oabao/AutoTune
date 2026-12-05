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
// 用结构体而不是长参数列表：23 个节点将来会用到更多依赖，
// 参数列表每次加一项都要改所有调用点。
type StageDeps struct {
	// RegisterCleanup 把清理动作注册到编排上下文（必填）。
	RegisterCleanup CleanupRegistrar
	// CleanupContext 提供有超时的清理上下文（可选）。
	//
	// 不提供时用 DefaultCleanupTimeout 的无限期-但有上限的
	// context.Background()+Timeout —— 关键是**有上限**：
	// 用纯 context.Background() 时 Stop/rollback 卡住会让
	// 整个实验永久阻塞（codex 评审）。
	CleanupContext func() (context.Context, context.CancelFunc)

	// Materialize 的输入（③-2，节点 5）
	MaterializeInput MaterializeInput
	// MaterializerEnabled 表示是否需要物化候选（纯参数类候选可能不需要）。
	MaterializerEnabled bool

	// Snapshot 的输入（④-4a）
	SnapshotInput ExperimentSnapshotInput
	// Build 的输入（④-4b）
	BuildRequest BuildRequest
	// Builder 是构建器（为 nil 时构建节点判 BLOCKED）。
	Builder Builder
	// Deploy 的输入（④-4d）
	DeployRequest DeployRequest
	// Deployer 是部署适配器（需实现 Start/Stop/HealthCheck）。
	Deployer any
	// ConfigApplier 是配置应用适配器（节点 7）。
	ConfigApplier any
	// RuntimeConfig 是要应用的配置。
	RuntimeConfig map[string]interface{}

	// Warmup 的输入（④-5a）
	WarmupInput WarmupInput
	// Warmer 是预热适配器。
	Warmer any
	// Workload 是冻结的负载（④-5b）
	Workload experiment.WorkloadSnapshot
	// Rounds 是采集轮次。
	Rounds int
	// RequiredMetrics 是必须采到的指标集合。
	RequiredMetrics []string
	// Samples 是采集结果（由实验执行层填入）。
	Samples []experiment.MetricSample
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
	Workload *experiment.WorkloadSnapshot
	Samples  []experiment.MetricSample
}

// NewStageHandler 构造一个按节点分派的 handler。
//
// 未在本 PR 实现的节点返回 BLOCKED + NOT_IMPLEMENTED ——
// 依据项目铁律：**不得伪造成功**。伪造的后果是后续 PR 补实现时
// 从报告上看不出「之前其实没做」。
func NewStageHandler(gctx context.Context, deps StageDeps) experiment.NodeHandler {
	reg := deps.RegisterCleanup
	if reg == nil {
		reg = func(experiment.CleanupFunc) {}
	}
	cleanupCtx := deps.CleanupContext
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
			out, err := MaterializeExperimentSnapshot(deps.SnapshotInput)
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
			if !deps.MaterializerEnabled {
				return carried, experiment.NodeSkipped, "", "本次候选无源码变更，跳过物化"
			}
			out, err := MaterializeCandidate(deps.MaterializeInput)
			if err != nil {
				return carried, experiment.NodeFailed, "MATERIALIZE_FAILED", err.Error()
			}
			_ = out
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeBuildOrFetchArtifact:
			if deps.Builder == nil {
				return carried, experiment.NodeBlocked, "BUILDER_MISSING",
					"未配置构建器"
			}
			out, err := ExecuteBuild(gctx, deps.BuildRequest, deps.Builder)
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
			applier, ok := deps.ConfigApplier.(configApplyAndRollback)
			if !ok {
				// 没有配置应用能力：纯参数化的程序可能不需要 apply。
				// 如实 SKIPPED，不判失败。
				return carried, experiment.NodeSkipped, "", "适配器无配置应用能力，跳过"
			}
			if _, err := applier.ApplyConfiguration(gctx, deps.RuntimeConfig); err != nil {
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
				rep := ApplyRunRollback(ctx2, r, deps.RuntimeConfig)
				if !rep.Succeeded {
					return fmt.Errorf("回滚未成功：%s", rep.Reason)
				}
				return nil
			})
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeDeployComponents:
			if deps.DeployRequest.Lifecycle == adapter.LifecycleModeNone {
				// 无长驻组件：如实跳过，不算失败
				out := DeployOutput{Skipped: true, SkippedReadiness: true}
				carried.Deploy = &out
				return carried, experiment.NodeSkipped, "", "生命周期模式 NONE，无需部署"
			}
			out, run, err := DeployAndWait(gctx, deps.Deployer, deps.DeployRequest)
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
			out, err := RunWarmup(gctx, deps.Warmer, deps.WarmupInput)
			carried.Warmup = &out
			if err != nil {
				return carried, experiment.NodeFailed, "WARMUP_BLOCKED", err.Error()
			}
			return carried, experiment.NodePassed, "", out.Reason

		case experiment.NodeRunWorkload:
			// 采集轮次校验：低于下限只能报错（不能压到下限，
			// 否则「配置 1 轮」的实验悄悄变成 3 轮，报告里写的是 1 轮）。
			if _, err := experiment.ValidateRepeatCount(deps.Rounds); err != nil {
				return carried, experiment.NodeFailed, "INVALID_REPEATS", err.Error()
			}
			if _, err := deps.Workload.Fingerprint(); err != nil {
				return carried, experiment.NodeFailed, "INVALID_WORKLOAD", err.Error()
			}
			ws := deps.Workload
			carried.Workload = &ws
			return carried, experiment.NodePassed, "", ""

		case experiment.NodeCollectMetrics:
			if carried.Warmup == nil {
				return carried, experiment.NodeBlocked, "WARMUP_MISSING",
					"缺预热结果，无法确定样本是否可信"
			}
			// 采集结果有两个来源：
			//   ① deps.Samples —— 执行层（worker）跑完工作负载后填入
			//   ② carried.Samples —— 上游节点显式传入（如补充采样节点）
			// 两者都为空才算「没采到」。只看 carried 会让
			// 执行层填的结果被忽略 —— 表现为「明明跑了却报没采到」。
			samples := carried.Samples
			if len(samples) == 0 {
				samples = deps.Samples
			}
			carried.Samples = samples
			if len(samples) == 0 {
				// 「成功但指标为空」会让统计层判 INCONCLUSIVE，
				// 真实原因是根本没采到数据。
				return carried, experiment.NodeFailed, "NO_SAMPLES", "未采到任何样本"
			}
			usable := experiment.UsableSamples(samples)
			if len(usable) == 0 {
				// 与「样本不足」区分：全部作废要看原因，不是补采样
				return carried, experiment.NodeFailed, "ALL_SAMPLES_UNUSABLE",
					"所有样本都被标记为不可用"
			}
			// 逐轮检查，不只看第 1 轮（codex 评审指出的真实缺陷：
			// 「第 1 轮完整、第 2 轮缺 throughput」会照样通过，
			// 而统计层随后会把缺指标的样本混进计算）。
			if gaps := experiment.SampleMetricGaps(deps.RequiredMetrics, usable); len(gaps) > 0 {
				msgs := make([]string, 0, len(gaps))
				for _, g := range gaps {
					msgs = append(msgs, g.String())
				}
				return carried, experiment.NodeFailed, "INCOMPLETE_METRICS",
					fmt.Sprintf("样本指标不完整（%s）：无法与其它候选对比", strings.Join(msgs, "；"))
			}
			// 按指标分别计数：某指标的有效样本数低于最低要求时，
			// 那个指标的统计结论不成立 —— 即使总样本数够。
			counts := experiment.MetricSampleCount(deps.RequiredMetrics, usable)
			for _, name := range deps.RequiredMetrics {
				if counts[name] < experiment.MinRepeats {
					return carried, experiment.NodeFailed, "INSUFFICIENT_SAMPLES",
						fmt.Sprintf("指标 %s 只有 %d 个有效样本（最低 %d）：该指标的统计结论不成立",
							name, counts[name], experiment.MinRepeats)
				}
			}
			// 预热降级时统一标记，让下游能分层或告警
			if carried.Warmup.Degraded {
				carried.Samples = experiment.MarkWarmupDegraded(usable, carried.Warmup.Reason)
			}
			return carried, experiment.NodePassed, "", ""

		default:
			// 未实现：如实 BLOCKED，不伪造 PASSED
			return carried, experiment.NodeBlocked, "NOT_IMPLEMENTED",
				"节点 " + string(code) + " 尚未实现"
		}
	}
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

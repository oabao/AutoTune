package controlplane

import (
	"context"
	"fmt"
	"strings"

	"rsi-platform/internal/experiment"
)

// 本文件实现「预热 / 工作负载 / 采集 / 对账（节点 10 / 11 / 12 / 13）」的节点逻辑（④-6 从 stage_handler.go 抽出）。
//
// 拆分原因：原文件 557 行、13 个 case，codex 报告 05 指出
// 「handler switch 从 13 case 涨到 16 case，**必须在 ④-6 拆**」。
//
// 拆法保持简单：**switch 留在 stage_handler.go 作为索引**（一眼看到
// 全部节点），但每个 case 的实现搬到这里成独立函数。这样：
//
//	· 读一个节点的逻辑不必跨过三百行无关代码
//	· 新增节点时只需在 switch 加一行 + 在本文件加一个函数
//	· 分组只看得出「哪几个节点属同一阶段」，不影响编译期约束
//
// 刻意不引入「节点注册表 + init()」那种动态机制：
// 它会让「某个节点由谁处理」在运行期才能确定，
// 而静态 switch 在编译期就能发现「漏了/重了」。

// nodeWarmup 处理节点 experiment.NodeWarmup。
func nodeWarmup(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
			out, err := RunWarmup(gctx, deps.Sampling.Warmer, deps.Sampling.WarmupInput)
			carried.Warmup = &out
			if err != nil {
				return carried, experiment.NodeFailed, "WARMUP_BLOCKED", err.Error()
			}
			return carried, experiment.NodePassed, "", out.Reason
}

// nodeRunWorkload 处理节点 experiment.NodeRunWorkload。
func nodeRunWorkload(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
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
}

// nodeCollectMetrics 处理节点 experiment.NodeCollectMetrics。
func nodeCollectMetrics(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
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
			// ScopeNote 要同时说明「归一的后果」与「判定的依据」（F12）。
			// 只说「未知」不够：报告要能看出是**上游没给结构化信号**，
			// 而不是平台随便选了个保守值。
			carried.ScopeNote = joinScopeNote(warmupScopeNoteOf(carried.Warmup), prep.ScopeNote)
			samples = prep.Samples
			sel := prep.Selection

			if len(sel.Primary) == 0 && sel.UnusableExcluded == len(samples) {
				// 全部不可用：要看崩溃/校验失败的原因，不是补采样
				return carried, experiment.NodeFailed, "ALL_SAMPLES_UNUSABLE",
					"所有样本都被标记为不可用"
			}
			if sel.Verdict(experiment.MinRepeats) != experiment.StatsUsable {
				// 样本不足 ⇒ 判 **PASSED + NEEDS_SUPPLEMENT**，不是 FAILED。
				//
				// 这里改过一次（④-6）。判 FAILED 时流水线在节点 12 就停住，
				// **根本走不到节点 16** —— 于是「补采样」这个能力
				// 在结构上永远无法触发。codex 说的「节点 16 不能真正
				// 驱动 Jump」，根因就在这里。
				//
				// 语义上也该是 PASSED：采集本身**成功了**，只是样本不够。
				// 「采集失败」与「采集成功但样本不足」是两件事，
				// 后者需要补采样而不是报错。
				return carried, experiment.NodePassed, "NEEDS_SUPPLEMENT",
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
}

// nodeReconcileDependencies 处理节点 experiment.NodeReconcileDependencies。
func nodeReconcileDependencies(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
			// 节点 13：依赖/数据流对账（④-5d）。
			//
			// 事实来源是**执行期采集**（DependencyObserver），
			// 不是 ①-A 的 Discovery —— codex E1：
			// 「Discovery 只提供静态基线」。接入时的观测到执行时
			// 可能已过去几天，依赖下线/换版都可能发生。
			if !deps.Reconcile.Required {
				return carried, experiment.NodeSkipped, "", "无外部依赖，跳过对账"
			}
			live, observed := CollectLiveFacts(deps.Reconcile.Observer)
			rc := ReconcileDependencies(ReconcileInput{
				Expected:          deps.Reconcile.Expected,
				ExpectedVersions:  deps.Reconcile.ExpectedVersions,
				Live:              live,
				DiscoveryBaseline: deps.Reconcile.DiscoveryBaseline,
				Observed:          observed,
				AllowUnobserved:   deps.Reconcile.AllowUnobserved,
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
}


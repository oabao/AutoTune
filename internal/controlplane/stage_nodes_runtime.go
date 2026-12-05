package controlplane

import (
	"context"
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件实现「配置 / 部署 / 就绪（节点 7 / 8 / 9）」的节点逻辑（④-6 从 stage_handler.go 抽出）。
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

// nodeApplyRuntimeChange 处理节点 experiment.NodeApplyRuntimeChange。
func nodeApplyRuntimeChange(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (any, experiment.NodeStatus, string, string) {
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
}

// nodeDeployComponents 处理节点 experiment.NodeDeployComponents。
func nodeDeployComponents(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (any, experiment.NodeStatus, string, string) {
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
}

// nodeCheckReady 处理节点 experiment.NodeCheckReady。
func nodeCheckReady(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (any, experiment.NodeStatus, string, string) {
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
}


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
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	// 先判能力，再判所有权。
	//
	// 顺序不能反：适配器**根本没有** apply 能力时（纯参数化程序），
	// 不存在「谁来 apply」的问题，也就无所谓所有权声明 ——
	// 如实 SKIPPED 即可。先判所有权会把这类程序误判成 BLOCKED，
	// 等于用一条为「双层所有权」设的规则去惩罚一个不相干的情形。
	applier, hasApplier := deps.Runtime.Applier.(configApplyAndRollback)
	if !hasApplier {
		return carried, experiment.NodeSkipped, "", "适配器无配置应用能力，跳过"
	}

	// 节点 7：应用配置与运行时变更。
	//
	// 所有权归属由 deps.Runtime.ApplyOwnedBy **显式声明**（backlog B2）：
	//
	//	ApplyOwnerExecutionLayer —— worker.Execute 会在同一次执行内
	//	  apply → run → rollback，本节点只校验配置并放行。
	//	ApplyOwnerNode —— 纯进程内路径，没有执行层接管，本节点自己
	//	  apply 并注册回滚清理（④-4c 的 ApplyRunRollback 接管）。
	//	ApplyOwnerUndeclared —— 判 BLOCKED。零值不得默认成「节点自持」，
	//	  否则新增调用点忘声明就静默回到双层所有权。
	switch deps.Runtime.ApplyOwnedBy {
	case ApplyOwnerExecutionLayer:
		// 执行层拥有 apply/rollback：这里不碰适配器。
		return carried, experiment.NodePassed, "", ""

	case ApplyOwnerNode:
		// 必须**同时**看 error 与 Result.Status：适配器把「候选配置不合法」表达成
		// (StatusFailed, nil)（SDK 约定，见 adapter.NewFailedResult）。只判 err 会把
		// 「参数被拒绝」当成「应用成功」，节点继续按默认配置往下跑 —— 指标等于基线，
		// 却被记成这个候选的结果（N46 的假结论链）。
		// N14：apply 也走目标上下文（原先只带 Configuration，丢了 WorkDir/ProgramID）。
		// 适配器要按 WorkDir 找工程文件、按 TaskID 打 serve 容器标签 —— 空目录会让
		// 它们静默退化成「什么都没找到」，而那看起来像程序本身的问题。
		applyCtx := adapter.CloneContextForRollback(deps.Runtime.Target)
		applyCtx.Configuration = deps.Runtime.Config
		applied, applyErr := applier.ApplyConfiguration(applyCtx, deps.Runtime.Config)
		if applyErr != nil || (applied != nil && applied.Status != adapter.StatusSuccess) {
			err := applyErr
			if err == nil {
				err = fmt.Errorf("%s", applied.Error)
			}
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
			rep := ApplyRunRollback(ctx2, r, deps.Runtime.Target, deps.Runtime.Config)
			if !rep.Succeeded {
				return fmt.Errorf("回滚未成功：%s", rep.Reason)
			}
			return nil
		})
		return carried, experiment.NodePassed, "", ""

	default:
		// 未声明所有权：不做任何 apply，如实 BLOCKED。
		return carried, experiment.NodeBlocked, "APPLY_OWNER_UNDECLARED",
			"未声明 apply/rollback 所有权（RuntimeDeps.ApplyOwnedBy），拒绝执行以免双层 apply"
	}
}

// nodeDeployComponents 处理节点 experiment.NodeDeployComponents。
func nodeDeployComponents(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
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

// nodeProjectReadiness 处理节点 experiment.NodeProjectReadiness。
func nodeProjectReadiness(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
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

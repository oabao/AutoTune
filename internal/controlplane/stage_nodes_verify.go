package controlplane

import (
	"context"
	"fmt"

	"rsi-platform/internal/experiment"
)

// 本文件实现「工作点 / 补采样 / 正确性（节点 15 / 16 / 14）」的节点逻辑（④-6 从 stage_handler.go 抽出）。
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

// nodeCheckWorkPoint 处理节点 experiment.NodeCheckWorkPoint。
func nodeCheckWorkPoint(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (any, experiment.NodeStatus, string, string) {
			// 节点 15：有效工作点判定（④-5d）。
			//
			// 需要「有效吞吐」与「目标工作点」两侧事实：
			// 前者来自采集，后者来自契约。缺任一侧都不能假装判过。
			if deps.Verify.TargetWorkPoint <= 0 {
				return carried, experiment.NodeSkipped, "", "未声明目标工作点，跳过"
			}
			ok, actual := deps.Verify.WorkPointEvaluator(deps.Verify.TargetWorkPoint, carried.Samples)
			if !ok {
				return carried, experiment.NodeFailed, "WORKPOINT_NOT_REACHED",
					fmt.Sprintf("有效工作点未达目标 %.2f（实际 %.2f）：负载没有把程序压到目标区间",
						deps.Verify.TargetWorkPoint, actual)
			}
			return carried, experiment.NodePassed, "", ""
}

// nodeRepeatOrSupplement 处理节点 experiment.NodeRepeatOrSupplement。
func nodeRepeatOrSupplement(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (any, experiment.NodeStatus, string, string) {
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
}

// nodeVerifyCorrectness 处理节点 experiment.NodeVerifyCorrectness。
func nodeVerifyCorrectness(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (any, experiment.NodeStatus, string, string) {
			// 节点 14：正确性验证（含五次同输入一致性）。
			//
			// 复用 adapter.ValidateCorrectness（benchmark.Engine 已用它做
			// run 前后校验），只补引擎没做的「多次一致性」。
			out := ValidateCorrectnessRuns(deps.Verify.Correctness)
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
}


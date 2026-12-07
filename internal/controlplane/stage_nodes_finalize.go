package controlplane

import (
	"context"

	"rsi-platform/internal/experiment"
)

// 本文件实现「收尾类」节点（④-7b）：
//
//	节点 17 generate_conclusion        —— 汇总执行事实
//	节点 20 cleanup_and_restore        —— 声明清理由编排器托管
//	节点 21 verify_rollback            —— 读取回滚报告做判定
//
// 三者共同的设计约束是**不重复已有能力**（codex 第七轮评审确立）：
//
//	· 节点 17 不重算双收益/Pareto —— ③ 的 candidate_round_eval 已经算过。
//	  重复计算的后果不是「多做了点事」，而是**同一事实两个来源**：
//	  两者一旦不一致，报告里就出现自相矛盾的数字。
//	· 节点 20 不执行清理 —— RunPipeline 的 defer 是唯一入口（panic 也覆盖）。
//	· 节点 21 不重新核验 —— 核验已在 ApplyRunRollback 内部完成。

// nodeGenerateConclusion 处理节点 experiment.NodeGenerateConclusion。
//
// 唯一职责：把本次尝试的 23 节点执行事实汇总成一个可落库的结论对象。
//
// 不做的事（刻意）：
//
//	· 不算收益。③ 的 candidate_round_eval 已给出双收益与 Pareto。
//	· 不判「实验成功」。成功与否由编排器终态表达，本节点只汇总事实。
//	· 不补全未执行的节点。未执行就是没执行，伪造 PENDING 占位
//	  会让下游以为它们存在过。
func nodeGenerateConclusion(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	ctx := deps.Orchestration.Attempt
	if ctx == nil {
		// 没有编排上下文就拿不到任何节点事实。此时返回 PASSED + 空结论
		// 等于宣称「0 个节点全部成功」—— 这正是最危险的假绿。
		return carried, experiment.NodeBlocked, "ATTEMPT_CONTEXT_MISSING",
			"缺编排上下文，无法汇总节点执行事实"
	}

	nodes := ctx.AllResults()
	concl := &ConclusionOutput{
		Nodes:     nodes,
		NodeCount: len(nodes),
	}
	for _, n := range nodes {
		if n.Status == experiment.NodeFailed || n.Status == experiment.NodeBlocked {
			concl.Failures = append(concl.Failures, n)
		}
	}
	carried.Conclusion = concl
	return carried, experiment.NodePassed, "", ""
}

// nodeCleanupAndRestore 处理节点 experiment.NodeCleanupAndRestore。
//
// 唯一职责：在节点序列里**显式占位**，声明「清理责任已由编排器接管」。
//
// 为什么需要这个空节点（而不是干脆从 23 节点里删掉）：
//
//	① 23 个 node_code 是数据契约（experiment_node_runs 的唯一键），
//	   删掉就是数据不兼容；
//	② 报告需要一条记录说明「清理这一环被考虑过」，而不是沉默跳过；
//	③ 将来若改成「节点内清理」，改的是这一个函数的实现，
//	   调用方与协议都不动。
//
// 为什么不在这里执行清理：
//
//	RunPipeline 用 defer 调 RunCleanups —— 那是**唯一**能覆盖 panic
//	的入口。在节点里再执行一次：
//	  · panic 时仍要靠 defer，节点里那次会被跳过（两套机制不一致）
//	  · 非 panic 时清理跑两遍，RestoredFiles 被二次报告，
//	    审计无法区分「恢复了一次」与「恢复链被打断后重来」
//
// 注意 `RollbackConfig` 本身有幂等契约（adapter/rollback.go:32-34），
// 所以重复执行不会报错 —— 正因为不会报错，重复才是**静默**的，
// 更应该从结构上杜绝而不是靠幂等兜底。
func nodeCleanupAndRestore(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	return carried, experiment.NodePassed, "CLEANUP_DELEGATED",
		"清理由编排器 defer 统一执行（本节点只登记托管声明）"
}

// nodeVerifyRollback 处理节点 experiment.NodeVerifyRollback。
//
// 唯一职责：**读取**回滚报告，把「环境是否已恢复」翻译成节点状态。
//
// 不重新核验：ApplyRunRollback 内部已按能力分支核验过
// （有核验能力→Verified / 显式声明无变更→VerifiedNoop / 都没有→不可评价）。
// 再核验一次会产生第二个事实来源，两者不一致时报告自相矛盾。
func nodeVerifyRollback(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	rep := deps.Orchestration.LastRollback
	if rep == nil {
		// 没有报告就无从判断环境是否已恢复。判 PASSED 等于替适配器担保。
		return carried, experiment.NodeBlocked, "ROLLBACK_REPORT_MISSING",
			"缺回滚报告，无法判定环境是否已恢复"
	}

	// 判定表（顺序即优先级，不可交换）：
	//
	//	未尝试         ⇒ SKIPPED    适配器无回滚能力是能力声明，不是故障
	//	尝试且失败     ⇒ FAILED     环境可能仍是候选状态
	//	成功但未核验   ⇒ BLOCKED    不知道恢复没恢复，不猜
	//	成功且核验通过 ⇒ PASSED
	//
	// 「成功但未核验」判 BLOCKED 而不是 PASSED，依据 §7.1：
	// 设计要求的是「回滚成功且**状态核对通过**」，
	// 不是「回滚函数返回 nil」。
	if !rep.Attempted {
		return carried, experiment.NodeSkipped, "", "适配器无回滚能力，无需核验"
	}
	if !rep.Succeeded {
		return carried, experiment.NodeFailed, "ROLLBACK_FAILED", rep.Reason
	}
	if !rep.Verified && !rep.VerifiedNoop {
		return carried, experiment.NodeBlocked, "ROLLBACK_UNVERIFIED",
			"回滚已执行但未经状态核对，不判定为已恢复：" + rep.Reason
	}
	return carried, experiment.NodePassed, "", rep.Reason
}

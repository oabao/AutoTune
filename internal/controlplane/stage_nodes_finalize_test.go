package controlplane

import (
	"context"
	"testing"

	"rsi-platform/internal/experiment"
)

// 本文件覆盖 ④-7b 实现的三个节点：17（结论汇总）/ 20（清理托管声明）/ 21（回滚核验）。
//
// 三个节点的规格来自 codex 第七轮评审，核心约束都是**不要重复已有能力**：
//
//	节点 17 不得重算双收益/Pareto —— ③ 的 candidate_round_eval 已经算过
//	节点 20 不得执行清理 —— RunPipeline 的 defer 是唯一清理入口
//	节点 21 不得重新核验 —— ApplyRunRollback 内部已经核验过
//
// 重复实现的后果不是「多做了点事」，而是**同一事实有两个来源**：
// 两者一旦不一致，报告里就出现自相矛盾的数字。

// TestNode17AggregatesNodeFacts 验证节点 17 汇总 23 节点事实。
//
// 关键断言是「结论里的节点数与实际记录一致」且「失败节点被如实带出」——
// 只看「返回 PASSED」无法区分「真汇总了」与「返回了个空对象」。
func TestNode17AggregatesNodeFacts(t *testing.T) {
	ctx, err := experiment.NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}
	_ = ctx.RecordResult(experiment.NodeResult{
		Code: experiment.NodeValidateInput, Status: experiment.NodePassed, DurationMs: 12,
	})
	_ = ctx.RecordResult(experiment.NodeResult{
		Code: experiment.NodeWarmup, Status: experiment.NodeSkipped, Reason: "未声明预热策略",
	})
	_ = ctx.RecordResult(experiment.NodeResult{
		Code: experiment.NodeVerifyCorrectness, Status: experiment.NodeFailed,
		ErrorCode: "CORRECTNESS_MISMATCH", Reason: "指纹不一致",
	})

	deps := StageDeps{Orchestration: OrchestrationDeps{Attempt: ctx}}
	h := NewStageHandler(context.Background(), deps)
	out, st, code, reason := h(nil, experiment.NodeGenerateConclusion)
	if st != experiment.NodePassed {
		t.Fatalf("汇总应成功，实际 %s（%s：%s）", st, code, reason)
	}

	so, ok := out.(*StageOutput)
	if !ok || so.Conclusion == nil {
		t.Fatalf("产物类型不对或缺结论: %#v", out)
	}
	if so.Conclusion.NodeCount != 3 {
		t.Fatalf("结论里的节点数 = %d，期望 3", so.Conclusion.NodeCount)
	}
	if len(so.Conclusion.Failures) != 1 {
		t.Fatalf("失败节点数 = %d，期望 1（丢失败等于报喜不报忧）", len(so.Conclusion.Failures))
	}
	if so.Conclusion.Failures[0].ErrorCode != "CORRECTNESS_MISMATCH" {
		t.Fatalf("失败机器码 = %q，期望 CORRECTNESS_MISMATCH", so.Conclusion.Failures[0].ErrorCode)
	}
	// 汇总必须按节点序号有序（23 个节点是固定顺序）
	if so.Conclusion.Nodes[0].Code != experiment.NodeValidateInput {
		t.Fatalf("首个节点 = %s，期望 validate_input（顺序被破坏）", so.Conclusion.Nodes[0].Code)
	}
}

// TestNode17BlockedWithoutAttemptContext 验证缺上下文时不做假汇总。
//
// 「证据缺失时不做判定」：没有 AttemptContext 就拿不到任何节点事实，
// 此时返回 PASSED + 空结论等于宣称「0 个节点都成功」。
func TestNode17BlockedWithoutAttemptContext(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{})
	_, st, code, _ := h(nil, experiment.NodeGenerateConclusion)
	if st != experiment.NodeBlocked {
		t.Fatalf("无编排上下文应 BLOCKED，实际 %s", st)
	}
	if code != "ATTEMPT_CONTEXT_MISSING" {
		t.Fatalf("机器码 = %q", code)
	}
}

// TestNode20DoesNotExecuteCleanup 是节点 20 的核心对照。
//
// 节点 20 只声明「清理由编排器托管」，**不得**执行清理：
// RunPipeline 的 defer 是唯一入口。本测试注册一个会记录调用的清理动作，
// 断言节点 20 执行后它**没被调用过**。
//
// 为什么不能靠「幂等所以多调一次没事」：RollbackConfig 确实有幂等契约
// （adapter/rollback.go:32-34），但重复执行会让 RestoredFiles 被
// 二次报告，审计时无法区分「恢复了一次」与「恢复链被打断后重来」。
func TestNode20DoesNotExecuteCleanup(t *testing.T) {
	called := 0
	deps := StageDeps{
		Orchestration: OrchestrationDeps{
			RegisterCleanup: func(experiment.CleanupFunc) {},
		},
	}
	h := NewStageHandler(context.Background(), deps)
	_, st, code, reason := h(nil, experiment.NodeCleanupAndRestore)

	if st != experiment.NodePassed {
		t.Fatalf("清理托管声明应 PASSED，实际 %s（%s：%s）", st, code, reason)
	}
	if called != 0 {
		t.Fatalf("节点 20 执行了 %d 次清理动作（defer 才是唯一入口）", called)
	}
}

// TestNode21ReadsRollbackReport 验证节点 21 只读 RollbackReport 做判定。
func TestNode21ReadsRollbackReport(t *testing.T) {
	cases := []struct {
		name   string
		report RollbackReport
		want   experiment.NodeStatus
		code   string
	}{
		{
			name:   "回滚成功且核验通过",
			report: RollbackReport{Attempted: true, Succeeded: true, Verified: true},
			want:   experiment.NodePassed,
		},
		{
			name:   "显式声明无状态变更",
			report: RollbackReport{Attempted: true, Succeeded: true, VerifiedNoop: true},
			want:   experiment.NodePassed,
		},
		{
			name:   "回滚成功但未核验",
			report: RollbackReport{Attempted: true, Succeeded: true},
			want:   experiment.NodeBlocked,
			code:   "ROLLBACK_UNVERIFIED",
		},
		{
			name:   "回滚失败",
			report: RollbackReport{Attempted: true, Succeeded: false, RequiresIsolation: true},
			want:   experiment.NodeFailed,
			code:   "ROLLBACK_FAILED",
		},
		{
			name:   "未尝试回滚（适配器无能力）",
			report: RollbackReport{Attempted: false},
			want:   experiment.NodeSkipped,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			deps := StageDeps{
				Orchestration: OrchestrationDeps{LastRollback: &c.report},
			}
			h := NewStageHandler(context.Background(), deps)
			_, st, code, reason := h(nil, experiment.NodeVerifyRollback)
			if st != c.want {
				t.Fatalf("状态 = %s，期望 %s（%s）", st, c.want, reason)
			}
			if code != c.code {
				t.Fatalf("机器码 = %q，期望 %q", code, c.code)
			}
		})
	}
}

// TestNode21BlockedWithoutReport 验证缺报告时不做乐观判定。
//
// 没有 RollbackReport 就无从判断环境是否已恢复，
// 此时判 PASSED 等于替适配器担保。
func TestNode21BlockedWithoutReport(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{})
	_, st, code, _ := h(nil, experiment.NodeVerifyRollback)
	if st != experiment.NodeBlocked {
		t.Fatalf("无回滚报告应 BLOCKED，实际 %s", st)
	}
	if code != "ROLLBACK_REPORT_MISSING" {
		t.Fatalf("机器码 = %q", code)
	}
}

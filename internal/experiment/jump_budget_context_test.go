package experiment

import (
	"context"
	"testing"
)

// 本文件覆盖 backlog N10：JumpBudget 必须挂在 AttemptContext 上，
// 而不是作为 RunPipelineWithTransitions 的外部参数传入。
//
// 为什么这很重要（不只是「参数放哪」）：
//
//	外部传入的预算**不随 Attempt 持久化**。进程重启/断点恢复后，
//	调用方重新 NewJumpBudget(3) —— 预算归零，一个永远补不够样本的
//	候选可以无限回跳。而「无限回跳」正是预算要防的那件事。

// TestJumpBudgetLivesOnAttemptContext 验证预算挂在上下文上。
func TestJumpBudgetLivesOnAttemptContext(t *testing.T) {
	ctx, err := NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}

	b := ctx.JumpBudget()
	if b == nil {
		t.Fatal("AttemptContext 必须自带回跳预算（否则恢复后预算归零）")
	}
	// 同一个 Attempt 反复取必须是同一份预算
	if ctx.JumpBudget() != b {
		t.Fatal("两次取到的预算不是同一个对象：计数会各算各的")
	}
}

// TestJumpBudgetSurvivesAcrossPipelineRuns 是本项核心对照。
//
// 模拟「跑到一半停下、再用同一个 AttemptContext 继续」：
// 第一次跑用掉预算，第二次必须**接着算**，而不是重新满额。
//
// 这个断言专门区分「挂在上下文上」与「每次新建」：
// 后者在两次 run 中都能拿到满额预算，测试会红。
func TestJumpBudgetSurvivesAcrossPipelineRuns(t *testing.T) {
	ctx, err := NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}

	// 第一轮：把预算用光
	for i := 0; i < DefaultMaxJumps; i++ {
		if !ctx.JumpBudget().Consume(NodeRunWorkload) {
			t.Fatalf("第 %d 次消费应成功", i+1)
		}
	}
	if ctx.JumpBudget().Consume(NodeRunWorkload) {
		t.Fatal("预算已用尽却仍允许回跳")
	}

	// 模拟重启后继续：仍是同一个 AttemptContext
	used := ctx.JumpBudget().TotalJumps()
	if used != DefaultMaxJumps {
		t.Fatalf("累计回跳 = %d，期望 %d（预算没有随上下文保持）", used, DefaultMaxJumps)
	}
	if ctx.JumpBudget().Consume(NodeRunWorkload) {
		t.Fatal("恢复后又拿到了满额预算：一个补不够样本的候选可以无限回跳")
	}
}

// TestJumpBudgetPerTargetIndependent 是对照组：
// 按目标节点分别计数，一处用尽不该堵死另一处。
func TestJumpBudgetPerTargetIndependent(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	b := ctx.JumpBudget()

	for i := 0; i < DefaultMaxJumps; i++ {
		if !b.Consume(NodeRunWorkload) {
			t.Fatalf("第 %d 次应成功", i+1)
		}
	}
	if b.Consume(NodeRunWorkload) {
		t.Fatal("节点 11 的预算应已用尽")
	}
	// 另一个目标点仍应有预算
	if !b.Consume(NodeRepeatOrSupplement) {
		t.Fatal("节点 16 的预算被节点 11 用尽连带堵死（应按目标分别计数）")
	}
}

// TestPipelineUsesContextBudget 验证管线用的是上下文里的那份预算。
//
// 通过一个会持续要求回跳的 handler，断言管线在预算用尽后停下，
// 且**累计回跳次数不超过 DefaultMaxJumps**。
func TestPipelineUsesContextBudget(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	// 前 15 个节点预置完成，只留 16 要求回跳
	for _, c := range AllNodeCodes()[:15] {
		_ = ctx.RecordResult(NodeResult{Code: c, Status: NodePassed})
	}

	h := func(input Artifact, code NodeCode) (Artifact, NodeStatus, string, string, Transition) {
		switch code {
		case NodeRunWorkload:
			ctx.IncExecCount(code)
			return input, NodePassed, "", "", Transition{Kind: TransitionContinue}
		case NodeRepeatOrSupplement:
			// 永远要求回跳。
			//
			// **不在这里调 Consume**：预算消耗点必须唯一（只有管线）。
			// 早先这一版在 handler 里自己 Consume 一次、管线再 Consume
			// 一次，于是「预算记录 3 次、实际回跳 2 次」——
			// 两个计数脱节，而报告会按预算记录说「补了 3 次」。
			//
			// 业务节点只表达「我要回跳」，能不能跳由管线裁决。
			return input, NodePassed, "", "",
				Transition{Kind: TransitionJump, Target: NodeRunWorkload, Reason: "需要补采样"}
		}
		return input, NodePassed, "", "", Transition{Kind: TransitionContinue}
	}

	err := RunPipelineWithTransitions(ctx, nil, h, nil)

	// 「实际回跳了几次」的唯一真相是预算的计数 ——
	// 业务侧的「请求次数」会被拒绝，不能当实际次数用。
	used := ctx.JumpBudget().TotalJumps()
	if used > DefaultMaxJumps {
		t.Fatalf("实际回跳 %d 次，超过预算 %d（预算没生效 → 可能无限循环）", used, DefaultMaxJumps)
	}
	// 必须真的用到了上限，否则「预算生效」这件事没被验到
	// （一个从不回跳的管线也能通过「不超过上限」）
	if used != DefaultMaxJumps {
		t.Fatalf("回跳 %d 次，期望恰好用满 %d 次（否则没验证到预算上限）", used, DefaultMaxJumps)
	}
	// 管线用尽预算后应返回可解释的错误，而不是静默继续
	if err == nil {
		t.Fatal("预算用尽却无错误：管线应报「样本始终无法满足要求」")
	}
	_ = context.Background
}

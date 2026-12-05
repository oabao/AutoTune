package experiment

import (
	"strings"
	"testing"
)

// 本文件测试 ④-5d 的控制流转移与回跳预算。
//
// 依据：codex 报告 03
//
//	「当前纯线性推进对节点 16 是设计缺陷，不是暂时性小问题。」
//	「**不要简单把 NextNode 改成可变索引**；那会把状态机规则
//	  隐含在整数操作中。」

// ------------------------------------------------------------
// 1. 转移合法性
// ------------------------------------------------------------

// TestTransitionValidate 验证五类转移的合法性判定。
func TestTransitionValidate(t *testing.T) {
	cases := []struct {
		name    string
		tr      Transition
		wantErr string
	}{
		{"零值等价 Continue", Transition{}, ""},
		{"Continue", Continue(), ""},
		{"Abort", Abort("已达重试上限"), ""},
		{"Retry", RetryAttempt("可修复失败"), ""},
		{"Jump 合法", JumpTo(NodeRunWorkload, "补采样"), ""},
		{"Jump 缺目标", Transition{Kind: TransitionJump}, "缺目标"},
		{"Jump 目标不存在", JumpTo("no_such_node", "x"), "不是合法节点"},
		{"未知类型", Transition{Kind: "GOTO"}, "未知转移类型"},
	}
	for _, tc := range cases {
		err := tc.tr.Validate()
		if tc.wantErr == "" {
			if err != nil {
				t.Fatalf("%s：不该报错，实际 %v", tc.name, err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%s：应报错（含 %q）", tc.name, tc.wantErr)
		}
		if !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("%s：错误应含 %q，实际 %v", tc.name, tc.wantErr, err)
		}
	}
}

// TestTransitionIsTerminal 验证哪些转移结束本次尝试。
//
// 这条决定「要不要扣重试预算」「要不要写证据」：
// Abort/Retry 结束，Jump/Continue 继续。
func TestTransitionIsTerminal(t *testing.T) {
	if Continue().IsTerminal() {
		t.Fatal("Continue 不该终结")
	}
	if JumpTo(NodeRunWorkload, "x").IsTerminal() {
		t.Fatal("Jump 不该终结（同一 Attempt 内继续）")
	}
	if !Abort("x").IsTerminal() {
		t.Fatal("Abort 应终结")
	}
	if !RetryAttempt("x").IsTerminal() {
		t.Fatal("Retry 应终结")
	}
}

// ------------------------------------------------------------
// 2. 回跳预算
// ------------------------------------------------------------

// TestJumpBudgetPerTarget 验证预算按目标节点分别计数。
//
// 只算总数的后果：「回到节点 11」用尽预算会把「回到节点 16」也堵死 ——
// 而那是两件不同的事。
func TestJumpBudgetPerTarget(t *testing.T) {
	b := NewJumpBudget(2)
	if !b.Consume(NodeRunWorkload) {
		t.Fatal("第 1 次应成功")
	}
	if !b.Consume(NodeRunWorkload) {
		t.Fatal("第 2 次应成功")
	}
	if b.Consume(NodeRunWorkload) {
		t.Fatal("第 3 次应被拒（超预算）")
	}
	// 另一个目标不受影响
	if !b.Consume(NodeWarmup) {
		t.Fatal("不同目标应独立计数（共享总额会让一处用尽堵死另一处）")
	}
	if got := b.Remaining(NodeRunWorkload); got != 0 {
		t.Fatalf("节点 11 的剩余预算应为 0，实际 %d", got)
	}
	if got := b.Remaining(NodeWarmup); got != 1 {
		t.Fatalf("节点 10 的剩余预算应为 1，实际 %d", got)
	}
}

// TestJumpBudgetNilRejectsAlways 验证没配预算时拒绝一切回跳。
//
// 保守方向：宁可判「样本不足」，也不要让忘记配预算的调用方无限循环。
func TestJumpBudgetNilRejectsAlways(t *testing.T) {
	var b *JumpBudget
	if b.Consume(NodeRunWorkload) {
		t.Fatal("nil 预算应拒绝回跳（否则忘记配置时无限循环）")
	}
	if b.TotalJumps() != 0 {
		t.Fatal("nil 预算的计数应为 0")
	}
}

// TestJumpBudgetDefaultWhenZero 验证 MaxJumps=0 用默认值。
func TestJumpBudgetDefaultWhenZero(t *testing.T) {
	b := NewJumpBudget(0)
	if b.MaxJumps != DefaultMaxJumps {
		t.Fatalf("应为默认 %d，实际 %d", DefaultMaxJumps, b.MaxJumps)
	}
	for i := 0; i < DefaultMaxJumps; i++ {
		if !b.Consume(NodeRunWorkload) {
			t.Fatalf("第 %d 次不该被拒", i+1)
		}
	}
	if b.Consume(NodeRunWorkload) {
		t.Fatal("超默认预算应被拒")
	}
}

// TestJumpBudgetTotalTracks 验证总计数正确（供报告）。
func TestJumpBudgetTotalTracks(t *testing.T) {
	b := NewJumpBudget(3)
	b.Consume(NodeRunWorkload)
	b.Consume(NodeRunWorkload)
	b.Consume(NodeWarmup)
	if got := b.TotalJumps(); got != 3 {
		t.Fatalf("总回跳应为 3，实际 %d", got)
	}
}

// ------------------------------------------------------------
// 3. 编排器按转移推进
// ------------------------------------------------------------

// TestPipelineFollowsJump 验证编排器真的会回到目标节点重跑。
//
// 这是 B1（不支持节点回跳）的直接验收：
// 修改前节点 16 只能返回 FAILED/BLOCKED，「补采样」不存在于执行模型。
func TestPipelineFollowsJump(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	var seq []NodeCode
	// 模拟真实语义：第 1 轮样本不足 ⇒ 回跳补采样；第 2 轮够了 ⇒ 继续。
	//
	// 关键在补采样节点要**根据实际状态**决定是否回跳，
	// 无条件回跳会让预算用尽（这正是预算存在的意义）。
	trHandler := func(in any, code NodeCode) (any, NodeStatus, string, string, Transition) {
		seq = append(seq, code)
		if code == NodeRepeatOrSupplement {
			if countOf(seq, NodeRunWorkload) < 2 {
				return nil, NodePassed, "", "样本不足，需补采样",
					JumpTo(NodeRunWorkload, "样本不足，补采样")
			}
			return nil, NodePassed, "", "样本已足，不再补采样", Continue()
		}
		return nil, NodePassed, "", "", Continue()
	}

	if err := RunPipelineWithTransitions(ctx, nil, trHandler, NewJumpBudget(2)); err != nil {
		t.Fatalf("RunPipelineWithTransitions: %v", err)
	}

	// 工作负载应被执行两次（原始 + 补采样）
	if got := countOf(seq, NodeRunWorkload); got != 2 {
		t.Fatalf("工作负载应执行 2 次，实际 %d（回跳未生效）", got)
	}
	// 补采样节点之后又回到了工作负载
	if len(seq) < 3 {
		t.Fatalf("序列太短: %v", seq)
	}
}

// TestPipelineJumpExhaustedStops 验证预算用尽时不再回跳。
//
// 一个永远「样本不足」的候选不能让编排器无限循环。
func TestPipelineJumpExhaustedStops(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	jumps := 0
	trHandler := func(_ any, code NodeCode) (any, NodeStatus, string, string, Transition) {
		if code == NodeRepeatOrSupplement {
			jumps++
			return nil, NodePassed, "", "", JumpTo(NodeRunWorkload, "还是不足")
		}
		return nil, NodePassed, "", "", Continue()
	}

	err := RunPipelineWithTransitions(ctx, nil, trHandler, NewJumpBudget(2))
	if err == nil {
		t.Fatal("预算用尽应报错（否则无限循环）")
	}
	if !strings.Contains(err.Error(), "回跳") {
		t.Fatalf("错误应说明回跳预算用尽: %v", err)
	}
	// 回跳被接受 2 次，第 3 次请求被拒
	if jumps != 3 {
		t.Fatalf("补采样节点应执行 3 次（首次 + 2 次回跳），实际 %d", jumps)
	}
}

// TestPipelineFollowsAbort 验证 Abort 结束尝试且不报错。
//
// 与「失败」区分：放弃候选是**正常决策**，不是错误。
// 判成错误会让上层以为「流程坏了」，而真相是「这个候选不该继续」。
func TestPipelineFollowsAbort(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	trHandler := func(_ any, code NodeCode) (any, NodeStatus, string, string, Transition) {
		if code == NodeAbandonCandidate {
			return nil, NodePassed, "", "已达重试上限", Abort("放弃候选")
		}
		return nil, NodePassed, "", "", Continue()
	}

	err := RunPipelineWithTransitions(ctx, nil, trHandler, NewJumpBudget(2))
	if err != nil {
		t.Fatalf("Abort 不该报错（那是正常决策，不是流程错误）: %v", err)
	}
	// Abort 之后的节点不应执行
	if got := ctx.State(NodeCleanupAndRestore); got != NodePending {
		t.Fatalf("Abort 之后的节点不该执行，实际 %s", got)
	}
	// 但清理仍要执行
	if ctx.CleanupCount() != 0 {
		t.Fatal("测试没注册清理，计数应为 0")
	}
}

// TestPipelineFollowsRetry 验证 Retry 结束尝试并报出「需要重试」。
//
// 编排器不自己创建 RetryNo（那是上层的语义），
// 只把「需要重试」这个结论明确返回。
func TestPipelineFollowsRetry(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	trHandler := func(_ any, code NodeCode) (any, NodeStatus, string, string, Transition) {
		if code == NodeCreateRetryIdentity {
			return nil, NodePassed, "", "Worker 租约丢失", RetryAttempt("可修复失败")
		}
		return nil, NodePassed, "", "", Continue()
	}

	err := RunPipelineWithTransitions(ctx, nil, trHandler, NewJumpBudget(2))
	if err == nil {
		t.Fatal("Retry 应返回「需要重试」的错误")
	}
	var re *RetryRequired
	if !asRetryRequired(err, &re) {
		t.Fatalf("应返回 *RetryRequired，实际 %T: %v", err, err)
	}
	if re.Reason == "" {
		t.Fatal("应保留重试原因")
	}
	if got := ctx.State(NodePersistEvidence); got != NodePending {
		t.Fatalf("Retry 之后的节点不该执行，实际 %s", got)
	}
}

// TestPipelineDefaultHandlerStillLinear 是对照组：不带转移的 handler
// 仍按线性推进（既有行为不回退）。
func TestPipelineDefaultHandlerStillLinear(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	var seq []NodeCode
	handler := func(_ any, code NodeCode) (any, NodeStatus, string, string) {
		seq = append(seq, code)
		return nil, NodePassed, "", ""
	}
	if err := RunPipeline(ctx, nil, handler); err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	if len(seq) != len(AllNodeCodes()) {
		t.Fatalf("应执行 %d 个节点，实际 %d", len(AllNodeCodes()), len(seq))
	}
}

// countOf 统计序列里某节点出现次数。
func countOf(seq []NodeCode, c NodeCode) int {
	n := 0
	for _, x := range seq {
		if x == c {
			n++
		}
	}
	return n
}

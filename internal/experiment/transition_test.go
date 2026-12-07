package experiment

import (
	"errors"
	"fmt"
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
	trHandler := func(in Artifact, code NodeCode) (Artifact, NodeStatus, string, string, Transition) {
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
	trHandler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string, Transition) {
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

	trHandler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string, Transition) {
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

	trHandler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string, Transition) {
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
	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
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

// ============================================================
// 4. RetryRequired 必须能被错误链识别（codex A5：明确 bug）
// ============================================================

// TestAsRetryRequiredFollowsErrorChain 验证能穿透 errors.Join / %w。
//
// 初版用直接类型断言（`err.(*RetryRequired)`），而清理失败时
// 编排器会用 errors.Join 包一层 —— 于是外部调用方识别不出
// 「需要重试」这个结论，把它当成普通故障。
//
// 两者的处置完全不同：
//
//	识别出 RetryRequired ⇒ 消耗重试预算，新建 RetryNo
//	当成普通故障        ⇒ 可能直接终止整个实验
func TestAsRetryRequiredFollowsErrorChain(t *testing.T) {
	base := &RetryRequired{FailedNode: NodeCreateRetryIdentity, Reason: "租约丢失"}

	cases := []struct {
		name string
		err  error
	}{
		{"直接返回", base},
		{"%w 包裹", fmt.Errorf("编排失败：%w", base)},
		{"errors.Join", errorsJoin(base, errNoop)},
		{"双重包裹", fmt.Errorf("外层：%w", fmt.Errorf("内层：%w", base))},
	}
	for _, tc := range cases {
		var got *RetryRequired
		if !asRetryRequired(tc.err, &got) {
			t.Fatalf("%s：识别不出 RetryRequired（会被当成普通故障终止实验）", tc.name)
		}
		if got.Reason != "租约丢失" {
			t.Fatalf("%s：原因丢失: %q", tc.name, got.Reason)
		}
	}

	// 反向：非重试错误不该被误识别
	var got *RetryRequired
	if asRetryRequired(fmt.Errorf("普通错误"), &got) {
		t.Fatal("普通错误被识别成 RetryRequired")
	}
}

// errNoop 是一个占位错误（模拟清理失败被 Join 进来）。
var errNoop = errPlain("cleanup failed")

type errPlain string

func (e errPlain) Error() string { return string(e) }

// errorsJoin 是 errors.Join 的本地别名。
func errorsJoin(errs ...error) error { return errors.Join(errs...) }

// ============================================================
// 5. 成功但带机器码的节点必须把机器码提到 Attempt 层（codex B2）
// ============================================================
//
// 节点 13 在依赖漂移时返回 `PASSED` + `DEPENDENCY_DRIFTED`。
// 但成功分支只看 status，机器码留在 NodeResult 里 —
// 上层拿不到「这次实验条件漂移了」，报告里看不到。

// TestAllowsSuccessCodeRecordedAsQualification 验证成功分支的非空机器码
// 被记进 AttemptContext 的限定条件。
func TestSuccessCodeRecordedAsQualification(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		if code == NodeReconcileDependencies {
			return nil, NodePassed, "DEPENDENCY_DRIFTED", "redis 期望 7.0 实际 6.2"
		}
		return nil, NodePassed, "", ""
	}
	if err := RunPipeline(ctx, nil, handler); err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}

	quals := ctx.Qualifications()
	if len(quals) != 1 {
		t.Fatalf("应记录 1 条限定条件，实际 %d（机器码被静默丢弃）", len(quals))
	}
	if quals[0].Code != "DEPENDENCY_DRIFTED" {
		t.Fatalf("限定条件码不对: %q", quals[0].Code)
	}
	if quals[0].Node != NodeReconcileDependencies {
		t.Fatalf("应记录来源节点，实际 %s", quals[0].Node)
	}
	if quals[0].Reason == "" {
		t.Fatal("应保留原因")
	}
}

// TestSuccessWithoutCodeRecordsNothing 是对照组：无机器码时不记限定。
//
// 没有它，一个「把每个成功节点都记成限定」的实现也能通过上一条 ——
// 而那会让所有实验都「资格受限」。
func TestSuccessWithoutCodeRecordsNothing(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	handler := func(_ Artifact, _ NodeCode) (Artifact, NodeStatus, string, string) {
		return nil, NodePassed, "", ""
	}
	if err := RunPipeline(ctx, nil, handler); err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	if got := ctx.Qualifications(); len(got) != 0 {
		t.Fatalf("无机器码不该记限定，实际 %d 条", len(got))
	}
}

// TestFailureCodeNotRecordedAsQualification 验证失败节点的机器码
// 不记进限定条件（那是失败原因，不是限定）。
func TestFailureCodeNotRecordedAsQualification(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		if code == NodeRunWorkload {
			return nil, NodeFailed, "WORKPOINT_NOT_REACHED", "未达目标"
		}
		return nil, NodePassed, "", ""
	}
	_ = RunPipeline(ctx, nil, handler)
	if got := ctx.Qualifications(); len(got) != 0 {
		t.Fatalf("失败原因不该记成限定条件，实际 %d 条", len(got))
	}
}

// TestQualificationIsIdempotent 验证同一节点同一码只记一次。
//
// 首次变异（去掉去重）没被检出 —— 没有「回跳后重复经过同一节点」
// 的测试。回跳是常态（补采样会重复经过节点 11~16），
// 不去重会让报告里「漂移了 3 次」而实际只漂移了一次。
func TestQualificationIsIdempotent(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	// 同一节点重复返回同一码（模拟回跳重跑）
	for i := 0; i < 3; i++ {
		ctx.AddQualification(Qualification{
			Node: NodeReconcileDependencies, Code: "DEPENDENCY_DRIFTED", Reason: "redis 6.2",
		})
	}
	if got := len(ctx.Qualifications()); got != 1 {
		t.Fatalf("同节点同码应只记 1 条，实际 %d（回跳会让报告显示「漂移多次」）", got)
	}

	// 不同码要分别记
	ctx.AddQualification(Qualification{
		Node: NodeReconcileDependencies, Code: "DEPENDENCY_UNOBSERVED", Reason: "无观测",
	})
	if got := len(ctx.Qualifications()); got != 2 {
		t.Fatalf("不同码应分别记，实际 %d", got)
	}

	// 不同节点同码也要分别记
	ctx.AddQualification(Qualification{
		Node: NodeWarmup, Code: "DEPENDENCY_DRIFTED", Reason: "另一处",
	})
	if got := len(ctx.Qualifications()); got != 3 {
		t.Fatalf("不同节点应分别记，实际 %d", got)
	}
}

// TestHasQualification 验证按码查询。
func TestHasQualification(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	ctx.AddQualification(Qualification{Node: NodeReconcileDependencies, Code: "DEPENDENCY_DRIFTED"})
	if !ctx.HasQualification("DEPENDENCY_DRIFTED") {
		t.Fatal("应查得到")
	}
	if ctx.HasQualification("OTHER") {
		t.Fatal("不该查得到")
	}
}

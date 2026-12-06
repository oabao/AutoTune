package controlplane

// N7 缺陷复现（先红后修）。
//
// 缺陷本体：`VerifyDeps.WorkPointEvaluator` 在生产代码里**从未被注入**，
// 而 `nodeCheckWorkPoint` 直接调用它：
//
//	stage_nodes_verify.go:38
//	ok, actual := deps.Verify.WorkPointEvaluator(deps.Verify.TargetWorkPoint, ...)
//
// 因此「契约声明了目标工作点」+「没有注入判定器」⇒ **nil 指针 panic**。
//
// 这不是「判定不够准」，是「声明了目标工作点就崩」。
//
// 正确语义：缺判定器是**能力缺失**，不是候选的错，也不是可以假装通过的场景
// ⇒ NodeBlocked + 稳定原因码 WORKPOINT_EVALUATOR_MISSING。

import (
	"context"
	"testing"

	"rsi-platform/internal/experiment"
)

// TestN7ReproMissingEvaluatorMustBlockNotPanic 是缺陷复现的**主断言**。
//
// 修复前：panic（nil 函数调用）。
// 修复后：NodeBlocked + WORKPOINT_EVALUATOR_MISSING + 原因里说清缺什么。
func TestN7ReproMissingEvaluatorMustBlockNotPanic(t *testing.T) {
	carried := &StageOutput{}
	deps := StageDeps{
		Verify: VerifyDeps{
			TargetWorkPoint:    100,
			WorkPointEvaluator: nil, // 生产现状
		},
	}

	var st experiment.NodeStatus
	var code, reason string
	func() {
		// 捕获 panic 并转成明确失败：panic 本身就是缺陷的可观测形态。
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("声明目标工作点 + 未注入 evaluator ⇒ panic(%v)；"+
					"必须诚实 BLOCKED，不允许崩溃", r)
			}
		}()
		_, st, code, reason = nodeCheckWorkPoint(carried, deps, context.Background(), nil, nil)
	}()

	if st != experiment.NodeBlocked {
		t.Fatalf("缺工作点判定器应 BLOCKED，实际 %s", st)
	}
	if code != "WORKPOINT_EVALUATOR_MISSING" {
		t.Fatalf("应带稳定原因码 WORKPOINT_EVALUATOR_MISSING，实际 %q", code)
	}
	if reason == "" {
		t.Fatal("应说明缺什么，否则报告里只剩一个绿灯空结论")
	}
}

// TestN7ReproMissingEvaluatorThroughHandler 验证经 handler 入口同样不 panic。
//
// 走公开构造函数而不是直接调节点函数：调用方就是这样用的，
// panic 必须在这一层也不发生。
func TestN7ReproMissingEvaluatorThroughHandler(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Verify:        VerifyDeps{TargetWorkPoint: 100},
	})
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("handler 路径 panic(%v)；声明了工作点就必须给出结论或 BLOCKED", r)
		}
	}()
	_, st, code, _ := h(&StageOutput{}, experiment.NodeCheckWorkPoint)
	if st != experiment.NodeBlocked || code != "WORKPOINT_EVALUATOR_MISSING" {
		t.Fatalf("应 BLOCKED/WORKPOINT_EVALUATOR_MISSING，实际 %s/%s", st, code)
	}
}

// TestN7ReproMissingEvaluatorNoTargetStillSkipped 是对照组。
//
// 未声明目标工作点（TargetWorkPoint<=0）时本来就不判定 ⇒ SKIPPED。
// 加这道对照是为了防止「缺 evaluator 一律 BLOCKED」的过度修复：
// 它会让所有未声明工作点的实验都被阻断。
func TestN7ReproMissingEvaluatorNoTargetStillSkipped(t *testing.T) {
	_, st, code, reason := nodeCheckWorkPoint(
		&StageOutput{}, StageDeps{Verify: VerifyDeps{TargetWorkPoint: 0}},
		context.Background(), nil, nil)
	if st != experiment.NodeSkipped {
		t.Fatalf("未声明目标工作点应 SKIPPED，实际 %s/%s（%s）", st, code, reason)
	}
}

// TestN7NilCarriedIsBlockedNotPanic 是**第二条独立 panic 路径**的复现。
//
// 修 N7 时新发现：缺判定器之外，缺输入也会崩。
//
// 红（实测，探针输出）：
//
//	nodeCheckWorkPoint(nil, StageDeps{Verify: withTarget(100)}, ctx, nil, nil)
//	  ⇒ PANIC: runtime error: invalid memory address or nil pointer dereference
//
// 崩点不是判定器，而是 `carried.Samples` —— 所以「把 nil 判定器补上」
// 并不能让这条路径变安全。两条路径必须分别守。
//
// 生产路径目前不会传 nil（NewStageHandler 会把 nil input 归一成空
// StageOutput），但节点签名允许 nil，而 N7 的整个教训就是
// 「靠调用方记得先归一」不构成保证。
//
// 本测试**只断言状态与原因码**，「不 panic」由
// n7_workpoint_panic_guard_test.go 的护栏负责（两个性质分开测）。
func TestN7NilCarriedIsBlockedNotPanic(t *testing.T) {
	deps := StageDeps{Verify: withTarget(100)}
	_, st, code, reason := nodeCheckWorkPoint(nil, deps, context.Background(), nil, nil)

	if st != experiment.NodeBlocked {
		t.Fatalf("缺输入应 BLOCKED，实际 %s/%s", st, code)
	}
	if code != "WORKPOINT_INPUT_MISSING" {
		t.Fatalf("应带独立原因码 WORKPOINT_INPUT_MISSING（与缺判定器区分开），实际 %q", code)
	}
	if reason == "" {
		t.Fatal("应说明缺什么")
	}
	// 不能判 FAILED：缺输入是调用方 bug，不是候选未达标 ——
	// 判 FAILED 会让这个候选被当成「工作点不达标」淘汰。
	if st == experiment.NodeFailed {
		t.Fatal("缺输入被当成候选未达标 ⇒ 好候选被淘汰")
	}
}

// TestN7NilCarriedAndNilEvaluatorPrefersCapabilityCode 钉住两条路径的**优先级**。
//
// 两者同时缺失时先报哪个：先报「平台没有判定能力」（WORKPOINT_EVALUATOR_MISSING）。
// 理由是可排障性 —— 缺判定器是**配置问题**，修一次对所有候选生效；
// 缺输入是单次调用问题。先报需要先修的那个。
func TestN7NilCarriedAndNilEvaluatorPrefersCapabilityCode(t *testing.T) {
	deps := StageDeps{Verify: VerifyDeps{TargetWorkPoint: 100}}
	_, st, code, _ := nodeCheckWorkPoint(nil, deps, context.Background(), nil, nil)
	if st != experiment.NodeBlocked || code != "WORKPOINT_EVALUATOR_MISSING" {
		t.Fatalf("两者同时缺失时应先报 WORKPOINT_EVALUATOR_MISSING，实际 %s/%s", st, code)
	}
}

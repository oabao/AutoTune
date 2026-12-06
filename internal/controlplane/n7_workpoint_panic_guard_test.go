package controlplane

// N7 的 **panic 护栏**（与状态断言分开写）。
//
// 为什么必须单独一条测试（team-lead 指出的理由，采纳后实测验证过）：
//
//	「不 panic」 与 「返回 NodeBlocked」 是**两个独立的性质**。
//	只断言状态时，实现可能在某条路径上崩、另一条路径上返回 Blocked，
//	状态断言照样绿 —— 而「会崩」这件事仍然存在。
//
// 一个**反直觉的实测结论**（我先写过一版单点护栏，被自己的变异证伪）：
//
//	外层 recover 护栏**抓不到**「panic 在函数内部被吞成 BLOCKED」这种形态。
//	我构造了这个变异（nodeCheckWorkPoint 内部 defer recover 后 return Blocked），
//	结果**护栏测试与状态断言测试同时变绿**。
//	原因很直接：外层护栏只能看见**传播出来**的 panic。
//
//	所以外层护栏的真正价值不是「覆盖所有 panic」，而是：
//	  ① 给出**清晰诊断**（"panic 了: nil pointer" vs 一个零值状态）
//	  ② 覆盖**状态断言不覆盖的输入**（见下面的输入矩阵）
//
// 这就是本文件采用**输入矩阵**而不是单点输入的原因：
// 状态断言只测一条输入，护栏一次覆盖一组敌意输入。
//
// 关于夹具（team-lead 提醒的「夹具没走到目标分支」，本轮踩过三次）：
//
//	nodeCheckWorkPoint 的第一句是 `TargetWorkPoint <= 0 ⇒ NodeSkipped`，
//	**根本走不到判定器调用**。所以任何想触发这条路径的用例都必须给
//	TargetWorkPoint > 0。本文件用 100，并另有一条
//	TestNodeCheckWorkPointZeroTargetGuardIsNotApplicable 明确记录
//	「零目标走不到该分支」，防止后人误以为零目标覆盖了这条路径。

import (
	"context"
	"math"
	"testing"

	"rsi-platform/internal/experiment"
)

// withTarget 是给 DefaultVerifyDeps 设目标的便捷构造（仅测试用）。
func withTarget(t float64) VerifyDeps {
	d := DefaultVerifyDeps()
	d.TargetWorkPoint = t
	return d
}

// TestNodeCheckWorkPointDoesNotPanicWithoutEvaluator 是 N7 的**主 panic 护栏**。
//
// 复现证据（team-lead 实测，非推理）：
//
//	【N7 复现成功】声明目标工作点但 evaluator 为 nil
//	  ⇒ panic: runtime error: invalid memory address or nil pointer dereference
//
// 生产代码从不注入 WorkPointEvaluator，因此「任何声明了 TargetWorkPoint
// 的程序都会让节点 15 崩溃」是**必然发生**，不是边缘情况。
func TestNodeCheckWorkPointDoesNotPanicWithoutEvaluator(t *testing.T) {
	deps := StageDeps{
		Verify: VerifyDeps{
			// 必须 > 0：<= 0 会走 NodeSkipped 提前返回，压根到不了判定器调用。
			TargetWorkPoint:    100,
			WorkPointEvaluator: nil,
		},
	}

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("声明目标工作点但 evaluator 为 nil 时 panic 了: %v", r)
		}
	}()

	// 返回值一律丢弃：本测试不关心结论，只关心「有没有炸」。
	_, _, _, _ = nodeCheckWorkPoint(&StageOutput{}, deps, context.Background(), nil, nil)
}

// TestNodeCheckWorkPointDoesNotPanicOnHostileInputs 是输入矩阵护栏。
//
// 每条输入的 panic 都实测过或明确推理过。其中 `carried == nil` 是我在
// 修 N7 时**新发现的第二条 panic 路径**：
//
//	nodeCheckWorkPoint(nil, deps{TargetWorkPoint:100, evaluator:非nil}, ...)
//	  ⇒ 在 `carried.Samples` 处 nil 指针 panic
//
// 它和「缺判定器」是两条独立的路径 —— 修好一条不等于修好另一条。
// 这正是护栏用**矩阵**而不是单点的理由：状态断言永远只覆盖一条输入。
func TestNodeCheckWorkPointDoesNotPanicOnHostileInputs(t *testing.T) {
	cases := []struct {
		name  string
		input func() (*StageOutput, StageDeps, context.Context)
	}{
		{
			name: "carried 为 nil + 已注入判定器",
			input: func() (*StageOutput, StageDeps, context.Context) {
				return nil, StageDeps{Verify: withTarget(100)}, context.Background()
			},
		},
		{
			name: "carried 为 nil + 未注入判定器",
			input: func() (*StageOutput, StageDeps, context.Context) {
				return nil, StageDeps{Verify: VerifyDeps{TargetWorkPoint: 100}}, context.Background()
			},
		},
		{
			name: "deps 全零值 + 有目标（不可能的组合，但签名允许）",
			input: func() (*StageOutput, StageDeps, context.Context) {
				return &StageOutput{}, StageDeps{Verify: VerifyDeps{TargetWorkPoint: 1}}, context.Background()
			},
		},
		{
			name: "上下文为 nil",
			input: func() (*StageOutput, StageDeps, context.Context) {
				return &StageOutput{}, StageDeps{Verify: withTarget(100)}, nil
			},
		},
		{
			name: "样本为空切片",
			input: func() (*StageOutput, StageDeps, context.Context) {
				return &StageOutput{Samples: []experiment.MetricSample{}}, StageDeps{Verify: withTarget(100)}, context.Background()
			},
		},
		{
			name: "样本里指标值为 NaN",
			input: func() (*StageOutput, StageDeps, context.Context) {
				s := experiment.NewMetricSample(1, map[string]float64{"throughput": math.NaN()})
				return &StageOutput{Samples: []experiment.MetricSample{s, s, s}}, StageDeps{Verify: withTarget(100)}, context.Background()
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			carried, deps, gctx := c.input()
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("输入「%s」导致 panic: %v", c.name, r)
				}
			}()
			// 只判「不炸」：结论正确性由 n7_workpoint_missing_repro_test.go 与
			// n7_workpoint_evaluator_test.go 断言。
			_, _, _, _ = nodeCheckWorkPoint(carried, deps, gctx, nil, nil)
		})
	}
}

// TestNodeCheckWorkPointDoesNotPanicThroughHandler 在公开入口上守同一条护栏。
//
// 调用方是通过 NewStageHandler 拿到 handler 的，不是直接调节点函数。
// 护栏必须在**调用方实际使用的那一层**也成立。
func TestNodeCheckWorkPointDoesNotPanicThroughHandler(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Verify:        VerifyDeps{TargetWorkPoint: 100},
	})

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("handler 入口在 evaluator 为 nil 时 panic 了: %v", r)
		}
	}()

	// input 直接给 nil：handler 内部会归一成空 StageOutput。
	_, _, _, _ = h(nil, experiment.NodeCheckWorkPoint)
}

// TestNodeCheckWorkPointZeroTargetGuardIsNotApplicable 记录一条**夹具约束**。
//
// 零目标时节点返回 SKIPPED，判定器根本不会被调用 ——
// 所以「TargetWorkPoint=0」的用例永远绿，抓不到 nil panic。
//
// 这不是一条缺陷测试，而是一条**反误用**测试：它把这个前置条件
// 写在代码里，后人想「用零目标测 panic 护栏」时会先读到它。
// 同时它断言此刻**确实不 panic**（零目标这条路径本身也必须安全）。
func TestNodeCheckWorkPointZeroTargetGuardIsNotApplicable(t *testing.T) {
	deps := StageDeps{Verify: VerifyDeps{TargetWorkPoint: 0, WorkPointEvaluator: nil}}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("零目标路径 panic 了（不应发生）: %v", r)
		}
	}()
	_, st, _, _ := nodeCheckWorkPoint(&StageOutput{}, deps, context.Background(), nil, nil)
	if st != experiment.NodeSkipped {
		t.Fatalf("零目标应 SKIPPED（说明这条路径压根没走到判定器），实际 %s", st)
	}
}

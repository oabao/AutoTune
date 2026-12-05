package controlplane

import (
	"errors"
	"fmt"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件测试 ④-5c 的正确性验证（节点 14）。
//
// 依据：设计 §7.1「实验有效」第 5 条
//
//	正确性验证通过，且**连续五次同输入执行结果一致**。
//
// 「五次一致」这一条最容易被忽略，但它决定实验结论是否成立：
//
//	程序在并发下偶发返回错误结果时，单次校验 80% 通过。
//	若不查稳定性，同一个候选可能「这次通过、下次不通过」，
//	而系统会把它当成两个不同的结论 —— 一次 VALID、一次 INVALID。
//	真正的问题（数据竞争）永远不会被发现，只会表现为「结果不稳定」。

// ------------------------------------------------------------
// 1. 单次正确性
// ------------------------------------------------------------

// TestCorrectnessPassesWhenAllChecksPass 验证全部通过时判 PASSED。
func TestCorrectnessPassesWhenAllChecksPass(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "same-output"}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a,
		Context: &adapter.Context{},
		Samples: 5,
	})
	if out.Status != CorrectnessPassed {
		t.Fatalf("应判 PASSED，实际 %s（%s）", out.Status, out.Reason)
	}
	if out.Runs != 5 {
		t.Fatalf("应执行 5 次，实际 %d", out.Runs)
	}
	if !out.StableChecked {
		t.Fatal("未标记已做稳定性检查")
	}
}

// TestCorrectnessFailsOnSingleRunFailure 验证任一次失败即判 FAILED。
//
// 「四次通过一次失败」不能算通过：偶发失败本身就是候选的缺陷，
// 而非测量噪声 —— 噪声不会让程序返回错误的计算结果。
func TestCorrectnessFailsOnSingleRunFailure(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "x", failOnRun: 3}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a,
		Context: &adapter.Context{},
		Samples: 5,
	})
	if out.Status != CorrectnessFailed {
		t.Fatalf("第 3 次失败应判 FAILED，实际 %s", out.Status)
	}
	if out.Runs != 3 {
		t.Fatalf("应在第 3 次失败时停止，实际执行 %d 次", out.Runs)
	}
	if out.Reason == "" {
		t.Fatal("失败原因缺失")
	}
}

// TestCorrectnessExecuteErrorIsInfraNotCandidate 验证「校验执行报错」
// 与「校验不通过」是两件事。
//
// 执行报错（Adapter 调不起来、超时、工具链缺失）是环境问题，
// 判成候选问题会让一个完全正常的候选被淘汰。
func TestCorrectnessExecuteErrorIsInfraNotCandidate(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "x", errOnRun: 2, runErr: errors.New("dotnet SDK not found")}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a,
		Context: &adapter.Context{},
		Samples: 5,
	})
	if out.Status != CorrectnessBlocked {
		t.Fatalf("执行报错应判 BLOCKED（基础设施问题），实际 %s", out.Status)
	}
	if out.CandidateProblem {
		t.Fatal("执行报错被判成候选问题（会淘汰一个正常候选）")
	}
	if out.Reason == "" || out.Reason == "correctness failed" {
		t.Fatalf("应保留原始错误: %q", out.Reason)
	}
}

// ------------------------------------------------------------
// 2. 同输入稳定性
// ------------------------------------------------------------

// TestCorrectnessDetectsUnstableOutput 验证同输入多次执行输出不一致时判 FAILED。
//
// 这是本文件最重要的一条。设计 §7.1 第 5 条要求「连续五次同输入
// 执行结果一致」—— 只校验「都通过」而不校验「结果相同」时，
// 一个每次返回不同结果（但都「合法」）的程序会全绿通过。
//
// 这类缺陷在并发程序里极其常见（数据竞争），而它的表现是
// 「结果不稳定」，不是「结果错误」—— 单次校验永远发现不了。
func TestCorrectnessDetectsUnstableOutput(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, unstable: true}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a,
		Context: &adapter.Context{},
		Samples: 5,
	})
	if out.Status != CorrectnessFailed {
		t.Fatalf("输出不稳定应判 FAILED，实际 %s（%s）", out.Status, out.Reason)
	}
	if out.Stable {
		t.Fatal("标了 Stable")
	}
}

// TestCorrectnessOutputHashStable 验证输出指纹稳定可复现。
func TestCorrectnessOutputHashStable(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "deterministic-output"}
	out1 := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 5})
	out2 := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 5})

	if out1.OutputHash == "" {
		t.Fatal("输出指纹为空")
	}
	if out1.OutputHash != out2.OutputHash {
		t.Fatal("同输入两次算出不同指纹（稳定性判定会永远失败）")
	}
}

// TestCorrectnessStabilityCheckCanBeSkipped 验证样本数不足时如实标注未做稳定性检查。
//
// 不能假装做了：`StableChecked=false` 让上层知道「这个候选的稳定性
// 没被验证过」，而 `StableChecked=true` 却只跑了 1 次会让审计误判。
func TestCorrectnessStabilityCheckCanBeSkipped(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "x"}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a, Context: &adapter.Context{}, Samples: 1,
	})
	if out.Status != CorrectnessPassed {
		t.Fatalf("单次通过应判 PASSED，实际 %s", out.Status)
	}
	if out.StableChecked {
		t.Fatal("只跑 1 次却标「已做稳定性检查」")
	}
	if out.Stable {
		t.Fatal("只跑 1 次却标 Stable（1 次无所谓稳定）")
	}
}

// TestCorrectnessRequiresAtLeastOneSample 验证样本数 < 1 时拒绝。
func TestCorrectnessRequiresAtLeastOneSample(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "x"}
	out := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 0})
	if out.Status != CorrectnessBlocked {
		t.Fatalf("0 样本应判 BLOCKED，实际 %s", out.Status)
	}
}

// TestCorrectnessWithoutAdapterIsBlocked 验证没有适配器时 BLOCKED。
//
// 与「候选正确性失败」区分：前者是平台配置问题。
func TestCorrectnessWithoutAdapterIsBlocked(t *testing.T) {
	out := ValidateCorrectnessRuns(CorrectnessInput{Samples: 5})
	if out.Status != CorrectnessBlocked {
		t.Fatalf("无适配器应判 BLOCKED，实际 %s", out.Status)
	}
	if out.CandidateProblem {
		t.Fatal("无适配器被判候选问题")
	}
}

// ------------------------------------------------------------
// 3. 与「正确性失败」的归因分离
// ------------------------------------------------------------

// TestCorrectnessFailuresAreCandidateProblems 验证正确性不通过归罪候选。
//
// 与「执行报错」相反：程序跑起来了但算错了，那是候选的缺陷。
func TestCorrectnessFailuresAreCandidateProblems(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: false}
	out := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 5})
	if out.Status != CorrectnessFailed {
		t.Fatalf("应判 FAILED，实际 %s", out.Status)
	}
	if !out.CandidateProblem {
		t.Fatal("正确性不通过未归罪候选（性能再好也不能接受）")
	}
	if out.Runs != 1 {
		t.Fatalf("不通过时应在第 1 次就停，实际 %d", out.Runs)
	}
}

// ============================================================
// 测试夹具
// ============================================================

// fakeCorrectnessAdapter 是可编排的校验适配器。
type fakeCorrectnessAdapter struct {
	passes    bool
	stable    string
	unstable  bool
	failOnRun int   // >0 表示第 N 次「不通过」
	errOnRun  int   // >0 表示第 N 次「执行报错」
	runErr    error // errOnRun 时返回的错误

	calls int
}

func (f *fakeCorrectnessAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	f.calls++
	run := f.calls

	if f.errOnRun > 0 && run == f.errOnRun {
		return nil, f.runErr
	}
	if f.failOnRun > 0 && run == f.failOnRun {
		return &adapter.Result{Status: adapter.StatusFailed, Error: "断言失败：期望 42 得到 41"}, nil
	}
	if !f.passes {
		return &adapter.Result{Status: adapter.StatusFailed, Error: "输出与期望不符"}, nil
	}
	_ = f.runErr

	// 输出指纹：unstable 时每次不同
	out := f.stable
	if f.unstable {
		out = fmt.Sprintf("%s-run%d", f.stable, run)
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"output_hash": out},
	}, nil
}

package controlplane

// F1 修复后的双向契约测试。
//
// 复现文件（f1_deploy_evidence_repro_test.go）只证明「强证据不降级」。
// 只修到那一步会引入**反方向的缺陷**：把端口占用、依赖不可达也判成
// 候选问题 ⇒ 每次环境抖动都换掉一个正常候选，预算被浪费，
// 而「优化」永远在换候选的路上。
//
// 因此本文件同时钉住两侧：
//
//	强证据（CodedError 说是候选问题）  ⇒ 保持 CandidateProblem
//	弱证据（只有关键词命中）          ⇒ 保守降级为基础设施

import (
	"errors"
	"strings"
	"testing"

	"rsi-platform/internal/experiment"
)

// TestF1WeakEvidenceStillDegrades 证明弱证据路径没有被修坏。
//
// 这是原注释理由的**正确适用范围**：部署阶段的 "build failed"
// 多半是启动脚本打印的历史日志。
func TestF1WeakEvidenceStillDegrades(t *testing.T) {
	cases := []string{
		"start failed: build failed: undefined: foo (from cached log)",
		"startup script output: 编译失败 build failed",
		"compile error: syntax error (printed by wrapper script)",
	}
	for _, msg := range cases {
		f := classifyDeployError(errors.New(msg), "START")
		if f.CandidateProblem {
			t.Errorf("弱证据（%q）被判候选问题 ⇒ 会换掉一个正常候选", msg)
		}
		if f.Status != experiment.ExperimentInfrastructureInvalid {
			t.Errorf("弱证据应降级为基础设施，实际 %s（%q）", f.Status, msg)
		}
	}
}

// TestF1StrongEvidenceAcrossPhases 证明强证据的判定与阶段名无关。
//
// 若实现里对某个 phase 特判（例如只在 "START" 时保留），
// 这条用例会红。
func TestF1StrongEvidenceAcrossPhases(t *testing.T) {
	for _, phase := range []string{"START", "READINESS", "DEPLOY"} {
		f := classifyDeployError(
			&codedErr{code: CodeBuildFailed, msg: "build failed: candidate main.go broken"},
			phase,
		)
		if !f.CandidateProblem {
			t.Fatalf("phase=%s 强证据被降级（Reason=%q）", phase, f.Reason)
		}
		if f.Status != experiment.ExperimentFailed {
			t.Fatalf("phase=%s 应 ExperimentFailed，实际 %s", phase, f.Status)
		}
	}
}

// TestF1NilErrorIsNeutral 对照：nil 不产生候选问题，也不 panic。
func TestF1NilErrorIsNeutral(t *testing.T) {
	f := classifyDeployError(nil, "START")
	if f.CandidateProblem {
		t.Fatal("nil 错误不应判候选问题")
	}
	if f.Status != "" {
		t.Fatalf("nil 错误不应给出状态，实际 %s", f.Status)
	}
}

// TestF1ReasonCarriesPhase 证明原因里带阶段名。
//
// 部署有多个阶段，报告只说「部署失败」时排障方向是散的；
// 阶段名是唯一能定位「哪一步」的线索。
func TestF1ReasonCarriesPhase(t *testing.T) {
	cases := []error{
		&codedErr{code: CodeCompileError, msg: "compile error"},
		errors.New("port in use"),
		errors.New("build failed"),
	}
	for _, err := range cases {
		f := classifyDeployError(err, "READINESS")
		if !strings.Contains(f.Reason, "READINESS") {
			t.Errorf("原因应含阶段名，实际 %q（err=%v）", f.Reason, err)
		}
	}
}

// TestF1WrappedCodedErrorIsStillStrong 证明包装过的结构化错误仍按 Code 走。
//
// 真实链路上错误会被 fmt.Errorf("...: %w") 逐层包装。
// 若只用类型断言（而不是 errors.As），包装一层后强证据就退化成
// 弱证据 —— 那么「加一行日志包装」就会改变归因结论。
func TestF1WrappedCodedErrorIsStillStrong(t *testing.T) {
	inner := &codedErr{code: CodeCompileError, msg: "undefined: foo"}
	wrapped := errors.Join(errors.New("deploy wrapper: start failed"), inner)

	f := classifyDeployError(wrapped, "START")
	if !f.CandidateProblem {
		t.Fatalf("包装后的 COMPILE_ERROR 丢失候选归因（Reason=%q）⇒ 坏候选被无限重试",
			f.Reason)
	}
}

// TestF1CodedUnknownCodeStaysInfra 证明未登记的 Code 归 infra。
//
// 与「无 Code」区分：执行面已经尽力上报，但平台不认识它。
// 方向仍是保守（infra 可重试）。
func TestF1CodedUnknownCodeStaysInfra(t *testing.T) {
	f := classifyDeployError(&codedErr{code: FailureCode("SOMETHING_NEW"), msg: "weird"}, "START")
	if f.CandidateProblem {
		t.Fatal("未登记的 Code 不应判候选问题")
	}
	if !strings.Contains(f.Reason, "SOMETHING_NEW") {
		t.Fatalf("原因应带未识别的 Code（便于补登记），实际 %q", f.Reason)
	}
}

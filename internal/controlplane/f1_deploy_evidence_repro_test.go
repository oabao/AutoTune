package controlplane

// F1 缺陷复现（先红后修）。
//
// 缺陷本体：`classifyDeployError` 把**任何** `CandidateProblem` 无条件
// 改判成 `ExperimentInfrastructureInvalid`：
//
//	if f.CandidateProblem {
//	    f = DispatchFailure{Status: ExperimentInfrastructureInvalid, ...}
//	}
//
// 后果：候选代码真的写错了（编译不过、启动即崩、非法参数被程序自己拒绝），
// 会被当成**环境故障** ⇒ ③ 按「可重试」处理 ⇒ **重试同一个坏候选**，
// 永远换不掉。优化会被永久钉死在一个错误候选上。
//
// 原注释的理由是**对的一半**：「部署阶段出现的 "build failed" 多半是
// 启动脚本打印的历史日志，不是候选把代码写错了」—— 所以不能简单删掉降级。
//
// 正解：区分**证据强度**。
//   · 结构化 Code（CodedError，如 COMPILE_ERROR / BUILD_FAILED）
//     ⇒ 明确指向候选内容 ⇒ **保持** CandidateProblem
//   · 只有文案命中关键词
//     ⇒ 证据弱（可能就是日志里带出来的字样）⇒ 保守降级

import (
	"context"
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// TestF1ReproCodedCandidateProblemSurvivesDeploy 复现缺陷。
//
// 用一个**确定的**候选问题：CodedError 且 Code=COMPILE_ERROR
// （错误码是稳定契约，不是措辞）。
//
// 现状 ⇒ CandidateProblem 被抹掉、Status 变 InfrastructureInvalid ⇒ 红。
// 正确 ⇒ 保持 CandidateProblem=true、Status=ExperimentFailed。
func TestF1ReproCodedCandidateProblemSurvivesDeploy(t *testing.T) {
	err := &codedErr{code: CodeCompileError, msg: "候选代码编译失败: main.go:12: undefined: foo"}
	f := classifyDeployError(err, "START")

	if !f.CandidateProblem {
		t.Fatalf("结构化 Code=COMPILE_ERROR 明确指向候选内容，"+
			"CandidateProblem 却被降级抹掉 ⇒ ③ 会重试同一个坏候选（Reason=%q）", f.Reason)
	}
	if f.Status != experiment.ExperimentFailed {
		t.Fatalf("候选问题应 ExperimentFailed，实际 %s", f.Status)
	}
	if f.Status == experiment.ExperimentInfrastructureInvalid {
		t.Fatal("候选问题被判成基础设施故障：同一坏候选会被无限重试")
	}
}

// TestF1ReproCodedCandidateKindMatrix 覆盖「指向候选」的全部结构化 Code。
//
// 只测一个 Code 不够：实现里可能对某个 Code 特判。
func TestF1ReproCodedCandidateKindMatrix(t *testing.T) {
	codes := []FailureCode{CodeBuildFailed, CodeCompileError, CodeCorrectnessFailed}
	for _, c := range codes {
		f := classifyDeployError(&codedErr{code: c, msg: "deploy phase: " + string(c)}, "START")
		if !f.CandidateProblem {
			t.Errorf("Code=%s 应保持 CandidateProblem，实际被判成 %s（Reason=%q）",
				c, f.Status, f.Reason)
		}
	}
}

// TestF1ReproCodedCandidateProblemEndToEnd 走真实部署入口。
//
// 单测 classifyDeployError 只证明分类函数对；
// 这里证明**错误确实如实传到 DeployError.Failure 上**。
func TestF1ReproCodedCandidateProblemEndToEnd(t *testing.T) {
	a := &fakeDeployAdapter{
		startErr: &codedErr{code: CodeCompileError, msg: "compile error: undefined: bar"},
	}
	_, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeLongRunning))
	if err == nil {
		t.Fatal("应报错")
	}
	var de *DeployError
	if !errors.As(err, &de) {
		t.Fatalf("错误类型应为 *DeployError: %v", err)
	}
	if !de.Failure.CandidateProblem {
		t.Fatalf("端到端丢失 CandidateProblem（Status=%s, Reason=%q）⇒ ③ 会重试坏候选",
			de.Failure.Status, de.Failure.Reason)
	}
}

// TestF1ReproCodedInfraStillInfra 是对照组：结构化码说「不是候选」时不能被误判成候选。
//
// 方向必须双向守住：过度修复（一律保留 CandidateProblem）
// 会让端口占用/依赖不可达也去换候选，同样浪费预算。
func TestF1ReproCodedInfraStillInfra(t *testing.T) {
	infra := []FailureCode{
		CodeLeaseLost, CodeWorkerUnavailable, CodeDependencyUnavailable,
		CodeResourceExceeded, CodeEnvironmentInvalid, CodeUnknown,
	}
	for _, c := range infra {
		f := classifyDeployError(&codedErr{code: c, msg: "deploy: " + string(c)}, "START")
		if f.CandidateProblem {
			t.Errorf("Code=%s 是基础设施类，不应判候选问题（Reason=%q）", c, f.Reason)
		}
		if f.Status == experiment.ExperimentFailed {
			t.Errorf("Code=%s 不应 ExperimentFailed（那是候选问题语义），实际 %s", c, f.Status)
		}
	}
}

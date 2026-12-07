package agent

// 本文件钉住 N36 在消费侧**唯一**的改动：用 Stage 选分类器。
//
// 为什么单独测这个纯函数：它是「远端 apply 失败被当成 measure 分类」这个错位的
// 修复点。e2e 只能证明**载体**（Stage 传过来了），证明不了**用途**（消费侧真的按它
// 选了分类器）—— 两者之间就是本函数。

import (
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/warmup"
	"rsi-platform/internal/worker"
)

// TestClassifyRemoteFailurePicksByStage 是主用例：阶段决定分类器。
func TestClassifyRemoteFailurePicksByStage(t *testing.T) {
	// ① apply 阶段 + 参数码 ⇒ 用 apply 分类器，阶段记 apply。
	applyErr := worker.NewRemoteFailure("j1", "应用配置失败: x", worker.FailureFacts{
		Stage: worker.FailureStageApply,
		Cause: string(adapter.SkipCauseCandidateParamRejected),
	})
	cause, stage := classifyRemoteFailure(applyErr)
	if cause != adapter.SkipCauseCandidateParamRejected {
		t.Fatalf("apply 阶段的码必须原样带出，实际 %q", cause)
	}
	if stage != optimizer.SkipStageApply {
		t.Fatalf("阶段应记 apply（报告里的 SkipRecord.Stage 靠它），实际 %q", stage)
	}

	// ② measure 阶段 + 预热类别 ⇒ 用 measure 分类器，判成 CANDIDATE_DEFECT。
	measureErr := worker.NewRemoteFailure("j2", "候选崩溃", worker.FailureFacts{
		Stage:      worker.FailureStageMeasure,
		WarmupKind: string(warmup.KindCandidateDefect),
	})
	cause, stage = classifyRemoteFailure(measureErr)
	if cause != adapter.SkipCauseCandidateDefect {
		t.Fatalf("measure 阶段的候选 panic 必须判成 CANDIDATE_DEFECT，实际 %q", cause)
	}
	if stage != optimizer.SkipStageMeasure {
		t.Fatalf("阶段应记 measure，实际 %q", stage)
	}
}

// TestClassifyRemoteFailureOldWorkerKeepsToday 是兼容硬约束：零值事实 ⇒ 今天的行为。
//
// 「今天」= 一律 `ClassifyMeasureSkip` + `SkipStageMeasure`。**不猜 apply**：
// 旧 worker 的报告里没有阶段信息，猜 apply 会把一次测量期崩溃归成「换候选」，方向指反。
func TestClassifyRemoteFailureOldWorkerKeepsToday(t *testing.T) {
	old := worker.NewRemoteFailure("j3", "远端炸了", worker.FailureFacts{})
	cause, stage := classifyRemoteFailure(old)
	if cause != optimizer.ClassifyMeasureSkip(old) {
		t.Fatalf("旧 worker 必须与 ClassifyMeasureSkip 逐字一致，实际 %q", cause)
	}
	if stage != optimizer.SkipStageMeasure {
		t.Fatalf("旧 worker 的阶段必须是 measure（今天的行为），实际 %q", stage)
	}
	if cause != adapter.SkipCauseUnclassified {
		t.Fatalf("零值事实不得产生判定，实际 %q", cause)
	}
}

// TestClassifyRemoteFailureNonRemoteError 断言本地错误不受影响。
//
// 本函数只在远端路径上被调用，但它必须是**哑**的：非远端错误原样走 measure 分类，
// 不额外加任何判断 —— 否则「同一失败在两条路径上结论不同」又回来了。
func TestClassifyRemoteFailureNonRemoteError(t *testing.T) {
	local := errors.New("本地采集失败")
	cause, stage := classifyRemoteFailure(local)
	if cause != optimizer.ClassifyMeasureSkip(local) {
		t.Fatalf("非远端错误必须原样交给 ClassifyMeasureSkip，实际 %q", cause)
	}
	if stage != optimizer.SkipStageMeasure {
		t.Fatalf("非远端错误的阶段应保持 measure，实际 %q", stage)
	}
}

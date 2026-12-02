package benchmark

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件验证「正确性校验失败原因」能被透出到上层。
//
// 背景：真实缺陷——用户看到任务只报「基线正确性校验失败」，
// 无法区分是程序算错了，还是这台机器根本没装 dotnet/cargo/php。
// correctnessReason 负责把 Adapter 的错误原文带到最终任务错误里。

func TestCorrectnessReasonPrefersErrorField(t *testing.T) {
	got := correctnessReason(&adapter.Result{Error: "dotnet SDK 不可用，无法构建"})
	if got != "dotnet SDK 不可用，无法构建" {
		t.Fatalf("correctnessReason = %q，期望取 Error 字段", got)
	}
}

func TestCorrectnessReasonFallsBackToData(t *testing.T) {
	got := correctnessReason(&adapter.Result{Data: map[string]interface{}{"error": "sh: php: command not found"}})
	if got != "sh: php: command not found" {
		t.Fatalf("correctnessReason = %q，期望回退读 Data[error]", got)
	}
}

func TestCorrectnessReasonEmptyForNilAndBlank(t *testing.T) {
	if got := correctnessReason(nil); got != "" {
		t.Fatalf("nil Result 应返回空串，实际 %q", got)
	}
	if got := correctnessReason(&adapter.Result{Error: "   "}); got != "" {
		t.Fatalf("空白 Error 应返回空串，实际 %q", got)
	}
}

func TestCorrectnessResultCarriesReasonJSON(t *testing.T) {
	r := CorrectnessResult{Passed: false, Reason: "cargo 工具链不可用"}
	if r.Reason == "" {
		t.Fatal("Reason 字段应可写入")
	}
}

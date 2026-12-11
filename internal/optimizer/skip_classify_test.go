package optimizer

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
	"rsi-platform/internal/warmup"
)

// 本文件是 T02（产生方给码 + 分类唯一实现）的验收。
//
// 三条断言：
//
//	TestClassifyApplySkipOnlyTrustsCodes     —— 有码取码，无码记未知（不许就近归类）
//	TestClassifyMeasureSkipPrioritisesSentinel —— 窗口不足哨兵排第一
//	TestClassifyServeSkipSplitsThreeWays     —— serve 三态由结构分流（接线/窗口/执行面）
//	TestWarmupKindMappingCoversEveryKind     —— warmup.Kind 七值全覆盖
//	TestServeEvaluatorMarksEveryWiringGap    —— 6 处接线缺口都置位（不是靠文案）

// TestClassifyApplySkipOnlyTrustsCodes 断言 apply 阶段只认码。
func TestClassifyApplySkipOnlyTrustsCodes(t *testing.T) {
	// ① 结果载体上的码。
	if got := ClassifyApplySkip(nil, adapter.NewFailedResultWithCause(
		adapter.SkipCauseSnapshotKeyMissing, "以下参数读不到当前值：x")); got != adapter.SkipCauseSnapshotKeyMissing {
		t.Fatalf("应取结果上的码，实际 %q", got)
	}
	// ② 错误载体上的码。
	if got := ClassifyApplySkip(adapter.NewSkipCauseError(
		adapter.SkipCauseCandidateParamRejected, "未声明参数"), nil); got != adapter.SkipCauseCandidateParamRejected {
		t.Fatalf("应取错误链上的码，实际 %q", got)
	}
	// ③ 预热结构化类别（适配器可能在 apply 期间就探到程序起不来）。
	coded := warmup.NewCodedError(warmup.KindProgramNotStarted, "启动失败", errors.New("no such file"))
	if got := ClassifyApplySkip(coded, nil); got != adapter.SkipCauseEnvironmentNotReady {
		t.Fatalf("KindProgramNotStarted 应归环境未就绪，实际 %q", got)
	}
	// ④ 「工程文件只读」这类没有码的失败：必须记未知，**不许**因为听起来像环境就归环境。
	if got := ClassifyApplySkip(nil, adapter.NewFailedResult("工程文件只读：EACCES")); got != adapter.SkipCauseUnclassified {
		t.Fatalf("无码失败必须记未知（G5），实际 %q", got)
	}
	// ⑤ 文案里全是「环境」「重试」也不能影响判定（没有关键词表）。
	noisy := errors.New("依赖不可用（可重试）：环境未就绪；窗口不足")
	if got := ClassifyApplySkip(noisy, nil); got != adapter.SkipCauseUnclassified {
		t.Fatalf("文案不得参与分类（那会退化成关键词表），实际 %q", got)
	}
}

// TestClassifyMeasureSkipPrioritisesSentinel 断言窗口不足哨兵排第一。
func TestClassifyMeasureSkipPrioritisesSentinel(t *testing.T) {
	wrapped := fmt.Errorf("serve 采样失败: %w", benchmark.ErrInsufficientWindows)
	if got := ClassifyMeasureSkip(wrapped); got != adapter.SkipCauseSampleInsufficient {
		t.Fatalf("ErrInsufficientWindows（含包装）应归样本不足，实际 %q", got)
	}
	if got := ClassifyMeasureSkip(adapter.NewSkipCauseError(adapter.SkipCauseCandidateDefect, "崩了")); got != adapter.SkipCauseCandidateDefect {
		t.Fatalf("有码时应取码，实际 %q", got)
	}
	if got := ClassifyMeasureSkip(warmup.NewCodedError(warmup.KindCandidateDefect, "预热崩溃", nil)); got != adapter.SkipCauseCandidateDefect {
		t.Fatalf("KindCandidateDefect 应归候选缺陷，实际 %q", got)
	}
	// G1：分布式失败只跨进程传了字符串 ⇒ 未知（不假装能分类）。
	if got := ClassifyMeasureSkip(errors.New("分布式执行失败: worker 失联")); got != adapter.SkipCauseUnclassified {
		t.Fatalf("无码的分布式失败必须记未知（G1），实际 %q", got)
	}
	// G2：正式轮次崩溃（无结构化码）。
	if got := ClassifyMeasureSkip(errors.New("第 2 轮 Benchmark 失败: exit status 1")); got != adapter.SkipCauseUnclassified {
		t.Fatalf("无码的轮次失败必须记未知（G2），实际 %q", got)
	}
}

// TestClassifyServeSkipSplitsThreeWays 断言 serve 三态按结构分流。
func TestClassifyServeSkipSplitsThreeWays(t *testing.T) {
	// ① 接线缺口：重试无效 ⇒ 平台接线（不是环境）。
	c, stage := ClassifyServeSkip(ServeOutcome{Err: errors.New("未注入 serve 采样引擎"), Wiring: true})
	if c != adapter.SkipCausePlatformWiring || stage != SkipStageMeasure {
		t.Fatalf("Wiring 应归平台接线且阶段=测量，实际 (%q,%q)", c, stage)
	}
	// ② 窗口不足：数据不可比。
	c, stage = ClassifyServeSkip(ServeOutcome{InsufficientErr: benchmark.ErrInsufficientWindows})
	if c != adapter.SkipCauseSampleInsufficient || stage != SkipStageMeasure {
		t.Fatalf("InsufficientErr 应归样本不足，实际 (%q,%q)", c, stage)
	}
	// ③ 其余执行面失败：启动失败 / 目标不可达 / 采样中途不健康。
	c, stage = ClassifyServeSkip(ServeOutcome{Err: errors.New("启动 serve 目标失败：bad address")})
	if c != adapter.SkipCauseEnvironmentNotReady || stage != SkipStageMeasure {
		t.Fatalf("执行面失败应归环境未就绪（ServeOutcome 已把另两态分走），实际 (%q,%q)", c, stage)
	}
	// ④ 执行层自己给了更具体的码时以它为准。
	c, _ = ClassifyServeSkip(ServeOutcome{Err: adapter.NewSkipCauseError(adapter.SkipCauseCandidateDefect, "目标进程崩了")})
	if c != adapter.SkipCauseCandidateDefect {
		t.Fatalf("有码时应取码，实际 %q", c)
	}
	// ⑤ 什么都没错：零值（调用方不该在这条路径上取用）。
	c, _ = ClassifyServeSkip(ServeOutcome{Result: &benchmark.BenchmarkResult{}})
	if c != adapter.SkipCauseUnclassified {
		t.Fatalf("无失败时应返回零值，实际 %q", c)
	}
}

// TestWarmupKindMappingCoversEveryKind 断言 warmup.Kind 的每个取值都有映射用例。
//
// 漏一个取值的后果很具体：新加的 Kind 会静默落进 default（未知），而「未知」
// 在文案上是「未归因」—— 一个本可以归因的失败被记成归因链断了。
func TestWarmupKindMappingCoversEveryKind(t *testing.T) {
	cases := []struct {
		kind warmup.Kind
		want adapter.SkipCause
		ok   bool
	}{
		{warmup.KindProgramNotStarted, adapter.SkipCauseEnvironmentNotReady, true},
		{warmup.KindDependency, adapter.SkipCauseEnvironmentNotReady, true},
		{warmup.KindInfrastructure, adapter.SkipCauseEnvironmentNotReady, true},
		{warmup.KindCandidateDefect, adapter.SkipCauseCandidateDefect, true},
		// 以下三个必须落未知：Unspecified 是「没给码」，Unknown 是「没登记的码」，
		// Transient 是「抖动」—— 三者都不能冒充一个确定的原因。
		{warmup.KindTransient, adapter.SkipCauseUnclassified, false},
		{warmup.KindUnspecified, adapter.SkipCauseUnclassified, false},
		{warmup.KindUnknown, adapter.SkipCauseUnclassified, false},
	}
	if len(cases) != 7 {
		t.Fatalf("warmup.Kind 有 7 个取值，用例覆盖 %d 个", len(cases))
	}
	for _, tc := range cases {
		err := warmup.NewCodedError(tc.kind, "x", nil)
		got, ok := skipCauseOfWarmup(err)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("Kind %q 映射错误：得到 (%q,%v)，期望 (%q,%v)", tc.kind, got, ok, tc.want, tc.ok)
		}
	}
	// 非 warmup 错误：无映射。
	if _, ok := skipCauseOfWarmup(errors.New("普通错误")); ok {
		t.Fatal("非结构化错误不得被映射")
	}
	// nil：无映射（不得 panic）。
	if _, ok := skipCauseOfWarmup(nil); ok {
		t.Fatal("nil 错误不得被映射")
	}
}

// TestServeEvaluatorMarksEveryWiringGap 断言 serve 路径的 5 处接线缺口都置位 Wiring。
//
// # 为什么既要行为断言又要结构断言
//
// 行为断言只能覆盖「构造得出来的」那几处（adapter 为空 / 未注入引擎 / 无句柄提供者）。
// 另两处（Start 报成功却没登记句柄、采样引擎没返回结果）需要更重的假件，而它们
// **恰恰最容易被漏掉**：改代码时把 `Wiring: true` 删掉，行为断言仍绿。
// 结构断言盯住「5 处都置位」这个事实本身。
func TestServeEvaluatorMarksEveryWiringGap(t *testing.T) {
	// 行为：adapter 为空。
	if out := (&ServeEvaluator{}).Evaluate(nil, benchmark.ServeRunSpec{}); !out.Wiring || out.Err == nil {
		t.Fatalf("adapter 为空必须置 Wiring，实际 %+v", out)
	}
	// 行为：未注入采样引擎。
	if out := (&ServeEvaluator{Adapter: &fakeAdapter{}}).Evaluate(nil, benchmark.ServeRunSpec{}); !out.Wiring || out.Err == nil {
		t.Fatalf("未注入 Runner 必须置 Wiring，实际 %+v", out)
	}
	// 行为：适配器没实现句柄提供者（fakeAdapter 没有 ServeHandleProvider）。
	// Runner 用「类型正确、值为 nil 的指针」占位：它只为通过 `Runner == nil` 这道判空，
	// 而本用例在取句柄那一步就返回了，采样引擎不会被调用。
	var neverCalled *benchmark.Engine
	if out := (&ServeEvaluator{Adapter: &fakeAdapter{}, Runner: neverCalled}).Evaluate(
		&adapter.Context{}, benchmark.ServeRunSpec{}); !out.Wiring {
		t.Fatalf("无句柄提供者必须置 Wiring，实际 %+v", out)
	}
	// 行为：多 Object 的显式执行请求必须在绑定阶段被拒绝（P4 单 Object 执行边界）。
	multi := benchmark.RunSpec{Objects: model.ObjectRefs{
		model.ProgramObject("a"), model.ProgramObject("b"),
	}}
	if out := (&ServeEvaluator{}).Evaluate(nil, benchmark.ServeRunSpec{RunSpec: multi}); !out.Wiring || out.Err == nil {
		t.Fatalf("多 Object 必须置 Wiring 并报错，实际 %+v", out)
	}
	// 结构：源码里恰好有 6 处 Wiring: true（Evaluate 的 6 个 return）。
	src, err := os.ReadFile("serve_evaluator.go")
	if err != nil {
		t.Fatalf("读取 serve_evaluator.go 失败: %v", err)
	}
	if n := strings.Count(string(src), "Wiring: true"); n != 6 {
		t.Fatalf("接线缺口必须恰好 6 处置位（新增/删除缺口时同步改本断言），实际 %d 处", n)
	}
}

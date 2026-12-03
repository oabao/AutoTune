package agent

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件守住 P2：**源码候选必须与参数候选同口径评价**。
//
// 事故模型（这个用例就是为它写的）：参数候选在 serve 模式下拿到的是压测客户端产出的
// latency_p99_ms / cpu_seconds，而源码候选如果仍旧走 once 自测量，拿到的是被测程序
// 自报的 latency_ms / memory_bytes。两者指标名完全不同 ⇒ evaluator 的回归判定
// `cand > base*(1+0.30)` 找不到同名基线 ⇒ 整段跳过 ⇒ **一个明显变慢的源码候选会被判
// VALID**。这不会报错，报告看起来完全正常，是最难被发现的一类缺陷。
//
// 同时守住另一半：源码候选**绝不能**走分布式分发。worktree 只存在于宿主磁盘，
// 远端 worker 上没有这个目录，分发过去的唯一结果是「入口文件不存在」的二次失败。
// 这里用 panicDispatcher（任何分发调用都会 nil-deref panic）作为硬证据。

// TestSourceCandidateUsesServeEvaluation 证明 serve 模式下源码候选走 ServeEvaluator。
func TestSourceCandidateUsesServeEvaluation(t *testing.T) {
	ad := &serveStubAdapter{}
	runner := &fakeAgentServeRunner{summary: serveSummary(map[string]float64{
		"latency_p99_ms": 12, "throughput": 900, "cpu_seconds": 1.5,
	})}
	r := New(enabledGateway(), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-serve-agent"})
	r.SetTaskID("task-serve-agent")
	r.SetServeRunner(runner)
	r.SetEvalMode(benchmark.EvalModeServe)
	// 分发通道装上「一碰就 panic」的实现：serve 路径若误触分发，用例立刻红。
	r.SetDispatcher(panicDispatcher())

	got := r.evaluateSourceCandidate(serveAgentContext(t), "source-coding-agent", benchmark.EvalModeServe)

	if runner.calls != 1 {
		t.Fatalf("serve 模式下源码候选必须经 ServeRunner 采样一次，实际 %d 次", runner.calls)
	}
	if ad.startCalls != 1 || ad.stopCalls != 1 {
		t.Fatalf("serve 生命周期必须 1 次 Start + 1 次 Stop，实际 start=%d stop=%d", ad.startCalls, ad.stopCalls)
	}
	if got.result == nil || got.result.Metrics["latency_p99_ms"] == nil {
		t.Fatalf("源码候选应拿到与基线同名的 serve 指标（latency_p99_ms），实际 %+v", got.result)
	}
	if got.skipReason != "" {
		t.Fatalf("成功的采样不该有跳过原因，实际 %q", got.skipReason)
	}
}

// TestSourceCandidateMapsServeFailuresToSkip 证明三态翻译与参数候选一致：
// 窗口不足 / 基础设施失败都只跳过该候选，不升级成任务失败。
func TestSourceCandidateMapsServeFailuresToSkip(t *testing.T) {
	cases := []struct {
		name    string
		ad      *serveStubAdapter
		runner  *fakeAgentServeRunner
		wantSub []string
	}{
		{
			name:    "窗口不足",
			ad:      &serveStubAdapter{},
			runner:  &fakeAgentServeRunner{summary: &benchmark.ServeRunSummary{Windows: 2}, err: benchmark.ErrInsufficientWindows},
			wantSub: []string{"不可比", "跳过源码候选", "2 个窗口"},
		},
		{
			name:    "基础设施失败",
			ad:      &serveStubAdapter{startErr: errStub("镜像缺失")},
			runner:  &fakeAgentServeRunner{},
			wantSub: []string{"无法执行", "跳过源码候选", "镜像缺失"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := New(enabledGateway(), tc.ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
			r.SetServeRunner(tc.runner)
			r.SetDispatcher(panicDispatcher())

			got := r.evaluateSourceCandidate(serveAgentContext(t), "source-x", benchmark.EvalModeServe)

			if got.result != nil {
				t.Fatalf("%s 不该产出可打分结果", tc.name)
			}
			for _, sub := range tc.wantSub {
				if !strings.Contains(got.skipReason, sub) {
					t.Fatalf("跳过原因应包含 %q，实际 %q", sub, got.skipReason)
				}
			}
		})
	}
}

// errStub 是一个可读的 error（避免在表驱动里塞 errors.New 造成的不可读输出）。
type errStub string

func (e errStub) Error() string { return string(e) }

// TestEvaluateSourceCandidateOnceModeDoesNotDispatch 证明 once 模式下源码候选
// 仍然「进程内执行、不分发」（worktree 不在远端 worker 上）。
func TestEvaluateSourceCandidateOnceModeDoesNotDispatch(t *testing.T) {
	// onceStubAdapter 的正确性前置检查直接失败 ⇒ RunBenchmark 会在前置检查处带着结果返回。
	// 这同时证明两件事：once 路径真的被走到了，且没有触碰 serve / 分发。
	serveRunner := &fakeAgentServeRunner{}
	r := New(enabledGateway(), onceStubAdapter{}, benchmark.NewEngineWithRounds(1), benchmark.Workload{}, benchmark.RunSpec{})
	r.SetServeRunner(serveRunner)
	r.SetDispatcher(panicDispatcher())

	got := r.evaluateSourceCandidate(&adapter.Context{WorkDir: t.TempDir()}, "source-x", benchmark.EvalModeOnce)

	if got.skipReason != "" {
		t.Fatalf("once 路径不应跳过：%q", got.skipReason)
	}
	if got.result == nil {
		t.Fatalf("once 路径应产出结果（正确性失败也算有数据）")
	}
	if got.result.Status != benchmark.StatusCorrectnessFailed {
		t.Fatalf("应走 once 自测量路径，实际状态 %q", got.result.Status)
	}
	if serveRunner.calls != 0 {
		t.Fatalf("once 模式不得触达 ServeRunner，实际 %d 次", serveRunner.calls)
	}
}

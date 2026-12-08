package agentwiring

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/jsadapter"
	"rsi-platform/internal/agent"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件守住「候选失败的原因必须出现在事件流里」。
//
// # 为什么这件事值得单独一条端到端用例
//
// 真实事故：候选配了 gc_interval，适配器把它拼进 NODE_OPTIONS，node 拒绝启动（exit 9），
// Benchmark 拿不到任何指标。事件流里只有一行：
//
//	候选 cand-6bd → INVALID（(无指标)）
//
// 于是「平台注入了非法 flag」被读成「模型生成的候选质量差」，靠人工逐个复跑才定位到。
// 一个 reason 字段就能把这条链路的排查成本从「几小时」降到「一眼」。
//
// 这条用例刻意用**真实 node + 真实 jsadapter** 制造同一种失败（通过 ctx.Environment
// 注入非法 NODE_OPTIONS），而不是造假一个 CorrectnessResult：只有真的让进程起不来，
// 才能证明「适配器 error → engine reason → Evaluation.Reason → 事件文案」整条链是通的。

// reasonProbeProject 造一个最小 Node 工程（能被 jsadapter 探测到入口）。
func reasonProbeProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"package.json": `{"name":"reason-probe","version":"1.0.0","main":"index.js"}`,
		"index.js": `console.log(JSON.stringify({
  status: 'ok', latency_ms: 1, cpu_seconds: 0, throughput: 1,
  memory_bytes: 1, checksum: 'c0', correctness: true,
}));
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("写入 %s 失败: %v", name, err)
		}
	}
	return dir
}

// TestEvaluationSummarySurfacesAdapterReason 覆盖「进程起不来」这一整条原因链路。
func TestEvaluationSummarySurfacesAdapterReason(t *testing.T) {
	requireNodeBinary(t)
	dir := reasonProbeProject(t)

	// ctx.Environment 在 runtimeEnv 里最后追加（优先级最高），因此它会把适配器自己算好的
	// NODE_OPTIONS 覆盖成这个非法值 —— 这与修前「适配器把非法 flag 拼进 NODE_OPTIONS」
	// 产生的失败形态完全一致（node exit 9）。
	actx := &adapter.Context{
		WorkDir:     dir,
		Environment: map[string]string{"NODE_OPTIONS": "--gc-interval=1000"},
	}
	res, err := benchmark.NewEngineWithRounds(1).
		RunBenchmark(jsadapter.New(), actx, benchmark.Workload{}, benchmark.RunSpec{})
	if err != nil {
		t.Fatalf("RunBenchmark 不应因正确性失败返回 error: %v", err)
	}
	if res.Correctness.Passed {
		t.Fatalf("非法 NODE_OPTIONS 应导致正确性失败（这本身也是回归信号：修好后正常配置不该失败）")
	}
	if !strings.Contains(res.Correctness.Reason, "not allowed in NODE_OPTIONS") {
		t.Fatalf("引擎层应保留适配器给出的失败原因，实际 %q", res.Correctness.Reason)
	}

	evaluation := optimizer.Evaluate(res, map[string]float64{"cpu_seconds": 1}, &optimizer.Goal{Minimize: []string{"cpu_seconds"}})
	if evaluation.Classification != optimizer.ClassInvalid {
		t.Fatalf("应判 INVALID，实际 %s", evaluation.Classification)
	}
	if !strings.Contains(evaluation.Reason, "not allowed in NODE_OPTIONS") {
		t.Fatalf("Evaluation 应透传原因，实际 %q", evaluation.Reason)
	}

	// 事件文案必须同时给出分类、指标口径与原因 —— 三者缺一都会让排查重新变成猜。
	line := agent.EvaluationSummary("候选 cand-test", evaluation)
	for _, want := range []string{"INVALID", "无指标", "原因：", "not allowed in NODE_OPTIONS"} {
		if !strings.Contains(line, want) {
			t.Fatalf("事件文案缺少 %q，实际：%s", want, line)
		}
	}
	t.Logf("事件文案：%s", line)
}

// TestEvaluationSummaryOmitsReasonWhenAbsent 验证 VALID 候选不会带空的「原因：」尾巴。
func TestEvaluationSummaryOmitsReasonWhenAbsent(t *testing.T) {
	ev := &optimizer.Evaluation{Classification: optimizer.ClassValid, Metrics: map[string]float64{"cpu_seconds": 1}}
	line := agent.EvaluationSummary("候选 cand-ok", ev)
	if strings.Contains(line, "原因：") {
		t.Fatalf("没有原因时不应输出「原因：」：%s", line)
	}
	if !strings.Contains(line, "VALID") {
		t.Fatalf("文案应含分类：%s", line)
	}
	// nil 评价不得 panic（防御性：调用方可能传 nil）。
	if got := agent.EvaluationSummary("候选 x", nil); !strings.Contains(got, "无评价结果") {
		t.Fatalf("nil 评价应给出可读文案，实际 %q", got)
	}
}

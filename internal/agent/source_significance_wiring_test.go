package agent

import (
	"context"
	"math"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
)

// 本文件守住 agent 路径上「基线采样分布被线程化到源码候选评价」这条**接线**。
//
// # 为什么需要它
//
// 统计显著判定是双样本检验：只要调用方少传了 baselineStats，判定就静默退化成
// 「基线样本不足 ⇒ PROMISING」，而报告表面完全正常（有分类、有指标、有事件）。
// 这种接线缺陷不会崩、不会报警，只有端到端跑一次并断言「显著退化必须判 REGRESSION」
// 才能发现。规则化 Engine 侧由 engine_significance_wiring_test.go 守住，
// agent 侧的源码候选（runSourceOptimization → EvaluateWithBaselineStats）由本文件守住。

// newSourceSignificanceFixture 与 newSourceE2E 同构，但采样轮次为 3（统计判定的前提）。
func newSourceSignificanceFixture(t *testing.T) (*Runner, *sourceE2EAdapter, string) {
	t.Helper()
	r, ad, work := newSourceE2E(t)
	// 换掉 1 轮的引擎：StatisticsConfidence 需要 >=3 轮（D04 §11.2 初筛粒度）。
	r.bench = benchmark.NewEngineWithRounds(3)
	return r, ad, work
}

// metricStatsFixture 构造一条指标统计量（均值/总体标准差与 benchmark.computeStats 同口径）。
func metricStatsFixture(values ...float64) benchmark.MetricStats {
	n := len(values)
	mean := 0.0
	for _, v := range values {
		mean += v
	}
	mean /= float64(n)
	variance := 0.0
	for _, v := range values {
		variance += (v - mean) * (v - mean)
	}
	variance /= float64(n)
	return benchmark.MetricStats{
		Values: append([]float64(nil), values...),
		Mean:   mean,
		Median: mean,
		StdDev: math.Sqrt(variance),
	}
}

// TestRunSourceOptimizationThreadsBaselineDistribution 是 agent 侧的接线守卫。
//
// 破坏方式与预期红灯（已实测）：把 agent.go 里源码候选的评价改回
// `optimizer.Evaluate(run.result, baseline, goal)`（只传均值）→ 本用例在
// 「显著退化应判 REGRESSION」处红，实际 PROMISING + 「样本量不足」。
func TestRunSourceOptimizationThreadsBaselineDistribution(t *testing.T) {
	r, ad, work := newSourceSignificanceFixture(t)

	actx := &adapter.Context{ProgramID: "stub", TaskID: "task-source-sig", WorkDir: work}
	goal := &optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}
	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate

	// 基线 ~0.001（带抖动），候选由桩适配器固定报 0.01 ⇒ 相对退化 ~900%，必然显著。
	baseline := map[string]float64{"cpu_seconds": 0.001}
	baselineStats := map[string]benchmark.MetricStats{
		"cpu_seconds": metricStatsFixture(0.0008, 0.0010, 0.0012),
	}

	if err := r.runSourceOptimization(context.Background(), goal, baseline, baselineStats,
		nil, actx, cm, &evals, benchmark.EvalModeOnce); err != nil {
		t.Fatalf("源码优化失败: %v", err)
	}
	if ad.benchCalls < 3 {
		t.Fatalf("候选应至少采样 3 轮（统计判定前提），实际 %d", ad.benchCalls)
	}
	if len(evals) != 1 {
		t.Fatalf("应产出 1 个源码候选评价，实际 %d", len(evals))
	}

	ev := evals[0].Evaluation
	if ev.Classification != optimizer.ClassRegression {
		t.Fatalf("cpu_seconds 从 ~0.001 涨到 0.01（约 900%%）时必须判 REGRESSION，实际 %s（reason=%q）。\n"+
			"若为 PROMISING 且 reason 提到「样本量不足」，说明 agent 没有把基线采样分布传给 "+
			"EvaluateWithBaselineStats —— 统计判定在 agent 路径上没生效",
			ev.Classification, ev.Reason)
	}
	for _, want := range []string{"Bootstrap", "Welch"} {
		if !strings.Contains(ev.Reason, want) {
			t.Errorf("reason 应含 %q（证明判定来自统计检验而非零方差回退）：%s", want, ev.Reason)
		}
	}
}

// TestRunBaselineWithStatsKeepsDistribution 守住「基线采集不再只剩均值」。
//
// 同一个 runBaseline 如果退化成只返回均值，上面的接线守卫依然会红，
// 但这条用例把根因直接钉在采集环节（reason 里能看到是「采集丢了分布」而不是「传参丢了」）。
func TestRunBaselineWithStatsKeepsDistribution(t *testing.T) {
	r, ad, work := newSourceSignificanceFixture(t)
	actx := &adapter.Context{ProgramID: "stub", TaskID: "task-baseline-stats", WorkDir: work}

	means, stats, err := r.runBaselineWithStats(actx)
	if err != nil {
		t.Fatalf("基线采集失败: %v", err)
	}
	if ad.benchCalls != 3 {
		t.Fatalf("基线应采样 3 轮，实际 %d", ad.benchCalls)
	}
	if len(means) == 0 {
		t.Fatal("基线均值不能为空")
	}
	if len(stats) != len(means) {
		t.Fatalf("每个均值都必须配一份分布：means=%d stats=%d", len(means), len(stats))
	}
	for name, st := range stats {
		if len(st.Values) != 3 {
			t.Errorf("基线指标 %s 应保留 3 个采样值，实际 %d（分布丢了就做不了统计检验）",
				name, len(st.Values))
		}
		if st.Mean != means[name] {
			t.Errorf("基线指标 %s 的分布均值 %v 与均值表 %v 不一致（必须来自同一次采集）",
				name, st.Mean, means[name])
		}
	}
}

// 让 llm 包在本文件被引用（newSourceE2E 内部用它构造 Gateway，这里显式断言其可用）。
var _ = llm.RoleDefault

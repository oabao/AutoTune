package controlplane

// N7 修复的供给侧契约测试。
//
// 复现文件（n7_workpoint_missing_repro_test.go）只证明「nil 不 panic」。
// 那只修了一半：`WORKPOINT_EVALUATOR_MISSING` 永远成立的话，
// 「声明了目标工作点」这件事等于永久不可判定 —— 一种更安静的失败。
//
// 因此本文件钉住默认实现的**语义**：
//
//	「达到目标工作点」到底是什么意思？
//
// 答案写在这里，实现必须逐条满足。任何一条被放松（例如去掉样本量要求、
// 或只看单轮峰值），下面的用例都会红。

import (
	"context"
	"math"
	"testing"

	"rsi-platform/internal/experiment"
)

// wpSamples 按「轮次 → 取值表」构造样本（首轮自动标冷启动，与生产一致）。
func wpSamples(rows ...map[string]float64) []experiment.MetricSample {
	out := make([]experiment.MetricSample, 0, len(rows))
	for i, r := range rows {
		out = append(out, experiment.NewMetricSample(i+1, r))
	}
	return out
}

// ============================================================
// ① 基本达标 / 未达标
// ============================================================

// TestN7DefaultEvaluatorSustainedPassIsReached 稳态达标 ⇒ true，actual 为中位数。
func TestN7DefaultEvaluatorSustainedPassIsReached(t *testing.T) {
	samples := wpSamples(
		map[string]float64{"throughput": 100},
		map[string]float64{"throughput": 110},
		map[string]float64{"throughput": 120},
	)
	ok, actual := DefaultWorkPointEvaluator(100, samples)
	if !ok {
		t.Fatalf("三轮全部 ≥ 目标应判达标，实际 actual=%.2f", actual)
	}
	// 中位数而不是均值：均值 110 与中位数 110 恰好相同，所以补一组偏斜的
	ok2, actual2 := DefaultWorkPointEvaluator(100, wpSamples(
		map[string]float64{"throughput": 100},
		map[string]float64{"throughput": 100},
		map[string]float64{"throughput": 1000},
	))
	if !ok2 {
		t.Fatal("两轮 100 + 一轮 1000 应达标")
	}
	if actual2 != 100 {
		t.Fatalf("actual 应为**中位数** 100（均值 400 会被单轮离群拉偏），实际 %.2f", actual2)
	}
}

// TestN7DefaultEvaluatorBelowTargetFails 中位数不达目标 ⇒ false。
func TestN7DefaultEvaluatorBelowTargetFails(t *testing.T) {
	ok, actual := DefaultWorkPointEvaluator(100, wpSamples(
		map[string]float64{"throughput": 80},
		map[string]float64{"throughput": 90},
		map[string]float64{"throughput": 95},
	))
	if ok {
		t.Fatal("中位数 90 < 目标 100 不应判达标")
	}
	if actual != 90 {
		t.Fatalf("actual 应为 90，实际 %.2f", actual)
	}
}

// ============================================================
// ② 样本量：判不出来不许判「达标」
// ============================================================

// TestN7DefaultEvaluatorRequiresMinRepeats 有效样本不足 ⇒ false。
//
// 2 个样本的「中位数」是两数均值，方差极大 —— 拿它宣布达标
// 就是用一个不可信的数字做决策。
func TestN7DefaultEvaluatorRequiresMinRepeats(t *testing.T) {
	for n := 0; n <= experiment.MinRepeats-1; n++ {
		rows := make([]map[string]float64, 0, n)
		for i := 0; i < n; i++ {
			rows = append(rows, map[string]float64{"throughput": 10000})
		}
		if ok, _ := DefaultWorkPointEvaluator(1, wpSamples(rows...)); ok {
			t.Fatalf("只有 %d 个有效样本却判达标（MinRepeats=%d）", n, experiment.MinRepeats)
		}
	}
}

// TestN7DefaultEvaluatorIgnoresUnusableSamples 不可用样本不参与、也不计入样本量。
//
// 崩溃轮次若被算进来，会以「0 吞吐」拉低中位数 ——
// 把「没测到」惩罚成「测到了但慢」。
func TestN7DefaultEvaluatorIgnoresUnusableSamples(t *testing.T) {
	samples := wpSamples(
		map[string]float64{"throughput": 200},
		map[string]float64{"throughput": 200},
		map[string]float64{"throughput": 200},
		map[string]float64{"throughput": 0}, // 崩溃轮：值为 0 且标不可用
	)
	samples[3].Unusable = true

	ok, actual := DefaultWorkPointEvaluator(150, samples)
	if !ok {
		t.Fatalf("3 个可用样本均 200 应达标，实际 actual=%.2f", actual)
	}
	if actual != 200 {
		t.Fatalf("不可用样本不得拉低中位数，actual=%.2f", actual)
	}

	// 反向：可用样本只有 2 个（第 3 个不可用）⇒ 样本量不足，不许达标
	samples2 := wpSamples(
		map[string]float64{"throughput": 200},
		map[string]float64{"throughput": 200},
		map[string]float64{"throughput": 200},
	)
	samples2[2].Unusable = true
	if ok, _ := DefaultWorkPointEvaluator(150, samples2); ok {
		t.Fatal("只剩 2 个可用样本应判「判不出」，不能达标")
	}
}

// ============================================================
// ③ 持续性：单轮冲高不算达标
// ============================================================

// TestN7DefaultEvaluatorRejectsSinglePeak 是「多维/持续」判定的核心用例。
//
// 三轮 200 / 10 / 10，目标 100：
//   · 中位数 = 10 < 100        ⇒ 不达标
// 若实现只看「max ≥ target」或「均值 ≥ target」（均值 73.3 也 < 100 但换组数据就过），
// 就会把「曾经冲到过一次」当成「达到工作点」。
func TestN7DefaultEvaluatorRejectsSinglePeak(t *testing.T) {
	ok, actual := DefaultWorkPointEvaluator(100, wpSamples(
		map[string]float64{"throughput": 200},
		map[string]float64{"throughput": 10},
		map[string]float64{"throughput": 10},
	))
	if ok {
		t.Fatalf("单轮冲高、其余远低于目标不应达标（actual=%.2f）", actual)
	}
}

// TestN7DefaultEvaluatorSustainedRatioBoundary 钉住达标轮次占比的下限。
//
// n=3：2 轮达标 ⇒ 2/3 ≥ 2/3 ⇒ 达标
//      1 轮达标 ⇒ 1/3 < 2/3 ⇒ 不达标
func TestN7DefaultEvaluatorSustainedRatioBoundary(t *testing.T) {
	// 中位数必须 ≥ 目标，所以构造「2 高 1 低」且中位数仍达标
	twoOfThree := wpSamples(
		map[string]float64{"throughput": 120},
		map[string]float64{"throughput": 110},
		map[string]float64{"throughput": 40}, // 低于目标，但中位数 110 仍达标
	)
	if ok, actual := DefaultWorkPointEvaluator(100, twoOfThree); !ok {
		t.Fatalf("3 轮中 2 轮达标（占比 2/3）应判达标，实际 actual=%.2f", actual)
	}

	oneOfThree := wpSamples(
		map[string]float64{"throughput": 300},
		map[string]float64{"throughput": 40},
		map[string]float64{"throughput": 30},
	)
	if ok, actual := DefaultWorkPointEvaluator(100, oneOfThree); ok {
		t.Fatalf("3 轮只 1 轮达标（占比 1/3）不应达标，actual=%.2f", actual)
	}
}

// TestN7DefaultEvaluatorSustainedRatioIsIndependentOfMedian 把「占比」
// 与「中位数」两个条件**解耦**验证。
//
// 4 轮 200/200/10/10，目标 100：
//   · 中位数 = (200+10)/2 = 105 ≥ 100  ⇒ 中位数这一关**过**
//   · 达标轮次 2/4 = 0.5 < 2/3         ⇒ 占比这一关**不过**
//
// 结论必须是「不达标」。若实现只判中位数（或把占比条件写死为真），
// 这条会红 —— 而「一半轮次跑不动」恰恰是容量不足的典型形态，
// 只看中位数会把它放过。
func TestN7DefaultEvaluatorSustainedRatioIsIndependentOfMedian(t *testing.T) {
	samples := wpSamples(
		map[string]float64{"throughput": 200},
		map[string]float64{"throughput": 200},
		map[string]float64{"throughput": 10},
		map[string]float64{"throughput": 10},
	)
	ok, actual := DefaultWorkPointEvaluator(100, samples)
	if ok {
		t.Fatalf("中位数 105 达标但仅一半轮次达标（0.5 < 2/3），不应判达标（actual=%.2f）", actual)
	}
	if actual != 105 {
		t.Fatalf("actual 应为中位数 105，实际 %.2f（actual 要能解释「差在哪」）", actual)
	}
}

// ============================================================
// ④ 契约维度：延迟
// ============================================================

// TestN7DefaultEvaluatorRejectsInvalidLatency 达标轮次里延迟是 NaN ⇒ 不达标。
//
// 「吞吐达标但数据脏」不能当达标：NaN 会一路带到统计层，
// 报告显示「该项无法计算」，看起来像统计层 bug。
func TestN7DefaultEvaluatorRejectsInvalidLatency(t *testing.T) {
	samples := wpSamples(
		map[string]float64{"throughput": 120, "latency_p99": 10},
		map[string]float64{"throughput": 120, "latency_p99": math.NaN()},
		map[string]float64{"throughput": 120, "latency_p99": 10},
	)
	if ok, actual := DefaultWorkPointEvaluator(100, samples); ok {
		t.Fatalf("达标轮次含 NaN 延迟不应判达标，actual=%.2f", actual)
	}

	// 非正延迟（采集端写 0 表示未测）同样不可用
	samples2 := wpSamples(
		map[string]float64{"throughput": 120, "latency_p99": 10},
		map[string]float64{"throughput": 120, "latency_p99": 0},
		map[string]float64{"throughput": 120, "latency_p99": 10},
	)
	if ok, _ := DefaultWorkPointEvaluator(100, samples2); ok {
		t.Fatal("达标轮次含 0 延迟不应判达标")
	}
}

// TestN7DefaultEvaluatorHonoursMaxLatency 领域阈值一旦配置必须生效。
//
// 平台默认不猜阈值，但配置了就**必须**据它判定 ——
// 否则「无效配置永远不会生效」，比不提供配置更坏。
func TestN7DefaultEvaluatorHonoursMaxLatency(t *testing.T) {
	c := DefaultWorkPointCriteria()
	c.MaxLatency = 50
	ev := NewWorkPointEvaluator(c)

	slow := wpSamples(
		map[string]float64{"throughput": 120, "latency_p99": 80},
		map[string]float64{"throughput": 120, "latency_p99": 85},
		map[string]float64{"throughput": 120, "latency_p99": 90},
	)
	if ok, actual := ev(100, slow); ok {
		t.Fatalf("p99=80~90 超过 MaxLatency=50 不应达标（actual=%.2f）", actual)
	}

	fast := wpSamples(
		map[string]float64{"throughput": 120, "latency_p99": 10},
		map[string]float64{"throughput": 120, "latency_p99": 20},
		map[string]float64{"throughput": 120, "latency_p99": 30},
	)
	if ok, actual := ev(100, fast); !ok {
		t.Fatalf("p99 ≤ 50 应达标，actual=%.2f", actual)
	}
}

// TestN7DefaultEvaluatorLatencyUnobservedDoesNotFail 延迟完全没采到 ⇒ 不因它失败。
//
// 契约完整性由节点 12 的 INCOMPLETE_METRICS 保证。这里再判一次
// 等于对同一个问题重复惩罚，且会把「程序本来就不报延迟」的候选
// 全部判不达标。
func TestN7DefaultEvaluatorLatencyUnobservedDoesNotFail(t *testing.T) {
	samples := wpSamples(
		map[string]float64{"throughput": 120},
		map[string]float64{"throughput": 120},
		map[string]float64{"throughput": 120},
	)
	if ok, actual := DefaultWorkPointEvaluator(100, samples); !ok {
		t.Fatalf("未观测到延迟指标不应否决达标结论，actual=%.2f", actual)
	}
}

// ============================================================
// ⑤ 契约维度：并发度
// ============================================================

// TestN7DefaultEvaluatorHonoursMinConcurrency 并发度下限一旦配置必须生效。
//
// 语义：目标工作点是「在目标并发下达到目标吞吐」。
// 若实际只跑到 4 并发就报出 100 吞吐（远低于配置的 8），
// 那不是「达到工作点」，是「负载没压上去」。
func TestN7DefaultEvaluatorHonoursMinConcurrency(t *testing.T) {
	c := DefaultWorkPointCriteria()
	c.MinConcurrency = 8
	ev := NewWorkPointEvaluator(c)

	low := wpSamples(
		map[string]float64{"throughput": 120, "concurrency": 4},
		map[string]float64{"throughput": 120, "concurrency": 4},
		map[string]float64{"throughput": 120, "concurrency": 4},
	)
	if ok, actual := ev(100, low); ok {
		t.Fatalf("并发度 4 < 下限 8 不应达标（actual=%.2f）", actual)
	}

	enough := wpSamples(
		map[string]float64{"throughput": 120, "concurrency": 8},
		map[string]float64{"throughput": 120, "concurrency": 12},
		map[string]float64{"throughput": 120, "concurrency": 16},
	)
	if ok, actual := ev(100, enough); !ok {
		t.Fatalf("并发度 ≥ 8 应达标，actual=%.2f", actual)
	}
}

// ============================================================
// ⑥ 指标定位：不许张冠李戴
// ============================================================

// TestN7DefaultEvaluatorNeverUsesLatencyAsThroughput 只有延迟指标 ⇒ 判不出，不是 «达标»。
//
// 若实现退回「用第一个数值指标」，延迟 120 ≥ 目标 100 就变成「达标」——
// 这类张冠李戴的结论在报告里看起来完全正常。
func TestN7DefaultEvaluatorNeverUsesLatencyAsThroughput(t *testing.T) {
	samples := wpSamples(
		map[string]float64{"latency_p99": 120},
		map[string]float64{"latency_p99": 120},
		map[string]float64{"latency_p99": 120},
	)
	if ok, actual := DefaultWorkPointEvaluator(100, samples); ok {
		t.Fatalf("没有吞吐指标却判达标（把延迟当吞吐了），actual=%.2f", actual)
	}
}

// TestN7DefaultEvaluatorKeySelectionIsDeterministic 指标名的选择只看配置顺序。
//
// 同一批样本打乱顺序后结论必须一致 —— 结论不能依赖切片排列。
func TestN7DefaultEvaluatorKeySelectionIsDeterministic(t *testing.T) {
	a := wpSamples(
		map[string]float64{"throughput": 100, "qps": 9999},
		map[string]float64{"throughput": 100, "qps": 9999},
		map[string]float64{"throughput": 100, "qps": 9999},
	)
	b := wpSamples(
		map[string]float64{"throughput": 100, "qps": 9999},
		map[string]float64{"throughput": 100, "qps": 9999},
		map[string]float64{"throughput": 100, "qps": 9999},
	)
	// 目标 200：若误选 qps（9999）会判达标；正确选 throughput（100）则不达标
	okA, actA := DefaultWorkPointEvaluator(200, a)
	okB, actB := DefaultWorkPointEvaluator(200, b)
	if okA != okB || actA != actB {
		t.Fatalf("同一批数据结论不一致：%v/%.2f vs %v/%.2f", okA, actA, okB, actB)
	}
	if okA {
		t.Fatal("应使用候选列表里优先的 throughput，而不是 qps")
	}
	if actA != 100 {
		t.Fatalf("actual 应来自 throughput=100，实际 %.2f", actA)
	}
}

// ============================================================
// ⑦ 输入健壮性：非法目标不静默通过
// ============================================================

// TestN7DefaultEvaluatorRejectsIllegalTarget 非法目标 ⇒ false。
func TestN7DefaultEvaluatorRejectsIllegalTarget(t *testing.T) {
	samples := wpSamples(
		map[string]float64{"throughput": 100},
		map[string]float64{"throughput": 100},
		map[string]float64{"throughput": 100},
	)
	for _, target := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if ok, _ := DefaultWorkPointEvaluator(target, samples); ok {
			t.Fatalf("目标 %v 非法，不应判达标", target)
		}
	}
}

// TestN7DefaultEvaluatorDoesNotMutateSamples 判定不得修改入参。
//
// 上游可能还持有这些样本用于报告与审计（「这轮采了几个」vs「几个进统计」）。
func TestN7DefaultEvaluatorDoesNotMutateSamples(t *testing.T) {
	samples := wpSamples(
		map[string]float64{"throughput": 3},
		map[string]float64{"throughput": 1},
		map[string]float64{"throughput": 2},
	)
	before := make([]float64, len(samples))
	for i, s := range samples {
		before[i] = s.Values["throughput"]
	}
	DefaultWorkPointEvaluator(1, samples)
	for i, s := range samples {
		if s.Values["throughput"] != before[i] {
			t.Fatalf("第 %d 个样本被原地修改：%v → %v", i, before[i], s.Values["throughput"])
		}
	}
}

// ============================================================
// ⑧ 组装：默认实现必须真的能被注入到节点上
// ============================================================

// TestN7DefaultVerifyDepsInjectsEvaluator 钉住「组装不忘注入」。
func TestN7DefaultVerifyDepsInjectsEvaluator(t *testing.T) {
	deps := DefaultVerifyDeps()
	if deps.WorkPointEvaluator == nil {
		t.Fatal("DefaultVerifyDeps 必须带非 nil 判定器（否则生产仍会 BLOCKED）")
	}
	if deps.TargetWorkPoint != 0 {
		t.Fatalf("DefaultVerifyDeps 不应替调用方决定目标工作点，实际 %v", deps.TargetWorkPoint)
	}
}

// TestN7DefaultVerifyDepsDrivesNodeToPASSED 端到端：节点用默认判定器能给出**结论**。
//
// 这是 N7 的收口断言：不再是 BLOCKED，不是一个 panic，
// 而是「PASSED」或「FAILED + WORKPOINT_NOT_REACHED」。
func TestN7DefaultVerifyDepsDrivesNodeToPASSED(t *testing.T) {
	deps := DefaultVerifyDeps()
	deps.TargetWorkPoint = 100
	carried := &StageOutput{Samples: wpSamples(
		map[string]float64{"throughput": 120},
		map[string]float64{"throughput": 130},
		map[string]float64{"throughput": 140},
	)}
	_, st, code, reason := nodeCheckWorkPoint(carried, StageDeps{Verify: deps},
		context.Background(), nil, nil)
	if st != experiment.NodePassed {
		t.Fatalf("默认判定器 + 达标样本应 PASSED，实际 %s/%s（%s）", st, code, reason)
	}
}

// TestN7DefaultVerifyDepsDrivesNodeToFailed 对照组：不达标 ⇒ FAILED 且带实际值。
func TestN7DefaultVerifyDepsDrivesNodeToFailed(t *testing.T) {
	deps := DefaultVerifyDeps()
	deps.TargetWorkPoint = 500
	carried := &StageOutput{Samples: wpSamples(
		map[string]float64{"throughput": 120},
		map[string]float64{"throughput": 130},
		map[string]float64{"throughput": 140},
	)}
	_, st, code, reason := nodeCheckWorkPoint(carried, StageDeps{Verify: deps},
		context.Background(), nil, nil)
	if st != experiment.NodeFailed || code != "WORKPOINT_NOT_REACHED" {
		t.Fatalf("未达标应 FAILED/WORKPOINT_NOT_REACHED，实际 %s/%s", st, code)
	}
	if reason == "" {
		t.Fatal("应说明未达标（含目标与实际值）")
	}
}

// TestN7MissingEvaluatorIsNotSilentlyReplaced 钉住「nil 不被默认值悄悄顶替」。
//
// 若 handler 在 nil 时自动塞一个默认实现，
// 「组装忘了注入」这个**真实缺陷**就再也观测不到了：
// 用户会看到一份基于「平台猜的定义」的结论，且无从知道。
// BLOCKED 才是诚实的处置。
func TestN7MissingEvaluatorIsNotSilentlyReplaced(t *testing.T) {
	carried := &StageOutput{Samples: wpSamples(
		map[string]float64{"throughput": 120},
		map[string]float64{"throughput": 130},
		map[string]float64{"throughput": 140},
	)}
	_, st, code, _ := nodeCheckWorkPoint(carried,
		StageDeps{Verify: VerifyDeps{TargetWorkPoint: 100}},
		context.Background(), nil, nil)
	if st == experiment.NodePassed {
		t.Fatal("nil 判定器被默认实现顶替了 ⇒ 「忘注入」变成不可观测的静默通过")
	}
	if st != experiment.NodeBlocked || code != "WORKPOINT_EVALUATOR_MISSING" {
		t.Fatalf("应 BLOCKED/WORKPOINT_EVALUATOR_MISSING，实际 %s/%s", st, code)
	}
}

package experiment

import (
	"strings"
	"testing"
)

// 本文件测试 ④-5c 的预热降级统计策略。
//
// 依据：codex 报告 03 的结论
//
//	「预热降级目前只有标记，尚未形成剔除、分层或最小有效样本策略。
//	  若后续评价层直接把所有样本混合计算，降级标记没有实际保护作用，
//	  尤其当降级与候选特征相关时会产生系统偏差。」
//
// 核心问题：降级样本能进主统计吗？
//
// 三个选项各有代价：
//
//	① 全部进主统计   ⇒ 冷启动样本拉低均值，候选被系统性低估
//	② 全部剔除       ⇒ n=3 时剔完只剩 0-1 个，样本不足
//	③ 分层           ⇒ 正确但复杂，且需要统计层支持
//
// 本实现的取舍：**降级样本不进主统计，且不够时明确判「需要补采样」**，
// 而不是「证据不足」（后者会让候选被放弃，而补采样可能就好了）。

// ------------------------------------------------------------
// 1. 降级样本不得混入主统计
// ------------------------------------------------------------

// TestDegradedSamplesExcludedFromPrimaryStats 验证降级样本被排除在主统计之外。
//
// 只标记不排除时，下游「把所有可用样本混算」的实现会照样污染 ——
// 标记本身不构成保护。
func TestDegradedSamplesExcludedFromPrimaryStats(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 100}),
		NewMetricSample(2, map[string]float64{"latency": 90}),
		NewMetricSample(3, map[string]float64{"latency": 95}),
	}
	degraded := MarkWarmupDegraded(samples, "预热抖动")

	sel := SelectSamplesForStats(degraded, nil)
	if len(sel.Primary) != 0 {
		t.Fatalf("降级样本全进了主统计（%d 个）：冷启动会拉低均值，候选被系统性低估", len(sel.Primary))
	}
	if len(sel.Excluded) != 3 {
		t.Fatalf("应记录 3 个被排除样本，实际 %d", len(sel.Excluded))
	}
}

// TestNormalSamplesAllInPrimary 是对照组：无降级时全部进主统计。
//
// 没有它，一个「永远排除所有样本」的实现也能让上一条通过 ——
// 而那会让所有实验都判样本不足。
func TestNormalSamplesAllInPrimary(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 100}),
		NewMetricSample(2, map[string]float64{"latency": 90}),
		NewMetricSample(3, map[string]float64{"latency": 95}),
	}
	sel := SelectSamplesForStats(samples, nil)
	if len(sel.Primary) != 3 {
		t.Fatalf("正常样本应全部进主统计，实际 %d", len(sel.Primary))
	}
	if len(sel.Excluded) != 0 {
		t.Fatalf("不该有排除项，实际 %d", len(sel.Excluded))
	}
}

// ------------------------------------------------------------
// 2. 样本不足时的判定：需要补采样，不是证据不足
// ------------------------------------------------------------

// TestInsufficientAfterExclusionNeedsSupplement 验证排除后不足时判「需要补采样」。
//
// 「证据不足」（INCONCLUSIVE）与「需要补采样」（NEEDS_SUPPLEMENT）的处置不同：
//
//	前者倾向于放弃这个候选（证据不够，别浪费时间）
//	后者明确要求再跑几轮（现有样本被污染，但补干净的样本就能判）
//
// 混用会让「预热抖了一下」的候选被直接放弃。
func TestInsufficientAfterExclusionNeedsSupplement(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 100}),
		NewMetricSample(2, map[string]float64{"latency": 90}),
		NewMetricSample(3, map[string]float64{"latency": 95}),
	}
	degraded := MarkWarmupDegraded(samples, "预热抖动")

	sel := SelectSamplesForStats(degraded, nil)
	verdict := sel.Verdict(MinRepeats)
	if verdict != StatsNeedSupplement {
		t.Fatalf("降级导致样本不足应判 NEEDS_SUPPLEMENT，实际 %s（判 INCONCLUSIVE 会让候选被放弃）", verdict)
	}
	if !strings.Contains(sel.Reason, "降级") {
		t.Fatalf("原因应说明是降级导致: %q", sel.Reason)
	}
}

// TestEnoughAfterExclusionIsUsable 验证排除后仍够数时正常可用。
func TestEnoughAfterExclusionIsUsable(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 100}),
		NewMetricSample(2, map[string]float64{"latency": 90}),
		NewMetricSample(3, map[string]float64{"latency": 95}),
		NewMetricSample(4, map[string]float64{"latency": 92}),
		NewMetricSample(5, map[string]float64{"latency": 94}),
	}
	// 只降级前 2 轮（模拟预热抖动只影响开头）
	degraded := samples
	degraded[0].WarmupDegraded = true
	degraded[1].WarmupDegraded = true

	sel := SelectSamplesForStats(degraded, nil)
	if sel.Verdict(3) != StatsUsable {
		t.Fatalf("剩余 3 个应判 USABLE，实际 %s（%s）", sel.Verdict(3), sel.Reason)
	}
	if len(sel.Primary) != 3 {
		t.Fatalf("主统计应有 3 个，实际 %d", len(sel.Primary))
	}
}

// ------------------------------------------------------------
// 3. 冷启动样本的单独处置
// ------------------------------------------------------------

// TestColdStartSamplesKeepable 验证首轮冷启动**默认保留**。
//
// 与降级不同：冷启动是**每轮实验都存在的正常现象**（预热正常时首轮
// 也偏冷）。默认剔除会让 n=3 永远只剩 2 个 —— 而 2 个低于下限。
//
// 所以冷启动只标记、不默认剔除；需要剔除时由调用方显式要求。
func TestColdStartSamplesKeepable(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 100}), // 自动标 ColdStart
		NewMetricSample(2, map[string]float64{"latency": 90}),
		NewMetricSample(3, map[string]float64{"latency": 95}),
	}
	sel := SelectSamplesForStats(samples, nil)
	if len(sel.Primary) != 3 {
		t.Fatalf("冷启动样本应默认保留（剔除会让 n=3 只剩 2），实际主统计 %d 个", len(sel.Primary))
	}
}

// TestColdStartExclusionOnRequest 验证显式要求时冷启动被剔除。
func TestColdStartExclusionOnRequest(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 100}),
		NewMetricSample(2, map[string]float64{"latency": 90}),
		NewMetricSample(3, map[string]float64{"latency": 95}),
		NewMetricSample(4, map[string]float64{"latency": 92}),
	}
	sel := SelectSamplesForStats(samples, &StatsSelectionPolicy{ExcludeColdStart: true})
	if len(sel.Primary) != 3 {
		t.Fatalf("应剔除首轮剩 3 个，实际 %d", len(sel.Primary))
	}
	for _, s := range sel.Primary {
		if s.ColdStart {
			t.Fatal("首轮仍在主统计里")
		}
	}
}

// ------------------------------------------------------------
// 4. 不可用样本优先剔除
// ------------------------------------------------------------

// TestUnusableExcludedRegardless 验证不可用样本无论策略如何都被剔除。
func TestUnusableExcludedRegardless(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 100}),
		{Round: 2, Values: map[string]float64{"latency": 90}, Unusable: true},
		NewMetricSample(3, map[string]float64{"latency": 95}),
		NewMetricSample(4, map[string]float64{"latency": 92}),
	}
	sel := SelectSamplesForStats(samples, &StatsSelectionPolicy{ExcludeColdStart: true})
	if len(sel.Primary) != 2 {
		t.Fatalf("应剩 2 个（3 个可用减首轮），实际 %d", len(sel.Primary))
	}
	for _, s := range sel.Primary {
		if s.Unusable {
			t.Fatal("不可用样本进了主统计")
		}
	}
}

// ------------------------------------------------------------
// 5. 全部降级：必须明确报出
// ------------------------------------------------------------

// TestAllDegradedIsLoud 验证全部样本降级时原因写得足够清楚。
//
// 这是排障的关键：看到「样本不足」要能立刻知道是
// 「预热抖了」而不是「采集端坏了」。
func TestAllDegradedIsLoud(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 100}),
		NewMetricSample(2, map[string]float64{"latency": 90}),
	}
	degraded := MarkWarmupDegraded(samples, "预热第 1 轮超时")
	sel := SelectSamplesForStats(degraded, nil)

	if sel.Verdict(3) != StatsNeedSupplement {
		t.Fatalf("判 %s", sel.Verdict(3))
	}
	if !strings.Contains(sel.Reason, "预热") {
		t.Fatalf("原因应指出是预热问题: %q", sel.Reason)
	}
	if sel.DegradedExcluded != 2 {
		t.Fatalf("应统计 2 个被排除的降级样本，实际 %d（报告要能展示剔除了几个）", sel.DegradedExcluded)
	}
}

// TestColdStartNotExcludedByDefaultExplicitly 是对 M6 变异的补测：
// 「冷启动默认剔除」必须被检出。
//
// 与 TestColdStartSamplesKeepable 的区别：那条用 3 个样本，
// 剔除首轮后剩 2 个 —— 只看「剩几个」时，若另一条规则
// 恰好也剔了一个，数字会吻合而掩盖错误。
// 这里用 4 个样本 + 断言「首轮是否还在主统计里」直接判定。
func TestColdStartNotExcludedByDefaultExplicitly(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 100}),
		NewMetricSample(2, map[string]float64{"latency": 90}),
		NewMetricSample(3, map[string]float64{"latency": 95}),
		NewMetricSample(4, map[string]float64{"latency": 92}),
	}
	sel := SelectSamplesForStats(samples, nil)
	if len(sel.Primary) != 4 {
		t.Fatalf("默认不该剔任何样本（含首轮），实际主统计 %d 个", len(sel.Primary))
	}
	found := false
	for _, s := range sel.Primary {
		if s.Round == 1 {
			found = true
		}
	}
	if !found {
		t.Fatal("首轮被默认剔除（会令 n 少 1，而首轮偏冷是常态不是异常）")
	}
	if sel.ColdStartExcluded != 0 {
		t.Fatalf("默认策略下不该有冷启动排除，实际 %d", sel.ColdStartExcluded)
	}
}

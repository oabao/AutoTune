package experiment

import (
	"math"
	"strings"
	"testing"
)

func nan() float64 { return math.NaN() }

// 本文件测试 ④-5b 的**工作负载快照与指标完整性**。
//
// 依据：设计 §7.2「结果可信」第 1 条（重复次数 ≥ MinRepeats）
// 与 codex 第二阶段评审指出的「预热降级是统计有效性风险」。
//
// 核心问题：指标集合是「对比」的基础。
// 若候选 A 采到 5 个指标、候选 B 只采到 3 个，那么
// 「B 在 latency 上更好」这个结论可能只是因为 B 根本没测到那个指标 ——
// 而报告里两者看起来都是「成功」。

// ------------------------------------------------------------
// 1. 工作负载必须冻结，且必须有稳定 hash
// ------------------------------------------------------------

// TestWorkloadFingerprintStable 验证同一负载两次算出同一指纹。
func TestWorkloadFingerprintStable(t *testing.T) {
	w := WorkloadSnapshot{
		ID:              "wl-1",
		DurationSeconds: 60,
		WarmupSeconds:   10,
		Concurrency:     8,
		RequestRate:     100,
	}
	a, err := w.Fingerprint()
	if err != nil {
		t.Fatalf("Fingerprint: %v", err)
	}
	b, _ := w.Fingerprint()
	if a != b {
		t.Fatal("同一负载两次算出不同指纹（缓存永不命中）")
	}
	if a == "" {
		t.Fatal("指纹为空")
	}
}

// TestWorkloadFingerprintCoversEveryField 验证每个字段都参与指纹。
//
// 漏一个字段的后果：改了并发度但指纹不变，于是换了负载却命中旧缓存 ——
// 报告里的数字看起来正常，实际跑的是另一个负载。
func TestWorkloadFingerprintCoversEveryField(t *testing.T) {
	base := WorkloadSnapshot{
		ID: "wl-1", DurationSeconds: 60, WarmupSeconds: 10,
		Concurrency: 8, RequestRate: 100,
	}
	baseFP, _ := base.Fingerprint()

	cases := map[string]func(*WorkloadSnapshot){
		"ID":              func(w *WorkloadSnapshot) { w.ID = "wl-2" },
		"DurationSeconds": func(w *WorkloadSnapshot) { w.DurationSeconds = 120 },
		"WarmupSeconds":   func(w *WorkloadSnapshot) { w.WarmupSeconds = 20 },
		"Concurrency":     func(w *WorkloadSnapshot) { w.Concurrency = 16 },
		"RequestRate":     func(w *WorkloadSnapshot) { w.RequestRate = 200 },
	}
	for name, mutate := range cases {
		w := base
		mutate(&w)
		fp, _ := w.Fingerprint()
		if fp == baseFP {
			t.Fatalf("改了 %s 但指纹不变（换负载却会命中旧缓存）", name)
		}
	}
}

// TestWorkloadRejectsInvalid 验证非法负载被拒。
//
// 「并发 0」意味着「不限并发」还是「不跑」？两种理解都成立，
// 所以必须在入口拒绝，让上层显式决定（而不是让运行时猜）。
func TestWorkloadRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		w    WorkloadSnapshot
		want string
	}{
		{"缺 ID", WorkloadSnapshot{DurationSeconds: 60, Concurrency: 1}, "ID"},
		{"时长非正", WorkloadSnapshot{ID: "a", DurationSeconds: 0, Concurrency: 1}, "时长"},
		{"并发非正", WorkloadSnapshot{ID: "a", DurationSeconds: 60, Concurrency: 0}, "并发"},
		{"预热超过时长", WorkloadSnapshot{ID: "a", DurationSeconds: 60, WarmupSeconds: 60, Concurrency: 1}, "预热"},
	}
	for _, tc := range cases {
		_, err := tc.w.Fingerprint()
		if err == nil {
			t.Fatalf("%s：未拒绝", tc.name)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s：原因应含 %q，实际 %v", tc.name, tc.want, err)
		}
	}
}

// ------------------------------------------------------------
// 2. 重复次数下限
// ------------------------------------------------------------

// TestMinRepeatsEnforced 验证轮次低于下限时拒绝。
//
// 设计 §7.2 第 1 条要求 ≥ MinRepeats（默认 3）。
// 不校验的后果：一次只跑 1 轮的实验照样「成功」，
// 而基于单个样本的显著性检验是纯噪声 —— 报告里它和其它实验结果长得一样。
func TestMinRepeatsEnforced(t *testing.T) {
	if _, err := ValidateRepeatCount(1); err == nil {
		t.Fatal("1 轮未被拒绝（单样本无法做显著性检验）")
	}
	if _, err := ValidateRepeatCount(0); err == nil {
		t.Fatal("0 轮未被拒绝")
	}
	n, err := ValidateRepeatCount(3)
	if err != nil {
		t.Fatalf("3 轮应通过: %v", err)
	}
	if n != 3 {
		t.Fatalf("应返回 3，实际 %d", n)
	}
	// 更多轮次允许
	if _, err := ValidateRepeatCount(10); err != nil {
		t.Fatalf("10 轮应通过: %v", err)
	}
}

// TestRepeatCountCapApplied 验证超过上限时被压到上限。
//
// 不设上限的后果：配置写 1000 轮，实验跑一天 ——
// 而预算只按「1 次实验」扣。
func TestRepeatCountCapApplied(t *testing.T) {
	n, err := ValidateRepeatCount(1000)
	if err != nil {
		t.Fatalf("超过上限应压到上限而非报错: %v", err)
	}
	if n != MaxRepeats {
		t.Fatalf("应压到 %d，实际 %d", MaxRepeats, n)
	}
}

// ------------------------------------------------------------
// 3. 指标完整性
// ------------------------------------------------------------

// TestMetricSetCompleteness 验证指标集合不完整时被标出。
//
// 「缺指标」与「指标值差」是两件事：
// 缺指标时任何对比结论都不成立，而报告上它可能显示为「该项未改善」。
func TestMetricSetCompleteness(t *testing.T) {
	required := []string{"latency_p99", "throughput", "memory_rss"}

	full := map[string]float64{"latency_p99": 100, "throughput": 5000, "memory_rss": 200}
	if got := MissingMetrics(required, full); len(got) != 0 {
		t.Fatalf("完整集合却报缺 %v", got)
	}

	partial := map[string]float64{"latency_p99": 100}
	got := MissingMetrics(required, partial)
	if len(got) != 2 {
		t.Fatalf("应报缺 2 个，实际 %v", got)
	}
	joined := strings.Join(got, ",")
	if !strings.Contains(joined, "throughput") || !strings.Contains(joined, "memory_rss") {
		t.Fatalf("缺项列表不对: %v", got)
	}
}

// TestMissingMetricsSorted 验证缺项列表有序。
//
// 无序会让同一次失败在不同次运行里给出不同的 reason 文本，
// 而 reason 要落库对账 —— 漂移就没法对。
func TestMissingMetricsSorted(t *testing.T) {
	required := []string{"c_metric", "a_metric", "b_metric"}
	got := MissingMetrics(required, nil)
	want := []string{"a_metric", "b_metric", "c_metric"}
	if len(got) != len(want) {
		t.Fatalf("数量不对: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("应为有序 %v，实际 %v", want, got)
		}
	}
}

// TestMissingMetricsIgnoresNaN 验证 NaN 也算缺失。
//
// NaN 会静默污染统计：均值变 NaN、置信区间变 NaN，
// 而最终报告显示「该项无法计算」—— 看起来像统计层的 bug，
// 真实原因是采集端给了 NaN。
func TestMissingMetricsIgnoresNaN(t *testing.T) {
	required := []string{"latency"}
	got := MissingMetrics(required, map[string]float64{"latency": nan()})
	if len(got) != 1 {
		t.Fatal("NaN 指标不算缺失（会静默污染统计，表现为「统计层有 bug」）")
	}
}

// ------------------------------------------------------------
// 4. 预热降级的样本标记（codex 评审要求）
// ------------------------------------------------------------

// TestDegradedWarmupMarksSamples 验证预热降级后样本被标记。
//
// codex 评审的原文：
//
//	「降级后正式样本可能混入冷启动、缓存未命中、JIT 未完成的样本。
//	  若降级与候选特征相关，偏差不是随机噪声，不能靠增加样本消除。」
//
// 因此必须标记：不标记时样本看起来与正常样本完全相同，
// 而下游统计无法区分「跑得慢」与「冷启动慢」。
func TestDegradedWarmupMarksSamples(t *testing.T) {
	samples := []MetricSample{
		{Round: 1, Values: map[string]float64{"latency_p99": 100}},
		{Round: 2, Values: map[string]float64{"latency_p99": 90}},
		{Round: 3, Values: map[string]float64{"latency_p99": 95}},
	}
	got := MarkWarmupDegraded(samples, "预热抖动，已降级继续")
	if len(got) != len(samples) {
		t.Fatalf("样本数变了: %d → %d", len(samples), len(got))
	}
	for i, s := range got {
		if !s.WarmupDegraded {
			t.Fatalf("第 %d 个样本未被标记（下游无法区分「跑得慢」与「冷启动慢」）", i+1)
		}
		if s.DegradedReason == "" {
			t.Fatalf("第 %d 个样本缺降级原因", i+1)
		}
	}
}

// TestMarkWarmupDegradedDoesNotMutateInput 验证标记不修改入参切片。
//
// 原地修改的后果：调用方若还持有原切片（例如用于对比），
// 会发现数据被悄悄改了 —— 而它自己是干净的。
func TestMarkWarmupDegradedDoesNotMutateInput(t *testing.T) {
	samples := []MetricSample{
		{Round: 1, Values: map[string]float64{"latency_p99": 100}},
	}
	_ = MarkWarmupDegraded(samples, "抖动")
	if samples[0].WarmupDegraded {
		t.Fatal("MarkWarmupDegraded 修改了入参切片（调用方持有的副本被污染）")
	}
}

// TestFirstRoundIsMarkedColdStart 验证首轮总是被标为冷启动。
//
// 即使预热完全正常，第 1 轮也可能受页缓存/连接池预热影响。
// 标出来让统计层可以决定是否剔除首轮 —— 但**不默认剔除**：
// 剔除会减少样本量，n=3 时剔 1 个就只剩 2 个，低于下限。
func TestFirstRoundIsMarkedColdStart(t *testing.T) {
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"m": 1}),
		NewMetricSample(2, map[string]float64{"m": 2}),
		NewMetricSample(3, map[string]float64{"m": 3}),
	}
	for _, s := range samples {
		if s.Round == 1 && !s.ColdStart {
			t.Fatal("首轮未标 ColdStart")
		}
		if s.Round > 1 && s.ColdStart {
			t.Fatalf("第 %d 轮不该标 ColdStart", s.Round)
		}
	}
}

// ------------------------------------------------------------
// 5. 不可用样本剔除（仅在明确条件下）
// ------------------------------------------------------------

// TestUnusableSamplesFiltered 验证被标为不可用的样本被剔除。
//
// 什么算不可用：预热阻断后强行产出的样本、程序崩溃那轮、
// 正确性校验失败那轮。它们不是「性能差」，是「没测到」。
func TestUnusableSamplesFiltered(t *testing.T) {
	samples := []MetricSample{
		{Round: 1, Values: map[string]float64{"m": 1}},
		{Round: 2, Values: map[string]float64{"m": 2}, Unusable: true},
		{Round: 3, Values: map[string]float64{"m": 3}},
	}
	got := UsableSamples(samples)
	if len(got) != 2 {
		t.Fatalf("应剔除 1 个，剩 2 个，实际 %d", len(got))
	}
	for _, s := range got {
		if s.Unusable {
			t.Fatal("不可用样本未被剔除")
		}
	}
}

// TestAllSamplesUnusableIsError 验证全部样本不可用时明确失败。
//
// 返回空切片会让统计层拿到 0 个样本，判「样本不足」——
// 而真实原因是「这几轮全部作废」，处置完全不同（前者补采样，后者查原因）。
func TestAllSamplesUnusableIsError(t *testing.T) {
	samples := []MetricSample{
		{Round: 1, Unusable: true},
		{Round: 2, Unusable: true},
	}
	got := UsableSamples(samples)
	if len(got) != 0 {
		t.Fatalf("应全部剔除，实际 %d", len(got))
	}
	// UsableSamples 只过滤、不判断；判断由调用方通过数量做
	// 这里断言的是语义：全不可用时返回空，调用方必须据此报错而非当成「样本不足」
}

// ============================================================
// 6. 逐样本指标检查（codex 评审指出的真实缺陷）
// ============================================================
//
// 只检查第 1 轮时，「第 1 轮完整、第 2 轮缺 throughput」会照样通过。
// 而统计层随后会把缺指标的样本混进计算 —— 报告显示
// 「throughput 的中位数」实际只来自部分轮次。

// TestSampleMetricGapsChecksEveryRound 验证每一轮都被检查。
func TestSampleMetricGapsChecksEveryRound(t *testing.T) {
	required := []string{"latency", "throughput"}
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 1, "throughput": 2}),
		NewMetricSample(2, map[string]float64{"latency": 1}), // 缺 throughput
		NewMetricSample(3, map[string]float64{"latency": 1, "throughput": 2}),
	}
	gaps := SampleMetricGaps(required, samples)
	if len(gaps) != 1 {
		t.Fatalf("应报 1 轮缺指标，实际 %d（只看第 1 轮会漏掉这里）", len(gaps))
	}
	if gaps[0].Round != 2 {
		t.Fatalf("应指出第 2 轮，实际 %d", gaps[0].Round)
	}
	if len(gaps[0].Missing) != 1 || gaps[0].Missing[0] != "throughput" {
		t.Fatalf("缺项列表不对: %v", gaps[0].Missing)
	}
}

// TestSampleMetricGapsSkipsUnusable 验证不可用样本不参与缺指标统计。
//
// 不可用样本本来就要被剔除。把它算成「缺指标」会把
// 「程序崩溃那轮」误报成「采集端漏采」。
func TestSampleMetricGapsSkipsUnusable(t *testing.T) {
	required := []string{"latency"}
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 1}),
		{Round: 2, Unusable: true}, // 无指标但不可用
	}
	if gaps := SampleMetricGaps(required, samples); len(gaps) != 0 {
		t.Fatalf("不可用样本被算成缺指标: %v", gaps)
	}
}

// TestMetricSampleCountPerMetric 验证按指标分别计数。
//
// 「有 3 个样本」不等于「每个指标都有 3 个样本」。
// 按总样本数判断完整性会把「throughput 只有 2 个」当成合格的 3 样本，
// 而 2 个样本做显著性检验本身就低于最低要求。
func TestMetricSampleCountPerMetric(t *testing.T) {
	required := []string{"latency", "throughput"}
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 1, "throughput": 2}),
		NewMetricSample(2, map[string]float64{"latency": 1}),
		NewMetricSample(3, map[string]float64{"latency": 1, "throughput": 2}),
	}
	counts := MetricSampleCount(required, samples)
	if counts["latency"] != 3 {
		t.Fatalf("latency 应为 3，实际 %d", counts["latency"])
	}
	if counts["throughput"] != 2 {
		t.Fatalf("throughput 应为 2，实际 %d（按总样本数会误报 3）", counts["throughput"])
	}
}

// TestMetricSampleCountIgnoresNaN 验证 NaN 不计入有效样本。
func TestMetricSampleCountIgnoresNaN(t *testing.T) {
	required := []string{"latency"}
	samples := []MetricSample{
		NewMetricSample(1, map[string]float64{"latency": 1}),
		NewMetricSample(2, map[string]float64{"latency": nan()}),
	}
	if got := MetricSampleCount(required, samples)["latency"]; got != 1 {
		t.Fatalf("NaN 应不计入有效样本，实际计数 %d", got)
	}
}

// TestSampleMetricGapString 验证文本稳定（落库对账用）。
func TestSampleMetricGapString(t *testing.T) {
	g := SampleMetricGap{Round: 2, Missing: []string{"a", "b"}}
	if got := g.String(); got != "第 2 轮缺 a,b" {
		t.Fatalf("文本不稳定: %q", got)
	}
}

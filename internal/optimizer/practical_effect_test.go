package optimizer

import (
	"strings"
	"testing"
)

// 本文件守住「实际效应量门槛是**指标级**属性」这条改动（DEC-014）。
//
// 待证伪的命题（每条都必须能单独把代码改坏而变红）：
//  1. 指标声明了阈值 ⇒ 判定用的是它，而不是平台缺省；
//  2. 指标没声明 ⇒ 判定用平台缺省，且 reason 写明「平台缺省」；
//  3. reason 能区分阈值来源（用户不该猜这个数从哪来）；
//  4. 门槛解析（Goal → practicalEffect）本身：声明优先、0/负数/缺席回落缺省；
//  5. 副本语义：WithPracticalEffects 不改写调用方提交的 Goal。

// sigStub 是一个「已判定且显著」的统计结论替身，用于直接测 judgeMetricChange。
//
// 用它而不是真跑 crossValidate：本文件要证明的是「同一个统计结论 + 不同门槛 ⇒
// 不同判定」，统计部分已有 significance_test.go 专测，这里不该重复。
func sigStub() Significance {
	return Significance{Decided: true, Significant: true, Reason: "合成统计结论（本用例不依赖真实检验）"}
}

// TestEvaluateUsesMetricDeclaredThreshold 是本次改动的核心行为锚点。
//
// 同一份数据（显著退化约 8%），只改「该指标有没有声明阈值」，结论必须翻转：
//   - 声明 10% ⇒ 8% 未达门槛 ⇒ 不判退化（VALID）；
//   - 未声明   ⇒ 平台缺省 5% ⇒ 8% 超过门槛 ⇒ REGRESSION。
//
// 这条对照是**能证伪的**：如果 judgeMetricChange 仍然读全局常量（或调用方没有把
// 声明的阈值传下去），两个子用例会得到相同分类，本用例必红。
func TestEvaluateUsesMetricDeclaredThreshold(t *testing.T) {
	// 基线 100±0.2、候选 108±0.2（3 轮）：噪声极小，8% 的退化在统计上铁定显著。
	res := resultWithValues(3, map[string][]float64{"cpu_seconds": {107.8, 108, 108.2}})
	baseline := map[string]float64{"cpu_seconds": 100}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {99.8, 100, 100.2}})

	t.Run("声明 10% 时 8% 的显著退化不判退化", func(t *testing.T) {
		goal := &Goal{Minimize: []string{"cpu_seconds"},
			PracticalEffects: map[string]float64{"cpu_seconds": 0.10}}
		e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
		if e.Classification != ClassValid {
			t.Fatalf("指标声明 10%% 门槛，8%% 的退化未达门槛，应判 VALID，实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
		// 不判退化 ≠ 不告诉用户：显著的小退化必须留在 reason 里。
		for _, want := range []string{"最小实际效应", "指标声明", "10%"} {
			if !strings.Contains(e.Reason, want) {
				t.Errorf("reason 应说明「用哪个门槛、从哪来」（缺 %q）：%s", want, e.Reason)
			}
		}
	})

	t.Run("未声明时同一份数据回落平台缺省 5% 判退化", func(t *testing.T) {
		goal := &Goal{Minimize: []string{"cpu_seconds"}}
		e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
		if e.Classification != ClassRegression {
			t.Fatalf("未声明阈值 ⇒ 平台缺省 5%%，8%% 的显著退化应判 REGRESSION，实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
		for _, want := range []string{"最小实际效应", "平台缺省", "5%"} {
			if !strings.Contains(e.Reason, want) {
				t.Errorf("reason 应说明「用的是平台缺省缺省门槛」（缺 %q）：%s", want, e.Reason)
			}
		}
		if strings.Contains(e.Reason, "指标声明") {
			t.Errorf("没有声明却写了「指标声明」，来源标注错了：%s", e.Reason)
		}
	})

	t.Run("声明 10% 时 12% 的显著退化仍判退化", func(t *testing.T) {
		resBig := resultWithValues(3, map[string][]float64{"cpu_seconds": {111.8, 112, 112.2}})
		goal := &Goal{Minimize: []string{"cpu_seconds"},
			PracticalEffects: map[string]float64{"cpu_seconds": 0.10}}
		e := EvaluateWithBaselineStats(resBig, baseline, baselineStats, goal)
		if e.Classification != ClassRegression {
			t.Fatalf("12%% 的显著退化超过声明的 10%% 门槛，应判 REGRESSION，实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
		if !strings.Contains(e.Reason, "指标声明") {
			t.Errorf("REGRESSION 的 reason 也要写清门槛来源：%s", e.Reason)
		}
	})
}

// TestEvaluateZeroVarianceUsesMetricThreshold 覆盖「两侧方差均为 0」那条分支。
//
// 确定性指标（整数计数、0/1 错误率）走的是「只看效应量」的路径，同样必须用
// 指标自己的门槛 —— 否则这条分支会变成绕过指标声明的后门。
func TestEvaluateZeroVarianceUsesMetricThreshold(t *testing.T) {
	// 两侧各自完全一致 ⇒ 方差为 0 ⇒ 统计检验不适用。
	res := resultWithValues(3, map[string][]float64{"cpu_seconds": {108, 108, 108}})
	baseline := map[string]float64{"cpu_seconds": 100}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {100, 100, 100}})

	t.Run("声明 10% ⇒ 8% 不判退化", func(t *testing.T) {
		goal := &Goal{Minimize: []string{"cpu_seconds"},
			PracticalEffects: map[string]float64{"cpu_seconds": 0.10}}
		e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
		if e.Classification != ClassValid {
			t.Fatalf("零方差分支也必须用指标声明的 10%% 门槛，8%% 不应判退化，实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
		for _, want := range []string{"这不是统计结论", "指标声明"} {
			if !strings.Contains(e.Reason, want) {
				t.Errorf("零方差分支的 reason 缺 %q：%s", want, e.Reason)
			}
		}
	})

	t.Run("未声明 ⇒ 平台缺省 5% 判退化", func(t *testing.T) {
		goal := &Goal{Minimize: []string{"cpu_seconds"}}
		e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
		if e.Classification != ClassRegression {
			t.Fatalf("零方差分支未声明时应用平台缺省 5%%，8%% 应判退化，实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
		if !strings.Contains(e.Reason, "平台缺省") {
			t.Errorf("零方差分支的 reason 也要标出来源：%s", e.Reason)
		}
	})
}

// TestJudgeMetricChangeTakesThresholdAsArgument 直接钉住 judgeMetricChange 的契约：
// 判定只取决于**传进来的**门槛，不取决于任何全局状态。
//
// 破坏方式：把函数改回读 defaultPracticalEffect（或让它自己去查 map），
// 下面的「同一份输入、不同 eff ⇒ 不同结论」立刻不成立。
func TestJudgeMetricChangeTakesThresholdAsArgument(t *testing.T) {
	const base, cand = 100.0, 108.0 // 退化 8%
	sig := sigStub()

	declared := practicalEffect{Threshold: 0.10, Declared: true}
	outcome, reason := judgeMetricChange("cpu_seconds", base, cand, sig, declared)
	if outcome != diffNoMeaningfulDifference {
		t.Fatalf("8%% 的退化低于声明的 10%% 门槛，应判 diffNoMeaningfulDifference，实际 %v（%s）", outcome, reason)
	}
	if !strings.Contains(reason, "指标声明") || !strings.Contains(reason, "10%") {
		t.Errorf("reason 必须标明用的是指标声明的 10%%：%s", reason)
	}

	fallback := practicalEffect{Threshold: defaultPracticalEffect}
	outcome2, reason2 := judgeMetricChange("cpu_seconds", base, cand, sig, fallback)
	if outcome2 != diffRegression {
		t.Fatalf("同一份数据在平台缺省 5%% 门槛下应判 diffRegression，实际 %v（%s）", outcome2, reason2)
	}
	if !strings.Contains(reason2, "平台缺省") {
		t.Errorf("缺省路径的 reason 必须写「平台缺省」：%s", reason2)
	}
	if strings.Contains(reason2, "指标声明") {
		t.Errorf("缺省路径不该出现「指标声明」：%s", reason2)
	}
}

// TestGoalPracticalEffectFor 覆盖门槛解析的边界（声明优先 / 0 / 负数 / 缺席 / nil Goal）。
//
// 这些边界全都必须落到「平台缺省且 Declared=false」：任何未声明的状态都不许被
// 解读成「门槛为 0 ⇒ 任何变化都算实质变化」（那会把噪声全部判成退化）。
func TestGoalPracticalEffectFor(t *testing.T) {
	cases := []struct {
		name         string
		goal         *Goal
		want         float64
		wantDeclared bool
	}{
		{name: "已声明", goal: &Goal{PracticalEffects: map[string]float64{"cpu_seconds": 0.2}},
			want: 0.2, wantDeclared: true},
		{name: "声明了别的指标", goal: &Goal{PracticalEffects: map[string]float64{"latency_ms": 0.3}},
			want: defaultPracticalEffect},
		{name: "声明为 0（视同未声明）", goal: &Goal{PracticalEffects: map[string]float64{"cpu_seconds": 0}},
			want: defaultPracticalEffect},
		{name: "声明为负数（非法，视同未声明）", goal: &Goal{PracticalEffects: map[string]float64{"cpu_seconds": -0.1}},
			want: defaultPracticalEffect},
		{name: "没有任何声明", goal: &Goal{}, want: defaultPracticalEffect},
		{name: "nil Goal", goal: nil, want: defaultPracticalEffect},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.goal.practicalEffectFor("cpu_seconds")
			if got.Threshold != c.want {
				t.Errorf("门槛 = %v，期望 %v", got.Threshold, c.want)
			}
			if got.Declared != c.wantDeclared {
				t.Errorf("Declared = %v，期望 %v（来源标注错了，reason 会说谎）", got.Declared, c.wantDeclared)
			}
		})
	}
}

// TestWithPracticalEffectsCopiesGoal 钉住副本语义：调用方提交的 Goal 不被改写。
//
// 为什么重要：GoalHash 与报告里的 goal 字段都读这份 Goal。阈值是运行时由 Adapter
// 派生出来的信息，写回去会让「用户提交的目标」和「平台实际用的目标」变成两份
// 互相污染的东西（续跑时的目标哈希校验会因此误判「目标变了」）。
func TestWithPracticalEffectsCopiesGoal(t *testing.T) {
	orig := &Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 4}
	got := orig.WithPracticalEffects(map[string]float64{"cpu_seconds": 0.2, "bad": -1})
	if got == orig {
		t.Fatal("有声明时必须返回副本，不能返回同一个指针")
	}
	if len(orig.PracticalEffects) != 0 {
		t.Fatalf("原 Goal 被改写了：%v", orig.PracticalEffects)
	}
	if v := got.PracticalEffects["cpu_seconds"]; v != 0.2 {
		t.Errorf("副本应带上声明值 0.2，实际 %v", v)
	}
	if _, ok := got.PracticalEffects["bad"]; ok {
		t.Errorf("非法（负数）声明不该进副本：%v", got.PracticalEffects)
	}
	if len(got.Minimize) != 1 || got.Minimize[0] != "cpu_seconds" {
		t.Errorf("副本必须保留目标本身：%+v", got)
	}

	// 没有声明时返回原指针（省一次分配，语义等价）。
	if same := orig.WithPracticalEffects(nil); same != orig {
		t.Error("没有任何声明时应返回原 Goal")
	}
	// 只有非法声明时同样返回原 Goal。
	if same := orig.WithPracticalEffects(map[string]float64{"bad": -1}); same != orig {
		t.Error("只含非法声明时应返回原 Goal")
	}
}

// TestPracticalEffectsSummary 守住事件流里的「门槛来源」上报文案。
//
// 用户看到的第一条信息就应该是「这次用的是什么门槛」：不报的话，用户只能从每个
// 候选的 reason 里反推，或者干脆不知道有这么个旋钮（这正是本次改动的起因）。
func TestPracticalEffectsSummary(t *testing.T) {
	none := PracticalEffectsSummary(nil)
	if !strings.Contains(none, "全部使用平台缺省") || !strings.Contains(none, "5%") {
		t.Errorf("没有声明时要说明「全部平台缺省 5%%」，实际：%s", none)
	}

	declared := PracticalEffectsSummary(map[string]float64{
		"throughput": 0.15, "cpu_seconds": 0.10,
	})
	for _, want := range []string{"throughput=15%", "cpu_seconds=10%", "平台缺省 5%"} {
		if !strings.Contains(declared, want) {
			t.Errorf("声明摘要缺 %q：%s", want, declared)
		}
	}
	// 排序稳定：同一份声明两次生成必须逐字相同，否则事件流不可比对。
	if again := PracticalEffectsSummary(map[string]float64{
		"cpu_seconds": 0.10, "throughput": 0.15,
	}); again != declared {
		t.Errorf("摘要顺序不稳定：\n%s\n%s", declared, again)
	}
}

// TestPracticalEffectFormatPercent 钉住百分比文案：不能把 12.5% 说成 13%，
// 否则用户按 reason 复核时会发现「文档与代码不一致」。
func TestPracticalEffectFormatPercent(t *testing.T) {
	cases := map[float64]string{
		0.05:   "5%",
		0.1:    "10%",
		0.35:   "35%",
		0.125:  "12.5%",
		0.0075: "0.75%",
	}
	for in, want := range cases {
		if got := formatPercent(in); got != want {
			t.Errorf("formatPercent(%v) = %q，期望 %q", in, got, want)
		}
	}
}

// TestEvaluateReportsThresholdSourcePerMetric 覆盖「多指标各自不同门槛」的情形：
// 一条 reason 里两个指标的来源标签必须各自正确，不能整份报告只标一次。
func TestEvaluateReportsThresholdSourcePerMetric(t *testing.T) {
	res := resultWithValues(3, map[string][]float64{
		"cpu_seconds": {107.8, 108, 108.2}, // 退化 8%
		"latency_ms":  {1078, 1080, 1082},  // 退化 8%
	})
	baseline := map[string]float64{"cpu_seconds": 100, "latency_ms": 1000}
	baselineStats := statsMapOf(map[string][]float64{
		"cpu_seconds": {99.8, 100, 100.2},
		"latency_ms":  {998, 1000, 1002},
	})
	// 只给 cpu_seconds 声明 10%：latency_ms 必须回落平台缺省。
	goal := &Goal{Minimize: []string{"cpu_seconds", "latency_ms"},
		PracticalEffects: map[string]float64{"cpu_seconds": 0.10}}

	e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
	if e.Classification != ClassRegression {
		t.Fatalf("latency_ms 回落平台缺省 5%% ⇒ 8%% 退化应判 REGRESSION，实际 %s（reason=%q）",
			e.Classification, e.Reason)
	}
	if !strings.Contains(e.Reason, "latency_ms") || !strings.Contains(e.Reason, "平台缺省") {
		t.Errorf("REGRESSION 的原因应指出是 latency_ms 且用平台缺省：%s", e.Reason)
	}
	if strings.Contains(e.Reason, "cpu_seconds") {
		t.Errorf("cpu_seconds 已声明 10%%、8%% 未达门槛，不该出现在 REGRESSION 原因里：%s", e.Reason)
	}
}

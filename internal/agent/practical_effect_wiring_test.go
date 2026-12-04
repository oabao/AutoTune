package agent

import (
	"fmt"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件守住 **agent 路径**上「指标声明的实际效应量门槛被传进评价」这条接线（DEC-014）。
//
// # 为什么 engine 侧有守卫了还要这一份
//
// 两条执行体是两份代码：规则化 Engine 在 engine.go 里算 evalGoal，agent 在 Run 里
// 算一次、喂给「参数候选」和「源码候选」两个评价点。engine 侧的守卫完全看不到
// agent 侧有没有把阈值传下去 —— 而漏传的后果是静默的：报告照常产出、分类照常给出，
// 只是全部退回平台缺省 5%，Adapter 声明的 20%/35% 从未生效。
//
// 手法：复用 candidate_skip_test.go 的离线假适配器 + 模型桩（不依赖 docker / 真模型），
// 只改两件事：让适配器**自报指标**随配置变化（基线 ~10ms，候选 ~20ms ⇒ 退化 100%），
// 并声明 latency_ms 的阈值。
//   - 未声明（对照）⇒ 平台缺省 5% ⇒ 100% 退化判 REGRESSION；
//   - 声明 200%   ⇒ 100% < 200% ⇒ 不判退化。
//
// 同一份数据、只差一次声明 —— 结论翻转才说明链路是通的。

// thresholdedAdapter 在 flakyAdapter 之上覆写「指标声明」与「指标输出」。
//
// 嵌入 *flakyAdapter 复用它的 ApplyConfiguration / 回滚语义（那是另一组用例的被测对象，
// 这里不该重新实现一遍）；只覆写本用例真正关心的两处。
type thresholdedAdapter struct {
	*flakyAdapter
	// declared 是 latency_ms 的效应量门槛（0 = 不声明，用于对照组）。
	declared float64
	// calls 是 Benchmark 调用计数，用来制造轮间抖动（零方差不走统计路径）。
	calls int
}

// Describe 返回带（可选）阈值声明的 Manifest。
//
// 只能声明一次调用方的期望值：本用例要对照「声明 vs 不声明」，
// 因此 declared=0 时字段保持零值（omitempty 语义 = 未声明 → 平台缺省）。
func (a *thresholdedAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:          "fake-threshold-adapter",
		Version:            "1.0.0",
		SDKVersion:         "1.0.0",
		Type:               "language",
		SupportedLanguages: []string{"Go"},
		Capabilities:       []string{"parameter_tuning"},
		MetricSchemas: []adapter.MetricSchema{
			{Name: "latency_ms", Type: "gauge", Unit: "ms", LowerIsBetter: true,
				PracticalEffectThreshold: a.declared},
		},
	}
}

// Benchmark 按当前配置输出延迟：默认配置 ~10ms，候选配置（workers=2）~20ms。
//
// 抖动来自调用计数（±2%），目的是让两侧 sd>0：方差为 0 会走「零方差回退」分支，
// 那样测不到本用例要守的**统计路径 + 门槛**组合。
func (a *thresholdedAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	a.calls++
	jitter := []float64{0.98, 1.0, 1.02}[a.calls%3]
	value := 10.0
	if w, ok := ctx.Configuration["workers"]; ok && fmt.Sprint(w) == "2" {
		value = 20.0
	}
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"latency_ms": {Value: value * jitter, Unit: "ms"}},
	}, nil
}

// runThresholdedAgent 用给定适配器跑一次 agent.Run（1 个候选 / 3 轮采样）。
func runThresholdedAgent(t *testing.T, declared float64) (*optimizer.Report, []string) {
	t.Helper()
	ad := &thresholdedAdapter{flakyAdapter: &flakyAdapter{}, declared: declared}
	// 压测轮次 3：StatisticsConfidence 的最小可比较粒度（D04 §11.2）。
	r := New(multiShapeLLM(t, 2), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-pe"})
	r.SetTaskID("task-pe")
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Message) })

	actx := &adapter.Context{ProgramID: "fake", TaskID: "task-pe", WorkDir: t.TempDir()}
	report, err := r.Run(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 1}, actx)
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if report == nil || len(report.Candidates) == 0 {
		t.Fatalf("应产出至少 1 个候选评价，实际 report=%v", report)
	}
	return report, events
}

// TestRunThreadsMetricPracticalEffectsIntoEvaluation 是 agent 侧的接线守卫本体。
//
// 破坏方式与预期红灯（见交付说明的实测结果）：
//   - 把 agent.go 里参数候选的评价改回传 `goal`（而不是 evalGoal）⇒
//     「声明 200%」子用例在「不判退化」处红（实际 REGRESSION）。
func TestRunThreadsMetricPracticalEffectsIntoEvaluation(t *testing.T) {
	t.Run("对照：未声明阈值时 100% 的显著退化判 REGRESSION", func(t *testing.T) {
		report, events := runThresholdedAgent(t, 0)
		ev := lastEvaluation(report)
		if ev.Classification != optimizer.ClassRegression {
			t.Fatalf("平台缺省 5%% 下 100%% 的显著退化必须判 REGRESSION，实际 %s（reason=%q）",
				ev.Classification, ev.Reason)
		}
		if !strings.Contains(ev.Reason, "平台缺省") {
			t.Errorf("未声明时 reason 必须标明「平台缺省」：%s", ev.Reason)
		}
		// 必须走的是**统计路径**而不是零方差回退（否则本用例守的是另一条分支）。
		for _, want := range []string{"Bootstrap", "Welch"} {
			if !strings.Contains(ev.Reason, want) {
				t.Errorf("reason 应来自统计检验（缺 %q），说明轮间抖动没生效、用例没测到目标路径：%s", want, ev.Reason)
			}
		}
		if strings.Contains(ev.Reason, "样本方差均为 0") {
			t.Errorf("两侧都有轮间抖动，不该走零方差回退：%s", ev.Reason)
		}
		if !containsEvent(events, "全部使用平台缺省") {
			t.Errorf("事件流应报出生效门槛（全部使用平台缺省）；实际事件：\n%s", strings.Join(events, "\n"))
		}
	})

	t.Run("声明 200% 时同一份数据不判退化", func(t *testing.T) {
		report, events := runThresholdedAgent(t, 2.0)
		ev := lastEvaluation(report)
		if ev.Classification == optimizer.ClassRegression {
			t.Fatalf("声明 200%% 后 100%% 的退化未达门槛，不该判 REGRESSION（reason=%q）。\n"+
				"仍是 REGRESSION ⇒ agent 路径没有把 Adapter 的阈值声明传进评价", ev.Reason)
		}
		for _, want := range []string{"最小实际效应", "指标声明", "200%"} {
			if !strings.Contains(ev.Reason, want) {
				t.Errorf("reason 应说明用的是指标声明的 200%%（缺 %q）：%s", want, ev.Reason)
			}
		}
		if !containsEvent(events, "latency_ms=200%") {
			t.Errorf("事件流应报出 latency_ms=200%% 的生效门槛；实际事件：\n%s", strings.Join(events, "\n"))
		}
	})
}

// lastEvaluation 取最后一个候选的评价（agent 可能因产出量下限补出多个候选，
// 但每个候选都经过同一评价链；取最后一个足以验证接线）。
func lastEvaluation(report *optimizer.Report) *optimizer.Evaluation {
	return report.Candidates[len(report.Candidates)-1].Evaluation
}

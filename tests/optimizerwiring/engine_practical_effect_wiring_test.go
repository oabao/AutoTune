package optimizerwiring

import (
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件守住「指标声明的实际效应量门槛真的从 Adapter 传到了 Evaluator」这条**接线**。
//
// # 为什么必须端到端测（而不是只测 evaluator）
//
// evaluator 的用例自己往 Goal 里填阈值，它证明不了「Adapter 声明 → Manifest →
// Goal → 判定」这条链是通的。接线断了不会让任何东西崩：报告照常产出、候选照常分类，
// 只是**全部悄悄退回平台缺省 5%** —— 用户在报告里看不出任何异常，而 Adapter 作者
// 精心声明的 20%、35% 从来没生效过。这正是「硬编码能不能配置」这个问题的本质：
// 配了但不生效，比没得配更糟。
//
// 手法：复用 engine_significance_wiring_test.go 的 rust 骨架 + 假产物（候选配置下
// cpu_seconds 翻倍 ≈ 100% 退化、轮间有抖动 ⇒ 统计显著）。然后只改一件事：
// 用一个只覆写 Describe() 的包装 Adapter 声明「cpu_seconds 要变化 200% 才算数」。
//   - 未声明（对照）⇒ 平台缺省 5% ⇒ 100% 退化判 REGRESSION；
//   - 声明 200%   ⇒ 100% < 200% ⇒ 不判退化（VALID）。
//
// 同一个被测程序、同一份数据、只差一次声明 —— 结论翻转才说明链路是通的。

// thresholdDeclaringAdapter 只覆写 Describe()，其余 11 个方法原样转发。
//
// 用嵌入接口而不是手写全量转发：手写转发会在 Adapter 接口新增方法时静默失配
// （编译不过还算好的，怕的是漏转发导致行为漂移）。嵌入接口让「没覆写的方法
// 就是转发」成为编译期事实。
type thresholdDeclaringAdapter struct {
	adapter.Adapter
	thresholds map[string]float64
}

// Describe 返回在原始 Manifest 上**叠加**指标阈值声明的副本。
//
// 必须深拷 MetricSchemas：直接改原 slice 元素会污染适配器单例的 Manifest，
// 让同一进程里后续任务也用上这次的测试阈值（跨用例污染，且真实运行时会串味）。
func (a thresholdDeclaringAdapter) Describe() *adapter.Manifest {
	base := a.Adapter.Describe()
	if base == nil {
		return nil
	}
	out := *base
	out.MetricSchemas = make([]adapter.MetricSchema, len(base.MetricSchemas))
	copy(out.MetricSchemas, base.MetricSchemas)
	for i := range out.MetricSchemas {
		if v, ok := a.thresholds[out.MetricSchemas[i].Name]; ok {
			out.MetricSchemas[i].PracticalEffectThreshold = v
		}
	}
	return &out
}

// TestEngineThreadsMetricPracticalEffectsIntoEvaluation 是接线守卫本体。
//
// 破坏方式与预期红灯（见交付说明的实测结果）：
//   - 删掉 engine.go 里的 `evalGoal := goal.WithPracticalEffects(...)`（把
//     EvaluateWithBaselineStats 的入参换回 goal）⇒ 「声明 200%」子用例变 REGRESSION；
//   - 删掉 `e.emit(... PracticalEffectsSummary ...)` ⇒ 事件断言失败。
func TestEngineThreadsMetricPracticalEffectsIntoEvaluation(t *testing.T) {
	// CPU 秒的默认退化幅度是 100%（基线 ~0.0102 → 候选 ~0.0204），
	// 因此声明 200% 一定把它挡在「有实际意义」之外，而平台缺省 5% 一定判退化。
	const declaredThreshold = 2.0

	run := func(t *testing.T, a adapter.Adapter) (*optimizer.Report, []optimizer.Event) {
		t.Helper()
		dir := newSignificanceFixture(t)
		actx := &adapter.Context{
			ProgramID:     "rust-demo",
			WorkDir:       dir,
			Configuration: map[string]interface{}{"size": 1000, "workers": 2},
		}
		engine := optimizer.NewEngine(
			a,
			benchmark.NewEngineWithRounds(3),
			fixedSearcher{configs: []map[string]interface{}{{"opt_level": "z"}}},
			benchmark.Workload{ID: "practical-effect-wl"},
			benchmark.RunSpec{
				ExperimentID: "exp-pe", TaskID: "task-pe",
				ProgramID: "rust-demo", AdapterID: "rust-adapter",
			},
		)
		var (
			mu     sync.Mutex
			events []optimizer.Event
		)
		engine.SetObserver(func(ev optimizer.Event) {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, ev)
		})
		report, err := engine.Run(&optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}, actx)
		if err != nil {
			t.Fatalf("Engine.Run 失败: %v", err)
		}
		if len(report.Candidates) != 1 {
			t.Fatalf("应产出 1 个候选评价，实际 %d", len(report.Candidates))
		}
		mu.Lock()
		defer mu.Unlock()
		return report, append([]optimizer.Event(nil), events...)
	}

	t.Run("对照：未声明阈值时 100% 的显著退化判 REGRESSION", func(t *testing.T) {
		report, events := run(t, rustadapter.New())
		ev := report.Candidates[0].Evaluation
		if ev.Classification != optimizer.ClassRegression {
			t.Fatalf("平台缺省 5%% 下 100%% 的显著退化必须判 REGRESSION，实际 %s（reason=%q）",
				ev.Classification, ev.Reason)
		}
		if !strings.Contains(ev.Reason, "平台缺省") {
			t.Errorf("未声明时 reason 必须标明「平台缺省」来源：%s", ev.Reason)
		}
		// 事件流必须显式报出生效门槛（用户不必去 reason 里反推）。
		if !hasEventMessage(events, "全部使用平台缺省") {
			t.Errorf("事件流里应有一条「指标实际效应量门槛：全部使用平台缺省」的说明；实际事件：\n%s",
				dumpEvents(events))
		}
	})

	t.Run("声明 200% 时同一份数据不判退化", func(t *testing.T) {
		a := thresholdDeclaringAdapter{
			Adapter:    rustadapter.New(),
			thresholds: map[string]float64{"cpu_seconds": declaredThreshold},
		}
		report, events := run(t, a)
		ev := report.Candidates[0].Evaluation
		// 不判退化 ⇒ 评价层给 VALID，Engine 第 6 步的 Pareto 排序会把它改写成
		// PARETO_OPTIMAL（唯一候选必然非支配）。两者都表示「没有阻断」，都要接受 ——
		// 断言具体分类名只会把测试钉在 Pareto 的实现细节上。
		if ev.Classification != optimizer.ClassValid && ev.Classification != optimizer.ClassParetoOptimal {
			t.Fatalf("声明 200%% 门槛后 100%% 的退化未达门槛，应判 VALID/PARETO_OPTIMAL（不阻断），"+
				"实际 %s（reason=%q）。\n"+
				"若分类仍是 REGRESSION，说明 Adapter 的阈值声明没有传到 Evaluator —— "+
				"声明配了但没生效，等于没配", ev.Classification, ev.Reason)
		}
		for _, want := range []string{"最小实际效应", "指标声明", "200%"} {
			if !strings.Contains(ev.Reason, want) {
				t.Errorf("reason 应说明用的是指标声明的 200%%（缺 %q）：%s", want, ev.Reason)
			}
		}
		if !hasEventMessage(events, "cpu_seconds=200%") {
			t.Errorf("事件流应报出 cpu_seconds=200%% 的生效门槛；实际事件：\n%s", dumpEvents(events))
		}
	})
}

// hasEventMessage 判断事件流里是否有一条消息包含 substr。
func hasEventMessage(events []optimizer.Event, substr string) bool {
	for _, ev := range events {
		if strings.Contains(ev.Message, substr) {
			return true
		}
	}
	return false
}

// dumpEvents 把事件流摊成可读文本，失败时用于定位「到底哪条没出来」。
func dumpEvents(events []optimizer.Event) string {
	var sb strings.Builder
	for _, ev := range events {
		sb.WriteString("  [" + ev.Role + "/" + ev.Type + "] " + ev.Message + "\n")
	}
	return sb.String()
}

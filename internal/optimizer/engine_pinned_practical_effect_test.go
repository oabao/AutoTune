package optimizer

import (
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/benchmark"
)

// 本文件守住「回放钉住的生效门槛真的覆盖了 Adapter 声明」这条接线。
//
// # 为什么必须双向验证
//
// 「钉住值生效」很容易被一个假实现满足（例如把钉住值当**补集**合并进声明：
// 声明里已有的键不覆盖），那样只有「钉住 = 声明」的用例会过。因此这里让钉住值与
// 声明值在**两个方向**上都不等：
//   - 声明 5%（判退化） / 钉住 200%（不判退化）⇒ 必须不判退化；
//   - 声明 200%（不判退化） / 钉住 5%（判退化）⇒ 必须判退化。
//
// 只有「钉住值覆盖声明值」这一个实现能同时满足两条。任何合并/取最大值/取最小值的
// 实现都会在其中一个方向上翻车。

// runPinnedEngine 在 rust 显著退化夹具上跑一次引擎，返回报告与事件流。
//
// pinned 为 nil 表示不钉住（对照）。
func runPinnedEngine(t *testing.T, a adapter.Adapter, pinned map[string]float64) (*Report, []Event) {
	t.Helper()
	dir := newSignificanceFixture(t)
	actx := &adapter.Context{
		ProgramID:     "rust-demo",
		WorkDir:       dir,
		Configuration: map[string]interface{}{"size": 1000, "workers": 2},
	}
	engine := NewEngine(
		a,
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: []map[string]interface{}{{"opt_level": "z"}}},
		benchmark.Workload{ID: "pinned-effect-wl"},
		benchmark.RunSpec{
			ExperimentID: "exp-pinned", TaskID: "task-pinned",
			ProgramID: "rust-demo", AdapterID: "rust-adapter",
		},
	)
	engine.SetPracticalEffectsPinned(pinned)
	var (
		mu     sync.Mutex
		events []Event
	)
	engine.SetObserver(func(ev Event) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, ev)
	})
	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}, actx)
	if err != nil {
		t.Fatalf("Engine.Run 失败: %v", err)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("应产出 1 个候选评价，实际 %d", len(report.Candidates))
	}
	mu.Lock()
	defer mu.Unlock()
	return report, append([]Event(nil), events...)
}

// TestEnginePinnedPracticalEffectsOverrideManifest 是接线守卫本体。
//
// 破坏方式与预期红灯：
//   - 删掉 engine.go 里的 `e.resolvePracticalEffects()` 调用（改回直接读 manifest）
//     ⇒ 两个子用例都按声明值判定，与断言相反；
//   - 把 resolvePracticalEffects 的优先级反过来（先看 manifest）⇒ 同上；
//   - 只把钉住值合并进声明而不覆盖 ⇒ 子用例 2（声明 200% + 钉住 5%）会不判退化，红。
func TestEnginePinnedPracticalEffectsOverrideManifest(t *testing.T) {
	t.Run("声明 5% 而钉住 200% 时不判退化（钉住值优先）", func(t *testing.T) {
		a := thresholdDeclaringAdapter{
			Adapter:    rustadapter.New(),
			thresholds: map[string]float64{"cpu_seconds": 0.05},
		}
		report, events := runPinnedEngine(t, a, map[string]float64{"cpu_seconds": 2.0})

		ev := report.Candidates[0].Evaluation
		if ev.Classification == ClassRegression {
			t.Fatalf("钉住 200%% 时 100%% 的退化未达门槛，不应判 REGRESSION（实际 %s，reason=%q）—— "+
				"说明钉住的门槛没有覆盖 Adapter 声明", ev.Classification, ev.Reason)
		}
		for _, want := range []string{"200%", OriginReplayArtifact} {
			if !strings.Contains(ev.Reason, want) {
				t.Errorf("reason 应说明按工件记录的 200%% 判定（缺 %q）：%s", want, ev.Reason)
			}
		}
		if !hasEventMessage(events, "cpu_seconds=200%") || !hasEventMessage(events, "来源："+OriginReplayArtifact) {
			t.Errorf("事件流应报出「来源：%s」的生效门槛；实际事件：\n%s", OriginReplayArtifact, dumpEvents(events))
		}
		// 报告里的生效门槛必须是钉住值（工件落盘与前端展示都取它）。
		if got := report.PracticalEffects["cpu_seconds"]; got != 2.0 {
			t.Errorf("report.PracticalEffects[cpu_seconds] = %v，期望 2（钉住值）", got)
		}
	})

	t.Run("声明 200% 而钉住 5% 时判退化（钉住值优先，方向相反）", func(t *testing.T) {
		a := thresholdDeclaringAdapter{
			Adapter:    rustadapter.New(),
			thresholds: map[string]float64{"cpu_seconds": 2.0},
		}
		report, _ := runPinnedEngine(t, a, map[string]float64{"cpu_seconds": 0.05})

		ev := report.Candidates[0].Evaluation
		if ev.Classification != ClassRegression {
			t.Fatalf("钉住 5%% 时 100%% 的退化必须判 REGRESSION（实际 %s，reason=%q）—— "+
				"说明判定用了 Adapter 声明的 200%% 而不是工件记录", ev.Classification, ev.Reason)
		}
		if !strings.Contains(ev.Reason, "5%") {
			t.Errorf("reason 应说明用的是 5%%：%s", ev.Reason)
		}
		if got := report.PracticalEffects["cpu_seconds"]; got != 0.05 {
			t.Errorf("report.PracticalEffects[cpu_seconds] = %v，期望 0.05（钉住值）", got)
		}
	})

	t.Run("不钉住时行为与改造前一致（按 Adapter 声明解算）", func(t *testing.T) {
		a := thresholdDeclaringAdapter{
			Adapter:    rustadapter.New(),
			thresholds: map[string]float64{"cpu_seconds": 2.0},
		}
		report, _ := runPinnedEngine(t, a, nil)

		if got := report.PracticalEffects["cpu_seconds"]; got != 2.0 {
			t.Errorf("未钉住时 report.PracticalEffects[cpu_seconds] = %v，期望 2（Adapter 声明）", got)
		}
		ev := report.Candidates[0].Evaluation
		if strings.Contains(ev.Reason, OriginReplayArtifact) {
			t.Errorf("未钉住时 reason 不能出现回放来源：%s", ev.Reason)
		}
	})
}

// TestSetPracticalEffectsPinnedFiltersInvalid 守住注入侧的口径（<=0 视为未记录）。
//
// 为什么重要：如果 <=0 被当成「任何变化都有意义」的阈值塞进判定，退化判定会全线失效
// （reason 还会写「回放工件记录 0%」）。这里要求它被丢弃、回到平台缺省。
func TestSetPracticalEffectsPinnedFiltersInvalid(t *testing.T) {
	e := &Engine{}
	e.SetPracticalEffectsPinned(map[string]float64{"a": 0, "b": -1, "": 0.5})
	if e.pinnedPracticalEffects != nil {
		t.Fatalf("非法钉住值应被整体丢弃（回到按 Adapter 声明解算），实际 %v", e.pinnedPracticalEffects)
	}

	e.SetPracticalEffectsPinned(map[string]float64{"a": 0, "cpu_seconds": 0.2})
	if len(e.pinnedPracticalEffects) != 1 || e.pinnedPracticalEffects["cpu_seconds"] != 0.2 {
		t.Fatalf("应只保留合法值，实际 %v", e.pinnedPracticalEffects)
	}
	e.SetPracticalEffectsPinned(nil)
	if e.pinnedPracticalEffects != nil {
		t.Errorf("传 nil 应解除钉住，实际 %v", e.pinnedPracticalEffects)
	}
}

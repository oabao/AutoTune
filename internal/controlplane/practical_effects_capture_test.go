package controlplane

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/replay"
)

// 本文件守住「采集回放工件时把生效门槛一起写进去」这条接线。
//
// 为什么必须端到端测（而不是只测 recorder）：recorder 的用例自己往 CaptureSpec 里
// 填 practical_effects，它证明不了「在线任务跑完后，Runner 真的把报告里那份门槛
// 交给了 recorder」。接线断了不会报错：工件照常落盘，只是缺一个键 —— 于是所有新
// 采集的工件都退化成「老工件形态」，回放全线回落当前 Adapter 声明，而日志里
// 只会有一堆「可复现降级为可重跑」的提示，没人会把它和一次漏赋值联系起来。

// practicalEffectDeclaringAdapter 在 metaTestAdapter 上叠加指标阈值声明。
type practicalEffectDeclaringAdapter struct {
	adapter.Adapter
	thresholds map[string]float64
}

func (a practicalEffectDeclaringAdapter) Describe() *adapter.Manifest {
	base := a.Adapter.Describe()
	if base == nil {
		return nil
	}
	out := *base
	out.MetricSchemas = []adapter.MetricSchema{
		{Name: "cpu_seconds", Type: "gauge", Unit: "s", LowerIsBetter: true},
		{Name: "cost", Type: "gauge", Unit: "u", LowerIsBetter: true},
	}
	for i := range out.MetricSchemas {
		if v, ok := a.thresholds[out.MetricSchemas[i].Name]; ok {
			out.MetricSchemas[i].PracticalEffectThreshold = v
		}
	}
	return &out
}

// TestCaptureReplayArtifactRecordsPracticalEffects 是接线守卫本体。
//
// 破坏方式：删掉 runner.go 里的 `spec.PracticalEffects = practicalEffectsForArtifact(...)`
// ⇒ 工件里 practical_effects 为 nil，两条子断言红（包罗「报告优先」与「缺失重算」）。
func TestCaptureReplayArtifactRecordsPracticalEffects(t *testing.T) {
	t.Run("报告里有效生门槛时原样记录", func(t *testing.T) {
		reg := NewRegistry(t.TempDir(), t.TempDir())
		rec := replay.NewRecorder(nil)
		r := NewRunner(reg, nil, nil, nil)
		r.SetRecorder(rec)

		goal := &optimizer.Goal{ID: "g", Minimize: []string{"cost"}, MaxExperiments: 1}
		report := &optimizer.Report{
			Goal:             goal,
			Baseline:         map[string]float64{"cost": 7},
			PracticalEffects: map[string]float64{"cost": 0.5},
		}
		a := practicalEffectDeclaringAdapter{Adapter: &metaTestAdapter{}, thresholds: map[string]float64{"cost": 0.01}}

		r.captureReplayArtifact(&Task{TaskID: "task-capture"}, CreateTaskRequest{ProgramID: "go-demo"},
			a, goal, benchmark.Workload{ID: "wl"}, 3, report, nil)

		art, ok := rec.Get("task-capture")
		if !ok {
			t.Fatal("未采集到工件")
		}
		// 必须是**报告里那份**（判定时真正用的），不是采集时按今天 manifest 重算的 0.01。
		if got := art.PracticalEffects["cost"]; got != 0.5 {
			t.Fatalf("工件应记录报告里的生效门槛 0.5，实际 %v —— "+
				"写错成采集时重算值会让工件与报告自证不同的判定", art.PracticalEffects)
		}

		// 采集方与工件必须脱钩（工件是历史记录，不能被后续改写污染）。
		report.PracticalEffects["cost"] = 0.99
		if art.PracticalEffects["cost"] != 0.5 {
			t.Errorf("工件应持有独立副本，实际被报告改写污染：%v", art.PracticalEffects)
		}
	})

	t.Run("报告缺失时按当前 Adapter 声明 + 平台缺省重算", func(t *testing.T) {
		reg := NewRegistry(t.TempDir(), t.TempDir())
		rec := replay.NewRecorder(nil)
		r := NewRunner(reg, nil, nil, nil)
		r.SetRecorder(rec)

		goal := &optimizer.Goal{ID: "g", Minimize: []string{"cpu_seconds", "latency_ms"}, MaxExperiments: 1}
		a := practicalEffectDeclaringAdapter{Adapter: &metaTestAdapter{}, thresholds: map[string]float64{"cpu_seconds": 0.2}}

		// report == nil：模拟「报告未产出但仍要采集工件」的路径。
		r.captureReplayArtifact(&Task{TaskID: "task-capture-nil"}, CreateTaskRequest{ProgramID: "go-demo"},
			a, goal, benchmark.Workload{ID: "wl"}, 3, nil, nil)

		art, ok := rec.Get("task-capture-nil")
		if !ok {
			t.Fatal("未采集到工件")
		}
		if got := art.PracticalEffects["cpu_seconds"]; got != 0.2 {
			t.Errorf("应按 Adapter 声明记录 cpu_seconds=0.2，实际 %v", art.PracticalEffects)
		}
		if got, ok := art.PracticalEffects["latency_ms"]; !ok || got <= 0 {
			t.Errorf("未声明的指标也要记录平台缺省（否则回放无法复现），实际 %v", art.PracticalEffects)
		}
	})
}

// TestReportDTOCarriesPracticalEffects 守住「报告对外可见」这一环。
//
// 破坏方式：删掉 dto.go reportFromOptimizer 里的 PracticalEffects 赋值 ⇒ 红。
func TestReportDTOCarriesPracticalEffects(t *testing.T) {
	dto := reportFromOptimizer(&optimizer.Report{
		Goal:             &optimizer.Goal{ID: "g", Minimize: []string{"cost"}, MaxExperiments: 1},
		PracticalEffects: map[string]float64{"cost": 0.5},
	})
	if dto == nil {
		t.Fatal("DTO 为空")
	}
	if got := dto.PracticalEffects["cost"]; got != 0.5 {
		t.Fatalf("报告 DTO 应带上生效门槛 0.5，实际 %v —— "+
			"用户看不到门槛就无从复核「这批候选按什么标准判的」", dto.PracticalEffects)
	}
	// 用户提交的 Goal 里不能凭空出现阈值（用户端未开放声明）。
	if dto.Goal.GoalID != "g" {
		t.Errorf("Goal DTO 应原样保留用户提交内容，实际 %+v", dto.Goal)
	}
}

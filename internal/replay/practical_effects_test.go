package replay

import (
	"encoding/json"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
)

// 本文件守住「生效门槛随工件落盘、回放优先用工件阈值、缺失回落必须 emit」三件事。
//
// # 为什么这三件事要一起测
//
// 它们是一个承诺的三个环节：记录 → 使用 → 缺失时的告知。任何一环断掉，
// 「回放 = 可复现地重放历史」就变成一句空话，而且**不会报错**：
// 工件照常产出、回放照常给出结论，只是结论悄悄变成了「用今天的手册重跑一遍」。
// 对影子评估来说这就是最坏的情况 —— 上层会拿一份不可复现的对比去晋级策略。

// thresholdAdapter 只覆写 Describe()，其余方法原样转发（嵌入接口避免手写 11 个转发）。
//
// 用它来模拟「Adapter 版本变了、阈值被改过」这件事：同一个回放任务在改动前后
// 应当得出同一判定，靠的就是工件里记录的历史阈值。
type thresholdAdapter struct {
	adapter.Adapter
	thresholds map[string]float64
}

// ObserveDependencies 转发给被包裹的 Adapter（理由见 schemasAdapter 的同名方法）。
func (a thresholdAdapter) ObserveDependencies() []adapter.LiveDependencyFact {
	if o, ok := a.Adapter.(adapter.DependencyObserver); ok {
		return o.ObserveDependencies()
	}
	return adapter.NoExternalDependencyFacts()
}

// Describe 在原始 Manifest 上叠加指标阈值声明（深拷 MetricSchemas，避免污染单例）。
func (a thresholdAdapter) Describe() *adapter.Manifest {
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

// costThresholdAdapter 是「给 fakeAdapter 的 cost 指标声明阈值」的包装。
//
// fakeAdapter 的 Manifest 没有 MetricSchemas，因此这里显式补一条（阈值来自 map），
// 使测试可以构造「Adapter 声明了某个值与工件记录冲突」的场景。
func costThresholdAdapter(threshold float64) adapter.Adapter {
	return thresholdAdapter{
		Adapter: &schemasAdapter{Adapter: &fakeAdapter{}, schemas: []adapter.MetricSchema{
			{Name: "cost", Type: "gauge", Unit: "u", LowerIsBetter: true, PracticalEffectThreshold: threshold},
		}},
		thresholds: map[string]float64{},
	}
}

// ObserveDependencies 转发给被包裹的 Adapter（P1-3 T06 需要）。
//
// ★ 本文件的两个包装都用「内嵌 adapter.Adapter 接口」收窄方法集，而
// `DependencyObserver` 是**可选接口** —— 内嵌接口会把它静默吃掉，
// 于是回放的门禁判 UNOBSERVED ⇒ 候选全被剥夺 ⇒ 本次回放变成 Skipped，
// 而失败信息完全不指向真因（看起来像「阈值对账坏了」）。
// 这是本仓库同一形态的第六处，规则见 N32 §8：内嵌接口前先清点可选接口。
func (a schemasAdapter) ObserveDependencies() []adapter.LiveDependencyFact {
	if o, ok := a.Adapter.(adapter.DependencyObserver); ok {
		return o.ObserveDependencies()
	}
	return adapter.NoExternalDependencyFacts()
}

// schemasAdapter 在 Describe() 上追加指标声明（fakeAdapter 本身不带 MetricSchemas）。
type schemasAdapter struct {
	adapter.Adapter
	schemas []adapter.MetricSchema
}

func (a *schemasAdapter) Describe() *adapter.Manifest {
	base := a.Adapter.Describe()
	if base == nil {
		return nil
	}
	out := *base
	out.MetricSchemas = make([]adapter.MetricSchema, len(a.schemas))
	copy(out.MetricSchemas, a.schemas)
	return &out
}

// TestRecorderRecordsPracticalEffects 守住「写进工件」这一环。
//
// 破坏方式：删掉 recorder.go 里的 `PracticalEffects: CloneFloatMap(spec.PracticalEffects)`
// ⇒ 工件里没有 practical_effects，子断言红（payload 里也查不到该键）。
func TestRecorderRecordsPracticalEffects(t *testing.T) {
	rec := NewRecorder(nil) // 仅内存态
	goal := &optimizer.Goal{ID: "g", Minimize: []string{"cost"}, MaxExperiments: 2}
	effects := map[string]float64{"cost": 0.5}

	art, err := rec.Capture(CaptureSpec{
		TaskID:           "task-pe",
		ProgramID:        "test",
		AdapterID:        "test-adapter",
		AdapterVersion:   "1.0.0",
		SourceType:       "binary",
		Rounds:           3,
		ConfigSnapshot:   ConfigSnapshot{Configuration: map[string]interface{}{"workers": 1}},
		Goal:             goal,
		PracticalEffects: effects,
	})
	if err != nil {
		t.Fatalf("Capture 失败: %v", err)
	}

	if got := art.PracticalEffects["cost"]; got != 0.5 {
		t.Fatalf("工件未记录生效门槛：%v", art.PracticalEffects)
	}

	// 必须真的落进序列化载荷（只在内存结构里有一份不算「记录下来」）。
	payload, err := art.Payload()
	if err != nil {
		t.Fatalf("Payload 失败: %v", err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(payload, &m); err != nil {
		t.Fatalf("Payload 解析失败: %v", err)
	}
	raw, ok := m["practical_effects"].(map[string]interface{})
	if !ok || raw["cost"] != 0.5 {
		t.Fatalf("载荷里应带 practical_effects（键名与 optimizer.Goal 一致），实际：%s", payload)
	}

	// 深拷贝：采集方之后改写自己的 map 不得污染历史记录。
	effects["cost"] = 0.99
	if art.PracticalEffects["cost"] != 0.5 {
		t.Errorf("工件应持有独立副本，实际被采集方改写污染：%v", art.PracticalEffects)
	}
}

// TestReplayUsesArtifactPracticalEffects 守住「优先用工件阈值」这一环。
//
// 破坏方式：删掉 executor.go 里的 `engine.SetPracticalEffectsPinned(pinned)`
// ⇒ 判定退回 Adapter 声明的 0.01，结果里的门槛变成 0.01，子断言红。
func TestReplayUsesArtifactPracticalEffects(t *testing.T) {
	art := newTestArtifact("task-pref")
	// 工件记录的阈值（0.9）与「当前 Adapter 声明」（0.01）刻意不同。
	art.PracticalEffects = map[string]float64{"cost": 0.9}

	ex := NewReplayExecutor(ExecutorOpts{})
	res, err := ex.Execute(art, newTestScope("grid"), costThresholdAdapter(0.01))
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	if res.Error != "" {
		t.Fatalf("回放基础设施失败: %s", res.Error)
	}

	if got := res.PracticalEffects["cost"]; got != 0.9 {
		t.Fatalf("回放应使用工件记录的门槛 0.9，实际 %v（来源 %s）—— "+
			"若为 0.01 说明它读了当前 Adapter 声明，Adapter 一改历史判定就变",
			got, res.PracticalEffectsOrigin)
	}
	if res.PracticalEffectsOrigin != PracticalEffectsOriginArtifact {
		t.Errorf("门槛来源应标 %q，实际 %q", PracticalEffectsOriginArtifact, res.PracticalEffectsOrigin)
	}
	if len(res.Notices) != 0 {
		t.Errorf("工件已记录门槛时不应有回落说明，实际 %v", res.Notices)
	}
}

// TestReplayFallsBackToManifestAndEmits 守住「缺失回落必须 emit（不许静默）」。
//
// 破坏方式（三种，各自对应一条断言）：
//   - 删掉 executor.go 里的 `notices = append(...)` / `e.emitNotice(...)`
//     ⇒ Notices 与 Emit 两条断言红；
//   - 把 origin 恒设为 artifact ⇒ 来源断言红；
//   - 把回落改成「用平台缺省而不读 manifest」⇒ 门槛值断言红（0.01 才是声明值）。
func TestReplayFallsBackToManifestAndEmits(t *testing.T) {
	art := newTestArtifact("task-fallback")
	art.PracticalEffects = nil // 模拟「该字段引入之前采集的老工件」

	var emitted []string
	ex := NewReplayExecutor(ExecutorOpts{Emit: func(taskID, message string) {
		emitted = append(emitted, taskID+"|"+message)
	}})
	res, err := ex.Execute(art, newTestScope("grid"), costThresholdAdapter(0.01))
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	if res.Error != "" {
		t.Fatalf("回放基础设施失败: %s", res.Error)
	}

	// 1. 缺失时回落当前 Adapter 声明（0.01），不是平台缺省。
	if got := res.PracticalEffects["cost"]; got != 0.01 {
		t.Errorf("缺失记录时应回落当前 Adapter 声明的 0.01，实际 %v", got)
	}
	// 2. 来源如实标成 manifest。
	if res.PracticalEffectsOrigin != PracticalEffectsOriginManifest {
		t.Errorf("门槛来源应标 %q，实际 %q", PracticalEffectsOriginManifest, res.PracticalEffectsOrigin)
	}
	// 3. 结构化说明必须带出来（不许静默）。
	if len(res.Notices) != 1 {
		t.Fatalf("缺失回落必须留下 1 条说明，实际 %v", res.Notices)
	}
	for _, want := range []string{"未记录生效门槛", "回落当前 Adapter", "可复现"} {
		if !strings.Contains(res.Notices[0], want) {
			t.Errorf("回落说明缺少 %q：%s", want, res.Notices[0])
		}
	}
	// 4. 事件出口必须真的被调用（回放没有任务级事件流，这是唯一的实时出口）。
	if len(emitted) != 1 {
		t.Fatalf("回落必须 emit 一次，实际 %v", emitted)
	}
	if !strings.HasPrefix(emitted[0], art.TaskID+"|") || !strings.Contains(emitted[0], "未记录生效门槛") {
		t.Errorf("emit 文案/任务号不符：%q", emitted[0])
	}
}

// TestReplayLegacyArtifactWithoutField 守住向后兼容：老工件（JSON 里没有该键）行为不变。
//
// 老工件是真实存在的（库里已经有上一轮采集的工件），它们的反序列化结果必须
// 等于「字段缺省」而不是「字段为空但判定崩掉」。
func TestReplayLegacyArtifactWithoutField(t *testing.T) {
	legacy := `{
		"task_id": "task-legacy",
		"program_id": "test",
		"adapter_id": "test-adapter",
		"adapter_version": "1.0.0",
		"source_type": "binary",
		"rounds": 3,
		"config_snapshot": {"program_version": "", "work_dir": "", "environment": null, "configuration": {"workers": 1}},
		"workload": {"id": "wl-1", "duration_seconds": 0, "warmup_seconds": 0, "concurrency": 0, "request_rate": 0},
		"goal": {"goal_id": "g", "minimize": ["cost"], "constraints": null, "max_experiments": 3},
		"baseline": {},
		"strategy_context": {"replay_seed": 7, "active_strategies": null},
		"captured_at": "2026-01-01T00:00:00Z"
	}`
	var art ReplayArtifact
	if err := json.Unmarshal([]byte(legacy), &art); err != nil {
		t.Fatalf("老工件解析失败（破坏了向后兼容）: %v", err)
	}
	if art.PracticalEffects != nil {
		t.Fatalf("老工件不应凭空得到 practical_effects，实际 %v", art.PracticalEffects)
	}

	res, err := NewReplayExecutor(ExecutorOpts{}).Execute(&art, newTestScope("grid"), costThresholdAdapter(0.01))
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	if res.Error != "" {
		t.Fatalf("老工件回放不应基础设施失败: %s", res.Error)
	}
	// 行为与改造前一致：照常给出结论，只是如实标注门槛来自 manifest 并留下说明。
	if res.PracticalEffectsOrigin != PracticalEffectsOriginManifest {
		t.Errorf("老工件应标 %q，实际 %q", PracticalEffectsOriginManifest, res.PracticalEffectsOrigin)
	}
	if len(res.Notices) != 1 {
		t.Errorf("老工件必须留下回落说明，实际 %v", res.Notices)
	}
}

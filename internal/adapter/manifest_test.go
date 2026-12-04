package adapter

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestManifestFields(t *testing.T) {
	m := &Manifest{
		AdapterID:  "go-adapter",
		Version:    "1.0.0",
		SDKVersion: "1.0.0",
		Type:       "language",
		Capabilities: []string{
			"source_analysis", "build", "unit_test",
			"cpu_profile", "parameter_tuning",
		},
		SupportedLanguages: []string{"go"},
		Interfaces:         []string{"describe", "discover", "benchmark"},
	}
	if m.AdapterID != "go-adapter" || m.Type != "language" {
		t.Errorf("Manifest 字段不正确")
	}
	if len(m.Capabilities) != 5 || len(m.SupportedLanguages) != 1 {
		t.Errorf("能力/语言声明不完整")
	}
}

func TestManifestJSONRoundtrip(t *testing.T) {
	m := &Manifest{AdapterID: "go-adapter", Version: "1.0.0", SDKVersion: "1.0.0", Type: "language"}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var m2 Manifest
	if err := json.Unmarshal(b, &m2); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if m2.AdapterID != "go-adapter" {
		t.Errorf("反序列化后 AdapterID 不匹配")
	}
}

func TestParameterSchemaFields(t *testing.T) {
	p := &ParameterSchema{
		Name: "worker_threads", Type: "integer", Description: "worker 数",
		Default: 8, Minimum: 1, Maximum: 64,
		Risk: "medium", RestartRequired: true,
	}
	if p.Name != "worker_threads" || p.Type != "integer" {
		t.Errorf("参数 schema 字段不正确")
	}
	if p.Minimum != 1 || p.Maximum != 64 {
		t.Errorf("参数范围不正确")
	}
}

func TestParameterSchemaEnum(t *testing.T) {
	p := &ParameterSchema{Name: "mode", Type: "enum", Enum: []string{"naive", "fast"}, Default: "naive"}
	if len(p.Enum) != 2 {
		t.Errorf("枚举参数应有 2 个候选值")
	}
}

func TestCanonicalLanguage(t *testing.T) {
	cases := map[string]string{
		"Go":     "go",
		"golang": "go",
		"C++":    "cpp",
		"cpp":    "cpp",
		"Python": "python",
		"Java":   "java",
		"Rust":   "rust",
		" C++ ":  "cpp",
		// C#：显示名与别名都要归一到 adapter 声明的语言键。
		"C#":         "csharp",
		"csharp":     "csharp",
		"cs":         "csharp",
		".NET":       "csharp",
		"dotnet":     "csharp",
		"JavaScript": "javascript",
		"PHP":        "php",
	}
	for in, want := range cases {
		if got := CanonicalLanguage(in); got != want {
			t.Errorf("CanonicalLanguage(%q)=%q，期望 %q", in, got, want)
		}
	}
}

// TestMetricSchemaPracticalEffectThresholdJSONCompat 守住「新增字段不改变既有载荷」。
//
// 这条不是形式主义的兼容性测试：Manifest 会经 HTTP 下发到 controlplane 前端、
// 落进 adapter 详情接口、并随远端 worker 的 external_manifest 传过去。
// 如果新字段没有 omitempty，所有未声明阈值的 Adapter 的序列化结果都会多出一个
// 字段，前端/外部实现若做严格 schema 校验会直接报「多了未知字段」。
//
// 破坏方式：把 tag 改成 `json:"practical_effect_threshold"`（去掉 omitempty）
// ⇒ 「未声明时不出现该键」子用例立刻红。
func TestMetricSchemaPracticalEffectThresholdJSONCompat(t *testing.T) {
	t.Run("未声明时不出现该键", func(t *testing.T) {
		m := &Manifest{
			AdapterID: "legacy-adapter",
			MetricSchemas: []MetricSchema{
				{Name: "cpu_seconds", Type: "gauge", Unit: "s", LowerIsBetter: true},
			},
		}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("序列化失败: %v", err)
		}
		if strings.Contains(string(b), "practical_effect_threshold") {
			t.Errorf("未声明阈值时不该出现该字段（会改变既有 Manifest 载荷）：%s", string(b))
		}
	})

	t.Run("旧载荷（无该字段）能反序列化且阈值为 0", func(t *testing.T) {
		legacy := `{"adapter_id":"legacy-adapter","metric_schemas":[` +
			`{"name":"cpu_seconds","type":"gauge","unit":"s","lower_is_better":true}]}`
		var m Manifest
		if err := json.Unmarshal([]byte(legacy), &m); err != nil {
			t.Fatalf("反序列化旧载荷失败: %v", err)
		}
		if len(m.MetricSchemas) != 1 {
			t.Fatalf("指标数 = %d，期望 1", len(m.MetricSchemas))
		}
		if got := m.MetricSchemas[0].PracticalEffectThreshold; got != 0 {
			t.Errorf("旧载荷的阈值应为 0（=未声明），实际 %v", got)
		}
	})

	t.Run("声明后能往返", func(t *testing.T) {
		m := &Manifest{MetricSchemas: []MetricSchema{
			{Name: "latency_p99_ms", Type: "gauge", Unit: "ms", LowerIsBetter: true, PracticalEffectThreshold: 0.2},
		}}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("序列化失败: %v", err)
		}
		if !strings.Contains(string(b), `"practical_effect_threshold":0.2`) {
			t.Fatalf("声明值未出现在载荷里：%s", string(b))
		}
		var back Manifest
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatalf("反序列化失败: %v", err)
		}
		if back.MetricSchemas[0].PracticalEffectThreshold != 0.2 {
			t.Errorf("往返后阈值 = %v，期望 0.2", back.MetricSchemas[0].PracticalEffectThreshold)
		}
	})
}

// TestManifestPracticalEffects 守住「声明 → 评价层投影」这一跳。
//
// 只收录 > 0 的声明：0 表示未声明（回落平台缺省），负数同样非法；
// 两者都**不能**出现在 map 里，否则评价层会把「没声明」当成「门槛为 0」，
// 于是任何变化都算「有实际意义」—— 噪声会被全部判成退化。
func TestManifestPracticalEffects(t *testing.T) {
	t.Run("只收录已声明的指标", func(t *testing.T) {
		m := &Manifest{MetricSchemas: []MetricSchema{
			{Name: "throughput", PracticalEffectThreshold: 0.15},
			{Name: "latency_ms", PracticalEffectThreshold: 0},   // 未声明
			{Name: "cpu_seconds", PracticalEffectThreshold: -1}, // 非法
			{Name: "  ", PracticalEffectThreshold: 0.3},         // 名字为空
			{Name: "memory_bytes", PracticalEffectThreshold: 0.35},
		}}
		got := m.PracticalEffects()
		if len(got) != 2 {
			t.Fatalf("应只收录 2 个已声明指标，实际 %d：%v", len(got), got)
		}
		if got["throughput"] != 0.15 || got["memory_bytes"] != 0.35 {
			t.Errorf("投影值不对：%v", got)
		}
		for _, absent := range []string{"latency_ms", "cpu_seconds", ""} {
			if _, ok := got[absent]; ok {
				t.Errorf("未声明/非法的指标 %q 不该出现在投影里：%v", absent, got)
			}
		}
	})

	t.Run("没有任何声明时返回 nil", func(t *testing.T) {
		if got := (&Manifest{}).PracticalEffects(); got != nil {
			t.Errorf("没有声明应返回 nil，实际 %v", got)
		}
		if got := (*Manifest)(nil).PracticalEffects(); got != nil {
			t.Errorf("nil Manifest 应返回 nil（调用方不必判空），实际 %v", got)
		}
	})
}

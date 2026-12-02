package adapter

import (
	"encoding/json"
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

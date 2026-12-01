package bootstrap

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// TestBuiltinsRegistersRustAdapter 校验 Rust 语言适配器已被接入 Composition Root。
//
// 这是「GET /api/v1/adapters 能看到 rust-adapter」的最小保障：
// 注册中心是 API 的唯一数据源，Manifest 能注册成功即意味着前端可见。
func TestBuiltinsRegistersRustAdapter(t *testing.T) {
	r := Builtins()
	m, err := r.GetManifest("rust-adapter")
	if err != nil {
		t.Fatalf("rust-adapter 未注册: %v", err)
	}
	if m.Type != adapter.AdapterTypeLanguage {
		t.Errorf("rust-adapter type = %s, 期望 language", m.Type)
	}
	if m.Language != "rust" {
		t.Errorf("rust-adapter language = %s, 期望 rust", m.Language)
	}
	if !m.SupportsLanguage("rust") {
		t.Errorf("rust-adapter 应声明支持 rust 语言")
	}
	// Rust 的核心调优维度必须在 Manifest 中声明（前端据此渲染参数面板）。
	names := make(map[string]bool, len(m.ParameterSchemas))
	for _, p := range m.ParameterSchemas {
		names[p.Name] = true
	}
	for _, want := range []string{
		"opt_level", "lto", "codegen_units", "panic", "strip", "incremental",
		"target_cpu", "target_features", "rayon_threads", "tokio_worker_threads",
	} {
		if !names[want] {
			t.Errorf("rust-adapter 参数 Schema 缺少 %s", want)
		}
	}
	// 语言解析必须能按 "Rust"（大小写/别名）命中该适配器。
	if _, got, err := r.ResolveLanguage("Rust"); err != nil || got == nil || got.AdapterID != "rust-adapter" {
		t.Errorf("ResolveLanguage(Rust) 应命中 rust-adapter，实际 err=%v", err)
	}
}

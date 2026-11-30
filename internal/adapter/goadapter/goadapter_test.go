package goadapter

import (
	"os"
	"path/filepath"
	"testing"

	"rsi-platform/internal/adapter"
)

func TestGoAdapterDescribe(t *testing.T) {
	g := New()
	m := g.Describe()
	if m.AdapterID != "go-adapter" {
		t.Errorf("AdapterID 错误: %s", m.AdapterID)
	}
	if m.Type != adapter.AdapterTypeLanguage {
		t.Errorf("Type 应为 language，实际 %s", m.Type)
	}
	if m.Language != "go" {
		t.Errorf("Language 应为 go")
	}
	if m.CapabilityLevel != adapter.CapabilityBenchmark {
		t.Errorf("能力分级应为 L2，实际 %s", m.CapabilityLevel)
	}
	if !m.SupportsCapability(adapter.CapProgramDiscovery) || !m.SupportsCapability(adapter.CapBenchmark) {
		t.Errorf("Manifest 缺少核心能力声明")
	}
	if len(m.ParameterSchemas) == 0 {
		t.Errorf("参数 Schema 不应为空")
	}
}

func TestGoAdapterDiscover(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/demo\n\ngo 1.22\n")

	g := New()
	r, err := g.Discover(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("Discover 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("Discover 应成功，实际 %s: %s", r.Status, r.Error)
	}
	if r.Data["language"] != "go" {
		t.Errorf("语言识别错误: %v", r.Data["language"])
	}
	if r.Data["module"] != "example.com/demo" {
		t.Errorf("module 识别错误: %v", r.Data["module"])
	}
}

func TestGoAdapterDiscoverNonGo(t *testing.T) {
	dir := t.TempDir() // 空目录，无 go.mod
	g := New()
	r, _ := g.Discover(&adapter.Context{WorkDir: dir})
	if r.Status != adapter.StatusFailed {
		t.Errorf("非 Go 项目应返回 FAILED，实际 %s", r.Status)
	}
}

func TestGoAdapterValidateEnvironment(t *testing.T) {
	g := New()
	r, _ := g.ValidateEnvironment(&adapter.Context{})
	if r.Status != adapter.StatusSuccess {
		t.Errorf("本机应存在 go 工具链，实际 %s: %s", r.Status, r.Error)
	}
}

func TestGoAdapterValidateEnvironmentMissing(t *testing.T) {
	t.Setenv("PATH", "/nonexistent")
	g := New()
	r, _ := g.ValidateEnvironment(&adapter.Context{})
	if r.Status != adapter.StatusFailed {
		t.Errorf("go 缺失应返回 FAILED，实际 %s", r.Status)
	}
}

func TestGoAdapterInspect(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/inspect\n\ngo 1.21\n")

	g := New()
	r, _ := g.Inspect(&adapter.Context{WorkDir: dir})
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("Inspect 应成功，实际 %s", r.Status)
	}
	if r.Data["go_version"] != "1.21" {
		t.Errorf("go 版本识别错误: %v", r.Data["go_version"])
	}
}

func TestGoAdapterDiscoverParameters(t *testing.T) {
	g := New()
	r, _ := g.DiscoverParameters(&adapter.Context{})
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("DiscoverParameters 应成功")
	}
	if len(r.Parameters) != 2 {
		t.Fatalf("应返回 2 个可调参数（size 属 workload 非参数），实际 %d", len(r.Parameters))
	}
	names := map[string]bool{}
	for _, p := range r.Parameters {
		names[p.Name] = true
	}
	for _, want := range []string{"workers", "buffer_size"} {
		if !names[want] {
			t.Errorf("缺少参数 %s", want)
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
}

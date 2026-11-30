package optimizer

import (
	"testing"

	"rsi-platform/internal/adapter"
)

func TestBuildSpace(t *testing.T) {
	schemas := []adapter.ParameterSchema{
		{Name: "workers", Type: "integer", Default: 4, Minimum: 1, Maximum: 64},
		{Name: "buffer_size", Type: "integer", Default: 0, Minimum: 0, Maximum: 1024},
		{Name: "mode", Type: "enum", Enum: []string{"naive", "fast"}, Default: "naive"},
	}
	space, err := BuildSpace(schemas)
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}
	if len(space.Parameters) != 3 {
		t.Fatalf("应有 3 个参数，实际 %d", len(space.Parameters))
	}
	w := space.Parameters[0]
	if w.Name != "workers" || w.Type != "integer" {
		t.Errorf("参数名/类型错误: %+v", w)
	}
	if w.Min != 1 || w.Max != 64 {
		t.Errorf("参数范围错误: min=%v max=%v", w.Min, w.Max)
	}
	m := space.Parameters[2]
	if m.Type != "enum" || len(m.Enum) != 2 {
		t.Errorf("枚举参数错误: %+v", m)
	}
}

func TestBuildSpaceEmpty(t *testing.T) {
	space, err := BuildSpace(nil)
	if err != nil {
		t.Fatalf("空 schema 不应报错: %v", err)
	}
	if len(space.Parameters) != 0 {
		t.Errorf("空 schema 应产生空空间")
	}
}

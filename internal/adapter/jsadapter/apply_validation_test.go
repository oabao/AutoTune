package jsadapter

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// N46 复现用例：修复前 jsadapter.ApplyConfiguration 只做内存合并（零校验）。
// js 的参数最多（22 个），拼写错误的面也最大：max_old_space 少写 _size 时
// V8 堆上限不会被设置，指标等于基线却报 SUCCESS。

func TestApplyConfiguration_RejectsUndeclaredParameter(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"max_old_space": 1024})
	if err != nil {
		t.Fatalf("校验失败不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明参数 max_old_space 必须被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "max_old_space") {
		t.Fatalf("失败文案必须点名被拒参数，实际 %q", res.Error)
	}
	if !strings.Contains(res.Error, "max_old_space_size") {
		t.Fatalf("失败文案应给出正确写法建议，实际 %q", res.Error)
	}
	if _, leaked := ctx.Configuration["max_old_space"]; leaked {
		t.Fatalf("被拒绝的配置不得写入 ctx.Configuration，实际 %v", ctx.Configuration)
	}
}

func TestApplyConfiguration_RejectsOutOfRange(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	cases := []struct {
		name  string
		value interface{}
		want  string
	}{
		{"workers", 0, "下界"},                // 声明区间 1-128
		{"max_old_space_size", 8, "下界"},     // 声明区间 64-16384
		{"max_semi_space_size", 4096, "上界"}, // 声明区间 1-512
	}
	for _, c := range cases {
		res, err := a.ApplyConfiguration(ctx, map[string]interface{}{c.name: c.value})
		if err != nil {
			t.Fatalf("%s: 不应返回执行错误: %v", c.name, err)
		}
		if res.Status != adapter.StatusFailed {
			t.Fatalf("%s=%v 越界应被拒绝，实际 %+v", c.name, c.value, res)
		}
		if !strings.Contains(res.Error, c.name) || !strings.Contains(res.Error, c.want) {
			t.Fatalf("%s=%v 的失败文案应点名参数与原因，实际 %q", c.name, c.value, res.Error)
		}
	}
}

func TestApplyConfiguration_RejectsWrongType(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"jitless": "maybe"})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("jitless=\"maybe\" 应被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "jitless") || !strings.Contains(res.Error, "布尔") {
		t.Fatalf("失败文案应点名参数与类型要求，实际 %q", res.Error)
	}
}

// TestApplyConfiguration_RejectsEnumOutOfCandidates 证明枚举外取值被拒绝。
func TestApplyConfiguration_RejectsEnumOutOfCandidates(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"package_manager": "bun"})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("package_manager=bun 应被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "package_manager") || !strings.Contains(res.Error, "bun") {
		t.Fatalf("失败文案应点名参数与非法取值，实际 %q", res.Error)
	}
}

func TestApplyConfiguration_AcceptsDeclaredKeys(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	cfg := map[string]interface{}{
		"workers":           4,
		"size":              1000000,
		"rounds":            5,
		"uv_threadpool_size": 8,
		"mode_flag":         "--mode",
		"command":           "/usr/bin/node",
		"task_id":           "task-n46",
	}
	res, err := a.ApplyConfiguration(ctx, cfg)
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("已声明的键应被接受，实际 %+v", res)
	}
}

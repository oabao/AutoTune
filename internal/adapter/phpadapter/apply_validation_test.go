package phpadapter

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// N46 复现用例：修复前 phpadapter.ApplyConfiguration 只做内存合并（零校验）。
// php 有 20+ 个 ini 维度，拼错任意一个（如 opcache_jit 写成 opcache_jitt）都会
// 让 opcache 的 JIT 停留在默认 off，指标等于基线却报 SUCCESS。

func TestApplyConfiguration_RejectsUndeclaredParameter(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"opcache_jitt": "tracing"})
	if err != nil {
		t.Fatalf("校验失败不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明参数 opcache_jitt 必须被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "opcache_jitt") {
		t.Fatalf("失败文案必须点名被拒参数，实际 %q", res.Error)
	}
	if !strings.Contains(res.Error, "opcache_jit") {
		t.Fatalf("失败文案应给出正确写法建议（opcache_jit），实际 %q", res.Error)
	}
	if _, leaked := ctx.Configuration["opcache_jitt"]; leaked {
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
		{"opcache_memory_consumption", 4, "下界"}, // 声明区间 8-4096
		{"pm_max_children", 0, "下界"},            // 声明区间 1-4096
		{"cli_server_workers", 512, "上界"},       // 声明区间 1-128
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
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"opcache_enable": "sure"})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("opcache_enable=\"sure\" 应被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "opcache_enable") || !strings.Contains(res.Error, "布尔") {
		t.Fatalf("失败文案应点名参数与类型要求，实际 %q", res.Error)
	}
}

// TestApplyConfiguration_RejectsEnumOutOfCandidates 证明 opcache_jit 的枚举越界被拒绝。
func TestApplyConfiguration_RejectsEnumOutOfCandidates(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"opcache_jit": "turbo"})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("opcache_jit=turbo 应被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "opcache_jit") || !strings.Contains(res.Error, "turbo") {
		t.Fatalf("失败文案应点名参数与非法取值，实际 %q", res.Error)
	}
}

func TestApplyConfiguration_AcceptsDeclaredKeys(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	cfg := map[string]interface{}{
		"opcache_jit":         "tracing",
		"size":                1000000,
		"rounds":              5,
		"cli_server_workers":  4,
		"command":             "/usr/bin/php",
		"task_id":             "task-n46",
	}
	res, err := a.ApplyConfiguration(ctx, cfg)
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("已声明的键应被接受，实际 %+v", res)
	}
}

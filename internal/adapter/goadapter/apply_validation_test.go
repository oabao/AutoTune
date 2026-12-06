package goadapter

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// N46 复现用例：修复前 goadapter.ApplyConfiguration 只做内存合并（零校验），
// 未知参数被静默接受 —— apply 报 SUCCESS，参数却不会被 envOf 注入，
// 目标程序按默认值运行，指标等于基线。优化器据此得出「这个方向没用」的假结论。

// TestApplyConfiguration_RejectsUndeclaredParameter 证明「未知参数不再被静默接受」。
func TestApplyConfiguration_RejectsUndeclaredParameter(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}

	// "worker" 是 "workers" 的常见拼写错误 —— 正是 N46 的真实触发形态。
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"worker": 8})
	if err != nil {
		t.Fatalf("校验失败不应返回执行错误（应落在 Result.Error 里）: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明参数 worker 必须被拒绝，实际 %+v（静默接受 ⇒ 指标等于基线却报成功）", res)
	}
	if !strings.Contains(res.Error, "worker") {
		t.Fatalf("失败文案必须点名被拒参数，实际 %q", res.Error)
	}
	if !strings.Contains(res.Error, "workers") {
		t.Fatalf("失败文案应给出正确写法建议（workers），实际 %q", res.Error)
	}
	if _, leaked := ctx.Configuration["worker"]; leaked {
		t.Fatalf("被拒绝的配置不得写入 ctx.Configuration，实际 %v", ctx.Configuration)
	}
}

// TestApplyConfiguration_RejectsOutOfRange 证明取值越界被拒绝并点名。
func TestApplyConfiguration_RejectsOutOfRange(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	cases := []struct {
		name  string
		value interface{}
		want  string
	}{
		{"workers", 0, "下界"},      // 声明区间 1-64
		{"workers", 4096, "上界"},   // 声明区间 1-64
		{"buffer_size", 2048, "上界"}, // 声明区间 0-1024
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
			t.Fatalf("%s=%v 的失败文案应点名参数与原因（含 %q），实际 %q", c.name, c.value, c.want, res.Error)
		}
	}
}

// TestApplyConfiguration_RejectsWrongType 证明类型不符被拒绝。
func TestApplyConfiguration_RejectsWrongType(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"workers": "eight"})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("workers=\"eight\" 应被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "workers") || !strings.Contains(res.Error, "整数") {
		t.Fatalf("失败文案应点名参数与类型要求，实际 %q", res.Error)
	}
}

// TestApplyConfiguration_AcceptsDeclaredKeys 保证校验没有误伤合法键：
// 可调参数（workers / buffer_size）、LoadDimensions 声明的负载维度（size）、
// 平台注入的内部键（command）都必须照旧被接受。
func TestApplyConfiguration_AcceptsDeclaredKeys(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	cfg := map[string]interface{}{
		"workers":     8,
		"buffer_size": 64,
		"size":        1000000, // 只在 LoadDimensions 声明，无区间约束
		"command":     "/tmp/go-demo",
	}
	res, err := a.ApplyConfiguration(ctx, cfg)
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("已声明的键应被接受，实际 %+v", res)
	}
	if got := ctx.Configuration["size"]; got != 1000000 {
		t.Fatalf("size 应写入 ctx.Configuration，实际 %v", got)
	}
}

// TestApplyConfiguration_RejectsNilForDeclaredKey 证明已声明维度的 nil 取值被拒绝
// （nil 会被拼成 --size=<nil>，既不生效也不报错）。
func TestApplyConfiguration_RejectsNilForDeclaredKey(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"size": nil})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("size=nil 应被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "size") {
		t.Fatalf("失败文案应点名 size，实际 %q", res.Error)
	}
}

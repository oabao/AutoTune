package pyadapter

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// N46 复现用例：修复前 pyadapter.ApplyConfiguration 只做内存合并（零校验）。
// py 的 ParameterSchemas 只声明了 workers，但 --size 也是真正读取的配置键
// （LoadDimensions 已声明），因此校验必须同时接受它、拒绝其它一切。

func TestApplyConfiguration_RejectsUndeclaredParameter(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"threads": 8})
	if err != nil {
		t.Fatalf("校验失败不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明参数 threads 必须被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "threads") {
		t.Fatalf("失败文案必须点名被拒参数，实际 %q", res.Error)
	}
	if !strings.Contains(res.Error, "workers") {
		t.Fatalf("失败文案应给出正确写法建议（workers），实际 %q", res.Error)
	}
	if _, leaked := ctx.Configuration["threads"]; leaked {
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
		{"workers", 0, "下界"},   // 声明区间 1-32
		{"workers", 999, "上界"}, // 声明区间 1-32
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
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"workers": "many"})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("workers=\"many\" 应被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "workers") || !strings.Contains(res.Error, "整数") {
		t.Fatalf("失败文案应点名参数与类型要求，实际 %q", res.Error)
	}
}

func TestApplyConfiguration_AcceptsDeclaredKeys(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		"workers": 4,
		"size":    1000000, // LoadDimensions 声明，无区间约束
		"command": "/usr/bin/python3",
	})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("已声明的键应被接受，实际 %+v", res)
	}
}

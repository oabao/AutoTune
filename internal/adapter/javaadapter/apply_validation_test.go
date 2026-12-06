package javaadapter

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// N46 复现用例：修复前 javaadapter.ApplyConfiguration 只做内存合并（零校验），
// 未知参数被静默接受 —— 候选里的 size 拼错后程序跑默认规模，指标等于基线却报成功。

func TestApplyConfiguration_RejectsUndeclaredParameter(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"sizes": 10000000})
	if err != nil {
		t.Fatalf("校验失败不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明参数 sizes 必须被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "sizes") {
		t.Fatalf("失败文案必须点名被拒参数，实际 %q", res.Error)
	}
	if !strings.Contains(res.Error, "size") {
		t.Fatalf("失败文案应给出正确写法建议（size），实际 %q", res.Error)
	}
	if _, leaked := ctx.Configuration["sizes"]; leaked {
		t.Fatalf("被拒绝的配置不得写入 ctx.Configuration，实际 %v", ctx.Configuration)
	}
}

func TestApplyConfiguration_AcceptsDeclaredKeys(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		"size":    1000000, // LoadDimensions 声明
		"command": "/tmp/classes",
	})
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

// TestApplyConfiguration_RejectsJVMFlagKey 证明 java 的 JVM 维度当前**没有声明**，
// 因此候选写 jvm 参数必须失败（而不是「写进去但没人读」）。
func TestApplyConfiguration_RejectsJVMFlagKey(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"xmx_mb": 4096})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明的 xmx_mb 应被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "xmx_mb") {
		t.Fatalf("失败文案应点名 xmx_mb，实际 %q", res.Error)
	}
}

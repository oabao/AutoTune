package cppadapter

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// N46 复现用例：修复前 cppadapter.ApplyConfiguration 只做内存合并（零校验），
// 未知参数被静默接受。候选里的 "szie": 10000000 不会进 runCppDemo 的 --size，
// 程序跑默认规模，指标等于基线但 apply 报 SUCCESS。

func TestApplyConfiguration_RejectsUndeclaredParameter(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"szie": 10000000})
	if err != nil {
		t.Fatalf("校验失败不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明参数 szie 必须被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "szie") {
		t.Fatalf("失败文案必须点名被拒参数，实际 %q", res.Error)
	}
	if !strings.Contains(res.Error, "size") {
		t.Fatalf("失败文案应给出正确写法建议（size），实际 %q", res.Error)
	}
	if _, leaked := ctx.Configuration["szie"]; leaked {
		t.Fatalf("被拒绝的配置不得写入 ctx.Configuration，实际 %v", ctx.Configuration)
	}
}

func TestApplyConfiguration_AcceptsDeclaredKeys(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		"size":    1000000, // LoadDimensions 声明
		"command": "/tmp/cpp-demo-bin",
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

// TestApplyConfiguration_RejectsRoundKey 证明「本 Adapter 根本没有的参数」也被拒绝。
//
// cpp-demo 的 --rounds 在 runCppDemo 里写死为 5，配置键 rounds 不会被读取；
// 候选写 rounds 必须失败，而不是「写进去了但什么都没发生」。
func TestApplyConfiguration_RejectsRoundKey(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"rounds": 10})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明的 rounds 应被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "rounds") {
		t.Fatalf("失败文案应点名 rounds，实际 %q", res.Error)
	}
}

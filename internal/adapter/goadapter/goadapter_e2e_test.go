package goadapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/sandbox"
)

// buildDemo 构建 go-demo 示例程序到临时目录，返回二进制路径。
func buildDemo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go 工具链不可用，跳过端到端测试")
	}
	bin := filepath.Join(t.TempDir(), "go-demo")
	cmd := exec.Command("go", "build", "-o", bin, "rsi-platform/examples/go-demo")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("构建 go-demo 失败: %v\n%s", err, out)
	}
	return bin
}

func TestGoAdapterEndToEndMetrics(t *testing.T) {
	bin := buildDemo(t)
	g := New()
	ctx := &adapter.Context{
		Configuration: map[string]interface{}{"command": bin, "workers": 8, "size": 100000},
	}
	r, err := g.CollectMetrics(ctx)
	if err != nil {
		t.Fatalf("CollectMetrics 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("CollectMetrics 应成功，实际 %s: %s", r.Status, r.Error)
	}
	if r.Metrics["throughput"].Unit != "ops_per_sec" {
		t.Errorf("throughput 单位错误")
	}
	if r.Metrics["throughput"].Value <= 0 {
		t.Errorf("throughput 应为正数")
	}
	// 验收标准 §7.3 第 5 条：采集 CPU、Memory 和基础业务指标。
	if r.Metrics["cpu_seconds"].Unit != "s" {
		t.Errorf("cpu_seconds 单位错误")
	}
	if r.Metrics["memory_bytes"].Unit != "bytes" {
		t.Errorf("memory_bytes 单位错误")
	}
	if r.Metrics["memory_bytes"].Value <= 0 {
		t.Errorf("memory_bytes 应为正数（本次负载应有堆分配）")
	}
}

func TestGoAdapterEndToEndCorrectness(t *testing.T) {
	bin := buildDemo(t)
	g := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{"command": bin, "workers": 8}}
	r, err := g.ValidateCorrectness(ctx)
	if err != nil {
		t.Fatalf("ValidateCorrectness 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("正确性应通过，实际 %s: %s", r.Status, r.Error)
	}
	if r.Data["passed"] != true {
		t.Errorf("正确性应通过")
	}
}

func TestGoAdapterEndToEndStartStop(t *testing.T) {
	bin := buildDemo(t)
	g := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{"command": bin}}

	start, err := g.Start(ctx)
	if err != nil {
		t.Fatalf("Start 出错: %v", err)
	}
	if start.Status != adapter.StatusSuccess || start.ProcessID == 0 {
		t.Fatalf("Start 应返回进程号，实际 %+v", start)
	}

	hc, _ := g.HealthCheck(ctx)
	if hc.Health != adapter.HealthHealthy {
		t.Errorf("启动后应 HEALTHY，实际 %s", hc.Health)
	}

	stop, err := g.Stop(ctx)
	if err != nil {
		t.Fatalf("Stop 出错: %v", err)
	}
	if stop.Status != adapter.StatusSuccess {
		t.Errorf("Stop 应成功")
	}
}

func TestGoAdapterApplyConfigurationIdempotent(t *testing.T) {
	g := New()
	ctx := &adapter.Context{}
	_, _ = g.ApplyConfiguration(ctx, map[string]interface{}{"workers": 8})
	_, _ = g.ApplyConfiguration(ctx, map[string]interface{}{"workers": 16})
	if ctx.Configuration["workers"] != 16 {
		t.Errorf("重复 ApplyConfiguration 应为覆盖式合并（幂等），实际 %v", ctx.Configuration["workers"])
	}
}

// G3 回归：目标程序执行应经过 Sandbox，其 timeout 隔离对真实执行生效。
func TestGoAdapterExecutionGoesThroughSandbox(t *testing.T) {
	// 写一个会 hang 的脚本作为目标程序。
	script := filepath.Join(t.TempDir(), "slow.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatalf("写脚本失败: %v", err)
	}

	g := New()
	g.sandbox = sandbox.NewSandbox(sandbox.Limits{TimeoutSeconds: 1})
	ctx := &adapter.Context{Configuration: map[string]interface{}{"command": script}}

	start := time.Now()
	res, err := g.CollectMetrics(ctx)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("CollectMetrics 不应返回 error，实际: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("应因 sandbox 超时返回 FAILED 结果，实际 %s", res.Status)
	}
	if elapsed > 5*time.Second {
		t.Errorf("sandbox 超时应在 5s 内返回，实际 %v", elapsed)
	}
}

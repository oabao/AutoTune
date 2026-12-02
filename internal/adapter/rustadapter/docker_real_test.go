package rustadapter

import (
	"os"
	"path/filepath"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件是「真实容器验证」用例，默认跳过（需要本机 docker + 本地已有 rust 镜像）。
//
// 启用方式：
//
//	RSI_REAL_DOCKER_IMAGE=<本地已有的 rust 镜像> go test -run TestRealDocker -v ./internal/adapter/rustadapter/
//
// 它跑的是完整真实链路：容器内 cargo build --release → 宿主挂载目录落地产物 →
// 运行时容器内用「相对 workDir 的路径」执行该产物 → 解析目标程序 JSON。
// 之所以单独放一个文件：正常 `go test ./...` 不应依赖 docker，也不应拉镜像。

// TestRealDocker_RustDemoRelativePath 证明三件事：
//  1. 容器内 cargo build 能产出产物并落回宿主工作目录（D2：宿主工具链门禁已放开）；
//  2. 运行时用相对路径 ./target/release/rust-demo 能在容器内执行成功（D1）；
//  3. 运行时调优环境变量确实注入容器（D4：RAYON_NUM_THREADS 等）。
func TestRealDocker_RustDemoRelativePath(t *testing.T) {
	image := os.Getenv("RSI_REAL_DOCKER_IMAGE")
	if image == "" {
		t.Skip("未设置 RSI_REAL_DOCKER_IMAGE，跳过真实容器验证")
	}
	workDir, err := filepath.Abs(filepath.Join("..", "..", "..", "examples", "rust-demo"))
	if err != nil {
		t.Fatalf("解析示例目录失败: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(workDir, "Cargo.toml")); statErr != nil {
		t.Fatalf("示例目录缺少 Cargo.toml: %v", statErr)
	}

	env := &adapter.Environment{Kind: adapter.EnvDocker, Image: image}
	ctx := &adapter.Context{
		ProgramID:    "rust-demo",
		WorkDir:      workDir,
		Environments: &adapter.ProgramEnvironments{Build: env, Runtime: env},
		Configuration: map[string]interface{}{
			ParamRayonThreads: 2,
			ParamWorkers:      4,
			ParamSize:         200000,
			ParamIterations:   3,
		},
	}
	a := New()

	buildRes, err := a.Build(ctx)
	if err != nil {
		t.Fatalf("容器内构建返回错误: %v", err)
	}
	if buildRes.Status != adapter.StatusSuccess {
		t.Fatalf("容器内构建失败: %+v", buildRes)
	}
	bin := filepath.Join(workDir, "target", "release", "rust-demo")
	if info, statErr := os.Stat(bin); statErr != nil || info.IsDir() {
		t.Fatalf("容器构建未把产物落回宿主目录 %s: %v", bin, statErr)
	}
	t.Logf("容器内构建成功，产物: %s", bin)

	// 运行链路：resolveRunPlan 必须给出相对路径，再由容器执行。
	plan, err := a.resolveRunPlan(ctx, "once")
	if err != nil {
		t.Fatalf("resolveRunPlan 返回错误: %v", err)
	}
	if plan.program != "./target/release/rust-demo" {
		t.Fatalf("容器下 program 应为相对路径，实际 %q", plan.program)
	}

	metrics, err := a.CollectMetrics(ctx)
	if err != nil {
		t.Fatalf("CollectMetrics 返回错误: %v", err)
	}
	if metrics.Status != adapter.StatusSuccess {
		t.Fatalf("容器内执行目标程序失败: %+v", metrics)
	}
	if _, ok := metrics.Metrics["throughput"]; !ok {
		t.Fatalf("未采集到 throughput 指标: %+v", metrics.Metrics)
	}
	envList, _ := metrics.Data["environment"].([]string)
	if len(envList) == 0 {
		t.Fatalf("运行时环境变量未生效: %+v", metrics.Data)
	}
	t.Logf("容器内相对路径执行成功，metrics=%+v env=%v", metrics.Metrics, envList)
}

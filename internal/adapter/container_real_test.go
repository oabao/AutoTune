package adapter

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 本文件是 T5-4 的 V3：**无端口的日志心跳型** serve（Endpoint == nil → L3 探活）。
//
// rust / csharp 的 demo 是心跳型（不监听端口），它们的适配器把 Endpoint 传成 nil，
// 就绪门禁只能靠「容器日志里最后一行可解析 JSON 且 status=="running"」判定。
// 这条路径与 js/php 的 L2（HTTP 探活）完全不同，且**只有真机**才能证明：
// 假 docker 的 `logs` 子命令返回的是脚本里写死的字符串，永远不会体现「心跳真的在流」。
//
// 为什么不用 rust-demo 本体：`rust:alpine` 里跑 `cargo build` 需要拉 crate + 编译，
// 与本任务要验证的东西（L3 判据 + 生命周期）无关，且会让真机测试变得脆弱。
// 四个语言适配器都已把生命周期委托给同一个 StartServe（T5-2），因此这里直接验证
// 执行层的 L3 路径即可；js/php 的适配器层闭环已由 V1/V2 覆盖。
//
// 门禁：RSI_REAL_DOCKER=1。
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./internal/adapter/ -run TestRealDocker -v -timeout 10m

const (
	// realDockerGateEnv 是真机验证总开关。
	realDockerGateEnv = "RSI_REAL_DOCKER"
	// realHeartbeatImage 是本机已存在的 node 镜像（只用来跑一段心跳脚本）。
	realHeartbeatImage = "docker.1ms.run/library/node:20-alpine"
)

// requireRealDockerContainer 在「不允许真机验证」时跳过，并确认 docker / 镜像可用。
func requireRealDockerContainer(t *testing.T, image string) {
	t.Helper()
	if strings.TrimSpace(os.Getenv(realDockerGateEnv)) != "1" {
		t.Skipf("需 %s=1 才跑真机 docker 验证（常规 go test 不应拉起容器）", realDockerGateEnv)
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("找不到 docker CLI，跳过真机验证: %v", err)
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("docker daemon 不可用，跳过真机验证: %v\n%s", err, out)
	}
	if out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", image).CombinedOutput(); err != nil {
		t.Skipf("本地缺少镜像 %s（真机验证不自动拉取）: %v\n%s", image, err, out)
	}
}

// TestRealDockerHeartbeatServeIsReadyByLogs 覆盖 V3：无端口 serve 的就绪判定与死后判定。
//
// 断言：
//  1. StartServe 成功，且**没有发布端口**（HostPort==0 / Endpoint==""）；
//  2. CheckServeHealth == HEALTHY，detail 里明确写的是 log-heartbeat 判据；
//  3. `docker stop` 之后 CheckServeHealth == UNHEALTHY（容器死了必须立刻发现）；
//  4. StopServe 幂等 + 容器无残留。
func TestRealDockerHeartbeatServeIsReadyByLogs(t *testing.T) {
	requireRealDockerContainer(t, realHeartbeatImage)

	workDir := t.TempDir()
	beat := `'use strict';
setInterval(() => { console.log(JSON.stringify({ status: 'running', worker: 1 })); }, 500);
`
	if err := os.WriteFile(filepath.Join(workDir, "beat.js"), []byte(beat), 0o644); err != nil {
		t.Fatalf("写入心跳脚本失败: %v", err)
	}

	rt := DockerContainerRuntime{}
	spec := ServeContainerSpec{
		Env: &Environment{
			Kind:       EnvDocker,
			Image:      realHeartbeatImage,
			WorkDir:    "/rsi/work",
			CPULimit:   1,
			MemLimitMB: 128,
		},
		HostWorkDir: workDir,
		// 容器内相对路径（-w 就是宿主 workDir 的挂载点），命令里不出现宿主绝对路径。
		Command: "node ./beat.js",
		Labels:  ServeLabels("heartbeat-demo", "verify-t3", workDir),
		UseInit: true,
		// Endpoint 不设置 → PublishPort=0 → 走 L3 日志心跳就绪判定。
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	h, err := rt.StartServe(ctx, spec)
	if err != nil {
		t.Fatalf("L3 心跳型 serve 启动失败（就绪门禁未通过？）: %v", err)
	}
	t.Cleanup(func() { _ = rt.StopServe(context.Background(), h, time.Second) })
	t.Logf("心跳型 serve 已就绪: name=%s id=%s data=%+v", h.Name, h.ID, ServeResultData(&ServeHandle{Kind: EnvDocker, Container: h}))

	// 断言 1：没有端口（这正是不走 L2 的原因）。
	if h.HostPort != 0 || h.Endpoint != "" {
		t.Fatalf("心跳型 serve 不应发布端口：HostPort=%d Endpoint=%q", h.HostPort, h.Endpoint)
	}

	// 断言 2：HEALTHY 且判据是日志心跳（不是端口探活）。
	handle := &ServeHandle{Kind: EnvDocker, Container: h, env: spec.Env}
	health, detail := CheckServeHealth(ctx, handle)
	if health != HealthHealthy {
		t.Fatalf("心跳型 serve 健康判定 %s（期望 HEALTHY），detail=%s", health, detail)
	}
	if !strings.Contains(detail, "log-heartbeat") {
		t.Fatalf("健康判据必须是日志心跳（detail 应含 log-heartbeat），实际: %s", detail)
	}
	t.Logf("CheckServeHealth=%s detail=%s", health, detail)

	// 断言 3：容器死后必须变成 UNHEALTHY（这是 D-2「僵尸进程误报 HEALTHY」的容器版回归）。
	stopOut, stopErr := exec.Command("docker", "stop", "-t", "2", h.Name).CombinedOutput()
	if stopErr != nil {
		t.Fatalf("docker stop %s 失败: %v\n%s", h.Name, stopErr, stopOut)
	}
	health2, detail2 := CheckServeHealth(ctx, handle)
	t.Logf("docker stop 后 CheckServeHealth=%s detail=%s", health2, detail2)
	if health2 != HealthUnhealthy {
		t.Fatalf("容器已停止但健康判定仍是 %s（会对外报假 HEALTHY）", health2)
	}

	// 断言 4：StopServe 幂等 + 无残留。
	if err := rt.StopServe(context.Background(), h, time.Second); err != nil {
		t.Fatalf("StopServe 失败: %v", err)
	}
	if err := rt.StopServe(context.Background(), h, time.Second); err != nil {
		t.Fatalf("StopServe 必须幂等，第二次调用失败: %v", err)
	}
	left := strings.TrimSpace(string(mustRun(t, "docker", "ps", "-a", "--filter", "name="+h.Name, "--format", "{{.Names}}")))
	if left != "" {
		t.Fatalf("StopServe 之后容器仍残留: %s", left)
	}
}

// mustRun 执行一条命令并返回输出（失败即 Fatal）。
func mustRun(t *testing.T, bin string, args ...string) []byte {
	t.Helper()
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s 失败: %v\n%s", bin, strings.Join(args, " "), err, out)
	}
	return out
}

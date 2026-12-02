package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件是「进程启动时清历史孤儿 serve 容器」这个钩子的**真机**验证（默认跳过）。
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./cmd/rsi-web/ -run TestRealDocker_ReapOrphanServeContainers -v -timeout 5m
//
// 场景：上次平台进程被 kill -9（或机器重启）→ serve 容器还在跑，但 owner pid 早已不存在。
// 新进程启动时必须把它清掉，否则它会一直占着宿主端口与内存，直到有人手工 docker rm。

// realReapProbeImage 是造遗留容器用的镜像（只跑 sleep）。
const realReapProbeImage = "alpine:latest"

// requireRealDockerForMain 校验真机开关 / daemon / 镜像，否则跳过。
func requireRealDockerForMain(t *testing.T) {
	t.Helper()
	if strings.TrimSpace(os.Getenv("RSI_REAL_DOCKER")) != "1" {
		t.Skip("需 RSI_REAL_DOCKER=1 才跑真机 docker 验证")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("找不到 docker CLI: %v", err)
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("docker daemon 不可用: %v\n%s", err, out)
	}
	if out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", realReapProbeImage).CombinedOutput(); err != nil {
		t.Skipf("本地缺少镜像 %s: %v\n%s", realReapProbeImage, err, out)
	}
}

// startProbeServeContainer 造一个带 serve 标签的长驻容器（模拟平台遗留）。
func startProbeServeContainer(t *testing.T, name, owner string) {
	t.Helper()
	args := []string{
		"run", "-d", "--name", name,
		"--label", adapter.ServeLabelManaged + "=rsi",
		"--label", adapter.ServeLabelRole + "=serve",
		"--label", adapter.ServeLabelTask + "=verify-startup-reap",
		"--label", adapter.ServeLabelOwner + "=" + owner,
		"--label", adapter.ServeLabelCreatedAt + "=" + strconv.FormatInt(time.Now().Unix(), 10),
		realReapProbeImage, "sleep", "600",
	}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("造容器 %s 失败: %v\n%s", name, err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
}

// probeContainerExists 报告指定名字的容器是否还在（含已停止的）。
func probeContainerExists(name string) bool {
	out, _ := exec.Command("docker", "ps", "-a", "--filter", "name=^"+name+"$", "--format", "{{.Names}}").CombinedOutput()
	return strings.TrimSpace(string(out)) == name
}

// listProbeServeContainers 返回当前机器上所有 serve 容器摘要（报告用）。
func listProbeServeContainers(t *testing.T) string {
	t.Helper()
	out, _ := exec.Command("docker", "ps", "-a",
		"--filter", "label="+adapter.ServeLabelManaged+"=rsi",
		"--filter", "label="+adapter.ServeLabelRole+"=serve",
		"--format", "{{.Names}} {{.Status}}").CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return "(空)"
	}
	return trimmed
}

// deadChildPIDForMain 返回一个已退出子进程的 pid（伪造「owner 已死」）。
func deadChildPIDForMain(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatalf("启动辅助进程失败: %v", err)
	}
	pid := cmd.Process.Pid
	if err := cmd.Wait(); err != nil {
		t.Fatalf("等待辅助进程退出失败: %v", err)
	}
	return pid
}

// TestRealDocker_ReapOrphanServeContainers 真机验证启动钩子：
// 调用 reapOrphanServeContainers（= main() 里 go 出去的那个函数）后，
// owner pid 已死的遗留容器被清掉，owner pid 存活的容器保留。
func TestRealDocker_ReapOrphanServeContainers(t *testing.T) {
	requireRealDockerForMain(t)

	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		t.Fatalf("取 hostname 失败: %v", err)
	}
	dead := "rsi-serve-startup-orphan-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	alive := "rsi-serve-startup-alive-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	startProbeServeContainer(t, dead, host+"/"+strconv.Itoa(deadChildPIDForMain(t)))
	startProbeServeContainer(t, alive, host+"/"+strconv.Itoa(os.Getpid()))

	t.Logf("回收前 serve 容器:\n%s", listProbeServeContainers(t))

	// 直接调用 main() 里 go 出去的那个函数（同步执行，便于断言）。
	reapOrphanServeContainers()

	t.Logf("回收后 serve 容器:\n%s", listProbeServeContainers(t))

	if probeContainerExists(dead) {
		t.Fatalf("owner pid 已死的遗留容器 %s 没有被启动钩子回收", dead)
	}
	if !probeContainerExists(alive) {
		t.Fatalf("owner pid 存活的容器 %s 被误删（会打挂线上服务）", alive)
	}
}

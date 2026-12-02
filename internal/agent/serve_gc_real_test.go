package agent

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件是「任务结束回收 serve 容器」的**真机**验证（默认跳过）。
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./internal/agent/ -run TestRealDocker_ReapTaskServe -v -timeout 5m
//
// 为什么必须有：假 docker 只能证明「参数拼对了」，证明不了「判定为孤儿的那一个真的被删、
// 判定为活跃的那一个真的没被误杀」。这两件事都是真缺陷的高发点（误杀活跃容器 = 线上服务被打挂）。

// realDockerImageForReap 是造遗留容器用的镜像（只跑 sleep，不关心语言）。
const realDockerImageForReap = "alpine:latest"

// requireRealDockerReap 校验真机开关 / docker daemon / 镜像可用，否则跳过。
func requireRealDockerReap(t *testing.T) {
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
	if out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", realDockerImageForReap).CombinedOutput(); err != nil {
		t.Skipf("本地缺少镜像 %s: %v\n%s", realDockerImageForReap, err, out)
	}
}

// startReapProbeContainer 造一个带 serve 标签的长驻容器（模拟平台遗留）。
func startReapProbeContainer(t *testing.T, name, taskID, owner string) {
	t.Helper()
	args := []string{
		"run", "-d", "--name", name,
		"--label", adapter.ServeLabelManaged + "=rsi",
		"--label", adapter.ServeLabelRole + "=serve",
		"--label", adapter.ServeLabelTask + "=" + taskID,
		"--label", adapter.ServeLabelOwner + "=" + owner,
		"--label", adapter.ServeLabelCreatedAt + "=" + strconv.FormatInt(time.Now().Unix(), 10),
		realDockerImageForReap, "sleep", "600",
	}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("造容器 %s 失败: %v\n%s", name, err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
}

// serveContainerExists 报告指定名字的容器是否还在（含已停止的）。
func serveContainerExists(name string) bool {
	out, _ := exec.Command("docker", "ps", "-a", "--filter", "name=^"+name+"$", "--format", "{{.Names}}").CombinedOutput()
	return strings.TrimSpace(string(out)) == name
}

// listServeContainers 返回当前机器上所有 serve 容器的摘要行（报告用）。
func listServeContainers(t *testing.T) string {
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

// TestRealDocker_ReapTaskServeRemovesOrphan 真机验证任务结束钩子：
// owner pid 已死的遗留容器被删，owner pid 存活的不被误杀。
func TestRealDocker_ReapTaskServeRemovesOrphan(t *testing.T) {
	requireRealDockerReap(t)

	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		t.Fatalf("取 hostname 失败: %v", err)
	}
	taskID := "verify-reap-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	dead := "rsi-serve-orphan-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	alive := "rsi-serve-alive-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	// owner = 已退出进程的 pid → 判定为孤儿（会被回收）
	startReapProbeContainer(t, dead, taskID, host+"/"+strconv.Itoa(deadChildPID(t)))
	// owner = 本测试进程（存活）→ 判定为活跃（绝不能被回收）
	startReapProbeContainer(t, alive, taskID, host+"/"+strconv.Itoa(os.Getpid()))

	t.Logf("回收前 serve 容器:\n%s", listServeContainers(t))

	r := New(enabledGateway(), nil, nil, benchmark.Workload{}, benchmark.RunSpec{})
	r.SetTaskID(taskID)
	r.reapTaskServe(&adapter.Context{
		ProgramID: "go-demo",
		WorkDir:   t.TempDir(),
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: realDockerImageForReap},
		},
	})

	t.Logf("回收后 serve 容器:\n%s", listServeContainers(t))

	if serveContainerExists(dead) {
		t.Fatalf("owner pid 已死的遗留容器 %s 没有被回收（任务结束钩子失效）", dead)
	}
	if !serveContainerExists(alive) {
		t.Fatalf("owner pid 存活的容器 %s 被误删（会打挂线上服务）", alive)
	}
}

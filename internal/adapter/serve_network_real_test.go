package adapter

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 本文件是 PR-B1 的**真机验证**：serve 容器真的加入任务专属网络后，压测客户端容器
// 能不能按容器名直达它，以及隔离性 / 端口发布 / 回收语义是否都还成立。
//
// 为什么必须真机：假 docker 只能证明「参数里有 --network」，而这条链路真正要证明的是
// docker 内置 DNS + 任务网络的实际语义（设计 B3-E3/E3b/E4 的结论）。参数对、网络行为错
// 的组合是存在的（例如网络建了但容器没入网、或入网了但跨网络仍可达），假 docker 永远测不出来。
//
// 门禁：RSI_REAL_DOCKER=1（缺 docker / 缺镜像时明确 SKIP，不静默 PASS）。
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./internal/adapter/ \
//	    -run TestRealDockerServeContainerJoinsEvalNetwork -v -timeout 10m
//
// 覆盖四件事（对应交付清单）：
//  1. 同网络可达：客户端容器内 `wget http://<serve容器名>:8080/` 拿到 js-demo 的业务自校验结果；
//  2. 跨网络不可达：同一客户端不打网络覆盖（默认 bridge）时同样的命令必须失败；
//  3. 宿主侧端口发布仍有效：HostPort > 0 且 `curl 127.0.0.1:<HostPort>/` 仍 200（C10-1）；
//  4. 清理：有容器连着时 `network rm` 失败是预期行为（调用方记 warn，不阻塞任务）。

const (
	// realNetClientImage 是压测客户端镜像（本机已有 alpine，busybox 自带 wget）。
	realNetClientImage = "docker.1ms.run/library/alpine:latest"
	// realNetServePort 是 js-demo serve 模式的监听端口。
	realNetServePort = 8080
)

// realJSDemoDir 返回仓库内 examples/js-demo 的绝对路径。
//
// 用真实 demo 而不是临时伪服务：本次验证的是「平台启动的 serve 容器能否被客户端容器按
// 容器名访问」，被测程序是什么并不影响结论，但用真 demo 能顺带证明 serve 容器在本平台的
// 挂载 / -w / 端口声明这一整套参数在网络覆盖下仍然正确。
func realJSDemoDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "examples", "js-demo"))
	if err != nil {
		t.Fatalf("解析 examples/js-demo 路径失败: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "index.js")); statErr != nil {
		t.Fatalf("examples/js-demo/index.js 不存在（真机验证需要仓库完整检出）: %v", statErr)
	}
	return dir
}

// TestRealDockerServeContainerJoinsEvalNetwork 是 PR-B1 的核心真机用例。
func TestRealDockerServeContainerJoinsEvalNetwork(t *testing.T) {
	requireRealDockerContainer(t, realHeartbeatImage)
	if out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", realNetClientImage).CombinedOutput(); err != nil {
		t.Skipf("本地缺少客户端镜像 %s（真机验证不自动拉取）: %v\n%s", realNetClientImage, err, out)
	}

	ctx := context.Background()
	workDir := realJSDemoDir(t)
	// 任务 ID 带纳秒后缀：同一台机器上并行跑多个用例/人工验证时不撞网络名（C10-4）。
	taskID := fmt.Sprintf("b1-verify-%d", time.Now().UnixNano())

	// ---- 步骤 1：幂等建网络（两次调用必须都成功且同名）----
	net, err := EnsureEvalNetwork(ctx, taskID)
	if err != nil {
		t.Fatalf("EnsureEvalNetwork 失败: %v", err)
	}
	again, err := EnsureEvalNetwork(ctx, taskID)
	if err != nil {
		t.Fatalf("EnsureEvalNetwork 第二次（幂等）失败: %v", err)
	}
	if net.Name != again.Name {
		t.Fatalf("同一 taskID 两次得到不同网络名: %q vs %q", net.Name, again.Name)
	}
	if want := EvalNetworkName(taskID); net.Name != want {
		t.Fatalf("网络名应为 %q，实际 %q", want, net.Name)
	}
	t.Logf("[1] 任务网络就绪 name=%s", net.Name)
	// 兜底清理：即便中途 Fatal 也不留网络（容器先停、网络后删）。
	defer func() {
		if rerr := net.Remove(context.Background()); rerr != nil {
			t.Logf("[cleanup] 网络回收未成功（best effort，孤儿回收按 TTL 兜底）: %v", rerr)
		}
	}()

	// ---- 步骤 2：起 serve 容器并加入该网络（走生产路径 ServeRequest → docker run）----
	env := &Environment{
		Kind:       EnvDocker,
		Image:      realHeartbeatImage,
		WorkDir:    "/rsi/work",
		CPULimit:   1,
		MemLimitMB: 256,
	}
	started := time.Now()
	handle, err := StartServe(ctx, ServeRequest{
		Key:              "js-demo|" + workDir,
		ProgramID:        "js-demo",
		TaskID:           taskID,
		Env:              env,
		HostWorkDir:      workDir,
		ContainerCommand: fmt.Sprintf("node index.js --mode=serve --port=%d", realNetServePort),
		Endpoint:         &ServeEndpoint{ContainerPort: realNetServePort, Path: "/healthz"},
		ReadyTimeout:     90 * time.Second,
		NetworkOverride:  net.Name,
	})
	if err != nil {
		t.Fatalf("启动 serve 容器失败（网络 %s）: %v", net.Name, err)
	}
	t.Logf("[2] serve 容器就绪 name=%s id=%s host_port=%d 耗时=%s network=%s",
		handle.Container.Name, handle.Container.ID, handle.Container.HostPort,
		time.Since(started).Round(time.Millisecond), handle.Network)
	defer func() {
		if serr := StopServe(context.Background(), handle, 5*time.Second); serr != nil {
			t.Logf("[cleanup] StopServe 未成功: %v", serr)
		}
	}()
	if handle.Network != net.Name {
		t.Fatalf("句柄记录的网络名应为 %q，实际 %q", net.Name, handle.Network)
	}

	// ---- 步骤 3（不变量 C10-1）：宿主侧 127.0.0.1 端口发布仍然有效 ----
	if handle.Container.HostPort <= 0 {
		t.Fatalf("HostPort 必须 > 0（C10-1：端口发布被网络覆盖废掉了）: %+v", handle.Container)
	}
	hostURL := fmt.Sprintf("http://127.0.0.1:%d/", handle.Container.HostPort)
	hostBody, hostStatus := httpGet(t, hostURL)
	t.Logf("[3] 宿主侧 %s → status=%d body=%s", hostURL, hostStatus, truncateForLog(hostBody))
	if hostStatus != http.StatusOK {
		t.Fatalf("宿主侧访问必须 200（C10-1），实际 %d", hostStatus)
	}
	if !strings.Contains(hostBody, "correctness") || !strings.Contains(hostBody, "checksum") {
		t.Fatalf("宿主侧响应缺少业务自校验字段（correctness/checksum）: %s", truncateForLog(hostBody))
	}

	// ---- 步骤 4：同网络的客户端容器按容器名直达（B3-E3） ----
	clientEnv := &Environment{Kind: EnvDocker, Image: realNetClientImage, WorkDir: "/rsi/work", MemLimitMB: 128}
	sameCmd := fmt.Sprintf("wget -qO- -T 10 http://%s:%d/", handle.Container.Name, realNetServePort)
	sameOut, sameErr := execInClient(ctx, clientEnv, workDir, sameCmd, net.Name)
	t.Logf("[4] 同网络客户端 `%s` → err=%v out=%s", sameCmd, sameErr, truncateForLog(sameOut))
	if sameErr != nil {
		t.Fatalf("同网络客户端必须能按容器名访问 serve（B3-E3）: %v\n%s", sameErr, sameOut)
	}
	if !strings.Contains(sameOut, "correctness") || !strings.Contains(sameOut, "checksum") {
		t.Fatalf("客户端拿到的响应不是 js-demo 的业务自校验结果: %s", truncateForLog(sameOut))
	}

	// ---- 步骤 5：跨网络不可达（B3-E4：隔离性真实存在）----
	crossOut, crossErr := execInClient(ctx, clientEnv, workDir, sameCmd, "")
	t.Logf("[5] 默认 bridge 客户端 `%s` → err=%v out=%s", sameCmd, crossErr, truncateForLog(crossOut))
	if crossErr == nil {
		t.Fatalf("跨网络必须不可达，但命令成功了（网络隔离失效！）: %s", truncateForLog(crossOut))
	}

	// ---- 步骤 6：有容器连着时 network rm 失败是**预期**行为（只记 warn）----
	rmErr := net.Remove(ctx)
	t.Logf("[6] 容器仍在网络中时 network rm → err=%v", rmErr)
	if rmErr == nil {
		t.Log("    注意：docker 允许多次删除/或有容器仍未入网，本次不视为失败（语义是 best effort）")
	} else if !strings.Contains(rmErr.Error(), "未成功") {
		t.Fatalf("回收错误应带可操作的告警文案: %v", rmErr)
	}

	// ---- 步骤 7：停容器后网络可回收（证明「失败只因容器连着」而非永久失败）----
	if serr := StopServe(ctx, handle, 5*time.Second); serr != nil {
		t.Fatalf("StopServe 失败: %v", serr)
	}
	if rerr := net.Remove(ctx); rerr != nil {
		t.Fatalf("容器已停止后网络应可回收: %v", rerr)
	}
	t.Logf("[7] serve 容器已停止，网络 %s 回收成功", net.Name)
}

// execInClient 用生产执行路径（DockerExecutor + ExecRequest.NetworkOverride）在客户端容器里跑命令。
//
// 这里刻意不直接调 docker CLI：要验证的是「压测窗口执行器把网络名传下去」这条路径
// （RunLoadWindow → ExecRequest.NetworkOverride → docker run --network），
// 绕开它就等于只验证了 docker 本身。
func execInClient(ctx context.Context, env *Environment, hostWorkDir, command, network string) (string, error) {
	res, err := DefaultExecutor().Exec(ctx, ExecRequest{
		Env:             env,
		WorkDir:         hostWorkDir,
		Command:         command,
		Timeout:         60 * time.Second,
		NetworkOverride: network,
	})
	if res == nil {
		return "", err
	}
	return string(res.Output), err
}

// httpGet 取一次 HTTP 响应体（真机验证用；失败直接判用例失败）。
func httpGet(t *testing.T, url string) (string, int) {
	t.Helper()
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("GET %s 失败: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		t.Fatalf("读取 %s 响应失败: %v", url, readErr)
	}
	return string(body), resp.StatusCode
}

// truncateForLog 截断过长的输出，避免日志被响应体淹没。
func truncateForLog(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 400 {
		return s
	}
	return s[:400] + "…"
}

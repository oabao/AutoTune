package jsadapter

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 T5-2：JS/TS 适配器的 serve 生命周期被收敛到统一启动器
// （adapter.StartServe / StopServe / CheckServeHealth），docker 环境下真的在容器里跑。
//
// 手法与 internal/adapter/container_test.go 一致：RSI_DOCKER_BIN 指向假 docker 脚本，
// 脚本把 `docker run` 的参数逐行落盘，其余子命令给桩数据；js 的 serve 声明了端口，
// 就绪门禁走 L2（宿主端口 HTTP 探活），因此用一个真实 httptest 服务冒充容器里的服务，
// 并让假 docker 的 `port` 子命令返回它的端口。
//
// 本文件钉住的硬约束：
//   - 一律走 StartServe（不自行构造 ServeContainerSpec，否则会丢 --init）；
//   - 命令体（最后一个参数）里绝不出现宿主绝对路径；
//   - 端口发布必须是 `-p 127.0.0.1::8080`（只绑 loopback、宿主端口动态分配）；
//   - 容器模式 ProcessID 必须为 0。

// installFakeServeDocker 安装「能走完 serve 全链路」的假 docker 脚本并返回参数日志路径。
func installFakeServeDocker(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "docker")
	body := `#!/bin/sh
if [ "$1" = "run" ]; then
  printf '%s\n' "$@" > "${RSI_FAKE_DOCKER_LOG}"
fi
sub="$1"
shift
case "$sub" in
  run)
    printf '%s\n' "0123456789abcdef0123456789abcdef"
    ;;
  port)
    printf '%s\n' "${RSI_FAKE_DOCKER_PORT:-127.0.0.1:32768}"
    ;;
  inspect)
    case "$*" in
      *Config.Labels*) printf '%s\n' "other-host/1|0|" ;;
      *) printf '%s\n' "${RSI_FAKE_DOCKER_STATE:-true|0|false}" ;;
    esac
    ;;
  logs)
    if [ -n "$RSI_FAKE_DOCKER_LOGS" ]; then
      printf '%s\n' "$RSI_FAKE_DOCKER_LOGS"
    fi
    ;;
esac
exit 0
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("写入假 docker 脚本失败: %v", err)
	}
	logPath := filepath.Join(dir, "docker-run-args.log")
	t.Setenv("RSI_DOCKER_BIN", script)
	t.Setenv("RSI_FAKE_DOCKER_LOG", logPath)
	return logPath
}

// runArgsOf 返回假 docker 记录的 `docker run` 参数（未记录时返回 nil）。
func runArgsOf(t *testing.T, logPath string) []string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读取假 docker 参数日志失败: %v", err)
	}
	trimmed := strings.TrimRight(string(data), "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

// serveDockerRuntimeEnv 返回带资源上限的 docker 运行环境（便于断言 --cpus / --memory）。
func serveDockerRuntimeEnv() *adapter.Environment {
	return &adapter.Environment{
		Kind:       adapter.EnvDocker,
		Image:      "node:20-alpine",
		CPULimit:   2,
		MemLimitMB: 512,
	}
}

// startFakeContainerHTTP 起一个真实 HTTP 服务冒充「容器里跑起来的服务」，返回其宿主端口。
//
// 为什么不直接让假 docker 返回 32768：L2 探活是真实 HTTP GET，端口上必须真有服务在听。
func startFakeContainerHTTP(t *testing.T) int {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","workers":2}`))
	}))
	t.Cleanup(server.Close)
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("解析 httptest URL 失败: %v", err)
	}
	port, cerr := strconv.Atoi(parsed.Port())
	if cerr != nil {
		t.Fatalf("解析 httptest 端口失败: %v", cerr)
	}
	t.Setenv("RSI_FAKE_DOCKER_PORT", fmt.Sprintf("127.0.0.1:%d", port))
	return port
}

// TestStart_DockerRunsServeContainer 是 T5-2 的核心用例：
// docker 环境下 Start 必须真的 `docker run` 出一个 serve 容器（带端口发布），
// 并在宿主端口上通过 HTTP 探活后才返回成功。
func TestStart_DockerRunsServeContainer(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"svc","version":"1.0.0","main":"index.js"}`,
		"index.js":     "setInterval(() => {}, 1000);",
	})
	hostWorkDir := mustAbs(t, dir)
	logPath := installFakeServeDocker(t)
	hostPort := startFakeContainerHTTP(t)

	a := New()
	ctx := withRuntimeEnv(&adapter.Context{WorkDir: dir, ProgramID: "js-svc", TaskID: "js-task-1"}, serveDockerRuntimeEnv())
	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("docker 下 Start 应成功，实际 %+v", res)
	}
	if res.ProcessID != 0 {
		t.Errorf("容器模式 ProcessID 必须为 0，实际 %d", res.ProcessID)
	}
	if got := res.Data["serve_mode"]; got != "docker" {
		t.Errorf("Data[serve_mode] = %v，期望 docker", got)
	}
	if got := res.Data["container_port"]; got != serveContainerPort {
		t.Errorf("Data[container_port] = %v，期望 %d", got, serveContainerPort)
	}
	if got := res.Data["host_port"]; got != hostPort {
		t.Errorf("Data[host_port] = %v，期望 %d", got, hostPort)
	}

	args := runArgsOf(t, logPath)
	if len(args) < 10 {
		t.Fatalf("未记录到 docker run 参数，实际 %v", args)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"run -d",
		"--init",
		"--name rsi-serve-",
		"-w /rsi/work",
		"-v " + hostWorkDir + ":/rsi/work:ro",
		"--cpus",
		"--memory",
		// ★ 只绑宿主 loopback + 动态宿主端口：绝不能是 0.0.0.0 或裸 -p。
		"--label rsi.task=js-task-1",
		"-p 127.0.0.1::8080",
		"node:20-alpine",
		"sh -c",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("docker run 参数缺少 %q；实际：\n%s", want, joined)
		}
	}
	// ★ 规则 3：命令体（最后一个参数）里绝不出现宿主绝对路径。
	command := args[len(args)-1]
	if strings.Contains(command, hostWorkDir) {
		t.Errorf("容器命令体不允许出现宿主路径 %q：%s", hostWorkDir, command)
	}
	for _, want := range []string{"node", "./index.js"} {
		if !strings.Contains(command, want) {
			t.Errorf("容器命令体缺少 %q：%s", want, command)
		}
	}

	hc, err := a.HealthCheck(ctx)
	if err != nil {
		t.Fatalf("HealthCheck 返回错误: %v", err)
	}
	if hc.Health != adapter.HealthHealthy {
		t.Fatalf("容器运行中 HealthCheck 应为 HEALTHY，实际 %+v", hc)
	}
	if got, _ := hc.Data["health_detail"].(string); !strings.Contains(got, "http 200") {
		t.Errorf("js 有端口，探活依据应为 HTTP 200，实际 %v", hc.Data["health_detail"])
	}

	if stop, serr := a.Stop(ctx); serr != nil || stop.Status != adapter.StatusSuccess {
		t.Fatalf("Stop 失败: %+v err=%v", stop, serr)
	}
	if again, serr := a.Stop(ctx); serr != nil || again.Status != adapter.StatusSuccess {
		t.Fatalf("二次 Stop 应幂等成功: %+v err=%v", again, serr)
	}
	if hc, _ := a.HealthCheck(ctx); hc.Health != adapter.HealthUnknown {
		t.Errorf("Stop 后 HealthCheck 应为 UNKNOWN，实际 %s", hc.Health)
	}
}

// TestStart_DockerSecondStartRejected 钉住「同 key 二次 Start 必须被拒」。
func TestStart_DockerSecondStartRejected(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"svc","version":"1.0.0","main":"index.js"}`,
		"index.js":     "setInterval(() => {}, 1000);",
	})
	installFakeServeDocker(t)
	startFakeContainerHTTP(t)

	a := New()
	ctx := withRuntimeEnv(&adapter.Context{WorkDir: dir, ProgramID: "js-svc"}, serveDockerRuntimeEnv())
	if res, err := a.Start(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("首次 Start 应成功: %+v err=%v", res, err)
	}
	defer func() { _, _ = a.Stop(ctx) }()

	second, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("二次 Start 不应返回 Go error: %v", err)
	}
	if second.Status != adapter.StatusFailed || !strings.Contains(second.Error, "已在运行") {
		t.Fatalf("同 key 二次 Start 应被拒绝，实际 %+v", second)
	}
}

// TestServeEndpoint_JS 钉住 js 的 serve 入口声明（端口 8080 / 探活 /healthz）。
func TestServeEndpoint_JS(t *testing.T) {
	ep := adapter.ServeEndpointOf(New(), &adapter.Context{})
	if ep == nil {
		t.Fatalf("js 必须实现 ServeExposer")
	}
	if ep.ContainerPort != serveContainerPort || ep.Path != serveHealthPath {
		t.Fatalf("js serve 入口应为 {%d %s}，实际 %+v", serveContainerPort, serveHealthPath, ep)
	}
}

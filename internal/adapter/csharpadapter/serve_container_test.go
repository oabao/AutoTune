package csharpadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 T5-2：C#/.NET 适配器的 serve 生命周期被收敛到统一启动器
// （adapter.StartServe / StopServe / CheckServeHealth），docker 环境下真的在容器里跑。
//
// 手法与 rustadapter/serve_container_test.go 一致：RSI_DOCKER_BIN 指向假 docker 脚本，
// 脚本把 `docker run` 的参数逐行落盘，其余子命令给桩数据。因此
// dockerServeArgs / StartServe / 就绪门禁（L3 日志心跳）/ StopServe 全部走真实代码。
//
// 本文件钉住的硬约束：
//   - 一律走 StartServe（不自行构造 ServeContainerSpec，否则会丢 --init）；
//   - 命令体（最后一个参数）里绝不出现宿主绝对路径；
//   - 端口发布 / 资源上限 / 只读挂载 / 容器名等参数拼装正确；
//   - csharp-demo 无端口 → Endpoint 为 nil，靠 L3 日志心跳判就绪。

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

// serveDockerEnvOf 返回带资源上限的 docker 运行环境（便于断言 --cpus / --memory）。
func serveDockerEnvOf() *adapter.Environment {
	return &adapter.Environment{
		Kind:       adapter.EnvDocker,
		Image:      "mcr.microsoft.com/dotnet/runtime:8.0",
		CPULimit:   4,
		MemLimitMB: 1024,
	}
}

// absHostDir 返回目录的绝对路径（不解析符号链接：与执行层挂载源逐字节一致）。
func absHostDir(t *testing.T, dir string) string {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("绝对路径失败: %v", err)
	}
	return abs
}

// TestStart_DockerRunsServeContainer 是 T5-2 的核心用例：
// docker 环境下 Start 必须真的 `docker run` 出一个 serve 容器，而不是在宿主起进程。
func TestStart_DockerRunsServeContainer(t *testing.T) {
	dir, appHost, _ := newPublishedProject(t)
	hostWorkDir := absHostDir(t, dir)
	logPath := installFakeServeDocker(t)
	// csharp-demo 无端口：就绪门禁走 L3（日志心跳）。
	t.Setenv("RSI_FAKE_DOCKER_LOGS", `{"status":"running","workers":2}`)

	a := New()
	ctx := &adapter.Context{
		WorkDir:       dir,
		ProgramID:     "cs-svc",
		TaskID:        "cs-task-1",
		Configuration: map[string]interface{}{cfgKeyCommand: appHost},
		Environments:  &adapter.ProgramEnvironments{Runtime: serveDockerEnvOf()},
	}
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

	args := runArgsOf(t, logPath)
	if len(args) < 10 {
		t.Fatalf("未记录到 docker run 参数，实际 %v", args)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"run -d",
		"--init",
		"--name rsi-serve-",
		"--label rsi.task=cs-task-1",
		"-w /rsi/work",
		"-v " + hostWorkDir + ":/rsi/work:ro",
		"--cpus",
		"--memory",
		"mcr.microsoft.com/dotnet/runtime:8.0",
		"sh -c",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("docker run 参数缺少 %q；实际：\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "-p ") {
		t.Errorf("csharp-demo 无监听端口，不应发布任何端口：\n%s", joined)
	}
	command := args[len(args)-1]
	if strings.Contains(command, hostWorkDir) {
		t.Errorf("容器命令体不允许出现宿主路径 %q：%s", hostWorkDir, command)
	}
	if !strings.Contains(command, "./bin/rsi-publish/") || !strings.Contains(command, "--mode=serve") {
		t.Errorf("容器命令体应使用容器内相对产物路径 + serve 模式参数：%s", command)
	}

	hc, err := a.HealthCheck(ctx)
	if err != nil {
		t.Fatalf("HealthCheck 返回错误: %v", err)
	}
	if hc.Health != adapter.HealthHealthy {
		t.Fatalf("容器运行中 HealthCheck 应为 HEALTHY，实际 %+v", hc)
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
	dir, appHost, _ := newPublishedProject(t)
	installFakeServeDocker(t)
	t.Setenv("RSI_FAKE_DOCKER_LOGS", `{"status":"running"}`)

	a := New()
	ctx := &adapter.Context{
		WorkDir:       dir,
		ProgramID:     "cs-svc",
		TaskID:        "cs-task-1",
		Configuration: map[string]interface{}{cfgKeyCommand: appHost},
		Environments:  &adapter.ProgramEnvironments{Runtime: serveDockerEnvOf()},
	}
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

// TestServeEndpoint_AbsentForCSharp 钉住「csharp 不实现 ServeExposer」这一契约。
func TestServeEndpoint_AbsentForCSharp(t *testing.T) {
	if _, ok := interface{}(New()).(adapter.ServeExposer); ok {
		t.Fatalf("csharp-demo 是心跳型程序，不应实现 ServeExposer")
	}
	if ep := adapter.ServeEndpointOf(New(), &adapter.Context{}); ep != nil {
		t.Fatalf("ServeEndpointOf 应返回 nil，实际 %+v", ep)
	}
}

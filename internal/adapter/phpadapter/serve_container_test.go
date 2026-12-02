package phpadapter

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

// 本文件覆盖 T5-2：PHP 适配器的 serve 生命周期被收敛到统一启动器
// （adapter.StartServe / StopServe / CheckServeHealth），docker 环境下真的在容器里跑。
//
// 手法与 internal/adapter/container_test.go 一致：RSI_DOCKER_BIN 指向假 docker 脚本，
// 脚本把 `docker run` 的参数逐行落盘，其余子命令给桩数据；php 的 serve 声明了端口，
// 就绪门禁走 L2（宿主端口 HTTP 探活），因此用真实 httptest 服务冒充容器里的服务。
//
// 本文件钉住的硬约束：
//   - 一律走 StartServe（不自行构造 ServeContainerSpec，否则会丢 --init）；
//   - 命令体（最后一个参数）里绝不出现宿主绝对路径；
//   - `php -S` 的参数必须是 0.0.0.0:<listen_port>（绑 127.0.0.1 时宿主经 -p 访问会空响应）；
//   - php-fpm 的 pool 配置必须以只读卷挂进容器，`-y` 只出现容器内路径。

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
		Image:      "php:8.3-cli",
		CPULimit:   2,
		MemLimitMB: 512,
	}
}

// startFakeContainerHTTP 起一个真实 HTTP 服务冒充「容器里跑起来的服务」，返回其宿主端口。
func startFakeContainerHTTP(t *testing.T) int {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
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

// absHostDir 返回目录的绝对路径（不解析符号链接：与执行层挂载源逐字节一致）。
func absHostDir(t *testing.T, dir string) string {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("绝对路径失败: %v", err)
	}
	return abs
}

// TestStart_DockerBuiltinServer 覆盖 serve_mode=builtin + docker：
// 容器内 `php -S 0.0.0.0:<port>`，宿主只发布到 127.0.0.1 的动态端口。
func TestStart_DockerBuiltinServer(t *testing.T) {
	dir := newTempProject(t, phpDemoFiles())
	hostWorkDir := absHostDir(t, dir)
	logPath := installFakeServeDocker(t)
	hostPort := startFakeContainerHTTP(t)

	const listenPortNum = 18973
	a := New()
	ctx := withRuntimeEnv(&adapter.Context{
		WorkDir:   dir,
		ProgramID: "php-svc",
		TaskID:    "php-task-1",
		Configuration: map[string]interface{}{
			paramServeMode:  serveModeBuiltin,
			paramListenPort: listenPortNum,
		},
	}, serveDockerRuntimeEnv())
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
		t.Errorf("Data[serve_mode] = %v，期望 docker（执行形态）", got)
	}
	if got := res.Data["php_serve_mode"]; got != serveModeBuiltin {
		t.Errorf("Data[php_serve_mode] = %v，期望 %s", got, serveModeBuiltin)
	}
	// serve_sapi 是 php_serve_mode 的过渡别名（既有外部脚本读旧 serve_mode 的兼容路径）。
	if got := res.Data["serve_sapi"]; got != res.Data["php_serve_mode"] {
		t.Errorf("Data[serve_sapi] = %v，应与 php_serve_mode 同为 %s", got, serveModeBuiltin)
	}
	if got := res.Data["host_port"]; got != hostPort {
		t.Errorf("Data[host_port] = %v，期望 %d", got, hostPort)
	}
	if got := res.Data["listen"]; got != fmt.Sprintf("0.0.0.0:%d", listenPortNum) {
		t.Errorf("Data[listen] = %v，期望容器内 0.0.0.0:%d", got, listenPortNum)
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
		"--label rsi.task=php-task-1",
		fmt.Sprintf("-p 127.0.0.1::%d", listenPortNum),
		"php:8.3-cli",
		"sh -c",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("docker run 参数缺少 %q；实际：\n%s", want, joined)
		}
	}
	command := args[len(args)-1]
	if strings.Contains(command, hostWorkDir) {
		t.Errorf("容器命令体不允许出现宿主路径 %q：%s", hostWorkDir, command)
	}
	if !strings.Contains(command, fmt.Sprintf("-S 0.0.0.0:%d", listenPortNum)) {
		t.Errorf("容器内 -S 必须绑 0.0.0.0:%d（绑 127.0.0.1 会得到空响应）：%s", listenPortNum, command)
	}
	if !strings.Contains(command, "-t ./") {
		t.Errorf("容器内文档根应为相对 work_dir 的 ./ ：%s", command)
	}

	if stop, serr := a.Stop(ctx); serr != nil || stop.Status != adapter.StatusSuccess {
		t.Fatalf("Stop 失败: %+v err=%v", stop, serr)
	}
}

// TestStart_DockerFPMMountsPoolConfig 覆盖 serve_mode=fpm + docker：
// pool 配置必须写进 work_dir、以只读卷挂到 /rsi/fpm/pool.conf，`-y` 只出现容器内路径。
func TestStart_DockerFPMMountsPoolConfig(t *testing.T) {
	dir := newTempProject(t, phpDemoFiles())
	hostWorkDir := absHostDir(t, dir)
	logPath := installFakeServeDocker(t)
	startFakeContainerHTTP(t)

	a := New()
	ctx := withRuntimeEnv(&adapter.Context{
		WorkDir:   dir,
		ProgramID: "php-fpm-svc",
		Configuration: map[string]interface{}{
			paramServeMode:  serveModeFPM,
			paramListenPort: 19001,
		},
	}, serveDockerRuntimeEnv())
	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("docker + fpm 下 Start 应成功，实际 %+v", res)
	}

	args := runArgsOf(t, logPath)
	if len(args) < 10 {
		t.Fatalf("未记录到 docker run 参数，实际 %v", args)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-v "+hostWorkDir+"/.rsi/php-fpm-") ||
		!strings.Contains(joined, ":"+serveFPMConfigPath+":ro") {
		t.Errorf("pool 配置必须以只读卷挂到容器内 %s；实际：\n%s", serveFPMConfigPath, joined)
	}
	command := args[len(args)-1]
	if strings.Contains(command, hostWorkDir) {
		t.Errorf("容器命令体不允许出现宿主路径 %q：%s", hostWorkDir, command)
	}
	if !strings.Contains(command, "-y "+serveFPMConfigPath) {
		t.Errorf("php-fpm 的 -y 必须是容器内路径 %s：%s", serveFPMConfigPath, command)
	}
	if strings.Contains(command, "/tmp/") {
		t.Errorf("容器命令体不允许引用宿主临时文件：%s", command)
	}

	if stop, serr := a.Stop(ctx); serr != nil || stop.Status != adapter.StatusSuccess {
		t.Fatalf("Stop 失败: %+v err=%v", stop, serr)
	}
	// Stop 之后 pool 配置必须被清理（否则每轮 serve 都在工程里留垃圾）。
	entries, rerr := os.ReadDir(filepath.Join(dir, serveFPMConfigDirName))
	if rerr == nil && len(entries) > 0 {
		t.Errorf("Stop 后 .rsi 目录里的 pool 配置应被清理，实际残留 %d 项", len(entries))
	}
}

// TestWriteServeFPMConfig_ReadOnlyWorkDir 覆盖「work_dir 不可写」的退化路径：
// 必须返回明确可操作错误（提示改用 serve_mode=builtin），而不是让容器里的 fpm 神秘失败。
func TestWriteServeFPMConfig_ReadOnlyWorkDir(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "ro-project")
	if err := os.MkdirAll(dir, 0o555); err != nil {
		t.Fatalf("创建只读目录失败: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if os.Geteuid() == 0 {
		t.Skip("以 root 运行时目录权限不生效，跳过只读用例")
	}
	_, err := writeServeFPMConfig(dir, "[www]\nlisten = 0.0.0.0:8080\n")
	if err == nil {
		t.Fatalf("只读 work_dir 下应返回错误")
	}
	for _, want := range []string{"serve_mode=builtin", "fpm"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误信息应包含 %q，实际 %q", want, err.Error())
		}
	}
}

// TestServeEndpoint_PHP 钉住 php 的 serve 入口声明（端口 = listen_port，路径 "/"）。
func TestServeEndpoint_PHP(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{paramListenPort: 18080}}
	ep := adapter.ServeEndpointOf(New(), ctx)
	if ep == nil {
		t.Fatalf("php 必须实现 ServeExposer")
	}
	if ep.ContainerPort != 18080 || ep.Path != "/" {
		t.Fatalf("php serve 入口应为 {18080 /}，实际 %+v", ep)
	}
	// 未配置时回退默认端口。
	if def := adapter.ServeEndpointOf(New(), &adapter.Context{}); def == nil || def.ContainerPort != defaultListenPort {
		t.Fatalf("未配置 listen_port 时应回退 %d，实际 %+v", defaultListenPort, def)
	}
}

// TestNewRunSpec_LocalUnchanged 覆盖 local 分支零回归（不需要宿主装 php，只校验命令怎么拼）：
//   - 内置服务器仍绑 127.0.0.1:<port>；
//   - php-fpm 的 -y 仍是宿主临时文件，且不产生任何容器挂载。
func TestNewRunSpec_LocalUnchanged(t *testing.T) {
	t.Run("builtin 仍绑 127.0.0.1", func(t *testing.T) {
		dir := newTempProject(t, phpDemoFiles())
		ctx := &adapter.Context{
			WorkDir: dir,
			Configuration: map[string]interface{}{
				paramServeMode:  serveModeBuiltin,
				paramListenPort: 18081,
			},
		}
		spec, err := New().newRunSpec(ctx, runModeServe)
		if err != nil {
			t.Fatalf("newRunSpec 失败: %v", err)
		}
		if !strings.Contains(spec.command(), "-S 127.0.0.1:18081") {
			t.Errorf("local 内置服务器应绑 127.0.0.1:18081，实际 %s", spec.command())
		}
		if len(spec.ExtraMounts) != 0 {
			t.Errorf("local 分支不应产生容器挂载，实际 %+v", spec.ExtraMounts)
		}
	})

	t.Run("fpm 仍用宿主临时 pool 配置", func(t *testing.T) {
		dir := newTempProject(t, phpDemoFiles())
		ctx := &adapter.Context{
			WorkDir: dir,
			Configuration: map[string]interface{}{
				paramServeMode:  serveModeFPM,
				paramListenPort: 18082,
			},
		}
		spec, err := New().newRunSpec(ctx, runModeServe)
		if err != nil {
			t.Fatalf("newRunSpec 失败: %v", err)
		}
		defer cleanupTempFiles(spec.TempFiles)
		idx := -1
		for i, a := range spec.Args {
			if a == "-y" {
				idx = i
				break
			}
		}
		if idx < 0 || idx+1 >= len(spec.Args) {
			t.Fatalf("-y 参数缺失，实际 %v", spec.Args)
		}
		poolPath := spec.Args[idx+1]
		if !strings.HasPrefix(poolPath, os.TempDir()) {
			t.Errorf("local fpm 的 -y 应是宿主临时文件（%s 之下），实际 %q", os.TempDir(), poolPath)
		}
		if len(spec.ExtraMounts) != 0 {
			t.Errorf("local 分支不应产生容器挂载，实际 %+v", spec.ExtraMounts)
		}
	})
}

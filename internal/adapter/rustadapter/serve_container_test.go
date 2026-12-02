package rustadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 T5-2：Rust 适配器的 serve 生命周期被收敛到统一启动器
// （adapter.StartServe / StopServe / CheckServeHealth），docker 环境下真的在容器里跑。
//
// 手法与 internal/adapter/container_test.go 一致：RSI_DOCKER_BIN 指向假 docker 脚本，
// 脚本把 `docker run` 的参数逐行落盘，其余子命令给桩数据。因此
// dockerServeArgs / StartServe / 就绪门禁（L3 日志心跳）/ StopServe 全部走真实代码，
// 只有 docker CLI 本身被替换，无需真实容器与镜像。
//
// 本文件钉住的硬约束：
//   - 一律走 StartServe（不自行构造 ServeContainerSpec，否则会丢 --init）；
//   - 命令体（最后一个参数）里绝不出现宿主绝对路径；
//   - 端口发布 / 资源上限 / 只读挂载 / 容器名等参数拼装正确；
//   - rust-demo 无端口 → Endpoint 为 nil，靠 L3 日志心跳判就绪。

// installFakeServeDocker 安装「能走完 serve 全链路」的假 docker 脚本并返回参数日志路径。
//
// 脚本行为：`run` 时把全部参数（含 "run" 自身）逐行覆盖写入 $RSI_FAKE_DOCKER_LOG；
// 其它子命令按 RSI_FAKE_DOCKER_* 输出桩数据（port / inspect / logs）。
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
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	return lines
}

// serveDockerEnvOf 返回带资源上限的 docker 运行环境（便于断言 --cpus / --memory）。
func serveDockerEnvOf() *adapter.Environment {
	return &adapter.Environment{
		Kind:       adapter.EnvDocker,
		Image:      "rust:alpine",
		CPULimit:   2,
		MemLimitMB: 512,
	}
}

// TestStart_DockerRunsServeContainer 是 T5-2 的核心用例：
// docker 环境下 Start 必须真的 `docker run` 出一个 serve 容器，而不是在宿主起进程。
func TestStart_DockerRunsServeContainer(t *testing.T) {
	dir, _ := newBuiltRustProject(t)
	hostWorkDir := absHostDir(t, dir)
	logPath := installFakeServeDocker(t)
	// rust-demo 无端口：就绪门禁走 L3（日志心跳），需要一条 status=running 的日志。
	t.Setenv("RSI_FAKE_DOCKER_LOGS", `{"status":"running","workers":2}`)

	a := New()
	ctx := &adapter.Context{
		WorkDir:       dir,
		ProgramID:     "rust-svc",
		TaskID:        "rust-task-1",
		Configuration: map[string]interface{}{ParamRayonThreads: 4},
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
	if got := res.Data["container_name"]; !strings.HasPrefix(asString(got), "rsi-serve-") {
		t.Errorf("Data[container_name] = %v，期望 rsi-serve-* 前缀", got)
	}

	args := runArgsOf(t, logPath)
	if len(args) < 10 {
		t.Fatalf("未记录到 docker run 参数，实际 %v", args)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"run -d",
		"--init",                              // ★ 缺 --init 时 docker stop 会退化成 5s 后 SIGKILL
		"--name rsi-serve-",                   // 容器名可被 GC 识别
		"-w /rsi/work",                        // 容器内工作目录 = 宿主 work_dir 的挂载点
		"-v " + hostWorkDir + ":/rsi/work:ro", // serve 默认只读挂载 work_dir
		"--cpus",                              // 资源上限随环境生效
		"--memory",
		"rust:alpine",
		"sh -c", // 容器内命令体
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("docker run 参数缺少 %q；实际：\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "-p ") {
		t.Errorf("rust-demo 无监听端口，不应发布任何端口：\n%s", joined)
	}
	// ★ 规则 3：命令体（最后一个参数）里绝不出现宿主绝对路径。
	command := args[len(args)-1]
	if strings.Contains(command, hostWorkDir) {
		t.Errorf("容器命令体不允许出现宿主路径 %q：%s", hostWorkDir, command)
	}
	for _, want := range []string{"./target/release/rust-demo", "--mode=serve", "RAYON_NUM_THREADS='4'"} {
		if !strings.Contains(command, want) {
			t.Errorf("容器命令体缺少 %q：%s", want, command)
		}
	}

	// HealthCheck 走 docker inspect（容器运行中 + L3 心跳）。
	hc, err := a.HealthCheck(ctx)
	if err != nil {
		t.Fatalf("HealthCheck 返回错误: %v", err)
	}
	if hc.Health != adapter.HealthHealthy {
		t.Fatalf("容器运行中 HealthCheck 应为 HEALTHY，实际 %+v", hc)
	}
	if got := hc.Data["health_detail"]; !strings.Contains(asString(got), "log-heartbeat") {
		t.Errorf("rust 无端口，探活依据应为日志心跳，实际 %v", got)
	}

	// Stop 必须走 docker stop + rm -f，且幂等。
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
	dir, _ := newBuiltRustProject(t)
	installFakeServeDocker(t)
	t.Setenv("RSI_FAKE_DOCKER_LOGS", `{"status":"running"}`)

	a := New()
	ctx := &adapter.Context{
		WorkDir:      dir,
		ProgramID:    "rust-svc",
		Environments: &adapter.ProgramEnvironments{Runtime: serveDockerEnvOf()},
	}
	if res, err := a.Start(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("首次 Start 应成功: %+v err=%v", res, err)
	}
	defer func() { _, _ = a.Stop(ctx) }()

	second, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("二次 Start 不应返回 Go error: %v", err)
	}
	if second.Status != adapter.StatusFailed {
		t.Fatalf("同 key 二次 Start 应返回 FAILED，实际 %+v", second)
	}
	if !strings.Contains(second.Error, "已在运行") {
		t.Errorf("错误信息应提示已在运行，实际 %q", second.Error)
	}
}

// TestServeEndpoint_AbsentForRust 钉住「rust 不实现 ServeExposer」这一契约。
func TestServeEndpoint_AbsentForRust(t *testing.T) {
	if _, ok := interface{}(New()).(adapter.ServeExposer); ok {
		t.Fatalf("rust-demo 是心跳型程序，不应实现 ServeExposer（否则会去探测不存在的端口）")
	}
	if ep := adapter.ServeEndpointOf(New(), &adapter.Context{}); ep != nil {
		t.Fatalf("ServeEndpointOf 应返回 nil，实际 %+v", ep)
	}
}

// absHostDir 返回目录的绝对路径（**不**解析符号链接：执行层的挂载源就是 filepath.Abs
// 的结果，断言必须与它逐字节一致，否则 macOS 上 /var → /private/var 会造成假失败）。
func absHostDir(t *testing.T, dir string) string {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("绝对路径失败: %v", err)
	}
	return abs
}

// asString 把 Data 里的值安全转成字符串（断言用，避免 panic）。
func asString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// TestTaskID_PrefersContextField 钉住 taskIDOf 的取值优先级：
// ctx.TaskID（正式契约字段）优先；为空时回退 Configuration 的 "task_id" 约定键，
// 保证 T5-2 之前把 task 塞进配置里的既有调用方不破。
func TestTaskID_PrefersContextField(t *testing.T) {
	cfg := map[string]interface{}{serveTaskIDKey: "from-config"}
	if got := taskIDOf(&adapter.Context{TaskID: "from-field", Configuration: cfg}); got != "from-field" {
		t.Errorf("应优先取 ctx.TaskID，实际 %q", got)
	}
	if got := taskIDOf(&adapter.Context{Configuration: cfg}); got != "from-config" {
		t.Errorf("ctx.TaskID 为空时应回退配置键，实际 %q", got)
	}
	if got := taskIDOf(&adapter.Context{}); got != "" {
		t.Errorf("都没设置时应返回空串，实际 %q", got)
	}
	if got := taskIDOf(nil); got != "" {
		t.Errorf("nil ctx 应返回空串，实际 %q", got)
	}
}

package adapter

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// ---------- Docker 命令构造 ----------

// TestDockerRunArgsFull 校验完整 docker run 参数序列（挂载 / 工作目录 / 资源限制 / 环境变量 / 网络）。
func TestDockerRunArgsFull(t *testing.T) {
	env := &Environment{
		Kind:       EnvDocker,
		Image:      "golang:1.22",
		WorkDir:    "/src",
		Env:        map[string]string{"B": "2", "A": "1"},
		CPULimit:   2,
		MemLimitMB: 512,
		Network:    "host",
	}
	got := dockerRunArgs(env, "/host/proj", "go build ./...", nil, "rsi-exec-abc")
	want := []string{
		"run", "--rm",
		"--name", "rsi-exec-abc",
		"-v", "/host/proj:/src",
		"-w", "/src",
		"--cpus", "2",
		"--memory", "512m",
		"--network", "host",
		"-e", "A=1",
		"-e", "B=2",
		"golang:1.22",
		"sh", "-c", "go build ./...",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("docker run 参数不符\n got: %v\nwant: %v", got, want)
	}
}

// TestDockerRunArgsDefaults 校验缺省值：容器工作目录 /rsi/work、网络 bridge、无 limits 时不产生对应参数。
func TestDockerRunArgsDefaults(t *testing.T) {
	env := &Environment{Kind: EnvDocker, Image: "alpine:latest"}
	got := dockerRunArgs(env, "", "echo hello", nil, "")
	want := []string{"run", "--rm", "-w", defaultContainerWorkDir, "--network", "bridge", "alpine:latest", "sh", "-c", "echo hello"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("缺省 docker run 参数不符\n got: %v\nwant: %v", got, want)
	}
}

// TestDockerRunArgsRelativeAndExplicitMounts 校验显式挂载的保留、去重与相对路径处理。
func TestDockerRunArgsRelativeAndExplicitMounts(t *testing.T) {
	hostDir := t.TempDir()
	env := &Environment{
		Kind:    EnvDocker,
		Image:   "alpine:latest",
		WorkDir: "src", // 相对路径 → 容器内 /src
		Mounts: []EnvMount{
			{HostPath: hostDir, ContainerPath: "/data", ReadOnly: true},
			{HostPath: "", ContainerPath: "/ignored"},                   // 空宿主路径 → 丢弃
			{HostPath: hostDir, ContainerPath: "/src", ReadOnly: false}, // 覆盖默认工作目录挂载
		},
	}
	args := dockerRunArgs(env, "/should/not/be/used", "ls", []string{"EXTRA=1"}, "n1")
	joined := strings.Join(args, " ")
	for _, wantPart := range []string{
		"-v " + hostDir + ":/data:ro",
		"-v " + hostDir + ":/src",
		"-w /src",
		"-e EXTRA=1",
		"--name n1",
	} {
		if !strings.Contains(joined, wantPart) {
			t.Fatalf("参数缺少 %q\n实际: %v", wantPart, args)
		}
	}
	if strings.Contains(joined, "/should/not/be/used") {
		t.Fatalf("容器工作目录已被显式挂载覆盖时不应再挂载宿主 WorkDir\n实际: %v", args)
	}
	if strings.Contains(joined, "/ignored") {
		t.Fatalf("空宿主路径的挂载项应被丢弃\n实际: %v", args)
	}
	if count := strings.Count(joined, "-v "); count != 2 {
		t.Fatalf("期望 2 个挂载，实际 %d 个: %v", count, args)
	}
}

// TestContainerWorkDir 校验容器工作目录归一化。
func TestContainerWorkDir(t *testing.T) {
	cases := []struct {
		env  *Environment
		want string
	}{
		{nil, "/rsi/work"},
		{&Environment{}, "/rsi/work"},
		{&Environment{WorkDir: "  "}, "/rsi/work"},
		{&Environment{WorkDir: "/opt/app"}, "/opt/app"},
		{&Environment{WorkDir: "/opt/../data/"}, "/data"},
		{&Environment{WorkDir: "src"}, "/src"},
	}
	for _, tc := range cases {
		if got := containerWorkDir(tc.env); got != tc.want {
			t.Fatalf("containerWorkDir(%+v) = %q, want %q", tc.env, got, tc.want)
		}
	}
}

// TestTrimFloat 校验 CPU 参数格式化。
func TestTrimFloat(t *testing.T) {
	cases := map[float64]string{2: "2", 1.5: "1.5", 0.5: "0.5", 1.25: "1.25", 8: "8"}
	for in, want := range cases {
		if got := trimFloat(in); got != want {
			t.Fatalf("trimFloat(%v) = %q, want %q", in, got, want)
		}
	}
}

// ---------- 执行器分派与参数校验 ----------

// TestExecutorFor 校验按环境类型分派。
func TestExecutorFor(t *testing.T) {
	for _, kind := range []EnvKind{"", EnvLocal} {
		ex, err := ExecutorFor(kind)
		if err != nil {
			t.Fatalf("ExecutorFor(%q) 意外失败: %v", kind, err)
		}
		if ex.Kind() != EnvLocal {
			t.Fatalf("ExecutorFor(%q).Kind() = %q, want local", kind, ex.Kind())
		}
	}
	ex, err := ExecutorFor(EnvDocker)
	if err != nil || ex.Kind() != EnvDocker {
		t.Fatalf("ExecutorFor(docker) = (%v, %v)", ex, err)
	}
	if _, err := ExecutorFor(EnvRemote); !errors.Is(err, ErrRemoteUnsupported) {
		t.Fatalf("ExecutorFor(remote) 应返回 ErrRemoteUnsupported，实际 %v", err)
	}
	if _, err := ExecutorFor(EnvKind("k8s")); !errors.Is(err, ErrUnknownEnvKind) {
		t.Fatalf("ExecutorFor(k8s) 应返回 ErrUnknownEnvKind，实际 %v", err)
	}
}

// TestDockerExecutorRejectsInvalidEnv 校验 docker 执行器的入参校验。
func TestDockerExecutorRejectsInvalidEnv(t *testing.T) {
	ctx := context.Background()

	res, err := DockerExecutor{}.Exec(ctx, ExecRequest{Env: &Environment{Kind: EnvDocker}, Command: "echo hi"})
	if err == nil || !strings.Contains(err.Error(), "image") {
		t.Fatalf("缺少 image 时应报错，实际: %v", err)
	}
	if res == nil {
		t.Fatal("出错时 ExecResult 也不应为 nil")
	}

	_, err = DockerExecutor{}.Exec(ctx, ExecRequest{Env: &Environment{Kind: EnvLocal, Image: "alpine"}, Command: "echo hi"})
	if !errors.Is(err, ErrUnknownEnvKind) {
		t.Fatalf("local 环境传给 DockerExecutor 应报 ErrUnknownEnvKind，实际: %v", err)
	}

	// 分派器遇到 remote 环境应返回明确「未支持」错误。
	_, err = DefaultExecutor().Exec(ctx, ExecRequest{Env: &Environment{Kind: EnvRemote, Host: "10.0.0.1"}, Command: "echo hi"})
	if !errors.Is(err, ErrRemoteUnsupported) {
		t.Fatalf("remote 环境应返回 ErrRemoteUnsupported，实际: %v", err)
	}
}

// ---------- LocalExecutor ----------

// TestLocalExecutorSuccess 校验本地执行的成功路径与退出码。
func TestLocalExecutorSuccess(t *testing.T) {
	dir := t.TempDir()
	res, err := LocalExecutor{}.Exec(context.Background(), ExecRequest{
		WorkDir: dir,
		Command: "pwd; echo out; echo err >&2",
		Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("本地执行意外失败: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("期望退出码 0，实际 %d", res.ExitCode)
	}
	if res.TimedOut {
		t.Fatal("不应标记超时")
	}
	if res.Duration <= 0 {
		t.Fatal("应记录耗时")
	}
	// 输出合并 stdout+stderr。
	if !strings.Contains(string(res.Output), "out") || !strings.Contains(string(res.Output), "err") {
		t.Fatalf("应合并 stdout+stderr，实际: %q", res.Output)
	}
}

// TestLocalExecutorExitCode 校验非零退出码保留原始 *exec.ExitError（contract.go 依赖）。
func TestLocalExecutorExitCode(t *testing.T) {
	res, err := LocalExecutor{}.Exec(context.Background(), ExecRequest{Command: "exit 7"})
	if err == nil {
		t.Fatal("非零退出码应返回错误")
	}
	if _, ok := err.(*exec.ExitError); !ok {
		t.Fatalf("应返回 *exec.ExitError，实际 %T: %v", err, err)
	}
	if res.ExitCode != 7 {
		t.Fatalf("期望退出码 7，实际 %d", res.ExitCode)
	}
}

// TestLocalExecutorTimeout 校验本地执行超时被强制终止。
func TestLocalExecutorTimeout(t *testing.T) {
	start := time.Now()
	res, err := LocalExecutor{}.Exec(context.Background(), ExecRequest{
		Command: "sleep 30",
		Timeout: 200 * time.Millisecond,
	})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("期望超时错误，实际: %v", err)
	}
	if !res.TimedOut {
		t.Fatal("应标记 TimedOut")
	}
	if elapsed > 10*time.Second {
		t.Fatalf("超时未生效，耗时 %s", elapsed)
	}
}

// ---------- RunSpecified / RunInEnvironment ----------

// TestRunSpecifiedNilEnvRunsLocally 校验 env 为 nil 时走本地执行（6 个 demo 的关键兼容路径）。
func TestRunSpecifiedNilEnvRunsLocally(t *testing.T) {
	out, err := RunSpecified(context.Background(), nil, "", "echo local-ok", 0)
	if err != nil {
		t.Fatalf("nil 环境应本地执行，实际失败: %v", err)
	}
	if strings.TrimSpace(string(out)) != "local-ok" {
		t.Fatalf("输出不符: %q", out)
	}

	// 显式 EnvLocal 亦走本地。
	out, err = RunSpecified(context.Background(), &Environment{Kind: EnvLocal}, "", "echo local-explicit", 0)
	if err != nil || strings.TrimSpace(string(out)) != "local-explicit" {
		t.Fatalf("显式 local 环境执行异常: out=%q err=%v", out, err)
	}

	// 超时字段生效。
	if _, err := RunInEnvironment(context.Background(), nil, "", "sleep 10", 300*time.Millisecond); err == nil {
		t.Fatal("期望超时错误")
	}
}

// TestSecondsOf 校验超时秒数换算（向上取整）。
func TestSecondsOf(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want int
	}{
		{0, 0},
		{-time.Second, 0},
		{time.Second, 1},
		{1500 * time.Millisecond, 2},
		{600 * time.Second, 600},
	}
	for _, tc := range cases {
		if got := secondsOf(tc.in); got != tc.want {
			t.Fatalf("secondsOf(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// ---------- CheckEnvironment ----------

// TestCheckEnvironmentNonDocker 校验非 docker 环境的检查结果。
func TestCheckEnvironmentNonDocker(t *testing.T) {
	ctx := context.Background()
	if err := CheckEnvironment(ctx, nil); err != nil {
		t.Fatalf("nil 环境应直接就绪: %v", err)
	}
	if err := CheckEnvironment(ctx, &Environment{Kind: EnvLocal}); err != nil {
		t.Fatalf("local 环境应直接就绪: %v", err)
	}
	if err := CheckEnvironment(ctx, &Environment{Kind: EnvRemote, Host: "h"}); !errors.Is(err, ErrRemoteUnsupported) {
		t.Fatalf("remote 环境应返回 ErrRemoteUnsupported，实际: %v", err)
	}
	if err := CheckEnvironment(ctx, &Environment{Kind: EnvKind("k8s")}); !errors.Is(err, ErrUnknownEnvKind) {
		t.Fatalf("未知环境类型应返回 ErrUnknownEnvKind，实际: %v", err)
	}
	if err := CheckEnvironment(ctx, &Environment{Kind: EnvDocker}); err == nil || !strings.Contains(err.Error(), "image") {
		t.Fatalf("docker 环境缺少 image 应报错，实际: %v", err)
	}
}

// ---------- 假 docker CLI（无需真实 daemon，确定性覆盖错误分支） ----------

// writeFakeDocker 写入一个假 docker 可执行脚本并把它注入 RSI_DOCKER_BIN。
func writeFakeDocker(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "docker-fake")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("写入假 docker 失败: %v", err)
	}
	t.Setenv("RSI_DOCKER_BIN", path)
	return path
}

// TestCheckEnvironmentDaemonDown 校验 daemon 不可用时给出明确错误。
func TestCheckEnvironmentDaemonDown(t *testing.T) {
	writeFakeDocker(t, "#!/bin/sh\necho 'Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?' >&2\nexit 1\n")
	err := CheckEnvironment(context.Background(), &Environment{Kind: EnvDocker, Image: "alpine:latest"})
	if !errors.Is(err, ErrDockerUnavailable) {
		t.Fatalf("期望 ErrDockerUnavailable，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "daemon") {
		t.Fatalf("错误信息应提示 daemon，实际: %v", err)
	}
}

// TestCheckEnvironmentImageMissing 校验镜像缺失时给出 docker pull 提示。
func TestCheckEnvironmentImageMissing(t *testing.T) {
	writeFakeDocker(t, `#!/bin/sh
if [ "$1" = "version" ]; then echo "29.8.2"; exit 0; fi
if [ "$1" = "image" ]; then echo "Error: No such image: $3" >&2; exit 1; fi
exit 0
`)
	err := CheckEnvironment(context.Background(), &Environment{Kind: EnvDocker, Image: "rsi/not-exist:1.0"})
	if !errors.Is(err, ErrImageNotFound) {
		t.Fatalf("期望 ErrImageNotFound，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "pull rsi/not-exist:1.0") {
		t.Fatalf("错误信息应包含 docker pull 提示，实际: %v", err)
	}
}

// TestCheckEnvironmentImagePresent 校验镜像存在时就绪。
func TestCheckEnvironmentImagePresent(t *testing.T) {
	writeFakeDocker(t, `#!/bin/sh
if [ "$1" = "version" ]; then echo "29.8.2"; exit 0; fi
if [ "$1" = "image" ]; then echo "sha256:deadbeef"; exit 0; fi
exit 0
`)
	if err := CheckEnvironment(context.Background(), &Environment{Kind: EnvDocker, Image: "alpine:latest"}); err != nil {
		t.Fatalf("镜像存在时应就绪，实际: %v", err)
	}
}

// TestDockerExecutorImageNotFoundWithFake 校验 docker run 拉取镜像失败时映射为 ErrImageNotFound。
func TestDockerExecutorImageNotFoundWithFake(t *testing.T) {
	writeFakeDocker(t, `#!/bin/sh
echo "Unable to find image 'rsi/none:1.0' locally"
echo "docker: Error response from daemon: pull access denied for rsi/none, repository does not exist." >&2
exit 125
`)
	_, err := DockerExecutor{}.Exec(context.Background(), ExecRequest{
		Env:     &Environment{Kind: EnvDocker, Image: "rsi/none:1.0"},
		Command: "echo hi",
		Timeout: 5 * time.Second,
	})
	if !errors.Is(err, ErrImageNotFound) {
		t.Fatalf("期望 ErrImageNotFound，实际: %v", err)
	}
}

// TestDockerExecutorDaemonDownWithFake 校验 docker run 时 daemon 不可用的错误映射。
func TestDockerExecutorDaemonDownWithFake(t *testing.T) {
	writeFakeDocker(t, "#!/bin/sh\necho 'error during connect: dial unix /var/run/docker.sock' >&2\nexit 1\n")
	_, err := DockerExecutor{}.Exec(context.Background(), ExecRequest{
		Env:     &Environment{Kind: EnvDocker, Image: "alpine:latest"},
		Command: "echo hi",
		Timeout: 5 * time.Second,
	})
	if !errors.Is(err, ErrDockerUnavailable) {
		t.Fatalf("期望 ErrDockerUnavailable，实际: %v", err)
	}
}

// TestDockerExecutorNonZeroExitWithFake 校验容器内命令非零退出映射为 ExecExitError。
func TestDockerExecutorNonZeroExitWithFake(t *testing.T) {
	writeFakeDocker(t, "#!/bin/sh\necho 'boom' >&2\nexit 3\n")
	res, err := DockerExecutor{}.Exec(context.Background(), ExecRequest{
		Env:     &Environment{Kind: EnvDocker, Image: "alpine:latest"},
		Command: "false",
		Timeout: 5 * time.Second,
	})
	if err == nil {
		t.Fatal("非零退出码应返回错误")
	}
	var exitErr *ExecExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("期望 *ExecExitError，实际 %T: %v", err, err)
	}
	if exitErr.ExitCode != 3 {
		t.Fatalf("期望退出码 3，实际 %d", exitErr.ExitCode)
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Fatalf("错误信息应包含容器输出，实际: %v", err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("ExecResult.ExitCode 期望 3，实际 %d", res.ExitCode)
	}
}

// TestDockerExecutorCleansUpOrphanContainerOnTimeout 校验超时后按名字 `docker rm -f` 清理容器（防孤儿）。
//
// 用假 docker CLI 保证确定性：`run` 先记录参数再长时间阻塞，超时后必须出现 `rm -f <同名容器>`。
func TestDockerExecutorCleansUpOrphanContainerOnTimeout(t *testing.T) {
	dir := t.TempDir()
	runLog := filepath.Join(dir, "run.log")
	cleanupLog := filepath.Join(dir, "cleanup.log")
	writeFakeDocker(t, `#!/bin/sh
if [ "$1" = "run" ]; then
  echo "$@" >> `+runLog+`
  sleep 30
  exit 0
fi
if [ "$1" = "rm" ]; then
  echo "$@" >> `+cleanupLog+`
  exit 0
fi
exit 0
`)

	start := time.Now()
	res, err := DockerExecutor{}.Exec(context.Background(), ExecRequest{
		Env:     &Environment{Kind: EnvDocker, Image: "alpine:latest"},
		Command: "sleep 30",
		// 超时留出富余，避免整包并行跑测试时机器负载让假 CLI 还没启动就被 kill。
		Timeout: 2 * time.Second,
	})
	elapsed := time.Since(start)

	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("期望超时错误，实际: %v", err)
	}
	if !res.TimedOut {
		t.Fatal("应标记 TimedOut")
	}
	if elapsed > 25*time.Second {
		t.Fatalf("超时清理未生效，耗时 %s", elapsed)
	}

	runArgs, readErr := os.ReadFile(runLog)
	if readErr != nil {
		t.Fatalf("假 docker 未被调用 run: %v", readErr)
	}
	fields := strings.Fields(string(runArgs))
	nameIdx := -1
	for i, f := range fields {
		if f == "--name" && i+1 < len(fields) {
			nameIdx = i + 1
			break
		}
	}
	if nameIdx < 0 {
		t.Fatalf("docker run 参数缺少 --name: %v", fields)
	}
	name := fields[nameIdx]
	if !strings.HasPrefix(name, dockerExecNamePrefix) {
		t.Fatalf("容器名应以 %q 前缀，实际 %q", dockerExecNamePrefix, name)
	}

	cleanupArgs, readErr := os.ReadFile(cleanupLog)
	if readErr != nil {
		t.Fatalf("超时后未执行 docker rm -f（存在孤儿容器风险）: %v", readErr)
	}
	if got := strings.TrimSpace(string(cleanupArgs)); got != "rm -f "+name {
		t.Fatalf("清理命令不符: got %q, want %q", got, "rm -f "+name)
	}
}

// TestDockerExecutorParentCancelWithFake 校验父 context 被取消时同样清理容器。
func TestDockerExecutorParentCancelWithFake(t *testing.T) {
	dir := t.TempDir()
	cleanupLog := filepath.Join(dir, "cleanup.log")
	writeFakeDocker(t, `#!/bin/sh
if [ "$1" = "run" ]; then sleep 30; exit 0; fi
if [ "$1" = "rm" ]; then echo "$@" >> `+cleanupLog+`; exit 0; fi
exit 0
`)

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(300 * time.Millisecond)
		cancel()
	}()
	res, err := DockerExecutor{}.Exec(ctx, ExecRequest{
		Env:     &Environment{Kind: EnvDocker, Image: "alpine:latest"},
		Command: "sleep 30",
		Timeout: 30 * time.Second,
	})
	cancel()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("期望 context.Canceled，实际: %v", err)
	}
	if res.TimedOut {
		t.Fatal("父 context 取消不应标记为超时")
	}
	if _, readErr := os.Stat(cleanupLog); readErr != nil {
		t.Fatalf("取消后应清理容器: %v", readErr)
	}
}

// ---------- 真实 docker 验证（daemon 或镜像不可用时跳过） ----------

// dockerTestImage 返回本机可用的测试镜像；不可用时返回空串（调用方 skip）。
func dockerTestImage(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath(dockerBinary()); err != nil {
		return ""
	}
	candidates := []string{
		"alpine:latest",
		"docker.1ms.run/library/alpine:latest",
		"debian:bookworm-slim",
		"docker.1ms.run/library/debian:bookworm-slim",
		"ubuntu:24.04",
		"docker.1ms.run/library/ubuntu:24.04",
		"busybox:latest",
	}
	for _, img := range candidates {
		if _, err := runDocker(context.Background(), 20*time.Second, "image", "inspect", img, "--format", "{{.Id}}"); err == nil {
			return img
		}
	}
	return ""
}

// TestDockerExecutorRealEchoHello 真实容器执行 echo hello，确认 DockerExecutor 端到端可用。
func TestDockerExecutorRealEchoHello(t *testing.T) {
	img := dockerTestImage(t)
	if img == "" {
		t.Skip("docker 不可用或本机无可用测试镜像，跳过真实容器验证")
	}
	res, err := DockerExecutor{}.Exec(context.Background(), ExecRequest{
		Env:     &Environment{Kind: EnvDocker, Image: img},
		Command: "echo hello",
		Timeout: 60 * time.Second,
	})
	if err != nil {
		t.Fatalf("真实容器执行失败: %v（输出: %s）", err, string(res.Output))
	}
	if got := strings.TrimSpace(string(res.Output)); got != "hello" {
		t.Fatalf("输出期望 hello，实际 %q", got)
	}
	if res.ExitCode != 0 {
		t.Fatalf("退出码期望 0，实际 %d", res.ExitCode)
	}
}

// TestDockerExecutorRealWorkDirMount 校验宿主工作目录被挂载进容器且可写（编译产物需落地宿主机）。
func TestDockerExecutorRealWorkDirMount(t *testing.T) {
	img := dockerTestImage(t)
	if img == "" {
		t.Skip("docker 不可用或本机无可用测试镜像，跳过真实容器验证")
	}
	hostDir := t.TempDir()
	res, err := DockerExecutor{}.Exec(context.Background(), ExecRequest{
		Env:     &Environment{Kind: EnvDocker, Image: img},
		WorkDir: hostDir,
		Command: "pwd && echo artifact > built.txt && cat built.txt",
		Timeout: 60 * time.Second,
	})
	if err != nil {
		t.Fatalf("真实容器执行失败: %v（输出: %s）", err, string(res.Output))
	}
	out := string(res.Output)
	if !strings.Contains(out, defaultContainerWorkDir) {
		t.Fatalf("容器工作目录应为 %s，实际输出: %s", defaultContainerWorkDir, out)
	}
	got, readErr := os.ReadFile(filepath.Join(hostDir, "built.txt"))
	if readErr != nil {
		t.Fatalf("容器内写入未落地宿主机（挂载不可写）: %v", readErr)
	}
	if strings.TrimSpace(string(got)) != "artifact" {
		t.Fatalf("宿主机文件内容不符: %q", got)
	}
}

// TestDockerExecutorRealTimeout 校验真实容器超时后被强制终止且不残留孤儿容器。
func TestDockerExecutorRealTimeout(t *testing.T) {
	img := dockerTestImage(t)
	if img == "" {
		t.Skip("docker 不可用或本机无可用测试镜像，跳过真实容器验证")
	}
	start := time.Now()
	res, err := DockerExecutor{}.Exec(context.Background(), ExecRequest{
		Env:     &Environment{Kind: EnvDocker, Image: img},
		Command: "sleep 20",
		Timeout: time.Second,
	})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("期望超时错误，实际: %v（输出: %s）", err, string(res.Output))
	}
	if !res.TimedOut {
		t.Fatal("应标记 TimedOut")
	}
	if elapsed > 15*time.Second {
		t.Fatalf("超时未生效，耗时 %s", elapsed)
	}
	// 不残留 rsi-exec-* 容器。
	out, listErr := runDocker(context.Background(), 20*time.Second, "ps", "-a", "--filter", "name="+dockerExecNamePrefix, "--format", "{{.Names}}")
	if listErr != nil {
		t.Fatalf("列举容器失败: %v", listErr)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("存在残留的 rsi-exec 容器: %s", strings.TrimSpace(out))
	}
}

// TestCheckEnvironmentRealImage 用真实 docker 校验镜像存在/不存在两条分支。
func TestCheckEnvironmentRealImage(t *testing.T) {
	img := dockerTestImage(t)
	if img == "" {
		t.Skip("docker 不可用，跳过真实环境检查验证")
	}
	if err := CheckEnvironment(context.Background(), &Environment{Kind: EnvDocker, Image: img}); err != nil {
		t.Fatalf("镜像 %s 存在时应就绪，实际: %v", img, err)
	}
	err := CheckEnvironment(context.Background(), &Environment{Kind: EnvDocker, Image: "rsi/definitely-not-exist:" + randomSuffix()})
	if !errors.Is(err, ErrImageNotFound) {
		t.Fatalf("不存在的镜像应返回 ErrImageNotFound，实际: %v", err)
	}
}

// TestCheckEnvironmentDockerMissingBinary 校验找不到 docker CLI 时的错误。
func TestCheckEnvironmentDockerMissingBinary(t *testing.T) {
	t.Setenv("RSI_DOCKER_BIN", filepath.Join(t.TempDir(), "no-such-docker-binary"))
	err := CheckEnvironment(context.Background(), &Environment{Kind: EnvDocker, Image: "alpine:latest"})
	if !errors.Is(err, ErrDockerUnavailable) {
		t.Fatalf("期望 ErrDockerUnavailable，实际: %v", err)
	}
}

// dockerTestBuildImage 返回一个自带编译工具链的镜像（用于「容器内编译、产物落地宿主机」验证）。
func dockerTestBuildImage(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath(dockerBinary()); err != nil {
		return ""
	}
	candidates := []string{
		"eclipse-temurin:21-jdk",
		"docker.1ms.run/library/eclipse-temurin:21-jdk",
		"openjdk:21",
		"golang:1.22",
		"docker.1ms.run/library/golang:1.22",
	}
	for _, img := range candidates {
		if _, err := runDocker(context.Background(), 20*time.Second, "image", "inspect", img, "--format", "{{.Id}}"); err == nil {
			return img
		}
	}
	return ""
}

// TestDockerExecutorRealCompileInContainer 端到端验证「编译环境」语义：
// 在独立容器里编译源码，编译产物通过挂载落到宿主机工作目录，可被后续步骤直接使用。
func TestDockerExecutorRealCompileInContainer(t *testing.T) {
	img := dockerTestBuildImage(t)
	if img == "" {
		t.Skip("docker 不可用或本机无带编译工具链的镜像，跳过容器内编译验证")
	}
	hostDir := t.TempDir()
	src := "public class Main {\n    public static void main(String[] a) {\n        System.out.println(\"compiled-in-container\");\n    }\n}\n"
	if err := os.WriteFile(filepath.Join(hostDir, "Main.java"), []byte(src), 0o644); err != nil {
		t.Fatalf("写入源码失败: %v", err)
	}

	// 等同于 BuildSpec.BuildCommand + BuildSpec.Env 的组合：容器内 javac，产物写到挂载目录。
	env := &Environment{Kind: EnvDocker, Image: img, CPULimit: 2, MemLimitMB: 1024}
	out, err := RunSpecified(context.Background(), env, hostDir, "javac -d out Main.java", 180)
	if err != nil {
		t.Fatalf("容器内编译失败: %v（输出: %s）", err, string(out))
	}
	if _, statErr := os.Stat(filepath.Join(hostDir, "out", "Main.class")); statErr != nil {
		t.Fatalf("编译产物未落地宿主机: %v（输出: %s）", statErr, string(out))
	}

	// 验证命令在容器内运行编译产物（相当于 BuildSpec.ValidationCmd）。
	out, err = RunSpecified(context.Background(), env, hostDir, "java -cp out Main", 120)
	if err != nil {
		t.Fatalf("容器内运行失败: %v（输出: %s）", err, string(out))
	}
	if !strings.Contains(string(out), "compiled-in-container") {
		t.Fatalf("运行输出不符: %s", string(out))
	}
}

package adapter

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 本文件覆盖 T5-1（Docker serve 执行层）。
//
// 手法与 rustadapter/docker_runtime_test.go 一致：用 RSI_DOCKER_BIN 指向一个假 docker
// 脚本（把 argv 落盘 + 按 RSI_FAKE_DOCKER_* 输出桩数据），这样
// dockerServeArgs / StartServe / StopServe / ReapServe 全部走真实代码路径，
// 只有「docker CLI 本身」被替换，无需真实容器与真实镜像。
//
// 覆盖的硬约束（评审会逐条核对）：
//   - 容器命令里绝不出现宿主绝对路径；
//   - 宿主发布一律 -p 127.0.0.1::<cport>，禁止 0.0.0.0 / 裸 -p / --network host；
//   - 不加 --rm、默认加 --init、必带 6+2 个标签；
//   - Stop 幂等（no such container 视为成功）；
//   - 就绪失败（立即退出 / OOM / 超时）必须给出可操作错误；
//   - local 分支 D-2：已退出进程不能被报成 HEALTHY。

// installFakeDockerServe 安装假 docker 脚本并返回参数日志路径。
//
// 脚本行为：每次调用把 argv（空格连接）追加一行到 $RSI_FAKE_DOCKER_LOG，
// 再按子命令输出桩数据（run/port/inspect/logs/ps/stop/rm）。
func installFakeDockerServe(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "docker")
	body := `#!/bin/sh
log="${RSI_FAKE_DOCKER_LOG}"
if [ -n "$log" ]; then
  printf '%s\n' "$*" >> "$log"
fi
sub="$1"
shift
case "$sub" in
  run)
    if [ -n "$RSI_FAKE_DOCKER_RUN_ERR" ]; then
      printf '%s\n' "$RSI_FAKE_DOCKER_RUN_ERR" >&2
      exit 125
    fi
    printf '%s\n' "${RSI_FAKE_DOCKER_RUN_ID:-0123456789abcdef0123456789abcdef}"
    ;;
  port)
    printf '%s\n' "${RSI_FAKE_DOCKER_PORT:-127.0.0.1:32768}"
    ;;
  inspect)
    if [ -n "$RSI_FAKE_DOCKER_INSPECT_ERR" ]; then
      printf '%s\n' "$RSI_FAKE_DOCKER_INSPECT_ERR" >&2
      exit 1
    fi
    case "$*" in
      *Config.Labels*) printf '%s\n' "${RSI_FAKE_DOCKER_LABELS:-other-host/1|0|}" ;;
      *) printf '%s\n' "${RSI_FAKE_DOCKER_STATE:-true|0|false}" ;;
    esac
    ;;
  logs)
    if [ -n "$RSI_FAKE_DOCKER_LOGS" ]; then
      printf '%s\n' "$RSI_FAKE_DOCKER_LOGS"
    fi
    ;;
  ps)
    if [ -n "$RSI_FAKE_DOCKER_PS" ]; then
      printf '%s\n' "$RSI_FAKE_DOCKER_PS"
    fi
    ;;
  stop)
    if [ -n "$RSI_FAKE_DOCKER_STOP_OUT" ]; then
      printf '%s\n' "$RSI_FAKE_DOCKER_STOP_OUT" >&2
      exit 1
    fi
    ;;
  rm)
    if [ -n "$RSI_FAKE_DOCKER_RM_OUT" ]; then
      printf '%s\n' "$RSI_FAKE_DOCKER_RM_OUT" >&2
      exit 1
    fi
    ;;
esac
exit 0
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("写入假 docker 脚本失败: %v", err)
	}
	logPath := filepath.Join(dir, "docker-args.log")
	t.Setenv("RSI_DOCKER_BIN", script)
	t.Setenv("RSI_FAKE_DOCKER_LOG", logPath)
	return logPath
}

// fakeDockerLog 读取参数日志（文件可能不存在，视为空）。
func fakeDockerLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ""
		}
		t.Fatalf("读取假 docker 参数日志失败: %v", err)
	}
	return string(data)
}

// serveTestEnv 返回一个 serve 用的 docker 环境。
func serveTestEnv() *Environment {
	return &Environment{
		Kind:       EnvDocker,
		Image:      "node:20-alpine",
		WorkDir:    "/rsi/work",
		CPULimit:   1,
		MemLimitMB: 256,
	}
}

// serveTestSpec 返回一个带端口、带标签的 serve 规格。
func serveTestSpec(hostWorkDir string) ServeContainerSpec {
	return ServeContainerSpec{
		Env:          serveTestEnv(),
		HostWorkDir:  hostWorkDir,
		Command:      "./node ./index.js --mode=serve",
		PublishPort:  8080,
		UseInit:      true,
		Labels:       ServeLabels("js-demo", "task-1", hostWorkDir),
		readyTimeout: 200 * time.Millisecond,
		probePath:    "/healthz",
	}
}

// ---------- dockerServeArgs 参数拼装 ----------

// TestDockerServeArgs_Full 校验完整参数：run -d --init --name rsi-serve-*、只读挂载、
// -w、--cpus/--memory、-p 127.0.0.1::8080、标签、镜像与 sh -c 命令。
func TestDockerServeArgs_Full(t *testing.T) {
	hostWorkDir := t.TempDir()
	spec := serveTestSpec(hostWorkDir)
	spec.name = "rsi-serve-js-demo-deadbeef"
	args := dockerServeArgs(spec, "/rsi/work")
	joined := strings.Join(args, " ")

	wantPrefix := "run -d --init --name rsi-serve-js-demo-deadbeef"
	if !strings.HasPrefix(joined, wantPrefix) {
		t.Fatalf("参数前缀不符\n got: %s\nwant: %s", joined, wantPrefix)
	}
	for _, want := range []string{
		"--label rsi.managed=rsi",
		"--label rsi.role=serve",
		"--label rsi.program=js-demo",
		"--label rsi.task=task-1",
		"--label rsi.owner=",
		"--label rsi.created_at=",
		"--label rsi.serve_id=",
		"--label rsi.workdir_hash=",
		"-v " + hostWorkDir + ":/rsi/work:ro",
		"-w /rsi/work",
		"--cpus 1",
		"--memory 256m",
		"--network bridge",
		"-p 127.0.0.1::8080",
		"node:20-alpine sh -c ./node ./index.js --mode=serve",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("参数缺少 %q\n参数: %s", want, joined)
		}
	}
	if last := args[len(args)-1]; last != spec.Command {
		t.Fatalf("最后一个参数必须是容器内命令，got %q want %q", last, spec.Command)
	}
}

// TestDockerServeArgs_NoHostPathInCommand 是硬约束 1 的直接证据：
// 容器命令里绝不出现宿主绝对路径（宿主路径只允许出现在 -v 的挂载源里，且只出现一次）。
func TestDockerServeArgs_NoHostPathInCommand(t *testing.T) {
	hostWorkDir := t.TempDir()
	spec := serveTestSpec(hostWorkDir)
	spec.name = "rsi-serve-js-demo-abcdef01"
	args := dockerServeArgs(spec, "/rsi/work")

	command := args[len(args)-1]
	if strings.Contains(command, hostWorkDir) {
		t.Fatalf("容器命令里出现宿主绝对路径 %q：%s", hostWorkDir, command)
	}
	occurrences := 0
	for _, arg := range args {
		if strings.Contains(arg, hostWorkDir) {
			occurrences++
			if !strings.HasSuffix(arg, ":/rsi/work:ro") && !strings.HasSuffix(arg, ":/rsi/work") {
				t.Fatalf("宿主路径出现在非挂载参数里：%q", arg)
			}
		}
	}
	if occurrences != 1 {
		t.Fatalf("宿主 work_dir 应只作为挂载源出现 1 次，实际 %d 次：%v", occurrences, args)
	}
}

// TestDockerServeArgs_NoForbiddenFlags 校验安全边界：
// 不加 --rm（否则失败拿不到 logs）、不允许 0.0.0.0 发布 / 裸 -p / host 网络 /
// --privileged / --cap-add / docker.sock 挂载。
func TestDockerServeArgs_NoForbiddenFlags(t *testing.T) {
	hostWorkDir := t.TempDir()
	args := dockerServeArgs(serveTestSpec(hostWorkDir), "/rsi/work")
	joined := strings.Join(args, " ")
	for _, banned := range []string{
		"--rm",
		"--privileged",
		"--cap-add",
		"0.0.0.0::",
		"--network host",
		"docker.sock",
	} {
		if strings.Contains(joined, banned) {
			t.Fatalf("出现被禁止的参数 %q：%s", banned, joined)
		}
	}
	// 裸 `-p 8080`（等价于绑 0.0.0.0）也必须禁止。
	for i, arg := range args {
		if arg == "-p" && !strings.HasPrefix(args[i+1], "127.0.0.1::") {
			t.Fatalf("宿主发布必须形如 127.0.0.1::<cport>，实际 %q", args[i+1])
		}
	}
}

// TestDockerServeArgs_InitOptional 校验 UseInit=false 时不加 --init。
func TestDockerServeArgs_InitOptional(t *testing.T) {
	hostWorkDir := t.TempDir()
	spec := serveTestSpec(hostWorkDir)
	spec.UseInit = false
	spec.name = "rsi-serve-js-demo-abcdef02"
	joined := strings.Join(dockerServeArgs(spec, "/rsi/work"), " ")
	if strings.Contains(joined, "--init") {
		t.Fatalf("UseInit=false 时不应出现 --init：%s", joined)
	}
	if !strings.HasPrefix(joined, "run -d --name rsi-serve-js-demo-abcdef02") {
		t.Fatalf("参数前缀不符：%s", joined)
	}
}

// TestDockerServeArgs_MountRWByEnv 校验 RSI_SERVE_MOUNT_RW=1 时隐式挂载变可写。
func TestDockerServeArgs_MountRWByEnv(t *testing.T) {
	hostWorkDir := t.TempDir()
	spec := serveTestSpec(hostWorkDir)
	spec.name = "rsi-serve-js-demo-abcdef03"

	t.Setenv("RSI_SERVE_MOUNT_RW", "")
	readOnly := strings.Join(dockerServeArgs(spec, "/rsi/work"), " ")
	if !strings.Contains(readOnly, "-v "+hostWorkDir+":/rsi/work:ro") {
		t.Fatalf("默认应为只读挂载：%s", readOnly)
	}

	t.Setenv("RSI_SERVE_MOUNT_RW", "1")
	writable := strings.Join(dockerServeArgs(spec, "/rsi/work"), " ")
	if !strings.Contains(writable, "-v "+hostWorkDir+":/rsi/work ") {
		t.Fatalf("RSI_SERVE_MOUNT_RW=1 时应为可写挂载：%s", writable)
	}
	if strings.Contains(writable, ":/rsi/work:ro") {
		t.Fatalf("RSI_SERVE_MOUNT_RW=1 时不应出现 :ro：%s", writable)
	}
}

// TestResolveServeMounts_ExplicitMountWins 校验用户显式 mounts 抑制隐式挂载（可写逃逸口）。
func TestResolveServeMounts_ExplicitMountWins(t *testing.T) {
	hostWorkDir := t.TempDir()
	other := t.TempDir()
	env := serveTestEnv()
	env.Mounts = []EnvMount{{HostPath: other, ContainerPath: "/rsi/work", ReadOnly: false}}

	mounts := resolveServeMounts(env, hostWorkDir, "/rsi/work")
	if len(mounts) != 1 {
		t.Fatalf("显式 mounts 应抑制隐式挂载，实际 %d 条: %+v", len(mounts), mounts)
	}
	if mounts[0].ReadOnly {
		t.Fatalf("显式 read_only=false 应保持可写: %+v", mounts[0])
	}
	if mounts[0].HostPath != other {
		t.Fatalf("挂载源应是用户声明的目录 %s，实际 %s", other, mounts[0].HostPath)
	}

	// 同时校验：用户声明指向同一容器路径但不同宿主目录时，-w 一致性校验必须报错。
	if err := validateWorkDirMounted(mounts, hostWorkDir, "/rsi/work"); err == nil {
		t.Fatal("-w 与挂载源不一致时必须报错")
	}
}

// ---------- 端口解析 / 监听地址 / 命名 ----------

// TestParseDockerPort 覆盖 `docker port` 输出的各种形态。
func TestParseDockerPort(t *testing.T) {
	cases := []struct {
		name          string
		out           string
		containerPort int
		wantPort      int
		wantOK        bool
	}{
		{"loopback", "127.0.0.1:32768\n", 8080, 32768, true},
		{"empty", "", 8080, 0, false},
		{"blank lines", "  \n\n", 8080, 0, false},
		{"all interfaces", "0.0.0.0:1234\n", 8080, 1234, true},
		{"multi line prefers loopback", "0.0.0.0:1234\n127.0.0.1:40000\n", 8080, 40000, true},
		{"ps style", "8080/tcp -> 127.0.0.1:32769\n", 8080, 32769, true},
		{"ps style other container port", "9090/tcp -> 127.0.0.1:32770\n", 8080, 0, false},
		{"garbage", "not a port mapping\n", 8080, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port, ok := parseDockerPort(tc.out, tc.containerPort)
			if port != tc.wantPort || ok != tc.wantOK {
				t.Fatalf("parseDockerPort(%q, %d) = (%d, %v)，期望 (%d, %v)",
					tc.out, tc.containerPort, port, ok, tc.wantPort, tc.wantOK)
			}
		})
	}
}

// TestContainerListenAddr 校验「容器内必须 0.0.0.0」（真机实测：绑 127.0.0.1 宿主得到 curl exit 52）。
func TestContainerListenAddr(t *testing.T) {
	cases := []struct {
		name string
		env  *Environment
		port int
		want string
	}{
		{"nil", nil, 8080, "127.0.0.1:8080"},
		{"local", &Environment{Kind: EnvLocal}, 8080, "127.0.0.1:8080"},
		{"empty kind", &Environment{}, 8080, "127.0.0.1:8080"},
		{"remote", &Environment{Kind: EnvRemote}, 8080, "127.0.0.1:8080"},
		{"docker", &Environment{Kind: EnvDocker}, 8080, "0.0.0.0:8080"},
		{"docker other port", &Environment{Kind: EnvDocker}, 3000, "0.0.0.0:3000"},
		{"invalid port", &Environment{Kind: EnvDocker}, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := containerListenAddr(tc.env, tc.port); got != tc.want {
				t.Fatalf("containerListenAddr = %q，期望 %q", got, tc.want)
			}
		})
	}
}

// TestContainerListenAddrExported 保证导出包装与内部实现逐字节一致（T5-2 跨包复用入口）。
func TestContainerListenAddrExported(t *testing.T) {
	for _, tc := range []struct {
		env  *Environment
		port int
	}{
		{nil, 8080},
		{&Environment{Kind: EnvLocal}, 8080},
		{&Environment{Kind: EnvDocker}, 8080},
		{&Environment{Kind: EnvDocker}, 0},
	} {
		if got, want := ContainerListenAddr(tc.env, tc.port), containerListenAddr(tc.env, tc.port); got != want {
			t.Fatalf("ContainerListenAddr(%+v, %d) = %q，与内部实现 %q 不一致", tc.env, tc.port, got, want)
		}
	}
	if got := ContainerListenAddr(&Environment{Kind: EnvDocker}, 8080); got != "0.0.0.0:8080" {
		t.Fatalf("docker 下导出入口也必须给 0.0.0.0，实际 %q", got)
	}
}

// TestNeedsServeContainer 校验只有 docker 需要容器 serve。
func TestNeedsServeContainer(t *testing.T) {
	if NeedsServeContainer(nil) || NeedsServeContainer(&Environment{Kind: EnvLocal}) ||
		NeedsServeContainer(&Environment{Kind: EnvRemote}) {
		t.Fatal("nil / local / remote 都不应需要容器 serve")
	}
	if !NeedsServeContainer(&Environment{Kind: EnvDocker}) {
		t.Fatal("docker 环境必须需要容器 serve")
	}
}

// TestServeContainerName 校验命名：rsi-serve-<slug>-<8 位随机>，且 slug 已归一化。
func TestServeContainerName(t *testing.T) {
	name := serveContainerName("js-demo")
	if !strings.HasPrefix(name, dockerServeNamePrefix) {
		t.Fatalf("容器名前缀不符: %s", name)
	}
	if !strings.HasPrefix(name, "rsi-serve-js-demo-") {
		t.Fatalf("容器名应包含程序 slug: %s", name)
	}
	suffix := strings.TrimPrefix(name, "rsi-serve-js-demo-")
	if len(suffix) != 8 {
		t.Fatalf("随机后缀应为 8 位，实际 %q", suffix)
	}
	if again := serveContainerName("js-demo"); again == name {
		t.Fatalf("两次生成应不同（多实例要求唯一）: %s", name)
	}

	slugged := serveContainerName("JS Demo/v1.2_x")
	if !strings.HasPrefix(slugged, "rsi-serve-js-demo-v1-2-x-") {
		t.Fatalf("slug 归一化不符: %s", slugged)
	}
	if weird := serveContainerName("中文程序"); !strings.HasPrefix(weird, "rsi-serve-program-") {
		t.Fatalf("非法字符应退化为 program: %s", weird)
	}
}

// TestContainerRuntimeFor 校验分派与哨兵错误。
func TestContainerRuntimeFor(t *testing.T) {
	if _, err := ContainerRuntimeFor(EnvDocker); err != nil {
		t.Fatalf("docker 应返回实现，实际错误: %v", err)
	}
	if _, err := ContainerRuntimeFor(EnvLocal); !errors.Is(err, ErrNoContainerRuntime) {
		t.Fatalf("local 应返回 ErrNoContainerRuntime，实际: %v", err)
	}
	if _, err := ContainerRuntimeFor(""); !errors.Is(err, ErrNoContainerRuntime) {
		t.Fatalf("空 kind 应按 local 处理，实际: %v", err)
	}
	if _, err := ContainerRuntimeFor(EnvRemote); !errors.Is(err, ErrRemoteUnsupported) {
		t.Fatalf("remote 应返回 ErrRemoteUnsupported，实际: %v", err)
	}
	if _, err := ContainerRuntimeFor("k8s"); !errors.Is(err, ErrUnknownEnvKind) {
		t.Fatalf("未知类型应返回 ErrUnknownEnvKind，实际: %v", err)
	}
}

// servePlainAdapter 是不实现 ServeExposer 的适配器（内嵌接口：未用到的能力不实现）。
type servePlainAdapter struct {
	Adapter
}

// serveExposeAdapter 实现 ServeExposer。
type serveExposeAdapter struct {
	Adapter
	endpoint *ServeEndpoint
}

func (a serveExposeAdapter) ServeEndpoint(*Context) *ServeEndpoint { return a.endpoint }

// TestServeEndpointOf 校验端口声明获取与路径归一化。
func TestServeEndpointOf(t *testing.T) {
	if ep := ServeEndpointOf(nil, nil); ep != nil {
		t.Fatalf("nil 适配器应返回 nil，实际 %+v", ep)
	}
	if ep := ServeEndpointOf(servePlainAdapter{}, nil); ep != nil {
		t.Fatalf("未实现 ServeExposer 应返回 nil，实际 %+v", ep)
	}
	if ep := ServeEndpointOf(serveExposeAdapter{}, nil); ep != nil {
		t.Fatalf("ServeEndpoint 返回 nil 时应返回 nil，实际 %+v", ep)
	}
	// 端口非法（<=0）视为无端口。
	if ep := ServeEndpointOf(serveExposeAdapter{endpoint: &ServeEndpoint{ContainerPort: 0, Path: "/x"}}, nil); ep != nil {
		t.Fatalf("端口 <=0 应视为无端口，实际 %+v", ep)
	}
	ep := ServeEndpointOf(serveExposeAdapter{endpoint: &ServeEndpoint{ContainerPort: 8080, Path: "healthz"}}, nil)
	if ep == nil || ep.ContainerPort != 8080 || ep.Path != "/healthz" {
		t.Fatalf("探活路径应被归一为 /healthz，实际 %+v", ep)
	}
	defaulted := ServeEndpointOf(serveExposeAdapter{endpoint: &ServeEndpoint{ContainerPort: 8080}}, nil)
	if defaulted == nil || defaulted.Path != "/" {
		t.Fatalf("空路径应归一为 /，实际 %+v", defaulted)
	}
}

// ---------- 创建规格校验 ----------

// TestValidateServeContainerSpec 校验配置错误在起容器前就被拦截。
func TestValidateServeContainerSpec(t *testing.T) {
	hostWorkDir := t.TempDir()

	valid := serveTestSpec(hostWorkDir)
	if err := validateServeContainerSpec(valid); err != nil {
		t.Fatalf("合法规格不应报错: %v", err)
	}

	hostNetwork := serveTestSpec(hostWorkDir)
	hostNetwork.Env = &Environment{Kind: EnvDocker, Image: "node:20-alpine", Network: "host"}
	if err := validateServeContainerSpec(hostNetwork); err == nil || !strings.Contains(err.Error(), "host 网络") {
		t.Fatalf("host 网络必须被拒绝，实际: %v", err)
	}

	socket := serveTestSpec(hostWorkDir)
	socket.ExtraMounts = []EnvMount{{HostPath: "/var/run/docker.sock", ContainerPath: "/var/run/docker.sock"}}
	if err := validateServeContainerSpec(socket); err == nil || !strings.Contains(err.Error(), "docker socket") {
		t.Fatalf("挂载 docker.sock 必须被拒绝，实际: %v", err)
	}

	noImage := serveTestSpec(hostWorkDir)
	noImage.Env = &Environment{Kind: EnvDocker}
	if err := validateServeContainerSpec(noImage); err == nil || !strings.Contains(err.Error(), "image") {
		t.Fatalf("缺 image 必须被拒绝，实际: %v", err)
	}

	noCommand := serveTestSpec(hostWorkDir)
	noCommand.Command = "  "
	if err := validateServeContainerSpec(noCommand); err == nil || !strings.Contains(err.Error(), "ContainerCommand") {
		t.Fatalf("缺命令必须被拒绝，实际: %v", err)
	}

	localEnv := serveTestSpec(hostWorkDir)
	localEnv.Env = &Environment{Kind: EnvLocal}
	if err := validateServeContainerSpec(localEnv); err == nil {
		t.Fatal("local 环境不能创建 serve 容器")
	}
}

// ---------- StartServe 就绪门禁 ----------

// TestDockerStartServe_ReadyViaLogHeartbeat 覆盖成功路径（无端口的日志心跳型 serve）。
func TestDockerStartServe_ReadyViaLogHeartbeat(t *testing.T) {
	logPath := installFakeDockerServe(t)
	hostWorkDir := t.TempDir()
	t.Setenv("RSI_FAKE_DOCKER_STATE", "true|0|false")
	t.Setenv("RSI_FAKE_DOCKER_LOGS", `{"status":"running","workers":2}`)

	spec := serveTestSpec(hostWorkDir)
	spec.PublishPort = 0 // 无端口 → 走 L3 日志心跳
	spec.readyTimeout = 2 * time.Second

	h, err := DockerContainerRuntime{}.StartServe(context.Background(), spec)
	if err != nil {
		t.Fatalf("启动应成功: %v", err)
	}
	if h.Name == "" || !strings.HasPrefix(h.Name, "rsi-serve-js-demo-") {
		t.Fatalf("容器名不符: %q", h.Name)
	}
	if h.ID == "" {
		t.Fatal("应记录 docker run 输出的容器 ID")
	}
	if h.CreatedAt.IsZero() {
		t.Fatal("应记录创建时刻")
	}
	if !h.ReadOnly {
		t.Fatal("work_dir 默认应只读挂载")
	}
	if h.HostPort != 0 || h.Endpoint != "" {
		t.Fatalf("未发布端口时 HostPort/Endpoint 必须为 0/空，实际 %d/%q", h.HostPort, h.Endpoint)
	}

	logged := fakeDockerLog(t, logPath)
	if !strings.Contains(logged, "run -d --init --name "+h.Name) {
		t.Fatalf("docker run 参数不符: %s", logged)
	}
	if strings.Count(logged, hostWorkDir) != 1 {
		t.Fatalf("宿主 work_dir 只应出现在 -v 挂载源里一次: %s", logged)
	}

	// 停止必须幂等且真的下发了 stop + rm -f。
	if err := (DockerContainerRuntime{}).StopServe(context.Background(), h, time.Second); err != nil {
		t.Fatalf("StopServe 不应报错: %v", err)
	}
	logged = fakeDockerLog(t, logPath)
	if !strings.Contains(logged, "stop -t 1 "+h.Name) || !strings.Contains(logged, "rm -f "+h.Name) {
		t.Fatalf("StopServe 应下发 stop + rm -f: %s", logged)
	}
}

// TestDockerStartServe_PublishesLoopbackPort 覆盖有端口的成功路径（L2 由端口发现驱动）。
func TestDockerStartServe_PublishesLoopbackPort(t *testing.T) {
	logPath := installFakeDockerServe(t)
	hostWorkDir := t.TempDir()
	t.Setenv("RSI_FAKE_DOCKER_STATE", "true|0|false")
	t.Setenv("RSI_FAKE_DOCKER_PORT", "127.0.0.1:32768")
	t.Setenv("RSI_FAKE_DOCKER_LOGS", `{"status":"running"}`)

	spec := serveTestSpec(hostWorkDir)
	spec.PublishPort = 8080
	spec.probePath = "/healthz"
	// 没有真实 HTTP 服务：这里只校验端口发现，因此用一个必然失败的探活超时也不应误判成功。
	// 为避免依赖 127.0.0.1:32768 上有服务，先确认端口解析结果能被回填。
	h := &ContainerHandle{Name: "rsi-serve-js-demo-porttest", done: make(chan struct{})}
	discoverHostPort(context.Background(), h, 8080)
	if h.HostPort != 32768 || h.Endpoint != "127.0.0.1:32768" {
		t.Fatalf("宿主端口发现失败: port=%d endpoint=%q", h.HostPort, h.Endpoint)
	}
	logged := fakeDockerLog(t, logPath)
	if !strings.Contains(logged, "port rsi-serve-js-demo-porttest 8080/tcp") {
		t.Fatalf("应查询 docker port <name> 8080/tcp: %s", logged)
	}
}

// TestStartServeDockerBranch_EndToEnd 覆盖统一启动器的 docker 分支：
// 容器内命令 → -p 127.0.0.1::8080 → docker port 发现 → L2 HTTP 就绪 → 句柄与 Result.Data。
//
// 用真实 httptest 服务冒充「容器内跑起来的服务」（把 docker port 的桩输出指向它），
// 这样 L2 探活走的是真实 HTTP 通路，能证明「宿主真的能访问到」这条最重要的语义。
func TestStartServeDockerBranch_EndToEnd(t *testing.T) {
	var probedPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probedPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","checksum":"abc"}`))
	}))
	defer server.Close()
	hostPort := server.Listener.Addr().(*net.TCPAddr).Port

	logPath := installFakeDockerServe(t)
	t.Setenv("RSI_FAKE_DOCKER_STATE", "true|0|false")
	t.Setenv("RSI_FAKE_DOCKER_PORT", fmt.Sprintf("127.0.0.1:%d", hostPort))

	hostWorkDir := t.TempDir()
	handle, err := StartServe(context.Background(), ServeRequest{
		Key:              "js-demo|" + hostWorkDir,
		ProgramID:        "js-demo",
		TaskID:           "task-42",
		Env:              serveTestEnv(),
		HostWorkDir:      hostWorkDir,
		ContainerCommand: "./node ./index.js --mode=serve",
		Endpoint:         &ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
		ReadyTimeout:     3 * time.Second,
	})
	if err != nil {
		t.Fatalf("docker serve 启动应成功: %v", err)
	}
	if handle.Kind != EnvDocker {
		t.Fatalf("kind 应为 docker，实际 %s", handle.Kind)
	}
	// 容器模式没有常驻宿主 PID：上层据此才不会误用 ProcessID。
	if handle.PID != 0 {
		t.Fatalf("容器模式 ProcessID 必须为 0，实际 %d", handle.PID)
	}
	if handle.Container == nil || handle.Container.HostPort != hostPort {
		t.Fatalf("宿主端口发现失败: %+v", handle.Container)
	}
	if probedPath != "/healthz" {
		t.Fatalf("L2 探活路径应为 /healthz，实际 %q", probedPath)
	}

	data := ServeResultData(handle)
	if data["serve_mode"] != "docker" || data["host_port"] != hostPort ||
		data["container_port"] != 8080 || data["mount_readonly"] != true {
		t.Fatalf("Result.Data 不符: %v", data)
	}
	if !strings.HasPrefix(data["container_name"].(string), "rsi-serve-js-demo-") {
		t.Fatalf("容器名不符: %v", data["container_name"])
	}

	health, detail := CheckServeHealth(context.Background(), handle)
	if health != HealthHealthy {
		t.Fatalf("运行中且 HTTP 可访问应报 HEALTHY，实际 %s（%s）", health, detail)
	}
	if !strings.Contains(detail, "log") && !strings.Contains(detail, "http") {
		t.Fatalf("detail 应标注判据来源: %q", detail)
	}

	logged := fakeDockerLog(t, logPath)
	if !strings.Contains(logged, "--label rsi.task=task-42") {
		t.Fatalf("任务标签缺失: %s", logged)
	}
	if strings.Count(logged, hostWorkDir) != 1 {
		t.Fatalf("宿主 work_dir 只应作为挂载源出现一次: %s", logged)
	}

	if err := StopServe(context.Background(), handle, time.Second); err != nil {
		t.Fatalf("StopServe 失败: %v", err)
	}
	// 停掉后 HealthCheck 必须变成 UNHEALTHY（容器已不存在）。
	installFakeDockerServe(t) // 重置桩：inspect 报 no such container
	t.Setenv("RSI_FAKE_DOCKER_INSPECT_ERR", "Error: No such object: "+handle.Container.Name)
	if health, _ := CheckServeHealth(context.Background(), handle); health != HealthUnhealthy {
		t.Fatalf("容器已删除时必须报 UNHEALTHY，实际 %s", health)
	}
}

// TestDockerStartServe_ExitedImmediately 覆盖「就绪前立即退出」（D-1 那类缺陷的暴露点）。
func TestDockerStartServe_ExitedImmediately(t *testing.T) {
	installFakeDockerServe(t)
	hostWorkDir := t.TempDir()
	t.Setenv("RSI_FAKE_DOCKER_STATE", "false|0|false")
	t.Setenv("RSI_FAKE_DOCKER_LOGS", "listening on 8080\nbye")

	spec := serveTestSpec(hostWorkDir)
	_, err := DockerContainerRuntime{}.StartServe(context.Background(), spec)
	if err == nil {
		t.Fatal("容器在就绪前退出时必须返回错误（绝不能产出假数据）")
	}
	if !strings.Contains(err.Error(), "立即以 exit=0 退出") {
		t.Fatalf("错误应指出「立即以 exit=0 退出」: %v", err)
	}
	if !strings.Contains(err.Error(), "serve 模式") {
		t.Fatalf("错误应给出 serve 模式参数的排查提示: %v", err)
	}
	if !strings.Contains(err.Error(), "bye") {
		t.Fatalf("错误应带上最后几行日志: %v", err)
	}
}

// TestDockerStartServe_OOMKilled 覆盖 OOM 映射（exit=137 + OOMKilled=true）。
func TestDockerStartServe_OOMKilled(t *testing.T) {
	installFakeDockerServe(t)
	hostWorkDir := t.TempDir()
	t.Setenv("RSI_FAKE_DOCKER_STATE", "false|137|true")

	spec := serveTestSpec(hostWorkDir)
	spec.Env.MemLimitMB = 32
	_, err := DockerContainerRuntime{}.StartServe(context.Background(), spec)
	if err == nil {
		t.Fatal("OOM 退出必须返回错误")
	}
	if !strings.Contains(err.Error(), "mem_limit_mb") || !strings.Contains(err.Error(), "32") {
		t.Fatalf("OOM 错误应提示 mem_limit_mb=32 过小: %v", err)
	}
	if !strings.Contains(err.Error(), "OOM") {
		t.Fatalf("OOM 错误应明确写明 OOM: %v", err)
	}
}

// TestDockerStartServe_ReadyTimeout 覆盖就绪超时：抓日志 → 停容器 → 可操作错误。
func TestDockerStartServe_ReadyTimeout(t *testing.T) {
	logPath := installFakeDockerServe(t)
	hostWorkDir := t.TempDir()
	t.Setenv("RSI_FAKE_DOCKER_STATE", "true|0|false")
	t.Setenv("RSI_FAKE_DOCKER_LOGS", `{"status":"starting"}`)
	t.Setenv("RSI_SERVE_READY_TIMEOUT", "300ms")

	spec := serveTestSpec(hostWorkDir)
	spec.readyTimeout = 0 // 让环境变量生效
	_, err := DockerContainerRuntime{}.StartServe(context.Background(), spec)
	if err == nil {
		t.Fatal("就绪超时必须返回错误")
	}
	if !strings.Contains(err.Error(), "未就绪") || !strings.Contains(err.Error(), "container=") {
		t.Fatalf("超时错误体不符（应含「未就绪」与 container=）: %v", err)
	}
	if !strings.Contains(err.Error(), "300ms") {
		t.Fatalf("超时错误应说明生效超时值: %v", err)
	}
	logged := fakeDockerLog(t, logPath)
	if !strings.Contains(logged, "rm -f") {
		t.Fatalf("超时后必须清理容器: %s", logged)
	}
}

// TestDockerStartServe_CancelledByCtx 覆盖 L1：任务 ctx 取消后容器被停掉。
func TestDockerStartServe_CancelledByCtx(t *testing.T) {
	logPath := installFakeDockerServe(t)
	hostWorkDir := t.TempDir()
	t.Setenv("RSI_FAKE_DOCKER_STATE", "true|0|false")
	t.Setenv("RSI_FAKE_DOCKER_LOGS", `{"status":"running"}`)

	ctx, cancel := context.WithCancel(context.Background())
	spec := serveTestSpec(hostWorkDir)
	spec.PublishPort = 0
	spec.readyTimeout = 2 * time.Second
	h, err := DockerContainerRuntime{}.StartServe(ctx, spec)
	if err != nil {
		t.Fatalf("启动应成功: %v", err)
	}
	cancel()
	// L1 watcher 是异步的：等它把 rm -f 落盘。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(fakeDockerLog(t, logPath), "rm -f "+h.Name) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("ctx 取消后应清理容器: %s", fakeDockerLog(t, logPath))
}

// TestDockerStopServe_NoSuchContainerIsSuccess 校验 Stop 幂等（硬约束 8）。
func TestDockerStopServe_NoSuchContainerIsSuccess(t *testing.T) {
	logPath := installFakeDockerServe(t)
	t.Setenv("RSI_FAKE_DOCKER_STOP_OUT", "Error response from daemon: No such container: rsi-serve-gone")
	t.Setenv("RSI_FAKE_DOCKER_RM_OUT", "Error response from daemon: No such container: rsi-serve-gone")

	h := &ContainerHandle{Name: "rsi-serve-gone", done: make(chan struct{})}
	if err := (DockerContainerRuntime{}).StopServe(context.Background(), h, time.Second); err != nil {
		t.Fatalf("容器不存在时 StopServe 必须返回成功（幂等）: %v", err)
	}
	logged := fakeDockerLog(t, logPath)
	if !strings.Contains(logged, "stop -t 1 rsi-serve-gone") || !strings.Contains(logged, "rm -f rsi-serve-gone") {
		t.Fatalf("StopServe 应仍然尝试 stop 与 rm -f: %s", logged)
	}
	// 二次调用同样成功（句柄已 stop）。
	if err := (DockerContainerRuntime{}).StopServe(context.Background(), h, time.Second); err != nil {
		t.Fatalf("重复 StopServe 必须幂等: %v", err)
	}
}

// TestReapServe_DryRunAndDelete 覆盖孤儿回收的两条路径。
func TestReapServe_DryRunAndDelete(t *testing.T) {
	logPath := installFakeDockerServe(t)
	t.Setenv("RSI_FAKE_DOCKER_PS", "abc123|rsi-serve-js-demo-orphan")
	old := strconv.FormatInt(time.Now().Add(-25*time.Hour).Unix(), 10)
	t.Setenv("RSI_FAKE_DOCKER_LABELS", "other-host/1|"+old+"|task-9")

	// DryRun：只返回名单，不删。
	reaped, err := (DockerContainerRuntime{}).ReapServe(context.Background(), ReapOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun 回收不应报错: %v", err)
	}
	if len(reaped) != 1 || reaped[0] != "rsi-serve-js-demo-orphan" {
		t.Fatalf("DryRun 应返回孤儿名单，实际 %v", reaped)
	}
	if strings.Contains(fakeDockerLog(t, logPath), "rm -f abc123") {
		t.Fatalf("DryRun 不允许真正删除: %s", fakeDockerLog(t, logPath))
	}

	// 真删：TTL 超限 + 带 task 过滤。
	reaped, err = (DockerContainerRuntime{}).ReapServe(context.Background(), ReapOptions{TaskID: "task-9"})
	if err != nil {
		t.Fatalf("回收不应报错: %v", err)
	}
	if len(reaped) != 1 || reaped[0] != "rsi-serve-js-demo-orphan" {
		t.Fatalf("应回收该孤儿，实际 %v", reaped)
	}
	logged := fakeDockerLog(t, logPath)
	if !strings.Contains(logged, "rm -f abc123") {
		t.Fatalf("非 DryRun 必须真正删除: %s", logged)
	}
	if !strings.Contains(logged, "label=rsi.managed=rsi") ||
		!strings.Contains(logged, "label=rsi.role=serve") ||
		!strings.Contains(logged, "label=rsi.task=task-9") {
		t.Fatalf("ps 过滤器不符: %s", logged)
	}
}

// TestReapServe_KeepsFreshContainer 校验未超 TTL 的容器不会被误删。
func TestReapServe_KeepsFreshContainer(t *testing.T) {
	logPath := installFakeDockerServe(t)
	t.Setenv("RSI_FAKE_DOCKER_PS", "abc123|rsi-serve-js-demo-fresh")
	now := strconv.FormatInt(time.Now().Unix(), 10)
	t.Setenv("RSI_FAKE_DOCKER_LABELS", "other-host/1|"+now+"|")

	reaped, err := (DockerContainerRuntime{}).ReapServe(context.Background(), ReapOptions{})
	if err != nil {
		t.Fatalf("回收不应报错: %v", err)
	}
	if len(reaped) != 0 {
		t.Fatalf("未超 TTL 的容器不应被回收，实际 %v", reaped)
	}
	if strings.Contains(fakeDockerLog(t, logPath), "rm -f") {
		t.Fatal("未超 TTL 时不允许删除容器")
	}
}

// deadPID 返回一个「确定已经不存在」的 pid（起一个短进程并等它退出）。
//
// 直接写 999999 这类魔法值不严谨：极低概率下它可能恰好被别的进程占用。
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sh", "-c", "true")
	if err := cmd.Start(); err != nil {
		t.Fatalf("起探针进程失败: %v", err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Wait()
	if processAlive(pid) {
		t.Skipf("探针进程 %d 仍被判为存活（pid 已被复用），跳过该用例", pid)
	}
	return pid
}

// TestShouldReapServe_OwnerPidDead 校验「owner pid 不存活」这条判定。
func TestShouldReapServe_OwnerPidDead(t *testing.T) {
	now := time.Now()
	// 本机 hostname + 一个确定已死的 pid → 孤儿（不看 TTL）。
	deadOwner := fmt.Sprintf("%s/%d", currentHostName(), deadPID(t))
	if !shouldReapServe(deadOwner, now, now, serveReapDefaultTTL) {
		t.Fatal("owner pid 不存活时应判定为孤儿")
	}
	// 本机 hostname + 当前进程 pid → 不是孤儿。
	aliveOwner := fmt.Sprintf("%s/%d", currentHostName(), os.Getpid())
	if shouldReapServe(aliveOwner, now, now, serveReapDefaultTTL) {
		t.Fatal("owner 仍在运行时不应判定为孤儿")
	}
	// 没有 created_at 标签的老容器：宁可漏收也不误杀。
	if shouldReapServe("", time.Time{}, now, serveReapDefaultTTL) {
		t.Fatal("缺少 created_at 时不应判定为孤儿")
	}
}

// TestShouldReapServe_OwnerAliveIgnoresTTL 是本轮修正的核心回归：
// owner 进程（本机、存活）对应的容器即使活了 30h 也绝不能回收。
//
// 为什么：一轮优化可持续 2 天，按 TTL 杀活跃 serve 容器会让任务中途失去被测服务。
func TestShouldReapServe_OwnerAliveIgnoresTTL(t *testing.T) {
	now := time.Now()
	owner := fmt.Sprintf("%s/%d", currentHostName(), os.Getpid())
	if shouldReapServe(owner, now.Add(-30*time.Hour), now, serveReapDefaultTTL) {
		t.Fatalf("owner 存活时即使超过 TTL（30h > %s）也绝不能回收", serveReapDefaultTTL)
	}
	// 用一个极小的 TTL 再确认一次：本机能探活时 TTL 完全不参与判定。
	if shouldReapServe(owner, now.Add(-time.Hour), now, time.Second) {
		t.Fatal("owner 存活时 TTL 不应参与判定")
	}
	if serveReapDefaultTTL != 24*time.Hour {
		t.Fatalf("TTL 默认值应为 24h，实际 %s", serveReapDefaultTTL)
	}
}

// TestShouldReapServe_OwnerDeadReapsImmediately 校验 owner 已死 → 立即回收（不看 TTL）。
func TestShouldReapServe_OwnerDeadReapsImmediately(t *testing.T) {
	now := time.Now()
	owner := fmt.Sprintf("%s/%d", currentHostName(), deadPID(t))
	if !shouldReapServe(owner, now, now, serveReapDefaultTTL) {
		t.Fatal("owner pid 已死时应立即判定为孤儿（不能等 TTL）")
	}
}

// TestShouldReapServe_ForeignHostUsesTTL 校验来自其他机器的容器只按 TTL 判定。
func TestShouldReapServe_ForeignHostUsesTTL(t *testing.T) {
	now := time.Now()
	owner := "another-host/1" // 别的机器的平台进程，本机无法探活
	if !shouldReapServe(owner, now.Add(-25*time.Hour), now, serveReapDefaultTTL) {
		t.Fatal("异机 owner 且超过 TTL 应判定为孤儿")
	}
	if shouldReapServe(owner, now.Add(-time.Hour), now, serveReapDefaultTTL) {
		t.Fatal("异机 owner 且未超 TTL 不应判定为孤儿")
	}
	// owner 标签缺失 / 格式非法 → 同样退化为 TTL 判定。
	for _, bad := range []string{"", "no-slash", "host/", "host/abc"} {
		if !shouldReapServe(bad, now.Add(-25*time.Hour), now, serveReapDefaultTTL) {
			t.Fatalf("owner=%q 且超 TTL 时应判定为孤儿", bad)
		}
		if shouldReapServe(bad, now.Add(-time.Hour), now, serveReapDefaultTTL) {
			t.Fatalf("owner=%q 且未超 TTL 时不应判定为孤儿", bad)
		}
	}
}

// ---------- 失败信息映射表 ----------

// TestServeFailureHint 覆盖设计文档 §5 的 6 条映射。
func TestServeFailureHint(t *testing.T) {
	env := &Environment{Kind: EnvDocker, Image: "node:20-alpine", MemLimitMB: 64}

	cases := []struct {
		name  string
		state *ContainerState
		logs  string
		want  string
	}{
		{"exit 0", &ContainerState{ExitCode: 0}, "", "立即以 exit=0 退出"},
		{"oom flag", &ContainerState{ExitCode: 137, OOMKilled: true}, "", "mem_limit_mb=64"},
		{"oom exit only", &ContainerState{ExitCode: 137}, "", "mem_limit_mb=64"},
		{"erofs", &ContainerState{ExitCode: 1}, "write /rsi/work/a: Read-only file system", "RSI_SERVE_MOUNT_RW=1"},
		{"exec format", &ContainerState{ExitCode: 126}, "exec format error", "镜像架构与宿主不一致"},
		{"eaddrinuse", &ContainerState{ExitCode: 1}, "Error: listen EADDRINUSE: address already in use :::8080", "端口已被占用"},
		{"module missing", &ContainerState{ExitCode: 1}, "Error: Cannot find module '/app/index.js'", "相对 work_dir 的路径"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hint := ServeFailureHint(tc.state, tc.logs, env)
			if !strings.Contains(hint, tc.want) {
				t.Fatalf("提示应包含 %q，实际 %q", tc.want, hint)
			}
		})
	}
	if hint := ServeFailureHint(nil, "all good", nil); hint != "" {
		t.Fatalf("无失败特征时应返回空提示，实际 %q", hint)
	}
}

// ---------- local 分支（D-2 回归） ----------

// TestLocalServe_ExitedProcessIsUnhealthy 是 D-2 的回归用例：
// 一个立即退出的 local serve 进程，在 Wait 回收后必须报 UNHEALTHY，
// 绝不能被 Signal(0)（对僵尸返回 nil）骗成 HEALTHY。
func TestLocalServe_ExitedProcessIsUnhealthy(t *testing.T) {
	h, err := StartServe(context.Background(), ServeRequest{
		Key:  "js-demo|/tmp/demo",
		Bin:  "sh",
		Args: []string{"-c", "true"},
		Dir:  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("启动 local serve 失败: %v", err)
	}
	if h.Kind != EnvLocal {
		t.Fatalf("kind 应为 local，实际 %s", h.Kind)
	}
	if h.PID <= 0 {
		t.Fatalf("local 分支应记录 PID，实际 %d", h.PID)
	}
	time.Sleep(200 * time.Millisecond)

	health, detail := CheckServeHealth(context.Background(), h)
	if health != HealthUnhealthy {
		t.Fatalf("已退出进程必须报 UNHEALTHY，实际 %s（%s）", health, detail)
	}
	if !strings.Contains(detail, "退出") {
		t.Fatalf("detail 应说明已退出，实际 %q", detail)
	}
	// Stop 对已退出进程必须幂等。
	if err := StopServe(context.Background(), h, time.Second); err != nil {
		t.Fatalf("Stop 已退出进程应幂等，实际: %v", err)
	}
}

// TestLocalServe_RunningProcessIsHealthy 校验存活 local 进程仍报 HEALTHY（零回归）。
func TestLocalServe_RunningProcessIsHealthy(t *testing.T) {
	h, err := StartServe(context.Background(), ServeRequest{
		Key:  "js-demo|/tmp/demo2",
		Bin:  "sh",
		Args: []string{"-c", "sleep 5"},
		Dir:  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("启动 local serve 失败: %v", err)
	}
	defer func() {
		if serr := StopServe(context.Background(), h, time.Second); serr != nil {
			t.Fatalf("Stop 失败: %v", serr)
		}
	}()
	health, detail := CheckServeHealth(context.Background(), h)
	if health != HealthHealthy {
		t.Fatalf("存活进程应报 HEALTHY，实际 %s（%s）", health, detail)
	}
}

// TestLocalServe_RemoteRejected 校验 remote 环境仍显式拒绝。
func TestLocalServe_RemoteRejected(t *testing.T) {
	_, err := StartServe(context.Background(), ServeRequest{
		Env: &Environment{Kind: EnvRemote, Host: "10.0.0.1"},
		Bin: "sh",
	})
	if !errors.Is(err, ErrRemoteUnsupported) {
		t.Fatalf("remote 应返回 ErrRemoteUnsupported，实际: %v", err)
	}
}

// TestLocalServe_MissingBin 校验缺可执行文件的错误。
func TestLocalServe_MissingBin(t *testing.T) {
	if _, err := StartServe(context.Background(), ServeRequest{Bin: "  "}); err == nil {
		t.Fatal("缺 Bin 必须报错")
	}
}

// ---------- ServeResultData ----------

// TestServeResultData 校验统一字段名（容器模式与 local 模式都可安全取值）。
func TestServeResultData(t *testing.T) {
	local := ServeResultData(&ServeHandle{Kind: EnvLocal, PID: 123, Endpoint: &ServeEndpoint{ContainerPort: 8080, Path: "/healthz"}})
	if local["serve_mode"] != "local" {
		t.Fatalf("serve_mode 应为 local，实际 %v", local["serve_mode"])
	}
	if local["container_port"] != 8080 {
		t.Fatalf("container_port 应为 8080，实际 %v", local["container_port"])
	}
	if local["container_name"] != "" || local["host_port"] != 0 || local["endpoint"] != "" {
		t.Fatalf("local 分支容器字段应留空: %v", local)
	}

	docker := ServeResultData(&ServeHandle{
		Kind:     EnvDocker,
		Endpoint: &ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
		Container: &ContainerHandle{
			Name:     "rsi-serve-js-demo-x",
			ID:       "abc",
			HostPort: 32768,
			Endpoint: "127.0.0.1:32768",
			ReadOnly: true,
		},
	})
	want := map[string]interface{}{
		"serve_mode":     "docker",
		"container_name": "rsi-serve-js-demo-x",
		"container_id":   "abc",
		"host_port":      32768,
		"endpoint":       "127.0.0.1:32768",
		"container_port": 8080,
		"mount_readonly": true,
	}
	for k, v := range want {
		if docker[k] != v {
			t.Fatalf("%s = %v，期望 %v", k, docker[k], v)
		}
	}
	if _, ok := docker["health_detail"]; !ok {
		t.Fatal("必须包含 health_detail 键，便于调用方统一附加探活结论")
	}
	if data := ServeResultData(nil); data["serve_mode"] != "none" {
		t.Fatalf("nil 句柄应返回 serve_mode=none，实际 %v", data["serve_mode"])
	}
}

// TestContainerIDFrom 校验 `docker run -d` 输出的容器 ID 提取。
//
// 回归背景（真机验证发现）：arm64 宿主跑 amd64-only 镜像时，docker 会把
// 「platform does not match」告警写到 stderr，合并输出后首行是告警而不是 ID；
// 若直接取首行，Result.Data["container_id"] 就是那句告警。
func TestContainerIDFrom(t *testing.T) {
	const id = "5b5a04c3447993148b3bbe3916d6135952944f30a0d0bbedd7f2ce62f1027612"
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "纯 ID", in: id + "\n", want: id},
		{name: "带平台告警", in: "WARNING: The requested image's platform (linux/amd64) does not match the detected host platform (linux/arm64/v8) and no specific platform was requested\n" + id + "\n", want: id},
		{name: "短 ID", in: "5b5a04c34479\n", want: "5b5a04c34479"},
		{name: "空输出", in: "", want: ""},
		{name: "非 ID 首行且无告警前缀", in: "some note\nabc\n", want: "some note"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := containerIDFrom(c.in); got != c.want {
				t.Fatalf("containerIDFrom(%q) = %q，期望 %q", c.in, got, c.want)
			}
		})
	}
}

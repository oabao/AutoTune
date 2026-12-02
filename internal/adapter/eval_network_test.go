package adapter

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 本文件覆盖 T01 的「任务专属压测网络 + 目标地址解析 + 压测窗口执行器」：
//   - 网络命名规则（含非法字符归一、空 taskID → default、按任务隔离 C10-4）；
//   - EnsureEvalNetwork 幂等（inspect 成功不 create）、并发创建竞态、错误映射；
//   - ReapEvalNetworks 三条判定（前缀 + 无容器连接 + 超 TTL）；
//   - ResolveLoadTarget 五种组合（含两种拒绝路径与 Mode 取值）；
//   - RunLoadWindow 的正常解析 / 占位符替换 / 协议缺失 / JSON 非法 / 非零退出；
//   - NetworkOverride 渲染（只换 --network，端口发布不变量 C10-1 不受影响）。
//
// 手法与 container_test.go 一致：RSI_DOCKER_BIN 指向假 docker 脚本，脚本把 argv
// 追加到 RSI_FAKE_DOCKER_LOG，并按 RSI_FAKE_NET_* 输出桩数据；执行链路全是真的。

// fakeEvalDockerScript 是压测网络用的假 docker：只实现 network 子命令 + run 桩。
//
// 网络巡检结果按名字从 RSI_FAKE_NET_DIR/<name> 读取（测试按需铺文件），
// 便于同一用例内让不同网络返回不同的「连接容器数 | 创建时刻」。
const fakeEvalDockerScript = `#!/bin/sh
log="${RSI_FAKE_DOCKER_LOG}"
if [ -n "$log" ]; then
  printf '%s\n' "$*" >> "$log"
fi
sub="$1"
shift
case "$sub" in
  network)
    action="$1"
    shift
    case "$action" in
      inspect)
        name=""
        while [ $# -gt 0 ]; do
          case "$1" in
            -f)
              shift 2
              ;;
            *)
              name="$1"
              shift
              ;;
          esac
        done
        if [ -n "${RSI_FAKE_NET_DIR}" ] && [ -f "${RSI_FAKE_NET_DIR}/${name}" ]; then
          cat "${RSI_FAKE_NET_DIR}/${name}"
          exit 0
        fi
        printf '%s\n' "Error: No such network: ${name}" >&2
        exit 1
        ;;
      create)
        if [ -n "${RSI_FAKE_NET_CREATE_ERR}" ]; then
          printf '%s\n' "${RSI_FAKE_NET_CREATE_ERR}" >&2
          exit 1
        fi
        printf '%s\n' "${1:-created}"
        ;;
      rm)
        if [ -n "${RSI_FAKE_NET_RM_ERR}" ]; then
          printf '%s\n' "${RSI_FAKE_NET_RM_ERR}" >&2
          exit 1
        fi
        printf '%s\n' "${1:-removed}"
        ;;
      ls)
        if [ -n "${RSI_FAKE_NET_LS}" ]; then
          printf '%s\n' "${RSI_FAKE_NET_LS}"
        fi
        ;;
    esac
    ;;
  run)
    if [ -n "${RSI_FAKE_DOCKER_RUN_ERR}" ]; then
      printf '%s\n' "${RSI_FAKE_DOCKER_RUN_ERR}" >&2
      exit 125
    fi
    printf '%s\n' "${RSI_FAKE_DOCKER_RUN_ID:-0123456789abcdef0123456789abcdef}"
    ;;
esac
exit 0
`

// installFakeEvalDocker 安装假 docker 并返回 (参数日志路径, 网络状态目录)。
func installFakeEvalDocker(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "docker")
	if err := os.WriteFile(script, []byte(fakeEvalDockerScript), 0o755); err != nil {
		t.Fatalf("写入假 docker 脚本失败: %v", err)
	}
	logPath := filepath.Join(dir, "docker-args.log")
	netDir := filepath.Join(dir, "net")
	if err := os.MkdirAll(netDir, 0o755); err != nil {
		t.Fatalf("创建网络状态目录失败: %v", err)
	}
	t.Setenv("RSI_DOCKER_BIN", script)
	t.Setenv("RSI_FAKE_DOCKER_LOG", logPath)
	t.Setenv("RSI_FAKE_NET_DIR", netDir)
	return logPath, netDir
}

// dockerCallLog 返回假 docker 收到的全部调用（每行一次调用，argv 以空格连接）。
func dockerCallLog(t *testing.T, logPath string) []string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读取假 docker 日志失败: %v", err)
	}
	return nonEmptyLines(string(data))
}

// callsContaining 返回包含给定子串的调用行。
func callsContaining(t *testing.T, logPath, sub string) []string {
	t.Helper()
	matched := make([]string, 0, 2)
	for _, line := range dockerCallLog(t, logPath) {
		if strings.Contains(line, sub) {
			matched = append(matched, line)
		}
	}
	return matched
}

// writeNetworkState 铺一个网络的巡检结果（`<连接容器数>|<创建时刻>`）。
func writeNetworkState(t *testing.T, netDir, name, state string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(netDir, name), []byte(state+"\n"), 0o644); err != nil {
		t.Fatalf("写入网络状态失败: %v", err)
	}
}

// TestEvalNetworkName 覆盖命名规则：前 12 位截断、非法字符归一、空 → default。
func TestEvalNetworkName(t *testing.T) {
	cases := []struct {
		taskID string
		want   string
		why    string
	}{
		{taskID: "", want: "rsi-eval-default", why: "空 taskID 必须得到合法网络名"},
		{taskID: "   ", want: "rsi-eval-default", why: "全空白等价于空"},
		{taskID: "task-abc", want: "rsi-eval-task-abc", why: "普通 ID 原样保留"},
		{taskID: "task_abc.1", want: "rsi-eval-task_abc.1", why: "下划线与点号是合法字符"},
		{taskID: "abc123456789xyz", want: "rsi-eval-abc123456789", why: "只取前 12 个字符"},
		{taskID: "中文任务一二三四五六七八九十", want: "rsi-eval-default", why: "全是非法字符时回落 default（按字符截断，不切出半个 UTF-8 字符）"},
		{taskID: "中文任务ID01", want: "rsi-eval-id01", why: "非法字符逐个替换为 '-'，首尾的 '-' 必须去掉"},
		{taskID: "  /leading ", want: "rsi-eval-leading", why: "首尾的 '-' 必须去掉（网络名首字符必须是字母数字）"},
		{taskID: "UPPER", want: "rsi-eval-upper", why: "统一小写"},
	}
	for _, tc := range cases {
		if got := evalNetworkName(tc.taskID); got != tc.want {
			t.Fatalf("evalNetworkName(%q) = %q，期望 %q（%s）", tc.taskID, got, tc.want, tc.why)
		}
	}
}

// TestEnsureEvalNetworkIsTaskScoped 是不变量 C10-4 的断言：
// 不同任务必须得到不同网络名，否则并发任务的压测客户端会互相解析到对方的 serve。
func TestEnsureEvalNetworkIsTaskScoped(t *testing.T) {
	installFakeEvalDocker(t)
	first, err := EnsureEvalNetwork(context.Background(), "task-one")
	if err != nil {
		t.Fatalf("创建网络失败: %v", err)
	}
	second, err := EnsureEvalNetwork(context.Background(), "task-two")
	if err != nil {
		t.Fatalf("创建网络失败: %v", err)
	}
	if first.Name == second.Name {
		t.Fatalf("不同任务必须使用不同网络名，实际都是 %q", first.Name)
	}
	if !strings.HasPrefix(first.Name, evalNetworkPrefix) {
		t.Fatalf("网络名必须以 %s 开头（回收按前缀过滤），实际: %q", evalNetworkPrefix, first.Name)
	}
}

// TestEnsureEvalNetworkIdempotent 校验「inspect 成功即返回，不再 create」。
func TestEnsureEvalNetworkIdempotent(t *testing.T) {
	logPath, netDir := installFakeEvalDocker(t)
	writeNetworkState(t, netDir, "rsi-eval-task-abc", "0|2024-01-01T00:00:00Z")

	network, err := EnsureEvalNetwork(context.Background(), "task-abc")
	if err != nil {
		t.Fatalf("网络已存在时应直接返回，实际错误: %v", err)
	}
	if network.Name != "rsi-eval-task-abc" {
		t.Fatalf("网络名不符: %q", network.Name)
	}
	if creates := callsContaining(t, logPath, "network create"); len(creates) != 0 {
		t.Fatalf("网络已存在时不应再 create，实际调用: %v", creates)
	}
	if inspects := callsContaining(t, logPath, "network inspect"); len(inspects) != 1 {
		t.Fatalf("应只 inspect 一次，实际: %v", inspects)
	}
}

// TestEnsureEvalNetworkCreatesWhenMissing 校验 inspect 失败后才 create。
func TestEnsureEvalNetworkCreatesWhenMissing(t *testing.T) {
	logPath, _ := installFakeEvalDocker(t)
	network, err := EnsureEvalNetwork(context.Background(), "task-new")
	if err != nil {
		t.Fatalf("创建应成功，实际错误: %v", err)
	}
	if network.Name != "rsi-eval-task-new" {
		t.Fatalf("网络名不符: %q", network.Name)
	}
	creates := callsContaining(t, logPath, "network create rsi-eval-task-new")
	if len(creates) != 1 {
		t.Fatalf("应 create 一次同名网络，实际: %v", suggestsCalls(t, logPath))
	}
}

// TestEnsureEvalNetworkToleratesConcurrentCreate 校验并发创建的竞态：
// 另一个协程刚建好同名网络（already exists）应视为成功，而不是把候选跳过。
func TestEnsureEvalNetworkToleratesConcurrentCreate(t *testing.T) {
	installFakeEvalDocker(t)
	t.Setenv("RSI_FAKE_NET_CREATE_ERR", "Error response from daemon: network with name rsi-eval-task-race already exists")
	if _, err := EnsureEvalNetwork(context.Background(), "task-race"); err != nil {
		t.Fatalf("already exists 应视为成功，实际错误: %v", err)
	}
}

// TestEnsureEvalNetworkReportsCreateFailure 校验创建失败时给出可操作错误。
func TestEnsureEvalNetworkReportsCreateFailure(t *testing.T) {
	installFakeEvalDocker(t)
	t.Setenv("RSI_FAKE_NET_CREATE_ERR", "Error response from daemon: invalid name")
	_, err := EnsureEvalNetwork(context.Background(), "task-bad")
	if err == nil {
		t.Fatalf("创建失败应返回错误")
	}
	if !strings.Contains(err.Error(), "rsi-eval-task-bad") {
		t.Fatalf("错误信息应带网络名，便于排障，实际: %v", err)
	}
}

// TestEvalNetworkRemove 校验删除的 best effort 语义（网络已不存在视为成功）。
func TestEvalNetworkRemove(t *testing.T) {
	installFakeEvalDocker(t)
	network := &EvalNetwork{Name: "rsi-eval-task-rm"}
	if err := network.Remove(context.Background()); err != nil {
		t.Fatalf("删除应成功，实际错误: %v", err)
	}

	t.Setenv("RSI_FAKE_NET_RM_ERR", "Error response from daemon: network rsi-eval-task-rm not found")
	if err := network.Remove(context.Background()); err != nil {
		t.Fatalf("网络已不存在应视为成功，实际错误: %v", err)
	}

	t.Setenv("RSI_FAKE_NET_RM_ERR", "Error response from daemon: network has active endpoints")
	if err := network.Remove(context.Background()); err == nil {
		t.Fatalf("仍有容器连接时应返回错误供上层记 warn")
	}

	var nilNetwork *EvalNetwork
	if err := nilNetwork.Remove(context.Background()); err != nil {
		t.Fatalf("nil 网络应无操作返回 nil，实际: %v", err)
	}
	if err := (&EvalNetwork{}).Remove(context.Background()); err != nil {
		t.Fatalf("空名字应无操作返回 nil，实际: %v", err)
	}
}

// TestReapEvalNetworks 校验三条判定同时满足才回收。
func TestReapEvalNetworks(t *testing.T) {
	logPath, netDir := installFakeEvalDocker(t)
	old := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339Nano)
	fresh := time.Now().UTC().Format(time.RFC3339Nano)

	t.Setenv("RSI_FAKE_NET_LS", strings.Join([]string{
		"rsi-eval-old-idle",   // 无连接 + 超 TTL → 回收
		"rsi-eval-old-busy",   // 有连接 → 保留
		"rsi-eval-fresh-idle", // 无连接 + 未超 TTL → 保留
		"rsi-eval-no-clock",   // 创建时刻读不到 → 保留（保守）
		"other-network",       // 前缀不匹配 → 保留
	}, "\n"))
	writeNetworkState(t, netDir, "rsi-eval-old-idle", "0|"+old)
	writeNetworkState(t, netDir, "rsi-eval-old-busy", "2|"+old)
	writeNetworkState(t, netDir, "rsi-eval-fresh-idle", "0|"+fresh)
	writeNetworkState(t, netDir, "rsi-eval-no-clock", "0|")
	writeNetworkState(t, netDir, "other-network", "0|"+old)

	reaped, err := ReapEvalNetworks(context.Background(), 24*time.Hour)
	if err != nil {
		t.Fatalf("回收应成功，实际错误: %v", err)
	}
	if len(reaped) != 1 || reaped[0] != "rsi-eval-old-idle" {
		t.Fatalf("只应回收 rsi-eval-old-idle，实际: %v", reaped)
	}
	for _, keep := range []string{"rsi-eval-old-busy", "rsi-eval-fresh-idle", "rsi-eval-no-clock", "other-network"} {
		if rms := callsContaining(t, logPath, "network rm "+keep); len(rms) != 0 {
			t.Fatalf("%s 不应被删除，实际调用: %v", keep, rms)
		}
	}
}

// TestReapEvalNetworksDefaultsTTL 校验 ttl<=0 时使用默认 TTL（而不是把所有网络都删掉）。
func TestReapEvalNetworksDefaultsTTL(t *testing.T) {
	_, netDir := installFakeEvalDocker(t)
	t.Setenv("RSI_FAKE_NET_LS", "rsi-eval-recent")
	writeNetworkState(t, netDir, "rsi-eval-recent", "0|"+time.Now().UTC().Format(time.RFC3339Nano))
	reaped, err := ReapEvalNetworks(context.Background(), 0)
	if err != nil {
		t.Fatalf("回收应成功，实际错误: %v", err)
	}
	if len(reaped) != 0 {
		t.Fatalf("未超默认 TTL 的网络不应回收，实际: %v", reaped)
	}
}

// suggestsCalls 在断言失败时把假 docker 收到的调用拼进错误信息（排障用）。
func suggestsCalls(t *testing.T, logPath string) string {
	t.Helper()
	return strings.Join(dockerCallLog(t, logPath), " | ")
}

// TestResolveLoadTarget 覆盖五种组合（含两条拒绝路径）与 Mode 取值。
func TestResolveLoadTarget(t *testing.T) {
	dockerServe := &ServeHandle{
		Kind:     EnvDocker,
		Endpoint: &ServeEndpoint{ContainerPort: 8080, Path: "/"},
		Container: &ContainerHandle{
			Name:     "rsi-serve-js-4f2a1c8e",
			HostPort: 32796,
			Endpoint: "127.0.0.1:32796",
		},
	}
	localServe := &ServeHandle{
		Kind:     EnvLocal,
		Endpoint: &ServeEndpoint{ContainerPort: 8080, Path: "/"},
	}
	dockerClient := &Environment{Kind: EnvDocker, Image: "alpine:3"}

	cases := []struct {
		name       string
		handle     *ServeHandle
		client     *Environment
		wantURL    string
		wantMode   string
		wantErrSub string
	}{
		{
			name:     "client 本机 + serve 容器 → 宿主 loopback",
			handle:   dockerServe,
			client:   nil,
			wantURL:  "http://127.0.0.1:32796",
			wantMode: LoadTargetModeLocalLoopback,
		},
		{
			name:     "client local + serve 容器 → 宿主 loopback",
			handle:   dockerServe,
			client:   &Environment{Kind: EnvLocal},
			wantURL:  "http://127.0.0.1:32796",
			wantMode: LoadTargetModeLocalLoopback,
		},
		{
			name:     "client 本机 + serve 本机 → 宿主 loopback",
			handle:   localServe,
			client:   nil,
			wantURL:  "http://127.0.0.1:8080",
			wantMode: LoadTargetModeLocalLoopback,
		},
		{
			name:     "client 容器 + serve 容器 → 同网络按容器名直达",
			handle:   dockerServe,
			client:   dockerClient,
			wantURL:  "http://rsi-serve-js-4f2a1c8e:8080",
			wantMode: LoadTargetModeDockerNetwork,
		},
		{
			name:       "client 容器 + serve 本机 → 拒绝（容器内无宿主 loopback）",
			handle:     localServe,
			client:     dockerClient,
			wantErrSub: "请把客户端环境也设为 local，或把被测程序放进容器",
		},
		{
			name:       "serve 为 remote → 拒绝",
			handle:     &ServeHandle{Kind: EnvRemote, Endpoint: &ServeEndpoint{ContainerPort: 8080}},
			client:     nil,
			wantErrSub: "remote",
		},
		{
			name:       "client 为 remote → 拒绝",
			handle:     localServe,
			client:     &Environment{Kind: EnvRemote},
			wantErrSub: "remote",
		},
		{
			name:       "serve 容器未发布宿主端口 → 拒绝",
			handle:     &ServeHandle{Kind: EnvDocker, Endpoint: &ServeEndpoint{ContainerPort: 8080}, Container: &ContainerHandle{Name: "x"}},
			client:     nil,
			wantErrSub: "尚未发布宿主端口",
		},
		{
			name:       "serve 未声明端口 → 拒绝",
			handle:     &ServeHandle{Kind: EnvLocal},
			client:     nil,
			wantErrSub: "未声明端口",
		},
		{
			name:       "句柄为空 → 拒绝",
			handle:     nil,
			client:     nil,
			wantErrSub: "serve 句柄为空",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveLoadTarget(tc.handle, tc.client)
			if tc.wantErrSub != "" {
				if err == nil {
					t.Fatalf("应返回错误，实际得到 %+v", got)
				}
				if !strings.Contains(err.Error(), tc.wantErrSub) {
					t.Fatalf("错误信息应包含 %q，实际: %v", tc.wantErrSub, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("应解析成功，实际错误: %v", err)
			}
			if got.BaseURL != tc.wantURL {
				t.Fatalf("BaseURL = %q，期望 %q", got.BaseURL, tc.wantURL)
			}
			if got.Mode != tc.wantMode {
				t.Fatalf("Mode = %q，期望 %q", got.Mode, tc.wantMode)
			}
			if got.Port <= 0 || got.Host == "" {
				t.Fatalf("Host / Port 必须拆开供非 HTTP 协议使用，实际: %+v", got)
			}
		})
	}
}

// TestResolveLoadTargetRemoteSentinel 校验 remote 走既有哨兵错误（便于上层统一判定）。
func TestResolveLoadTargetRemoteSentinel(t *testing.T) {
	_, err := ResolveLoadTarget(&ServeHandle{Kind: EnvRemote}, nil)
	if !errors.Is(err, ErrRemoteUnsupported) {
		t.Fatalf("remote 应返回 ErrRemoteUnsupported，实际: %v", err)
	}
	_, err = ResolveLoadTarget(&ServeHandle{Kind: EnvLocal, Endpoint: &ServeEndpoint{ContainerPort: 1}}, &Environment{Kind: EnvRemote})
	if !errors.Is(err, ErrRemoteUnsupported) {
		t.Fatalf("client remote 应返回 ErrRemoteUnsupported，实际: %v", err)
	}
}

// writeFakeLoadgen 写入一个假压测客户端脚本，注入 RSI_LOADGEN_BIN。
//
// 同时把 RSI_LOADGEN_DIR 指向一个空目录：否则产物选择器会搜索 CWD 上层，命中仓库里
// 真实的 bin/rsi-loadgen-*，让用例变成「真跑内置压测器 10 秒」——慢且与仓库状态耦合。
func writeFakeLoadgen(t *testing.T, body string) string {
	t.Helper()
	t.Setenv(LoadgenDirEnv, t.TempDir())
	dir := t.TempDir()
	script := filepath.Join(dir, "rsi-loadgen")
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("写入假压测客户端失败: %v", err)
	}
	t.Setenv("RSI_LOADGEN_BIN", script)
	return script
}

// TestRunLoadWindow_Success 校验占位符替换 + 只认最后一行的解析。
func TestRunLoadWindow_Success(t *testing.T) {
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "loadgen-args.log")
	writeFakeLoadgen(t, `#!/bin/sh
printf '%s\n' "$*" > "`+argsLog+`"
printf '%s\n' 'loadgen: warming up'
printf '%s\n' 'RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":1,"requests":1,"throughput":1,"latency_ms":{"mean":99}}'
printf '%s\n' 'RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":8,"requests":800,"errors":4,"throughput":100,"error_rate":0.005,"latency_ms":{"mean":1.5,"p99":9.5},"extra":{"cpu_seconds":0.5}}'
`)

	report, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		WorkDir: dir,
		Plan:    &LoadPlan{Command: "{{loadgen}} -url {{target}} -duration 8", Protocol: LoadProtocolV1},
		Target:  LoadTarget{BaseURL: "http://127.0.0.1:32768", Host: "127.0.0.1", Port: 32768, Mode: LoadTargetModeLocalLoopback},
	})
	if err != nil {
		t.Fatalf("窗口执行应成功，实际错误: %v", err)
	}
	if report.Requests != 800 || report.WindowSeconds != 8 {
		t.Fatalf("应取最后一行的载荷，实际: %+v", report)
	}

	args, readErr := os.ReadFile(argsLog)
	if readErr != nil {
		t.Fatalf("读取参数日志失败: %v", readErr)
	}
	line := strings.TrimSpace(string(args))
	if !strings.Contains(line, "-url http://127.0.0.1:32768") {
		t.Fatalf("{{target}} 应替换为 Target.BaseURL，实际参数: %q", line)
	}
	if strings.Contains(line, LoadPlaceholderLoadgen) || strings.Contains(line, LoadPlaceholderTarget) {
		t.Fatalf("占位符必须全部替换，实际参数: %q", line)
	}
}

// TestRunLoadWindow_ProtocolFailures 覆盖协议缺失 / JSON 非法 / 非零退出。
func TestRunLoadWindow_ProtocolFailures(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantSub string
	}{
		{
			name: "缺少结果行",
			body: `#!/bin/sh
printf '%s\n' 'loadgen: connection refused'
`,
			wantSub: LoadResultPrefix,
		},
		{
			name: "JSON 非法",
			body: `#!/bin/sh
printf '%s\n' 'RSI_LOAD_RESULT:{oops'
`,
			wantSub: "JSON 解析失败",
		},
		{
			name: "非零退出",
			body: `#!/bin/sh
printf '%s\n' 'RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":8,"requests":10}'
exit 3
`,
			wantSub: "exit=3",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFakeLoadgen(t, tc.body)
			_, err := RunLoadWindow(context.Background(), LoadWindowRequest{
				WorkDir: dir,
				Plan:    &LoadPlan{Command: "{{loadgen}} -url {{target}}", Protocol: LoadProtocolV1},
				Target:  LoadTarget{BaseURL: "http://127.0.0.1:1"},
			})
			if err == nil {
				t.Fatalf("应返回错误")
			}
			if !errors.Is(err, ErrLoadProtocol) {
				t.Fatalf("应返回 ErrLoadProtocol（便于上层判「窗口失败」而不是基础设施故障），实际: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("错误信息应包含 %q，实际: %v", tc.wantSub, err)
			}
		})
	}
}

// TestRunLoadWindow_RequiresPlan 校验缺少计划/命令时给出协议层错误。
func TestRunLoadWindow_RequiresPlan(t *testing.T) {
	if _, err := RunLoadWindow(context.Background(), LoadWindowRequest{}); !errors.Is(err, ErrLoadProtocol) {
		t.Fatalf("缺少计划应返回 ErrLoadProtocol，实际: %v", err)
	}
	if _, err := RunLoadWindow(context.Background(), LoadWindowRequest{Plan: &LoadPlan{}}); !errors.Is(err, ErrLoadProtocol) {
		t.Fatalf("缺少命令应返回 ErrLoadProtocol，实际: %v", err)
	}
}

// TestRunLoadWindow_DockerNetworkOverride 校验客户端容器加入任务专属网络的渲染，
// 并断言不出现 `-p`（一次性执行不发布端口，端口发布只属于 serve 容器）。
func TestRunLoadWindow_DockerNetworkOverride(t *testing.T) {
	logPath, _ := installFakeEvalDocker(t)
	t.Setenv(LoadgenDirEnv, t.TempDir()) // 隔离真实产物，本用例只测网络覆盖
	dir := t.TempDir()
	clientEnv := &Environment{Kind: EnvDocker, Image: "alpine:3", WorkDir: "/rsi/work"}

	// 客户端容器内的 loadgen 用裸名（镜像自带），命令里不引入宿主路径。
	_, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		Env:             clientEnv,
		WorkDir:         dir,
		Plan:            &LoadPlan{Command: "rsi-loadgen -url {{target}}", Protocol: LoadProtocolV1, Timeout: 5 * time.Second},
		Target:          LoadTarget{BaseURL: "http://rsi-serve-js-x:8080", Host: "rsi-serve-js-x", Port: 8080, Mode: LoadTargetModeDockerNetwork},
		NetworkOverride: "rsi-eval-task-abc",
	})
	// 假 docker 的 run 分支只输出容器 ID（没有协议行）→ 必然协议失败，本用例只关心参数拼装。
	if err == nil || !errors.Is(err, ErrLoadProtocol) {
		t.Fatalf("假 docker 不输出协议行，应得到 ErrLoadProtocol，实际: %v", err)
	}
	runs := callsContaining(t, logPath, "run --rm")
	if len(runs) != 1 {
		t.Fatalf("应只发起一次 docker run，实际: %v", suggestsCalls(t, logPath))
	}
	if !strings.Contains(runs[0], "--network rsi-eval-task-abc") {
		t.Fatalf("docker run 必须带任务专属网络，实际: %s", runs[0])
	}
	if strings.Contains(runs[0], "--network bridge") {
		t.Fatalf("NetworkOverride 应替换而不是并存于 Env.Network，实际: %s", runs[0])
	}
	if strings.Contains(runs[0], " -p ") {
		t.Fatalf("压测客户端不应发布端口，实际: %s", runs[0])
	}
	if !strings.Contains(runs[0], "http://rsi-serve-js-x:8080") {
		t.Fatalf("{{target}} 应替换为容器名地址，实际: %s", runs[0])
	}
}

// TestServeContainerNetworkOverrideKeepsLoopbackPublish 是不变量 C10-1 的断言：
// 注入评测网络后，`-p 127.0.0.1::<cport>` 必须仍然存在（就绪门禁 L2 唯一依赖它）。
func TestServeContainerNetworkOverrideKeepsLoopbackPublish(t *testing.T) {
	spec := serveTestSpec(t.TempDir())
	spec.name = "rsi-serve-js-demo-deadbeef"
	spec.NetworkOverride = "rsi-eval-task-abc"
	args := dockerServeArgs(spec, "/rsi/work")
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--network rsi-eval-task-abc") {
		t.Fatalf("serve 容器必须加入任务专属网络，实际: %s", joined)
	}
	if !strings.Contains(joined, "-p 127.0.0.1::8080") {
		t.Fatalf("端口发布不得因网络覆盖而省略（C10-1），实际: %s", joined)
	}
	if strings.Contains(joined, "--network bridge") {
		t.Fatalf("网络覆盖应替换默认 bridge，实际: %s", joined)
	}
	// 未声明覆盖时行为与既有用例逐字节一致。
	spec.NetworkOverride = ""
	plain := strings.Join(dockerServeArgs(spec, "/rsi/work"), " ")
	if !strings.Contains(plain, "--network bridge") {
		t.Fatalf("无覆盖时应回落到 bridge，实际: %s", plain)
	}
}

// TestValidateServeContainerSpecNetworkOverride 校验网络覆盖同样受 host / container: 禁令约束。
func TestValidateServeContainerSpecNetworkOverride(t *testing.T) {
	base := ServeContainerSpec{
		Env:     serveTestEnv(),
		Command: "./run",
	}
	for _, forbidden := range []string{"host", "container:other", "HOST"} {
		spec := base
		spec.NetworkOverride = forbidden
		if err := validateServeContainerSpec(spec); err == nil {
			t.Fatalf("NetworkOverride=%q 应被拒绝（与 Env.Network 同等受限）", forbidden)
		}
	}
	allowed := base
	allowed.NetworkOverride = "rsi-eval-task-abc"
	if err := validateServeContainerSpec(allowed); err != nil {
		t.Fatalf("合法网络覆盖应通过，实际: %v", err)
	}
}

// TestParseDockerTimestamp 校验 docker 时间戳解析（RFC3339 带纳秒 + unix 秒）。
func TestParseDockerTimestamp(t *testing.T) {
	parsed := parseDockerTimestamp("2024-06-01T10:00:00.123456789Z")
	if parsed.IsZero() || parsed.Year() != 2024 {
		t.Fatalf("RFC3339Nano 应解析成功，实际: %v", parsed)
	}
	if got := parseDockerTimestamp("1700000000"); got.Unix() != 1700000000 {
		t.Fatalf("unix 秒应解析成功，实际: %v", got)
	}
	if got := parseDockerTimestamp("not-a-time"); !got.IsZero() {
		t.Fatalf("无法解析应返回零值（保守不删），实际: %v", got)
	}
	if got := parseDockerTimestamp(""); !got.IsZero() {
		t.Fatalf("空串应返回零值，实际: %v", got)
	}
}

// ---------- serve 租约（serve_lease.go） ----------
//
// 租约与压测网络同属「单候选评测的进程内基础设施」，因此用例放在本文件，
// 不额外新建 serve_lease_test.go（T01 的文件清单是固定的）。

// TestAcquireServeLease_RejectsSecondAcquire 校验同 key 二次获取失败（跳过候选的依据）。
func TestAcquireServeLease_RejectsSecondAcquire(t *testing.T) {
	key := ServeLeaseKey("js-demo", t.TempDir())
	release, err := AcquireServeLease(key)
	if err != nil {
		t.Fatalf("首次获取应成功，实际错误: %v", err)
	}
	defer release()

	second, err := AcquireServeLease(key)
	if err == nil {
		second() // 理论上不会发生；保险起见释放掉，避免污染后续用例
		t.Fatalf("同一键二次获取应失败")
	}
	if !errors.Is(err, ErrServeLeaseHeld) {
		t.Fatalf("应返回 ErrServeLeaseHeld（调用方据此失败并跳过候选），实际: %v", err)
	}
	if !strings.Contains(err.Error(), "跳过") {
		t.Fatalf("错误信息应说明「跳过以免测到别人的实例」，实际: %v", err)
	}
}

// TestAcquireServeLease_DifferentKeysParallel 校验不同键互不阻塞。
func TestAcquireServeLease_DifferentKeysParallel(t *testing.T) {
	dir := t.TempDir()
	first, err := AcquireServeLease(ServeLeaseKey("js-demo", dir))
	if err != nil {
		t.Fatalf("获取失败: %v", err)
	}
	defer first()

	other, err := AcquireServeLease(ServeLeaseKey("js-demo", dir+"/worktree-2"))
	if err != nil {
		t.Fatalf("不同 workDir 应可并行获取，实际错误: %v", err)
	}
	other()

	anotherProgram, err := AcquireServeLease(ServeLeaseKey("php-demo", dir))
	if err != nil {
		t.Fatalf("不同程序应可并行获取，实际错误: %v", err)
	}
	anotherProgram()
}

// TestAcquireServeLease_ReleaseIsIdempotentAndReusable 校验释放幂等且可重新获取。
func TestAcquireServeLease_ReleaseIsIdempotentAndReusable(t *testing.T) {
	key := ServeLeaseKey("js-demo", t.TempDir())
	before := serveLeaseCount()
	release, err := AcquireServeLease(key)
	if err != nil {
		t.Fatalf("获取失败: %v", err)
	}
	if got := serveLeaseCount(); got != before+1 {
		t.Fatalf("获取后租约数应 +1，实际: %d（之前 %d）", got, before)
	}
	release()
	release() // 幂等：重复释放不得 panic，也不得误删别人的租约
	if got := serveLeaseCount(); got != before {
		t.Fatalf("重复释放后租约数应回到 %d，实际: %d", before, got)
	}

	again, err := AcquireServeLease(key)
	if err != nil {
		t.Fatalf("释放后应可重新获取，实际错误: %v", err)
	}
	again()
}

// TestAcquireServeLease_RejectsEmptyKey 校验空键被拒绝（否则互斥保护形同虚设）。
func TestAcquireServeLease_RejectsEmptyKey(t *testing.T) {
	if _, err := AcquireServeLease("   "); err == nil {
		t.Fatalf("空键应返回错误")
	}
}

// TestServeLeaseKey 校验键的构造语义（programID|abs(workDir)）。
func TestServeLeaseKey(t *testing.T) {
	dir := t.TempDir()
	key := ServeLeaseKey(" js-demo ", dir)
	if !strings.HasPrefix(key, "js-demo|") {
		t.Fatalf("键应以 programID| 开头，实际: %q", key)
	}
	if !strings.HasSuffix(key, dir) && !filepath.IsAbs(strings.SplitN(key, "|", 2)[1]) {
		t.Fatalf("键的第二段应是绝对路径，实际: %q", key)
	}
	relative := ServeLeaseKey("js-demo", "relative-dir")
	absolute := ServeLeaseKey("js-demo", "./relative-dir")
	if relative != absolute {
		t.Fatalf("相对路径应归一为同一键，实际: %q vs %q", relative, absolute)
	}
}

// TestRunLoadWindow_ExitCodeNonZeroKeepsClientError 校验 T04 的退出码契约：
// exit=1/2 时 stdout 里仍有合法协议行，错误信息必须带上客户端自报的 error，
// 而不是只留一句「exit code 1」（那是唯一可操作的线索）。
func TestRunLoadWindow_ExitCodeNonZeroKeepsClientError(t *testing.T) {
	dir := t.TempDir()
	writeFakeLoadgen(t, `#!/bin/sh
printf '%s\n' 'RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":10,"requests":0,"errors":0,"throughput":0,"error_rate":1,"latency_ms":{},"error":"dial tcp 127.0.0.1:32796: connect: connection refused"}'
exit 1
`)
	_, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		WorkDir: dir,
		Plan:    &LoadPlan{Command: "{{loadgen}} -url {{target}} -duration 10", Protocol: LoadProtocolV1},
		Target:  LoadTarget{BaseURL: "http://127.0.0.1:32796"},
	})
	if err == nil {
		t.Fatalf("exit=1 应返回错误")
	}
	if !errors.Is(err, ErrLoadProtocol) {
		t.Fatalf("应仍是 ErrLoadProtocol（窗口失败而非基础设施故障），实际: %v", err)
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("错误信息必须带上客户端自报的 error，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "exit=1") {
		t.Fatalf("错误信息应保留退出码，实际: %v", err)
	}
}

// TestRunLoadWindow_SkipsLoadgenResolveWithoutPlaceholder 校验 F-补5 的降级路径：
// 命令里没有 {{loadgen}}（Adapter 自带命令）时**不得**调用产物选择器，
// 否则「本平台没有产物」会误杀本来能跑的窗口。
func TestRunLoadWindow_SkipsLoadgenResolveWithoutPlaceholder(t *testing.T) {
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "own-args.log")
	script := filepath.Join(dir, "own-loadgen")
	if err := os.WriteFile(script, []byte(`#!/bin/sh
printf '%s\n' "$*" > "`+argsLog+`"
printf '%s\n' 'RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":10,"requests":5,"errors":0,"throughput":0.5,"error_rate":0,"latency_ms":{"mean":2}}'
`), 0o755); err != nil {
		t.Fatalf("写入自带压测器失败: %v", err)
	}

	// 注入「无产物」的选择器：本用例证明它根本不会被调用。
	restore := loadgenCommandResolver
	loadgenCommandResolver = func(*Environment, string) (*loadgenResolution, error) {
		return nil, errors.New("本平台没有可用的压测器产物（模拟没有 darwin_amd64）")
	}
	t.Cleanup(func() { loadgenCommandResolver = restore })

	report, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		WorkDir: dir,
		// 自带命令用绝对路径（local 环境允许），完全不含 {{loadgen}}。
		Plan:   &LoadPlan{Command: script + " -url {{target}}", Protocol: LoadProtocolV1},
		Target: LoadTarget{BaseURL: "http://127.0.0.1:8080"},
	})
	if err != nil {
		t.Fatalf("无占位符时不应调用产物选择器，窗口应成功，实际错误: %v", err)
	}
	if report.Requests != 5 {
		t.Fatalf("应解析出协议载荷，实际: %+v", report)
	}
	args, readErr := os.ReadFile(argsLog)
	if readErr != nil {
		t.Fatalf("读取参数日志失败: %v", readErr)
	}
	if !strings.Contains(string(args), "-url http://127.0.0.1:8080") {
		t.Fatalf("{{target}} 仍应替换，实际参数: %q", string(args))
	}
}

// TestRunLoadWindow_ResolverErrorFailsWhenPlaceholderUsed 校验相反方向：
// 命令里确实用了 {{loadgen}} 而产物选择器报「无产物」时，窗口必须失败（并保留原因），
// 不能退化成跑一个不存在的命令。
func TestRunLoadWindow_ResolverErrorFailsWhenPlaceholderUsed(t *testing.T) {
	restore := loadgenCommandResolver
	loadgenCommandResolver = func(*Environment, string) (*loadgenResolution, error) {
		return nil, errors.New("本平台没有可用的压测器产物")
	}
	t.Cleanup(func() { loadgenCommandResolver = restore })

	_, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		WorkDir: t.TempDir(),
		Plan:    &LoadPlan{Command: "{{loadgen}} -url {{target}}", Protocol: LoadProtocolV1},
		Target:  LoadTarget{BaseURL: "http://127.0.0.1:8080"},
	})
	if err == nil || !strings.Contains(err.Error(), "没有可用的压测器产物") {
		t.Fatalf("应把产物缺失原因透出，实际: %v", err)
	}
}

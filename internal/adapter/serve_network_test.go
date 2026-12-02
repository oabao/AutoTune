package adapter

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 本文件覆盖 PR-B1：「serve 容器加入任务专属网络」这条链路。
//
// 要证明的因果链（缺任何一环网络都通不了）：
//
//	ServeRequest.NetworkOverride → ServeContainerSpec.NetworkOverride
//	  → dockerServeArgs 的 `--network <name>` → docker run 真的带上了它
//
// 同时必须证明**没有副作用**：
//   - `-p 127.0.0.1::<cport>` 仍然恒存在（不变量 C10-1，就绪门禁 L2 的唯一入口）；
//   - NetworkOverride 为空时参数与改动前逐字节一致（零回归）；
//   - 覆盖通道不能绕过 host / container: 网络禁令（设计 C5 明确要求两者同等受限）。
//
// 手法与 container_test.go 一致：RSI_DOCKER_BIN 指向假 docker 脚本，argv 落盘后断言，
// dockerServeArgs / StartServe / 就绪门禁全部走真实代码路径，只有 docker CLI 被替换。

// serveNetTestNetworkName 是测试用的任务网络名（形状与 evalNetworkName 的产出一致）。
const serveNetTestNetworkName = "rsi-eval-task-abcd1234"

// TestDockerServeArgs_NetworkOverrideRendering 在纯参数层锁定渲染位置与两条不变量。
//
// 为什么参数层还要单独一测（端到端已有覆盖）：端到端断言的是「日志里有没有网络名」，
// 而这里要固定的是**顺序与共存关系**——`--network` 必须出现在 `-p` 之前（与 docker
// 文档一致的可读顺序），且两者必须同时存在。日后有人调整参数顺序时，这条用例会先响。
func TestDockerServeArgs_NetworkOverrideRendering(t *testing.T) {
	spec := serveTestSpec(t.TempDir())
	spec.NetworkOverride = serveNetTestNetworkName
	args := dockerServeArgs(spec, "/rsi/work")
	joined := strings.Join(args, " ")

	if !strings.Contains(joined, "--network "+serveNetTestNetworkName) {
		t.Fatalf("serve 参数应渲染任务网络 --network %s，实际: %s", serveNetTestNetworkName, joined)
	}
	// 不变量 C10-1：加入任务网络绝不替代端口发布。
	if !strings.Contains(joined, "-p 127.0.0.1::8080") {
		t.Fatalf("端口发布不变量被破坏（C10-1）：必须仍有 -p 127.0.0.1::8080，实际: %s", joined)
	}
	netIdx, portIdx := indexOf(args, "--network"), indexOf(args, "-p")
	if netIdx < 0 || portIdx < 0 || netIdx > portIdx {
		t.Fatalf("--network（idx=%d）应出现在 -p（idx=%d）之前，实际: %s", netIdx, portIdx, joined)
	}
	// 覆盖是「替换」不是「追加」：出现两条 --network 会让 docker 只认最后一条，
	// 而参数表里两条互相矛盾的声明是最容易误读的排障陷阱。
	if got := countOf(args, "--network"); got != 1 {
		t.Fatalf("--network 只应出现一次（替换语义），实际 %d 次: %s", got, joined)
	}
}

// TestDockerServeArgs_EmptyNetworkOverrideKeepsBridge 锁死零回归行为。
func TestDockerServeArgs_EmptyNetworkOverrideKeepsBridge(t *testing.T) {
	spec := serveTestSpec(t.TempDir())
	args := dockerServeArgs(spec, "/rsi/work")
	joined := strings.Join(args, " ")

	if !strings.Contains(joined, "--network bridge") {
		t.Fatalf("未声明网络时应渲染默认 bridge（与改动前一致），实际: %s", joined)
	}
	if strings.Contains(joined, evalNetworkPrefix) {
		t.Fatalf("未声明网络时不应出现任务网络前缀: %s", joined)
	}
	if !strings.Contains(joined, "-p 127.0.0.1::8080") {
		t.Fatalf("端口发布不变量被破坏（C10-1）: %s", joined)
	}
}

// TestStartServeDockerBranch_NetworkOverrideEndToEnd 是 ServeRequest → 容器参数的全链路断言。
//
// 断言的因果：适配器只填 ServeRequest.NetworkOverride，容器真的带上了 `--network`，
// 且句柄上记录了实际生效的网络名（客户端侧据此入网）。
func TestStartServeDockerBranch_NetworkOverrideEndToEnd(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","correctness":true,"checksum":"abc"}`))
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
		TaskID:           "task-abcd1234-0000",
		Env:              serveTestEnv(),
		HostWorkDir:      hostWorkDir,
		ContainerCommand: "./node ./index.js --mode=serve",
		Endpoint:         &ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
		ReadyTimeout:     3 * time.Second,
		NetworkOverride:  serveNetTestNetworkName,
	})
	if err != nil {
		t.Fatalf("docker serve 启动应成功: %v", err)
	}
	defer func() {
		if serr := StopServe(context.Background(), handle, time.Second); serr != nil {
			t.Fatalf("StopServe 失败: %v", serr)
		}
	}()

	logged := fakeDockerLog(t, logPath)
	if !strings.Contains(logged, "--network "+serveNetTestNetworkName) {
		t.Fatalf("docker run 未带上任务网络（ServeRequest→ServeContainerSpec 透传断了）: %s", logged)
	}
	// C10-1：真机语义的宿主侧入口仍然存在（就绪门禁 L2 依赖它）。
	if !strings.Contains(logged, "-p 127.0.0.1::8080") {
		t.Fatalf("docker run 未发布 127.0.0.1 端口（C10-1 被破坏）: %s", logged)
	}
	if handle.Network != serveNetTestNetworkName {
		t.Fatalf("句柄应记录实际生效的网络名 %q，实际 %q", serveNetTestNetworkName, handle.Network)
	}
	// 就绪门禁仍走 L2（宿主端口 HTTP），证明「加了网络」没有废掉探活路径。
	if handle.Container == nil || handle.Container.HostPort != hostPort {
		t.Fatalf("宿主端口发现失败: %+v", handle.Container)
	}
}

// TestStartServeDockerBranch_NoNetworkOverrideKeepsHandleNetworkEmpty 锁死零回归：
// 不设网络时句柄的 Network 为空，且参数里没有任何任务网络痕迹。
func TestStartServeDockerBranch_NoNetworkOverrideKeepsHandleNetworkEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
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
		Env:              serveTestEnv(),
		HostWorkDir:      hostWorkDir,
		ContainerCommand: "./node ./index.js --mode=serve",
		Endpoint:         &ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
		ReadyTimeout:     3 * time.Second,
	})
	if err != nil {
		t.Fatalf("docker serve 启动应成功: %v", err)
	}
	defer func() { _ = StopServe(context.Background(), handle, time.Second) }()

	if handle.Network != "" {
		t.Fatalf("未声明网络时 Network 应为空，实际 %q", handle.Network)
	}
	logged := fakeDockerLog(t, logPath)
	if strings.Contains(logged, evalNetworkPrefix) {
		t.Fatalf("未声明网络时 docker run 不应出现任务网络: %s", logged)
	}
	if !strings.Contains(logged, "--network bridge") {
		t.Fatalf("未声明网络时应回落 bridge: %s", logged)
	}
}

// TestStartServeDockerBranch_NetworkOverrideCannotBypassBan 证明覆盖通道同样受限。
//
// 设计 C5 的硬要求：NetworkOverride 是「真正渲染进 docker run 的值」，只校验 Env.Network
// 会让它成为绕过 host / container: 禁令的后门。这里用 host 做代表（container: 同源同逻辑）。
func TestStartServeDockerBranch_NetworkOverrideCannotBypassBan(t *testing.T) {
	installFakeDockerServe(t)
	hostWorkDir := t.TempDir()
	_, err := StartServe(context.Background(), ServeRequest{
		Key:              "js-demo|" + hostWorkDir,
		ProgramID:        "js-demo",
		Env:              serveTestEnv(),
		HostWorkDir:      hostWorkDir,
		ContainerCommand: "./node ./index.js --mode=serve",
		Endpoint:         &ServeEndpoint{ContainerPort: 8080},
		ReadyTimeout:     time.Second,
		NetworkOverride:  "host",
	})
	if err == nil {
		t.Fatal("NetworkOverride=host 必须被拒绝（覆盖通道不能绕过网络禁令）")
	}
	if !strings.Contains(err.Error(), "host") {
		t.Fatalf("错误应指出 host 网络被禁止: %v", err)
	}
}

// TestNeedsEvalNetwork 锁定「什么时候必须建任务网络」的判定（含两侧都 local 的省事路径）。
func TestNeedsEvalNetwork(t *testing.T) {
	docker := func() *Environment { return &Environment{Kind: EnvDocker, Image: "node:20-alpine"} }
	local := func() *Environment { return nil }
	cases := []struct {
		name    string
		runtime *Environment
		client  *Environment
		want    bool
	}{
		{name: "两侧都容器（唯一需要建网络的组合）", runtime: docker(), client: docker(), want: true},
		{name: "客户端在宿主", runtime: docker(), client: local(), want: false},
		{name: "两侧都在本机", runtime: local(), client: local(), want: false},
		{name: "serve 在本机 + 客户端在容器（不可达，另有拒绝路径）", runtime: local(), client: docker(), want: false},
		{name: "Kind 为空按 local 处理", runtime: &Environment{}, client: &Environment{}, want: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NeedsEvalNetwork(c.runtime, c.client); got != c.want {
				t.Fatalf("NeedsEvalNetwork = %v，期望 %v", got, c.want)
			}
		})
	}
}

// TestContextEvalNetworkName 覆盖 Context 上的读取口（含 nil 接收者与首尾空白）。
func TestContextEvalNetworkName(t *testing.T) {
	var nilCtx *Context
	if got := nilCtx.EvalNetworkName(); got != "" {
		t.Fatalf("nil Context 应返回空串，实际 %q", got)
	}
	if got := (&Context{}).EvalNetworkName(); got != "" {
		t.Fatalf("未配置时应返回空串，实际 %q", got)
	}
	if got := (&Context{EvalNetwork: "  rsi-eval-t1  "}).EvalNetworkName(); got != "rsi-eval-t1" {
		t.Fatalf("应去掉首尾空白，实际 %q", got)
	}
}

// indexOf 返回 args 里第一个等于 want 的下标（不存在返回 -1）。
func indexOf(args []string, want string) int {
	for i, a := range args {
		if a == want {
			return i
		}
	}
	return -1
}

// countOf 统计 args 里等于 want 的项数。
func countOf(args []string, want string) int {
	n := 0
	for _, a := range args {
		if a == want {
			n++
		}
	}
	return n
}

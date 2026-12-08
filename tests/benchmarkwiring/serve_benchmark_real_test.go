package benchmarkwiring

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/jsadapter"
	"rsi-platform/internal/benchmark"
)

// 本文件是 T05 的**真机**验证矩阵：serve 评测端到端 + 网络可达三格 + 失败路径。
//
// # 为什么这一层必须真机
//
// T01/T02/T04 的单测证明了「每个判据逻辑正确」，但 serve 评测的真实失败模式几乎全在
// 组件接缝上：句柄里的容器名、docker 内置 DNS、`-p 127.0.0.1::<cport>` 的宿主端口、
// loadgen 的目标平台产物、探针路径。任何一环错位在假 docker / 假执行器下都是绿的。
//
// # 载体程序 why js-serve-demo（不是 js-demo）
//
// 内置程序 js-serve-demo（internal/controlplane/programs.go）是平台里唯一配了
// runtime+client 双 docker 的程序，正是本文件要验证的形态。benchmark 包不能 import
// controlplane（会成环），因此这里按同一份口径手工构造 Context，并断言构造结果与
// 程序声明一致的部分（镜像 / ContextConfig 关键键）。只要 programs.go 改了值而本文件
// 没跟上，用例会因为「配置对不上」而红，不会静默漂移。
//
// # 门禁
//
//	RSI_REAL_DOCKER=1 + docker daemon + 本地 node/alpine 镜像 + bin/ 下的 linux rsi-loadgen
//
// 缺任何一项都 **SKIP 并写明原因**，绝不静默 PASS。
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./internal/benchmark/ \
//	    -run TestRealServe -v -timeout 30m

const (
	// realServeNodeImage 是 serve 容器镜像（与本机已存在的引用一致，不触发拉取）。
	realServeNodeImage = "docker.1ms.run/library/node:20-alpine"
	// realServeClientImage 是压测客户端镜像（只需 sh + 静态 rsi-loadgen）。
	realServeClientImage = "alpine:latest"
	// realServeProgramID 是载体程序 ID（与内置程序同名，便于日志对照）。
	realServeProgramID = "js-serve-demo"
	// realServeRounds 是采样窗口数（C10-2 硬门槛 >= 3）。
	realServeRounds = 3
	// realServeWindowSeconds 是单窗口时长（真机跑得快一点，不影响判据形态）。
	realServeWindowSeconds = 2
	// realServeWarmupSeconds 是预热时长（显式覆盖 F-补6 的 3s 下限，省时）。
	realServeWarmupSeconds = 1
)

// requireRealServeDocker 检查真机依赖：docker + 两个镜像 + linux 压测器产物。
//
// 每个缺失项都给出**可操作**的 SKIP 原因（谁缺、怎么补），因为「真机验证跳过了」
// 和「真机验证通过了」在报告里必须能区分开。
func requireRealServeDocker(t *testing.T) {
	t.Helper()
	if strings.TrimSpace(os.Getenv("RSI_REAL_DOCKER")) != "1" {
		t.Skip("需 RSI_REAL_DOCKER=1 才跑真机 serve 评测（常规 go test 不拉容器、不发压）")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("找不到 docker CLI，跳过真机验证: %v", err)
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("docker daemon 不可用，跳过真机验证: %v\n%s", err, out)
	}
	for _, image := range []string{realServeNodeImage, realServeClientImage} {
		if out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", image).CombinedOutput(); err != nil {
			t.Skipf("本地缺少镜像 %s（真机验证不自动拉取）: %v\n%s", image, err, out)
		}
	}
	// linux 产物是 client=docker 的前提（C10-5：宿主 darwin 二进制进容器必 exec format error）。
	binDir, err := filepath.Abs(filepath.Join("..", "..", "bin"))
	if err != nil {
		t.Fatalf("解析仓库 bin 目录失败: %v", err)
	}
	t.Setenv(adapter.LoadgenDirEnv, binDir)
	linuxClient := &adapter.Environment{Kind: adapter.EnvDocker, Image: realServeClientImage}
	artifact, resolveErr := adapter.ResolveLoadgen(linuxClient)
	if resolveErr != nil {
		t.Skipf("压测器产物不可用（%v）：先执行 make build-loadgen", resolveErr)
	}
	if artifact == nil {
		t.Skipf("bin/ 下没有 linux 平台的 rsi-loadgen 产物（bin 不入库，属常态）：先执行 make build-loadgen")
	}
	if !strings.Contains(artifact.Name, "linux") {
		t.Fatalf("client=docker 时必须选 linux 产物（C10-5），实际选中 %s", artifact.Name)
	}
	t.Logf("压测客户端产物: %s（sha256 前 12 位: %.12s）", artifact.Name, artifact.SHA256)
}

// realServeDemoDir 返回 examples/js-demo 的绝对路径（serve 载体的源码目录）。
func realServeDemoDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "examples", "js-demo"))
	if err != nil {
		t.Fatalf("解析 examples/js-demo 路径失败: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "index.js")); statErr != nil {
		t.Skipf("examples/js-demo/index.js 不存在（需要完整仓库检出）: %v", statErr)
	}
	return dir
}

// realServeContext 按内置程序 js-serve-demo 的口径构造 Context。
//
// runtime/client 的取值由调用方选择（网络可达矩阵要遍历三种组合），其余字段与程序
// 声明保持一致：ContextConfig 的 entry/mode_flag/size/rounds/workers 是 serve 命令
// 能否正确拼出来的前提（漏了 mode_flag 容器会跑完即退）。
func realServeContext(taskID, runtimeKind, clientKind string) *adapter.Context {
	ctx := &adapter.Context{
		ProgramID: realServeProgramID,
		TaskID:    taskID,
		WorkDir:   "",
		Configuration: map[string]interface{}{
			"entry":              "index.js",
			"mode_flag":          "--mode",
			"size":               100000,
			"rounds":             5,
			"workers":            4,
			"uv_threadpool_size": 4,
		},
		Environments: &adapter.ProgramEnvironments{},
	}
	if runtimeKind == string(adapter.EnvDocker) {
		ctx.Environments.Runtime = &adapter.Environment{
			Kind:     adapter.EnvDocker,
			Image:    realServeNodeImage,
			CPULimit: 1,
		}
	}
	if clientKind == string(adapter.EnvDocker) {
		ctx.Environments.Client = &adapter.Environment{
			Kind:  adapter.EnvDocker,
			Image: realServeClientImage,
		}
	}
	if ctx.Environments.Runtime == nil && ctx.Environments.Client == nil {
		ctx.Environments = nil
	}
	return ctx
}

// serveRunSpecFor 组装一次 serve 采样输入（ClientEnv / NetworkName 由用例决定）。
func serveRunSpecFor(t *testing.T, taskID string, clientEnv *adapter.Environment, networkName string) benchmark.ServeRunSpec {
	t.Helper()
	return benchmark.ServeRunSpec{
		RunSpec: benchmark.RunSpec{
			ExperimentID: taskID + "-exp",
			CandidateID:  taskID + "-cand",
			TaskID:       taskID,
			ProgramID:    realServeProgramID,
			AdapterID:    "js-adapter",
		},
		Load:          adapter.LoadSpec{Concurrency: 2, WorkDir: t.TempDir()},
		Rounds:        realServeRounds,
		WindowSeconds: realServeWindowSeconds,
		WarmupSeconds: realServeWarmupSeconds,
		ClientEnv:     clientEnv,
		NetworkName:   networkName,
	}
}

// assertServeMetrics 断言一次成功的 serve 评测产出了可打分的指标。
//
// 判据刻意用**serve 口径**的名字（latency_p99_ms / cpu_seconds）：用 once 的名字
// （latency_ms / memory_bytes）断言会永远查不到值，而那种「查不到就跳过」的写法
// 正是设计 B5 警告的「报告看起来无回归，实际没判」。
func assertServeMetrics(t *testing.T, summary *benchmark.ServeRunSummary, runErr error) {
	t.Helper()
	if runErr != nil {
		t.Fatalf("RunServe 必须成功（错误：%v）", runErr)
	}
	if summary == nil || summary.Benchmark == nil {
		t.Fatal("RunServe 必须返回带 Benchmark 的 summary")
	}
	if !summary.Correctness.Passed {
		t.Fatalf("正确性判定必须通过，实际失败：%s", summary.Correctness.Reason)
	}
	if summary.Windows < realServeRounds {
		t.Fatalf("实际窗口数 %d 少于要求 %d", summary.Windows, realServeRounds)
	}
	res := summary.Benchmark
	if res.Rounds < realServeRounds {
		t.Fatalf("BenchmarkResult.Rounds=%d < %d（窗口不足会让 evaluator 判 PROMISING）", res.Rounds, realServeRounds)
	}
	for _, name := range []string{"latency_p99_ms", benchmark.MetricCPUSeconds} {
		stats, ok := res.Metrics[name]
		if !ok || stats == nil {
			t.Fatalf("缺少指标 %s（serve 口径），实际指标：%v", name, metricNames(res.Metrics))
		}
		if stats.Mean <= 0 {
			t.Fatalf("指标 %s 的均值必须 > 0，实际 %v", name, stats.Mean)
		}
		if len(stats.Values) == 0 {
			t.Fatalf("指标 %s 没有窗口序列（Values 为空），无法判断稳定性", name)
		}
	}
	t.Logf("指标：latency_p99_ms=%.2fms cpu_seconds=%.3fs throughput=%.1f/s error_rate=%.4f 窗口=%d 资源来源=%q",
		res.Metrics["latency_p99_ms"].Mean,
		res.Metrics[benchmark.MetricCPUSeconds].Mean,
		metricMean(res.Metrics, "throughput"),
		metricMean(res.Metrics, "error_rate"),
		summary.Windows, summary.ResourceSrc)
}

// metricMean 返回指标的均值（不存在时返回 0，仅供日志展示）。
func metricMean(m map[string]*benchmark.MetricStats, name string) float64 {
	if stats, ok := m[name]; ok && stats != nil {
		return stats.Mean
	}
	return 0
}

// assertContainerGone 断言**指定容器名**已经从 docker 里消失（含已退出状态）。
//
// 为什么按精确容器名而不是按 programID 前缀扫：`go test ./internal/...` 会**并行**跑
// 多个包，别的包的真机用例可能正在跑同一个载体程序（js-serve-demo）。按前缀扫会把
// 别人的容器算成自己的残留（假红），下一次有人就把这条断言注释掉了。
func assertContainerGone(t *testing.T, name string) {
	t.Helper()
	if strings.TrimSpace(name) == "" {
		t.Fatal("容器名为空：无法断言残留（handle 构造有误）")
	}
	out := strings.TrimSpace(string(mustDocker(t, "ps", "-a",
		"--filter", "name=^"+name+"$", "--format", "{{.Names}}|{{.Status}}")))
	if out != "" {
		t.Fatalf("Stop 之后容器仍残留: %s", out)
	}
}

// serveContainerNames 返回名字匹配 rsi-serve-<programID> 的容器名集合（用于前后对比）。
func serveContainerNames(t *testing.T, programID string) map[string]bool {
	t.Helper()
	out := strings.TrimSpace(string(mustDocker(t, "ps", "-a",
		"--filter", "name=rsi-serve-"+programID, "--format", "{{.Names}}")))
	names := make(map[string]bool)
	if out == "" {
		return names
	}
	for _, name := range strings.Split(out, "\n") {
		names[strings.TrimSpace(name)] = true
	}
	return names
}

// mustDocker 执行一条 docker 命令（失败即 Fatal）。
func mustDocker(t *testing.T, args ...string) []byte {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s 失败: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// assertNoServeResidue 断言本次用例没留下容器与压测网络。
//
// 判据按**本用例自己的**容器名与 taskID 网络（精确），不扫全机：
// `go test ./internal/...` 会并行跑多个包，其它包的真机用例可能正在用同一个载体
// 程序，全局扫描会把它们算成本用例的残留（假红）。
func assertNoServeResidue(t *testing.T, containerName, taskID string) {
	t.Helper()
	if containerName != "" {
		assertContainerGone(t, containerName)
	}
	netName := adapter.EvalNetworkName(taskID)
	if out := strings.TrimSpace(string(mustDocker(t, "network", "ls",
		"--filter", "name=^"+netName+"$", "--format", "{{.Name}}"))); out != "" {
		t.Fatalf("残留压测网络 %s（应在任务收口处回收）", out)
	}
}

// startServeForReal 启动 serve 载体（走 js 适配器的生产 Start 路径）。
//
// 返回的清理函数必须在用例结束前调用：Stop（幂等）+ 兜底 docker rm -f。
func startServeForReal(t *testing.T, ctx *adapter.Context, networkName string, a *jsadapter.Adapter) *adapter.ServeHandle {
	t.Helper()
	t.Cleanup(func() {
		if _, err := a.Stop(ctx); err != nil {
			t.Logf("[cleanup] Stop 失败（不影响断言，残留由孤儿回收按 TTL 兜底）: %v", err)
		}
	})
	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 返回 error: %v", err)
	}
	if res == nil || res.Status != adapter.StatusSuccess {
		msg := "<nil>"
		if res != nil {
			msg = res.Error
		}
		t.Fatalf("Start 失败: %s", msg)
	}
	handle, ok := adapter.ServeHandleOf(a, ctx)
	if !ok {
		t.Fatal("js 适配器必须实现 ServeHandleProvider（平台拿不到句柄就无法评测）")
	}
	if handle == nil {
		t.Fatal("Start 成功但句柄为空（接线缺陷）")
	}
	if handle.Kind == adapter.EnvDocker {
		if handle.Container == nil || handle.Container.Name == "" {
			t.Fatalf("docker serve 句柄必须带容器信息: %+v", handle)
		}
		// C10-1：端口发布不变量——客户端在宿主时它是唯一入口，在容器时是 L2 就绪判据来源。
		if handle.Container.HostPort <= 0 {
			t.Fatalf("HostPort 必须 > 0（C10-1 端口发布不变量），实际 %+v", handle.Container)
		}
		t.Logf("serve 容器就绪: name=%s host_port=%d network=%q", handle.Container.Name, handle.Container.HostPort, handle.Network)
	} else {
		t.Logf("serve 本机进程就绪: pid=%d endpoint=%+v", handle.PID, handle.Endpoint)
	}
	return handle
}

// TestRealServeNetworkMatrixDockerToDocker 是网络可达矩阵第一格：**容器 × 容器**。
//
// 预期（设计 B3-E3）：serve 与压测客户端同在任务专属网络 → 客户端按容器名直达，
// 端到端跑通并产出可打分指标。
//
// 这一格是 T05 最主要的证据：它同时验证了「任务网络真的建了且两端都入网」
// 「docker 内置 DNS 按容器名解析」「压测器 linux 产物能在容器里跑」。
func TestRealServeNetworkMatrixDockerToDocker(t *testing.T) {
	requireRealServeDocker(t)
	demoDir := realServeDemoDir(t)
	taskID := fmt.Sprintf("t05-dd-%d", time.Now().UnixNano())

	ctx := realServeContext(taskID, string(adapter.EnvDocker), string(adapter.EnvDocker))
	ctx.WorkDir = demoDir
	// 只有两侧都是 docker 才需要任务专属网络（adapter.NeedsEvalNetwork）。
	if !adapter.NeedsEvalNetwork(ctx.RuntimeEnvironment(), ctx.ClientEnvironment()) {
		t.Fatal("runtime/client 都是 docker 时必须需要任务网络（NeedsEvalNetwork=false 说明构造有误）")
	}
	net, err := adapter.EnsureEvalNetwork(context.Background(), taskID)
	if err != nil {
		t.Fatalf("EnsureEvalNetwork 失败: %v", err)
	}
	t.Cleanup(func() {
		if rmErr := net.Remove(context.Background()); rmErr != nil {
			t.Logf("[cleanup] 网络回收未成功（best effort）: %v", rmErr)
		}
	})
	ctx.EvalNetwork = net.Name

	a := jsadapter.New()
	handle := startServeForReal(t, ctx, net.Name, a)
	if handle.Network != net.Name {
		t.Fatalf("serve 容器应加入任务网络 %q，实际 %q", net.Name, handle.Network)
	}

	// 目标地址必须是 docker-network 口径（容器名 + 容器内端口），不是 127.0.0.1。
	target, targetErr := adapter.ResolveLoadTarget(handle, ctx.ClientEnvironment())
	if targetErr != nil {
		t.Fatalf("解析 docker×docker 的压测目标失败: %v", targetErr)
	}
	if !strings.Contains(target.BaseURL, handle.Container.Name) {
		t.Fatalf("docker×docker 的目标地址应按容器名解析（%s），实际 %q", handle.Container.Name, target.BaseURL)
	}
	t.Logf("[docker×docker] 压测目标: mode=%s url=%s", target.Mode, target.BaseURL)

	spec := serveRunSpecFor(t, taskID, ctx.ClientEnvironment(), net.Name)
	summary, runErr := benchmark.NewServeEngine().RunServe(context.Background(), a, ctx, handle, spec)
	assertServeMetrics(t, summary, runErr)
	t.Logf("[docker×docker] PASS：任务网络 %s 内按容器名可达并产出指标", net.Name)

	// 收尾：先停容器再删网络，最后断言无残留。
	if _, err := a.Stop(ctx); err != nil {
		t.Fatalf("Stop 失败: %v", err)
	}
	if rmErr := net.Remove(context.Background()); rmErr != nil {
		t.Fatalf("容器停止后网络应可回收: %v", rmErr)
	}
	assertNoServeResidue(t, handle.Container.Name, taskID)
	t.Log("[docker×docker] 收尾确认：无残留容器、无残留压测网络")
}

// TestRealServeNetworkMatrixDockerToLocal 是网络可达矩阵第二格：**容器 × 宿主客户端**。
//
// 预期：不需要任务网络；客户端打已发布的 `127.0.0.1:<HostPort>`（C10-1 的唯一入口）。
// 这一格验证的是「不建网络也不会退化」——很多实现会在拆分网络与端口时把这条路径弄丢。
func TestRealServeNetworkMatrixDockerToLocal(t *testing.T) {
	requireRealServeDocker(t)
	demoDir := realServeDemoDir(t)
	taskID := fmt.Sprintf("t05-dl-%d", time.Now().UnixNano())

	ctx := realServeContext(taskID, string(adapter.EnvDocker), "")
	ctx.WorkDir = demoDir
	if adapter.NeedsEvalNetwork(ctx.RuntimeEnvironment(), ctx.ClientEnvironment()) {
		t.Fatal("客户端在宿主时不应建任务网络（NeedsEvalNetwork 应为 false）")
	}
	ctx.EvalNetwork = "" // 刻意不建网络

	a := jsadapter.New()
	handle := startServeForReal(t, ctx, "", a)

	target, targetErr := adapter.ResolveLoadTarget(handle, ctx.ClientEnvironment())
	if targetErr != nil {
		t.Fatalf("解析 docker×local 的压测目标失败: %v", targetErr)
	}
	wantURL := fmt.Sprintf("127.0.0.1:%d", handle.Container.HostPort)
	if !strings.Contains(target.BaseURL, wantURL) {
		t.Fatalf("docker×local 的目标地址必须是宿主 loopback 的已发布端口（%s），实际 %q", wantURL, target.BaseURL)
	}
	t.Logf("[docker×local] 压测目标: mode=%s url=%s（HostPort=%d）", target.Mode, target.BaseURL, handle.Container.HostPort)

	spec := serveRunSpecFor(t, taskID, nil, "")
	summary, runErr := benchmark.NewServeEngine().RunServe(context.Background(), a, ctx, handle, spec)
	assertServeMetrics(t, summary, runErr)
	t.Log("[docker×local] PASS：宿主客户端经 127.0.0.1:<HostPort> 可达并产出指标")

	if _, err := a.Stop(ctx); err != nil {
		t.Fatalf("Stop 失败: %v", err)
	}
	assertNoServeResidue(t, handle.Container.Name, taskID)
	t.Log("[docker×local] 收尾确认：无残留容器")
}

// TestRealServeNetworkMatrixLocalToDockerIsRejected 是网络可达矩阵第三格：**宿主 serve × 容器客户端**。
//
// ★ 这一格设计没有明确规定「拒绝还是失败」，本用例**如实记录实际行为**：
// `adapter.ResolveLoadTarget` 在**采样开始前**就返回可操作的错误（明确拒绝），
// 理由见 eval_network.go 文件头（B3-E1b：容器内 127.0.0.1 是它自己的命名空间；
// host.docker.internal 在 Linux 原生 daemon 上落到网关地址得到 Connection refused，
// 即同一份配置按宿主 OS 分叉行为）。
//
// 断言：
//  1. RunServe 返回 error，且错误里包含「无法访问宿主本地服务」这句可操作提示（不是超时/连接失败）；
//  2. 错误在**采样前**出现（Windows == 0，没有白跑窗口）；
//  3. 没有为它创建任何容器（拒绝发生在创建资源之前）。
func TestRealServeNetworkMatrixLocalToDockerIsRejected(t *testing.T) {
	requireRealServeDocker(t)
	demoDir := realServeDemoDir(t)
	taskID := fmt.Sprintf("t05-ld-%d", time.Now().UnixNano())

	if _, err := exec.LookPath("node"); err != nil {
		t.Skipf("宿主缺 node（local serve 需要真实运行被测程序），跳过该格: %v", err)
	}

	ctx := realServeContext(taskID, "", string(adapter.EnvDocker))
	ctx.WorkDir = demoDir
	if adapter.NeedsEvalNetwork(ctx.RuntimeEnvironment(), ctx.ClientEnvironment()) {
		t.Fatal("serve 在宿主时不应建任务网络（NeedsEvalNetwork 应为 false）")
	}

	// 前后容器快照：本用例主张「没有新建容器」，而不是「全机没有容器」。
	containersBefore := serveContainerNames(t, realServeProgramID)

	a := jsadapter.New()
	handle, startErr := func() (*adapter.ServeHandle, error) {
		// 本机进程模式不经过 docker，Start 失败通常是端口 8080 被占用（环境问题）→ SKIP。
		t.Cleanup(func() { _, _ = a.Stop(ctx) })
		res, err := a.Start(ctx)
		if err != nil {
			return nil, err
		}
		if res == nil || res.Status != adapter.StatusSuccess {
			msg := "<nil>"
			if res != nil {
				msg = res.Error
			}
			return nil, errors.New(msg)
		}
		h, _ := adapter.ServeHandleOf(a, ctx)
		return h, nil
	}()
	if startErr != nil {
		t.Skipf("宿主机起 local serve 失败（多为 8080 被占用，属环境问题，不是本格要验证的行为）: %v", startErr)
	}
	if handle == nil || handle.Kind != adapter.EnvLocal {
		t.Fatalf("local serve 句柄应为本机进程（Kind=local），实际 %+v", handle)
	}
	t.Logf("[local×docker] 本机 serve 已就绪: pid=%d endpoint=%+v", handle.PID, handle.Endpoint)

	// 直接看目标解析的返回值：这是「拒绝」与「失败」的分界点。
	if _, targetErr := adapter.ResolveLoadTarget(handle, ctx.ClientEnvironment()); targetErr == nil {
		t.Fatal("容器客户端打宿主 serve 必须被明确拒绝，实际解析出了可达地址（会让后续窗口静默失败）")
	} else {
		t.Logf("[local×docker] ResolveLoadTarget 明确拒绝（真机原文）：%v", targetErr)
		if !strings.Contains(targetErr.Error(), "无法访问宿主本地服务") {
			t.Errorf("拒绝文案应给出可操作提示（含「无法访问宿主本地服务」），实际: %v", targetErr)
		}
	}

	spec := serveRunSpecFor(t, taskID, ctx.ClientEnvironment(), "")
	summary, runErr := benchmark.NewServeEngine().RunServe(context.Background(), a, ctx, handle, spec)
	if runErr == nil {
		t.Fatalf("容器客户端打宿主 serve 时 RunServe 必须返回 error，实际成功（summary=%+v）", summary)
	}
	t.Logf("[local×docker] RunServe 错误（真机原文）：%v", runErr)
	if !strings.Contains(runErr.Error(), "无法访问宿主本地服务") {
		t.Errorf("RunServe 的错误应透出拒绝原因，实际: %v", runErr)
	}
	if summary != nil && summary.Windows != 0 {
		t.Errorf("拒绝应发生在采样前（Windows 应为 0），实际 %d", summary.Windows)
	}
	// 结论：这一格的行为是**明确拒绝**（不是降级、也不是静默失败）。
	// 容器判据用「前后集合一致」而不是「全机 0 个」：并行跑别的包时可能已有同程序的
	// 容器存在（那是别人的），本用例只主张「自己没有新建」。
	after := serveContainerNames(t, realServeProgramID)
	for name := range after {
		if !containersBefore[name] {
			t.Fatalf("local serve 不应产生任何容器，实际新建了 %s", name)
		}
	}
	t.Log("[local×docker] PASS：行为 = 明确拒绝（采样前返回可操作错误，未创建任何容器）")
}

// killOnFirstWindowAdapter 在第一次拼装压测命令时把 serve 容器杀掉。
//
// 为什么用「第一次 BuildLoadPlan」作为时机：它就是「采样已经开始」的那一刻，
// 早于任何窗口真正执行，因此杀掉后第一个窗口必然失败，且不会有「杀早了导致
// 引擎在正确性前检阶段就退出」的歧义。
type killOnFirstWindowAdapter struct {
	*jsadapter.Adapter
	once sync.Once
	kill func()
}

// LoadDriver 返回一个会在首次 BuildLoadPlan 时触发 kill 的驱动。
func (a *killOnFirstWindowAdapter) LoadDriver(ctx *adapter.Context) adapter.LoadDriver {
	inner := a.Adapter.LoadDriver(ctx)
	if inner == nil {
		return nil
	}
	return &killingDriver{LoadDriver: inner, once: &a.once, kill: a.kill}
}

// killingDriver 是只加「杀一次」副作用的代理驱动（判据全部委托真实驱动）。
type killingDriver struct {
	adapter.LoadDriver
	once *sync.Once
	kill func()
}

func (d *killingDriver) BuildLoadPlan(ctx *adapter.Context, spec adapter.LoadSpec) (*adapter.LoadPlan, error) {
	d.once.Do(d.kill)
	return d.LoadDriver.BuildLoadPlan(ctx, spec)
}

// TestRealServeAbortsWhenServeDiesDuringSampling 是失败路径矩阵「采样中途 serve 崩溃」。
//
// 断言（B6：中止本候选，不可比数据不进 Pareto）：
//  1. RunServe 返回 error（不是「成功但指标为 0」的假数据）；
//  2. Windows < Rounds（没采满，不会伪装成完整采样）；
//  3. 反例保护：结果里**不能**同时给出 Correctness.Passed=true 与完整指标（那会是假绿）；
//  4. 容器已死时 Stop 仍幂等、无残留。
func TestRealServeAbortsWhenServeDiesDuringSampling(t *testing.T) {
	requireRealServeDocker(t)
	demoDir := realServeDemoDir(t)
	taskID := fmt.Sprintf("t05-crash-%d", time.Now().UnixNano())

	ctx := realServeContext(taskID, string(adapter.EnvDocker), "")
	ctx.WorkDir = demoDir
	a := jsadapter.New()
	handle := startServeForReal(t, ctx, "", a)

	containerName := handle.Container.Name
	wrap := &killOnFirstWindowAdapter{Adapter: a}
	wrap.kill = func() {
		out, err := exec.Command("docker", "kill", containerName).CombinedOutput()
		if err != nil {
			t.Logf("[采样中崩溃] docker kill %s 失败: %v\n%s", containerName, err, out)
			return
		}
		t.Logf("[采样中崩溃] 已在首个压测窗口前 kill 容器 %s", containerName)
	}

	spec := serveRunSpecFor(t, taskID, nil, "")
	summary, runErr := benchmark.NewServeEngine().RunServe(context.Background(), wrap, ctx, handle, spec)
	windows := 0
	if summary != nil {
		windows = summary.Windows
	}
	t.Logf("[采样中崩溃] RunServe err=%v windows=%d", runErr, windows)
	if runErr == nil {
		t.Fatalf("serve 在采样中崩溃时 RunServe 必须返回 error（否则不可比数据会进 Pareto）；summary=%+v", summary)
	}
	if windows >= realServeRounds {
		t.Fatalf("崩溃后仍报 %d 个完整窗口（不可能：容器已死）", windows)
	}
	if summary != nil && summary.Benchmark != nil && summary.Correctness.Passed &&
		len(summary.Benchmark.Metrics) > 0 {
		t.Fatalf("崩溃后不得同时给出「正确性通过 + 有指标」（假数据）: %+v", summary.Benchmark.Metrics)
	}

	if _, stopErr := a.Stop(ctx); stopErr != nil {
		t.Fatalf("崩溃后 Stop 必须幂等成功，实际: %v", stopErr)
	}
	assertNoServeResidue(t, handle.Container.Name, taskID)
	t.Log("[采样中崩溃] 收尾确认：无残留容器、无残留压测网络")
}

// TestRealServeClientUnreachableAbortsSampling 是失败路径矩阵「客户端不可达」。
//
// 场景：客户端在容器里但**没有**加入任务网络（模拟网络准备失败 / 网络被外部删除）。
// 预期：窗口全部失败 → 中止采样、跳过该候选（不是任务失败），且 serve 仍然健康
// （客户端的问题不该污染被测程序）。
//
// ★ 名字里刻意**不写** ErrInsufficientWindows：真机上那个哨兵在这个场景下**不可达**。
// 因为连续失败上限 3（生产侧 serveMaxConsecutiveWindowFailures，未导出）≤ minServeRounds(3)：客户端完全不可达时
// 前 3 个窗口必然连续失败，`consecutive` 先撞上「连续 3 个失败」的中止分支，
// 轮不到「窗口跑满但有效窗口 < 3」那条路。ErrInsufficientWindows 只在**失败不连续**
// （时好时坏）时可达，那由 TestRunServeReturnsSentinelWhenWindowsAreInsufficient 覆盖。
func TestRealServeClientUnreachableAbortsSampling(t *testing.T) {
	requireRealServeDocker(t)
	demoDir := realServeDemoDir(t)
	taskID := fmt.Sprintf("t05-unreach-%d", time.Now().UnixNano())

	ctx := realServeContext(taskID, string(adapter.EnvDocker), string(adapter.EnvDocker))
	ctx.WorkDir = demoDir
	a := jsadapter.New()
	// 刻意不建任务网络、也不设置 ctx.EvalNetwork：客户端容器只有一个默认 bridge，
	// 里面既没有 serve 容器名可解析，也没有宿主 loopback 可打。
	handle := startServeForReal(t, ctx, "", a)

	spec := serveRunSpecFor(t, taskID, ctx.ClientEnvironment(), "")
	summary, runErr := benchmark.NewServeEngine().RunServe(context.Background(), a, ctx, handle, spec)
	t.Logf("[客户端不可达] RunServe err=%v", runErr)
	if runErr == nil {
		t.Fatalf("客户端不可达时 RunServe 必须失败，实际成功（summary=%+v）", summary)
	}
	// 固定口径（见函数头）：客户端完全不可达时走的是「连续 N 个窗口失败」的中止分支。
	// 只要不是这个分支就说明判定链变了，需要重新审视（不是放宽断言，而是把真实行为钉死）。
	if !strings.Contains(runErr.Error(), "连续") || !strings.Contains(runErr.Error(), "窗口失败") {
		t.Fatalf("客户端完全不可达时应走「连续窗口失败」中止分支，实际: %v", runErr)
	}
	// 原因必须可读：要指出「请求全部失败」，否则用户只看到「连续失败」而不知道是连不通。
	if !strings.Contains(runErr.Error(), "全部失败") {
		t.Fatalf("中止原因应说明「请求全部失败」（客户端连不通），实际: %v", runErr)
	}
	if errors.Is(runErr, benchmark.ErrInsufficientWindows) {
		t.Fatalf("全失败场景应先撞上连续失败上限（该哨兵只在失败不连续时可达），实际: %v", runErr)
	}
	// Windows 的语义边界（别改回 `< realServeRounds`）：
	//   连续失败上限是 3（同上，未导出），Rounds 也是 3 ⇒ 引擎必须**跑满
	//   3 个窗口**才可能知道「连续失败了 3 次」。因此 Windows == 3 是**正确行为**，
	//   不是「没中止」。断言改成「不超过 Rounds（= 调用方自己的采样窗口数）」，并显式允许取等号。
	//   若将来把上限调到小于 Rounds，这条判据依然成立（那时 Windows 会小于 Rounds）。
	if summary != nil && summary.Windows > realServeRounds {
		t.Fatalf("中止应恰好发生在连续失败上限处（%d 个窗口），实际 %d（不应继续采样）",
			realServeRounds, summary.Windows)
	}

	// ★ 连续失败上限值的**可观测口径**（P1d）。
	//
	// serveMaxConsecutiveWindowFailures 是 internal/benchmark 的未导出生产常量，
	// 迁出本包后不可访问；而它的消费点只有本测试文件 ⇒ 为它导出/加访问器
	// 违反 AGENTS.md「不得只为测试导出生产 API」（判据同 P1c 对 pinnedPracticalEffects 的否决）。
	//
	// 它的值可以从**包外**观测：生产代码在中止时把计数写进了错误文案
	// （internal/benchmark/serve_benchmark.go 的 fmt.Errorf("连续 %d 个采样窗口失败…")），
	// 而那个 %d 在到达上限的那一刻恰等于上限本身。日志/事件里用户看到的也是这句。
	//
	// 注意：本断言把上限值钉死 —— 生产把 3 调成别的值时它会红，这是**期望**：
	// 口径变了就必须有人重审这条用例（而不是让它静默跟着变）。
	if !strings.Contains(runErr.Error(), "连续 3 个采样窗口失败") {
		t.Fatalf("中止应产生「连续 3 个采样窗口失败」（连续失败上限的可观测口径），实际: %v", runErr)
	}
	// 无论走哪条分支，都不能产出可比指标（这是「不可比数据不进 Pareto」的直接判据）。
	if summary != nil && summary.Benchmark != nil && len(summary.Benchmark.Metrics) > 0 {
		t.Fatalf("客户端不可达时不得产出任何指标，实际: %v", metricNames(summary.Benchmark.Metrics))
	}
	// serve 自身必须还健康：代理客户端的问题不能污染被测程序状态。
	if health, detail := adapter.CheckServeHealth(context.Background(), handle); health != adapter.HealthHealthy {
		t.Fatalf("客户端不可达不应影响 serve 健康，实际 %s（%s）", health, detail)
	}
	// 日志必须与上面的断言一致：本场景走的是「连续窗口失败」中止分支，
	// **不是** ErrInsufficientWindows（后者在「窗口全部失败」时会被连续失败上限抢在前头）。
	t.Logf("[客户端不可达] PASS：连续 %d 个窗口失败后中止（跳过候选，非 ErrInsufficientWindows 分支），windows=%d，serve 仍 HEALTHY",
		realServeRounds, summary.Windows)

	if _, stopErr := a.Stop(ctx); stopErr != nil {
		t.Fatalf("Stop 失败: %v", stopErr)
	}
	assertNoServeResidue(t, handle.Container.Name, taskID)
	t.Log("[客户端不可达] 收尾确认：无残留容器、无残留压测网络")
}

// TestRealServeOnLinuxHost 是 F7（Linux 实机）的显式占位。
//
// 设计 F7 的要求是「T05 必须补 Linux 实机用例；本机跑不了就在验收报告里显式写
// 待 CI/Linux 环境补充，**不许假装验证过**」。本用例就是把这句话变成代码里的
// 事实：在 darwin 上它必然 SKIP 并说明原因；在 Linux（CI）上它跑与
// docker×docker 相同的端到端链路，因为那一格在 Linux 原生 daemon 上的网络语义
// 与 OrbStack/Docker Desktop 不同（docker0 网桥、宿主 loopback 行为、DNS 解析）。
func TestRealServeOnLinuxHost(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skipf("Linux 实机用例待 CI/Linux 环境补充（当前宿主 %s/%s）：本机是 darwin，serve 容器在 OrbStack 虚拟化层下运行，"+
			"其 docker 网络语义（宿主 loopback 发布、容器 DNS、cgroup v2 路径）与生产 Linux 原生 daemon 不完全相同；"+
			"按设计 F7 要求如实跳过，不假装验证过", runtime.GOOS, runtime.GOARCH)
	}
	requireRealServeDocker(t)
	demoDir := realServeDemoDir(t)
	taskID := fmt.Sprintf("t05-linux-%d", time.Now().UnixNano())

	ctx := realServeContext(taskID, string(adapter.EnvDocker), string(adapter.EnvDocker))
	ctx.WorkDir = demoDir
	net, err := adapter.EnsureEvalNetwork(context.Background(), taskID)
	if err != nil {
		t.Fatalf("EnsureEvalNetwork 失败: %v", err)
	}
	t.Cleanup(func() { _ = net.Remove(context.Background()) })
	ctx.EvalNetwork = net.Name

	a := jsadapter.New()
	handle := startServeForReal(t, ctx, net.Name, a)
	spec := serveRunSpecFor(t, taskID, ctx.ClientEnvironment(), net.Name)
	summary, runErr := benchmark.NewServeEngine().RunServe(context.Background(), a, ctx, handle, spec)
	assertServeMetrics(t, summary, runErr)
	if _, stopErr := a.Stop(ctx); stopErr != nil {
		t.Fatalf("Stop 失败: %v", stopErr)
	}
	if rmErr := net.Remove(context.Background()); rmErr != nil {
		t.Fatalf("网络回收失败: %v", rmErr)
	}
	assertNoServeResidue(t, handle.Container.Name, taskID)
	t.Logf("[Linux 实机] PASS（%s/%s）", runtime.GOOS, runtime.GOARCH)
}

package adapter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 本文件是 T05 失败路径矩阵中**与容器/网络收尾相关**的真机验证。
//
// # 为什么这些用例必须真机跑
//
// 失败路径的价值全在「收尾」：分支走对了但容器没删掉，下一次任务就会撞上名字冲突 /
// 端口占用 / 网络里挂着死容器（`network rm` 失败），而单测里 `cleanupContainer` 是个
// 假函数——它「被调用过」和「容器真的没了」是两件不同的事。因此这里一律以
// `docker ps -a` / `docker network ls` 的**实际输出**为判据。
//
// 覆盖的失败点（对应设计 B6 失败路径矩阵）：
//
//	启动失败（容器启动后立即退出）  → TestRealDockerServeStartFailureLeavesNoResidue
//	就绪门禁超时（进程活着但不监听） → TestRealDockerServeReadyTimeoutLeavesNoResidue
//	采样中途 serve 崩溃              → TestRealDockerServeCrashMidRunLeavesNoResidue
//	网络创建/回收（C10-4 任务隔离）  → TestRealDockerEvalNetworkIsTaskScopedAndRecyclable
//
// 门禁：RSI_REAL_DOCKER=1。缺 docker / 缺镜像 / 缺 node 一律 **SKIP 并写明原因**，
// 绝不静默 PASS。
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./internal/adapter/ \
//	    -run 'TestRealDockerEvalNetwork|TestRealDockerServeStartFailure|TestRealDockerServeReadyTimeout|TestRealDockerServeCrashMidRun' \
//	    -v -timeout 15m

// countServeContainers 返回名字匹配 rsi-serve-<slug> 的容器数（含已退出的）。
//
// 用 `ps -a` 而不是 `ps`：失败路径恰恰是「容器已退出但没被删」——只看运行中的容器
// 会把这个最需要发现的残留形态漏掉。
func countServeContainers(t *testing.T, programID string) int {
	t.Helper()
	out := strings.TrimSpace(string(mustRun(t, "docker", "ps", "-a",
		"--filter", "name=rsi-serve-"+programID, "--format", "{{.Names}}")))
	if out == "" {
		return 0
	}
	return len(strings.Split(out, "\n"))
}

// evalNetworkContainerCount 返回某网络当前连着几个容器（取不到网络返回 -1）。
//
// 用它而不是「network rm 是否成功」判「网络里还有没有东西」：rm 成功也可能是因为
// docker 版本差异允许删空网络，判据必须直接读连接数。
func evalNetworkContainerCount(t *testing.T, name string) int {
	t.Helper()
	out, err := mustRunErr("docker", "network", "inspect", "--format", "{{len .Containers}}", name)
	if err != nil {
		if isNoSuchNetwork(out) {
			return -1
		}
		t.Fatalf("inspect 网络 %s 失败: %v\n%s", name, err, out)
	}
	var n int
	if _, scanErr := fmt.Sscanf(strings.TrimSpace(out), "%d", &n); scanErr != nil {
		t.Fatalf("解析网络 %s 的容器数失败（输出 %q）: %v", name, out, scanErr)
	}
	return n
}

// assertNoServeResidue 断言「本次用例没留下 serve 容器与压测网络」。
//
// 这是每条真机失败路径用例的**收尾判据**：没有它，「容器清理了」只是代码注释里的说法。
//
// ★ 判据按**本用例自己的** programID / taskID 精确匹配，不扫全机：
// `go test ./internal/...` 会并行跑多个包（benchmark / optimizer 的真机用例也用
// js-serve-demo 这个载体），全局扫描会把别人正在跑的容器/网络算成本用例的残留（假红）。
func assertNoServeResidue(t *testing.T, programID, taskID string) {
	t.Helper()
	if programID != "" {
		if n := countServeContainers(t, programID); n != 0 {
			names := strings.TrimSpace(string(mustRun(t, "docker", "ps", "-a",
				"--filter", "name=rsi-serve-"+programID, "--format", "{{.Names}}|{{.Status}}")))
			t.Fatalf("残留 %d 个 serve 容器（programID=%s）：\n%s", n, programID, names)
		}
	}
	if taskID != "" {
		netName := EvalNetworkName(taskID)
		out := strings.TrimSpace(string(mustRun(t, "docker", "network", "ls",
			"--filter", "name=^"+netName+"$", "--format", "{{.Name}}")))
		if out != "" {
			t.Fatalf("残留压测网络 %s（应在任务收口处回收）", out)
		}
	}
}

// requireNoPreexistingServeResidue 在用例开始前确认**本文用例自己的**名字没被占用。
//
// 只看自己那一个 programID / taskID，不看全机：并行跑其它包的真机用例是正常情况，
// 那种情况下扫全机会把「别人正在跑」误判成「上次跑失败留下的残留」→ 无谓 SKIP。
// 而如果自己的名字真被占用（上一次本用例失败留下的容器），继续跑会误用别人的容器
// （假绿），因此那种情况必须 SKIP。
func requireNoPreexistingServeResidue(t *testing.T, programID, taskID string) {
	t.Helper()
	if programID != "" {
		if out := strings.TrimSpace(string(mustRun(t, "docker", "ps", "-a",
			"--filter", "name=rsi-serve-"+programID, "--format", "{{.Names}}"))); out != "" {
			t.Skipf("本用例的容器名已被占用（多半是上一次失败留下的残留，先清理再跑以免误判）：\n%s", out)
		}
	}
	if taskID != "" {
		netName := EvalNetworkName(taskID)
		if out := strings.TrimSpace(string(mustRun(t, "docker", "network", "ls",
			"--filter", "name=^"+netName+"$", "--format", "{{.Name}}"))); out != "" {
			t.Skipf("本用例的网络名已被占用（上一次残留）：%s", out)
		}
	}
}

// mustRunErr 执行命令并返回合并输出与错误（不 Fatal，供需要自己判错的场景用）。
func mustRunErr(bin string, args ...string) (string, error) {
	out, err := exec.Command(bin, args...).CombinedOutput()
	return string(out), err
}

// TestRealDockerEvalNetworkIsTaskScopedAndRecyclable 验证 C10-4 的任务隔离在真机成立。
//
// 断言：
//  1. 两个不同 taskID 得到**不同**网络名，且都真的被 docker 创建；
//  2. 网络名含 taskID 的前缀（截断后），不含 taskID 的固定网络名会导致跨任务污染；
//  3. 空网络可以回收，回收后 `docker network ls` 不再命中（收尾判据）。
func TestRealDockerEvalNetworkIsTaskScopedAndRecyclable(t *testing.T) {
	requireRealDockerContainer(t, realHeartbeatImage)
	suffix := time.Now().UnixNano()
	taskA := fmt.Sprintf("t05net-a-%d", suffix)
	taskB := fmt.Sprintf("t05net-b-%d", suffix)
	// 本用例不启容器，只关心自己这两个网络名没被占用。
	requireNoPreexistingServeResidue(t, "", taskA)
	requireNoPreexistingServeResidue(t, "", taskB)

	ctx := context.Background()

	netA, err := EnsureEvalNetwork(ctx, taskA)
	if err != nil {
		t.Fatalf("EnsureEvalNetwork(%s) 失败: %v", taskA, err)
	}
	netB, err := EnsureEvalNetwork(ctx, taskB)
	if err != nil {
		t.Fatalf("EnsureEvalNetwork(%s) 失败: %v", taskB, err)
	}
	if netA.Name == netB.Name {
		t.Fatalf("不同 taskID 得到同一网络名 %q（C10-4 被破坏：并发任务会互相解析到对方容器）", netA.Name)
	}
	if wantA, wantB := EvalNetworkName(taskA), EvalNetworkName(taskB); netA.Name != wantA || netB.Name != wantB {
		t.Fatalf("网络名与 EvalNetworkName 不一致：got %q/%q want %q/%q", netA.Name, netB.Name, wantA, wantB)
	}

	// 真机确认两个网络都存在（Ensure 报告成功 != docker 里真有两个网络）。
	for _, name := range []string{netA.Name, netB.Name} {
		if n := evalNetworkContainerCount(t, name); n != 0 {
			t.Fatalf("新建网络 %s 里应没有容器，实际 %d 个", name, n)
		}
	}
	t.Logf("[C10-4] 两个任务各自拿到独立网络: %s / %s", netA.Name, netB.Name)

	// 收尾判据：空网络可回收，且回收后不再出现在 docker network ls 里。
	for _, net := range []*EvalNetwork{netA, netB} {
		if rmErr := net.Remove(ctx); rmErr != nil {
			t.Fatalf("空网络 %s 回收失败: %v", net.Name, rmErr)
		}
		if n := evalNetworkContainerCount(t, net.Name); n != -1 {
			t.Fatalf("网络 %s 已 Remove 但仍能被 inspect 到（连接数 %d）", net.Name, n)
		}
	}
	assertNoServeResidue(t, "", taskA)
	assertNoServeResidue(t, "", taskB)
}

// TestRealDockerServeStartFailureLeavesNoResidue 覆盖失败路径「启动失败」。
//
// 场景：容器命令跑完就退出（等价于适配器漏了 --mode=serve 的真实事故形态）。
// 断言：
//  1. StartServe 返回 error（不能报成功）；
//  2. 错误信息带可操作提示（含退出码 / 日志尾巴，排障靠它）；
//  3. `docker ps -a` 里**没有**残留容器（cleanupContainer 真的执行了）；
//  4. 句柄为 nil（调用方不会拿到一个「成功」的假句柄去做后续操作）。
func TestRealDockerServeStartFailureLeavesNoResidue(t *testing.T) {
	requireRealDockerContainer(t, realHeartbeatImage)

	programID := "t05-start-fail"
	taskID := fmt.Sprintf("t05-start-fail-%d", time.Now().UnixNano())
	requireNoPreexistingServeResidue(t, programID, taskID)
	workDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	h, err := StartServe(ctx, ServeRequest{
		Key:       programID + "|" + workDir,
		ProgramID: programID,
		TaskID:    taskID,
		Env: &Environment{
			Kind:    EnvDocker,
			Image:   realHeartbeatImage,
			WorkDir: "/rsi/work",
		},
		HostWorkDir: workDir,
		// 跑完立即以 0 退出：容器「启动成功」但服务随即消失，就绪门禁必须判失败。
		ContainerCommand: `node -e "process.exit(0)"`,
		Endpoint:         &ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
		ReadyTimeout:     20 * time.Second,
	})
	if err == nil {
		// 万一真的起来了，也必须先把容器清掉再报错，避免污染后续用例。
		if h != nil {
			_ = StopServe(context.Background(), h, time.Second)
		}
		t.Fatalf("容器命令立即退出时 StartServe 必须失败，实际返回成功句柄 %+v", h)
	}
	if h != nil {
		t.Fatalf("StartServe 失败时句柄必须为 nil（否则调用方会拿假句柄继续跑），实际 %+v", h)
	}
	t.Logf("[启动失败] StartServe 错误（真机原文）：%v", err)
	if !strings.Contains(err.Error(), "容器") {
		t.Errorf("错误信息应说明是容器启动/就绪问题，实际: %v", err)
	}

	assertNoServeResidue(t, programID, taskID)
	t.Log("[启动失败] 收尾确认：无残留容器、无残留压测网络")
}

// TestRealDockerServeReadyTimeoutLeavesNoResidue 覆盖失败路径「就绪门禁超时」。
//
// 场景：进程活着、不监听任何端口（L2 端口探活永远失败），就绪门禁必须超时并清理容器。
// 这条与上一条的区别：上一条是「进程死了」，这条是「进程活着但没在服务」——
// 后者用日志心跳判据会被误判为健康（这正是 C10-1 保留端口发布的原因）。
func TestRealDockerServeReadyTimeoutLeavesNoResidue(t *testing.T) {
	requireRealDockerContainer(t, realHeartbeatImage)

	programID := "t05-ready-timeout"
	taskID := fmt.Sprintf("t05-ready-timeout-%d", time.Now().UnixNano())
	requireNoPreexistingServeResidue(t, programID, taskID)
	workDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	started := time.Now()
	h, err := StartServe(ctx, ServeRequest{
		Key:       programID + "|" + workDir,
		ProgramID: programID,
		TaskID:    taskID,
		Env: &Environment{
			Kind:    EnvDocker,
			Image:   realHeartbeatImage,
			WorkDir: "/rsi/work",
		},
		HostWorkDir: workDir,
		// 进程一直活着、持续打日志，但**不监听端口**：L2 探活永远失败。
		ContainerCommand: `node -e "setInterval(() => console.log(JSON.stringify({status:'running'})), 500)"`,
		Endpoint:         &ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
		ReadyTimeout:     8 * time.Second,
	})
	elapsed := time.Since(started)
	if err == nil {
		if h != nil {
			_ = StopServe(context.Background(), h, time.Second)
		}
		t.Fatalf("端口未监听时 StartServe 必须因就绪超时失败，实际返回成功句柄 %+v", h)
	}
	t.Logf("[就绪超时] 耗时 %s，错误原文：%v", elapsed.Round(time.Millisecond), err)
	// 就绪门禁必须真的等（而不是立刻判死），否则「启动慢但正常」的程序会被误杀。
	if elapsed < 5*time.Second {
		t.Errorf("就绪门禁提前放弃（耗时 %s < ReadyTimeout 8s）：慢启动的正常程序会被误判为失败", elapsed)
	}
	if !strings.Contains(err.Error(), "就绪") && !strings.Contains(err.Error(), "ready") {
		t.Logf("提示：错误文案未包含「就绪/ready」字样，排障时更难定位（不视为失败，仅记录）: %v", err)
	}

	assertNoServeResidue(t, programID, taskID)
	t.Log("[就绪超时] 收尾确认：无残留容器、无残留压测网络")
}

// TestRealDockerServeCrashMidRunLeavesNoResidue 覆盖失败路径「采样中途 serve 崩溃」。
//
// 场景：serve 已在任务网络中正常运行，采样期间被外部 `docker kill` 掉。
// 断言：
//  1. `CheckServeHealth` 立刻变 UNHEALTHY（不能对着死容器报 HEALTHY）；
//  2. `StopServe` 对已死容器幂等（返回 nil，不因「容器不存在」报错）；
//  3. 网络里不再挂着这个容器（能回收），且无容器/网络残留。
func TestRealDockerServeCrashMidRunLeavesNoResidue(t *testing.T) {
	requireRealDockerContainer(t, realHeartbeatImage)

	programID := "t05-crash"
	workDir := t.TempDir()
	taskID := fmt.Sprintf("t05-crash-%d", time.Now().UnixNano())
	requireNoPreexistingServeResidue(t, programID, taskID)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	net, err := EnsureEvalNetwork(ctx, taskID)
	if err != nil {
		t.Fatalf("EnsureEvalNetwork 失败: %v", err)
	}
	defer func() {
		if rmErr := net.Remove(context.Background()); rmErr != nil {
			t.Logf("[cleanup] 网络回收未成功（best effort）: %v", rmErr)
		}
	}()

	// 用真实 js-demo 起 HTTP serve（有端口 → 走 L2 探活，与生产同一条判据）。
	jsDir, pathErr := filepath.Abs(filepath.Join("..", "..", "examples", "js-demo"))
	if pathErr != nil {
		t.Fatalf("解析 examples/js-demo 失败: %v", pathErr)
	}
	if _, statErr := os.Stat(filepath.Join(jsDir, "index.js")); statErr != nil {
		t.Skipf("examples/js-demo/index.js 不存在（需要完整仓库检出）: %v", statErr)
	}

	h, err := StartServe(ctx, ServeRequest{
		Key:              programID + "|" + workDir,
		ProgramID:        programID,
		TaskID:           taskID,
		Env:              &Environment{Kind: EnvDocker, Image: realHeartbeatImage, WorkDir: "/rsi/work", CPULimit: 1},
		HostWorkDir:      jsDir,
		ContainerCommand: "node index.js --mode=serve --port=8080",
		Endpoint:         &ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
		ReadyTimeout:     90 * time.Second,
		NetworkOverride:  net.Name,
	})
	if err != nil {
		t.Fatalf("前置：serve 启动失败（真机验证需要能跑通的基线）: %v", err)
	}
	t.Logf("[采样中崩溃] serve 就绪：name=%s host_port=%d network=%s",
		h.Container.Name, h.Container.HostPort, h.Network)

	health, detail := CheckServeHealth(ctx, h)
	if health != HealthHealthy {
		_ = StopServe(context.Background(), h, time.Second)
		t.Fatalf("崩溃前应 HEALTHY，实际 %s（detail=%s）", health, detail)
	}
	if n := evalNetworkContainerCount(t, net.Name); n != 1 {
		t.Errorf("serve 应在任务网络里（期望 1 个容器），实际 %d 个", n)
	}

	// 模拟采样期间崩溃：直接从外部 kill。
	if out, killErr := exec.Command("docker", "kill", h.Container.Name).CombinedOutput(); killErr != nil {
		t.Fatalf("docker kill %s 失败: %v\n%s", h.Container.Name, killErr, out)
	}
	// docker kill 是异步的，等容器真的停下（最多 15s）。
	deadline := time.Now().Add(15 * time.Second)
	for {
		out := strings.TrimSpace(string(mustRun(t, "docker", "inspect",
			"--format", "{{.State.Running}}", h.Container.Name)))
		if out == "false" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("docker kill 后容器仍在运行（State.Running=%q）", out)
		}
		time.Sleep(200 * time.Millisecond)
	}

	health2, detail2 := CheckServeHealth(ctx, h)
	t.Logf("[采样中崩溃] kill 后 CheckServeHealth=%s detail=%s", health2, detail2)
	if health2 != HealthUnhealthy {
		_ = StopServe(context.Background(), h, time.Second)
		t.Fatalf("容器已被 kill 但健康判定仍是 %s（向引擎报告假 HEALTHY 会让失败窗口被当成有效数据）", health2)
	}

	// 收尾：StopServe 对已死容器必须幂等（B6「Stop 失败不影响结果，但也不能报错」）。
	if stopErr := StopServe(context.Background(), h, 5*time.Second); stopErr != nil {
		t.Fatalf("对已崩溃容器 StopServe 失败（必须幂等）: %v", stopErr)
	}
	if stopErr := StopServe(context.Background(), h, 5*time.Second); stopErr != nil {
		t.Fatalf("StopServe 第二次调用失败（必须幂等）: %v", stopErr)
	}
	if n := evalNetworkContainerCount(t, net.Name); n != 0 {
		t.Fatalf("容器已停止但仍在网络 %s 里（连接数 %d），后续 network rm 会失败", net.Name, n)
	}
	if rmErr := net.Remove(ctx); rmErr != nil {
		t.Fatalf("容器停止后网络应可回收: %v", rmErr)
	}
	assertNoServeResidue(t, programID, taskID)
	t.Log("[采样中崩溃] 收尾确认：健康判定已转 UNHEALTHY、Stop 幂等、网络已回收、无残留")
}

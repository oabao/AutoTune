package controlplanewiring

// 本文件是**生产路径真的能激活 serve** 的真机证据（原
// internal/controlplane/runner_serve_eval_test.go 的 TestRealServeModeActivatesThroughControlplane）。
//
// 迁出理由（J2）：它要拉起真实 node 容器 + 真实 rsi-loadgen，桩无法替代。
//
// 改写说明（p1b-design §3.8）：原用例直接调 `r.execute`（未导出）。迁出后改用
// **生产入口**：Runner.Create → 轮询 Runner.Get → Runner.EventHistory。
// 这不是让步而是升级 —— 原来验的是「内部函数能跑通」，现在验的是
// 「用户点一下能跑通」。
//
// 它跑的是完整的生产装配：
//
//	Runner.Create → controlplane.execute（模式判定 + 注入 ServeRunner）
//	  → optimizer.Engine.Run
//	  → ServeEvaluator（建网络判定 / Start / 句柄 / defer Stop）
//	  → benchmark.Engine.RunServe（真 rsi-loadgen 发压 + 真 cgroup 采样）
//	  → Evaluate → Report → task.Baseline / task.Candidates
//
// 断言的核心是**指标名**：serve 模式的指标由平台独立产出（latency_p99_ms / throughput /
// cpu_seconds），once 模式由被测程序自报（latency_ms / memory_bytes）。因此基线里出现
// serve 指标名，等价于「这条链真的走到了 serve 采样」，而不是「判定 serve 却按 once 跑」。
//
// 门禁：RSI_REAL_DOCKER=1（缺项明确 SKIP，绝不静默 PASS）。
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./tests/controlplanewiring/ \
//	    -run TestRealServeModeActivatesThroughControlplane -v -timeout 20m

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/optimizer"
)

// realServeImage 是真机用例的被测程序镜像（本机已存在的 node 镜像）。
const realServeImage = "docker.1ms.run/library/node:20-alpine"

// realServeTaskTimeout 是轮询 Runner.Get 的上限。
//
// 为什么不是 20m（go test 的 -timeout）：任务本身在几分钟内必然出结果
// （Rounds=3、单窗口 2s）；给一个显式的轮询上限，超时信息能直接指出
// 「任务没结束」而不是让 go test 打死整个进程、丢掉已收集的诊断输出。
const realServeTaskTimeout = 15 * time.Minute

// requireRealServeChain 校验真机链路的前置条件，缺任何一项都明确 SKIP（绝不静默 PASS）。
//
// 四个前置：
//  1. RSI_REAL_DOCKER=1（常规 go test 不该拉起容器）；
//  2. docker CLI 与 daemon 可用；
//  3. 本地已有 node 镜像（真机验证不自动拉取，避免卡在网络上）；
//  4. bin/ 下有当前平台的 rsi-loadgen 产物（压测客户端）。
func requireRealServeChain(t *testing.T) {
	t.Helper()
	if strings.TrimSpace(os.Getenv("RSI_REAL_DOCKER")) != "1" {
		t.Skip("需 RSI_REAL_DOCKER=1 才跑真机 serve 链路验证（常规 go test 不应拉起容器）")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("找不到 docker CLI，跳过真机验证: %v", err)
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("docker daemon 不可用，跳过真机验证: %v\n%s", err, out)
	}
	if out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", realServeImage).CombinedOutput(); err != nil {
		t.Skipf("本地缺少镜像 %s（真机验证不自动拉取）: %v\n%s", realServeImage, err, out)
	}
	binDir, err := filepath.Abs(filepath.Join("..", "..", "bin"))
	if err != nil {
		t.Fatalf("解析仓库 bin 目录失败: %v", err)
	}
	t.Setenv(adapter.LoadgenDirEnv, binDir)
	artifact, resolveErr := adapter.ResolveLoadgen(nil)
	if resolveErr != nil {
		t.Skipf("压测器产物不可用（%v）：先执行 make build-loadgen", resolveErr)
	}
	if artifact == nil {
		t.Skip("bin/ 下没有当前平台的 rsi-loadgen 产物（bin 不入库）：先执行 make build-loadgen")
	}
	t.Logf("压测客户端产物: %s", artifact.Path)
}

// waitTaskSettled 轮询 Runner.Get 直到任务进入终态，返回**Create 注册的那个实例**。
//
// 为什么要轮询而不是一次 Get：Create 是**异步**入口（返回 TaskID 后由后台 goroutine
// 执行），而真机一次 serve 评测要跑 3 轮窗口 —— 直接 Get 只会读到 CREATED/RUNNING。
//
// ★ created 必须是 Create 的返回值：身份基准只能是「注册时的那个对象」。
//
// 基准若取自**第一次 Get**，那条断言只证明「连续 Get 返回同一指针」——
// 若 Get 从一开始就返回同一个替代实例（例如内存未命中、每次都读同一份 DB 副本），
// 它照样通过，而 runner 真正改写的那个对象一次都没被看过。
// 更隐蔽的是：首次 Get 已终态时，原先「首次只赋值、从第二次才比较」的写法
// **一次比较都不会执行**（真机 serve 用例恰恰可能首次 Get 就接近/已是终态）。
// P1b 第三轮复审指出，两处都成立。
func waitTaskSettled(t *testing.T, r *controlplane.Runner, taskID string, created *controlplane.Task) *controlplane.Task {
	t.Helper()
	deadline := time.Now().Add(realServeTaskTimeout)
	for {
		task, ok := r.Get(taskID)
		if !ok {
			t.Fatalf("任务 %s 不存在（Create 返回了 ID 但注册表里没有）", taskID)
		}
		// ★ 从**第一次** Get 起就比身份，不设「首次跳过」的豁免。
		if task != created {
			t.Fatalf("Runner.Get 返回了另一个 *Task 实例（期望始终是 Create 返回的那个对象）：" +
				"后续断言会读静态副本而不是 runner 正在改写的任务")
		}
		switch task.Status {
		case "COMPLETED", "FAILED", "CANCELED":
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("任务 %s 在 %s 内没有结束（状态仍为 %s）\n事件:\n%s",
				taskID, realServeTaskTimeout, task.Status, eventMessages(task))
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// eventMessages 返回任务事件的全部文案（断言事件流用）。
func eventMessages(task *controlplane.Task) string {
	msgs := make([]string, 0, len(task.Events))
	for _, e := range task.Events {
		msgs = append(msgs, e.Message)
	}
	return strings.Join(msgs, "\n")
}

// TestRealServeModeActivatesThroughControlplane 是**生产路径真的能激活 serve** 的证据。
func TestRealServeModeActivatesThroughControlplane(t *testing.T) {
	requireRealServeChain(t)
	// 窗口时长 / 预热压到开发调试口径（F-补6：环境变量是显式覆盖，允许短于默认）：
	// Rounds 仍必须是 3（C10-2 硬门槛，不可下调），单窗口 2s 让真机跑得快。
	t.Setenv(benchmark.ServeWarmupEnv, "1")
	t.Setenv(benchmark.ServeWindowEnv, "2")

	// 被测工程用仓库内的 examples/js-demo（真程序，不是伪服务）：它的 / 返回
	// correctness + checksum，满足 serve 探针「确定性 + 业务自校验」的强制契约。
	// registry 的 workDir 是**仓库根**：内置程序的 BuildSpec.SourceDir（examples/js-demo）
	// 由适配器自行拼接，这里直接给 js-demo 目录会得到重复路径。
	workDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("解析仓库根目录失败: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(workDir, "examples", "js-demo", "index.js")); statErr != nil {
		t.Fatalf("examples/js-demo/index.js 不存在（真机验证需要仓库完整检出）: %v", statErr)
	}

	reg := controlplane.NewRegistryWithAdapters(workDir, filepath.Join(t.TempDir(), "demo"),
		bootstrap.Builtins(), bootstrap.Programs()...)
	// 被测程序在容器里跑（serve 的第三道条件）；客户端留 nil = 平台本机执行，
	// 目标地址走 127.0.0.1:<HostPort>（不变量 C10-1 的唯一入口）。
	reg.SetProgramEnvironments("js-demo", &adapter.ProgramEnvironments{
		Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: realServeImage, MemLimitMB: 512},
	})
	// resolver = nil ⇒ 走无模型回退路径（默认部署路径）
	r := controlplane.NewRunner(reg, nil, nil, nil)

	task, err := r.Create(controlplane.CreateTaskRequest{
		ProgramID: "js-demo",
		// minimize 用 serve 侧指标名：这是「真的按 serve 口径采到了数据」的直接证据。
		Goal:   controlplane.Goal{Minimize: []string{"latency_p99_ms"}, MaxExperiments: 1},
		Rounds: 3,
	})
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	taskID := task.TaskID

	// 传 Create 的返回值作为身份基准：它正是 runner 存进 tasks 并交给后台 goroutine
	// 改写的那个实例（runner.go 的 Create 末尾 `r.tasks[id] = task` + `go r.run(task, req)`）。
	// 因此 settled 与 task 指针相同 —— 下游全部断言读的就是 runner 一直在改写的那个对象。
	settled := waitTaskSettled(t, r, taskID, task)
	status, errMsg, baseline, candidates := settled.Status, settled.Error, settled.Baseline, settled.Candidates
	msgs := eventMessages(settled)
	// 事件历史走导出 API（证明「用户能在前端看到同样的证据」）。
	history, ok := r.EventHistory(taskID)
	if !ok {
		t.Fatalf("EventHistory 应能取到任务 %s 的事件（任务已结束）", taskID)
	}
	if joined := eventHistoryMessages(history); joined != msgs {
		t.Logf("提示：EventHistory 文案与 task.Events 不一致（不影响本用例断言）\nhistory=%s", joined)
	}

	if status != "COMPLETED" {
		t.Fatalf("任务应 COMPLETED，实际 %s（错误：%s）\n事件:\n%s", status, errMsg, msgs)
	}
	// ① 基线必须是 serve 口径（平台独立采样产出），不是 once 的自报指标。
	for _, name := range []string{"latency_p99_ms", "throughput", benchmark.MetricCPUSeconds} {
		if _, ok := baseline[name]; !ok {
			t.Fatalf("基线缺少 serve 指标 %q（说明没走 serve 采样），实际基线: %v", name, baseline)
		}
	}
	if _, isOnce := baseline["latency_ms"]; isOnce {
		t.Fatalf("基线出现了 once 自报指标 latency_ms（说明基线走的是 once 路径），实际基线: %v", baseline)
	}
	// ② 候选也必须拿到 serve 指标（同口径）。
	if len(candidates) == 0 {
		t.Fatalf("应至少产出 1 个候选，实际 0\n事件:\n%s", msgs)
	}
	if _, ok := candidates[0].Metrics["latency_p99_ms"]; !ok {
		t.Fatalf("候选缺少 serve 指标 latency_p99_ms，实际: %v", candidates[0].Metrics)
	}
	// ③ 事件流必须体现「判定 serve」且没有接线缺陷。
	if !strings.Contains(msgs, "serve 长驻") {
		t.Fatalf("事件流缺少 serve 模式判定事件:\n%s", msgs)
	}
	if strings.Contains(msgs, optimizer.ReasonNoServeRunner) {
		t.Fatalf("事件流出现接线缺陷（未注入 ServeRunner）:\n%s", msgs)
	}

	t.Logf("★ 生产路径 serve 激活成功：baseline=%v", baseline)
	t.Logf("   候选指标=%v 分类=%s", candidates[0].Metrics, candidates[0].Classification)

	// ④ 收尾干净：任务结束后不该残留本任务的 serve 容器。
	out, _ := exec.Command("docker", "ps", "-a", "--filter", "label=rsi.task="+taskID, "--format", "{{.Names}}").Output()
	if leftover := strings.TrimSpace(string(out)); leftover != "" {
		t.Fatalf("任务结束后仍有 serve 容器残留（回收链没生效）: %s", leftover)
	}
}

// eventHistoryMessages 把 EventHistory 的返回拼成与 eventMessages 同构的文本。
func eventHistoryMessages(events []controlplane.AgentEvent) string {
	msgs := make([]string, 0, len(events))
	for _, e := range events {
		msgs = append(msgs, e.Message)
	}
	return strings.Join(msgs, "\n")
}

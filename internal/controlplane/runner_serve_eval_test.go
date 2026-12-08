package controlplane

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
)

// 本文件覆盖 controlplane 组装处的 serve 接线（PR-B2）：
//
//  1. 任务专属压测网络的回收**发生在容器回收之后**（顺序错了网络就删不掉）；
//  2. serve 能力成立但 worker 分发已启用 → 强制 once + **显式告警**（禁止静默丢弃）；
//  3. LLM 路径与无模型路径**都**注入 ServeRunner（漏注入会 emit「未注入 ServeRunner」）；
//  4. once 判定必须带具体原因（F-补1）。
//
// 手法：
//   - 回收顺序用包级 seam（reapTaskServeContainers / removeTaskEvalNetwork）记录调用序列，
//     不需要 docker；
//   - 路径注入用**中性桩**适配器注册表 + 假 docker（RSI_DOCKER_BIN），
//     让 execute 真的走完「模式判定 → 事件 → 基线」再失败，从而能断言事件流。

// jsDemoProject 在临时目录里铺一个「能被 js 适配器分析」的最小工程。
//
// 只要 package.json + 入口文件就够：js 适配器的可调参数来自静态 manifest，
// 不依赖源码内容（Discover 只看工程结构）。
func jsDemoProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"),
		[]byte(`{"name":"js-demo","version":"1.0.0","main":"index.js"}`), 0o644); err != nil {
		t.Fatalf("写入 package.json 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte("console.log('{}');\n"), 0o644); err != nil {
		t.Fatalf("写入 index.js 失败: %v", err)
	}
	return dir
}

// newServeCapableRunner 构造一个「js-demo 可走 serve」的 Runner（默认无模型 = 回退路径）。
//
// 为什么用桩而不是真实 js 适配器：Core 不得 import 具体 Adapter（positioning §10.1），
// 因此包内只能用桩。**但桩必须满足 serve 三重条件**（LoadDriver + ServeEndpoint +
// runtime=docker），否则这些用例会静默退化成 once 路径而仍然 PASS ——
// 这是本批最危险的改桩点，反向验证见 p1b-design §6.7(b)。
// 真实适配器上的同型证据在 tests/controlplanewiring（real_serve_eval_test.go）。
func newServeCapableRunner(t *testing.T, resolver llm.Resolver) (*Runner, *Task) {
	t.Helper()
	workDir := jsDemoProject(t)
	reg := NewRegistryWithAdapters(workDir, filepath.Join(t.TempDir(), "demo"), stubAdapterRegistry(t))
	// runtime 是容器 ⇒ 满足 serve 的第三道条件。
	reg.SetProgramEnvironments("js-demo", &adapter.ProgramEnvironments{
		Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:20-alpine"},
	})
	r := NewRunner(reg, resolver, nil, nil)
	const taskID = "task-serve-eval"
	task := &Task{TaskID: taskID, ProgramID: "js-demo", Status: "CREATED", Events: []AgentEvent{}}
	r.mu.Lock()
	r.tasks[taskID] = task
	r.brokers[taskID] = newEventBroker()
	r.mu.Unlock()
	return r, task
}

// eventMessages 返回任务事件的全部文案（断言事件流用）。
func eventMessages(task *Task) string {
	msgs := make([]string, 0, len(task.Events))
	for _, e := range task.Events {
		msgs = append(msgs, e.Message)
	}
	return strings.Join(msgs, "\n")
}

// withReleaseSeams 临时替换回收动作的 seam，返回调用序列的记录器。
func withReleaseSeams(t *testing.T) *[]string {
	t.Helper()
	var order []string
	oldReap, oldRemove := reapTaskServeContainers, removeTaskEvalNetwork
	t.Cleanup(func() {
		reapTaskServeContainers, removeTaskEvalNetwork = oldReap, oldRemove
	})
	reapTaskServeContainers = func(*adapter.Context, string) { order = append(order, "containers") }
	removeTaskEvalNetwork = func(context.Context, string) error {
		order = append(order, "network")
		return nil
	}
	return &order
}

// TestReleaseTaskServeResourcesReapsContainersBeforeNetwork 钉住回收顺序。
//
// 为什么顺序这么重要：网络里还有容器端点时 `docker network rm` 必然失败
// （error while removing network: has active endpoints），于是网络留下来只能等 TTL。
// 而「顺序错」的表现只是日志里一条 warn —— 在真实环境里几乎不可观测，因此必须由测试钉死。
func TestReleaseTaskServeResourcesReapsContainersBeforeNetwork(t *testing.T) {
	order := withReleaseSeams(t)
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)

	r.releaseTaskServeResources(&adapter.Context{ProgramID: "js-demo"}, "task-abcdef123456", true)

	got := strings.Join(*order, ",")
	if got != "containers,network" {
		t.Fatalf("回收顺序必须是「先容器、后网络」，实际 %q", got)
	}
}

// TestReleaseTaskServeResourcesSkipsNetworkInOnceMode 证明 once 任务不碰网络。
func TestReleaseTaskServeResourcesSkipsNetworkInOnceMode(t *testing.T) {
	order := withReleaseSeams(t)
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)

	r.releaseTaskServeResources(&adapter.Context{ProgramID: "js-demo"}, "task-once-1", false)

	if got := strings.Join(*order, ","); got != "containers" {
		t.Fatalf("once 模式只回收容器（不碰网络），实际 %q", got)
	}
}

// TestReleaseTaskServeResourcesWarnOnRemoveFailure 证明删网络失败只告警、不 panic 不阻塞。
func TestReleaseTaskServeResourcesWarnOnRemoveFailure(t *testing.T) {
	order := withReleaseSeams(t)
	// 让删除失败：模拟「仍有容器连接」这一预期内的失败。
	removeTaskEvalNetwork = func(context.Context, string) error {
		*order = append(*order, "network")
		return errors.New("error while removing network: has active endpoints")
	}
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)

	// 不该 panic；顺序仍必须是先容器后网络。
	r.releaseTaskServeResources(&adapter.Context{ProgramID: "js-demo"}, "task-abcdef123456", true)
	if got := strings.Join(*order, ","); got != "containers,network" {
		t.Fatalf("回收顺序必须保持「先容器、后网络」，实际 %q", got)
	}
}

// TestExecuteEmitsServeDispatchConflict 证明「有 serve 能力但分发已启用」被强制降级且**有事件**。
//
// F-补1 的核心诉求：判定结果不是 serve 时，用户必须能看到**具体原因**与**修法**。
// 这里同时断言：任务仍按业务错误（goal 非法）失败，而不是被这条降级影响。
func TestExecuteEmitsServeDispatchConflict(t *testing.T) {
	logPath := installFakeGCDocker(t)
	r, task := newServeCapableRunner(t, nil)
	// 分发通道非 nil ⇒ 第四道闸生效，serve 能力被挡下。
	r.SetDispatcher(worker.NewDispatcher(nil))

	r.execute(task, CreateTaskRequest{ProgramID: "js-demo", Goal: Goal{}, Rounds: 1}, nil)

	msgs := eventMessages(task)
	if !strings.Contains(msgs, benchmark.ReasonWorkerDispatchEnabled) {
		t.Fatalf("serve+分发互斥必须 emit 含 %q 的事件，实际事件:\n%s", benchmark.ReasonWorkerDispatchEnabled, msgs)
	}
	if !strings.Contains(msgs, "强制回退 once") {
		t.Fatalf("事件必须说明已强制回退 once（禁止静默丢弃），实际事件:\n%s", msgs)
	}
	r.mu.RLock()
	st, errMsg := task.Status, task.Error
	r.mu.RUnlock()
	if st != "FAILED" {
		t.Fatalf("任务应因业务错误失败（goal 非法），实际状态 %q", st)
	}
	if !strings.Contains(errMsg, "minimize") {
		t.Fatalf("失败原因应是 goal 校验错误，实际 %q", errMsg)
	}
	// 降级为 once 时不该建/删任务网络：容器回收仍应发生（证明用了假 docker 的这条路径真的走完）。
	if log := readFakeGCDockerLog(t, logPath); !strings.Contains(log, "rsi.task="+task.TaskID) {
		t.Fatalf("once 路径仍应做容器回收，实际 docker 调用:\n%s", log)
	}
}

// TestExecuteInjectsServeRunnerOnFallbackPath 证明**无模型回退路径**注入 ServeRunner。
//
// 断言手法：serve 模式事件必须出现，而「未注入 ServeRunner」这条接线缺陷事件必须**不**出现。
// 后者正是「判定 serve 但没接线」的唯一可观测信号，因此是最直接的反证。
func TestExecuteInjectsServeRunnerOnFallbackPath(t *testing.T) {
	installFakeGCDocker(t)
	// 就绪门禁压到 1s：假 docker 不会真的起容器，正常路径就是「就绪失败」→ 基线失败 → 任务 FAILED。
	t.Setenv("RSI_SERVE_READY_TIMEOUT", "1s")
	r, task := newServeCapableRunner(t, nil)

	r.execute(task, CreateTaskRequest{
		ProgramID: "js-demo",
		Goal:      Goal{Minimize: []string{"latency_p99_ms"}, MaxExperiments: 1},
		Rounds:    1,
	}, nil)

	msgs := eventMessages(task)
	if !strings.Contains(msgs, "serve 长驻") {
		t.Fatalf("回退路径必须判定 serve 并 emit 模式事件，实际事件:\n%s", msgs)
	}
	if strings.Contains(msgs, optimizer.ReasonNoServeRunner) {
		t.Fatalf("回退路径漏注入 ServeRunner（出现了接线缺陷事件），实际事件:\n%s", msgs)
	}
	// 基线在 serve 模式下失败 ⇒ 任务 FAILED（没有可信基线不能继续）。这条同时证明
	// 注入生效：未注入时会先回退 once，走的是自测量基线。
	r.mu.RLock()
	errMsg := task.Error
	r.mu.RUnlock()
	if !strings.Contains(errMsg, "基线") {
		t.Fatalf("基线失败原因应透出到任务错误，实际 %q", errMsg)
	}
}

// TestExecuteInjectsServeRunnerOnLLMPath 证明 **LLM 路径**同样注入 ServeRunner。
//
// 用「已启用但不可达」的模型网关：serve 基线在 LLM 第一次调用之前就会失败（假 docker），
// 因此本用例只验证组装与事件，不需要真的跑模型。
func TestExecuteInjectsServeRunnerOnLLMPath(t *testing.T) {
	installFakeGCDocker(t)
	t.Setenv("RSI_SERVE_READY_TIMEOUT", "1s")
	gw := llm.NewGateway(map[string]llm.Config{
		llm.RoleDefault: {BaseURL: "http://127.0.0.1:9/v1", Model: "stub", APIFormat: llm.FormatOpenAI},
	})
	r, task := newServeCapableRunner(t, gw)

	r.execute(task, CreateTaskRequest{
		ProgramID: "js-demo",
		Goal:      Goal{Minimize: []string{"latency_p99_ms"}, MaxExperiments: 1},
		Rounds:    1,
	}, nil)

	msgs := eventMessages(task)
	if !strings.Contains(msgs, "serve 长驻") {
		t.Fatalf("LLM 路径必须判定 serve 并 emit 模式事件，实际事件:\n%s", msgs)
	}
	if strings.Contains(msgs, optimizer.ReasonNoServeRunner) {
		t.Fatalf("LLM 路径漏注入 ServeRunner（出现了接线缺陷事件），实际事件:\n%s", msgs)
	}
	if !strings.Contains(msgs, "已启用 LLM 多 Agent 自回归模式") {
		t.Fatalf("本用例应真的走 LLM 路径，实际事件:\n%s", msgs)
	}
}

// TestExecuteOnceModeEmitsReason 覆盖 F-补1 的 once 侧：必须带具体 reason。
func TestExecuteOnceModeEmitsReason(t *testing.T) {
	// 不配 runtime 环境 ⇒ ResolveEvalMode 给出 ReasonNoRuntimeEnv。
	installFakeGCDocker(t)
	reg := NewRegistryWithAdapters(jsDemoProject(t), filepath.Join(t.TempDir(), "demo"), stubAdapterRegistry(t))
	r := NewRunner(reg, nil, nil, nil)
	task := &Task{TaskID: "task-once-reason", ProgramID: "js-demo", Status: "CREATED", Events: []AgentEvent{}}
	r.mu.Lock()
	r.tasks[task.TaskID] = task
	r.brokers[task.TaskID] = newEventBroker()
	r.mu.Unlock()

	// goal 必须合法：模式判定发生在程序分析之后，而非法 goal 会在分析之前就中止。
	r.execute(task, CreateTaskRequest{
		ProgramID: "js-demo",
		Goal:      Goal{Minimize: []string{"latency_p99_ms"}, MaxExperiments: 1},
		Rounds:    1,
	}, nil)

	msgs := eventMessages(task)
	if !strings.Contains(msgs, "once 自测量") || !strings.Contains(msgs, benchmark.ReasonNoRuntimeEnv) {
		t.Fatalf("once 判定必须 emit 具体原因 %q，实际事件:\n%s", benchmark.ReasonNoRuntimeEnv, msgs)
	}
}

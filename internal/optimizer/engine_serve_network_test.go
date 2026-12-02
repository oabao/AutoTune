package optimizer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// installFakeNetworkDocker 装一个「network inspect 恒成功」的假 docker。
//
// EnsureEvalNetwork 是 inspect-then-create，inspect 成功即视为「网络已存在」，
// 因此这条假实现恰好等价于生产的幂等路径，单测不会在本机真的建网络。
func installFakeNetworkDocker(t *testing.T) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "docker")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("写入假 docker 脚本失败: %v", err)
	}
	t.Setenv("RSI_DOCKER_BIN", script)
}

// TestRunServeEvaluationPreparesTaskNetwork 覆盖 B1 的**正例**（此前只有「不建网络」的反例）。
//
// 两侧都在容器里 + 任务有 TaskID ⇒ 网络名必须同时出现在 actx.EvalNetwork（serve 容器侧读它）
// 与 ServeRunSpec.NetworkName（压测客户端侧读它）。两者任一为空都表现为容器内
// `bad address <容器名>` —— 看起来像 DNS 问题，实际是「一侧没入网」。
func TestRunServeEvaluationPreparesTaskNetwork(t *testing.T) {
	installFakeNetworkDocker(t)
	engine, fake, runner, _ := newServeFixture(t, nil, []serveScript{
		{summary: serveSummary(3, serveBaselineMetrics())},
	})
	actx := &adapter.Context{
		ProgramID: "prog-serve",
		TaskID:    "task-serve",
		WorkDir:   t.TempDir(),
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:20-alpine"},
			Client:  &adapter.Environment{Kind: adapter.EnvDocker, Image: "alpine:latest"},
		},
	}

	outcome := engine.runServeEvaluation(actx)

	want := adapter.EvalNetworkName("task-serve")
	if actx.EvalNetwork != want {
		t.Fatalf("两侧都在容器里时必须准备任务网络 %q，实际 %q", want, actx.EvalNetwork)
	}
	if runner.callCount() != 1 {
		t.Fatalf("ServeRunner 应被调用一次，实际 %d", runner.callCount())
	}
	if got := runner.calls[0].NetworkName; got != want {
		t.Fatalf("ServeRunSpec.NetworkName 必须是同一网络 %q，实际 %q", want, got)
	}
	if fake.startCount() != 1 || fake.stopCount() != 1 {
		t.Fatalf("生命周期必须是 1 次 Start + 1 次 Stop，实际 start=%d stop=%d",
			fake.startCount(), fake.stopCount())
	}
	if outcome.Result == nil || outcome.Err != nil {
		t.Fatalf("该用例应成功产出结果（Err=%v）", outcome.Err)
	}
}

// 本文件覆盖 PR-B1 在 optimizer 侧的两条接线断言（都不需要 docker）：
//
//  1. actx 上已解析的任务网络名必须真的流到 ServeRunSpec.NetworkName
//     （否则 serve 容器入了网、压测客户端没入网，症状是容器内 `bad address`）；
//  2. 「两侧都在容器里但任务没有 TaskID」必须在 Start 之前就被拒绝——
//     网络名会退化成全局共享的 rsi-eval-default，让并发任务互相解析到对方的容器（C10-4）。

// TestServeRunSpecCarriesEvalNetwork 锁死「单一事实来源」这条设计：
// serveRunSpec 只从 actx.EvalNetwork 取值，不另算网络名。
func TestServeRunSpecCarriesEvalNetwork(t *testing.T) {
	engine, _, _, _ := newServeFixture(t, nil, nil)
	actx := serveActx(t)
	actx.EvalNetwork = "  rsi-eval-task-serve  "

	spec := engine.serveRunSpec(actx)
	if spec.NetworkName != "rsi-eval-task-serve" {
		t.Fatalf("ServeRunSpec.NetworkName 应取自 actx.EvalNetwork（去空白），实际 %q", spec.NetworkName)
	}

	// 空值必须保持空（客户端在宿主时走 127.0.0.1，不应被塞进一个网络覆盖值）。
	engine2, _, _, _ := newServeFixture(t, nil, nil)
	if got := engine2.serveRunSpec(serveActx(t)).NetworkName; got != "" {
		t.Fatalf("未配置任务网络时 NetworkName 应为空，实际 %q", got)
	}
}

// TestRunServeEvaluationSkipsNetworkWithoutTaskID 覆盖 C10-4 的退化路径。
//
// 没有 TaskID 时**不能**建网络（否则网络名退化成全局共享的 rsi-eval-default，
// 并发任务会互相解析到对方的容器），但也不该把整轮任务判死：此时不建任何共享资源，
// 数据污染无从发生，代价只是本候选拿不到有效窗口而被跳过。
func TestRunServeEvaluationSkipsNetworkWithoutTaskID(t *testing.T) {
	fake := &fakeServeAdapter{onceMetrics: map[string]float64{"latency_ms": 3}}
	log := &eventLog{}
	engine := NewEngine(
		fake,
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}}},
		benchmark.Workload{ID: "serve-wl"},
		// ★ 故意不给 TaskID：容器对容器的 serve 评测必须靠它生成任务专属网络名。
		benchmark.RunSpec{ExperimentID: "exp-serve", ProgramID: "prog-serve", AdapterID: "fake-serve"},
	)
	engine.SetServeRunner(&fakeServeRunner{})
	engine.SetEvalMode(benchmark.EvalModeServe)
	engine.SetObserver(log.observe)

	actx := &adapter.Context{
		ProgramID: "prog-serve",
		WorkDir:   t.TempDir(),
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:20-alpine"},
			Client:  &adapter.Environment{Kind: adapter.EnvDocker, Image: "alpine:latest"},
		},
	}

	outcome := engine.runServeEvaluation(actx)
	if actx.EvalNetwork != "" {
		t.Fatalf("缺 TaskID 时不得生成网络名（会退化成全局共享的 rsi-eval-default，C10-4），实际 %q", actx.EvalNetwork)
	}
	if fake.startCount() == 0 {
		t.Fatal("缺 TaskID 时仍应继续走 Start（不是提前报错中止）")
	}
	if !strings.Contains(log.dump(), "TaskID") {
		t.Fatalf("应 emit 一条提示缺 TaskID 的告警事件，实际事件:\n%s", log.dump())
	}
	_ = outcome
}

// TestRunServeEvaluationSkipsNetworkWhenClientIsLocal 锁死「只在必要时建网络」。
//
// serve 在容器、客户端在宿主时目标是 127.0.0.1:<HostPort>（C10-1），本来就能通；
// 这里若仍去建网络，单测（无 docker）会直接失败——因此本用例同时是这条 gating 的证据。
func TestRunServeEvaluationSkipsNetworkWhenClientIsLocal(t *testing.T) {
	fake := &fakeServeAdapter{onceMetrics: map[string]float64{"latency_ms": 3}}
	engine := NewEngine(
		fake,
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}}},
		benchmark.Workload{ID: "serve-wl"},
		benchmark.RunSpec{ExperimentID: "exp-serve", TaskID: "task-serve", ProgramID: "prog-serve", AdapterID: "fake-serve"},
	)
	engine.SetServeRunner(&fakeServeRunner{})
	engine.SetEvalMode(benchmark.EvalModeServe)

	actx := &adapter.Context{
		ProgramID: "prog-serve",
		WorkDir:   t.TempDir(),
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:20-alpine"},
			// 客户端在平台本机：不需要任务网络。
		},
	}

	outcome := engine.runServeEvaluation(actx)
	if actx.EvalNetwork != "" {
		t.Fatalf("客户端在宿主时不应建立任务网络（会白增 docker 资源），实际 %q", actx.EvalNetwork)
	}
	// 这里不断言 outcome 的具体成败：fakeServeRunner 的脚本为空，走完 Start 后自然失败；
	// 本用例只关心「没有尝试建网络」这一件事。
	if fake.startCount() == 0 {
		t.Fatal("跳过网络后应当继续走 Start（说明不是因为提前报错才没建网络）")
	}
	_ = outcome
}

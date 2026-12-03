package benchmark

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"rsi-platform/internal/adapter"
)

// nilDriverForProbeTargetTest 是「只为构造运行计划」的最小驱动。
//
// newServeRunPlan 只调用 driver.ProbePath（取探针路径），不调用 BuildLoadPlan，
// 因此这里给一个空探针路径即可；用真实驱动会把用例变成真机用例（不必要）。
type nilDriverForProbeTargetTest struct{}

// BuildLoadPlan 不参与本用例（见类型注释）。
func (nilDriverForProbeTargetTest) BuildLoadPlan(ctx *adapter.Context, spec adapter.LoadSpec) (*adapter.LoadPlan, error) {
	return nil, nil
}

// ProbePath 返回空串 → newServeRunPlan 回落到 "/"。
func (nilDriverForProbeTargetTest) ProbePath(ctx *adapter.Context) string { return "" }

// VerifyProbe 不参与本用例。
func (nilDriverForProbeTargetTest) VerifyProbe(ctx *adapter.Context, body []byte) error { return nil }

// 本文件是 T05 真机验证发现的两个 P0 缺口的**无 docker 守卫**。
//
// 为什么真机用例之外还要这两条：真机用例需要 RSI_REAL_DOCKER=1 + 镜像 + 压测器产物，
// CI 的常规 `go test` 里它们是 SKIP。若只靠真机用例守卫，这两个回归可以在无人察觉的
// 情况下被改回来（都表现为「真机跑一次才发现」）。这两条用纯函数/纯结构断言把行为钉死，
// 常规测试里就跑得到。

// TestServeProbeTargetFallsBackToHostPortForDockerNetwork 锁定「平台侧探针不打容器名」。
//
// 背景（真机实测）：client=docker 时 ResolveLoadTarget 给出 `http://<容器名>:8080`，
// 那是给**客户端容器**用的地址；平台自己的探针进程在宿主，宿主 DNS 解析不到 task 网络
// 里的容器名 → 正确性前检必然失败 → 一个窗口都不跑。修法是探针改走 C10-1 保证的
// 127.0.0.1:<HostPort>（同一个容器同一个进程）。
func TestServeProbeTargetFallsBackToHostPortForDockerNetwork(t *testing.T) {
	handle := &adapter.ServeHandle{
		Kind: adapter.EnvDocker,
		Key:  "p|/work",
		Container: &adapter.ContainerHandle{
			Name:     "rsi-serve-p-abcdef01",
			HostPort: 32801,
		},
		Endpoint: &adapter.ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
	}
	clientEnv := &adapter.Environment{Kind: adapter.EnvDocker, Image: "alpine:latest"}

	plan, err := newServeRunPlan(nilDriverForProbeTargetTest{}, &adapter.Context{}, handle, ServeRunSpec{
		ClientEnv: clientEnv,
		Rounds:    3,
	})
	if err != nil {
		t.Fatalf("构造运行计划失败: %v", err)
	}

	// 压测窗口仍必须走客户端口径（容器名）——那才是客户端容器能解析的地址。
	if plan.target.Mode != adapter.LoadTargetModeDockerNetwork {
		t.Fatalf("压测目标应保持 docker-network 口径，实际 %q", plan.target.Mode)
	}
	if want := "http://rsi-serve-p-abcdef01:8080"; plan.target.BaseURL != want {
		t.Fatalf("压测目标应为 %q，实际 %q", want, plan.target.BaseURL)
	}
	// 探针必须改走宿主已发布端口。
	if plan.probeTarget.Mode != adapter.LoadTargetModeLocalLoopback {
		t.Fatalf("平台侧探针应改走 local-loopback（宿主 DNS 解析不到容器名），实际 mode=%q url=%q",
			plan.probeTarget.Mode, plan.probeTarget.BaseURL)
	}
	if want := "http://127.0.0.1:32801"; plan.probeTarget.BaseURL != want {
		t.Fatalf("探针地址应为 %q（C10-1 已发布端口），实际 %q", want, plan.probeTarget.BaseURL)
	}
}

// TestServeProbeTargetKeepsClientTargetWhenHostPortMissing 锁定「没有宿主端口时不改地址」。
//
// 为什么不改成「猜测别的地址」：HostPort==0 只可能出现在假执行器/手写句柄的单测里
// （真机由 C10-1 保证端口发布）。此时静默换一个地址会把「C10-1 被破坏」掩盖成
// 「探针打了一个正好能通的端口」，排障方向直接跑偏。
func TestServeProbeTargetKeepsClientTargetWhenHostPortMissing(t *testing.T) {
	handle := &adapter.ServeHandle{
		Kind:      adapter.EnvDocker,
		Key:       "p|/work",
		Container: &adapter.ContainerHandle{Name: "rsi-serve-p-abcdef02", HostPort: 0},
		Endpoint:  &adapter.ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
	}
	plan, err := newServeRunPlan(nilDriverForProbeTargetTest{}, &adapter.Context{}, handle, ServeRunSpec{
		ClientEnv: &adapter.Environment{Kind: adapter.EnvDocker, Image: "alpine:latest"},
		Rounds:    3,
	})
	if err != nil {
		t.Fatalf("构造运行计划失败: %v", err)
	}
	if plan.probeTarget != plan.target {
		t.Fatalf("HostPort=0 时不得改写探针地址（应如实暴露端口未发布）：target=%q probe=%q",
			plan.target.BaseURL, plan.probeTarget.BaseURL)
	}
}

// TestWindowFailureReasonTreatsAllFailedRequestsAsFailure 锁定「全失败的窗口不是有效窗口」。
//
// 背景（真机实测）：目标不可达时 rsi-loadgen 不报协议错误，而是输出一份合法报告
// （requests=N, errors=N, error_rate=1, throughput=0）。如果不把这种窗口判成失败，
// `valid` 会凑够 3 个，引擎返回 nil error + 一堆零值指标 ⇒ 空数据进 Pareto。
func TestWindowFailureReasonTreatsAllFailedRequestsAsFailure(t *testing.T) {
	cases := []struct {
		name     string
		report   *adapter.LoadReport
		wantFail bool
	}{
		{
			name:     "全部请求失败（连接被拒）",
			report:   &adapter.LoadReport{Requests: 4808, Errors: 4808, ErrorRate: 1},
			wantFail: true,
		},
		{
			name:     "部分失败（error_rate=0.5，仍是有效数据）",
			report:   &adapter.LoadReport{Requests: 100, Errors: 50, ErrorRate: 0.5},
			wantFail: false,
		},
		{
			name:     "全部成功",
			report:   &adapter.LoadReport{Requests: 100, Errors: 0},
			wantFail: false,
		},
		{
			name:     "客户端自报失败（协议层）",
			report:   &adapter.LoadReport{Requests: 10, Errors: 0, Error: "boom"},
			wantFail: true,
		},
		{
			// 0 个请求（窗口时长太短 / 客户端没起来）：**这是已知残余漏洞**。
			// 本条规则只覆盖「有请求但全失败」，Requests==0 时不能判失败——而
			// `internal/benchmark/` 目前**没有**任何「零请求」判据（QA 已 grep 确认），
			// 因此一个零请求窗口会被当成有效窗口计进 series。
			// 断言当前行为而不是理想行为：若有人补上零请求判据，这条会红，提醒同步更新语义
			// 与验收记录的 Known Issue 列表（T05 验收报告已列为已知问题，本轮不修）。
			name:     "0 个请求（已知残余漏洞：当前不算失败）",
			report:   &adapter.LoadReport{Requests: 0, Errors: 0},
			wantFail: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := windowFailureReason(loadWindowOutcome{report: c.report})
			if c.wantFail && got == "" {
				t.Fatalf("该窗口应判失败，实际判成功")
			}
			if !c.wantFail && got != "" {
				t.Fatalf("该窗口应判成功，实际判失败：%s", got)
			}
		})
	}
}

// stubHealthProbe 让健康判定在第 unhealthyCall 次调用起返回 UNHEALTHY（其余 HEALTHY）。
//
// 为什么调第 N 次而不是「立刻不健康」：要证明的是「采样**中途**崩溃会中止」，
// 而不是「一开始就崩溃会被前检拦住」。第 1 次调用发生在第 1 个窗口之后，
// 第 2 次在第 2 个窗口之后——这样既能证明循环里真的每窗口都查，也能证明它中止得够快
// （Windows 必须是 2 而不是跑满 Rounds）。
func stubHealthProbe(t *testing.T, unhealthyFromCall int32) *int32 {
	t.Helper()
	var calls int32
	original := serveHealthProbe
	serveHealthProbe = func(ctx context.Context, h *adapter.ServeHandle) (string, string, bool) {
		n := atomic.AddInt32(&calls, 1)
		if n >= unhealthyFromCall {
			return adapter.HealthUnhealthy, "stub：容器在第 " + strconv.Itoa(int(n)) + " 次窗口后退出（exit=137）", true
		}
		return adapter.HealthHealthy, "stub：容器仍在运行", true
	}
	t.Cleanup(func() { serveHealthProbe = original })
	return &calls
}

// TestRunServeAbortsWhenServeBecomesUnhealthyMidSampling 是 P0-2 修法 a 的**无 docker 守卫**。
//
// # 为什么必须有这一条（T05 复核的破坏性验证结论）
//
// 把「每窗口健康检查」删掉后，`RSI_REAL_DOCKER` 的真机用例会红，但**常规 `go test`
// 一条都不红**——因为真机用例在 CI 里是 SKIP。也就是说这条 P0 修复此前只有
// 「手工跑真机」一个守卫。本用例用假句柄 + 假健康探针把行为钉死：
//
//	断言 1：RunServe 返回 error（不能把崩溃后的窗口当可比数据）
//	断言 2：Windows < Rounds（必须**中止**，而不是跑满 3 个窗口再靠后置探针兜底）
//	断言 3：错误文案指出「serve 已不健康」且带窗口序号（可定位）
func TestRunServeAbortsWhenServeBecomesUnhealthyMidSampling(t *testing.T) {
	prepareRealLoadgen(t)
	stubHealthProbe(t, 2) // 第 2 个窗口后判不健康

	srv := deterministicServer(t)
	workDir := t.TempDir()
	driver := &loadgenDriver{probePath: "/", loadPath: "/"}
	spec := baseServeSpec(workDir)

	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver), &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}, serveHandleFor(t, srv.URL), spec)
	if err == nil {
		t.Fatalf("serve 在采样中途不健康时必须返回 error，实际成功（windows=%d）", summary.Windows)
	}
	if !strings.Contains(err.Error(), "已不健康") {
		t.Fatalf("错误文案应说明是 serve 不健康，实际：%v", err)
	}
	if summary == nil {
		t.Fatal("失败时也必须返回 summary（供事件排障）")
	}
	if summary.Windows >= spec.Rounds {
		t.Fatalf("健康判定失败必须**中止**采样：Windows 应 < Rounds(%d)，实际 %d（跑满说明检查被删或只在失败分支里做）",
			spec.Rounds, summary.Windows)
	}
	if len(summary.Benchmark.Metrics) > 0 {
		t.Fatalf("中止后不得产出可比指标，实际 %v", metricNames(summary.Benchmark.Metrics))
	}
}

// TestRunServeMatrixAbortsWhenServeBecomesUnhealthyMidCase 是**矩阵路径**的同一条守卫。
//
// # 为什么单独一条（T05 复核发现的真缺陷）
//
// 单一路径（sampleServeWindows）有每窗口健康检查，但矩阵路径（serveCaseRunner.RunCase）
// 原先**没有**：矩阵模式下 serve 崩了，压测客户端仍输出合法协议（error_rate=1），
// 窗口一路「成功」⇒ 既不中止也不报不健康 ⇒ 同一个故障在两条路径上给出不同结论
// （设计 B6 要求「连续失败**或** serve 不健康 → 中止」，两条路径必须一致）。
//
// 断言：矩阵执行返回 error，且 Runner 的累计窗口数 < cases×Rounds。
func TestRunServeMatrixAbortsWhenServeBecomesUnhealthyMidCase(t *testing.T) {
	prepareRealLoadgen(t)
	stubHealthProbe(t, 2)

	srv := deterministicServer(t)
	workDir := t.TempDir()
	driver := &loadgenDriver{probePath: "/", loadPath: "/"}
	spec := baseServeSpec(workDir)
	spec.Matrix = &LoadMatrix{
		Cases: []LoadCase{
			{Name: "c2", Params: map[string]string{"concurrency": "2"}, Weight: 0.5},
			{Name: "c4", Params: map[string]string{"concurrency": "4"}, Weight: 0.5},
		},
		Evaluation: EvalWeightedMean,
	}

	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver), &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}, serveHandleFor(t, srv.URL), spec)
	if err == nil {
		t.Fatalf("矩阵采样中 serve 不健康时必须返回 error，实际成功（windows=%d）", summary.Windows)
	}
	// RunMatrix 会把逐用例错误汇总成「全部 N 个用例均未成功，无法聚合」——那条汇总
	// **丢掉了具体原因**。因此真正的判据是「健康原因必须出现在 Degraded 里」
	// （矩阵路径与单路径诊断一致），汇总错误只要非 nil 即可。
	if !strings.Contains(strings.Join(summary.Degraded, "\n"), "已不健康") {
		t.Fatalf("矩阵路径必须把「serve 已不健康」留痕到 Degraded（否则用户只看到『全部用例均未成功』，与单路径诊断不一致）；"+
			"实际 err=%v degraded=%v", err, summary.Degraded)
	}
	if summary == nil {
		t.Fatal("失败时也必须返回 summary")
	}
	if want := len(spec.Matrix.Cases) * spec.Rounds; summary.Windows >= want {
		t.Fatalf("健康判定失败必须中止矩阵采样：Windows 应 < cases×Rounds(%d)，实际 %d", want, summary.Windows)
	}
}

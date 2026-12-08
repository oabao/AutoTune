package optimizerwiring

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/jsadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件是 T05 验证矩阵 B：**负载矩阵 × serve（复用 vs 重启）** 的真机证据。
//
// # 为什么断言主语在 optimizer（P1c：本文件从 internal/optimizer 迁来）
//
// 「一条 serve 句柄被多个 matrix case 复用」的判据是「Start 只被调用 1 次」，
// 而 Start 的调用方是 `optimizer.ServeEvaluator`——benchmark.RunServe 拿到的是已经
// 启好的句柄（它没有启动权限，见不变量 C10-3）。把用例放进 benchmark 包只能数到
// 「RunServe 被调了几次」，数不到「容器起了几次」；而后者才是设计 B6 方案 A
// （一次 serve 跑所有 case）要证明的东西。
//
// 它同时是 J1（内容判据）命中：需要真 docker + 真镜像，属于产品级验收，故住在
// `tests/optimizerwiring` 而不是 Core 包。
//
// # 判据（两条，缺一不可）
//
//  1. 计数适配器的 Start 调用次数 == 1（不是 1 per case）；
//  2. `Windows == cases × Rounds`：说明每个 case 都真的跑了 Rounds 个窗口
//     （只证明 Start 一次、却没真的跑到每个 case 上，是另一种假绿）。
//
// 门禁：RSI_REAL_DOCKER=1（缺依赖 SKIP 并写明原因，不静默 PASS）。
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./tests/optimizerwiring/ \
//	    -run TestRealServeMatrixReusesOneHandle -v -timeout 20m
//
// 注：本文件与迁出前同处 repo 下第 2 层目录（internal/optimizer → tests/optimizerwiring），
// 因此 `../../bin` / `../../examples/js-demo` 的相对路径**语义不变**。

// countStartAdapter 在真实 js 适配器外面只加两个观测点：Start 次数、压测命令。
//
// 其余方法（ServeEndpoint / ServeHandleOf / Stop / ...）全部由内嵌的真实适配器提供，
// 因此用例跑的仍是生产实现，被观测的只有「起了几次」与「每个窗口打了什么命令」。
type countStartAdapter struct {
	*jsadapter.Adapter
	starts int32
	// recorded 是每次 BuildLoadPlan 产出的压测命令（断言两个 case 的执行事实不同）。
	recorded *commandRecorder
}

// LoadDriver 在真实驱动外面再包一层记录器（判据全部委托真实驱动）。
func (a *countStartAdapter) LoadDriver(ctx *adapter.Context) adapter.LoadDriver {
	inner := a.Adapter.LoadDriver(ctx)
	if inner == nil {
		return nil
	}
	return &recordingLoadDriver{LoadDriver: inner, recorder: a.recorded}
}

// commandRecorder 收集压测命令（并发安全：矩阵未来可能改成并行采样）。
type commandRecorder struct {
	mu       sync.Mutex
	commands []string
}

// add 记录一条命令。
func (r *commandRecorder) add(cmd string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.commands = append(r.commands, cmd)
}

// all 返回已记录命令的副本。
func (r *commandRecorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.commands))
	copy(out, r.commands)
	return out
}

// recordingLoadDriver 只记录不改变行为（判据委托真实驱动）。
type recordingLoadDriver struct {
	adapter.LoadDriver
	recorder *commandRecorder
}

// BuildLoadPlan 记录命令后原样返回结果。
func (d *recordingLoadDriver) BuildLoadPlan(ctx *adapter.Context, spec adapter.LoadSpec) (*adapter.LoadPlan, error) {
	plan, err := d.LoadDriver.BuildLoadPlan(ctx, spec)
	if plan != nil && d.recorder != nil {
		d.recorder.add(plan.Command)
	}
	return plan, err
}

// Start 计数后委托真实实现。
func (a *countStartAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	atomic.AddInt32(&a.starts, 1)
	return a.Adapter.Start(ctx)
}

// startsCount 返回已发生的 Start 次数。
func (a *countStartAdapter) startsCount() int { return int(atomic.LoadInt32(&a.starts)) }

// requireRealDockerForMatrix 检查真机依赖（docker + 镜像 + linux 压测器产物）。
func requireRealDockerForMatrix(t *testing.T) {
	t.Helper()
	if strings.TrimSpace(os.Getenv("RSI_REAL_DOCKER")) != "1" {
		t.Skip("需 RSI_REAL_DOCKER=1 才跑真机验证（常规 go test 不拉容器、不发压）")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("找不到 docker CLI: %v", err)
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("docker daemon 不可用: %v\n%s", err, out)
	}
	image := "docker.1ms.run/library/node:20-alpine"
	if out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", image).CombinedOutput(); err != nil {
		t.Skipf("本地缺少镜像 %s: %v\n%s", image, err, out)
	}
	binDir, err := filepath.Abs(filepath.Join("..", "..", "bin"))
	if err != nil {
		t.Fatalf("解析 bin 目录失败: %v", err)
	}
	t.Setenv(adapter.LoadgenDirEnv, binDir)
	artifact, resolveErr := adapter.ResolveLoadgen(nil)
	if resolveErr != nil {
		t.Skipf("压测器产物不可用: %v", resolveErr)
	}
	if artifact == nil {
		t.Skipf("bin/ 下没有当前平台的 rsi-loadgen 产物（bin 不入库）：先执行 make build-loadgen")
	}
}

// TestRealServeMatrixReusesOneHandle 证明「一次 Start 服务所有矩阵用例」。
func TestRealServeMatrixReusesOneHandle(t *testing.T) {
	requireRealDockerForMatrix(t)
	demoDir, err := filepath.Abs(filepath.Join("..", "..", "examples", "js-demo"))
	if err != nil {
		t.Fatalf("解析 examples/js-demo 失败: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(demoDir, "index.js")); statErr != nil {
		t.Skipf("examples/js-demo/index.js 不存在: %v", statErr)
	}

	taskID := fmt.Sprintf("t05-matrix-%d", time.Now().UnixNano())
	programID := "js-serve-demo"
	actx := &adapter.Context{
		ProgramID: programID,
		TaskID:    taskID,
		WorkDir:   demoDir,
		Configuration: map[string]interface{}{
			"entry":     "index.js",
			"mode_flag": "--mode",
			"size":      100000,
			"rounds":    5,
			"workers":   4,
		},
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{
				Kind:     adapter.EnvDocker,
				Image:    "docker.1ms.run/library/node:20-alpine",
				CPULimit: 1,
			},
			// 客户端在宿主：矩阵复用要证明的是「句柄复用」，与网络形态无关；
			// 用宿主客户端可以让本条用例不依赖任务网络，失败面更小。
		},
	}

	recorder := &commandRecorder{}
	counting := &countStartAdapter{Adapter: jsadapter.New(), recorded: recorder}
	eval := optimizer.ServeEvaluator{
		Adapter: counting,
		Runner:  benchmark.NewServeEngine(),
		TaskID:  taskID,
	}
	t.Cleanup(func() {
		// 兜底：即便 Evaluate 内部 defer 失效，也不留容器。
		_, _ = counting.Stop(actx)
		if name := containerNameOf(t, programID); name != "" {
			_ = exec.Command("docker", "rm", "-f", name).Run()
		}
	})

	// 两个用例 × 3 个窗口：若每 case 重启一次，Start 会是 2 次、Windows 相同；
	// 因此「Start==1」与「Windows==6」必须同时成立才能证明复用。
	matrix := &benchmark.LoadMatrix{
		Strategy: benchmark.StrategyExplicit,
		Cases: []benchmark.LoadCase{
			{Name: "c2", Params: map[string]string{"concurrency": "2"}, Weight: 0.5},
			{Name: "c4", Params: map[string]string{"concurrency": "4"}, Weight: 0.5},
		},
		Evaluation: benchmark.EvalWeightedMean,
	}
	const rounds = 3
	spec := benchmark.ServeRunSpec{
		RunSpec: benchmark.RunSpec{
			ExperimentID: taskID + "-exp",
			CandidateID:  taskID + "-cand",
			TaskID:       taskID,
			ProgramID:    programID,
			AdapterID:    "js-adapter",
		},
		Load:          adapter.LoadSpec{WorkDir: t.TempDir()},
		Rounds:        rounds,
		WindowSeconds: 2,
		WarmupSeconds: 1,
		Matrix:        matrix,
	}

	outcome := eval.Evaluate(actx, spec)
	if outcome.Err != nil {
		t.Fatalf("矩阵 × serve 评测失败: %v（notes=%v）", outcome.Err, outcome.Notes)
	}
	if outcome.Result == nil {
		t.Fatalf("矩阵 × serve 必须返回可打分结果（notes=%v）", outcome.Notes)
	}
	if got := counting.startsCount(); got != 1 {
		t.Fatalf("矩阵用例必须复用同一个 serve 句柄：Start 应只调用 1 次，实际 %d 次"+
			"（每 case 重启等于退回「多次短进程」语义，抹掉 serve 模式下连接池/JIT 复用的意义）", got)
	}
	wantWindows := len(matrix.Cases) * rounds
	if outcome.Windows != wantWindows {
		t.Fatalf("实际窗口数应为 cases×rounds=%d，实际 %d（差异说明有 case 没真跑或跑了额外轮次）",
			wantWindows, outcome.Windows)
	}
	if outcome.Result.Rounds < 3 {
		t.Fatalf("聚合后 Rounds=%d < 3（evaluator 会判 PROMISING，Pareto 收不到它）", outcome.Result.Rounds)
	}
	if len(outcome.Result.Metrics) == 0 {
		t.Fatal("矩阵聚合后必须产出指标")
	}
	// 聚合口径：Values 不能是「多轮均值」也不能是假样本（矩阵聚合值无法还原成窗口序列），
	// 分布必须靠 Samples + StdDev 表达 —— 这是统计显著判定（D02 §9.4）在矩阵路径成立的唯一前提。
	for name, stats := range outcome.Result.Metrics {
		if stats == nil {
			t.Errorf("指标 %s 的统计量为空", name)
			continue
		}
		if len(stats.Values) > 1 {
			t.Errorf("指标 %s 的 Values 不应有多个元素（矩阵聚合值不是多轮均值），实际 %d", name, len(stats.Values))
		}
		if stats.Samples < 2 {
			t.Errorf("指标 %s 必须保留用例内部的分布（Samples>=2），实际 Samples=%d"+
				"（方差被抹平会让统计判定退化成「样本不足」）", name, stats.Samples)
		}
		if stats.StdDev <= 0 {
			t.Errorf("指标 %s 的 StdDev 必须 > 0（由用例内窗口方差传播而来），实际 %v", name, stats.StdDev)
		}
	}
	if !outcome.Result.Correctness.Passed {
		t.Fatalf("矩阵 x serve 的正确性判定必须通过：%s", outcome.Result.Correctness.Reason)
	}
	// 执行事实断言：两个 case 必须真的用各自的 concurrency 打过（2 和 4）。
	//
	// 为什么必须有这条：只断言 Start==1 且 Windows==6 的话，两个 case 用同一份 Params
	// （甚至驱动完全忽略 Params）也能过——那样「矩阵」就退化成「同一个负载跑两遍」，
	// 而复用句柄的意义恰恰是**同一实例承担不同负载**。
	commands := recorder.all()
	joined := strings.Join(commands, "\n")
	for _, want := range []string{"-concurrency 2", "-concurrency 4"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("矩阵两个用例的执行事实必须不同：缺少 %q，实际压测命令（%d 条）：\n%s", want, len(commands), joined)
		}
	}
	// 每个 case 只构建一次压测计划（RunCase 里 plan 在窗口循环外构建，窗口复用同一条命令），
	// 另加预热一次的 plan。因此条数下限是 cases（不是 cases×rounds）——这里刻意不断言
	// 上限：预热次数与「每窗口是否重建 plan」都可能随实现调整，断言死数字会把合法改动判红。
	if len(commands) < len(matrix.Cases) {
		t.Fatalf("压测命令条数应 >= 用例数 %d（每个 case 至少构建一次计划），实际 %d：%v",
			len(matrix.Cases), len(commands), commands)
	}
	t.Logf("[矩阵×serve] PASS：Start=%d 次、Windows=%d（=%d case × %d 轮）、指标 %d 个、各指标保留 Samples/StdDev、执行事实含 -concurrency 2 与 -concurrency 4",
		counting.startsCount(), outcome.Windows, len(matrix.Cases), rounds, len(outcome.Result.Metrics))

	// 收尾：Evaluate 内部的 defer 应该已经停掉容器。
	waitUntilNoContainer(t, programID)
	name := strings.TrimSpace(string(mustDockerOutput(t, "ps", "-a",
		"--filter", "name=rsi-serve-"+programID, "--format", "{{.Names}}")))
	if name != "" {
		t.Fatalf("矩阵评测结束后仍有残留容器: %s", name)
	}
	t.Log("[矩阵×serve] 收尾确认：无残留容器")
}

// containerNameOf 返回名字匹配 rsi-serve-<programID> 的第一个容器名（无则空串）。
func containerNameOf(t *testing.T, programID string) string {
	t.Helper()
	out := strings.TrimSpace(string(mustDockerOutput(t, "ps", "-a",
		"--filter", "name=rsi-serve-"+programID, "--format", "{{.Names}}")))
	if out == "" {
		return ""
	}
	return strings.Split(out, "\n")[0]
}

// waitUntilNoContainer 等容器消失（Stop 是同步的，这里只是给 docker 一点收尾时间）。
func waitUntilNoContainer(t *testing.T, programID string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if containerNameOf(t, programID) == "" {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// mustDockerOutput 执行 docker 命令并返回输出（失败即 Fatal）。
func mustDockerOutput(t *testing.T, args ...string) []byte {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s 失败: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// 保持 context 引用（Evaluate 内部用 background；这里显式导入以便将来加取消变体）。
var _ = context.Background

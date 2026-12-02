package jsadapter

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件是 T02 的**真机**验证：把 js 适配器真正串进 serve 评测链路
//
//	Adapter.Start（docker serve）→ adapter.ServeHandleOf 拿句柄 →
//	benchmark.RunServe 采样 → ServeRunSummary
//
// 为什么必须有这一层（用户硬规则「每做一个适配器就需要写一个 demo 程序去做验证，
// 不要只写不验证」）：单测能证明「每个函数的判据正确」，证明不了「这条链真的通」——
// 句柄键、docker 端口、压测器产物、探针路径、指标名，任何一环错位在单测里都是绿的。
//
// 门禁（缺任何一项都明确 SKIP，绝不静默 PASS）：
//   - RSI_REAL_DOCKER=1 + docker daemon + 本地 node 镜像（复用 serve_docker_real_test.go 的 requireRealDocker）；
//   - bin/ 下当前平台的 rsi-loadgen 产物（压测客户端，宿主侧执行）；
//   - examples/js-demo 或临时夹具（被测程序，docker 内执行）。
//
// 跑法：
//
//	RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./internal/adapter/jsadapter/ \
//	    -run TestRealJSServe -v -timeout 15m

// requireLoadgenArtifact 确保宿主侧压测器产物可用（不可用则明确 SKIP）。
//
// 为什么显式设 RSI_LOADGEN_DIR：产物选择器会从 CWD 向上回溯命中仓库 bin/，
// 不隔离的话本用例的成败取决于本机 bin/ 的内容（别的用例踩过这个陷阱）。
func requireLoadgenArtifact(t *testing.T) {
	t.Helper()
	binDir, err := filepath.Abs(filepath.Join("..", "..", "..", "bin"))
	if err != nil {
		t.Fatalf("解析仓库 bin 目录失败: %v", err)
	}
	t.Setenv(adapter.LoadgenDirEnv, binDir)
	artifact, resolveErr := adapter.ResolveLoadgen(nil)
	if resolveErr != nil {
		t.Skipf("压测器产物不可用（%v）：跳过真机 serve 评测；先执行 make build-loadgen", resolveErr)
	}
	if artifact == nil {
		t.Skipf("bin/ 下没有当前平台的 rsi-loadgen 产物（bin 不入库，属常态）：先执行 make build-loadgen")
	}
	t.Logf("压测客户端产物: %s（sha256 前 12 位: %.12s）", artifact.Path, artifact.SHA256)
}

// probeRecordingDriver 是「只观测不改变行为」的代理驱动。
//
// 用它而不是又一个假驱动：真机验证要证明的是**生产驱动**的行为（打哪个路径、
// 探针收到什么响应体），代理不改变任何判据，只把事实记下来供断言。
type probeRecordingDriver struct {
	adapter.LoadDriver
	// commands 是每次 BuildLoadPlan 产出的命令（断言压测打的是 / 而不是 /healthz）。
	commands []string
	// probeBodies 是每次 VerifyProbe 收到的响应体（断言探针打的是真业务响应）。
	probeBodies [][]byte
	// probePaths 是探针路径的每次询问结果。
	probePaths []string
}

func (d *probeRecordingDriver) BuildLoadPlan(ctx *adapter.Context, spec adapter.LoadSpec) (*adapter.LoadPlan, error) {
	plan, err := d.LoadDriver.BuildLoadPlan(ctx, spec)
	if plan != nil {
		d.commands = append(d.commands, plan.Command)
	}
	return plan, err
}

func (d *probeRecordingDriver) ProbePath(ctx *adapter.Context) string {
	path := d.LoadDriver.ProbePath(ctx)
	d.probePaths = append(d.probePaths, path)
	return path
}

func (d *probeRecordingDriver) VerifyProbe(ctx *adapter.Context, body []byte) error {
	recorded := make([]byte, len(body))
	copy(recorded, body)
	d.probeBodies = append(d.probeBodies, recorded)
	return d.LoadDriver.VerifyProbe(ctx, body)
}

// recordingAdapter 把真实适配器的 LoadDriver 包一层观测。
//
// 其余方法全部由内嵌的真实适配器提供（Describe / Start / Stop / ServeEndpoint / ...），
// 因此本用例走的仍是生产实现，只有 LoadDriver 的返回值被观测。
type recordingAdapter struct {
	*Adapter
	driver *probeRecordingDriver
}

func (r *recordingAdapter) LoadDriver(ctx *adapter.Context) adapter.LoadDriver {
	return r.driver
}

// serveEvalFixture 是「满足平台探针契约」的最小被测程序（真实 docker 容器内运行）。
//
// 为什么要它：serve 引擎对探针的判据是「同参数连续两次 GET 的响应体**字节完全相同**」
// （设计 F-补3 第 2 条 + LoadDriver 强制契约）。这条夹具只返回确定性字段
// （status / correctness / checksum / size，无任何耗时或内存数字），因此能真正跑完
// 「校验 → 预热 → 3 个窗口采样 → 聚合」的全链路，用来证明 js 适配器 + 压测器 +
// cgroup 采样这一段接线是对的（与 js-demo 的响应体形状无关）。
const serveEvalFixtureJS = `'use strict';
const http = require('http');
const crypto = require('crypto');

const PORT = Number(process.env.PORT || 8080);
const SIZE = 100000;

/** 确定性求和 + 哈希：同参数下结果与响应体都逐字节相同。 */
function compute(size) {
  let sum = 0;
  for (let i = 0; i < size; i += 1) {
    sum += i;
  }
  const expected = (size * (size - 1)) / 2;
  return {
    correctness: sum === expected,
    checksum: crypto.createHash('sha256').update(String(sum), 'utf8').digest('hex').slice(0, 16),
  };
}

const server = http.createServer((req, res) => {
  const path = (req.url || '/').split('?')[0];
  const send = (code, payload) => {
    const body = JSON.stringify(payload) + '\n';
    res.writeHead(code, { 'Content-Type': 'application/json; charset=utf-8', 'Content-Length': Buffer.byteLength(body) });
    res.end(body);
  };
  if (path === '/healthz') {
    send(200, { status: 'ok' });
    return;
  }
  if (path !== '/') {
    send(404, { status: 'error', error: 'not found' });
    return;
  }
  const result = compute(SIZE);
  send(200, { status: 'ok', correctness: result.correctness, checksum: result.checksum, size: SIZE });
});

server.listen(PORT, '0.0.0.0', () => process.stderr.write('serve-eval-fixture listening on ' + PORT + '\n'));
process.once('SIGTERM', () => server.close(() => process.exit(0)));
`

// newServeEvalFixture 在临时目录里创建一个「探针响应确定性」的 Node 工程。
//
// 用 t.TempDir() 而不是仓库内路径：本机 docker 可挂载系统临时目录（已实测），
// 用完即弃，不会在仓库留下未跟踪文件。
func newServeEvalFixture(t *testing.T) string {
	t.Helper()
	return newTempProject(t, map[string]string{
		"package.json": `{"name":"serve-eval-fixture","version":"1.0.0","main":"index.js","private":true}`,
		"index.js":     serveEvalFixtureJS,
	})
}

// startServeDocker 启动被测程序（docker serve）并返回句柄与清理入口。
//
// 环境隔离（用户硬规则）：被测程序在 docker 内（CPU / 内存受限），
// 压测客户端在宿主执行（Environments.Client 留 nil = 平台本机），
// 两者不争抢同一份配额，因此延迟与吞吐数据可用。
func startServeDocker(t *testing.T, programID, workDir string) (*Adapter, *adapter.Context, *adapter.ServeHandle) {
	t.Helper()
	a := New()
	ctx := &adapter.Context{
		ProgramID: programID,
		TaskID:    "verify-serve-eval",
		WorkDir:   workDir,
		Configuration: map[string]interface{}{
			// js-demo 需要显式声明 mode_flag 才会进 serve 模式；夹具忽略多余参数，
			// 这一项对两者都安全（保持两条真机用例的启动方式一致）。
			"mode_flag": "--mode",
			"size":      100000,
			"workers":   2,
		},
		Environments: &adapter.ProgramEnvironments{Runtime: realRuntimeEnv(256)},
	}
	t.Cleanup(func() {
		if _, err := a.Stop(ctx); err != nil {
			t.Logf("清理 Stop 失败: %v", err)
		}
	})

	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 返回 error: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("Start 失败: %s", res.Error)
	}
	name := dataString(res.Data, "container_name")
	t.Cleanup(func() {
		if name != "" {
			_ = exec.Command("docker", "rm", "-f", name).Run()
		}
	})
	t.Logf("serve 容器已就绪: name=%s endpoint=%s", name, dataString(res.Data, "endpoint"))

	// ★ 本次新增的接线入口：平台层只能经它拿句柄（否则就得复制启动命令）。
	handle, ok := adapter.ServeHandleOf(a, ctx)
	if !ok {
		t.Fatalf("js 适配器必须实现 ServeHandleProvider（包级 ServeHandleOf 返回 ok=false，平台无法进行 serve 评测）")
	}
	if handle == nil {
		t.Fatalf("Start 成功后必须能按 ctx 取到句柄（ok=true 但句柄 nil = 「Start 成功却取不到句柄」的接线缺陷）")
	}
	if handle.Kind != adapter.EnvDocker || handle.Container == nil || handle.Container.HostPort <= 0 {
		t.Fatalf("docker serve 句柄必须带已发布的宿主端口，实际: %+v", handle)
	}
	t.Logf("ServeHandleOf 命中句柄: kind=%s key=%q host_port=%d", handle.Kind, handle.Key, handle.Container.HostPort)

	// 反向断言：换一个 workDir（= 不同 serveKey）必须取不到句柄，
	// 证明它按 serveKey 精确定位，而不是「随便返回一个存活句柄」。
	if other, okOther := adapter.ServeHandleOf(a, &adapter.Context{ProgramID: programID, WorkDir: t.TempDir()}); !okOther || other != nil {
		t.Fatalf("不同 workDir 必须取不到句柄（ok=%v handle=%v）", okOther, other)
	}
	return a, ctx, handle
}

// probePathEvidence 是真机证据：证明探针打的是 GET / 而不是 /healthz。
//
// 三层证据缺一不可：
//  1. 驱动自报探针路径是 "/"；
//  2. 真机 GET /healthz 的响应体交给同一个驱动 → 必须被判失败（/healthz 判不了业务）；
//  3. 真机 GET / 的响应体交给同一个驱动 → 必须通过（/ 能判业务）。
//
// 只断言第 1 条是不够的：路径字符串对了，但若把 /healthz 的 body 交给 VerifyProbe 也能过，
// 说明判据其实是「端口通」，那这条探针就没有意义。
func probePathEvidence(t *testing.T, a *Adapter, ctx *adapter.Context, endpoint string) []byte {
	t.Helper()
	driver := a.LoadDriver(ctx)
	if got := driver.ProbePath(ctx); got != "/" {
		t.Fatalf("探针路径必须是 /，实际 %q", got)
	}

	healthCode, healthBody, herr := httpGetReal("http://"+endpoint+"/healthz", 10*time.Second)
	if herr != nil || healthCode != http.StatusOK {
		t.Fatalf("GET /healthz 失败: code=%d err=%v body=%s", healthCode, herr, healthBody)
	}
	healthErr := driver.VerifyProbe(ctx, []byte(healthBody))
	if healthErr == nil {
		t.Fatalf("把 /healthz 的响应体交给 VerifyProbe 竟然通过（说明探针在判「端口通」而不是「算得对」）: %s", healthBody)
	}
	if !strings.Contains(healthErr.Error(), "缺少 correctness 字段") {
		t.Fatalf("/healthz 应因缺少业务自校验字段被拒，实际错误: %v", healthErr)
	}
	t.Logf("GET %s/healthz → %d %s；VerifyProbe 正确拒绝：%v", endpoint, healthCode, strings.TrimSpace(healthBody), healthErr)

	rootCode, rootBody, rerr := httpGetReal("http://"+endpoint+"/", 120*time.Second)
	if rerr != nil || rootCode != http.StatusOK {
		t.Fatalf("GET / 失败: code=%d err=%v body=%.200s", rootCode, rerr, rootBody)
	}
	if verr := driver.VerifyProbe(ctx, []byte(rootBody)); verr != nil {
		t.Fatalf("真机 GET / 的响应体必须能通过 VerifyProbe，实际: %v；响应体: %s", verr, rootBody)
	}
	t.Logf("GET %s/ → %d %s；VerifyProbe 通过", endpoint, rootCode, strings.TrimSpace(rootBody))
	return []byte(rootBody)
}

// runServeChain 把「已就绪句柄」交给生产采样引擎跑一次完整评测。
//
// actx 用独立的客户端工作目录（压测器的命令在这里执行），保证「客户端环境」与
// 「被测工程目录」不混在一起——这也是环境隔离的一部分。
func runServeChain(t *testing.T, a *Adapter, ctx *adapter.Context, handle *adapter.ServeHandle) (*benchmark.ServeRunSummary, error, *probeRecordingDriver) {
	t.Helper()
	recorder := &probeRecordingDriver{LoadDriver: a.LoadDriver(ctx)}
	wrapped := &recordingAdapter{Adapter: a, driver: recorder}
	clientDir := t.TempDir()
	actx := &adapter.Context{
		ProgramID:    ctx.ProgramID,
		WorkDir:      clientDir,
		Environments: ctx.Environments,
	}
	spec := benchmark.ServeRunSpec{
		RunSpec: benchmark.RunSpec{
			ExperimentID: "exp-real",
			CandidateID:  "cand-real",
			TaskID:       "verify-serve-eval",
			ProgramID:    ctx.ProgramID,
			AdapterID:    "js-adapter",
		},
		Load: adapter.LoadSpec{Concurrency: 2, WorkDir: clientDir},
		// Rounds=3 是 C10-2 的硬门槛，不可下调；窗口时长压到 2s 只为让真机跑得快。
		Rounds:        3,
		WindowSeconds: 2,
		WarmupSeconds: 1,
		// ClientEnv 留 nil = 压测客户端在宿主执行（与被测容器分开环境）。
		RuntimeEnv: ctx.RuntimeEnvironment(),
	}
	summary, err := benchmark.NewServeEngine().RunServe(context.Background(), wrapped, actx, handle, spec)
	return summary, err, recorder
}

// assertServeSummary 断言 ServeRunSummary 的完整口径（正确性 / 指标 / 隔离）。
func assertServeSummary(t *testing.T, summary *benchmark.ServeRunSummary, runErr error, recorder *probeRecordingDriver, rounds int) {
	t.Helper()
	if summary == nil || summary.Benchmark == nil {
		t.Fatalf("RunServe 必须返回带 Benchmark 的 summary（即使失败也要能排障），err=%v", runErr)
	}
	result := summary.Benchmark
	if !summary.Correctness.Passed {
		t.Fatalf("正确性判定必须为 true，实际 false：%s", summary.Correctness.Reason)
	}
	if runErr != nil {
		t.Fatalf("RunServe 返回 error: %v（Degraded=%v，正确性原因=%s）", runErr, summary.Degraded, summary.Correctness.Reason)
	}
	if result.Status != benchmark.StatusCompleted {
		t.Fatalf("Status 应为 %s，实际 %s", benchmark.StatusCompleted, result.Status)
	}
	if summary.Windows != rounds || result.Rounds != rounds {
		t.Fatalf("应跑满 %d 个窗口，实际 windows=%d rounds=%d", rounds, summary.Windows, result.Rounds)
	}

	// 压测命令必须打 {{target}}/（而不是 /healthz）：探针与压测是两条独立证据，
	// 只证明探针打 / 不够——压测若打 /healthz，测到的就是空 handler 的吞吐。
	if len(recorder.commands) == 0 {
		t.Fatalf("驱动没有收到任何 BuildLoadPlan 调用（ServeEngine 没把压测参数传下来）")
	}
	for _, command := range recorder.commands {
		if strings.Contains(command, "/healthz") {
			t.Fatalf("压测命令不得打 /healthz，实际: %s", command)
		}
		if !strings.Contains(command, "-url {{target}}/") {
			t.Fatalf("压测命令必须打 {{target}}/，实际: %s", command)
		}
	}
	for _, path := range recorder.probePaths {
		if path != "/" {
			t.Fatalf("RunServe 使用的探针路径必须是 /，实际 %q", path)
		}
	}

	// VerifyProbe 实收的响应体必须来自 GET /（含业务自校验字段）。
	if len(recorder.probeBodies) < 2 {
		t.Fatalf("RunServe 应对探针至少校验 2 次（前置 + 后置），实际 %d 次", len(recorder.probeBodies))
	}
	firstProbe := strings.TrimSpace(string(recorder.probeBodies[0]))
	if !strings.Contains(firstProbe, "checksum") || !strings.Contains(firstProbe, "correctness") {
		t.Fatalf("VerifyProbe 收到的响应体不含业务自校验字段（说明探针打错了路径）: %s", firstProbe)
	}

	// 客户端侧指标必须齐套。
	for _, name := range []string{
		"throughput", "error_rate",
		"latency_p50_ms", "latency_p90_ms", "latency_p95_ms", "latency_p99_ms",
		"latency_max_ms", "latency_mean_ms",
	} {
		if _, ok := result.Metrics[name]; !ok {
			t.Fatalf("指标 %q 缺失，实际指标: %v", name, benchmarkMetricNames(result.Metrics))
		}
	}
	if mean := result.Metrics["throughput"].Mean; mean <= 0 {
		t.Fatalf("throughput 均值应 > 0，实际 %v", mean)
	}

	// 资源侧：容器真采到了 cgroup 计数器 ⇒ 环境隔离真的生效，
	// 也顺带验证新导出的 benchmark.MetricCPUSeconds（上层据此判资源是否可得）。
	cpuStats, hasCPU := result.Metrics[benchmark.MetricCPUSeconds]
	if !hasCPU {
		t.Fatalf("容器内 serve 必须采到 %q（资源维度缺失说明 cgroup 采样没生效），Degraded=%v",
			benchmark.MetricCPUSeconds, summary.Degraded)
	}
	if cpuStats.Mean <= 0 {
		t.Fatalf("%q 均值应 > 0（真跑了负载就有 CPU 消耗），实际 %v", benchmark.MetricCPUSeconds, cpuStats.Mean)
	}
	for _, msg := range summary.Degraded {
		if strings.Contains(msg, "争抢同一份 CPU") {
			t.Fatalf("环境隔离未生效（Degraded 出现资源竞争提示）: %v", summary.Degraded)
		}
	}

	t.Logf("★ 真机 serve 评测结果: windows=%d rounds=%d throughput=%.2f ops/s error_rate=%v "+
		"latency_p50=%.3fms p90=%.3fms p99=%.3fms max=%.3fms "+
		"cpu_seconds=%.4f cpu_cores=%.4f memory_mean=%.0fB ResourceSrc=%q correctness=%v",
		summary.Windows, result.Rounds,
		result.Metrics["throughput"].Mean,
		result.Metrics["error_rate"].Mean,
		result.Metrics["latency_p50_ms"].Mean,
		result.Metrics["latency_p90_ms"].Mean,
		result.Metrics["latency_p99_ms"].Mean,
		result.Metrics["latency_max_ms"].Mean,
		cpuStats.Mean,
		metricMeanOrZero(result.Metrics, "cpu_cores"),
		metricMeanOrZero(result.Metrics, "memory_mean_bytes"),
		summary.ResourceSrc,
		summary.Correctness.Passed)
	t.Logf("探针实收响应体（%d 次校验）: %s", len(recorder.probeBodies), firstProbe)
}

// TestRealJSServeEvalChainProducesMetrics 是「接线正确性」的真机证明（夹具被测程序）。
//
// 用确定性夹具而不是 js-demo：这一条要证明的是**平台链路**能不能跑出指标
// （句柄 → 压测命令 → 真 rsi-loadgen → cgroup 采样 → 指标聚合），
// 不该被被测程序的响应体形状牵连。js-demo 那一环单独由下一条用例覆盖。
func TestRealJSServeEvalChainProducesMetrics(t *testing.T) {
	requireRealDocker(t, realNodeImage)
	requireLoadgenArtifact(t)
	// 预热压到 1s（下限 3s，环境变量是显式覆盖，允许调短——F-补6 的开发调试口径）。
	// 引用导出常量而不是字面量：环境变量名改了就编译不过，不会出现「设了但没生效」。
	t.Setenv(benchmark.ServeWarmupEnv, "1")

	a, ctx, handle := startServeDocker(t, "js-serve-fixture", newServeEvalFixture(t))
	probePathEvidence(t, a, ctx, dataString(handleResultData(t, handle), "endpoint"))

	summary, runErr, recorder := runServeChain(t, a, ctx, handle)
	assertServeSummary(t, summary, runErr, recorder, 3)
}

// handleResultData 从句柄重建 Start 的 Data 视图（取 endpoint 用）。
func handleResultData(t *testing.T, handle *adapter.ServeHandle) map[string]interface{} {
	t.Helper()
	data := adapter.ServeResultData(handle)
	if dataString(data, "endpoint") == "" {
		t.Fatalf("句柄缺少 endpoint（docker 端口未发布），无法发起真机探针: %+v", data)
	}
	return data
}

// TestRealJSServeEvalChainOnJSDemo 是用户硬规则要求的真机验证主体：**用 examples/js-demo**。
//
// 它比上一条更严格——被测程序必须是仓库里的真实 demo，而不是为测试现造的夹具。
//
// 历史背景（这条用例曾经真红过，别把它的存在当成形式主义）：js-demo 的 `GET /` 早期
// 直接把 runWorkload 的**全部**结果回给客户端，即把 throughput / latency_ms /
// cpu_seconds / memory_bytes / heap_used_bytes 与 correctness / checksum 放在同一个
// 响应体里。前 5 个字段每次请求都变 ⇒ 两次 body 必然不同字节 ⇒ benchmark.checkServeProbe
// 的逐字节比较失败（设计 F-补3 第 2 条）⇒ RunServe 直接返回、**一个采样窗口都不采**。
// 修复方向是把实现拉回设计（设计原文是「GET / 返回确定性 checksum」）：serve 模式只回
// 确定性业务字段，测量值走 once/bench 的 stdout。
//
// 因此本用例现在是**端到端回归守卫**：一旦有人再往 serve 响应体里塞测量值，
// 它会立刻红在「正确性判定」这一步（而不是等到线上发现「压测一次都没跑」）。
// 不含 docker 的源码级守卫由 TestJSDemoServeResponseOmitsMeasurements 承担。
func TestRealJSServeEvalChainOnJSDemo(t *testing.T) {
	requireRealDocker(t, realNodeImage)
	requireLoadgenArtifact(t)
	t.Setenv(benchmark.ServeWarmupEnv, "1")

	dir := repoPath(t, filepath.Join("examples", "js-demo"))
	a, ctx, handle := startServeDocker(t, "js-demo-serve-eval", dir)
	probePathEvidence(t, a, ctx, dataString(handleResultData(t, handle), "endpoint"))

	summary, runErr, recorder := runServeChain(t, a, ctx, handle)
	if summary != nil && summary.Benchmark != nil && !summary.Correctness.Passed {
		// 区分两种失败形态，避免误导排障方向：
		//   - 平台在字节比较阶段就拒绝（没进 VerifyProbe）⇒ 业务判据没被否定，问题在响应体形状；
		//   - 进了 VerifyProbe 但被否 ⇒ 业务字段真的不对（checksum 空 / correctness=false）。
		probeNote := "平台在「两次响应体字节比较」阶段即判定失败，尚未进入 Adapter.VerifyProbe" +
			"（说明业务判据本身没有被否定：同一份响应体单独交给 VerifyProbe 是通过的）"
		if len(recorder.probeBodies) > 0 {
			bodies := make([]string, 0, len(recorder.probeBodies))
			for _, body := range recorder.probeBodies {
				bodies = append(bodies, strings.TrimSpace(string(body)))
			}
			probeNote = "探针实收响应体:\n  " + strings.Join(bodies, "\n  ")
		}
		t.Fatalf("js-demo 的真机 serve 评测被判正确性失败：%s\n"+
			"根因：GET / 的响应体同时包含确定性字段（checksum/correctness）与每次变化的测量字段\n"+
			"      （throughput/latency_ms/cpu_seconds/memory_bytes/heap_used_bytes，见 examples/js-demo/index.js:284-298），\n"+
			"      而平台要求「同参数连续两次请求的 body 字节完全相同」（设计 F-补3 第 2 条）。\n"+
			"      修复方向不是放松门禁：应让 serve 模式的探针响应只带确定性业务字段（测量值走 once 模式输出）。\n"+
			"%s",
			summary.Correctness.Reason, probeNote)
	}
	assertServeSummary(t, summary, runErr, recorder, 3)
}

// TestRealJSServeProbeDeterminism 是真机验证「探针响应体逐字节确定」这条**门禁本身**。
//
// 为什么单独一条：serve 引擎的正确性判据链是「2xx/3xx + 同参数连续两次响应体字节完全相同
// + Adapter.VerifyProbe」。前两条由平台负责（benchmark.checkServeProbe），若被测程序每次
// 返回变化的测量值，判据必然失败——这与「算得对不对」无关，是**探针响应契约**的问题。
// 本用例把这条门禁单独真机跑一遍：业务字段（correctness/checksum）稳定与响应体字节相同
// 必须**同时**成立。
//
// ★ 字节不同时必须**无条件**失败。本用例名字就叫 Determinism：若它容忍「体不同但只打日志」，
// 那么将来有人把 throughput 混回 js-demo 的响应体时会得到一条 PASS——靠这条测试判断
// 确定性的人会被直接误导。容忍不是「宽容」，是把门禁变成装饰。
func TestRealJSServeProbeDeterminism(t *testing.T) {
	requireRealDocker(t, realNodeImage)

	dir := repoPath(t, filepath.Join("examples", "js-demo"))
	a := New()
	ctx := &adapter.Context{
		ProgramID: "js-demo-probe-determinism",
		TaskID:    "verify-probe-determinism",
		WorkDir:   dir,
		Configuration: map[string]interface{}{
			"mode_flag": "--mode",
			"size":      100000,
			"workers":   2,
		},
		Environments: &adapter.ProgramEnvironments{Runtime: realRuntimeEnv(256)},
	}
	var name string
	t.Cleanup(func() {
		_, _ = a.Stop(ctx)
		if name != "" {
			_ = exec.Command("docker", "rm", "-f", name).Run()
		}
	})

	res, err := a.Start(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("前置条件失败：Start 未成功（err=%v status=%v error=%s）", err, res.Status, res.Error)
	}
	name = dataString(res.Data, "container_name")
	endpoint := dataString(res.Data, "endpoint")

	code1, body1, err1 := httpGetReal("http://"+endpoint+"/", 120*time.Second)
	code2, body2, err2 := httpGetReal("http://"+endpoint+"/", 120*time.Second)
	if err1 != nil || err2 != nil || code1 != http.StatusOK || code2 != http.StatusOK {
		t.Fatalf("两次 GET / 失败: (%d,%v) (%d,%v)", code1, err1, code2, err2)
	}

	// 先确认「算得对」：checksum 由确定性求和得出，correctness 由解析解比对得出。
	var p1, p2 jsProbePayload
	if uerr := json.Unmarshal([]byte(strings.TrimSpace(body1)), &p1); uerr != nil {
		t.Fatalf("解析第一次响应失败: %v，原文: %s", uerr, body1)
	}
	if uerr := json.Unmarshal([]byte(strings.TrimSpace(body2)), &p2); uerr != nil {
		t.Fatalf("解析第二次响应失败: %v，原文: %s", uerr, body2)
	}
	if p1.Correctness == nil || !*p1.Correctness {
		t.Fatalf("js-demo 的业务正确性必须为 true，实际: %s", body1)
	}
	if p1.Checksum == "" || p1.Checksum != p2.Checksum {
		t.Fatalf("checksum 必须稳定（「服务没在产出假数据」的核心判据），实际 %q vs %q", p1.Checksum, p2.Checksum)
	}

	// 再确认「响应体确定」：这是与「算得对」并列的另一条判据，必须单独、无条件断言。
	// 两次 body 都打进错误信息——排障时要靠它们一眼看出是哪个测量字段在变。
	if body1 != body2 {
		t.Fatalf("两次 GET / 响应体不一致（平台的确定性判据必然失败，候选会一个采样窗口都采不到）：\n"+
			"checksum 两次均为 %q ⇒ 计算本身正确，问题在响应体形状（是否混入了每次变化的测量值？）\n"+
			"第一次: %s\n第二次: %s",
			p1.Checksum, strings.TrimSpace(body1), strings.TrimSpace(body2))
	}
	t.Logf("两次 GET / 响应体逐字节相同（确定性判据可过）：%s", strings.TrimSpace(body1))
}

// metricMeanOrZero 读取指标均值（缺失返回 0，便于日志打印）。
func metricMeanOrZero(metrics map[string]*benchmark.MetricStats, name string) float64 {
	if stats, ok := metrics[name]; ok && stats != nil {
		return stats.Mean
	}
	return 0
}

// benchmarkMetricNames 返回指标名列表（失败信息用）。
func benchmarkMetricNames(metrics map[string]*benchmark.MetricStats) []string {
	names := make([]string, 0, len(metrics))
	for name := range metrics {
		names = append(names, name)
	}
	return names
}

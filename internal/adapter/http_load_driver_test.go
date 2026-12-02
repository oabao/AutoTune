package adapter

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// 本文件覆盖内置通用 HTTP 压测驱动（设计 C3）：
//   - 命令拼装（method/path/duration/concurrency/rate/proto + header/body-file/expect-status）；
//   - Manifest 指标白名单：声明了内置指标之外的指标 → **明确报错**，而不是静默产出空 extra；
//   - 并发上限收敛 + 留痕（LoadExtraConcurrencyClampedFrom）；
//   - BodyFile 的容器内路径表达（宿主绝对路径不得进容器命令）；
//   - ProbePath / VerifyProbe（serve 模式唯一的正确性判据，禁止 return nil 了事）。

// httpLoadTestSpec 返回一个最简 LoadSpec。
func httpLoadTestSpec() LoadSpec {
	return LoadSpec{
		DurationSeconds: 10,
		Concurrency:     8,
		RequestRate:     0,
		Target: LoadTarget{
			BaseURL: "http://127.0.0.1:32796",
			Host:    "127.0.0.1",
			Port:    32796,
			Mode:    LoadTargetModeLocalLoopback,
		},
	}
}

// TestHTTPLoadDriverBuildLoadPlan 校验命令逐字拼装（C3 的形态）。
func TestHTTPLoadDriverBuildLoadPlan(t *testing.T) {
	driver := NewHTTPLoadDriver(HTTPLoadOptions{Path: "/api/bench", Method: "post"})
	plan, err := driver.BuildLoadPlan(nil, httpLoadTestSpec())
	if err != nil {
		t.Fatalf("应拼装成功，实际错误: %v", err)
	}
	const want = "{{loadgen}} -url {{target}}/api/bench -method POST -duration 10 -concurrency 8 -rate 0 -proto rsi.load.v1"
	if plan.Command != want {
		t.Fatalf("命令不符\n实际: %s\n期望: %s", plan.Command, want)
	}
	if plan.Protocol != LoadProtocolV1 {
		t.Fatalf("协议版本不符: %q", plan.Protocol)
	}
	if plan.Timeout != 60*time.Second {
		t.Fatalf("10s 窗口应给出 60s 命令超时，实际: %s", plan.Timeout)
	}
	if len(plan.Extra) != 0 {
		t.Fatalf("未收敛时不应有留痕，实际: %v", plan.Extra)
	}
}

// TestHTTPLoadDriverDefaults 校验零值选项与零值 spec 的默认值。
func TestHTTPLoadDriverDefaults(t *testing.T) {
	plan, err := NewHTTPLoadDriver(HTTPLoadOptions{}).BuildLoadPlan(nil, LoadSpec{})
	if err != nil {
		t.Fatalf("应拼装成功，实际错误: %v", err)
	}
	const want = "{{loadgen}} -url {{target}}/ -method GET -duration 10 -concurrency 8 -rate 0 -proto rsi.load.v1"
	if plan.Command != want {
		t.Fatalf("默认值不符\n实际: %s\n期望: %s", plan.Command, want)
	}
}

// TestHTTPLoadDriverRejectsUnsupportedMetric 是待办 1 的核心断言：
// Manifest 声明了内置驱动产不出的指标 → 明确报错（不是静默产出空 extra）。
func TestHTTPLoadDriverRejectsUnsupportedMetric(t *testing.T) {
	driver := NewHTTPLoadDriver(HTTPLoadOptions{
		Path:            "/",
		DeclaredMetrics: []string{"throughput", "latency_p99_ms", "checksum"},
	})
	_, err := driver.BuildLoadPlan(nil, httpLoadTestSpec())
	if err == nil {
		t.Fatalf("声明 checksum 应报错（内置驱动产不出该指标）")
	}
	if !errors.Is(err, ErrUnsupportedSupplementalMetric) {
		t.Fatalf("应返回 ErrUnsupportedSupplementalMetric，实际: %v", err)
	}
	// 错误文案必须给出两条可操作的解法。
	for _, want := range []string{"checksum", "extra 通道仅在 Adapter 自带压测脚本时可用", "从 Manifest 移除该指标"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("错误信息应包含 %q，实际: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "throughput") {
		t.Fatalf("白名单内指标不应出现在错误里，实际: %v", err)
	}
}

// TestHTTPLoadDriverAcceptsBuiltinMetrics 校验白名单内的指标全部放行。
func TestHTTPLoadDriverAcceptsBuiltinMetrics(t *testing.T) {
	builtin := []string{
		"throughput", "error_rate",
		"latency_p50_ms", "latency_p90_ms", "latency_p95_ms", "latency_p99_ms",
		"latency_mean_ms", "latency_max_ms",
		"cpu_seconds", "cpu_cores", "memory_peak_bytes", "memory_mean_bytes",
	}
	driver := NewHTTPLoadDriver(HTTPLoadOptions{DeclaredMetrics: builtin})
	if _, err := driver.BuildLoadPlan(nil, httpLoadTestSpec()); err != nil {
		t.Fatalf("全部是内置指标时应成功，实际错误: %v", err)
	}
	// 空名与空白忽略（Manifest 里可能有未填名字的占位项）。
	driver = NewHTTPLoadDriver(HTTPLoadOptions{DeclaredMetrics: []string{"", "  "}})
	if _, err := driver.BuildLoadPlan(nil, httpLoadTestSpec()); err != nil {
		t.Fatalf("空指标名应被忽略，实际错误: %v", err)
	}
}

// TestHTTPLoadDriverClampsConcurrency 校验并发收敛 + 留痕（待办 3 的落点）。
func TestHTTPLoadDriverClampsConcurrency(t *testing.T) {
	spec := httpLoadTestSpec()
	spec.Concurrency = 100000
	plan, err := NewHTTPLoadDriver(HTTPLoadOptions{}).BuildLoadPlan(nil, spec)
	if err != nil {
		t.Fatalf("收敛不应报错，实际: %v", err)
	}
	if !strings.Contains(plan.Command, "-concurrency 4096") {
		t.Fatalf("命令里应是收敛后的并发度，实际: %s", plan.Command)
	}
	if got := plan.Extra[LoadExtraConcurrencyClampedFrom]; got != 100000 {
		t.Fatalf("留痕应记录**原始**并发度 100000，实际: %v", plan.Extra)
	}
	if !strings.Contains(plan.Command, "-concurrency 4096 ") {
		t.Fatalf("收敛值不应被引号或其他字符污染，实际: %s", plan.Command)
	}
}

// TestHTTPLoadDriverHeaders 校验 -header 渲染（字典序 + 含空格时加引号）。
func TestHTTPLoadDriverHeaders(t *testing.T) {
	driver := NewHTTPLoadDriver(HTTPLoadOptions{
		Headers: map[string]string{
			"X-Trace":  "abc",
			"X-Scenar": "read only",
			"":         "ignored",
		},
	})
	plan, err := driver.BuildLoadPlan(nil, httpLoadTestSpec())
	if err != nil {
		t.Fatalf("应拼装成功，实际: %v", err)
	}
	if !strings.Contains(plan.Command, `-header 'X-Scenar: read only'`) {
		t.Fatalf("含空格的头值必须加引号，实际: %s", plan.Command)
	}
	if !strings.Contains(plan.Command, "-header 'X-Trace: abc'") {
		t.Fatalf("应渲染 X-Trace 头（头值含空格时整体加引号），实际: %s", plan.Command)
	}
	if strings.Contains(plan.Command, "ignored") {
		t.Fatalf("空 key 应被跳过，实际: %s", plan.Command)
	}
	// 字典序：X-Scenar 在 X-Trace 之前。
	if strings.Index(plan.Command, "X-Scenar") > strings.Index(plan.Command, "X-Trace") {
		t.Fatalf("请求头应按 key 字典序渲染（保证命令稳定），实际: %s", plan.Command)
	}
}

// TestHTTPLoadDriverExpectStatus 校验期望状态码只在 >0 时渲染。
func TestHTTPLoadDriverExpectStatus(t *testing.T) {
	plan, err := NewHTTPLoadDriver(HTTPLoadOptions{ExpectStatus: 201}).BuildLoadPlan(nil, httpLoadTestSpec())
	if err != nil {
		t.Fatalf("应拼装成功，实际: %v", err)
	}
	if !strings.Contains(plan.Command, "-expect-status 201") {
		t.Fatalf("应渲染 -expect-status，实际: %s", plan.Command)
	}
	plan, err = NewHTTPLoadDriver(HTTPLoadOptions{}).BuildLoadPlan(nil, httpLoadTestSpec())
	if err != nil {
		t.Fatalf("应拼装成功，实际: %v", err)
	}
	if strings.Contains(plan.Command, "-expect-status") {
		t.Fatalf("0 表示默认语义，不应渲染 -expect-status，实际: %s", plan.Command)
	}
}

// TestHTTPLoadDriverBodyFilePathContract 校验请求体文件的路径表达：
// docker 客户端下宿主绝对路径必须转成容器内相对路径，work_dir 之外的一律报错。
func TestHTTPLoadDriverBodyFilePathContract(t *testing.T) {
	workDir := t.TempDir()
	payload := workDir + "/payload.json"

	// local：原样（本机路径天然有效）。
	plan, err := NewHTTPLoadDriver(HTTPLoadOptions{BodyFile: payload}).BuildLoadPlan(
		&Context{WorkDir: workDir}, httpLoadTestSpec())
	if err != nil {
		t.Fatalf("local 应成功，实际: %v", err)
	}
	if !strings.Contains(plan.Command, "-body-file "+payload) {
		t.Fatalf("local 应原样传宿主路径，实际: %s", plan.Command)
	}

	// docker：转成容器内相对路径，命令里不得出现宿主绝对路径。
	dockerCtx := &Context{
		WorkDir:      workDir,
		Environments: &ProgramEnvironments{Client: &Environment{Kind: EnvDocker, Image: "alpine:3"}},
	}
	plan, err = NewHTTPLoadDriver(HTTPLoadOptions{BodyFile: payload}).BuildLoadPlan(dockerCtx, httpLoadTestSpec())
	if err != nil {
		t.Fatalf("docker 应成功（work_dir 之内），实际: %v", err)
	}
	if strings.Contains(plan.Command, workDir) {
		t.Fatalf("容器命令里不得出现宿主绝对路径，实际: %s", plan.Command)
	}
	if !strings.Contains(plan.Command, "-body-file ./payload.json") {
		t.Fatalf("应转成相对 work_dir 的容器内路径，实际: %s", plan.Command)
	}

	// docker + work_dir 之外 → 可操作错误。
	plan, err = NewHTTPLoadDriver(HTTPLoadOptions{BodyFile: "/etc/passwd"}).BuildLoadPlan(dockerCtx, httpLoadTestSpec())
	if err == nil {
		t.Fatalf("work_dir 之外的路径应报错，实际得到命令: %s", plan.Command)
	}
	if !strings.Contains(err.Error(), "Mounts") {
		t.Fatalf("错误信息应提示增加 Mounts，实际: %v", err)
	}
}

// TestHTTPLoadDriverProbePath 校验探针路径归一。
func TestHTTPLoadDriverProbePath(t *testing.T) {
	cases := map[string]string{"": "/", "/": "/", "healthz": "/healthz", " /ready ": "/ready"}
	for in, want := range cases {
		if got := NewHTTPLoadDriver(HTTPLoadOptions{Path: in}).ProbePath(nil); got != want {
			t.Fatalf("ProbePath(%q) = %q，期望 %q", in, got, want)
		}
	}
}

// TestHTTPLoadDriverVerifyProbe 校验探针校验不是「直接 return nil」：
// 空体 / 全空白体必须报错（serve 模式唯一的正确性判据，放行等于关掉门禁）。
func TestHTTPLoadDriverVerifyProbe(t *testing.T) {
	driver := NewHTTPLoadDriver(HTTPLoadOptions{})
	if err := driver.VerifyProbe(nil, []byte(`{"status":"ok","n":1}`)); err != nil {
		t.Fatalf("正常响应体应通过，实际: %v", err)
	}
	for _, body := range [][]byte{nil, {}, []byte("   \n\t ")} {
		if err := driver.VerifyProbe(nil, body); err == nil {
			t.Fatalf("空响应体 / 空白响应体必须报错（body=%q）", string(body))
		}
	}
}

// TestHTTPLoadDriverIsLoadDriver 校验返回值的接口闭合性（可被 LoadDriverOf 识别）。
func TestHTTPLoadDriverIsLoadDriver(t *testing.T) {
	if _, ok := NewHTTPLoadDriver(HTTPLoadOptions{}).(LoadDriver); !ok {
		t.Fatalf("NewHTTPLoadDriver 必须返回 LoadDriver")
	}
}

// TestHTTPLoadDriverPlanExtraMergedIntoReport 校验窗口层把 plan.Extra 并入报告的通道。
//
// 这是「并发被收敛」留痕真正能被上层看到的地方：驱动只产出 plan.Extra，
// 合并发生在 RunLoadWindow（见 mergePlanExtra）。
func TestHTTPLoadDriverPlanExtraMergedIntoReport(t *testing.T) {
	spy := installTimeoutSpy(t)
	t.Setenv(LoadgenDirEnv, t.TempDir())

	spec := httpLoadTestSpec()
	spec.Concurrency = 9000
	plan, err := NewHTTPLoadDriver(HTTPLoadOptions{}).BuildLoadPlan(nil, spec)
	if err != nil {
		t.Fatalf("拼装失败: %v", err)
	}
	report, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		WorkDir:         t.TempDir(),
		DurationSeconds: spec.DurationSeconds,
		Plan:            plan,
		Target:          spec.Target,
	})
	if err != nil {
		t.Fatalf("窗口应成功，实际: %v", err)
	}
	if got := report.Extra[LoadExtraConcurrencyClampedFrom]; got != 9000 {
		t.Fatalf("报告里应能看到并发收敛留痕（原始 9000），实际: %v", report.Extra)
	}
	if !strings.Contains(spy.command, "-concurrency 4096") {
		t.Fatalf("执行层收到的命令应是收敛后的并发度，实际: %s", spy.command)
	}
}

// TestMergePlanExtraKeepsClientValue 校验合并时不覆盖客户端上报的同名指标。
func TestMergePlanExtraKeepsClientValue(t *testing.T) {
	report := &LoadReport{Extra: map[string]float64{LoadExtraConcurrencyClampedFrom: 1}}
	mergePlanExtra(report, map[string]float64{LoadExtraConcurrencyClampedFrom: 999, "other": 2})
	if report.Extra[LoadExtraConcurrencyClampedFrom] != 1 {
		t.Fatalf("客户端上报值应优先，实际: %v", report.Extra)
	}
	if report.Extra["other"] != 2 {
		t.Fatalf("缺失的键应被补上，实际: %v", report.Extra)
	}

	empty := &LoadReport{}
	mergePlanExtra(empty, map[string]float64{"k": 1})
	if empty.Extra["k"] != 1 {
		t.Fatalf("nil map 应被初始化，实际: %v", empty.Extra)
	}
	mergePlanExtra(nil, map[string]float64{"k": 1}) // 不得 panic
	mergePlanExtra(empty, nil)                      // 无留痕不得初始化空表
	if _, exists := (&LoadReport{}).Extra["k"]; exists {
		t.Fatalf("不应无故创建 Extra 键")
	}
}

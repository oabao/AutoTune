package rustadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/sandbox"
)

// testMainRs 是一份最小 Rust 程序（同时承载源码分析与运行用例）。
const testMainRs = `use std::time::Instant;

struct Counter {
    total: u64,
}

impl Counter {
    fn new() -> Self {
        Counter { total: 0 }
    }

    pub fn sum(&mut self, n: u64) -> u64 {
        let mut total = 0;
        for i in 0..n {
            total += i;
        }
        total
    }
}

fn compute_parallel(n: u64) -> u64 {
    (0..n).map(|x| x * 2).sum()
}

fn main() {
    let start = Instant::now();
    let mut c = Counter::new();
    let total = c.sum(1000) + compute_parallel(1000);
    println!("{\"status\":\"ok\",\"correctness\":true,\"checksum\":\"{}\",\"elapsed_ms\":{}}",
             total, start.elapsed().as_millis());
}
`

// newTestRustProject 在临时目录里铺一个 cargo 项目骨架，返回项目根。
func newTestRustProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte(testCargoToml), 0o644); err != nil {
		t.Fatalf("写入 Cargo.toml 失败: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatalf("创建 src 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.rs"), []byte(testMainRs), 0o644); err != nil {
		t.Fatalf("写入 main.rs 失败: %v", err)
	}
	return dir
}

func TestDescribe_ManifestRegistrable(t *testing.T) {
	a := New()
	m := a.Describe()
	if m.AdapterID != "rust-adapter" {
		t.Fatalf("adapter_id = %q, 期望 rust-adapter", m.AdapterID)
	}
	if m.Type != adapter.AdapterTypeLanguage || m.Language != "rust" {
		t.Fatalf("type/language 期望 language/rust，实际 %s/%s", m.Type, m.Language)
	}
	// 能力声明必须覆盖 Rust 的核心调优维度（profile / RUSTFLAGS / 构建）。
	for _, capability := range []string{
		adapter.CapProgramDiscovery, adapter.CapParameterDiscovery,
		adapter.CapRuntimeTuning, adapter.CapBenchmark,
		adapter.CapCorrectnessValidation, adapter.CapSourceAnalysis,
		adapter.CapSourcePatch, adapter.CapBuild,
	} {
		if !m.SupportsCapability(capability) {
			t.Errorf("缺少能力声明 %s", capability)
		}
	}
	if !m.SupportsLanguage("rust") {
		t.Errorf("应支持 rust 语言")
	}
	// Manifest 必须能通过注册表校验（否则 GET /api/v1/adapters 看不到）。
	if err := adapter.NewRegistry().Register(a); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
}

func TestDiscover_FindsCargoProject(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	res, err := a.Discover(&adapter.Context{WorkDir: dir, ProgramID: "demo"})
	if err != nil {
		t.Fatalf("Discover 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("Discover 失败: %+v", res)
	}
	if got := res.Data["build_system"]; got != "cargo" {
		t.Errorf("build_system = %v, 期望 cargo", got)
	}
	if got := res.Data["cargo_toml"]; got != "Cargo.toml" {
		t.Errorf("cargo_toml = %v, 期望 Cargo.toml", got)
	}
	if got := res.Data["package_name"]; got != "rust-demo" {
		t.Errorf("package_name = %v, 期望 rust-demo", got)
	}
	if got := res.Data["edition"]; got != "2021" {
		t.Errorf("edition = %v, 期望 2021", got)
	}
	if got := res.Data["has_entry_point"]; got != true {
		t.Errorf("has_entry_point = %v, 期望 true", got)
	}
	if got := res.Data["is_bin"]; got != true {
		t.Errorf("is_bin = %v, 期望 true", got)
	}
	if got := res.Data["source_file"]; got != filepath.Join("src", "main.rs") {
		t.Errorf("source_file = %v, 期望 src/main.rs", got)
	}
	// cargo 是否安装不影响结构发现，只需字段存在。
	if _, ok := res.Data["cargo_available"]; !ok {
		t.Errorf("缺少 cargo_available 字段")
	}
}

func TestDiscover_RejectsNonRustProject(t *testing.T) {
	dir := t.TempDir()
	a := New()
	res, err := a.Discover(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("Discover 不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("空目录应返回 FAILED，实际 %s", res.Status)
	}
	if !strings.Contains(res.Error, "Cargo.toml") {
		t.Errorf("错误信息应提示 Cargo.toml，实际 %q", res.Error)
	}
}

func TestDiscover_RequiresWorkDir(t *testing.T) {
	a := New()
	for _, ctx := range []*adapter.Context{nil, {WorkDir: "  "}} {
		res, err := a.Discover(ctx)
		if err != nil {
			t.Fatalf("不应返回 Go error: %v", err)
		}
		if res.Status != adapter.StatusFailed {
			t.Errorf("缺少 work_dir 应失败")
		}
	}
}

func TestInspect_ReportsFunctionsAndTypes(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	res, err := a.Inspect(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("Inspect 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("Inspect 失败: %+v", res)
	}
	funcs, _ := res.Data["functions"].([]string)
	joined := strings.Join(funcs, ",")
	for _, want := range []string{"new", "sum", "compute_parallel", "main"} {
		if !strings.Contains(joined, want) {
			t.Errorf("函数列表 %v 缺少 %s", funcs, want)
		}
	}
	types, _ := res.Data["types"].([]string)
	if len(types) != 1 || types[0] != "Counter" {
		t.Errorf("types = %v, 期望 [Counter]", types)
	}
	if lines, _ := res.Data["lines"].(int); lines <= 0 {
		t.Errorf("lines 应为正数，实际 %v", res.Data["lines"])
	}
}

func TestDiscoverParameters_CoversRustDimensions(t *testing.T) {
	a := New()
	res, err := a.DiscoverParameters(&adapter.Context{
		Configuration: map[string]interface{}{ParamLTO: "thin"},
	})
	if err != nil {
		t.Fatalf("DiscoverParameters 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("DiscoverParameters 失败: %+v", res)
	}
	names := make(map[string]bool, len(res.Parameters))
	for _, p := range res.Parameters {
		names[p.Name] = true
	}
	for _, want := range []string{
		ParamOptLevel, ParamLTO, ParamCodegenUnits, ParamPanic, ParamStrip, ParamIncremental,
		ParamTargetCPU, ParamTargetFeatures,
		ParamRayonThreads, ParamTokioWorkerThreads, ParamMallocArenaMax,
		ParamJobs, ParamBinName, ParamWorkers, ParamSize, ParamIterations,
	} {
		if !names[want] {
			t.Errorf("参数 Schema 缺少 %s", want)
		}
	}
	current, _ := res.Data["current"].(map[string]interface{})
	if current[ParamLTO] != "thin" {
		t.Errorf("current[lto] 应反映已配置值 thin，实际 %v", current[ParamLTO])
	}
	if current[ParamOptLevel] != "3" {
		t.Errorf("current[opt_level] 应回退默认值 3，实际 %v", current[ParamOptLevel])
	}
	if _, ok := res.Data["apply_target"]; !ok {
		t.Errorf("应声明参数落地点（apply_target）")
	}
}

func TestApplyConfiguration_WritesProfileThenRollback(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	original, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("读取原始 Cargo.toml 失败: %v", err)
	}

	a := New()
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		ParamLTO:            "fat",
		ParamOptLevel:       "3",
		ParamCodegenUnits:   1,
		ParamTargetCPU:      "native",
		ParamRayonThreads:   8,
		ParamIncremental:    false,
		ParamStrip:          "debuginfo",
		ParamPanic:          "abort",
		ParamIterations:     2,
		ParamWorkers:        2,
		ParamSize:           1000,
		ParamTargetFeatures: "+avx2",
	})
	if err != nil {
		t.Fatalf("ApplyConfiguration 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("ApplyConfiguration 失败: %+v", res)
	}
	if got := ctx.Configuration[ParamLTO]; got != "fat" {
		t.Errorf("配置未合并: lto = %v", got)
	}
	if got := res.Data["rebuild_required"]; got != true {
		t.Errorf("profile 变更应声明需要重建，实际 %v", got)
	}
	if got := res.Data["rustflags"]; got != "-C target-cpu=native -C target-feature=+avx2" {
		t.Errorf("rustflags = %v", got)
	}
	if got := res.Data["cargo_toml"]; got != "Cargo.toml" {
		t.Errorf("cargo_toml = %v, 期望 Cargo.toml", got)
	}

	patched, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("读取改写后的 Cargo.toml 失败: %v", err)
	}
	text := string(patched)
	for _, want := range []string{
		"[profile.release]",
		`lto = "fat"`,
		"opt-level = 3",
		"codegen-units = 1",
		`strip = "debuginfo"`,
		`panic = "abort"`,
		"incremental = false",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Cargo.toml 缺少 %q：\n%s", want, text)
		}
	}

	// 幂等：再次应用同一份配置，文件内容不变。
	if _, err := a.ApplyConfiguration(ctx, map[string]interface{}{ParamLTO: "fat", ParamOptLevel: "3"}); err != nil {
		t.Fatalf("第二次 ApplyConfiguration 失败: %v", err)
	}
	again, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("再次读取失败: %v", err)
	}
	if string(again) != text {
		t.Errorf("重复应用应幂等")
	}

	// 回滚：配置与 Cargo.toml 都回到应用前状态。
	rb, err := a.RollbackConfig(ctx)
	if err != nil {
		t.Fatalf("RollbackConfig 返回错误: %v", err)
	}
	if rb.Status != adapter.StatusSuccess {
		t.Fatalf("RollbackConfig 失败: %+v", rb)
	}
	restoredToml, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("回滚后读取失败: %v", err)
	}
	if string(restoredToml) != string(original) {
		t.Errorf("回滚后 Cargo.toml 应与原始一致：\n实际:\n%s\n期望:\n%s", restoredToml, original)
	}
	if len(ctx.Configuration) != 0 {
		t.Errorf("回滚后配置应为空，实际 %v", ctx.Configuration)
	}
	if _, err := os.Stat(tomlPath + cargoTomlBackupSuffix); !os.IsNotExist(err) {
		t.Errorf("回滚后应清理侧车备份")
	}
	// 幂等：没有快照时回滚直接成功。
	rbAgain, err := a.RollbackConfig(ctx)
	if err != nil || rbAgain.Status != adapter.StatusSuccess {
		t.Fatalf("无快照回滚应成功，实际 %+v err=%v", rbAgain, err)
	}
}

func TestApplyConfiguration_InvalidValueFails(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{ParamOptLevel: "9"})
	if err != nil {
		t.Fatalf("不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("非法取值应失败，实际 %+v", res)
	}
	// 校验失败不得写入 Cargo.toml。
	content, err := os.ReadFile(filepath.Join(dir, "Cargo.toml"))
	if err != nil {
		t.Fatalf("读取 Cargo.toml 失败: %v", err)
	}
	if strings.Contains(string(content), "[profile.release]") {
		t.Errorf("校验失败不应改写 Cargo.toml：\n%s", content)
	}
}

func TestApplyConfiguration_RequiresCargoTomlWhenProfileSet(t *testing.T) {
	dir := t.TempDir() // 没有 Cargo.toml
	a := New()
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{ParamLTO: "thin"})
	if err != nil {
		t.Fatalf("不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("缺少 Cargo.toml 时应失败（避免静默不生效），实际 %+v", res)
	}
	if len(ctx.Configuration) != 0 {
		t.Errorf("失败后配置应回滚为空，实际 %v", ctx.Configuration)
	}
}

func TestApplyConfiguration_OnlyRuntimeParamsSkipsToml(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	before, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("读取 Cargo.toml 失败: %v", err)
	}
	a := New()
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		ParamRayonThreads: 4,
		ParamWorkers:      2,
	})
	if err != nil {
		t.Fatalf("ApplyConfiguration 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("仅运行时参数应成功: %+v", res)
	}
	if got := res.Data["rebuild_required"]; got != false {
		t.Errorf("仅运行时参数不应要求重建，实际 %v", got)
	}
	after, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("读取 Cargo.toml 失败: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("未配置 profile 参数时不应改写 Cargo.toml")
	}
}

func TestParseTargetOutput_ToleratesLogs(t *testing.T) {
	out := []byte("cargo: running demo\n" +
		"{\"status\":\"ok\",\"throughput\":123.5,\"latency_ms\":1.2,\"cpu_seconds\":0.3," +
		"\"memory_bytes\":1024,\"checksum\":\"abc\",\"correctness\":true,\"binary_bytes\":4096}\n")
	r, err := parseTargetOutput(out)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if r.Throughput != 123.5 || r.CPUSeconds != 0.3 || r.MemoryBytes != 1024 {
		t.Errorf("字段解析不符: %+v", r)
	}
	if !r.Correctness || r.Checksum != "abc" {
		t.Errorf("正确性字段解析不符: %+v", r)
	}
	if r.BinaryBytes != 4096 {
		t.Errorf("binary_bytes 解析不符: %d", r.BinaryBytes)
	}
}

func TestParseTargetOutput_Errors(t *testing.T) {
	if _, err := parseTargetOutput(nil); err == nil {
		t.Errorf("空输出应报错")
	}
	if _, err := parseTargetOutput([]byte("not json")); err == nil {
		t.Errorf("非法 JSON 应报错")
	}
}

func TestMetricsOf_IncludesBinaryBytesAndConfig(t *testing.T) {
	r := &targetResult{Throughput: 10, LatencyMs: 2, CPUSeconds: 1, MemoryBytes: 100, BinaryBytes: 8192}
	cfg := map[string]interface{}{ParamLTO: "fat", ParamRayonThreads: 4}
	res := metricsOf(r, cfg)
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("metricsOf 状态不符: %s", res.Status)
	}
	if got := res.Metrics["throughput"]; got.Value != 10 || got.Unit != "ops_per_sec" {
		t.Errorf("throughput 指标不符: %+v", got)
	}
	if got := res.Metrics["binary_bytes"]; got.Value != 8192 || got.Unit != "bytes" {
		t.Errorf("binary_bytes 指标不符: %+v", got)
	}
	profile, _ := res.Data["profile"].(map[string]string)
	if profile["lto"] != `"fat"` {
		t.Errorf("Data.profile 应反映生效配置，实际 %v", res.Data["profile"])
	}
	env, _ := res.Data["environment"].([]string)
	if len(env) != 1 || env[0] != "RAYON_NUM_THREADS=4" {
		t.Errorf("Data.environment 不符: %v", env)
	}
	// 未上报体积时不应出现 binary_bytes（避免 0 值污染对比）。
	res2 := metricsOf(&targetResult{}, nil)
	if _, ok := res2.Metrics["binary_bytes"]; ok {
		t.Errorf("未上报体积时不应产生 binary_bytes")
	}
}

func TestSetSandboxLimits_AppliesDefaultTimeout(t *testing.T) {
	a := New()
	a.SetSandboxLimits(sandbox.Limits{}) // TimeoutSeconds<=0 → 回退默认
	if a.limits.TimeoutSeconds != programTimeoutSeconds {
		t.Errorf("limits.TimeoutSeconds = %d, 期望 %d", a.limits.TimeoutSeconds, programTimeoutSeconds)
	}
	a.SetSandboxLimits(sandbox.Limits{TimeoutSeconds: 7, MemoryLimitMB: 64})
	if a.limits.TimeoutSeconds != 7 || a.limits.MemoryLimitMB != 64 {
		t.Errorf("limits 未生效: %+v", a.limits)
	}
	// 运行期按 dir 重建沙箱时必须沿用注入的限制。
	sb := a.currentSandbox(t.TempDir())
	if sb == nil {
		t.Fatalf("currentSandbox 返回 nil")
	}
}

func TestValidateEnvironment_SkipsWithoutCargo(t *testing.T) {
	if _, _, ok := cargoInfo(); ok {
		t.Skip("本机已安装 cargo，跳过「缺失降级」用例")
	}
	a := New()
	res, err := a.ValidateEnvironment(&adapter.Context{})
	if err != nil {
		t.Fatalf("不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Errorf("cargo 缺失应返回 FAILED，实际 %s", res.Status)
	}
	if !strings.Contains(res.Error, "cargo") {
		t.Errorf("错误信息应提及 cargo，实际 %q", res.Error)
	}
}

func TestBuild_SkipsWithoutCargo(t *testing.T) {
	if _, _, ok := cargoInfo(); ok {
		t.Skip("本机已安装 cargo，跳过「缺失降级」用例")
	}
	dir := newTestRustProject(t)
	a := New()
	res, err := a.Build(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("cargo 缺失时构建应失败，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "cargo") {
		t.Errorf("错误信息应提及 cargo，实际 %q", res.Error)
	}
}

func TestStopAndHealthCheck_WithoutProcess(t *testing.T) {
	a := New()
	res, err := a.Stop(&adapter.Context{})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("未启动时 Stop 应幂等成功，实际 %+v err=%v", res, err)
	}
	hc, err := a.HealthCheck(&adapter.Context{})
	if err != nil || hc.Health != adapter.HealthUnknown {
		t.Fatalf("未启动时 HealthCheck 应为 UNKNOWN，实际 %+v err=%v", hc, err)
	}
}

func TestBuildTimeoutSeconds_Defaults(t *testing.T) {
	if got := buildTimeoutSeconds(nil); got != int(buildTimeoutDefault.Seconds()) {
		t.Errorf("默认构建超时应为 %v，实际 %d", buildTimeoutDefault, got)
	}
	ctx := &adapter.Context{Build: &adapter.BuildSpec{BuildTimeoutSeconds: 42}}
	if got := buildTimeoutSeconds(ctx); got != 42 {
		t.Errorf("显式超时未生效，实际 %d", got)
	}
}

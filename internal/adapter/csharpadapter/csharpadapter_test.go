package csharpadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// testCsproj 是一份最小的 SDK 风格 csproj（仅用于结构发现，不参与真实构建）。
const testCsproj = `<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <OutputType>Exe</OutputType>
    <TargetFramework>net8.0</TargetFramework>
    <Nullable>enable</Nullable>
  </PropertyGroup>
</Project>
`

// testProgram 是一份最小 C# 程序（同时承载源码分析用例）。
const testProgram = `using System;

namespace Demo
{
    public static class Program
    {
        public static void Main(string[] args)
        {
            var n = 1000000;
            var sum = Sum(n);
            Console.WriteLine("{\"status\":\"ok\",\"correctness\":true,\"checksum\":\"" + sum + "\"}");
        }

        // 计算密集方法，也是命名启发式的热点候选
        public static long Sum(int n)
        {
            long total = 0;
            for (var i = 0; i < n; i++)
            {
                total += i;
            }
            return total;
        }

        public static long Process(int n)
        {
            return Sum(n);
        }
    }
}
`

// newTestProject 在临时目录里铺一个 C# 项目骨架，返回项目根。
func newTestProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Demo.csproj"), []byte(testCsproj), 0o644); err != nil {
		t.Fatalf("写入 csproj 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Program.cs"), []byte(testProgram), 0o644); err != nil {
		t.Fatalf("写入 Program.cs 失败: %v", err)
	}
	return dir
}

func TestDescribe_ManifestRegistrable(t *testing.T) {
	a := New()
	m := a.Describe()
	if m.AdapterID != "csharp-adapter" {
		t.Fatalf("adapter_id = %q, 期望 csharp-adapter", m.AdapterID)
	}
	if m.Type != adapter.AdapterTypeLanguage || m.Language != "csharp" {
		t.Fatalf("type/language 期望 language/csharp，实际 %s/%s", m.Type, m.Language)
	}
	// 能力声明必须覆盖 C# 的核心调优维度（GC/JIT/构建）。
	for _, cap := range []string{
		adapter.CapProgramDiscovery, adapter.CapParameterDiscovery,
		adapter.CapRuntimeTuning, adapter.CapBenchmark,
		adapter.CapCorrectnessValidation, adapter.CapSourceAnalysis,
		adapter.CapSourcePatch, adapter.CapBuild,
	} {
		if !m.SupportsCapability(cap) {
			t.Errorf("缺少能力声明 %s", cap)
		}
	}
	if !m.SupportsLanguage("csharp") {
		t.Errorf("应支持 csharp 语言")
	}
	// Manifest 必须能通过注册表校验（否则 GET /api/v1/adapters 看不到）。
	if err := adapter.NewRegistry().Register(a); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
}

func TestDiscover_FindsProjectAndFramework(t *testing.T) {
	dir := newTestProject(t)
	a := New()
	res, err := a.Discover(&adapter.Context{WorkDir: dir, ProgramID: "demo"})
	if err != nil {
		t.Fatalf("Discover 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("Discover 失败: %+v", res)
	}
	if got := res.Data["target_framework"]; got != "net8.0" {
		t.Fatalf("target_framework = %v, 期望 net8.0", got)
	}
	if got := res.Data["project_file"]; got != "Demo.csproj" {
		t.Fatalf("project_file = %v, 期望 Demo.csproj", got)
	}
	if got := res.Data["has_entry_point"]; got != true {
		t.Fatalf("has_entry_point = %v, 期望 true", got)
	}
	if got := res.Data["build_system"]; got != "dotnet" {
		t.Fatalf("build_system = %v, 期望 dotnet", got)
	}
	// dotnet 是否安装不影响结构发现，只需字段存在。
	if _, ok := res.Data["dotnet_available"]; !ok {
		t.Fatalf("应返回 dotnet_available 字段: %v", res.Data)
	}
}

func TestDiscover_RejectsNonCSharpDir(t *testing.T) {
	dir := t.TempDir()
	a := New()
	res, err := a.Discover(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("Discover 不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("空目录应识别为非 C# 项目，实际 %+v", res)
	}
	if res.Error == "" {
		t.Fatalf("失败结果必须带结构化错误信息")
	}
}

func TestDiscover_RequiresWorkDir(t *testing.T) {
	a := New()
	res, _ := a.Discover(nil)
	if res.Status != adapter.StatusFailed {
		t.Fatalf("nil ctx 应失败，实际 %+v", res)
	}
}

func TestInspect_ReportsFunctions(t *testing.T) {
	dir := newTestProject(t)
	a := New()
	res, err := a.Inspect(&adapter.Context{WorkDir: dir})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("Inspect 失败: %+v %v", res, err)
	}
	funcs, _ := res.Data["functions"].([]string)
	joined := strings.Join(funcs, ",")
	for _, want := range []string{"Main", "Sum", "Process"} {
		if !strings.Contains(joined, want) {
			t.Errorf("函数列表 %v 缺少 %s", funcs, want)
		}
	}
	classes, _ := res.Data["classes"].([]string)
	if len(classes) == 0 || classes[0] != "Program" {
		t.Errorf("classes = %v, 期望含 Program", classes)
	}
}

func TestValidateEnvironment_NoSDKIsStructuredFailure(t *testing.T) {
	a := New()
	res, err := a.ValidateEnvironment(&adapter.Context{})
	if err != nil {
		t.Fatalf("ValidateEnvironment 不应返回执行错误: %v", err)
	}
	if _, _, ok := dotnetInfo(); !ok {
		if res.Status != adapter.StatusFailed || !strings.Contains(res.Error, "dotnet") {
			t.Fatalf("无 SDK 时应返回结构化失败，实际 %+v", res)
		}
		return
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("有 SDK 时应成功，实际 %+v", res)
	}
	if res.Data["dotnet_version"] == "" {
		t.Errorf("应返回 dotnet 版本: %v", res.Data)
	}
}

func TestParseTargetOutput_ToleratesLogPrefix(t *testing.T) {
	out := []byte("Hosting started on port 8080\r\n{\"status\":\"ok\",\"throughput\":12.5,\"latency_ms\":3.5," +
		"\"cpu_seconds\":1.25,\"memory_bytes\":4096,\"checksum\":\"abc\",\"correctness\":true}\r\n")
	r, err := parseTargetOutput(out)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if r.Throughput != 12.5 || r.LatencyMs != 3.5 || r.CPUSeconds != 1.25 || r.MemoryBytes != 4096 {
		t.Fatalf("指标解析不正确: %+v", r)
	}
	if !r.Correctness || r.Checksum != "abc" {
		t.Fatalf("正确性字段解析不正确: %+v", r)
	}
}

func TestParseTargetOutput_EmptyAndBroken(t *testing.T) {
	if _, err := parseTargetOutput(nil); err == nil {
		t.Fatalf("空输出应报错")
	}
	if _, err := parseTargetOutput([]byte("not json at all")); err == nil {
		t.Fatalf("非法输出应报错")
	}
}

func TestMetricsOf_IncludesUnitsAndGCMetrics(t *testing.T) {
	r := &targetResult{
		Throughput: 100, LatencyMs: 2, CPUSeconds: 0.5, MemoryBytes: 2048,
		GCHeapBytes: 1024, AllocatedBytes: 4096,
	}
	res := metricsOf(r, map[string]interface{}{ParamGCServer: true})
	for name, m := range res.Metrics {
		if m.Unit == "" {
			t.Errorf("指标 %s 缺少单位（D03 §11.2）", name)
		}
	}
	if _, ok := res.Metrics["gc_heap_bytes"]; !ok {
		t.Errorf("应包含 gc_heap_bytes，实际 %v", res.Metrics)
	}
	if _, ok := res.Metrics["allocated_bytes"]; !ok {
		t.Errorf("应包含 allocated_bytes，实际 %v", res.Metrics)
	}
	env, _ := res.Data["gc_environment"].([]string)
	if !contains(env, "DOTNET_gcServer=1") {
		t.Errorf("gc_environment 应记录 DOTNET_gcServer=1，实际 %v", env)
	}
}

func TestApplyConfiguration_IdempotentAndRollback(t *testing.T) {
	a := New()
	ctx := &adapter.Context{WorkDir: t.TempDir()}
	cfg := map[string]interface{}{ParamGCServer: true, ParamWorkers: 8}

	for i := 0; i < 2; i++ { // 幂等：重复应用结果一致
		res, err := a.ApplyConfiguration(ctx, cfg)
		if err != nil || res.Status != adapter.StatusSuccess {
			t.Fatalf("第 %d 次应用配置失败: %+v %v", i+1, res, err)
		}
		if got := ctx.Configuration[ParamGCServer]; got != true {
			t.Fatalf("gc_server 未写入: %v", got)
		}
		if got := ctx.Configuration[ParamWorkers]; got != 8 {
			t.Fatalf("workers 归一化失败（应为 int 8）: %v (%T)", got, got)
		}
	}

	res, err := a.RollbackConfig(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚失败: %+v %v", res, err)
	}
	if len(ctx.Configuration) != 0 {
		t.Fatalf("回滚后配置应为空，实际 %v", ctx.Configuration)
	}
	// 无快照时回滚是幂等成功。
	if res, _ := a.RollbackConfig(ctx); res.Status != adapter.StatusSuccess {
		t.Fatalf("重复回滚应幂等成功: %+v", res)
	}
}

func TestApplyConfiguration_RejectsInvalidValue(t *testing.T) {
	a := New()
	ctx := &adapter.Context{WorkDir: t.TempDir()}
	cases := []map[string]interface{}{
		{ParamGCServer: "not-a-bool"},
		{ParamWorkers: 0},                      // 低于下界 1
		{ParamConfiguration: "Fast"},           // 不在枚举内
		{ParamGCHeapHardLimitMB: 999999999999}, // 超过上界
	}
	for _, cfg := range cases {
		res, err := a.ApplyConfiguration(ctx, cfg)
		if err != nil {
			t.Fatalf("不应返回执行错误: %v", err)
		}
		if res.Status != adapter.StatusFailed {
			t.Fatalf("非法配置 %v 应被拒绝，实际 %+v", cfg, res)
		}
	}
}

func TestBuild_UsesBuildSpecCommand(t *testing.T) {
	ctx := &adapter.Context{
		WorkDir: newTestProject(t),
		Build:   &adapter.BuildSpec{BuildCommand: "echo custom-build-ok"},
	}
	a := New()
	res, err := a.Build(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("契约构建命令应被使用: %+v %v", res, err)
	}
	br, ok := res.Data["build"].(adapter.BuildResult)
	if !ok || !strings.Contains(br.Log, "custom-build-ok") {
		t.Fatalf("构建日志应含契约命令输出，实际 %+v", res.Data["build"])
	}
}

func TestRunTests_ValidationCommandGate(t *testing.T) {
	ctx := &adapter.Context{WorkDir: newTestProject(t), Build: &adapter.BuildSpec{ValidationCmd: "exit 1"}}
	a := New()
	if res, _ := a.RunTests(ctx); res.Status == adapter.StatusSuccess {
		t.Fatalf("验证命令 exit 1 应导致失败（门禁拦截）")
	}
	ctx.Build.ValidationCmd = "true"
	res, err := a.RunTests(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("验证命令 true 应通过: %+v %v", res, err)
	}
}

func TestRunTests_ContractChecks(t *testing.T) {
	ctx := &adapter.Context{
		WorkDir: newTestProject(t),
		Build: &adapter.BuildSpec{Checks: []adapter.CorrectnessCheck{
			{Type: "unit", Name: "echo 通过", Command: "true", Mandatory: true},
		}},
	}
	a := New()
	res, err := a.RunTests(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("契约检查应通过: %+v %v", res, err)
	}
}

func TestPublishAndRun_RequiresDotnet(t *testing.T) {
	if _, _, ok := dotnetInfo(); !ok {
		t.Skip("本机无 dotnet SDK，跳过发布/运行集成用例")
	}
	dir := newTestProject(t)
	ctx := &adapter.Context{WorkDir: dir}
	a := New()

	res, err := a.Build(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("dotnet publish 应成功: %+v %v", res, err)
	}
	br, _ := res.Data["build"].(adapter.BuildResult)
	if len(br.Artifacts) == 0 || br.Artifacts[0].Hash == "" {
		t.Fatalf("构建应记录制品哈希: %+v", br)
	}
	// 测试程序只输出 status/correctness，不含性能字段，RunTests 依赖 correctness。
	if res, err := a.RunTests(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("发布后正确性校验应通过: %+v %v", res, err)
	}
}

func TestCollectMetrics_SkipsWithoutDotnet(t *testing.T) {
	if _, _, ok := dotnetInfo(); !ok {
		t.Skip("本机无 dotnet SDK，跳过指标采集集成用例")
	}
	ctx := &adapter.Context{WorkDir: newTestProject(t)}
	a := New()
	if res, err := a.CollectMetrics(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("指标采集应成功: %+v %v", res, err)
	}
}

func TestStartStop_NoProductIsStructuredFailure(t *testing.T) {
	// 无产物且无 csproj 时，Start 必须返回结构化失败而不是 panic。
	a := New()
	res, err := a.Start(&adapter.Context{WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Start 不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("无项目/产物时 Start 应失败，实际 %+v", res)
	}
	// Stop/HealthCheck 必须幂等安全。
	if res, _ := a.Stop(nil); res.Status != adapter.StatusSuccess {
		t.Fatalf("Stop 应幂等成功: %+v", res)
	}
	hc, _ := a.HealthCheck(nil)
	if hc.Health != adapter.HealthUnknown {
		t.Fatalf("未启动时健康状态应为 UNKNOWN，实际 %q", hc.Health)
	}
}

func TestDiscoverParameters_IncludesCSharpDimensions(t *testing.T) {
	a := New()
	res, err := a.DiscoverParameters(&adapter.Context{Configuration: map[string]interface{}{ParamGCServer: true}})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("DiscoverParameters 失败: %+v %v", res, err)
	}
	names := map[string]adapter.ParameterSchema{}
	for _, p := range res.Parameters {
		names[p.Name] = p
	}
	want := []string{
		ParamGCServer, ParamGCConcurrent, ParamGCRetainVM, ParamGCHeapHardLimitMB, ParamGCHeapCount,
		ParamTieredCompilation, ParamTieredPGO, ParamReadyToRun,
		ParamThreadPoolMinThreads, ParamThreadPoolMaxThreads,
		ParamConfiguration, ParamSelfContained, ParamRuntimeIdentifier,
		ParamPublishReadyToRun, ParamInvariantGlobalization,
		ParamWorkers, ParamSize, ParamIterations,
	}
	for _, name := range want {
		if _, ok := names[name]; !ok {
			t.Errorf("缺少参数 %s", name)
		}
	}
	for name, p := range names {
		if p.Type == "" || p.Scope == "" {
			t.Errorf("参数 %s 缺少 type/scope: %+v", name, p)
		}
	}
	current, _ := res.Data["current"].(map[string]interface{})
	if current[ParamGCServer] != true {
		t.Errorf("current 应反映已配置值，实际 %v", current[ParamGCServer])
	}
}

// contains 判断字符串切片是否包含目标值（测试助手）。
func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

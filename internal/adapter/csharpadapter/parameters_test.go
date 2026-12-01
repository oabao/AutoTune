package csharpadapter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// newCtxWithBuildTimeout 构造一份带构建超时契约的 ctx（供超时用例复用）。
func newCtxWithBuildTimeout(seconds int) *adapter.Context {
	return &adapter.Context{Build: &adapter.BuildSpec{BuildTimeoutSeconds: seconds}}
}

func TestRuntimeEnvironment_MapsGCDimensions(t *testing.T) {
	cfg := map[string]interface{}{
		ParamGCServer:             true,
		ParamGCConcurrent:         false,
		ParamGCRetainVM:           true,
		ParamGCHeapHardLimitMB:    256,
		ParamGCHeapCount:          4,
		ParamTieredCompilation:    false,
		ParamTieredPGO:            true,
		ParamReadyToRun:           false,
		ParamThreadPoolMinThreads: 16,
		ParamThreadPoolMaxThreads: 128,
		ParamSize:                 1024,
		ParamWorkers:              8,
	}
	env := runtimeEnvironment(cfg)
	want := []string{
		"DOTNET_gcServer=1",
		"DOTNET_gcConcurrent=0",
		"DOTNET_GCRetainVM=1",
		"DOTNET_GCHeapHardLimit=0x10000000", // 256MB = 268435456
		"DOTNET_GCHeapCount=4",
		"DOTNET_TieredCompilation=0",
		"DOTNET_TieredPGO=1",
		"DOTNET_ReadyToRun=0",
		"DOTNET_ThreadPool_MinThreads=16",
		"DOTNET_ThreadPool_MaxThreads=128",
		"CSHARP_DEMO_SIZE=1024",
		"CSHARP_DEMO_WORKERS=8",
	}
	// runtimeEnvironment 按字典序输出以保证确定性，比较时对期望值同样排序。
	sort.Strings(want)
	if strings.Join(env, "\n") != strings.Join(want, "\n") {
		t.Fatalf("环境变量映射不符：\n实际 %v\n期望 %v", env, want)
	}
}

func TestRuntimeEnvironment_OnlyExplicitKeys(t *testing.T) {
	// 未配置的参数不应产生环境变量（否则实验记录里的配置与实际生效不一致）。
	if env := runtimeEnvironment(nil); len(env) != 0 {
		t.Fatalf("nil 配置应为空，实际 %v", env)
	}
	env := runtimeEnvironment(map[string]interface{}{ParamGCServer: true})
	if len(env) != 1 || env[0] != "DOTNET_gcServer=1" {
		t.Fatalf("只应输出显式配置项，实际 %v", env)
	}
	// 0 值的线程池/堆上限视为「不限制」，不输出环境变量。
	env = runtimeEnvironment(map[string]interface{}{
		ParamGCHeapHardLimitMB:    0,
		ParamThreadPoolMinThreads: 0,
		ParamGCServer:             false,
	})
	if len(env) != 1 || env[0] != "DOTNET_gcServer=0" {
		t.Fatalf("0 值上限不应输出，实际 %v", env)
	}
}

func TestRuntimeConfigProperties(t *testing.T) {
	cfg := map[string]interface{}{
		ParamGCServer:             true,
		ParamGCHeapHardLimitMB:    512,
		ParamGCHeapCount:          2,
		ParamTieredCompilation:    false,
		ParamThreadPoolMinThreads: 32,
	}
	props := runtimeConfigProperties(cfg)
	if props["System.GC.Server"] != true {
		t.Errorf("System.GC.Server 缺失: %v", props)
	}
	if got, _ := props["System.GC.HeapHardLimit"].(int64); got != 512<<20 {
		t.Errorf("System.GC.HeapHardLimit = %v, 期望 %d", props["System.GC.HeapHardLimit"], 512<<20)
	}
	if props["System.GC.HeapCount"] != 2 {
		t.Errorf("System.GC.HeapCount 缺失: %v", props)
	}
	if props["System.Runtime.TieredCompilation"] != false {
		t.Errorf("System.Runtime.TieredCompilation 缺失: %v", props)
	}
	if props["System.Threading.ThreadPool.MinThreads"] != 32 {
		t.Errorf("ThreadPool.MinThreads 缺失: %v", props)
	}
}

func TestRuntimeConfigJSON_ValidJSON(t *testing.T) {
	b, err := runtimeConfigJSON(map[string]interface{}{ParamGCServer: true}, "net8.0")
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("生成的内容不是合法 JSON: %v\n%s", err, b)
	}
	opts, _ := doc["runtimeOptions"].(map[string]interface{})
	if opts["tfm"] != "net8.0" {
		t.Errorf("tfm 缺失: %v", opts)
	}
	// 空 tfm 应回退默认值。
	b, _ = runtimeConfigJSON(nil, "")
	if !strings.Contains(string(b), defaultTargetFramework) {
		t.Errorf("空 tfm 应回退 %s: %s", defaultTargetFramework, b)
	}
}

func TestMergeRuntimeConfig_PreservesFrameworkAndOverwritesProps(t *testing.T) {
	base := []byte(`{
  "runtimeOptions": {
    "tfm": "net8.0",
    "framework": {"name": "Microsoft.NETCore.App", "version": "8.0.0"},
    "configProperties": {"System.GC.Server": false, "Existing.Key": true}
  }
}`)
	merged, err := mergeRuntimeConfig(base, map[string]interface{}{ParamGCServer: true})
	if err != nil {
		t.Fatalf("合并失败: %v", err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(merged, &doc); err != nil {
		t.Fatalf("合并结果非法 JSON: %v", err)
	}
	opts := doc["runtimeOptions"].(map[string]interface{})
	if _, ok := opts["framework"]; !ok {
		t.Fatalf("合并后 framework 必须保留: %s", merged)
	}
	props := opts["configProperties"].(map[string]interface{})
	if props["System.GC.Server"] != true {
		t.Errorf("System.GC.Server 应被覆盖为 true: %v", props)
	}
	if props["Existing.Key"] != true {
		t.Errorf("既有配置项不应丢失: %v", props)
	}
}

func TestMergeRuntimeConfig_InvalidBase(t *testing.T) {
	if _, err := mergeRuntimeConfig([]byte("{not json"), nil); err == nil {
		t.Fatalf("非法基础文件应报错")
	}
}

func TestWriteRuntimeConfig_NoopWithoutArtifact(t *testing.T) {
	dir := t.TempDir()
	target, err := writeRuntimeConfig(dir, map[string]interface{}{ParamGCServer: true})
	if err != nil {
		t.Fatalf("无产物时不应报错: %v", err)
	}
	if target != "" {
		t.Fatalf("无产物时应返回空路径，实际 %q", target)
	}
}

func TestWriteRuntimeConfig_PatchesPublishedArtifact(t *testing.T) {
	dir := t.TempDir()
	rcPath := filepath.Join(dir, "Demo.runtimeconfig.json")
	base := `{"runtimeOptions":{"tfm":"net8.0","framework":{"name":"Microsoft.NETCore.App","version":"8.0.0"}}}`
	if err := os.WriteFile(rcPath, []byte(base), 0o644); err != nil {
		t.Fatalf("准备 runtimeconfig 失败: %v", err)
	}
	target, err := writeRuntimeConfig(dir, map[string]interface{}{ParamGCServer: true, ParamGCHeapCount: 4})
	if err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if target != rcPath {
		t.Fatalf("应写入 %s，实际 %s", rcPath, target)
	}
	b, _ := os.ReadFile(rcPath)
	if !strings.Contains(string(b), `"System.GC.Server": true`) {
		t.Fatalf("未写入 System.GC.Server: %s", b)
	}
	// 幂等：再写一次内容不变（先读回本次结果作为基准）。
	first := string(b)
	if _, err := writeRuntimeConfig(dir, map[string]interface{}{ParamGCServer: true, ParamGCHeapCount: 4}); err != nil {
		t.Fatalf("二次写入失败: %v", err)
	}
	b2, _ := os.ReadFile(rcPath)
	if string(b2) != first {
		t.Fatalf("幂等性被破坏：\n第一次 %s\n第二次 %s", first, b2)
	}
}

func TestPublishArgs(t *testing.T) {
	cfg := map[string]interface{}{
		ParamConfiguration:          "Debug",
		ParamPublishReadyToRun:      true,
		ParamInvariantGlobalization: true,
		ParamRuntimeIdentifier:      "linux-x64",
		ParamSelfContained:          true,
		ParamTieredCompilation:      false,
	}
	args := publishArgs("Demo.csproj", "/tmp/out", cfg)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"publish Demo.csproj", "--nologo", "-o /tmp/out", "-c Debug",
		"-r linux-x64", "--self-contained true",
		"-p:PublishReadyToRun=true", "-p:InvariantGlobalization=true",
		"-p:TieredCompilation=false",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("publish 参数缺少 %q: %v", want, args)
		}
	}
	// 默认应为 Release，且不包含可选开关。
	def := strings.Join(publishArgs("Demo.csproj", "/tmp/out", nil), " ")
	if !strings.Contains(def, "-c Release") {
		t.Errorf("默认配置应为 Release: %s", def)
	}
	for _, unexpected := range []string{"--self-contained", "PublishReadyToRun", "InvariantGlobalization"} {
		if strings.Contains(def, unexpected) {
			t.Errorf("默认参数不应包含 %q: %s", unexpected, def)
		}
	}
}

func TestValidateParameter_NormalizesLooseTypes(t *testing.T) {
	if err := validateParameter(ParamGCServer, "true"); err != nil {
		t.Fatalf("字符串布尔值应被接受: %v", err)
	}
	if err := validateParameter(ParamWorkers, float64(8)); err != nil {
		t.Fatalf("JSON 数值应被接受: %v", err)
	}
	if err := validateParameter("command", 123); err != nil {
		t.Fatalf("内部配置键应透传不校验: %v", err)
	}
	if got := normalizeValue(ParamWorkers, float64(8)); got != 8 {
		t.Fatalf("normalizeValue 应转 int，实际 %v (%T)", got, got)
	}
	if got := normalizeValue(ParamGCServer, "false"); got != false {
		t.Fatalf("normalizeValue 应转 bool false，实际 %v", got)
	}
}

func TestTargetFramework_Parsing(t *testing.T) {
	dir := t.TempDir()
	multi := filepath.Join(dir, "multi.csproj")
	if err := os.WriteFile(multi, []byte(`<Project><PropertyGroup><TargetFrameworks>net9.0;net8.0</TargetFrameworks></PropertyGroup></Project>`), 0o644); err != nil {
		t.Fatalf("准备 csproj 失败: %v", err)
	}
	if got := readTargetFramework(multi); got != "net9.0" {
		t.Fatalf("多目标框架应取第一个，实际 %q", got)
	}
	if got := readTargetFramework(filepath.Join(dir, "missing.csproj")); got != "" {
		t.Fatalf("缺失文件应返回空串，实际 %q", got)
	}
}

func TestLocateArtifacts(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"Demo.runtimeconfig.json": `{"runtimeOptions":{"tfm":"net8.0"}}`,
		"Demo.dll":                "fake-dll",
		"Demo":                    "fake-apphost",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatalf("准备产物失败: %v", err)
		}
	}
	dll, appHost := locateArtifacts(dir)
	if filepath.Base(dll) != "Demo.dll" {
		t.Fatalf("dll = %q, 期望 Demo.dll", dll)
	}
	if filepath.Base(appHost) != "Demo" {
		t.Fatalf("appHost = %q, 期望 Demo", appHost)
	}
	if dll, appHost := locateArtifacts(t.TempDir()); dll != "" || appHost != "" {
		t.Fatalf("空目录应无产物，实际 dll=%q appHost=%q", dll, appHost)
	}
}

func TestShellJoin_QuotesUnsafeArgs(t *testing.T) {
	got := shellJoin([]string{"dotnet", "/tmp/my app/Demo.dll", "--mode=once"})
	want := `'dotnet' '/tmp/my app/Demo.dll' '--mode=once'`
	if got != want {
		t.Fatalf("shellJoin = %q, 期望 %q", got, want)
	}
}

func TestWorkloadArgs(t *testing.T) {
	args := workloadArgs(map[string]interface{}{ParamWorkers: 4, ParamSize: 1000, ParamIterations: 3}, "bench")
	joined := strings.Join(args, " ")
	for _, want := range []string{"--mode=bench", "--workers=4", "--size=1000", "--iterations=3"} {
		if !strings.Contains(joined, want) {
			t.Errorf("工作负载参数缺少 %q: %v", want, args)
		}
	}
	// 未配置时只传 mode。
	if got := workloadArgs(nil, "once"); len(got) != 1 || got[0] != "--mode=once" {
		t.Fatalf("未配置时只应传 mode，实际 %v", got)
	}
}

func TestBuildTimeoutSeconds(t *testing.T) {
	// 未配置 → 1800s（dotnet restore 很慢）
	if got := buildTimeoutSeconds(nil); got != 1800 {
		t.Fatalf("默认构建超时应为 1800s，实际 %d", got)
	}
	// 显式配置优先
	ctx := newCtxWithBuildTimeout(2400)
	if got := buildTimeoutSeconds(ctx); got != 2400 {
		t.Fatalf("应使用用户配置 2400s，实际 %d", got)
	}
}

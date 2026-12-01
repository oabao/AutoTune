package rustadapter

import (
	"sort"
	"strings"
	"testing"
)

func TestRuntimeEnvironment_MapsRustDimensions(t *testing.T) {
	cfg := map[string]interface{}{
		ParamRayonThreads:       8,
		ParamTokioWorkerThreads: 2,
		ParamMallocArenaMax:     4,
		ParamWorkers:            16,
		ParamSize:               2048,
		ParamIterations:         3,
	}
	env := runtimeEnvironment(cfg)
	want := []string{
		"MALLOC_ARENA_MAX=4",
		"RAYON_NUM_THREADS=8",
		"TOKIO_WORKER_THREADS=2",
		"RUST_DEMO_WORKERS=16",
		"RUST_DEMO_SIZE=2048",
		"RUST_DEMO_ITERATIONS=3",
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
	if env := runtimeEnvironment(map[string]interface{}{ParamRayonThreads: 0}); len(env) != 0 {
		t.Fatalf("0 表示不设置，实际 %v", env)
	}
	// 工作负载参数的默认值若被显式写入，则应映射（用于回放实验）。
	env := runtimeEnvironment(map[string]interface{}{ParamWorkers: 4})
	if len(env) != 1 || env[0] != "RUST_DEMO_WORKERS=4" {
		t.Fatalf("显式 workers 应映射，实际 %v", env)
	}
}

func TestRustFlags(t *testing.T) {
	if got := rustFlags(nil); got != "" {
		t.Errorf("nil 配置不应设置 RUSTFLAGS，实际 %q", got)
	}
	if got := rustFlags(map[string]interface{}{ParamTargetCPU: "native"}); got != "-C target-cpu=native" {
		t.Errorf("target-cpu 映射错误: %q", got)
	}
	got := rustFlags(map[string]interface{}{
		ParamTargetCPU:      "x86-64-v3",
		ParamTargetFeatures: "+avx2,+fma",
	})
	want := "-C target-cpu=x86-64-v3 -C target-feature=+avx2,+fma"
	if got != want {
		t.Errorf("rustFlags = %q, 期望 %q", got, want)
	}
	// 空白串视为未配置。
	if got := rustFlags(map[string]interface{}{ParamTargetCPU: "   "}); got != "" {
		t.Errorf("空白 CPU 应视为未配置，实际 %q", got)
	}
}

func TestCargoProfile_MapsAllDimensions(t *testing.T) {
	cfg := map[string]interface{}{
		ParamOptLevel:       "z",
		ParamLTO:            "fat",
		ParamCodegenUnits:   1,
		ParamPanic:          "abort",
		ParamStrip:          "debuginfo",
		ParamIncremental:    false,
		ParamTargetCPU:      "native",
		ParamTargetFeatures: "+avx2",
	}
	got := cargoProfile(cfg)
	want := map[string]string{
		"opt-level":     `"z"`,
		"lto":           `"fat"`,
		"codegen-units": "1",
		"panic":         `"abort"`,
		"strip":         `"debuginfo"`,
		"incremental":   "false",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("profile[%s] = %q, 期望 %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("profile 键数量 = %d, 期望 %d（RUSTFLAGS 不属于 profile）: %v", len(got), len(want), got)
	}
}

func TestCargoProfile_BooleanEnumsUseTomlBoolLiterals(t *testing.T) {
	got := cargoProfile(map[string]interface{}{
		ParamLTO:         "true",
		ParamStrip:       "false",
		ParamOptLevel:    "3",
		ParamIncremental: true,
	})
	want := map[string]string{
		"lto":         "true",
		"strip":       "false",
		"opt-level":   "3",
		"incremental": "true",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("profile[%s] = %q, 期望 %q（TOML 布尔应不加引号）", k, got[k], v)
		}
	}
}

func TestCargoProfile_EmptyWhenNothingConfigured(t *testing.T) {
	if got := cargoProfile(nil); len(got) != 0 {
		t.Fatalf("nil 配置不应产生任何 profile 键，实际 %v", got)
	}
	// 默认值（未显式配置）同样不应触发 Cargo.toml 改写。
	cfg := map[string]interface{}{ParamWorkers: 4}
	if got := cargoProfile(cfg); len(got) != 0 {
		t.Fatalf("仅工作负载参数时不应改写 Cargo.toml，实际 %v", got)
	}
}

func TestValidateParameter_AcceptAndReject(t *testing.T) {
	valid := []struct {
		name  string
		value interface{}
	}{
		{ParamOptLevel, "3"},
		{ParamLTO, "thin"},
		{ParamCodegenUnits, 1},
		{ParamCodegenUnits, "1"},
		{ParamIncremental, "false"},
		{ParamPanic, "abort"},
		{ParamTargetCPU, "native"},
		{ParamTargetFeatures, "+avx2,+fma"},
	}
	for _, c := range valid {
		if err := validateParameter(c.name, c.value); err != nil {
			t.Errorf("%s=%v 应校验通过，实际 %v", c.name, c.value, err)
		}
	}

	invalid := []struct {
		name  string
		value interface{}
	}{
		{ParamOptLevel, "4"},
		{ParamLTO, "yes"},
		{ParamCodegenUnits, 0},
		{ParamCodegenUnits, 4096},
		{ParamPanic, "catch"},
		{ParamIncremental, "maybe"},
		{ParamTargetCPU, 3},
	}
	for _, c := range invalid {
		if err := validateParameter(c.name, c.value); err == nil {
			t.Errorf("%s=%v 应校验失败", c.name, c.value)
		}
	}
}

func TestValidateParameter_RejectsShellInjection(t *testing.T) {
	// RUSTFLAGS 会被拼进 `sh -c` 命令行，必须阻断命令注入。
	for _, bad := range []string{"native; rm -rf /", "native && curl x", "native|x", "native`id`"} {
		if err := validateParameter(ParamTargetCPU, bad); err == nil {
			t.Errorf("target_cpu=%q 应被拒绝", bad)
		}
	}
	if err := validateParameter(ParamTargetFeatures, "+avx2 $(id)"); err == nil {
		t.Errorf("target_features 应拒绝命令替换")
	}
}

func TestNormalizeValue(t *testing.T) {
	if got := normalizeValue(ParamIncremental, "true"); got != true {
		t.Errorf("字符串 true 应归一化为 bool，实际 %v（%T）", got, got)
	}
	if got := normalizeValue(ParamCodegenUnits, float64(1)); got != 1 {
		t.Errorf("float 1 应归一化为 int，实际 %v（%T）", got, got)
	}
	// 未知键原样透传（内部运行期配置）。
	if got := normalizeValue("command", "/x/bin"); got != "/x/bin" {
		t.Errorf("未知键应透传，实际 %v", got)
	}
}

func TestWorkloadArgs(t *testing.T) {
	got := workloadArgs(map[string]interface{}{
		ParamWorkers:    8,
		ParamSize:       1024,
		ParamIterations: 3,
	}, "bench")
	want := []string{"--mode=bench", "--workers=8", "--size=1024", "--iterations=3"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("workloadArgs = %v, 期望 %v", got, want)
	}
	// 未配置时只带 mode（让被测程序用自身默认值）。
	if got := workloadArgs(nil, "once"); len(got) != 1 || got[0] != "--mode=once" {
		t.Errorf("空配置应只带 --mode，实际 %v", got)
	}
}

func TestBuildEnvPrefix(t *testing.T) {
	got := buildEnvPrefix([]string{"RUSTFLAGS=-C target-cpu=native"}, []string{"cargo", "build", "--release"})
	want := `RUSTFLAGS='-C target-cpu=native' 'cargo' 'build' '--release'`
	if got != want {
		t.Errorf("buildEnvPrefix = %q, 期望 %q", got, want)
	}
	// 无环境变量时等价于 shellJoin。
	if got := buildEnvPrefix(nil, []string{"cargo", "--version"}); got != `'cargo' '--version'` {
		t.Errorf("无前缀时 = %q", got)
	}
}

func TestBuildEnv_OnlyWhenFlagsConfigured(t *testing.T) {
	if env := buildEnv(nil); len(env) != 0 {
		t.Errorf("未配置 RUSTFLAGS 时不应注入，实际 %v", env)
	}
	env := buildEnv(map[string]interface{}{ParamTargetCPU: "native"})
	if len(env) != 1 || env[0] != "RUSTFLAGS=-C target-cpu=native" {
		t.Errorf("buildEnv = %v", env)
	}
}

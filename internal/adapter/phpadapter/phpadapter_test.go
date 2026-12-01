package phpadapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// ---- 测试助手 ----

// requirePHP 在没有 PHP 运行时的环境跳过「需要真实执行」的集成测试。
func requirePHP(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath(phpBin()); err != nil {
		t.Skip("未安装 PHP，跳过 PHP 运行类测试")
	}
	if out, err := exec.Command(phpBin(), "--version").CombinedOutput(); err != nil || string(out) == "" {
		t.Skip("PHP 不可用，跳过 PHP 运行类测试")
	}
}

// newTempProject 在临时目录构造一个最小 PHP 工程并返回目录。
func newTempProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("创建目录失败: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("写入文件 %s 失败: %v", name, err)
		}
	}
	return dir
}

// iniMap 把 ini 覆盖项列表压成 map，便于断言「键名 → 取值」。
func iniMap(ctx *adapter.Context) map[string]string {
	out := map[string]string{}
	for _, e := range iniSettingsOf(ctx) {
		out[e.Key] = e.Value
	}
	return out
}

// iniKeys 返回 ini 覆盖项的键顺序（用于断言确定性）。
func iniKeys(ctx *adapter.Context) []string {
	entries := iniSettingsOf(ctx)
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Key)
	}
	return out
}

// phpDemoScript 是一个输出结构化 JSON 的 PHP 程序，同时向 stderr 打噪声，
// 用于验证「合并输出里仍能提取结果 JSON」的解析逻辑。
const phpDemoScript = `<?php
$size = 200000;
$rounds = 1;
foreach ($argv as $arg) {
    if (strpos($arg, '--size=') === 0) { $size = (int) substr($arg, 7); }
    if (strpos($arg, '--rounds=') === 0) { $rounds = (int) substr($arg, 9); }
}
$start = microtime(true);
$total = 0;
for ($r = 0; $r < $rounds; $r++) {
    for ($i = 0; $i < $size; $i++) { $total += $i; }
}
$elapsed = microtime(true) - $start;
fwrite(STDERR, "noise: warmup finished\n");
echo json_encode([
    'status' => 'ok',
    'throughput' => $size * $rounds / max($elapsed, 1e-9),
    'latency_ms' => $elapsed * 1000,
    'cpu_seconds' => $elapsed,
    'memory_bytes' => memory_get_peak_usage(true),
    'checksum' => 'sum-' . $total,
    'correctness' => true,
    'opcache_hit_rate' => 98.5,
]), PHP_EOL;
`

// ---- 能力声明与参数发现 ----

func TestDescribeManifest(t *testing.T) {
	m := New().Describe()
	if m == nil {
		t.Fatal("Describe 不应返回 nil")
	}
	if m.AdapterID != "php-adapter" {
		t.Errorf("AdapterID = %s，期望 php-adapter", m.AdapterID)
	}
	if m.Type != adapter.AdapterTypeLanguage {
		t.Errorf("Type = %s，期望 language", m.Type)
	}
	if m.Language != "php" {
		t.Errorf("Language = %s，期望 php", m.Language)
	}
	if m.CapabilityLevel != adapter.CapabilitySourceOptimization {
		t.Errorf("CapabilityLevel = %s，期望 L3", m.CapabilityLevel)
	}
	for _, capability := range []string{
		adapter.CapProgramDiscovery, adapter.CapParameterDiscovery, adapter.CapRuntimeTuning,
		adapter.CapProfiling, adapter.CapBenchmark, adapter.CapCorrectnessValidation,
		adapter.CapSourceAnalysis, adapter.CapSourcePatch, adapter.CapBuild, adapter.CapDependencyTuning,
	} {
		if !m.SupportsCapability(capability) {
			t.Errorf("缺少能力声明 %s", capability)
		}
	}
	if !m.SupportsLanguage("php") {
		t.Errorf("应声明支持 php 语言")
	}
	// 12 个基础接口必须全部声明（D03 §3.1）。
	for _, iface := range []string{
		"describe", "discover", "validate_environment", "inspect", "discover_parameters",
		"apply_configuration", "start", "stop", "health_check", "collect_metrics",
		"benchmark", "validate_correctness",
	} {
		if !m.SupportsInterface(iface) {
			t.Errorf("缺少接口声明 %s", iface)
		}
	}
	// Metric Schema 必须带单位（D03 §11.2）。
	for _, ms := range m.MetricSchemas {
		if ms.Unit == "" {
			t.Errorf("指标 %s 缺少单位", ms.Name)
		}
	}
	// Manifest 必须能被 Registry 接受（能力名/类型/语言均合法）。
	if err := adapter.NewRegistry().Register(New()); err != nil {
		t.Errorf("注册 php-adapter 失败: %v", err)
	}
}

func TestDiscoverParameters(t *testing.T) {
	res, err := New().DiscoverParameters(&adapter.Context{})
	if err != nil {
		t.Fatalf("DiscoverParameters 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("DiscoverParameters 状态 = %s", res.Status)
	}
	if len(res.Parameters) != len(New().Describe().ParameterSchemas) {
		t.Errorf("参数数量与 Manifest 不一致: %d vs %d", len(res.Parameters), len(New().Describe().ParameterSchemas))
	}

	byName := map[string]adapter.ParameterSchema{}
	for _, p := range res.Parameters {
		byName[p.Name] = p
	}
	// 参数维度必须覆盖：OPcache、内存、php-fpm 并发、内置服务器 worker、构建。
	expectScope := map[string]string{
		paramOpcacheEnable:              "runtime",
		paramOpcacheEnableCLI:           "runtime",
		paramOpcacheMemoryConsumption:   "runtime",
		paramOpcacheMaxAcceleratedFiles: "runtime",
		paramOpcacheValidateTimestamps:  "runtime",
		paramOpcacheRevalidateFreq:      "runtime",
		paramOpcacheJIT:                 "runtime",
		paramOpcacheJITBufferSizeMB:     "runtime",
		paramMemoryLimitMB:              "runtime",
		paramMaxExecutionTime:           "runtime",
		paramRealpathCacheSizeKB:        "runtime",
		paramRealpathCacheTTL:           "runtime",
		paramPM:                         "runtime",
		paramPMMaxChildren:              "runtime",
		paramCLIServerWorkers:           "env",
		paramServeMode:                  "runtime",
		paramInstallDependencies:        "build",
		paramOptimizeAutoloader:         "build",
	}
	for name, scope := range expectScope {
		p, ok := byName[name]
		if !ok {
			t.Errorf("缺少参数 %s", name)
			continue
		}
		if p.Scope != scope {
			t.Errorf("参数 %s scope = %s，期望 %s", name, p.Scope, scope)
		}
	}
	// 关键旋钮必须带上下界与语义标记。
	maxChildren := byName[paramPMMaxChildren]
	if maxChildren.Type != "integer" || maxChildren.Minimum == nil || maxChildren.Maximum == nil {
		t.Errorf("pm_max_children 必须声明 integer 与上下界，实际 %+v", maxChildren)
	}
	if maxChildren.Risk != "high" {
		t.Errorf("pm.max_children 是并发上限，风险等级应为 high，实际 %s", maxChildren.Risk)
	}
	if !maxChildren.RestartRequired {
		t.Errorf("php-fpm 参数修改后必须重启进程")
	}
	jit := byName[paramOpcacheJIT]
	if len(jit.Enum) != 3 {
		t.Errorf("opcache_jit 应声明 off/tracing/function 三个候选值，实际 %v", jit.Enum)
	}
	// memory_limit 允许 -1（不限制），下界必须是 -1 而不是 0。
	if ml := byName[paramMemoryLimitMB]; ml.Minimum != -1 {
		t.Errorf("memory_limit 下界应为 -1（表示不限制），实际 %v", ml.Minimum)
	}
}

// ---- 参数 → ini 覆盖项（-d key=value）----

func TestINIEntriesOpcacheAndMemory(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		paramOpcacheEnable:              true,
		paramOpcacheMemoryConsumption:   512,
		paramOpcacheMaxAcceleratedFiles: float64(20000),
		paramOpcacheValidateTimestamps:  false,
		paramOpcacheRevalidateFreq:      0,
		paramOpcacheJIT:                 "tracing",
		paramOpcacheJITBufferSizeMB:     128,
		paramMemoryLimitMB:              1024,
		paramMaxExecutionTime:           0,
		paramRealpathCacheSizeKB:        8192,
		paramRealpathCacheTTL:           300,
	}}
	got := iniMap(ctx)
	want := map[string]string{
		"opcache.enable":                "1",
		"opcache.enable_cli":            "1", // 自动补齐：CLI SAPI 默认关闭 OPcache
		"opcache.memory_consumption":    "512",
		"opcache.max_accelerated_files": "20000",
		"opcache.validate_timestamps":   "0",
		"opcache.revalidate_freq":       "0",
		"opcache.jit":                   "tracing",
		"opcache.jit_buffer_size":       "128M",
		"memory_limit":                  "1024M",
		"max_execution_time":            "0",
		"realpath_cache_size":           "8192k",
		"realpath_cache_ttl":            "300",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q，期望 %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("覆盖项数量 = %d，期望 %d（实际 %v）", len(got), len(want), iniKeys(ctx))
	}
	// 顺序必须确定：OPcache 在前、内存与路径缓存在后，保证命令可复现。
	keys := iniKeys(ctx)
	if keys[0] != "opcache.enable" || keys[1] != "opcache.enable_cli" {
		t.Errorf("OPcache 覆盖项应位于最前，实际 %v", keys)
	}
	if keys[len(keys)-1] != "realpath_cache_ttl" {
		t.Errorf("路径缓存覆盖项应位于最后，实际 %v", keys)
	}
	// 同 key 不允许重复注入（重复会让命令行难以审计）。
	seen := map[string]int{}
	for _, k := range keys {
		seen[k]++
		if seen[k] > 1 {
			t.Errorf("覆盖项 %s 被重复注入: %v", k, keys)
		}
	}
}

func TestINIEntriesMemoryLimitUnlimited(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{paramMemoryLimitMB: -1}}
	if got := iniMap(ctx)["memory_limit"]; got != "-1" {
		t.Errorf("memory_limit = %q，期望 -1（不限制）", got)
	}
}

func TestINIEntriesJITBufferAutoDefault(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{paramOpcacheJIT: "tracing"}}
	got := iniMap(ctx)
	if got["opcache.jit"] != "tracing" {
		t.Errorf("opcache.jit = %q", got["opcache.jit"])
	}
	// JIT 打开但未给缓冲区时必须补默认值，否则 JIT 实际不生效。
	if got["opcache.jit_buffer_size"] != "64M" {
		t.Errorf("opcache.jit_buffer_size = %q，期望 64M", got["opcache.jit_buffer_size"])
	}
	// jit=off 不需要缓冲区。
	off := &adapter.Context{Configuration: map[string]interface{}{paramOpcacheJIT: "off"}}
	if _, ok := iniMap(off)["opcache.jit_buffer_size"]; ok {
		t.Errorf("jit=off 时不应注入 jit_buffer_size")
	}
}

func TestINIEntriesJITNormalization(t *testing.T) {
	cases := []struct {
		in   interface{}
		want string
	}{
		{"tracing", "tracing"},
		{"TRACING", "tracing"},
		{1, "tracing"},
		{"function", "function"},
		{2, "function"},
		{"off", "off"},
		{"disable", "off"},
	}
	for _, c := range cases {
		ctx := &adapter.Context{Configuration: map[string]interface{}{paramOpcacheJIT: c.in}}
		if got := iniMap(ctx)["opcache.jit"]; got != c.want {
			t.Errorf("opcache_jit=%v → %q，期望 %q", c.in, got, c.want)
		}
	}
	// 非法取值不注入（宁可不设，也不要用非法值让 PHP 启动失败）。
	bad := &adapter.Context{Configuration: map[string]interface{}{paramOpcacheJIT: "turbo"}}
	if _, ok := iniMap(bad)["opcache.jit"]; ok {
		t.Errorf("非法 opcache_jit 不应被注入")
	}
}

func TestINIEntriesExplicitCLIOverride(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		paramOpcacheEnable:    true,
		paramOpcacheEnableCLI: false,
	}}
	got := iniMap(ctx)
	if got["opcache.enable"] != "1" || got["opcache.enable_cli"] != "0" {
		t.Errorf("显式 enable_cli=false 应覆盖自动跟随，实际 %v", got)
	}
	if n := len(iniSettingsOf(ctx)); n != 2 {
		t.Errorf("覆盖项数量 = %d，期望 2（enable 与 enable_cli 各一次）", n)
	}
}

func TestINIEntriesJITImpliesOpcacheOn(t *testing.T) {
	// 只配 JIT 而不配 opcache_enable：JIT 依赖 OPcache 字节码，
	// 必须自动打开 opcache.enable 与 opcache.enable_cli，否则 JIT 完全不生效。
	ctx := &adapter.Context{Configuration: map[string]interface{}{paramOpcacheJIT: "tracing"}}
	got := iniMap(ctx)
	if got["opcache.enable"] != "1" {
		t.Errorf("opcache.enable = %q，期望 1（JIT 隐含开启 OPcache）", got["opcache.enable"])
	}
	if got["opcache.enable_cli"] != "1" {
		t.Errorf("opcache.enable_cli = %q，期望 1（CLI 下 JIT 需要 enable_cli）", got["opcache.enable_cli"])
	}
	// 显式关闭 OPcache 时不被 JIT 逻辑覆盖（用户显式配置优先级最高）。
	explicit := &adapter.Context{Configuration: map[string]interface{}{
		paramOpcacheEnable:    false,
		paramOpcacheEnableCLI: false,
		paramOpcacheJIT:       "tracing",
	}}
	explicitMap := iniMap(explicit)
	if explicitMap["opcache.enable"] != "0" || explicitMap["opcache.enable_cli"] != "0" {
		t.Errorf("显式关闭 OPcache 不应被 JIT 逻辑覆盖，实际 %v", explicitMap)
	}
}

func TestINIEntriesEmptyWhenUnset(t *testing.T) {
	if entries := iniSettingsOf(&adapter.Context{}); len(entries) != 0 {
		t.Errorf("未配置任何参数时不应注入覆盖项，实际 %v", entries)
	}
	if entries := iniSettingsOf(nil); len(entries) != 0 {
		t.Errorf("ctx 为 nil 时不应注入覆盖项，实际 %v", entries)
	}
	if overrides := iniOverrides(nil); len(overrides) != 0 {
		t.Errorf("iniOverrides(nil) 应为空，实际 %v", overrides)
	}
}

func TestPhpOptionArgs(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		paramPHPIni:        "/etc/php/custom.ini",
		paramOpcacheEnable: true,
	}}
	args := phpOptionArgs(ctx)
	want := []string{"-c", "/etc/php/custom.ini", "-d", "opcache.enable=1", "-d", "opcache.enable_cli=1"}
	if len(args) != len(want) {
		t.Fatalf("phpOptionArgs = %v，期望 %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Errorf("args[%d] = %q，期望 %q", i, args[i], want[i])
		}
	}
	// 未配置 php_ini 时不应出现 -c（避免误指向不存在的文件）。
	if bare := phpOptionArgs(&adapter.Context{}); len(bare) != 0 {
		t.Errorf("未配置时不应有 SAPI 选项，实际 %v", bare)
	}
}

// ---- php-fpm pool 配置 ----

func TestFPMPoolConfig(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		paramPM:               "dynamic",
		paramPMMaxChildren:    64,
		paramPMStartServers:   8,
		paramPMMinSpareServer: 8,
		paramPMMaxSpareServer: 32,
		paramListenPort:       9100,
	}}
	text := fpmPoolConfig(ctx, listenPort(ctx))
	for _, want := range []string{
		"[www]",
		"listen = 127.0.0.1:9100",
		"pm = dynamic",
		"pm.max_children = 64",
		"pm.start_servers = 8",
		"pm.min_spare_servers = 8",
		"pm.max_spare_servers = 32",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("pool 配置缺少 %q:\n%s", want, text)
		}
	}
	if err := validateFPMSettings(ctx); err != nil {
		t.Errorf("合法 fpm 配置不应报错: %v", err)
	}

	// 未配置 pm 时仍应给出可用的最小 pool 配置（只有 listen）。
	minimal := fpmPoolConfig(&adapter.Context{}, 8080)
	if !strings.Contains(minimal, "listen = 127.0.0.1:8080") || strings.Contains(minimal, "pm =") {
		t.Errorf("最小 pool 配置应只含 listen:\n%s", minimal)
	}
}

func TestValidateFPMSettingsRejectsInconsistent(t *testing.T) {
	cases := []struct {
		name string
		cfg  map[string]interface{}
		want string
	}{
		{
			name: "max_spare 超过 max_children",
			cfg:  map[string]interface{}{paramPMMaxChildren: 10, paramPMMaxSpareServer: 20},
			want: "pm_max_spare_servers",
		},
		{
			name: "min_spare 超过 max_spare",
			cfg:  map[string]interface{}{paramPMMinSpareServer: 30, paramPMMaxSpareServer: 20},
			want: "pm_min_spare_servers",
		},
		{
			name: "start_servers 小于 min_spare",
			cfg:  map[string]interface{}{paramPMStartServers: 2, paramPMMinSpareServer: 5, paramPMMaxSpareServer: 20},
			want: "pm_start_servers",
		},
	}
	for _, c := range cases {
		err := validateFPMSettings(&adapter.Context{Configuration: c.cfg})
		if err == nil {
			t.Errorf("%s: 应返回错误", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: 错误信息应包含 %s，实际 %v", c.name, c.want, err)
		}
	}
	// static 模式不关心 spare/start 关系。
	static := &adapter.Context{Configuration: map[string]interface{}{
		paramPM:               "static",
		paramPMStartServers:   1,
		paramPMMinSpareServer: 5,
	}}
	if err := validateFPMSettings(static); err != nil {
		t.Errorf("static 模式不应校验 spare 关系: %v", err)
	}
}

// ---- 配置应用与回滚 ----

func TestApplyConfigurationIdempotent(t *testing.T) {
	ctx := &adapter.Context{}
	a := New()
	for i := 0; i < 3; i++ {
		res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
			paramOpcacheEnable:            true,
			paramOpcacheMemoryConsumption: 256,
		})
		if err != nil || res.Status != adapter.StatusSuccess {
			t.Fatalf("ApplyConfiguration 失败: %v %v", res, err)
		}
	}
	if len(ctx.Configuration) != 2 {
		t.Fatalf("重复应用配置应幂等，实际键数 %d", len(ctx.Configuration))
	}
	if v, _ := configInt(ctx, paramOpcacheMemoryConsumption); v != 256 {
		t.Errorf("opcache_memory_consumption = %d，期望 256", v)
	}
	// 返回的 ini 覆盖项便于前端/日志审计。
	if got := iniOverrides(ctx); len(got) == 0 {
		t.Errorf("ApplyConfiguration 应返回 ini_overrides")
	}
	if res, _ := a.ApplyConfiguration(nil, map[string]interface{}{}); res.Status != adapter.StatusFailed {
		t.Errorf("ctx 为 nil 时应返回 FAILED，实际 %s", res.Status)
	}
}

func TestRollbackConfigRestoresSnapshot(t *testing.T) {
	a := New()
	ctx := &adapter.Context{Configuration: map[string]interface{}{paramMemoryLimitMB: 256}}
	if _, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		paramMemoryLimitMB: 2048,
		paramOpcacheJIT:    "tracing",
	}); err != nil {
		t.Fatalf("ApplyConfiguration 失败: %v", err)
	}
	if len(ctx.Configuration) != 2 {
		t.Fatalf("应用后应有 2 个键，实际 %v", ctx.Configuration)
	}

	res, err := a.RollbackConfig(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("RollbackConfig 失败: %v %v", res, err)
	}
	if rolled, _ := res.Data["rolled_back"].(bool); !rolled {
		t.Errorf("应报告已回滚，实际 %v", res.Data)
	}
	if len(ctx.Configuration) != 1 {
		t.Fatalf("回滚后应恢复为 1 个键，实际 %v", ctx.Configuration)
	}
	if v, _ := configInt(ctx, paramMemoryLimitMB); v != 256 {
		t.Errorf("回滚后 memory_limit = %d，期望 256", v)
	}
	if _, ok := ctx.Configuration[paramOpcacheJIT]; ok {
		t.Errorf("回滚后不应保留新增参数")
	}

	// 第二次回滚是幂等的空操作。
	again, _ := a.RollbackConfig(ctx)
	if rolled, _ := again.Data["rolled_back"].(bool); rolled {
		t.Errorf("无快照时不应报告回滚成功")
	}
	if res, _ := a.RollbackConfig(nil); res.Status != adapter.StatusFailed {
		t.Errorf("ctx 为 nil 时应返回 FAILED")
	}
}

// ---- 参数 → 命令行 ----

func TestNewRunSpecCLICommandLine(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"composer.json": `{"name":"demo/app","require":{"php":">=8.1"}}`,
		"index.php":     "<?php echo 'hi';",
	})
	ctx := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			paramOpcacheEnable:            true,
			paramOpcacheMemoryConsumption: 256,
			paramMemoryLimitMB:            512,
			paramModeFlag:                 "--mode",
			paramSize:                     float64(2000000),
			paramRounds:                   10,
		},
	}
	spec, err := New().newRunSpec(ctx, runModeBench)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	if filepath.Base(spec.Entry) != "index.php" {
		t.Errorf("入口解析错误: %s", spec.Entry)
	}
	if filepath.Base(spec.Bin) != "php" && !strings.HasSuffix(spec.Bin, "php") {
		t.Errorf("Bin = %s，期望 php 可执行文件", spec.Bin)
	}
	cmd := spec.command()
	for _, want := range []string{
		"-d opcache.enable=1",
		"-d opcache.memory_consumption=256",
		"-d memory_limit=512M",
		"--mode=bench",
		"--size=2000000",
		"--rounds=10",
		"index.php",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("命令行缺少 %q: %s", want, cmd)
		}
	}
	// -d 必须位于入口脚本之前（php 只解析脚本前的选项）。
	if strings.Index(cmd, "-d opcache.enable=1") > strings.Index(cmd, "index.php") {
		t.Errorf("php.ini 覆盖项必须位于入口脚本之前: %s", cmd)
	}
	if len(spec.IniOverrides) == 0 {
		t.Errorf("runSpec 应携带 ini 覆盖项清单")
	}
}

func TestNewRunSpecBuiltinServer(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"composer.json":    `{"name":"demo/app"}`,
		"public/index.php": "<?php echo 1;",
	})
	ctx := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			paramServeMode:        serveModeBuiltin,
			paramListenPort:       8099,
			paramCLIServerWorkers: 8,
		},
	}
	spec, err := New().newRunSpec(ctx, runModeServe)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	cmd := spec.command()
	for _, want := range []string{"-S 127.0.0.1:8099", "-t", "public", "public/index.php"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("内置服务器命令缺少 %q: %s", want, cmd)
		}
	}
	// PHP_CLI_SERVER_WORKERS 只在内置服务器模式注入（唯一的多进程内置服务器开关）。
	got := map[string]string{}
	for _, kv := range spec.Env {
		got[kv[0]] = kv[1]
	}
	if got["PHP_CLI_SERVER_WORKERS"] != "8" {
		t.Errorf("PHP_CLI_SERVER_WORKERS = %q，期望 8", got["PHP_CLI_SERVER_WORKERS"])
	}
	// CLI 一次性执行时不应注入该变量。
	onceSpec, err := New().newRunSpec(ctx, runModeOnce)
	if err != nil {
		t.Fatalf("newRunSpec(once) 失败: %v", err)
	}
	for _, kv := range onceSpec.Env {
		if kv[0] == "PHP_CLI_SERVER_WORKERS" {
			t.Errorf("一次性 CLI 执行不应注入 PHP_CLI_SERVER_WORKERS")
		}
	}
}

func TestNewRunSpecEntryOverrideAndErrors(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"composer.json":  `{"name":"demo/app"}`,
		"bin/worker.php": "<?php echo 1;",
	})
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{paramEntry: "bin/worker.php"}}
	spec, err := New().newRunSpec(ctx, runModeOnce)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(spec.Entry), "bin/worker.php") {
		t.Errorf("entry 参数未被采用: %s", spec.Entry)
	}

	// 不存在的入口必须报错，而不是静默执行空命令。
	bad := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{paramEntry: "nope.php"}}
	if _, err := New().newRunSpec(bad, runModeOnce); err == nil {
		t.Errorf("不存在的 entry 应返回错误")
	}
	// 完全没有入口的工程也要报错。
	empty := newTempProject(t, map[string]string{"composer.json": `{"name":"x/y"}`})
	if _, err := New().newRunSpec(&adapter.Context{WorkDir: empty}, runModeOnce); err == nil {
		t.Errorf("无入口脚本时应返回错误")
	}
}

func TestRuntimeEnvPassthrough(t *testing.T) {
	ctx := &adapter.Context{
		Configuration: map[string]interface{}{paramServeMode: serveModeBuiltin, paramCLIServerWorkers: 4},
		Environment:   map[string]string{"APP_ENV": "prod", "bad key": "x", "PHP_MEMORY_LIMIT": "512M"},
	}
	got := map[string]string{}
	for _, kv := range runtimeEnv(ctx, runModeServe) {
		got[kv[0]] = kv[1]
	}
	if got["APP_ENV"] != "prod" || got["PHP_MEMORY_LIMIT"] != "512M" {
		t.Errorf("ctx.Environment 应透传，实际 %v", got)
	}
	if _, ok := got["bad key"]; ok {
		t.Errorf("非法环境变量名应被过滤")
	}
	// workers=1 时不注入（单进程是内置服务器默认，无需额外声明）。
	single := &adapter.Context{Configuration: map[string]interface{}{
		paramServeMode: serveModeBuiltin, paramCLIServerWorkers: 1,
	}}
	for _, kv := range runtimeEnv(single, runModeServe) {
		if kv[0] == "PHP_CLI_SERVER_WORKERS" {
			t.Errorf("workers=1 时不应注入 PHP_CLI_SERVER_WORKERS")
		}
	}
}

func TestFormatNumberAvoidsScientificNotation(t *testing.T) {
	cases := []struct {
		in   interface{}
		want string
	}{
		{float64(1000000), "1000000"},
		{1000000, "1000000"},
		{int64(5), "5"},
		{"42", "42"},
		{float64(1.5), "1.5"},
	}
	for _, c := range cases {
		if got := formatNumber(c.in); got != c.want {
			t.Errorf("formatNumber(%v) = %s，期望 %s", c.in, got, c.want)
		}
	}
}

func TestShellQuote(t *testing.T) {
	if got := shellQuote("plain-value_1.2/3:4@5%+6=7,8"); got != "plain-value_1.2/3:4@5%+6=7,8" {
		t.Errorf("安全字符不应加引号: %s", got)
	}
	if got := shellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("单引号转义错误: %s", got)
	}
	if got := shellQuote(""); got != "''" {
		t.Errorf("空串应引用为 ''，实际 %s", got)
	}
}

// ---- 工程发现 ----

func TestDetectProjectLaravel(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"composer.json": `{"name":"acme/app","version":"2.1.0",
			"require":{"php":">=8.1","laravel/framework":"^10.0","ext-json":"*","monolog/monolog":"^3.0"},
			"require-dev":{"phpunit/phpunit":"^10.0"},
			"scripts":{"test":["phpunit"],"serve":"php artisan serve","build":"echo build"}}`,
		"composer.lock":       "{}",
		"public/index.php":    "<?php echo 1;",
		"src/Service/Foo.php": "<?php class Foo {}",
	})
	proj, err := detectProject(dir)
	if err != nil {
		t.Fatalf("detectProject 失败: %v", err)
	}
	if !proj.ComposerJSON || !proj.ComposerLock {
		t.Errorf("应识别 composer.json 与 composer.lock: %+v", proj)
	}
	if proj.Name != "acme/app" || proj.Version != "2.1.0" {
		t.Errorf("包名/版本解析错误: %s@%s", proj.Name, proj.Version)
	}
	// php 与 ext-* 是平台包，不计入依赖；laravel / monolog / phpunit 计入。
	if proj.Dependencies != 3 {
		t.Errorf("依赖数量 = %d，期望 3（%v）", proj.Dependencies, proj.DependencyNames)
	}
	if proj.PHPRequirement != ">=8.1" {
		t.Errorf("php 版本约束解析错误: %q", proj.PHPRequirement)
	}
	fw := strings.Join(proj.Frameworks, ",")
	if !strings.Contains(fw, "laravel") || !strings.Contains(fw, "phpunit") {
		t.Errorf("框架识别错误: %v", proj.Frameworks)
	}
	if filepath.ToSlash(proj.Entry) != filepath.ToSlash(filepath.Join(dir, "public/index.php")) {
		t.Errorf("入口应为 public/index.php，实际 %s", proj.Entry)
	}
	if filepath.Base(proj.Docroot) != "public" {
		t.Errorf("文档根应为 public 目录，实际 %s", proj.Docroot)
	}
	if proj.PHPFiles != 2 {
		t.Errorf("PHP 文件数 = %d，期望 2", proj.PHPFiles)
	}
	// scripts 中的字符串命令应被解析（数组型命令被忽略，避免类型不匹配导致解析失败）。
	if proj.Scripts["serve"] != "php artisan serve" {
		t.Errorf("scripts.serve 解析错误: %q", proj.Scripts["serve"])
	}
	if proj.VendorReady {
		t.Errorf("无 vendor/ 时 VendorReady 应为 false")
	}
}

func TestDetectProjectVendorReadyAndRootEntry(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"index.php":           "<?php echo 1;",
		"vendor/autoload.php": "<?php",
	})
	proj, err := detectProject(dir)
	if err != nil {
		t.Fatalf("detectProject 失败: %v", err)
	}
	if !proj.VendorReady {
		t.Errorf("vendor/ 存在时应标记 VendorReady")
	}
	if filepath.ToSlash(proj.Entry) != filepath.ToSlash(filepath.Join(dir, "index.php")) {
		t.Errorf("入口应为根 index.php，实际 %s", proj.Entry)
	}
	if proj.Docroot != filepath.ToSlash(dir) && filepath.Clean(proj.Docroot) != filepath.Clean(dir) {
		t.Errorf("根入口的文档根应为工程根，实际 %s", proj.Docroot)
	}
	if proj.ComposerJSON {
		t.Errorf("无 composer.json 时不应标记 ComposerJSON")
	}
}

func TestDetectProjectRejectsNonPHPDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := detectProject(dir); err == nil {
		t.Fatalf("非 PHP 工程应返回错误")
	}
	if _, err := detectProject(""); err == nil {
		t.Fatalf("空 work_dir 应返回错误")
	}
	if _, err := detectProject(filepath.Join(dir, "not-exist")); err == nil {
		t.Fatalf("不存在的工作目录应返回错误")
	}
}

// ---- 输出解析与指标 ----

func TestExtractJSONObject(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"纯 JSON", `{"throughput":100}`, true},
		{"PHP 警告前缀", "PHP Warning: something\n{\"throughput\":100}\n", true},
		{"多行 JSON", "notice\n{\n  \"a\": 1,\n  \"b\": 2\n}\n", true},
		{"多个对象取最后一个", `{"phase":"warmup"} done {"phase":"result","v":2}`, true},
		{"无 JSON", "Fatal error: boom", false},
		{"空输出", "", false},
	}
	for _, c := range cases {
		if _, ok := extractJSONObject([]byte(c.in)); ok != c.want {
			t.Errorf("%s: extractJSONObject ok = %v，期望 %v", c.name, ok, c.want)
		}
	}
	raw, ok := extractJSONObject([]byte(`{"phase":"warmup"} done {"phase":"result","v":2}`))
	if !ok || !strings.Contains(string(raw), `"result"`) {
		t.Errorf("应提取最后一个 JSON 对象，实际 %s", raw)
	}
}

func TestMetricsOf(t *testing.T) {
	correct := true
	outcome := &execOutcome{
		Result: &phpResult{
			Throughput:      1000,
			LatencyMs:       2.5,
			CPUSeconds:      0.75,
			PeakMemoryBytes: 1048576,
			OpcacheHitRate:  97.5,
			Correctness:     &correct,
		},
	}
	metrics := metricsOf(outcome)
	for _, name := range []string{"throughput", "latency_ms", "cpu_seconds", "memory_bytes", "wall_ms", "opcache_hit_rate"} {
		m, ok := metrics[name]
		if !ok {
			t.Errorf("缺少指标 %s", name)
			continue
		}
		if m.Unit == "" {
			t.Errorf("指标 %s 缺少单位（D03 §11.2）", name)
		}
	}
	if metrics["memory_bytes"].Value != 1048576 {
		t.Errorf("memory_bytes = %v（应优先取 peak 口径）", metrics["memory_bytes"].Value)
	}
	// 无结构化输出时至少给出 wall_ms，保证非侵入式程序也可观测。
	if _, ok := metricsOf(&execOutcome{})["wall_ms"]; !ok {
		t.Errorf("无结构化输出时应回退 wall_ms")
	}
	// memory_bytes 缺失 peak 时回退普通口径。
	fallback := metricsOf(&execOutcome{Result: &phpResult{MemoryBytes: 4096}})
	if fallback["memory_bytes"].Value != 4096 {
		t.Errorf("memory_bytes 应回退到 memory_bytes 口径，实际 %v", fallback["memory_bytes"].Value)
	}
}

func TestPHPResultPassedSemantics(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name string
		r    *phpResult
		want bool
	}{
		{"nil", nil, true},
		{"无 correctness 字段", &phpResult{Status: "ok"}, true},
		{"correctness=true", &phpResult{Correctness: &yes}, true},
		{"correctness=false", &phpResult{Correctness: &no}, false},
	}
	for _, c := range cases {
		if got := c.r.passed(); got != c.want {
			t.Errorf("%s: passed() = %v，期望 %v", c.name, got, c.want)
		}
	}
}

// ---- 源码分析 ----

const phpSampleSource = `<?php
// helper: sum of 0..n-1
function sum(int $n): int {
    $total = 0;
    for ($i = 0; $i < $n; $i++) {
        $total += $i;
    }
    return $total;
}

class Calculator
{
    public function compute(int $n): int
    {
        return sum($n) + sum($n);
    }

    private static function helper(): int
    {
        return 1;
    }

    public function __construct(private int $size = 0)
    {
    }
}

$doc = <<<EOT
function fakeInHeredoc() { return 1; }
EOT;

# function fakeInHashComment() {}

$closure = function () {
    return 2;
};
`

func TestListPHPFunctions(t *testing.T) {
	funcs := listPHPFunctions(phpSampleSource)
	got := map[string]bool{}
	for _, f := range funcs {
		got[f] = true
	}
	for _, want := range []string{"sum", "compute", "helper", "__construct"} {
		if !got[want] {
			t.Errorf("函数列表中缺少 %s（实际 %v）", want, funcs)
		}
	}
	// 注释、heredoc 中的「假函数」不能被识别。
	for _, bad := range []string{"fakeInHeredoc", "fakeInHashComment"} {
		if got[bad] {
			t.Errorf("不应把注释/heredoc 内容识别为函数: %s", bad)
		}
	}
}

func TestMaskPHPCommentsPreservesLength(t *testing.T) {
	src := "<?php\n$a = 'x//y'; // real comment\n# hash comment\n/* block\n comment */\n$h = <<<'NOW'\nbody line\nNOW;\n$b = 1;\n"
	masked := maskPHPComments(src)
	if len(masked) != len(src) {
		t.Fatalf("屏蔽后长度应保持不变: %d vs %d", len(masked), len(src))
	}
	for _, leak := range []string{"real comment", "hash comment", "body line", "x//y"} {
		if strings.Contains(masked, leak) {
			t.Errorf("注释/字符串/nowdoc 内容未被屏蔽: %q", leak)
		}
	}
	for _, keep := range []string{"$a =", "$b = 1;"} {
		if !strings.Contains(masked, keep) {
			t.Errorf("代码结构不应被破坏，缺少 %q:\n%s", keep, masked)
		}
	}
}

func TestListPHPFunctionsWithAttribute(t *testing.T) {
	// `#[Route]` 是 PHP 8 属性语法而非注释：同一行写完属性 + 方法时必须仍能识别函数。
	src := "<?php\nclass C {\n    #[Route('/x')] public function handle(): int { return 1; }\n}\n"
	funcs := listPHPFunctions(src)
	if len(funcs) != 1 || funcs[0] != "handle" {
		t.Errorf("PHP 8 属性行上的方法应被识别，实际 %v", funcs)
	}
	// 真正的 # 注释仍必须屏蔽。
	src2 := "<?php\n# function fake() {}\nfunction real() {}\n"
	got := listPHPFunctions(src2)
	if len(got) != 1 || got[0] != "real" {
		t.Errorf("# 注释内容不应被识别为函数，实际 %v", got)
	}
}

func TestReplacePHPFunctionDeclaration(t *testing.T) {
	newCode := "function sum(int $n): int {\n    return intdiv($n * ($n - 1), 2);\n}"
	out, err := replacePHPFunction(phpSampleSource, "sum", newCode)
	if err != nil {
		t.Fatalf("替换函数失败: %v", err)
	}
	if !strings.Contains(out, "intdiv($n * ($n - 1), 2)") {
		t.Errorf("新函数体未写入:\n%s", out)
	}
	if strings.Contains(out, "$total += $i;") {
		t.Errorf("旧函数体应被完全替换:\n%s", out)
	}
	// 其余函数必须原样保留。
	if !strings.Contains(out, "public function compute(int $n): int") || !strings.Contains(out, "private static function helper") {
		t.Errorf("替换不应影响其他函数:\n%s", out)
	}
	// 注释与 heredoc 不能被破坏。
	if !strings.Contains(out, "// helper: sum of 0..n-1") || !strings.Contains(out, "function fakeInHeredoc()") {
		t.Errorf("替换不应破坏注释与字符串内容:\n%s", out)
	}
}

func TestReplacePHPFunctionMethod(t *testing.T) {
	out, err := replacePHPFunction(phpSampleSource, "compute", "    public function compute(int $n): int\n    {\n        return 42;\n    }")
	if err != nil {
		t.Fatalf("替换类方法失败: %v", err)
	}
	if !strings.Contains(out, "return 42;") {
		t.Errorf("类方法未被替换:\n%s", out)
	}
	if !strings.Contains(out, "function sum(int $n): int {") {
		t.Errorf("不应影响其他函数:\n%s", out)
	}
}

func TestReplacePHPFunctionMissing(t *testing.T) {
	if _, err := replacePHPFunction(phpSampleSource, "doesNotExist", "function doesNotExist() {}"); err == nil {
		t.Fatalf("不存在的函数应返回错误")
	}
	// 抽象方法（无函数体）不能被误替换成实体方法。
	abstract := "<?php\nabstract class A {\n    abstract public function run(): int;\n}\n"
	if _, err := replacePHPFunction(abstract, "run", "public function run(): int { return 1; }"); err == nil {
		t.Errorf("无函数体的抽象方法应返回错误，而不是误替换")
	}
}

func TestParseCachegrind(t *testing.T) {
	profile := `version: 1
creator: xdebug 3.2.0 (PHP 8.2.12)
cmd: /app/index.php
part: 1
positions: line
events: Time_(10ns) Memory_(bytes)

fl=(1) php:internal
fn=(1) php::str_repeat
1 100 0

fl=(2) /app/index.php
fn=(2) sum
4 5000 400

cfn=(3) php::array_sum
calls=1 0 0
4 2000 100

fn=(4) compute
9 800 20

fn=(5) include
3 900 0
`
	hotspots := parseCachegrind([]byte(profile))
	want := []string{"sum", "compute"}
	if len(hotspots) != len(want) {
		t.Fatalf("hotspots = %v，期望 %v", hotspots, want)
	}
	for i := range want {
		if hotspots[i] != want[i] {
			t.Errorf("hotspots[%d] = %s，期望 %s", i, hotspots[i], want[i])
		}
	}
	if hotspots := parseCachegrind([]byte("garbage")); len(hotspots) != 0 {
		t.Errorf("非法 profile 应返回空，实际 %v", hotspots)
	}
}

func TestHeuristicHotspots(t *testing.T) {
	src := "<?php\nfunction alpha() {}\nfunction hotPath() {}\n$a = hotPath(); $b = hotPath(); $c = hotPath();\n"
	got := heuristicHotspots([]string{"alpha", "hotPath"}, src)
	if len(got) == 0 || got[0] != "hotPath" {
		t.Errorf("调用点最多且命中关键词的函数应排第一，实际 %v", got)
	}
	// 空函数列表返回空切片（而不是 nil 越界）。
	if out := heuristicHotspots(nil, ""); len(out) != 0 {
		t.Errorf("无函数时应返回空，实际 %v", out)
	}
	// 无源码时按关键词排序，保证 LocateHotspots 不会返回空。
	if out := heuristicHotspots([]string{"plain", "computeSum"}, ""); len(out) == 0 || out[0] != "computeSum" {
		t.Errorf("无源码时仍应按关键词排序，实际 %v", out)
	}
}

func TestParseSourceAndApplyPatch(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"composer.json": `{"name":"demo/app"}`,
		"index.php":     phpSampleSource,
	})
	ctx := &adapter.Context{WorkDir: dir}
	a := New()

	res, err := a.ParseSource(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("ParseSource 失败: %v %v", res, err)
	}
	funcs, _ := res.Data["functions"].([]string)
	if len(funcs) < 4 {
		t.Errorf("ParseSource 函数列表过少: %v", funcs)
	}
	if res.Data["language"] != "php" {
		t.Errorf("language = %v，期望 php", res.Data["language"])
	}

	if an, err := a.AnalyzeSource(ctx); err != nil || an.Status != adapter.StatusSuccess {
		t.Fatalf("AnalyzeSource 失败: %v %v", an, err)
	}

	if _, err := a.ApplyPatch(ctx, map[string]interface{}{
		"function": "sum",
		"code":     "function sum(int $n): int {\n    return 0;\n}",
	}); err != nil {
		t.Fatalf("ApplyPatch 失败: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "index.php"))
	if !strings.Contains(string(b), "function sum(int $n): int {\n    return 0;\n}") {
		t.Errorf("Patch 未写入文件:\n%s", string(b))
	}

	// 非法 patch 必须结构化失败，而不是静默写坏文件。
	if res, err := a.ApplyPatch(ctx, map[string]interface{}{"function": "sum"}); err != nil || res.Status != adapter.StatusFailed {
		t.Errorf("缺 code 的 patch 应失败: %v %v", res, err)
	}
	if res, err := a.ApplyPatch(ctx, map[string]interface{}{}); err != nil || res.Status != adapter.StatusFailed {
		t.Errorf("空 patch 应失败: %v %v", res, err)
	}
	// source 参数指向不存在的文件必须报错。
	badCtx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{paramSource: "nope.php"}}
	if res, _ := a.ParseSource(badCtx); res.Status != adapter.StatusFailed {
		t.Errorf("不存在的 source 应失败")
	}
}

// ---- 版本/扩展解析 ----

func TestPHPVersionAndSAPI(t *testing.T) {
	out := "PHP 8.2.12 (cli) (built: Oct 24 2023 15:57:41) (NTS)\nCopyright (c) The PHP Group\nZend Engine v4.2.12, Copyright (c) Zend Technologies\n    with Zend OPcache v8.2.12, Copyright (c), by Zend Technologies\n"
	if got := phpVersionOf(out); got != "8.2.12" {
		t.Errorf("phpVersionOf = %q，期望 8.2.12", got)
	}
	if got := phpSAPIOf(out); got != "cli" {
		t.Errorf("phpSAPIOf = %q，期望 cli", got)
	}
	if got := firstLine(out); !strings.HasPrefix(got, "PHP 8.2.12") {
		t.Errorf("firstLine = %q", got)
	}
	if got := phpVersionOf("no version here"); got != "" {
		t.Errorf("解析失败时应返回空串，实际 %q", got)
	}
	fpm := "PHP 8.2.12 (fpm-fcgi) (built: Oct 24 2023)"
	if got := phpSAPIOf(fpm); got != "fpm-fcgi" {
		t.Errorf("phpSAPIOf = %q，期望 fpm-fcgi", got)
	}
}

func TestParsePHPModules(t *testing.T) {
	out := `[PHP Modules]
Core
ctype
json
Zend OPcache
xdebug

[Zend Modules]
Zend OPcache
`
	mods := parsePHPModules(out)
	if !mods["Zend OPcache"] {
		t.Errorf("应识别 Zend OPcache")
	}
	if !mods["xdebug"] {
		t.Errorf("应识别 xdebug")
	}
	if mods["[PHP Modules]"] || mods["[Zend Modules]"] {
		t.Errorf("分区标题不应被当作模块")
	}
	if len(mods) != 5 {
		t.Errorf("模块数量 = %d，期望 5（%v）", len(mods), mods)
	}
}

// ---- 集成测试（需要真实 PHP 运行时）----

func TestValidateEnvironmentWithPHP(t *testing.T) {
	requirePHP(t)
	res, err := New().ValidateEnvironment(&adapter.Context{})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("ValidateEnvironment 失败: %v %v", res, err)
	}
	if _, ok := res.Data["php_path"]; !ok {
		t.Errorf("应返回 php_path")
	}
	version, _ := res.Data["php_version"].(string)
	if version == "" || !strings.Contains(version, ".") {
		t.Errorf("php_version 应形如 8.2.12，实际 %v", res.Data["php_version"])
	}
	if _, ok := res.Data["opcache_available"]; !ok {
		t.Errorf("应探测 OPcache 可用性")
	}
}

func TestDiscoverWithoutRuntimeStillWorks(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"composer.json":    `{"name":"demo/app","require":{"slim/slim":"^4.0"}}`,
		"public/index.php": "<?php echo 1;",
	})
	res, err := New().Discover(&adapter.Context{WorkDir: dir})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("Discover 失败: %v %v", res, err)
	}
	if res.Data["language"] != "php" {
		t.Errorf("language = %v", res.Data["language"])
	}
	if res.Data["entry"] != "public/index.php" {
		t.Errorf("entry = %v，期望 public/index.php", res.Data["entry"])
	}
	if res.Data["build_system"] != "composer" {
		t.Errorf("build_system = %v，期望 composer", res.Data["build_system"])
	}
	// Discover 不应因缺少 PHP 运行时失败（版本字段缺失可接受）。
	if res.Data["vendor_ready"] != false {
		t.Errorf("vendor_ready 应为 false")
	}
	insp, err := New().Inspect(&adapter.Context{WorkDir: dir})
	if err != nil || insp.Status != adapter.StatusSuccess {
		t.Fatalf("Inspect 失败: %v %v", insp, err)
	}
	if _, ok := insp.Data["entry_lines"]; !ok {
		t.Errorf("Inspect 应返回入口行数")
	}
}

func TestBuildFailsWithoutEntry(t *testing.T) {
	dir := newTempProject(t, map[string]string{"composer.json": `{"name":"x/y"}`})
	res, err := New().Build(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("Build 返回错误: %v", err)
	}
	// 无入口脚本属于真实缺陷：构建必须失败并给出清晰信息，而不是「成功但什么都没做」。
	if res.Status != adapter.StatusFailed {
		t.Fatalf("无入口脚本时构建应失败，实际 %s（%v）", res.Status, res.Data)
	}
	if res, _ := New().Build(nil); res.Status != adapter.StatusFailed {
		t.Errorf("ctx 为 nil 时构建应失败")
	}
}

func TestCollectMetricsEndToEnd(t *testing.T) {
	requirePHP(t)
	dir := newTempProject(t, map[string]string{
		"composer.json": `{"name":"demo/app","require":{"php":">=8.1"}}`,
		"index.php":     phpDemoScript,
	})
	ctx := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			paramOpcacheEnable:            true,
			paramOpcacheMemoryConsumption: 256,
			paramMemoryLimitMB:            512,
			paramSize:                     100000,
			paramRounds:                   2,
		},
	}
	res, err := New().CollectMetrics(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("CollectMetrics 失败: %v %v", res, err)
	}
	for _, name := range []string{"throughput", "latency_ms", "cpu_seconds", "memory_bytes", "wall_ms", "opcache_hit_rate"} {
		if _, ok := res.Metrics[name]; !ok {
			t.Errorf("缺少指标 %s（实际 %v）", name, res.Metrics)
		}
	}
	if res.Metrics["memory_bytes"].Value <= 0 {
		t.Errorf("memory_bytes 应大于 0")
	}
	// ini 覆盖项必须真的作用到目标进程的命令行。
	cmd, _ := res.Data["command"].(string)
	if !strings.Contains(cmd, "-d opcache.enable=1") || !strings.Contains(cmd, "-d memory_limit=512M") {
		t.Errorf("命令行未注入 ini 覆盖项: %s", cmd)
	}
	if structured, _ := res.Data["structured_output"].(bool); !structured {
		t.Errorf("应解析到结构化输出（stderr 噪声不应影响解析）")
	}
}

func TestBenchmarkAndValidateCorrectnessEndToEnd(t *testing.T) {
	requirePHP(t)
	dir := newTempProject(t, map[string]string{
		"composer.json": `{"name":"demo/app"}`,
		"index.php":     phpDemoScript,
	})
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{paramSize: 50000},
	}
	a := New()

	bench, err := a.Benchmark(ctx)
	if err != nil || bench.Status != adapter.StatusSuccess {
		t.Fatalf("Benchmark 失败: %v %v", bench, err)
	}
	if correctness, _ := bench.Data["correctness"].(bool); !correctness {
		t.Errorf("Benchmark 应报告 correctness=true，实际 %v", bench.Data["correctness"])
	}

	ok, err := a.ValidateCorrectness(ctx)
	if err != nil || ok.Status != adapter.StatusSuccess {
		t.Fatalf("ValidateCorrectness 应通过: %v %v", ok, err)
	}
	if checksum, _ := ok.Data["checksum"].(string); !strings.HasPrefix(checksum, "sum-") {
		t.Errorf("checksum = %q", checksum)
	}
}

func TestValidateCorrectnessDetectsFailure(t *testing.T) {
	requirePHP(t)
	dir := newTempProject(t, map[string]string{
		"composer.json": `{"name":"bad/app"}`,
		"index.php":     `<?php echo json_encode(['status' => 'ok', 'correctness' => false]), PHP_EOL;`,
	})
	res, err := New().ValidateCorrectness(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("ValidateCorrectness 返回错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("correctness=false 时应返回 FAILED，实际 %s", res.Status)
	}
	if !strings.Contains(res.Error, "correctness") {
		t.Errorf("错误信息应说明正确性失败，实际: %s", res.Error)
	}
}

func TestStartStopHealthCheck(t *testing.T) {
	requirePHP(t)
	dir := newTempProject(t, map[string]string{
		"composer.json":    `{"name":"svc/app"}`,
		"public/index.php": "<?php sleep(30);",
	})
	a := New()
	ctx := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			paramServeMode:  serveModeBuiltin,
			paramListenPort: 18973,
		},
	}
	start, err := a.Start(ctx)
	if err != nil || start.Status != adapter.StatusSuccess {
		t.Fatalf("Start 失败: %v %v", start, err)
	}
	if start.ProcessID == 0 {
		t.Errorf("Start 应返回进程号")
	}
	health, err := a.HealthCheck(ctx)
	if err != nil || health.Health != adapter.HealthHealthy {
		t.Fatalf("HealthCheck 应为 HEALTHY: %v %v", health, err)
	}
	if stop, err := a.Stop(ctx); err != nil || stop.Status != adapter.StatusSuccess {
		t.Fatalf("Stop 失败: %v %v", stop, err)
	}
	// Stop 之后 HealthCheck 回到 UNKNOWN（无常驻进程）。
	after, _ := a.HealthCheck(ctx)
	if after.Health != adapter.HealthUnknown {
		t.Errorf("Stop 后 HealthCheck 应为 UNKNOWN，实际 %s", after.Health)
	}
}

func TestLocateHotspotsHeuristicFallback(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"composer.json": `{"name":"hot/app"}`,
		"index.php": `<?php
function hotLoop(int $n): int {
    $total = 0;
    for ($i = 0; $i < $n; $i++) { $total += $i % 7; }
    return $total;
}
function coldPath(): int { return 1; }
echo json_encode(['status' => 'ok', 'checksum' => 'c' . (hotLoop(1000) + coldPath())]), PHP_EOL;
`,
	})
	res, err := New().LocateHotspots(&adapter.Context{WorkDir: dir})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("LocateHotspots 失败: %v %v", res, err)
	}
	hotspots, _ := res.Data["hotspots"].([]string)
	if len(hotspots) == 0 {
		t.Fatalf("热点不应为空")
	}
	source, _ := res.Data["source"].(string)
	if source == "heuristic" && hotspots[0] != "hotLoop" {
		t.Errorf("启发式应把 hotLoop 排在首位，实际 %v", hotspots)
	}
}

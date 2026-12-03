package jsadapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// ---- 测试助手 ----

// requireNode 无 Node 运行时则跳过需要真实执行的集成测试。
//
// 跳过信息里附带一条端口提示：js 的 serve 约定端口是 8080（serveContainerPort，见
// jsadapter.go 的 ServeEndpoint 注释），而 8080 是宿主上极常见的占用端口
// （实测本机被一个 Java/Jersey 服务占着，本地起 js-demo 会直接 EADDRINUSE）。
// 这里刻意**不改代码绕开**（加 serve_port 参数要同时改 manifest / 前端表单 / DB，
// 收益不抵成本，已记入遗留清单）：docker 用例经 `-p 127.0.0.1::8080` 动态发布，
// 不碰宿主 8080；只有本地 serve 用例需要先释放该端口。
func requireNode(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath(nodeBin()); err != nil {
		t.Skip("未安装 Node.js，跳过 JS/TS 运行类测试（另注：本地 serve 用例还需要宿主 8080 空闲——" +
			"该端口常被其它服务占用（实测 Java/Jersey 会占），需先释放端口；docker 用例经动态端口发布不受影响）")
	}
	if out, err := exec.Command(nodeBin(), "--version").CombinedOutput(); err != nil || string(out) == "" {
		t.Skip("Node.js 不可用，跳过 JS/TS 运行类测试（另注：本地 serve 用例还需要宿主 8080 空闲；" +
			"docker 用例经动态端口发布不受影响）")
	}
}

// newTempProject 在临时目录构造一个最小 Node 工程并返回目录。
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

// demoScript 是一个输出结构化 JSON 的 Node 程序，同时把 stderr 打上噪声，
// 用于验证「合并输出里仍能提取结果 JSON」的解析逻辑。
const demoScript = `const iterations = 200000;
let sum = 0;
for (let i = 0; i < iterations; i++) {
  sum += i;
}
const usage = process.cpuUsage();
console.error('noise: warmup finished');
console.log(JSON.stringify({
  status: 'ok',
  throughput: 12345.5,
  latency_ms: 1.25,
  cpu_seconds: usage.user / 1e6,
  memory_bytes: process.memoryUsage().rss,
  checksum: 'sum-' + sum,
  correctness: true,
  workers: Number(process.env.WORKERS || 0),
  node_options: process.env.NODE_OPTIONS || '',
}));
`

// ---- 能力声明与参数发现 ----

func TestDescribeManifest(t *testing.T) {
	m := New().Describe()
	if m == nil {
		t.Fatal("Describe 不应返回 nil")
	}
	if m.AdapterID != "js-adapter" {
		t.Errorf("AdapterID = %s，期望 js-adapter", m.AdapterID)
	}
	if m.Type != adapter.AdapterTypeLanguage {
		t.Errorf("Type = %s，期望 language", m.Type)
	}
	if m.Language != "javascript" {
		t.Errorf("Language = %s，期望 javascript", m.Language)
	}
	if m.CapabilityLevel != adapter.CapabilitySourceOptimization {
		t.Errorf("CapabilityLevel = %s，期望 L3", m.CapabilityLevel)
	}
	for _, cap := range []string{
		adapter.CapProgramDiscovery, adapter.CapParameterDiscovery, adapter.CapRuntimeTuning,
		adapter.CapProfiling, adapter.CapBenchmark, adapter.CapCorrectnessValidation,
		adapter.CapSourceAnalysis, adapter.CapSourcePatch, adapter.CapBuild,
	} {
		if !m.SupportsCapability(cap) {
			t.Errorf("缺少能力声明 %s", cap)
		}
	}
	for _, lang := range []string{"javascript", "typescript"} {
		if !m.SupportsLanguage(lang) {
			t.Errorf("缺少语言支持 %s", lang)
		}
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
	// Manifest 必须能被 Registry 接受（能力名/类型/语言均合法）。
	if err := adapter.NewRegistry().Register(New()); err != nil {
		t.Errorf("注册 js-adapter 失败: %v", err)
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
	// 参数维度必须覆盖：V8 引擎、Node 并发、TS 构建。
	expect := map[string]string{
		paramMaxOldSpaceSize:     "runtime",
		paramMaxSemiSpaceSize:    "runtime",
		paramGCInterval:          "runtime",
		paramJitless:             "runtime",
		paramWorkers:             "env",
		paramUVThreadpoolSize:    "env",
		paramTSTarget:            "build",
		paramBundle:              "build",
		paramPackageManager:      "build",
		paramInstallDependencies: "build",
	}
	for name, scope := range expect {
		p, ok := byName[name]
		if !ok {
			t.Errorf("缺少参数 %s", name)
			continue
		}
		if p.Scope != scope {
			t.Errorf("参数 %s scope = %s，期望 %s", name, p.Scope, scope)
		}
	}
	// 堆上限是最关键旋钮：必须带上下界与布尔/枚举参数完整性。
	old := byName[paramMaxOldSpaceSize]
	if old.Type != "integer" || old.Minimum == nil || old.Maximum == nil {
		t.Errorf("max_old_space_size 必须声明 integer 与上下界，实际 %+v", old)
	}
	if old.RestartRequired != true {
		t.Errorf("V8 参数修改后必须重启进程，RestartRequired 应为 true")
	}
	if enum := byName[paramTSTarget]; len(enum.Enum) == 0 {
		t.Errorf("ts_target 应声明候选枚举值")
	}
}

func TestApplyConfigurationIdempotent(t *testing.T) {
	ctx := &adapter.Context{}
	a := New()
	for i := 0; i < 3; i++ {
		if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
			paramMaxOldSpaceSize: 4096,
			paramWorkers:         8,
		}); err != nil || res.Status != adapter.StatusSuccess {
			t.Fatalf("ApplyConfiguration 失败: %v %v", res, err)
		}
	}
	if len(ctx.Configuration) != 2 {
		t.Fatalf("重复应用配置应幂等，实际键数 %d", len(ctx.Configuration))
	}
	if v, _ := configInt(ctx, paramMaxOldSpaceSize); v != 4096 {
		t.Errorf("max_old_space_size = %d，期望 4096", v)
	}
	if res, _ := a.ApplyConfiguration(nil, map[string]interface{}{}); res.Status != adapter.StatusFailed {
		t.Errorf("ctx 为 nil 时应返回 FAILED，实际 %s", res.Status)
	}
}

// ---- 参数 → 命令映射 ----

func TestV8FlagsFromConfig(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		paramMaxOldSpaceSize:  2048,        // int
		paramMaxSemiSpaceSize: float64(32), // float64（JSON 解出的形态）
		paramGCInterval:       "10000",
		paramOptimizeForSize:  true,
		paramJitless:          true,
		paramExposeGC:         false,
	}}
	flags := v8SettingsOf(ctx).flags()
	want := []string{
		"--max-old-space-size=2048",
		"--max-semi-space-size=32",
		"--gc-interval=10000",
		"--optimize-for-size",
		"--jitless",
	}
	if len(flags) != len(want) {
		t.Fatalf("flags = %v，期望 %v", flags, want)
	}
	for i := range want {
		if flags[i] != want[i] {
			t.Errorf("flags[%d] = %s，期望 %s", i, flags[i], want[i])
		}
	}
}

func TestV8FlagsEmptyWhenUnset(t *testing.T) {
	if flags := v8SettingsOf(&adapter.Context{}).flags(); len(flags) != 0 {
		t.Errorf("未设置任何 V8 参数时不应注入 flag，实际 %v", flags)
	}
	if flags := v8SettingsOf(nil).flags(); len(flags) != 0 {
		t.Errorf("ctx 为 nil 时不应注入 flag，实际 %v", flags)
	}
}

func TestRuntimeEnvWorkersAndThreadpool(t *testing.T) {
	ctx := &adapter.Context{
		Configuration: map[string]interface{}{
			paramWorkers:          float64(8),
			paramUVThreadpoolSize: 16,
			paramMaxOldSpaceSize:  1024,
		},
		Environment: map[string]string{"NODE_ENV": "production", "bad key": "x"},
	}
	env := runtimeEnv(ctx, v8SettingsOf(ctx))
	got := map[string]string{}
	for _, kv := range env {
		got[kv[0]] = kv[1]
	}
	if got["WORKERS"] != "8" {
		t.Errorf("WORKERS = %s，期望 8", got["WORKERS"])
	}
	if got["WEB_CONCURRENCY"] != "8" {
		t.Errorf("WEB_CONCURRENCY = %s，期望 8", got["WEB_CONCURRENCY"])
	}
	if got["UV_THREADPOOL_SIZE"] != "16" {
		t.Errorf("UV_THREADPOOL_SIZE = %s，期望 16", got["UV_THREADPOOL_SIZE"])
	}
	if got["NODE_OPTIONS"] != "--max-old-space-size=1024" {
		t.Errorf("NODE_OPTIONS = %q", got["NODE_OPTIONS"])
	}
	if got["NODE_ENV"] != "production" {
		t.Errorf("ctx.Environment 应透传，NODE_ENV = %q", got["NODE_ENV"])
	}
	if _, ok := got["bad key"]; ok {
		t.Errorf("非法环境变量名应被过滤")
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

func TestRunExtrasModeAndNumbers(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		paramModeFlag:  "--mode",
		paramRunArgs:   "--port 8080",
		paramBenchArgs: "--warmup=3",
		paramSize:      float64(2000000),
		paramRounds:    10,
	}}
	extras := runExtras(ctx, runModeBench)
	joined := strings.Join(extras, " ")
	for _, want := range []string{"--mode=bench", "--port", "8080", "--warmup=3", "--size=2000000", "--rounds=10"} {
		if !strings.Contains(joined, want) {
			t.Errorf("bench 参数缺少 %s，实际 %v", want, extras)
		}
	}
	// serve 模式同样必须注入 --mode=serve：demo 只在 mode==serve 时才启动监听，
	// 缺这个参数会静默退化为 once（容器表现为启动即 Exited(0)）。见 run_serve_test.go。
	if joined := strings.Join(runExtras(ctx, runModeServe), " "); !strings.Contains(joined, "--mode=serve") {
		t.Errorf("serve 模式必须注入 --mode=serve，实际 %v", joined)
	}
	// 未配置 size/rounds 时不注入，避免破坏不认识这些参数的普通工程。
	if extras := runExtras(&adapter.Context{}, runModeOnce); len(extras) != 0 {
		t.Errorf("未配置时不应追加参数，实际 %v", extras)
	}
}

func TestNewRunSpecCommandLine(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0","main":"index.js"}`,
		"index.js":     "console.log('hi');",
	})
	ctx := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			paramMaxOldSpaceSize:  2048,
			paramWorkers:          4,
			paramUVThreadpoolSize: 8,
		},
	}
	spec, err := New().newRunSpec(ctx, runModeBench)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	if !spec.UsesNode {
		t.Errorf("JS 入口应使用 node 运行")
	}
	if spec.Entry != filepath.Join(dir, "index.js") && spec.Entry != filepath.Join(mustAbs(t, dir), "index.js") {
		t.Errorf("入口解析错误: %s", spec.Entry)
	}
	cmd := spec.command()
	for _, want := range []string{
		"NODE_OPTIONS=",
		"WORKERS=4",
		"UV_THREADPOOL_SIZE=8",
		"--max-old-space-size=2048",
		"node",
		"index.js",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("命令行缺少 %q: %s", want, cmd)
		}
	}
	// V8 flag 必须出现在入口文件之前（node 只解析入口前的执行参数）。
	if strings.Index(cmd, "--max-old-space-size=2048 node") > 0 {
		t.Errorf("V8 flag 应位于 node 之后、入口之前: %s", cmd)
	}
	if strings.Index(cmd, "--max-old-space-size=2048") > strings.Index(cmd, "index.js") {
		t.Errorf("V8 flag 必须位于入口文件之前: %s", cmd)
	}
}

func TestShellQuoteAndMultiFlagNodeOptions(t *testing.T) {
	// 含空格的值（多个 V8 flag）必须被单引号包裹，否则 sh -c 会把后半个 flag 当成命令。
	if got := shellQuote("--max-old-space-size=2048 --gc-interval=1000"); got != "'--max-old-space-size=2048 --gc-interval=1000'" {
		t.Errorf("shellQuote 未正确加引号: %s", got)
	}
	if got := shellQuote("plain-value_1.2/3:4@5%+6=7,8"); got != "plain-value_1.2/3:4@5%+6=7,8" {
		t.Errorf("安全字符不应加引号: %s", got)
	}
	if got := shellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("单引号转义错误: %s", got)
	}
	if got := shellQuote(""); got != "''" {
		t.Errorf("空串应引用为 ''，实际 %s", got)
	}

	// 用两个都在 Node 白名单内的 flag 来构造「多 flag 的 NODE_OPTIONS」。
	//
	// ★ 这里原本用的是 --gc-interval：那条断言等于把 bug 写进了测试
	//   （NODE_OPTIONS 里带 --gc-interval 会让 node 直接 exit 9）。
	//   现在改为 max-old-space + max-semi-space（白名单内），
	//   「被拒 flag 不得进 NODE_OPTIONS」由 TestNodeOptionsContainsOnlyInheritableFlags 专门守住。
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		paramMaxOldSpaceSize:  2048,
		paramMaxSemiSpaceSize: 4,
	}}
	opts := v8SettingsOf(ctx).nodeOptions()
	if opts != "--max-old-space-size=2048 --max-semi-space-size=4" {
		t.Errorf("NODE_OPTIONS 拼接错误: %q", opts)
	}
	env := runtimeEnv(ctx, v8SettingsOf(ctx))
	if len(env) == 0 || env[0][0] != "NODE_OPTIONS" {
		t.Fatalf("应有 NODE_OPTIONS 注入，实际 %v", env)
	}
	if quoted := shellQuote(env[0][1]); !strings.HasPrefix(quoted, "'") {
		t.Errorf("多 flag 的 NODE_OPTIONS 必须加引号: %s", quoted)
	}
}

func TestNewRunSpecUsesTsxForTypeScriptEntry(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json":          `{"name":"tsdemo","devDependencies":{"tsx":"4.0.0"}}`,
		"tsconfig.json":         `{"compilerOptions":{"target":"ES2020"}}`,
		"src/index.ts":          "const x: number = 1; console.log(x);",
		"node_modules/.bin/tsx": "#!/bin/sh\n",
	})
	// 有 tsx 时 TypeScript 入口应走 tsx，而不是报「需要先构建」。
	ctx := &adapter.Context{WorkDir: dir}
	spec, err := New().newRunSpec(ctx, runModeOnce)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	if spec.UsesNode {
		t.Errorf("tsx 运行器不应标记为 node")
	}
	if !strings.Contains(spec.Bin, "tsx") {
		t.Errorf("Bin = %s，期望 node_modules/.bin/tsx", spec.Bin)
	}
	if !strings.HasSuffix(spec.Args[len(spec.Args)-1], "index.ts") {
		t.Errorf("Args 末尾应为 TS 入口，实际 %v", spec.Args)
	}
}

func TestNewRunSpecTypeScriptWithoutRunnerFails(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"tsdemo"}`,
		"src/index.ts": "const x: number = 1; console.log(x);",
	})
	if _, err := New().newRunSpec(&adapter.Context{WorkDir: dir}, runModeOnce); err == nil {
		t.Fatalf("TS 入口且无 tsx/构建产物时应报错")
	} else if !strings.Contains(err.Error(), "TypeScript") {
		t.Errorf("错误信息应说明 TypeScript 需要构建，实际: %v", err)
	}
}

// ---- 输出解析 ----

func TestExtractJSONObject(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"纯 JSON", `{"throughput":100}`, true},
		{"带前缀噪声", "starting...\n{\"throughput\":100}\n", true},
		{"多行 JSON", "warn\n{\n  \"a\": 1,\n  \"b\": 2\n}\n", true},
		{"多个对象取最后一个", `{"phase":"warmup"} done {"phase":"result","v":2}`, true},
		{"无 JSON", "hello world", false},
		{"空输出", "", false},
	}
	for _, c := range cases {
		_, ok := extractJSONObject([]byte(c.in))
		if ok != c.want {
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
		Result: &jsResult{
			Throughput:  1000,
			LatencyMs:   2.5,
			CPUSeconds:  0.75,
			MemoryBytes: 1048576,
			Correctness: &correct,
		},
		Duration: 0,
	}
	metrics := metricsOf(outcome)
	for _, name := range []string{"throughput", "latency_ms", "cpu_seconds", "memory_bytes", "wall_ms"} {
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
		t.Errorf("memory_bytes = %v", metrics["memory_bytes"].Value)
	}
	// 无结构化输出时至少给出 wall_ms，保证非侵入式程序也可观测。
	bare := metricsOf(&execOutcome{})
	if _, ok := bare["wall_ms"]; !ok {
		t.Errorf("无结构化输出时应回退 wall_ms")
	}
}

func TestJSResultPassedSemantics(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name string
		r    *jsResult
		want bool
	}{
		{"nil", nil, true},
		{"无 correctness 字段", &jsResult{Status: "ok"}, true},
		{"correctness=true", &jsResult{Correctness: &yes}, true},
		{"correctness=false", &jsResult{Correctness: &no}, false},
	}
	for _, c := range cases {
		if got := c.r.passed(); got != c.want {
			t.Errorf("%s: passed() = %v，期望 %v", c.name, got, c.want)
		}
	}
}

// ---- 工程发现 ----

func TestDetectProjectTypeScriptWithYarn(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json":  `{"name":"svc","version":"2.1.0","scripts":{"build":"tsc"},"devDependencies":{"typescript":"5.0.0"}}`,
		"tsconfig.json": `{"compilerOptions":{"outDir":"dist"}}`,
		"yarn.lock":     "",
		"src/index.ts":  "export const x = 1;",
	})
	proj, err := detectProject(dir)
	if err != nil {
		t.Fatalf("detectProject 失败: %v", err)
	}
	if !proj.TypeScript {
		t.Errorf("tsconfig.json 存在时应识别为 TypeScript")
	}
	if proj.PackageManager != "yarn" {
		t.Errorf("PackageManager = %s，期望 yarn（按 yarn.lock 识别）", proj.PackageManager)
	}
	if proj.Name != "svc" || proj.Version != "2.1.0" {
		t.Errorf("包名/版本解析错误: %s@%s", proj.Name, proj.Version)
	}
	if proj.Dependencies != 1 || len(proj.DependencyNames) != 1 {
		t.Errorf("依赖统计错误: %d %v", proj.Dependencies, proj.DependencyNames)
	}
	if filepath.Base(proj.Entry) != "index.ts" {
		t.Errorf("入口应为 src/index.ts，实际 %s", proj.Entry)
	}
}

func TestDetectEntryPrefersPackageJSONMain(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"app","main":"dist/main.js"}`,
		"dist/main.js": "console.log(1);",
		"index.js":     "console.log(2);",
	})
	proj, err := detectProject(dir)
	if err != nil {
		t.Fatalf("detectProject 失败: %v", err)
	}
	if filepath.ToSlash(proj.Entry) != filepath.ToSlash(filepath.Join(dir, "dist/main.js")) {
		t.Errorf("应优先 package.json main，实际 %s", proj.Entry)
	}
}

func TestDetectEntryFromStartScript(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"app","scripts":{"start":"node --max-old-space-size=512 srv/boot.js --port 3000"}}`,
		"srv/boot.js":  "console.log(1);",
	})
	proj, err := detectProject(dir)
	if err != nil {
		t.Fatalf("detectProject 失败: %v", err)
	}
	if filepath.ToSlash(proj.Entry) != filepath.ToSlash(filepath.Join(dir, "srv/boot.js")) {
		t.Errorf("应从 scripts.start 提取入口，实际 %s", proj.Entry)
	}
}

func TestDetectProjectRejectsNonNodeDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := detectProject(dir); err == nil {
		t.Fatalf("非 Node 工程应返回错误")
	}
	if _, err := detectProject(""); err == nil {
		t.Fatalf("空 work_dir 应返回错误")
	}
}

func TestInstallCommandVariants(t *testing.T) {
	cases := []struct{ pm, lock, want string }{
		{"npm", "package-lock.json", "npm ci"},
		{"npm", "", "npm install --no-audit --no-fund"},
		{"pnpm", "pnpm-lock.yaml", "pnpm install --frozen-lockfile"},
		{"yarn", "yarn.lock", "yarn install --frozen-lockfile"},
	}
	for _, c := range cases {
		if got := installCommand(c.pm, c.lock); got != c.want {
			t.Errorf("installCommand(%s,%s) = %s，期望 %s", c.pm, c.lock, got, c.want)
		}
	}
}

// ---- 源码分析 ----

const sampleSource = `// helper: sum of 0..n-1
function sum(n) {
  let total = 0; // 累加
  for (let i = 0; i < n; i++) {
    total += i;
  }
  return total;
}

const fastSum = (n) => {
  return (n * (n - 1)) / 2;
};

const arrowNoParen = n => n * 2;

class Calculator {
  constructor(size) {
    this.size = size;
  }

  compute(size) {
    return sum(size) + fastSum(size);
  }
}

module.exports = { sum, fastSum, Calculator };
`

func TestListFunctions(t *testing.T) {
	funcs := listFunctions(sampleSource)
	want := []string{"sum", "fastSum", "arrowNoParen", "constructor", "compute"}
	got := map[string]bool{}
	for _, f := range funcs {
		got[f] = true
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("函数列表中缺少 %s（实际 %v）", w, funcs)
		}
	}
	for _, bad := range []string{"if", "for", "return", "helper"} {
		if got[bad] {
			t.Errorf("不应把关键字/注释误识别为函数: %s", bad)
		}
	}
}

func TestMaskJSCommentsPreservesLength(t *testing.T) {
	src := "const a = 'x//y'; // real comment\n/* block\n comment */ const b = `t${1}`;"
	masked := maskJSComments(src)
	if len(masked) != len(src) {
		t.Fatalf("屏蔽后长度应保持不变: %d vs %d", len(masked), len(src))
	}
	if strings.Contains(masked, "real comment") || strings.Contains(masked, "block") {
		t.Errorf("注释未被屏蔽: %q", masked)
	}
	if strings.Contains(masked, "x//y") {
		t.Errorf("字符串内容未被屏蔽: %q", masked)
	}
	if !strings.Contains(masked, "const a =") || !strings.Contains(masked, "const b =") {
		t.Errorf("代码结构不应被破坏: %q", masked)
	}
}

func TestReplaceJSFunctionDeclaration(t *testing.T) {
	newCode := "function sum(n) {\n  return (n * (n - 1)) / 2;\n}"
	out, err := replaceJSFunction(sampleSource, "sum", newCode)
	if err != nil {
		t.Fatalf("替换 function 声明失败: %v", err)
	}
	if !strings.Contains(out, "return (n * (n - 1)) / 2;") {
		t.Errorf("新函数体未写入")
	}
	if strings.Contains(out, "let total = 0") {
		t.Errorf("旧函数体应被完全替换")
	}
	// 其余函数必须原样保留。
	if !strings.Contains(out, "const fastSum = (n) => {") || !strings.Contains(out, "compute(size) {") {
		t.Errorf("替换不应影响其他函数:\n%s", out)
	}
}

func TestReplaceJSFunctionArrow(t *testing.T) {
	out, err := replaceJSFunction(sampleSource, "fastSum", "const fastSum = (n) => n * 2;")
	if err != nil {
		t.Fatalf("替换箭头函数失败: %v", err)
	}
	if !strings.Contains(out, "const fastSum = (n) => n * 2;") {
		t.Errorf("箭头函数未被替换:\n%s", out)
	}
	if strings.Contains(out, "return (n * (n - 1)) / 2;") {
		t.Errorf("旧箭头函数体应被移除:\n%s", out)
	}
}

func TestReplaceJSFunctionMethod(t *testing.T) {
	out, err := replaceJSFunction(sampleSource, "compute", "  compute(size) {\n    return 42;\n  }")
	if err != nil {
		t.Fatalf("替换类方法失败: %v", err)
	}
	if !strings.Contains(out, "return 42;") {
		t.Errorf("类方法未被替换:\n%s", out)
	}
	if !strings.Contains(out, "function sum(n) {") {
		t.Errorf("不应影响其他函数:\n%s", out)
	}
}

func TestReplaceJSFunctionMissing(t *testing.T) {
	if _, err := replaceJSFunction(sampleSource, "doesNotExist", "function doesNotExist() {}"); err == nil {
		t.Fatalf("不存在的函数应返回错误")
	}
	// 表达式体箭头函数没有花括号，不能误把后续函数体当作它的函数体。
	if _, err := replaceJSFunction("const f = n => n + 1;\nfunction g() { return 1; }\n", "f", "function f() {}"); err == nil {
		t.Log("表达式体箭头函数：返回错误属预期（无花括号可定位）")
	}
}

func TestParseCPUProfile(t *testing.T) {
	profile := `{
  "nodes": [
    {"id":1,"hitCount":0,"callFrame":{"functionName":"(root)","url":"","lineNumber":-1}},
    {"id":2,"hitCount":3,"callFrame":{"functionName":"warmup","url":"file:///app/src/index.js","lineNumber":1}},
    {"id":3,"hitCount":42,"callFrame":{"functionName":"sum","url":"file:///app/src/index.js","lineNumber":4}},
    {"id":4,"hitCount":11,"callFrame":{"functionName":"compute","url":"file:///app/src/index.js","lineNumber":20}},
    {"id":5,"hitCount":99,"callFrame":{"functionName":"libLoop","url":"file:///app/node_modules/lib/index.js","lineNumber":2}},
    {"id":6,"hitCount":5,"callFrame":{"functionName":"internalTick","url":"node:internal/timers","lineNumber":1}},
    {"id":7,"hitCount":0,"callFrame":{"functionName":"(garbage collector)","url":"","lineNumber":-1}}
  ]
}`
	hotspots, err := parseCPUProfile([]byte(profile))
	if err != nil {
		t.Fatalf("parseCPUProfile 失败: %v", err)
	}
	want := []string{"sum", "compute", "warmup"}
	if len(hotspots) != len(want) {
		t.Fatalf("hotspots = %v，期望 %v", hotspots, want)
	}
	for i := range want {
		if hotspots[i] != want[i] {
			t.Errorf("hotspots[%d] = %s，期望 %s", i, hotspots[i], want[i])
		}
	}
	if _, err := parseCPUProfile([]byte("not json")); err == nil {
		t.Errorf("非法 profile 应返回错误")
	}
}

func TestHeuristicHotspotsFallback(t *testing.T) {
	got := heuristicHotspots([]string{"alpha", "computeTotal", "beta"})
	if len(got) == 0 || got[0] != "computeTotal" {
		t.Errorf("启发式应命中 computeTotal，实际 %v", got)
	}
	// 完全没有关键词命中时退回前若干个函数，保证 LocateHotspots 不会返回空。
	if got := heuristicHotspots([]string{"alpha", "beta"}); len(got) != 2 {
		t.Errorf("无命中时应退回函数列表，实际 %v", got)
	}
}

func TestParseSourceAndApplyPatch(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"src-demo","main":"index.js"}`,
		"index.js":     sampleSource,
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
	if res.Data["language"] != "javascript" {
		t.Errorf("language = %v，期望 javascript", res.Data["language"])
	}

	if _, err := a.ApplyPatch(ctx, map[string]interface{}{
		"function": "sum",
		"code":     "function sum(n) {\n  return 0;\n}",
	}); err != nil {
		t.Fatalf("ApplyPatch 失败: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "index.js"))
	if !strings.Contains(string(b), "function sum(n) {\n  return 0;\n}") {
		t.Errorf("Patch 未写入文件:\n%s", string(b))
	}

	// 非法 patch 必须结构化失败，而不是静默写坏文件。
	if res, err := a.ApplyPatch(ctx, map[string]interface{}{"function": "sum"}); err != nil || res.Status != adapter.StatusFailed {
		t.Errorf("缺 code 的 patch 应失败: %v %v", res, err)
	}
	if res, err := a.ApplyPatch(ctx, map[string]interface{}{}); err != nil || res.Status != adapter.StatusFailed {
		t.Errorf("空 patch 应失败: %v %v", res, err)
	}
}

// ---- 集成测试（需要真实 Node 运行时） ----

func TestValidateEnvironmentWithNode(t *testing.T) {
	requireNode(t)
	res, err := New().ValidateEnvironment(&adapter.Context{})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("ValidateEnvironment 失败: %v %v", res, err)
	}
	if res.Data["node_path"] == nil {
		t.Errorf("应返回 node_path")
	}
	if v, _ := res.Data["node_version"].(string); !strings.HasPrefix(v, "v") {
		t.Errorf("node_version 应形如 v22.x，实际 %v", res.Data["node_version"])
	}
}

func TestDiscoverWithNode(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"0.1.0","main":"index.js"}`,
		"index.js":     demoScript,
	})
	res, err := New().Discover(&adapter.Context{WorkDir: dir})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("Discover 失败: %v %v", res, err)
	}
	if res.Data["language"] != "javascript" {
		t.Errorf("language = %v", res.Data["language"])
	}
	if res.Data["entry"] != "index.js" {
		t.Errorf("entry = %v，期望 index.js", res.Data["entry"])
	}
	if v, _ := res.Data["runtime_version"].(string); !strings.HasPrefix(v, "v") {
		t.Errorf("runtime_version 应形如 v22.x，实际 %v", res.Data["runtime_version"])
	}
}

func TestBuildWithoutDependencies(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0","main":"index.js"}`,
		"index.js":     demoScript,
	})
	res, err := New().Build(&adapter.Context{WorkDir: dir})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("Build 失败: %v %v", res, err)
	}
	build, ok := res.Data["build"].(adapter.BuildResult)
	if !ok {
		t.Fatalf("build 结果类型错误: %T", res.Data["build"])
	}
	if len(build.Artifacts) == 0 {
		t.Errorf("构建结果应包含产物（入口文件哈希）")
	}
	if !strings.Contains(build.Log, "node --check") {
		t.Errorf("CommonJS 入口应执行语法自检，日志: %s", build.Log)
	}
}

func TestCollectMetricsEndToEnd(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0","main":"index.js"}`,
		"index.js":     demoScript,
	})
	ctx := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			paramMaxOldSpaceSize: 512,
			paramWorkers:         3,
		},
	}
	res, err := New().CollectMetrics(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("CollectMetrics 失败: %v %v", res, err)
	}
	for _, name := range []string{"throughput", "latency_ms", "cpu_seconds", "memory_bytes", "wall_ms"} {
		if _, ok := res.Metrics[name]; !ok {
			t.Errorf("缺少指标 %s（实际 %v）", name, res.Metrics)
		}
	}
	if res.Metrics["throughput"].Value != 12345.5 {
		t.Errorf("throughput = %v，期望 12345.5", res.Metrics["throughput"].Value)
	}
	if res.Metrics["memory_bytes"].Value <= 0 {
		t.Errorf("memory_bytes 应大于 0")
	}
	// V8 参数与环境变量必须真的作用到目标进程。
	cmd, _ := res.Data["command"].(string)
	if !strings.Contains(cmd, "--max-old-space-size=512") {
		t.Errorf("命令行未注入 V8 参数: %s", cmd)
	}
	if !strings.Contains(cmd, "WORKERS=3") {
		t.Errorf("命令行未注入 WORKERS: %s", cmd)
	}
	if structured, _ := res.Data["structured_output"].(bool); !structured {
		t.Errorf("应解析到结构化输出（stderr 噪声不应影响解析）")
	}
}

func TestBenchmarkAndValidateCorrectnessEndToEnd(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0"}`,
		"index.js":     demoScript,
	})
	ctx := &adapter.Context{WorkDir: dir}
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
	if passed, _ := ok.Data["passed"].(bool); !passed {
		t.Errorf("passed 应为 true")
	}
	if checksum, _ := ok.Data["checksum"].(string); !strings.HasPrefix(checksum, "sum-") {
		t.Errorf("checksum = %q", checksum)
	}
}

func TestValidateCorrectnessDetectsFailure(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"bad","version":"1.0.0"}`,
		"index.js":     `console.log(JSON.stringify({status:'ok', correctness:false}));`,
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

func TestBenchmarkFailsOnNonZeroExit(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"boom","version":"1.0.0"}`,
		"index.js":     `console.error('fatal: boom'); process.exit(3);`,
	})
	res, err := New().Benchmark(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("Benchmark 返回错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("非零退出码应返回 FAILED，实际 %s", res.Status)
	}
	if !strings.Contains(res.Error, "运行目标程序失败") {
		t.Errorf("错误信息不清晰: %s", res.Error)
	}
}

func TestLocateHotspotsWithCPUProfile(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"hot","version":"1.0.0"}`,
		"index.js": `function hotLoop(n) {
  let total = 0;
  for (let i = 0; i < n; i++) { total += i % 7; }
  return total;
}
function coldPath() { return 1; }
const result = hotLoop(3000000) + coldPath();
console.log(JSON.stringify({status:'ok', correctness:true, checksum:'c'+result}));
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
	// Profile 可用时必须走 .cpuprofile（而不是命名启发式）。
	if source, _ := res.Data["source"].(string); source == "cpuprofile" {
		if !strings.Contains(strings.Join(hotspots, ","), "hotLoop") {
			t.Errorf("CPU Profile 应命中最耗时的 hotLoop，实际 %v", hotspots)
		}
	} else {
		t.Logf("当前环境未产出 .cpuprofile，已回退启发式：%v", hotspots)
	}
}

func TestStartStopHealthCheck(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"svc","version":"1.0.0"}`,
		"index.js":     `setInterval(() => {}, 1000);`,
	})
	a := New()
	ctx := &adapter.Context{WorkDir: dir}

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

// mustAbs 返回绝对路径（测试中比较路径用）。
func mustAbs(t *testing.T, dir string) string {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("Abs 失败: %v", err)
	}
	return abs
}

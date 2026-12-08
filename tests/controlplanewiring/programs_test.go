package controlplanewiring

// 本文件是「内置程序声明」的产品接线验收（原 internal/controlplane/programs_test.go）。
//
// 迁出理由（J1+J3）：原文件里既有产品事实（starrocks/pulsar 的 DomainAdapter 与
// 领域能力），又依赖包内符号（programDef / builtinPrograms / programMeta）无法跨包。
// 处理方式：**整体重写为 DTO 断言** —— 用导出的 Registry.Programs() / ProgramInfo()
// / ProgramType() / SourceType() / GetBuildSpec() / Context() 表达同样的期望，
// 断言强度不降（原文件的每个期望值都保留，programMeta 那条改用 Registry 的导出方法）。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/controlplane"
)

func TestBuiltinProgramsDeclarative(t *testing.T) {
	reg := newRegistryWithBuiltins(t)
	ps := reg.Programs()
	// 9 个语言类内置程序 + 2 条 Composition Root 注入的领域程序（共 11）。
	// 这个数字刻意写死：新增内置程序必须先想清楚「它进 /api/v1/programs 后前端如何展示」，
	// 顺手加一条而漏配 AdapterID / Environments 的代价是「任务静默走错评价路径」。
	if len(ps) != 11 {
		t.Fatalf("期望 11 个内置程序，实际 %d", len(ps))
	}
	byID := map[string]controlplane.Program{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	if got := byID["starrocks"].DomainAdapter; got != "starrocks-adapter" {
		t.Errorf("starrocks DomainAdapter 应为 starrocks-adapter，实际 %s", got)
	}
	if byID["starrocks"].ProgramType != "distributed" || byID["starrocks"].SourceType != "docker" {
		t.Errorf("starrocks programType/sourceType 错误")
	}
	if byID["pulsar"].DomainAdapter != "pulsar-adapter" {
		t.Errorf("pulsar DomainAdapter 错误")
	}
	if byID["go-demo"].DomainAdapter != "" {
		t.Errorf("go-demo 不应有 DomainAdapter")
	}
	// 新增的 4 个语言 demo：AdapterID 必须是真实存在的适配器 ID（防止回退成凭空拼接的 ID）。
	wantAdapters := map[string]string{
		"csharp-demo": "csharp-adapter",
		"js-demo":     "js-adapter",
		"rust-demo":   "rust-adapter",
		"php-demo":    "php-adapter",
	}
	for id, want := range wantAdapters {
		got, ok := byID[id]
		if !ok {
			t.Fatalf("缺少内置程序 %s", id)
		}
		if got.AdapterID != want {
			t.Errorf("%s 的 AdapterID = %q，期望 %q", id, got.AdapterID, want)
		}
		if got.SourceType != "source" {
			t.Errorf("%s 的 SourceType = %q，期望 source", id, got.SourceType)
		}
		if got.ContextConfig == nil {
			t.Errorf("%s 缺少 ContextConfig 默认配置", id)
		}
	}
}

// TestProgramMetaFieldDriven 验证 program_type / source_type 由程序声明驱动。
//
// 原实现走包内 programMeta()（只查内置程序，用户程序永远拿到空值 —— p1b-design §2.2
// 记为 R2 的潜在缺陷）。programMeta 已删除，改用 Registry 的导出方法，
// 断言值逐条保留。
func TestProgramMetaFieldDriven(t *testing.T) {
	reg := newRegistryWithBuiltins(t)
	cases := map[string][2]string{
		"starrocks": {"distributed", "docker"},
		"pulsar":    {"distributed", "docker"},
		"go-demo":   {"service", "binary"},
		"py-demo":   {"service", "binary"},
		"cpp-demo":  {"service", "binary"},
		"java-demo": {"service", "binary"},
	}
	for id, want := range cases {
		pt, st := reg.ProgramType(id), reg.SourceType(id)
		if pt != want[0] || st != want[1] {
			t.Errorf("ProgramType/SourceType(%s)=%q,%q 期望 %q,%q", id, pt, st, want[0], want[1])
		}
	}
}

func TestContextDeclarativeConsistency(t *testing.T) {
	workDir := t.TempDir()
	demoBin := "/tmp/go-demo"
	// 必须注入 bootstrap.Programs()：否则领域程序（starrocks/pulsar）根本不在注册表里，
	// r.Context() 会退回「未知程序」分支 —— Configuration 恒 nil、WorkDir 恒 workDir，
	// 下面那两项断言就变成**恒真**（看起来在验，实际什么都没验）。
	r := controlplane.NewRegistryWithAdapters(workDir, demoBin, nil, bootstrap.Programs()...)

	ctx := r.Context("go-demo")
	if ctx.ProgramID != "go-demo" || ctx.WorkDir != workDir {
		t.Errorf("go-demo Context 基础字段错误: %+v", ctx)
	}
	if ctx.Configuration["command"] != demoBin || ctx.Configuration["size"] != 1000000 || ctx.Configuration["workers"] != 32 {
		t.Errorf("go-demo Configuration 错误: %v", ctx.Configuration)
	}

	ctx = r.Context("py-demo")
	if ctx.Configuration["size"] != 1000000 || ctx.Configuration["workers"] != 4 {
		t.Errorf("py-demo Configuration 错误: %v", ctx.Configuration)
	}

	// 无 ContextConfig 的内置程序：Configuration 必须为 nil（不能是空 map —— 空 map 会让
	// 「没配」与「配了零值」在调用方不可区分）。
	//
	// 四个 ID 都必须在注册表里真实存在（cpp-demo/java-demo 来自 builtinPrograms，
	// starrocks/pulsar 来自注入的 ProgramDecl）——「程序不存在」与「程序存在但没配配置」
	// 是两件不同的事，只断言后者会让前者静默通过（P1b 审查发现过一次）。
	for _, id := range []string{"cpp-demo", "java-demo", "starrocks", "pulsar"} {
		if !r.Exists(id) {
			t.Fatalf("%s 不在注册表里（本断言会退化成恒真，先修注入）", id)
		}
		ctx = r.Context(id)
		if ctx.Configuration != nil {
			t.Errorf("%s 不应有 Configuration，实际 %v", id, ctx.Configuration)
		}
		if ctx.WorkDir != workDir {
			t.Errorf("%s WorkDir 应为 %s，实际 %s", id, workDir, ctx.WorkDir)
		}
	}
}

// TestProgramsListExposesNewLanguageDemos 验证 GET /api/v1/programs 的数据源
// （Registry.Programs()）里能看到新增的 4 个语言示例程序，且它们的 AdapterID
// 能在 adapter.Registry 里解析出真实 Manifest —— 这是「负载维度查不到」那个
// 历史坑的回归防线：AdapterID 一旦写错，LoadDimensions 会变成空。
func TestProgramsListExposesNewLanguageDemos(t *testing.T) {
	// 用 bootstrap.Builtins()（生产同款：main.go 里就是它），
	// 这样 LoadDimensions 的解析链路与线上完全一致。
	reg := controlplane.NewRegistryWithAdapters("/tmp/rsi-work", "/tmp/rsi-work/go-demo",
		bootstrap.Builtins(), bootstrap.Programs()...)

	want := map[string]struct {
		language  string
		adapterID string
	}{
		"csharp-demo": {"C#", "csharp-adapter"},
		"js-demo":     {"JavaScript", "js-adapter"},
		"rust-demo":   {"Rust", "rust-adapter"},
		"php-demo":    {"PHP", "php-adapter"},
	}

	byID := map[string]controlplane.Program{}
	for _, p := range reg.Programs() {
		byID[p.ID] = p
	}

	for id, exp := range want {
		p, ok := byID[id]
		if !ok {
			t.Fatalf("程序列表缺少 %s", id)
		}
		if p.Language != exp.language {
			t.Errorf("%s 的 language = %q，期望 %q", id, p.Language, exp.language)
		}
		if p.AdapterID != exp.adapterID {
			t.Errorf("%s 的 adapter_id = %q，期望 %q", id, p.AdapterID, exp.adapterID)
		}
		if p.SourceType != "source" {
			t.Errorf("%s 的 source_type = %q，期望 source", id, p.SourceType)
		}
		if !p.Builtin {
			t.Errorf("%s 应为内置程序", id)
		}
		// AdapterID 真实可解析的直接证据：能取到该 Adapter 声明的负载维度。
		if len(p.LoadDimensions) == 0 {
			t.Errorf("%s 的 load_dimensions 为空（AdapterID %q 可能不存在）", id, p.AdapterID)
		}
		// 前端按 DTO 直接渲染：确认能序列化且关键字段出现在 JSON 里。
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatalf("%s DTO 无法序列化: %v", id, err)
		}
		var decoded map[string]interface{}
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("%s DTO JSON 非法: %v", id, err)
		}
		if decoded["adapter_id"] != exp.adapterID {
			t.Errorf("%s JSON 的 adapter_id = %v，期望 %q", id, decoded["adapter_id"], exp.adapterID)
		}
		if decoded["language"] != exp.language {
			t.Errorf("%s JSON 的 language = %v，期望 %q", id, decoded["language"], exp.language)
		}
	}
}

// projectMarkers 是「某语言的工程根」的判定依据：工程根目录下至少存在一个匹配项。
//
// 这张表就是回归防线本身：Adapter 通过 adapter.ContractWorkDir(ctx)
// （= WorkDir + BuildSpec.SourceDir，为空则退化成仓库根）定位工程根，
// 一旦某个源码型程序漏配 SourceDir，这里就会找不到任何工程标记文件而报警。
var projectMarkers = map[string][]string{
	"Go":         {"go.mod"},
	"Python":     {"requirements.txt", "setup.py", "pyproject.toml"},
	"C++":        {"CMakeLists.txt", "Makefile"},
	"Java":       {"pom.xml", "build.gradle", "build.gradle.kts"},
	"C#":         {"*.csproj", "*.sln"},
	"JavaScript": {"package.json"},
	"Rust":       {"Cargo.toml"},
	"PHP":        {"composer.json"},
}

// TestBuiltinSourceProgramsResolveProjectRoot 断言每个「源码型」内置程序都能解析出
// 一个真实存在的工程根目录，且该目录下确实有对应语言的工程文件。
//
// 这条测试对应的真实缺陷：js-demo 只注册了 ContextConfig 没配 BuildSpec.SourceDir，
// Adapter 于是去仓库根找 package.json → 基线正确性校验失败（task status=FAILED）。
func TestBuiltinSourceProgramsResolveProjectRoot(t *testing.T) {
	workDir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("解析仓库根目录失败: %v", err)
	}
	reg := controlplane.NewRegistryWithAdapters(workDir, filepath.Join(workDir, "bin", "go-demo"),
		bootstrap.Builtins(), bootstrap.Programs()...)

	for _, def := range reg.Programs() {
		if def.SourceType != "source" {
			// 二进制 / docker 型程序不用源码工程根（走 command / 镜像），不在本测试范围。
			continue
		}
		t.Run(def.ID, func(t *testing.T) {
			spec := reg.GetBuildSpec(def.ID)
			if spec == nil {
				t.Fatalf("%s 是源码型程序但没有 BuildSpec（缺 SourceDir 会让 Adapter 退化成仓库根）", def.ID)
			}
			if strings.TrimSpace(spec.SourceDir) == "" {
				t.Fatalf("%s 的 BuildSpec.SourceDir 为空，Adapter 会去仓库根找工程文件", def.ID)
			}

			ctx := reg.Context(def.ID)
			if ctx.Build == nil {
				t.Fatalf("%s 的 Context 没有带上 Build 契约", def.ID)
			}
			root := adapterContractWorkDir(ctx)
			info, statErr := os.Stat(root)
			if statErr != nil || !info.IsDir() {
				t.Fatalf("%s 的工程根 %q 不存在或不是目录: %v", def.ID, root, statErr)
			}

			markers, ok := projectMarkers[def.Language]
			if !ok {
				t.Fatalf("%s 的语言 %q 没有登记工程标记文件（请补 projectMarkers）", def.ID, def.Language)
			}
			if !containsProjectMarker(t, root, markers) {
				t.Fatalf("%s 的工程根 %q 下找不到 %v 中任何工程文件", def.ID, root, markers)
			}
		})
	}
}

// adapterContractWorkDir 复算 adapter.ContractWorkDir 的语义（避免测试依赖未导出的细节）。
//
// 与 internal/adapter/contract.go:ContractWorkDir 保持一致：SourceDir 相对 WorkDir 拼接。
func adapterContractWorkDir(ctx *adapter.Context) string {
	if ctx == nil {
		return ""
	}
	if ctx.Build != nil && strings.TrimSpace(ctx.Build.SourceDir) != "" {
		return filepath.Join(ctx.WorkDir, ctx.Build.SourceDir)
	}
	return ctx.WorkDir
}

// containsProjectMarker 判断目录下是否至少命中一个标记文件（支持通配符）。
func containsProjectMarker(t *testing.T, dir string, markers []string) bool {
	t.Helper()
	for _, marker := range markers {
		if strings.Contains(marker, "*") {
			matches, globErr := filepath.Glob(filepath.Join(dir, marker))
			if globErr == nil && len(matches) > 0 {
				return true
			}
			continue
		}
		if info, statErr := os.Stat(filepath.Join(dir, marker)); statErr == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// TestBuiltinProgramsResolveAdapter 断言每个内置程序都能解析出一个可用的 Adapter，
// 且解析结果与声明的 AdapterID 一致。
//
// 对应真实缺陷：csharp-demo 的 Language 写的是显示名 "C#"，而
// adapter.ResolveLanguage 用 `manifest.Language == CanonicalLanguage(语言)` 精确匹配；
// 早期 CanonicalLanguage 只做小写化（"C#" → "c#"），与 csharpadapter 的
// Language="csharp" 不相等，于是任务直接失败在「程序 csharp-demo 无可用 Adapter」。
func TestBuiltinProgramsResolveAdapter(t *testing.T) {
	workDir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("解析仓库根目录失败: %v", err)
	}
	reg := controlplane.NewRegistryWithAdapters(workDir, filepath.Join(workDir, "bin", "go-demo"),
		bootstrap.Builtins(), bootstrap.Programs()...)

	for _, def := range reg.Programs() {
		res, resErr := reg.Resolve(def.ID)
		if resErr != nil {
			t.Fatalf("%s 解析接入单元失败: %v", def.ID, resErr)
		}
		if res == nil || res.Primary == nil {
			t.Fatalf("%s 解析结果没有可用 Adapter", def.ID)
		}
		// 领域型程序的 AdapterID 指向领域适配器，此时校验 Domain；
		// 语言型程序校验解析出的语言适配器与声明一致。
		if def.DomainAdapter != "" {
			if res.Domain == nil || res.Domain.AdapterID != def.DomainAdapter {
				got := "<nil>"
				if res.Domain != nil {
					got = res.Domain.AdapterID
				}
				t.Fatalf("%s 解析到的领域 Adapter = %s，期望 %s", def.ID, got, def.DomainAdapter)
			}
			continue
		}
		if def.AdapterID != "" {
			if res.Language == nil || res.Language.AdapterID != def.AdapterID {
				got := "<nil>"
				if res.Language != nil {
					got = res.Language.AdapterID
				}
				t.Fatalf("%s 解析到的语言 Adapter = %s，期望 %s", def.ID, got, def.AdapterID)
			}
		}
	}
}

// ---- js-serve-demo（T05：serve 评测的真机载体，设计 F2 / B7）----
//
// 下面这组用例守的是同一件事的两个面：
//
//	1. js-serve-demo **真的**能判成 serve（配置对了）；
//	2. js-demo **仍然**判成 once 且配置逐字段未变（零回归）。
//
// 只断言 1 不够：把 js-demo 的 Environments 也改成 docker，1 依然绿，但一次性
// 破坏了 4 个 demo 验证脚本与多条验收断言的基准 —— 那才是最贵的回归。

// jsServeDemoImageRuntime / jsServeDemoImageClient 是期望的镜像引用。
//
// 用常量而不是散落字面量：真机验证脚本与文档都要提这两个镜像，
// 两处各写一份字符串，改一边就会变成「配置与验收记录不一致」。
const (
	jsServeDemoImageRuntime = "docker.1ms.run/library/node:20-alpine"
	jsServeDemoImageClient  = "alpine:latest"
)

// builtinProgramByID 返回指定 ID 的内置程序 DTO（不存在则直接失败）。
//
// 迁出后只能拿到 DTO（Program），拿不到 programDef —— 本文件的所有断言因此
// 都建立在「对外可见的字段」上，这恰好是契约层该断言的东西。
func builtinProgramByID(t *testing.T, id string) controlplane.Program {
	t.Helper()
	reg := newRegistryWithBuiltins(t)
	p, ok := reg.ProgramInfo(id)
	if !ok {
		t.Fatalf("缺少内置程序 %s", id)
	}
	return p
}

// TestJSServeDemoProgramDeclared 断言 js-serve-demo 的声明式配置满足 serve 载体要求。
func TestJSServeDemoProgramDeclared(t *testing.T) {
	p := builtinProgramByID(t, "js-serve-demo")

	if p.AdapterID != "js-adapter" {
		t.Errorf("AdapterID = %q，期望 js-adapter（serve 能力只能由 js 适配器声明）", p.AdapterID)
	}
	if p.ProgramType != "service" || p.SourceType != "source" {
		t.Errorf("ProgramType/SourceType = %q/%q，期望 service/source", p.ProgramType, p.SourceType)
	}
	// 复用源码：SourceDir 必须与 js-demo 完全一致，且仓库里不该出现第二份源码副本。
	if p.BuildSpec == nil || p.BuildSpec.SourceDir != "examples/js-demo" {
		t.Fatalf("BuildSpec.SourceDir 必须复用 examples/js-demo，实际 %+v", p.BuildSpec)
	}
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("解析仓库根目录失败: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(repoRoot, "examples", "js-serve-demo")); statErr == nil {
		t.Errorf("examples/js-serve-demo 不应存在：serve 载体必须复用 examples/js-demo 源码（复制一份会让探针契约漂移）")
	}

	// Environments 是 serve 判定的第三重条件，必须非 nil 且 runtime/client 都是 docker。
	if p.Environments == nil {
		t.Fatal("Environments 不能为 nil：否则 ResolveEvalMode 永远判 once，这个程序就失去意义")
	}
	if p.Environments.Runtime == nil {
		t.Fatal("Environments.Runtime 不能为 nil：serve 需要可被外部访问的长驻容器")
	}
	if got := p.Environments.Runtime.Kind; got != adapter.EnvDocker {
		t.Errorf("Runtime.Kind = %q，期望 docker", got)
	}
	if got := p.Environments.Runtime.Image; got != jsServeDemoImageRuntime {
		t.Errorf("Runtime.Image = %q，期望 %q", got, jsServeDemoImageRuntime)
	}
	if p.Environments.Client == nil {
		t.Fatal("Environments.Client 不能为 nil：压测客户端必须与被测程序隔离，否则平台自身负载污染延迟指标")
	}
	if got := p.Environments.Client.Kind; got != adapter.EnvDocker {
		t.Errorf("Client.Kind = %q，期望 docker（docker×docker 才会走任务专属压测网络）", got)
	}
	if got := p.Environments.Client.Image; got != jsServeDemoImageClient {
		t.Errorf("Client.Image = %q，期望 %q", got, jsServeDemoImageClient)
	}

	// ContextConfig：mode_flag / entry 是 serve 命令的硬依赖，size 必须比 once 小一档。
	cfg := p.ContextConfig
	if cfg == nil {
		t.Fatal("ContextConfig 不能为空：entry / mode_flag 缺失时 serve 命令拼不出来")
	}
	if got := cfg["mode_flag"]; got != "--mode" {
		t.Errorf("mode_flag = %v，期望 --mode（serve 命令靠它带 --mode=serve，缺了容器会跑完即退）", got)
	}
	if got := cfg["entry"]; got != "index.js" {
		t.Errorf("entry = %v，期望 index.js", got)
	}
	size, ok := cfg["size"].(int)
	if !ok {
		t.Fatalf("size 必须是 int，实际 %T(%v)", cfg["size"], cfg["size"])
	}
	// 每请求都真跑一次 size×rounds：单请求越短，8s 窗口内能采到的请求越多，size 必须调小。
	if size >= 1000000 {
		t.Errorf("size = %d，必须小于 once 的 1000000（serve 每请求都跑一遍完整负载，过大则窗口样本不足）", size)
	}
	if size != 100000 {
		t.Errorf("size = %d，期望 100000（1 核容器实测单请求均值约 0.27s 对应的取值）", size)
	}
	rounds, ok := cfg["rounds"].(int)
	if !ok {
		t.Fatalf("rounds 必须是 int，实际 %T(%v)", cfg["rounds"], cfg["rounds"])
	}
	// js 适配器声明的负载维度里 rounds 只有 1/5/10：落在维度之外会让矩阵调优取不到值。
	if rounds != 5 {
		t.Errorf("rounds = %d，期望 5（与 js-demo 同量级，且在 js 适配器的 rounds 维度取值 1/5/10 内）", rounds)
	}
	if p.WarmupSeconds < 3 {
		t.Errorf("WarmupSeconds = %d，期望 >= 3（设计 F6 的预热下限，低于它前几个窗口抓到的是冷启动）", p.WarmupSeconds)
	}
}

// TestJSServeDemoMinimizeUsesServeMetricNames 断言 Minimize 里全是 serve 口径、
// 且「越小越好」的指标名。
//
// 两类错误的后果都是静默的：
//   - 用 once 名字（latency_ms / memory_bytes）→ serve 结果里没有这些键 → evaluator 的
//     回归判定查不到基线指标，整段跳过，报告看起来「无回归」；
//   - 把 throughput 放进 Minimize → evaluator 的 `cand > base*(1+阈值)` 判定会把
//     「更快」读成「更差」，方向直接反了（设计 B5 第 3 条约束：throughput 只能进 Constraints）。
func TestJSServeDemoMinimizeUsesServeMetricNames(t *testing.T) {
	p := builtinProgramByID(t, "js-serve-demo")
	if len(p.Minimize) == 0 {
		t.Fatal("Minimize 不能为空")
	}
	seen := make(map[string]bool, len(p.Minimize))
	for _, name := range p.Minimize {
		if seen[name] {
			t.Errorf("Minimize 里 %q 重复", name)
		}
		seen[name] = true
		if name == "throughput" {
			t.Errorf("Minimize 不能包含 throughput：它是「越大越好」的指标，只能进 Constraints")
		}
		// 内置压测通路（rsi-loadgen + 平台资源采样）真正能产出的指标名白名单。
		if !adapter.IsBuiltinLoadMetric(name) {
			t.Errorf("Minimize 里的 %q 不是 serve 能产出的指标名（白名单见 adapter.builtinLoadMetricNames）", name)
		}
	}
	// 延迟与 CPU 是 serve 评价的两个主维度，缺任一个都说明配置没按设计落地。
	if !seen["latency_p99_ms"] {
		t.Errorf("Minimize 缺少 latency_p99_ms，实际 %v", p.Minimize)
	}
	if !seen[benchmark.MetricCPUSeconds] {
		t.Errorf("Minimize 缺少 %s，实际 %v", benchmark.MetricCPUSeconds, p.Minimize)
	}
}

// TestJSServeDemoResolvesToServeMode 是本任务的核心断言：配置真能判成 serve。
//
// 判不出来（mode=once）就意味着 Environments 白配了 —— 那比「没加这个程序」更糟，
// 因为报告里会出现一份「看起来是 serve 评测」的 once 数据。
func TestJSServeDemoResolvesToServeMode(t *testing.T) {
	workDir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("解析仓库根目录失败: %v", err)
	}
	reg := controlplane.NewRegistryWithAdapters(workDir, filepath.Join(workDir, "bin", "go-demo"),
		bootstrap.Builtins(), bootstrap.Programs()...)

	res, resErr := reg.Resolve("js-serve-demo")
	if resErr != nil {
		t.Fatalf("解析 js-serve-demo 失败: %v", resErr)
	}
	if res.Primary == nil {
		t.Fatal("js-serve-demo 没有可用的 Adapter")
	}
	actx := reg.Context("js-serve-demo")
	if actx.Environments == nil {
		t.Fatal("Context 里没有带出 Environments：Registry.Context 必须把程序环境透传给适配器")
	}
	// 三重条件：LoadDriver + ServeEndpoint + runtime=docker。第二重由 js 适配器恒声明（8080），
	// 这里显式断言一次——它是「换个适配器就静默失效」的那一重。
	if drv, ok := adapter.LoadDriverOf(res.Primary, actx); !ok || drv == nil {
		t.Fatal("js 适配器未提供 LoadDriver，serve 判定第一重条件不满足")
	}
	if adapter.ServeEndpointOf(res.Primary, actx) == nil {
		t.Fatal("js 适配器未声明 ServeEndpoint，serve 判定第二重条件不满足")
	}

	decision := benchmark.ResolveEvalMode(res.Primary, actx, false)
	if !decision.IsServe() {
		t.Fatalf("js-serve-demo 应判 serve，实际 mode=%q reason=%q（配置失效）", decision.Mode, decision.Reason)
	}
	if decision.Reason != "" {
		t.Errorf("走 serve 时 reason 必须为空，实际 %q", decision.Reason)
	}

	// 第四条闸：worker 分发可用时 serve 必须主动放弃（分发请求不携带执行环境）。
	// 这里断言 reason 具体是哪一条，避免「判 once 了但没人知道为什么」。
	dispatched := benchmark.ResolveEvalMode(res.Primary, actx, true)
	if dispatched.IsServe() {
		t.Error("worker 分发启用时不得判 serve（serve 不支持分布式）")
	}
	if dispatched.Reason != benchmark.ReasonWorkerDispatchEnabled {
		t.Errorf("分发启用时应给出 ReasonWorkerDispatchEnabled，实际 %q", dispatched.Reason)
	}
}

// TestJSDemoStaysOnceMode 是零回归证明：js-demo 的判定结果必须还是 once。
//
// 一旦它变成 serve，4 个 demo 验证脚本与多条验收断言全部失去基准（设计 F2 的核心禁令）。
func TestJSDemoStaysOnceMode(t *testing.T) {
	workDir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("解析仓库根目录失败: %v", err)
	}
	reg := controlplane.NewRegistryWithAdapters(workDir, filepath.Join(workDir, "bin", "go-demo"),
		bootstrap.Builtins(), bootstrap.Programs()...)

	res, resErr := reg.Resolve("js-demo")
	if resErr != nil {
		t.Fatalf("解析 js-demo 失败: %v", resErr)
	}
	if res.Primary == nil {
		t.Fatal("js-demo 没有可用的 Adapter")
	}
	actx := reg.Context("js-demo")
	if actx.Environments != nil {
		t.Fatalf("js-demo 的 Context 不应带 Environments，实际 %+v", actx.Environments)
	}
	decision := benchmark.ResolveEvalMode(res.Primary, actx, false)
	if decision.Mode != benchmark.EvalModeOnce {
		t.Fatalf("js-demo 必须判 once，实际 mode=%q", decision.Mode)
	}
	// 具体原因必须是「未配置 runtime 环境」：这样一旦有人给 js-demo 补了 Environments，
	// 失败信息会立刻指出是哪一重条件被打开，而不是只报「不是 once」。
	if decision.Reason != benchmark.ReasonNoRuntimeEnv {
		t.Errorf("js-demo 判 once 的原因应为 ReasonNoRuntimeEnv，实际 %q", decision.Reason)
	}
}

// TestJSDemoConfigUnchanged 把 js-demo 的声明**逐字段**钉死。
//
// 为什么用完整字面量而不是「只断言 Environments 为 nil」：设计 F2 要求的是「不动 js-demo」，
// 而「不动」包含 ContextConfig（size/rounds/mode_flag 是 demo 脚本的输入）、BuildSpec
// （SourceDir 是工程根）与 Minimize（指标口径）。只盯 Environments 会漏掉这三处。
func TestJSDemoConfigUnchanged(t *testing.T) {
	got := builtinProgramByID(t, "js-demo")

	want := controlplane.Program{
		ID:            "js-demo",
		Name:          "JavaScript 示例程序（并行求和负载）",
		Language:      "JavaScript",
		AdapterID:     "js-adapter",
		Minimize:      []string{"cpu_seconds", "memory_bytes"},
		Workers:       4,
		WarmupSeconds: 1,
		ProgramType:   "service",
		SourceType:    "source",
		ContextConfig: map[string]interface{}{
			"entry":              "index.js",
			"mode_flag":          "--mode",
			"size":               1000000,
			"workers":            4,
			"uv_threadpool_size": 4,
			"rounds":             5,
		},
		BuildSpec: &adapter.BuildSpec{
			SourceDir:           "examples/js-demo",
			BuildSystem:         "npm",
			BuildCommand:        "npm run build --if-present",
			BuildTimeoutSeconds: 300,
		},
		// 刻意保留 nil：全本机执行 + ResolveEvalMode 判 once 是 js-demo 的既定契约。
		Environments: nil,
	}

	if got.ID != want.ID || got.Name != want.Name || got.Language != want.Language || got.AdapterID != want.AdapterID {
		t.Errorf("js-demo 身份字段被改动: got=%+v want=%+v", got, want)
	}
	if got.Workers != want.Workers || got.WarmupSeconds != want.WarmupSeconds {
		t.Errorf("Workers/WarmupSeconds 被改动: got=%d/%d want=%d/%d",
			got.Workers, got.WarmupSeconds, want.Workers, want.WarmupSeconds)
	}
	if got.ProgramType != want.ProgramType || got.SourceType != want.SourceType {
		t.Errorf("ProgramType/SourceType 被改动: got=%q/%q want=%q/%q",
			got.ProgramType, got.SourceType, want.ProgramType, want.SourceType)
	}
	if strings.Join(got.Minimize, ",") != strings.Join(want.Minimize, ",") {
		t.Errorf("Minimize 被改动: got=%v want=%v", got.Minimize, want.Minimize)
	}
	if diff := diffContextConfig(want.ContextConfig, got.ContextConfig); diff != "" {
		t.Errorf("ContextConfig 被改动: %s", diff)
	}
	if got.Environments != nil {
		t.Errorf("js-demo 的 Environments 必须保持 nil（改成 docker 会连带一批回归），实际 %+v", got.Environments)
	}
	if got.BuildSpec == nil {
		t.Fatal("js-demo 的 BuildSpec 被清空")
	}
	// CorrectnessCheck 是切片，结构体不可直接比较，因此逐字段比（这里只关心这四项）。
	gb, wb := got.BuildSpec, want.BuildSpec
	if gb.SourceDir != wb.SourceDir || gb.BuildSystem != wb.BuildSystem ||
		gb.BuildCommand != wb.BuildCommand || gb.BuildTimeoutSeconds != wb.BuildTimeoutSeconds {
		t.Errorf("BuildSpec 被改动: got=%+v want=%+v", *gb, *wb)
	}
}

// diffContextConfig 比较两份 ContextConfig，返回人类可读的差异（相同返回空串）。
//
// 单独写一个而不是用 reflect.DeepEqual：失败信息要指出**哪个键**变了，
// 否则读日志的人只知道「map 不相等」，还得自己翻代码找。
func diffContextConfig(want, got map[string]interface{}) string {
	var diffs []string
	for k, wv := range want {
		gv, ok := got[k]
		if !ok {
			diffs = append(diffs, "缺少键 "+k)
			continue
		}
		if fmt.Sprint(wv) != fmt.Sprint(gv) {
			diffs = append(diffs, fmt.Sprintf("键 %s: want=%v got=%v", k, wv, gv))
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			diffs = append(diffs, "多出键 "+k)
		}
	}
	return strings.Join(diffs, "; ")
}

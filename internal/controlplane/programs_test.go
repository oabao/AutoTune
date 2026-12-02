package controlplane

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
)

func TestBuiltinProgramsDeclarative(t *testing.T) {
	ps := builtinPrograms()
	if len(ps) != 10 {
		t.Fatalf("期望 10 个内置程序，实际 %d", len(ps))
	}
	byID := map[string]programDef{}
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

func TestProgramMetaFieldDriven(t *testing.T) {
	cases := map[string][2]string{
		"starrocks": {"distributed", "docker"},
		"pulsar":    {"distributed", "docker"},
		"go-demo":   {"service", "binary"},
		"py-demo":   {"service", "binary"},
		"cpp-demo":  {"service", "binary"},
		"java-demo": {"service", "binary"},
	}
	for id, want := range cases {
		pt, st := programMeta(id)
		if pt != want[0] || st != want[1] {
			t.Errorf("programMeta(%s)=%q,%q 期望 %q,%q", id, pt, st, want[0], want[1])
		}
	}
}

func TestContextDeclarativeConsistency(t *testing.T) {
	workDir := t.TempDir()
	demoBin := "/tmp/go-demo"
	r := NewRegistryWithAdapters(workDir, demoBin, nil)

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

	for _, id := range []string{"cpp-demo", "java-demo", "starrocks", "pulsar"} {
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
	reg := NewRegistryWithAdapters("/tmp/rsi-work", "/tmp/rsi-work/go-demo", bootstrap.Builtins())

	want := map[string]struct {
		language  string
		adapterID string
	}{
		"csharp-demo": {"C#", "csharp-adapter"},
		"js-demo":     {"JavaScript", "js-adapter"},
		"rust-demo":   {"Rust", "rust-adapter"},
		"php-demo":    {"PHP", "php-adapter"},
	}

	byID := map[string]Program{}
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
	reg := NewRegistryWithAdapters(workDir, filepath.Join(workDir, "bin", "go-demo"), bootstrap.Builtins())

	for _, def := range builtinPrograms() {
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
	reg := NewRegistryWithAdapters(workDir, filepath.Join(workDir, "bin", "go-demo"), bootstrap.Builtins())

	for _, def := range builtinPrograms() {
		res, resErr := reg.Resolve(def.ID)
		if resErr != nil {
			t.Fatalf("%s 解析接入单元失败: %v", def.ID, resErr)
		}
		if res == nil || res.Primary == nil {
			t.Fatalf("%s 解析结果没有可用 Adapter", def.ID)
		}
		// 领域型程序（starrocks / pulsar）的 AdapterID 指向领域适配器，此时校验 Domain；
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

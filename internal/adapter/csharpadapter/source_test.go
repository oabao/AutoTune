package csharpadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

func TestFunctionsOf_FiltersControlFlowAndKeywords(t *testing.T) {
	funcs := functionsOf(testProgram)
	joined := strings.Join(funcs, ",")
	for _, want := range []string{"Main", "Sum", "Process"} {
		if !strings.Contains(joined, want) {
			t.Errorf("函数列表 %v 缺少 %s", funcs, want)
		}
	}
	for _, unwanted := range []string{"if", "for", "while", "using", "lock"} {
		for _, fn := range funcs {
			if strings.EqualFold(fn, unwanted) {
				t.Errorf("函数列表不应包含控制流关键字 %q: %v", unwanted, funcs)
			}
		}
	}
}

func TestClassesOf(t *testing.T) {
	classes := classesOf(testProgram)
	if len(classes) != 1 || classes[0] != "Program" {
		t.Fatalf("classes = %v, 期望 [Program]", classes)
	}
	// record / struct / interface 也应识别。
	extra := "public record Point(int X, int Y); public struct Vec { } public interface IFoo { }"
	got := classesOf(extra)
	want := []string{"Point", "Vec", "IFoo"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("classesOf = %v, 期望 %v", got, want)
	}
}

func TestHotspotCandidates_HeuristicThenFallback(t *testing.T) {
	got := hotspotCandidates([]string{"Main", "Sum", "Process", "Helper"})
	joined := strings.Join(got, ",")
	if !strings.Contains(joined, "Sum") || !strings.Contains(joined, "Process") {
		t.Fatalf("热点候选应命中 sum/process 关键词，实际 %v", got)
	}
	if strings.Contains(joined, "Helper") {
		t.Fatalf("Helper 不含关键词，不应入选: %v", got)
	}
	// 全部不命中时回退全部函数（上限 10）。
	fallback := hotspotCandidates([]string{"Alpha", "Beta"})
	if len(fallback) != 2 {
		t.Fatalf("回退应返回全部函数，实际 %v", fallback)
	}
	many := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		many = append(many, "FnOnly")
	}
	if got := hotspotCandidates(many); len(got) != 10 {
		t.Fatalf("回退上限应为 10，实际 %d", len(got))
	}
}

func TestParseSource_ReportsFunctionsAndMain(t *testing.T) {
	dir := newTestProject(t)
	a := New()
	res, err := a.ParseSource(&adapter.Context{WorkDir: dir, ProgramID: "demo"})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("ParseSource 失败: %+v %v", res, err)
	}
	if res.Data["file"] != "Program.cs" {
		t.Fatalf("file = %v, 期望 Program.cs", res.Data["file"])
	}
	if res.Data["has_main"] != true {
		t.Fatalf("应识别到入口点，实际 %v", res.Data["has_main"])
	}
	model, ok := res.Data["model"]
	if !ok || model == nil {
		t.Fatalf("应返回统一程序模型: %v", res.Data)
	}
	if engine, _ := res.Data["parse_engine"].(string); engine == "" {
		t.Errorf("应声明解析引擎（regex/ast）: %v", res.Data)
	}
}

func TestParseSource_MissingDir(t *testing.T) {
	a := New()
	res, err := a.ParseSource(&adapter.Context{})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("缺少 work_dir 应失败，实际 %+v", res)
	}
}

func TestResolveSourceFile_ConfigOverride(t *testing.T) {
	dir := newTestProject(t)
	sub := filepath.Join(dir, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("创建子目录失败: %v", err)
	}
	custom := filepath.Join(sub, "Custom.cs")
	if err := os.WriteFile(custom, []byte("class A { static void Run() { } }"), 0o644); err != nil {
		t.Fatalf("写入自定义源码失败: %v", err)
	}
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{cfgKeySourceFile: "src/Custom.cs"}}
	got, err := resolveSourceFile(ctx)
	if err != nil {
		t.Fatalf("解析源码路径失败: %v", err)
	}
	if got != custom {
		t.Fatalf("resolveSourceFile = %q, 期望 %q", got, custom)
	}
	// 指定不存在的文件应报错。
	ctx.Configuration[cfgKeySourceFile] = "nope.cs"
	if _, err := resolveSourceFile(ctx); err == nil {
		t.Fatalf("不存在的源文件应报错")
	}
}

func TestApplyPatch_FunctionLevelThenRestore(t *testing.T) {
	dir := newTestProject(t)
	path := filepath.Join(dir, "Program.cs")
	orig, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取原始源码失败: %v", err)
	}
	defer func() { _ = os.WriteFile(path, orig, 0o644) }()

	a := New()
	ctx := &adapter.Context{WorkDir: dir}
	// 把 Sum 换成闭式解（返回值一致），替换后仍应能解析出 Sum。
	newCode := "public static long Sum(int n)\n        {\n            return (long)n * (n - 1) / 2;\n        }"
	res, err := a.ApplyPatch(ctx, map[string]interface{}{"function": "Sum", "code": newCode})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("ApplyPatch 失败: %+v %v", res, err)
	}
	after, _ := os.ReadFile(path)
	if !strings.Contains(string(after), "n * (n - 1) / 2") {
		t.Fatalf("源码未写入新实现:\n%s", after)
	}
	funcs := functionsOf(string(after))
	if !strings.Contains(strings.Join(funcs, ","), "Sum") {
		t.Fatalf("替换后应仍能解析出 Sum: %v", funcs)
	}
}

func TestApplyPatch_ContentAndInvalid(t *testing.T) {
	dir := newTestProject(t)
	path := filepath.Join(dir, "Program.cs")
	orig, _ := os.ReadFile(path)
	defer func() { _ = os.WriteFile(path, orig, 0o644) }()

	a := New()
	ctx := &adapter.Context{WorkDir: dir}
	if res, err := a.ApplyPatch(ctx, map[string]interface{}{"content": "class X { }"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("内容级 Patch 应成功: %+v %v", res, err)
	}
	if b, _ := os.ReadFile(path); strings.TrimSpace(string(b)) != "class X { }" {
		t.Fatalf("文件未被整体覆盖: %q", b)
	}
	// 参数不全必须被拒绝。
	res, err := a.ApplyPatch(ctx, map[string]interface{}{"function": "Sum"})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("缺少 code 应失败，实际 %+v", res)
	}
	// 不存在的函数必须报错而不是静默成功。
	res, err = a.ApplyPatch(ctx, map[string]interface{}{"function": "NotExist", "code": "void NotExist() { }"})
	if err != nil || res.Status != adapter.StatusFailed {
		t.Fatalf("不存在的函数应失败: %+v %v", res, err)
	}
}

func TestLocateHotspots_UsesHeuristic(t *testing.T) {
	dir := newTestProject(t)
	a := New()
	res, err := a.LocateHotspots(&adapter.Context{WorkDir: dir})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("LocateHotspots 失败: %+v %v", res, err)
	}
	hotspots, _ := res.Data["hotspots"].([]string)
	if len(hotspots) == 0 {
		t.Fatalf("热点不应为空")
	}
	if res.Data["method"] != "naming_heuristic" {
		t.Fatalf("应声明降级策略，实际 %v", res.Data["method"])
	}
}

func TestAnalyzeSource(t *testing.T) {
	a := New()
	res, err := a.AnalyzeSource(&adapter.Context{WorkDir: newTestProject(t)})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("AnalyzeSource 失败: %+v %v", res, err)
	}
	if res.Data["lines"] == nil {
		t.Fatalf("应返回行数: %v", res.Data)
	}
}

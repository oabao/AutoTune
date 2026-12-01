package rustadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

func TestFunctionsOf_FiltersKeywords(t *testing.T) {
	funcs := functionsOf(testMainRs)
	joined := strings.Join(funcs, ",")
	for _, want := range []string{"new", "sum", "compute_parallel", "main"} {
		if !strings.Contains(joined, want) {
			t.Errorf("函数列表 %v 缺少 %s", funcs, want)
		}
	}
	for _, unwanted := range []string{"if", "for", "while", "match", "impl"} {
		for _, fn := range funcs {
			if strings.EqualFold(fn, unwanted) {
				t.Errorf("函数列表不应包含关键字 %q: %v", unwanted, funcs)
			}
		}
	}
}

func TestFunctionsOf_HandlesRustModifiers(t *testing.T) {
	src := `pub async fn fetch_all(items: Vec<u32>) -> u32 { 0 }
pub(crate) const fn limit() -> u32 { 1 }
unsafe fn raw_ptr() {}
fn generic_fn<T: Copy>(value: T) -> T { value }
`
	funcs := functionsOf(src)
	joined := strings.Join(funcs, ",")
	for _, want := range []string{"fetch_all", "limit", "raw_ptr", "generic_fn"} {
		if !strings.Contains(joined, want) {
			t.Errorf("函数列表 %v 缺少 %s（修饰符/pub(crate)/泛型应可识别）", funcs, want)
		}
	}
}

func TestTypesOf(t *testing.T) {
	types := typesOf(testMainRs)
	if len(types) != 1 || types[0] != "Counter" {
		t.Fatalf("typesOf = %v, 期望 [Counter]", types)
	}
	extra := "pub struct Point { x: i32 } enum Kind { A, B } trait Meta {} union Raw { a: u32 }"
	got := typesOf(extra)
	want := []string{"Point", "Kind", "Meta", "Raw"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("typesOf = %v, 期望 %v", got, want)
	}
}

func TestHotspotCandidates_HeuristicThenFallback(t *testing.T) {
	got := hotspotCandidates([]string{"main", "sum", "compute_parallel", "helper"})
	joined := strings.Join(got, ",")
	if !strings.Contains(joined, "sum") || !strings.Contains(joined, "compute_parallel") {
		t.Fatalf("热点候选应命中 sum/compute 关键词，实际 %v", got)
	}
	if strings.Contains(joined, "helper") {
		t.Fatalf("helper 不含关键词，不应入选: %v", got)
	}
	// 无关键词命中时回退全部函数（最多 10 个）。
	fallback := hotspotCandidates([]string{"aaa", "bbb"})
	if len(fallback) != 2 {
		t.Fatalf("回退应返回全部函数，实际 %v", fallback)
	}
	many := make([]string, 0, 20)
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		many = append(many, "fn"+name)
	}
	if got := hotspotCandidates(many); len(got) != 10 {
		t.Fatalf("回退上限应为 10，实际 %d", len(got))
	}
}

func TestResolveSourceFile_PrefersSrcMain(t *testing.T) {
	dir := newTestRustProject(t)
	got, err := resolveSourceFile(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("resolveSourceFile 失败: %v", err)
	}
	want := filepath.Join(dir, "src", "main.rs")
	if got != want {
		t.Errorf("resolveSourceFile = %q, 期望 %q", got, want)
	}
}

func TestResolveSourceFile_HonorsExplicitConfig(t *testing.T) {
	dir := newTestRustProject(t)
	if err := os.MkdirAll(filepath.Join(dir, "src", "lib"), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	custom := filepath.Join(dir, "src", "lib", "mod.rs")
	if err := os.WriteFile(custom, []byte("pub fn work() {}\n"), 0o644); err != nil {
		t.Fatalf("写入源码失败: %v", err)
	}
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{cfgKeySourceFile: filepath.Join("src", "lib", "mod.rs")},
	}
	got, err := resolveSourceFile(ctx)
	if err != nil {
		t.Fatalf("resolveSourceFile 失败: %v", err)
	}
	if got != custom {
		t.Errorf("应使用显式配置的源码文件，实际 %q", got)
	}
	// 配置了不存在的文件应报错，而不是静默回退（避免改错文件）。
	bad := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{cfgKeySourceFile: "src/nope.rs"},
	}
	if _, err := resolveSourceFile(bad); err == nil {
		t.Errorf("不存在的 source_file 应报错")
	}
}

func TestParseSource_ReportsStructure(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	res, err := a.ParseSource(&adapter.Context{WorkDir: dir, ProgramID: "demo"})
	if err != nil {
		t.Fatalf("ParseSource 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("ParseSource 失败: %+v", res)
	}
	if got := res.Data["file"]; got != filepath.Join("src", "main.rs") {
		t.Errorf("file = %v", got)
	}
	if got := res.Data["has_main"]; got != true {
		t.Errorf("has_main = %v, 期望 true", got)
	}
	if got, ok := res.Data["source"].(string); !ok || !strings.Contains(got, "fn main") {
		t.Errorf("应返回完整源码")
	}
	if _, ok := res.Data["parse_engine"]; !ok {
		t.Errorf("应返回 parse_engine")
	}
}

func TestAnalyzeSource_DropsSourceBody(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	res, err := a.AnalyzeSource(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("AnalyzeSource 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("AnalyzeSource 失败: %+v", res)
	}
	if _, ok := res.Data["source"]; ok {
		t.Errorf("AnalyzeSource 不应返回完整源码（避免响应过大）")
	}
	if funcs, _ := res.Data["functions"].([]string); len(funcs) == 0 {
		t.Errorf("应返回函数列表")
	}
}

func TestLocateHotspots_ReturnsCandidates(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	res, err := a.LocateHotspots(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("LocateHotspots 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("LocateHotspots 失败: %+v", res)
	}
	hotspots, _ := res.Data["hotspots"].([]string)
	if len(hotspots) == 0 {
		t.Fatalf("应返回热点候选，实际 %v", res.Data)
	}
	if got := res.Data["method"]; got != "naming_heuristic" {
		t.Errorf("method = %v, 期望 naming_heuristic", got)
	}
}

func TestApplyPatch_ReplacesFunctionBody(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	newCode := `fn compute_parallel(n: u64) -> u64 {
    (0..n).fold(0u64, |acc, x| acc + x * 2)
}`
	res, err := a.ApplyPatch(&adapter.Context{WorkDir: dir},
		map[string]interface{}{"function": "compute_parallel", "code": newCode})
	if err != nil {
		t.Fatalf("ApplyPatch 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("ApplyPatch 失败: %+v", res)
	}
	content, err := os.ReadFile(filepath.Join(dir, "src", "main.rs"))
	if err != nil {
		t.Fatalf("读取源码失败: %v", err)
	}
	if !strings.Contains(string(content), "fold(0u64") {
		t.Errorf("函数未被替换：\n%s", content)
	}
	// 替换后仍需保留其他函数。
	if !strings.Contains(string(content), "fn main()") {
		t.Errorf("其他函数被误删：\n%s", content)
	}
}

func TestApplyPatch_ContentOverwritesFile(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	content := "fn main() { println!(\"hi\"); }\n"
	res, err := a.ApplyPatch(&adapter.Context{WorkDir: dir},
		map[string]interface{}{"content": content})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("文件级覆盖失败: %+v err=%v", res, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "src", "main.rs"))
	if err != nil {
		t.Fatalf("读取源码失败: %v", err)
	}
	if string(got) != content {
		t.Errorf("文件内容未覆盖，实际 %q", got)
	}
}

func TestApplyPatch_RejectsIncompletePatch(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	res, err := a.ApplyPatch(&adapter.Context{WorkDir: dir}, map[string]interface{}{"function": "sum"})
	if err != nil {
		t.Fatalf("不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("缺少 code 应失败，实际 %+v", res)
	}
	// 不存在的函数应报错且不改文件。
	res, err = a.ApplyPatch(&adapter.Context{WorkDir: dir},
		map[string]interface{}{"function": "no_such_fn", "code": "fn no_such_fn() {}"})
	if err != nil || res.Status != adapter.StatusFailed {
		t.Fatalf("不存在的函数应失败，实际 %+v err=%v", res, err)
	}
}

func TestRustEntryPointRe(t *testing.T) {
	cases := map[string]bool{
		"fn main() {":                        true,
		"pub fn main() {":                    true,
		"    async fn main() {":              true,
		"fn main_helper() {":                 false,
		"// fn main() in a comment":          false,
		"fn async_main() {":                  false,
		"unsafe fn main() {":                 true,
		"pub(crate) fn main() {":             false, // pub(crate) 不在支持列表内（诚实降级）
		"fn main() -> std::io::Result<()> {": true,
	}
	for src, want := range cases {
		if got := rustEntryPointRe.MatchString(src); got != want {
			t.Errorf("rustEntryPointRe(%q) = %v, 期望 %v", src, got, want)
		}
	}
}

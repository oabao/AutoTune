package codeindex_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter/sourceutil"
	"rsi-platform/internal/codeindex"
)

// 本文件验证索引构建：跨文件符号、跨文件调用关系、反向索引、目录/大文件排除。

// cppProject 是一个最小的多文件 C++ 假项目（跨文件调用 main -> compact_room -> helper）。
var cppProject = map[string]string{
	"include/a.h": `#ifndef A_H
#define A_H

struct Room {
    int id;
};

int helper(int v);
int compact_room(int x);

#endif
`,
	"src/compact.cpp": `#include "a.h"

int helper(int v) {
    return v + 1;
}

int compact_room(int x) {
    // 注释里的 helper() 不应该被当成额外调用
    return helper(x) * 2;
}
`,
	"src/main.cpp": `#include "a.h"

int main() {
    return compact_room(helper(2));
}
`,
	// 以下三个文件都必须被排除/跳过。
	"build/generated.cpp": `int junk_build(int a) { return a; }`,
	"third_party/lib.cpp": `int junk_vendor(int a) { return a; }`,
	"src/huge.cpp": "// " + strings.Repeat("padding padding padding padding\n", 30) +
		"int junk_huge(int a) { return a; }",
	"src/readme.md": "# not source",
}

// writeProject 把内存中的假项目落到 t.TempDir()，返回根目录。
func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("创建目录失败 %s: %v", rel, err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("写入文件失败 %s: %v", rel, err)
		}
	}
	return root
}

// buildCpp 用受限的文件大小上限构建 C++ 索引（让 huge.cpp 触发 too_large）。
func buildCpp(t *testing.T) (*codeindex.Index, string) {
	t.Helper()
	root := writeProject(t, cppProject)
	idx, err := codeindex.Build(root, sourceutil.CppLang, codeindex.BuildOptions{MaxFileSizeBytes: 400})
	if err != nil {
		t.Fatalf("建立索引失败: %v", err)
	}
	return idx, root
}

// symbolsNamed 返回索引中所有指定名字的符号。
func symbolsNamed(idx *codeindex.Index, name string) []codeindex.Symbol {
	return idx.Symbols[name]
}

// callsContain 判断符号的 Calls 是否包含目标名。
func callsContains(sym codeindex.Symbol, name string) bool {
	for _, c := range sym.Calls {
		if c == name {
			return true
		}
	}
	return false
}

// calledByContains 判断符号的 CalledBy 是否包含目标名。
func calledByContains(sym codeindex.Symbol, name string) bool {
	for _, c := range sym.CalledBy {
		if c == name {
			return true
		}
	}
	return false
}

func TestBuild_CrossFileSymbols(t *testing.T) {
	idx, _ := buildCpp(t)

	if idx.FileCount != 3 {
		t.Fatalf("应只索引 3 个文件（a.h/compact.cpp/main.cpp），实际 %d: %v", idx.FileCount, idx.Files)
	}
	for _, f := range idx.Files {
		if strings.HasPrefix(f, "build/") || strings.HasPrefix(f, "third_party/") {
			t.Errorf("排除目录失效，索引里出现了 %s", f)
		}
		if strings.HasSuffix(f, "huge.cpp") {
			t.Errorf("超大文件应被跳过，索引里出现了 %s", f)
		}
		if !strings.HasSuffix(f, ".h") && !strings.HasSuffix(f, ".cpp") {
			t.Errorf("非目标扩展名不应进入索引: %s", f)
		}
	}

	// 类符号 + 跨文件函数符号。
	rooms := symbolsNamed(idx, "Room")
	if len(rooms) != 1 || rooms[0].Kind != codeindex.KindStruct {
		t.Fatalf("应识别 1 个 struct Room，实际 %+v", rooms)
	}
	if rooms[0].File != "include/a.h" {
		t.Errorf("Room 应位于 include/a.h，实际 %s", rooms[0].File)
	}
	for _, name := range []string{"helper", "compact_room", "main"} {
		if len(symbolsNamed(idx, name)) != 1 {
			t.Fatalf("应识别符号 %s，实际 %+v", name, symbolsNamed(idx, name))
		}
	}
	if idx.SymbolCount < 4 {
		t.Errorf("符号数应 >= 4，实际 %d", idx.SymbolCount)
	}
	if idx.SkipReasons["too_large"] != 1 {
		t.Errorf("应记录 1 个超大文件跳过，实际 %v", idx.SkipReasons)
	}
	if idx.SkipReasons["excluded_dir"] < 2 {
		t.Errorf("应记录 build/ 与 third_party/ 两个目录跳过，实际 %v", idx.SkipReasons)
	}
}

func TestBuild_CrossFileCallGraph(t *testing.T) {
	idx, _ := buildCpp(t)

	mainSym := symbolsNamed(idx, "main")[0]
	// 关键断言：main 在 main.cpp 里调用 compact_room/helper，两者定义在 compact.cpp。
	if !callsContains(mainSym, "compact_room") {
		t.Fatalf("跨文件调用丢失：main.Calls 应含 compact_room，实际 %v", mainSym.Calls)
	}
	if !callsContains(mainSym, "helper") {
		t.Fatalf("跨文件调用丢失：main.Calls 应含 helper，实际 %v", mainSym.Calls)
	}

	compactSym := symbolsNamed(idx, "compact_room")[0]
	if !callsContains(compactSym, "helper") {
		t.Fatalf("compact_room 应调用 helper，实际 %v", compactSym.Calls)
	}
	if compactSym.File != "src/compact.cpp" {
		t.Errorf("compact_room 应位于 src/compact.cpp，实际 %s", compactSym.File)
	}
	if compactSym.LineStart < 1 || compactSym.LineEnd < compactSym.LineStart {
		t.Errorf("compact_room 行号异常: %d-%d", compactSym.LineStart, compactSym.LineEnd)
	}

	// 反向索引：谁调用了 helper。
	helperSym := symbolsNamed(idx, "helper")[0]
	if !calledByContains(helperSym, "main") {
		t.Fatalf("反向索引丢失：helper.CalledBy 应含 main，实际 %v", helperSym.CalledBy)
	}
	if !calledByContains(helperSym, "compact_room") {
		t.Fatalf("反向索引丢失：helper.CalledBy 应含 compact_room，实际 %v", helperSym.CalledBy)
	}

	// 反向索引：谁调用了 compact_room。
	if !calledByContains(compactSym, "main") {
		t.Fatalf("反向索引丢失：compact_room.CalledBy 应含 main，实际 %v", compactSym.CalledBy)
	}

	// 注释里的 "helper()" 不应产生额外调用（CallS 已去重，这里校验候选解析不引入噪声）。
	if len(compactSym.Calls) != 1 {
		t.Errorf("compact_room 应只有 1 个调用目标（helper），实际 %v", compactSym.Calls)
	}
}

func TestBuild_GoCrossFileCallGraph(t *testing.T) {
	root := writeProject(t, map[string]string{
		"pkg/compute.go": `package demo

func Compute(n int) int {
	return helper(n) + 1
}
`,
		"pkg/helper.go": `package demo

func helper(n int) int {
	return n * 2
}
`,
		"pkg/run.go": `package demo

func Run() int {
	return Compute(3)
}
`,
	})
	idx, err := codeindex.Build(root, sourceutil.GoLang, codeindex.BuildOptions{})
	if err != nil {
		t.Fatalf("建立索引失败: %v", err)
	}
	if idx.FileCount != 3 {
		t.Fatalf("应索引 3 个 go 文件，实际 %d: %v", idx.FileCount, idx.Files)
	}
	compute := symbolsNamed(idx, "Compute")
	if len(compute) != 1 {
		t.Fatalf("应识别 Compute，实际 %+v", compute)
	}
	if !callsContains(compute[0], "helper") {
		t.Fatalf("go 跨文件调用丢失：Compute.Calls 应含 helper，实际 %v", compute[0].Calls)
	}
	helper := symbolsNamed(idx, "helper")
	if len(helper) != 1 || !calledByContains(helper[0], "Compute") {
		t.Fatalf("go 反向索引丢失：helper.CalledBy 应含 Compute，实际 %+v", helper)
	}
	run := symbolsNamed(idx, "Run")
	if len(run) != 1 || !callsContains(run[0], "Compute") {
		t.Fatalf("Run 应调用 Compute，实际 %+v", run)
	}
}

func TestBuild_MaxFilesProtection(t *testing.T) {
	root := writeProject(t, map[string]string{
		"a.go": "package demo\n\nfunc A() int { return 1 }\n",
		"b.go": "package demo\n\nfunc B() int { return 2 }\n",
		"c.go": "package demo\n\nfunc C() int { return 3 }\n",
	})
	idx, err := codeindex.Build(root, sourceutil.GoLang, codeindex.BuildOptions{MaxFiles: 2})
	if err != nil {
		t.Fatalf("建立索引失败: %v", err)
	}
	if idx.FileCount != 2 {
		t.Fatalf("MaxFiles=2 应只索引 2 个文件，实际 %d: %v", idx.FileCount, idx.Files)
	}
	if idx.SkipReasons["max_files"] != 1 {
		t.Errorf("应记录 max_files 跳过，实际 %v", idx.SkipReasons)
	}
}

func TestBuild_BadRoot(t *testing.T) {
	if _, err := codeindex.Build(filepath.Join(t.TempDir(), "missing"), sourceutil.GoLang, codeindex.BuildOptions{}); err == nil {
		t.Fatal("不存在的目录应返回错误")
	}
	if _, err := codeindex.Build(t.TempDir(), sourceutil.Language{}, codeindex.BuildOptions{}); err == nil {
		t.Fatal("未指定语言应返回错误")
	}
}

func TestDetectLanguage(t *testing.T) {
	root := writeProject(t, map[string]string{
		"a.cpp":          "int a() { return 1; }",
		"b.cpp":          "int b() { return 2; }",
		"c.h":            "int c();",
		"d.go":           "package demo\n",
		"build/skip.cpp": "int x() { return 0; }",
	})
	name, ok := codeindex.DetectLanguage(root, codeindex.BuildOptions{})
	if !ok || name != "cpp" {
		t.Fatalf("应推断为 cpp，实际 name=%q ok=%t", name, ok)
	}
}

func TestLanguageHelpers(t *testing.T) {
	cases := map[string]string{
		"cpp": "cpp", "c++": "cpp", "C": "cpp", "hpp": "cpp",
		"go": "go", "golang": "go",
		"python": "python", "py": "python",
		"java": "java",
	}
	for in, want := range cases {
		if _, got, ok := codeindex.LanguageByName(in); !ok || got != want {
			t.Errorf("LanguageByName(%q) = %q/%t，期望 %q", in, got, ok, want)
		}
	}
	if _, _, ok := codeindex.LanguageByName("cobol"); ok {
		t.Error("未支持的语言应返回 ok=false")
	}
	for file, want := range map[string]string{
		"a/b.cpp": "cpp", "a/b.h": "cpp", "a/b.go": "go", "a/b.py": "python", "a/b.java": "java",
	} {
		if _, got, ok := codeindex.LanguageForFile(file); !ok || got != want {
			t.Errorf("LanguageForFile(%q) = %q/%t，期望 %q", file, got, ok, want)
		}
	}
	if len(codeindex.DefaultExtensions("cpp")) == 0 || len(codeindex.DefaultExtensions("unknown")) != 0 {
		t.Error("DefaultExtensions 行为不符合预期")
	}
}

func TestNewFromSymbols_JSONRoundTrip(t *testing.T) {
	idx := codeindex.NewFromSymbols("/tmp/x", []codeindex.Symbol{
		{Name: "caller", File: "a.cpp", LineStart: 1, LineEnd: 3, Kind: codeindex.KindFunction, Calls: []string{"callee"}},
		{Name: "callee", File: "b.cpp", LineStart: 1, LineEnd: 3, Kind: codeindex.KindFunction},
	})
	if idx.SymbolCount != 2 {
		t.Fatalf("应有 2 个符号，实际 %d", idx.SymbolCount)
	}
	callee := idx.Symbols["callee"]
	if len(callee) != 1 || !calledByContains(callee[0], "caller") {
		t.Fatalf("NewFromSymbols 应重算 CalledBy，实际 %+v", callee)
	}

	// 模拟 JSON 反序列化：内部索引为空，ensureReady 应能按需重建。
	var restored codeindex.Index
	blob := mustMarshal(t, idx)
	if err := mustUnmarshal(blob, &restored); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	got := restored.Search(codeindex.Query{Name: "callee"})
	if len(got) != 1 {
		t.Fatalf("反序列化后检索失败，实际 %+v", got)
	}
	if callers := restored.CallersOf("callee"); len(callers) != 1 || callers[0].Name != "caller" {
		t.Fatalf("反序列化后反向索引失败，实际 %+v", callers)
	}
}

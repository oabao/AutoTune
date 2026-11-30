package sourceutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseModel_GoFunctionsAndCalls(t *testing.T) {
	src := `package main

import (
    "fmt"
    "sync"
)

func helper(n int) int { return n * 2 }

func parallelSum(size int) int {
    total := 0
    for i := 0; i < size; i++ {
        total += helper(i)
    }
    return total
}

func main() {
    fmt.Println(parallelSum(10))
}
`
	m := ParseModel(src, GoLang, "go-demo", "main.go")
	if len(m.Modules) != 1 {
		t.Fatalf("应有 1 个模块，got %d", len(m.Modules))
	}
	fns := m.Modules[0].Functions
	if len(fns) != 3 {
		t.Fatalf("应有 3 个函数（helper/parallelSum/main），got %d", len(fns))
	}
	byName := map[string]Function{}
	for _, f := range fns {
		byName[f.Name] = f
	}
	if byName["parallelSum"].LineStart <= 0 || byName["parallelSum"].LineEnd < byName["parallelSum"].LineStart {
		t.Fatalf("parallelSum 行号异常: %d-%d", byName["parallelSum"].LineStart, byName["parallelSum"].LineEnd)
	}
	// parallelSum 调用了 helper。
	if !contains(byName["parallelSum"].Calls, "helper") {
		t.Fatalf("parallelSum 应调用 helper，got %v", byName["parallelSum"].Calls)
	}
	// 依赖：fmt / sync。
	deps := map[string]bool{}
	for _, d := range m.Dependencies {
		deps[d.Name] = true
	}
	if !deps["fmt"] || !deps["sync"] {
		t.Fatalf("依赖应含 fmt/sync，got %v", m.Dependencies)
	}
}

func TestParseModel_CppIncludesAndCalls(t *testing.T) {
	src := `#include <cstdio>
#include <vector>

long sum(int n) {
    long total = 0;
    for (int i = 0; i < n; i++) total += i;
    return total;
}

int main() {
    printf("%ld\n", sum(100));
    return 0;
}
`
	m := ParseModel(src, CppLang, "cpp-demo", "main.cpp")
	fns := m.Modules[0].Functions
	if len(fns) < 2 {
		t.Fatalf("C++ 应至少发现 sum/main，got %d", len(fns))
	}
	byName := map[string]Function{}
	for _, f := range fns {
		byName[f.Name] = f
	}
	if !contains(byName["main"].Calls, "sum") {
		t.Fatalf("main 应调用 sum，got %v", byName["main"].Calls)
	}
	deps := depNames(m.Dependencies)
	if !contains(deps, "cstdio") || !contains(deps, "vector") {
		t.Fatalf("依赖应含 cstdio/vector，got %v", deps)
	}
}

func TestParseModel_JavaImports(t *testing.T) {
	src := `import java.util.List;
import java.util.ArrayList;

public class Main {
    public static long sum(int n) {
        long total = 0;
        for (int i = 0; i < n; i++) total += i;
        return total;
    }
    public static void main(String[] args) {
        System.out.println(sum(100));
    }
}
`
	m := ParseModel(src, JavaLang, "java-demo", "Main.java")
	deps := depNames(m.Dependencies)
	if !contains(deps, "java.util.List") || !contains(deps, "java.util.ArrayList") {
		t.Fatalf("依赖应含 java.util.List/ArrayList，got %v", deps)
	}
	byName := map[string]Function{}
	for _, f := range m.Modules[0].Functions {
		byName[f.Name] = f
	}
	if !contains(byName["main"].Calls, "sum") {
		t.Fatalf("main 应调用 sum，got %v", byName["main"].Calls)
	}
}

func TestParseModel_PythonIndentAndImports(t *testing.T) {
	src := `import argparse
import json

def parallel_sum(size):
    total = 0
    for i in range(size):
        total += i
    return total

def main():
    r = parallel_sum(100)
    return r
`
	m := ParseModel(src, PythonLang, "py-demo", "sum.py")
	fns := m.Modules[0].Functions
	if len(fns) < 2 {
		t.Fatalf("Python 应至少发现 parallel_sum/main，got %d", len(fns))
	}
	byName := map[string]Function{}
	for _, f := range fns {
		byName[f.Name] = f
	}
	if byName["parallel_sum"].LineStart <= 0 {
		t.Fatalf("parallel_sum 行号异常")
	}
	if !contains(byName["main"].Calls, "parallel_sum") {
		t.Fatalf("main 应调用 parallel_sum，got %v", byName["main"].Calls)
	}
	deps := depNames(m.Dependencies)
	if !contains(deps, "argparse") || !contains(deps, "json") {
		t.Fatalf("依赖应含 argparse/json，got %v", deps)
	}
}

func TestParseModel_ControlFlowNotCountedAsFunction(t *testing.T) {
	src := `int main() {
    if (x > 0) { for (int i=0;i<3;i++){} while(0){} }
    return 0;
}
`
	fns := parseFunctions(src, CppLang, "main.cpp")
	for _, f := range fns {
		if f.Name == "if" || f.Name == "for" || f.Name == "while" {
			t.Fatalf("控制流关键字不应被识别为函数：%q", f.Name)
		}
	}
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func depNames(deps []Dependency) []string {
	out := make([]string, 0, len(deps))
	for _, d := range deps {
		out = append(out, d.Name)
	}
	return out
}

func TestSliceContext_HotspotAndCalls(t *testing.T) {
	src := `package main

func helper(n int) int { return n * 2 }

func parallelSum(size int) int {
    total := 0
    for i := 0; i < size; i++ {
        total += helper(i)
    }
    return total
}

func unrelated() int { return 1 }
`
	model := ParseModel(src, GoLang, "go-demo", "main.go")
	got := SliceContext(src, model, []string{"main.parallelSum"})
	// 应包含热点函数 parallelSum 及其调用的 helper。
	if !strings.Contains(got, "parallelSum") {
		t.Fatalf("应包含 parallelSum，got:\n%s", got)
	}
	if !strings.Contains(got, "helper") {
		t.Fatalf("应包含被调用的 helper，got:\n%s", got)
	}
	// 不应包含无关函数 unrelated（精准切片，非整文件）。
	if strings.Contains(got, "unrelated") {
		t.Fatalf("不应包含无关函数 unrelated，got:\n%s", got)
	}
}

func TestSliceContext_EmptyHotspotFallsBack(t *testing.T) {
	src := "package main\n\nfunc f() int { return 1 }\n"
	model := ParseModel(src, GoLang, "go-demo", "main.go")
	got := SliceContext(src, model, nil)
	if got != "" {
		t.Fatalf("无热点时切片应为空，got %q", got)
	}
}

func TestParseModel_CommentNotPollutingFunctions(t *testing.T) {
	// 注释里的 "O(n)"、字符串里的 "sum(1)" 都不应被误判为函数。
	src := `// 热点是 sum 的 O(n) 循环，可用闭式解优化为 O(1)。
static long sum(int n) {
    printf("sum(%d) 不应该是函数\n", n);
    return (long)n * (n - 1) / 2;
}

int main() {
    return sum(100);
}
`
	fns := parseFunctions(src, CppLang, "main.cpp")
	names := map[string]bool{}
	for _, f := range fns {
		names[f.Name] = true
	}
	if names["O"] {
		t.Fatalf("注释里的 O(n) 不应被识别为函数：%v", names)
	}
	if !names["sum"] || !names["main"] {
		t.Fatalf("应识别 sum/main，got %v", names)
	}
}

func TestCreateWorktree_CopiesFileAndGoMod(t *testing.T) {
	dir := t.TempDir()
	rel := "examples/go-demo/main.go"
	content := "package main\n\nfunc main() {}\n"
	if err := os.MkdirAll(filepath.Join(dir, "examples/go-demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	root, cleanup, err := CreateWorktree(dir, rel)
	if err != nil {
		t.Fatalf("CreateWorktree 失败: %v", err)
	}
	defer cleanup()

	got, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil || string(got) != content {
		t.Fatalf("worktree 源文件应一致，err=%v got=%q", err, got)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("worktree 应含 go.mod: %v", err)
	}
	// 原文件不受影响。
	orig, _ := os.ReadFile(filepath.Join(dir, rel))
	if string(orig) != content {
		t.Fatalf("原文件不应被改动")
	}
}

package sourceutil

import (
	"strings"
	"testing"
)

func TestListFunctions_Go(t *testing.T) {
	src := "package main\nfunc main() {}\nfunc parallelSum(size, workers int) int64 { return 0 }\n"
	got := ListFunctions(src, GoLang)
	want := []string{"main", "parallelSum"}
	if len(got) != len(want) {
		t.Fatalf("ListFunctions = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ListFunctions[%d] = %s, want %s", i, got[i], want[i])
		}
	}
}

func TestListFunctions_Python(t *testing.T) {
	src := "def foo():\n    pass\n\ndef bar(x):\n    return x\n"
	got := ListFunctions(src, PythonLang)
	want := []string{"foo", "bar"}
	if len(got) != len(want) {
		t.Fatalf("ListFunctions(python) = %v, want %v", got, want)
	}
}

func TestReplaceFunction_GoBrace(t *testing.T) {
	src := `package main

func parallelSum(size, workers int) int64 {
	// 注释 {
	s := "字符串 { }"
	if size > 0 {
		return int64(size)
	}
	return 0
}

func next() {}
`
	newCode := "func parallelSum(size, workers int) int64 {\n\treturn int64(size)\n}"
	got, err := ReplaceFunction(src, "parallelSum", newCode, GoLang)
	if err != nil {
		t.Fatalf("ReplaceFunction 失败: %v", err)
	}
	if strings.Count(got, "func parallelSum") != 1 {
		t.Fatalf("替换后应只剩一个 parallelSum")
	}
	if !strings.Contains(got, "func next() {}") {
		t.Fatalf("应保留后续函数 next")
	}
	if strings.Contains(got, "字符串 { }") {
		t.Fatalf("应删除旧函数体")
	}
}

func TestReplaceFunction_PythonIndent(t *testing.T) {
	src := `def foo():
    x = 1
    return x


def bar():
    return 2
`
	newCode := "def foo():\n    return 99"
	got, err := ReplaceFunction(src, "foo", newCode, PythonLang)
	if err != nil {
		t.Fatalf("ReplaceFunction(python) 失败: %v", err)
	}
	if !strings.Contains(got, "def bar():") {
		t.Fatalf("应保留后续函数 bar，got:\n%s", got)
	}
	if strings.Contains(got, "x = 1") {
		t.Fatalf("应删除 foo 旧函数体，got:\n%s", got)
	}
	if !strings.Contains(got, "return 99") {
		t.Fatalf("应包含新函数体，got:\n%s", got)
	}
}

func TestReplaceFunction_NotFound(t *testing.T) {
	if _, err := ReplaceFunction("func a() {}", "missing", "func missing() {}", GoLang); err == nil {
		t.Fatal("未找到函数应报错")
	}
	if _, err := ReplaceFunction("def a():\n    pass\n", "missing", "def missing(): pass", PythonLang); err == nil {
		t.Fatal("未找到函数应报错(python)")
	}
}

func TestParsePprofTop(t *testing.T) {
	out := `File: go-demo
Type: cpu
Showing nodes accounting for 1.23s, 89.5% of 1.37s total
      flat  flat%   sum%        cum   cum%
     0.56s 40.88% 40.88%      0.56s 40.88%  main.parallelSum
     0.31s 22.63% 63.50%      0.31s 22.63%  main.runOnce
     0.10s  7.30% 70.80%      0.10s  7.30%  runtime.mallocgc
`
	got := ParsePprofTop(out, "main.")
	if len(got) != 2 || got[0] != "main.parallelSum" || got[1] != "main.runOnce" {
		t.Fatalf("ParsePprofTop(main.) = %v", got)
	}
	all := ParsePprofTop(out, "")
	if len(all) != 3 {
		t.Fatalf("ParsePprofTop(全部) 应返回 3 个，got %v", all)
	}
}

func TestReplaceFunction_CppDistinguishesDefinitionFromCall(t *testing.T) {
	src := `#include <cstdio>

long sum(int n) {
    long total = 0;
    for (int i = 0; i < n; i++) total += i;
    return total;
}

int main() {
    printf("%ld\n", sum(100));  // 这是调用，不应被替换
    return 0;
}
`
	newCode := "long sum(int n) {\n    return (long)n * (n - 1) / 2;\n}"
	got, err := ReplaceFunction(src, "sum", newCode, CppLang)
	if err != nil {
		t.Fatalf("C++ ReplaceFunction 失败: %v", err)
	}
	if !strings.Contains(got, "return (long)n * (n - 1) / 2") {
		t.Fatalf("应包含新函数体")
	}
	if !strings.Contains(got, "sum(100)") {
		t.Fatalf("调用 sum(100) 应被保留")
	}
	if strings.Contains(got, "long total = 0") {
		t.Fatalf("旧函数体应被删除")
	}
}

func TestReplaceFunction_JavaDistinguishesDefinitionFromCall(t *testing.T) {
	src := `public class Main {
    public static long sum(int n) {
        long total = 0;
        for (int i = 0; i < n; i++) total += i;
        return total;
    }

    public static void main(String[] args) {
        System.out.println(sum(100));  // 调用，不应替换
    }
}
`
	newCode := "public static long sum(int n) {\n        return (long) n * (n - 1) / 2;\n    }"
	got, err := ReplaceFunction(src, "sum", newCode, JavaLang)
	if err != nil {
		t.Fatalf("Java ReplaceFunction 失败: %v", err)
	}
	if !strings.Contains(got, "(long) n * (n - 1) / 2") {
		t.Fatalf("应包含新函数体")
	}
	if !strings.Contains(got, "sum(100)") {
		t.Fatalf("调用 sum(100) 应被保留")
	}
}

func TestListFunctions_CppJava(t *testing.T) {
	cpp := "int add(int a, int b) { return a + b; }\nint main() { return add(1, 2); }\n"
	cppFns := ListFunctions(cpp, CppLang)
	if len(cppFns) < 2 {
		t.Fatalf("C++ ListFunctions 应至少发现 add/main，got %v", cppFns)
	}

	java := "public class A { public int add(int a,int b){return a+b;} public static void main(String[] a){} }\n"
	javaFns := ListFunctions(java, JavaLang)
	if len(javaFns) < 2 {
		t.Fatalf("Java ListFunctions 应至少发现 add/main，got %v", javaFns)
	}
}

func TestListFunctions_ExcludesControlFlow(t *testing.T) {
	cpp := `int add(int a, int b) { return a + b; }
int main() { if (add(1,2) > 0) { for (int i=0;i<3;i++){} while(0){} } return 0; }`
	got := ListFunctions(cpp, CppLang)
	for _, f := range got {
		if controlFlowKeywords[f] {
			t.Fatalf("ListFunctions 不应包含控制流关键字 %q，got %v", f, got)
		}
	}
	found := map[string]bool{}
	for _, f := range got {
		found[f] = true
	}
	if !found["add"] || !found["main"] {
		t.Fatalf("ListFunctions 应包含 add/main，got %v", got)
	}
}

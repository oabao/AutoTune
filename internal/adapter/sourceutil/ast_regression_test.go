package sourceutil

import (
	"testing"
)

// TestParseEngine_GoPythonStaysRegex 验证 Go/Python 不注册 AST 解析器，走正则路径行为不变。
func TestParseEngine_GoPythonStaysRegex(t *testing.T) {
	goSrc := "package main\n\nfunc helper(n int) int { return n * 2 }\nfunc main() { helper(1) }\n"
	pySrc := "def foo():\n    return 1\n\ndef main():\n    return foo()\n"

	if m := ParseModel(goSrc, GoLang, "go-demo", "main.go"); m.ParseEngine != "regex" {
		t.Fatalf("Go 应走 regex，got %q", m.ParseEngine)
	}
	if m := ParseModel(pySrc, PythonLang, "py-demo", "sum.py"); m.ParseEngine != "regex" {
		t.Fatalf("Python 应走 regex，got %q", m.ParseEngine)
	}
}

// TestParseModel_EmptySource 验证空源码不 panic（AST 无函数且正则无函数，取 ast）。
func TestParseModel_EmptySource(t *testing.T) {
	if m := ParseModel("", CppLang, "cpp-demo", "main.cpp"); m.ParseEngine != "ast" {
		t.Fatalf("空 C++ 源码应走 ast（无函数无依赖），got %q", m.ParseEngine)
	}
	if m := ParseModel("", JavaLang, "java-demo", "Main.java"); m.ParseEngine != "ast" {
		t.Fatalf("空 Java 源码应走 ast，got %q", m.ParseEngine)
	}
}

// TestParseModel_CppJavaDependencyCoverage 固化 G4：include/import 召回 100%。
func TestParseModel_CppJavaDependencyCoverage(t *testing.T) {
	cppSrc := `  #include <vector>
#ifdef X
 #include "local/extra.h"
#endif
int main() { return 0; }
`
	cppM := ParseModel(cppSrc, CppLang, "cpp-demo", "main.cpp")
	cppDeps := depNames(cppM.Dependencies)
	if !contains(cppDeps, "vector") || !contains(cppDeps, "local/extra.h") {
		t.Fatalf("C++ 依赖应召回 vector 与条件编译内 local/extra.h，got %v", cppDeps)
	}

	javaSrc := `import java.util.*;
import static java.lang.Math.abs;
class Main { int m() { return abs(-1); } }
`
	javaM := ParseModel(javaSrc, JavaLang, "java-demo", "Main.java")
	javaDeps := depNames(javaM.Dependencies)
	if !contains(javaDeps, "java.util.*") || !contains(javaDeps, "java.lang.Math.abs") {
		t.Fatalf("Java 依赖应召回通配与 static import，got %v", javaDeps)
	}
}

// TestParseModel_JavaInterfaceMethodNotCounted 验证接口/抽象方法（无函数体）不误判为定义。
func TestParseModel_JavaInterfaceMethodNotCounted(t *testing.T) {
	src := `interface Greeter { String greet(); }
class Main implements Greeter {
    public String greet() { return "hi"; }
    public int other() { return 1; }
}
`
	st, err := newSymbolParser("java").Parse(src)
	if err != nil {
		t.Fatalf("Java 解析失败: %v", err)
	}
	// 只应识别有函数体的 greet(实现) 与 other，接口的 greet 声明不计入。
	if len(st.Functions) != 2 {
		t.Fatalf("应识别 2 个方法（greet 实现 + other），实际 %d: %+v", len(st.Functions), st.Functions)
	}
}

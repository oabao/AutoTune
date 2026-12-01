package sourceutil

import (
	"path/filepath"
	"testing"
)

func TestJavaSymbolParser_AnnotationGenericInner(t *testing.T) {
	src := mustReadFixture(t, filepath.Join("java", "annotations_generics.java"))
	st, err := newSymbolParser("java").Parse(src)
	if err != nil {
		t.Fatalf("Java AST 解析失败: %v", err)
	}

	// G2：@Override 独占一行，method_declaration 起点应含注解行。
	toString := funcByQualified(st.Functions, "Main.toString")
	if toString == nil {
		t.Fatal("未找到 Main.toString")
	}
	if toString.LineStart != 5 || toString.LineEnd != 6 {
		t.Fatalf("toString 行号应含 @Override 注解行（5-6），got %d-%d", toString.LineStart, toString.LineEnd)
	}

	// 泛型方法识别。
	if f := funcByQualified(st.Functions, "Main.identity"); f == nil {
		t.Fatal("未识别泛型方法 Main.identity")
	}

	// 内部类方法限定名与归属。
	inner := funcByQualified(st.Functions, "Main.Inner.innerSum")
	if inner == nil {
		t.Fatalf("未识别内部类方法，got %+v", st.Functions)
	}
	if inner.Owner != "Main.Inner" {
		t.Fatalf("innerSum Owner 应为 Main.Inner，got %q", inner.Owner)
	}
	if inner.LineStart != 11 || inner.LineEnd != 11 {
		t.Fatalf("innerSum 行号应为 11-11，got %d-%d", inner.LineStart, inner.LineEnd)
	}

	// G3：main 调用 toString / identity / innerSum（保持出现序，去重）。
	mainFn := funcByQualified(st.Functions, "Main.main")
	if mainFn == nil {
		t.Fatal("未找到 Main.main")
	}
	wantCalls := []string{"toString", "identity", "innerSum"}
	if len(mainFn.Calls) != len(wantCalls) {
		t.Fatalf("main 调用应为 %v，got %v", wantCalls, mainFn.Calls)
	}
	for i := range wantCalls {
		if mainFn.Calls[i] != wantCalls[i] {
			t.Fatalf("main 调用应为 %v，got %v", wantCalls, mainFn.Calls)
		}
	}

	// G4：static import 与通配 import 均召回。
	deps := depNames(st.Dependencies)
	wantDeps := []string{"java.util.*", "java.util.Objects.requireNonNull"}
	if len(deps) != len(wantDeps) {
		t.Fatalf("依赖应召回 %v，got %v", wantDeps, deps)
	}
	for i := range wantDeps {
		if deps[i] != wantDeps[i] {
			t.Fatalf("依赖应为 %v，got %v", wantDeps, deps)
		}
	}

	// 类结构：Main + 内部类 Inner。
	if len(st.Classes) != 2 {
		t.Fatalf("应识别 Main 与 Inner 两个类，got %+v", st.Classes)
	}
	classByQN := map[string]ClassSym{}
	for _, c := range st.Classes {
		classByQN[c.QualifiedName] = c
	}
	if classByQN["Main"].Kind != "class" || classByQN["Main.Inner"].Kind != "class" {
		t.Fatalf("类 Kind 应为 class，got %+v", st.Classes)
	}
}

func TestJavaParseModel_AstEngine(t *testing.T) {
	src := mustReadFixture(t, filepath.Join("java", "annotations_generics.java"))
	m := ParseModel(src, JavaLang, "java-demo", "Main.java")
	if m.ParseEngine != "ast" {
		t.Fatalf("合法 Java 应走 ast 引擎，got %q", m.ParseEngine)
	}
	if len(m.Classes) != 2 {
		t.Fatalf("应透传 2 个类，got %+v", m.Classes)
	}
	// 内部类方法限定名透传到 ProgramModel。
	var found bool
	for _, mod := range m.Modules {
		for _, f := range mod.Functions {
			if f.QualifiedName == "Main.Inner.innerSum" && f.Owner == "Main.Inner" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("ProgramModel 应含 Main.Inner.innerSum 归属，got %+v", m.Modules)
	}
}

func TestJavaParseModel_FallbackOnSyntaxError(t *testing.T) {
	src := `public class Main {
    public static void main(String[] args) {
        System.out.println("missing brace");
    }
`
	m := ParseModel(src, JavaLang, "java-demo", "Main.java")
	if m.ParseEngine != "regex" {
		t.Fatalf("语法错误应降级 regex，got %q", m.ParseEngine)
	}
}

func TestJavaSymbolParser_Record(t *testing.T) {
	src := `record Point(int x, int y) { int sum() { return x + y; } }
class Outer { record Inner(int a) { int s() { return a; } } }
`
	st, err := newSymbolParser("java").Parse(src)
	if err != nil {
		t.Fatalf("Java record 解析失败: %v", err)
	}

	// 顶层 record：方法归属 record。
	if f := funcByQualified(st.Functions, "Point.sum"); f == nil {
		t.Fatalf("应识别 Point.sum，got %+v", st.Functions)
	} else if f.Owner != "Point" {
		t.Fatalf("Point.sum Owner 应为 Point，got %q", f.Owner)
	}

	// 嵌套 record：方法归属 Outer.Inner，而非错归外层类。
	if f := funcByQualified(st.Functions, "Outer.Inner.s"); f == nil {
		t.Fatalf("应识别 Outer.Inner.s，got %+v", st.Functions)
	} else if f.Owner != "Outer.Inner" {
		t.Fatalf("Outer.Inner.s Owner 应为 Outer.Inner，got %q", f.Owner)
	}

	// record 应进入 Classes 列表，Kind=record。
	classByQN := map[string]ClassSym{}
	for _, c := range st.Classes {
		classByQN[c.QualifiedName] = c
	}
	if c, ok := classByQN["Point"]; !ok || c.Kind != "record" {
		t.Fatalf("Point 应进入 Classes 且 Kind=record，got %+v", st.Classes)
	}
	if c, ok := classByQN["Outer.Inner"]; !ok || c.Kind != "record" {
		t.Fatalf("Outer.Inner 应进入 Classes 且 Kind=record，got %+v", st.Classes)
	}
}

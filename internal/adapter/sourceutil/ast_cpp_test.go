package sourceutil

import (
	"os"
	"path/filepath"
	"testing"
)

// mustReadFixture 读取 testdata 下的语料文件。
func mustReadFixture(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", rel))
	if err != nil {
		t.Fatalf("读取 fixture %s 失败: %v", rel, err)
	}
	return string(b)
}

func funcsNamed(fns []FunctionSym, name string) []FunctionSym {
	var out []FunctionSym
	for _, f := range fns {
		if f.Name == name {
			out = append(out, f)
		}
	}
	return out
}

func funcByQualified(fns []FunctionSym, qn string) *FunctionSym {
	for i := range fns {
		if fns[i].QualifiedName == qn {
			return &fns[i]
		}
	}
	return nil
}

func TestCppSymbolParser_TemplateOverloadNamespace(t *testing.T) {
	src := mustReadFixture(t, filepath.Join("cpp", "template_overload.cpp"))
	st, err := newSymbolParser("cpp").Parse(src)
	if err != nil {
		t.Fatalf("C++ AST 解析失败: %v", err)
	}

	// G1：同名重载必须全部保留（不合并）。
	sums := funcsNamed(st.Functions, "sum")
	if len(sums) != 4 {
		t.Fatalf("应保留 4 个 sum 重载（模板+成员int+成员long+类外），实际 %d: %+v", len(sums), st.Functions)
	}

	// 命名空间函数 sum 的归属。
	if f := funcByQualified(st.Functions, "math::sum"); f == nil || f.Owner != "math" {
		t.Fatalf("模板 sum 应归属 math::sum / Owner=math，got %+v", f)
	}

	// 成员函数 sum 与 operator<< 归属类 A。
	if f := funcByQualified(st.Functions, "A::operator<<"); f == nil || f.Owner != "A" || f.Name != "operator<<" {
		t.Fatalf("应识别 friend operator<< 并归属 A，got %+v", f)
	}
	if op := funcByQualified(st.Functions, "A::operator<<"); op != nil {
		if op.LineStart != 13 || op.LineEnd != 13 {
			t.Fatalf("operator<< 行号应为 13-13，got %d-%d", op.LineStart, op.LineEnd)
		}
	}

	// G2：行号精确（模板上溯 template_declaration；成员/类外/operator 精确）。
	wantLines := map[string][2]int{
		"math::sum": {5, 6}, // template <typename T> 独占一行
		"A::sum":    {11, 11},
		"main":      {24, 29},
	}
	for qn, want := range wantLines {
		f := funcByQualified(st.Functions, qn)
		if f == nil {
			t.Fatalf("未找到函数 %s", qn)
		}
		if f.LineStart != want[0] || f.LineEnd != want[1] {
			t.Errorf("%s 行号应为 %d-%d，got %d-%d", qn, want[0], want[1], f.LineStart, f.LineEnd)
		}
	}
	// 类外定义 int A::sum(int,int) 行号精确。
	outOfClass := funcByQualified(st.Functions, "A::sum")
	if outOfClass == nil {
		t.Fatal("未找到 A::sum")
	}
	// 多个 A::sum 中应存在 LineStart=16（类外定义）。
	found16 := false
	for _, s := range sums {
		if s.LineStart == 16 && s.LineEnd == 16 {
			found16 = true
		}
	}
	if !found16 {
		t.Fatalf("类外 A::sum(int,int) 应在第 16 行，got %+v", sums)
	}

	// G3：main 调用 sum（math::sum<int> 与 a.sum 均映射回简单名 sum，去重）。
	if f := funcByQualified(st.Functions, "main"); f == nil {
		t.Fatal("未找到 main")
	} else if len(f.Calls) != 1 || f.Calls[0] != "sum" {
		t.Fatalf("main 应调用 [sum]，got %v", f.Calls)
	}

	// G4：依赖召回 100%（含条件编译块内 include，保持顺序）。
	deps := depNames(st.Dependencies)
	wantDeps := []string{"vector", "cstdio", "x/feature.h", "x/fallback.h"}
	if len(deps) != len(wantDeps) {
		t.Fatalf("依赖应召回 %d 个，实际 %d: %v", len(wantDeps), len(deps), deps)
	}
	for i := range wantDeps {
		if deps[i] != wantDeps[i] {
			t.Fatalf("依赖顺序/内容错误：got %v, want %v", deps, wantDeps)
		}
	}

	// 类/命名空间结构。
	if len(st.Classes) != 1 || st.Classes[0].Name != "A" || st.Classes[0].Kind != "class" {
		t.Fatalf("应识别 1 个 class A，got %+v", st.Classes)
	}
	if len(st.Namespaces) != 1 || st.Namespaces[0] != "math" {
		t.Fatalf("应识别命名空间 math，got %v", st.Namespaces)
	}
}

func TestCppParseModel_AstEngine(t *testing.T) {
	src := mustReadFixture(t, filepath.Join("cpp", "template_overload.cpp"))
	m := ParseModel(src, CppLang, "cpp-demo", "main.cpp")
	if m.ParseEngine != "ast" {
		t.Fatalf("合法 C++ 应走 ast 引擎，got %q", m.ParseEngine)
	}
	if len(m.Classes) != 1 || len(m.Namespaces) != 1 {
		t.Fatalf("ProgramModel 应透传 Classes/Namespaces，got %+v / %+v", m.Classes, m.Namespaces)
	}
	if len(m.Modules) != 1 {
		t.Fatalf("应有 1 个模块，got %d", len(m.Modules))
	}
	// 重载不合并：sum 出现 4 次。
	cnt := 0
	for _, f := range m.Modules[0].Functions {
		if f.Name == "sum" {
			cnt++
		}
	}
	if cnt != 4 {
		t.Fatalf("重载 sum 应保留 4 个，got %d", cnt)
	}
}

func TestCppParseModel_FallbackOnSyntaxError(t *testing.T) {
	// 故意缺右括号，触发语法错误，应降级正则且不 panic。
	src := `int main() {
    printf("%d", sum(10);
    return 0;
}
`
	m := ParseModel(src, CppLang, "cpp-demo", "main.cpp")
	if m.ParseEngine != "regex" {
		t.Fatalf("语法错误应降级 regex，got %q", m.ParseEngine)
	}
}

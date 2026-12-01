package sourceutil

// 本文件实现「语言无关的 AST 符号解析」抽象层（D03 §3.3.1 增强）：
// 把「用什么解析器」与「怎么产出 ProgramModel」解耦，屏蔽 tree-sitter 与正则的实现差异。

// SymbolParser 语言无关的 AST 符号解析接口。
//
// 实现者（CppSymbolParser / JavaSymbolParser）基于 tree-sitter 产出结构化符号；
// 解析失败或源码存在语法错误时须返回 error，由 ParseModel 降级到正则兜底。
type SymbolParser interface {
	// Parse 从源码提取函数/方法、调用关系、类/命名空间归属与依赖。
	Parse(src string) (*SymbolTable, error)
}

// SymbolTable 是 AST 产出的中间结构，再映射回扩展版 ProgramModel。
type SymbolTable struct {
	Functions    []FunctionSym
	Classes      []ClassSym
	Namespaces   []string
	Dependencies []Dependency
}

// FunctionSym 函数/方法符号（含 AST 字节区间，供未来 ReplaceFunction 复用）。
type FunctionSym struct {
	Name          string // 简单名（重载同名会重复出现，不去重）
	QualifiedName string // 如 math::sum / A::sum / Main.sum
	Owner         string // 直接归属作用域，如 A / math / Main / Main.Inner
	LineStart     int    // 1-based，含 template/注解独占行
	LineEnd       int
	StartByte     int      // 定义节点起始（含 template_declaration/注解）
	EndByte       int      // 定义节点结束（函数体右括号之后，exclusive）
	BodyStartByte int      // 函数体 '{' 起始（调用提取范围下界）
	BodyEndByte   int      // 函数体 '}' 结束（调用提取范围上界，exclusive）
	Calls         []string // 函数体内直接调用的本程序函数名（按出现序去重）
}

// ClassSym 类/结构体/接口/枚举符号。
type ClassSym struct {
	Name          string
	QualifiedName string
	Kind          string // class / struct / interface / enum / union
	LineStart     int
	LineEnd       int
}

// symbolParsers 是包级注册表：lang.Name → 解析器工厂。
//
// 键为 lang.Name（"cpp" / "java"）；go/python 不注册，newSymbolParser 返回 nil，
// 触发正则兜底（行为不变）。
var symbolParsers = map[string]func() SymbolParser{}

// registerSymbolParser 由 ast_cpp.go / ast_java.go 在 init() 中调用。
func registerSymbolParser(langName string, factory func() SymbolParser) {
	if langName == "" || factory == nil {
		return
	}
	symbolParsers[langName] = factory
}

// newSymbolParser 按语言取 AST 解析器；未注册返回 nil（触发正则兜底）。
func newSymbolParser(langName string) SymbolParser {
	if f, ok := symbolParsers[langName]; ok && f != nil {
		return f()
	}
	return nil
}

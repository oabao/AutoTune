package sourceutil

import (
	"errors"
	"strings"

	"github.com/odvcencio/gotreesitter"
	cpp "github.com/odvcencio/gotreesitter/grammars/cpp"
)

// 本文件实现 C++ 的 AST 符号解析（tree-sitter-cpp）：
// 精确识别函数定义（模板/重载/命名空间/成员函数/operator<<）、行号、调用关系与依赖。

func init() {
	registerSymbolParser("cpp", func() SymbolParser { return &CppSymbolParser{} })
}

// CppSymbolParser 是 C++ 的 AST 符号解析器。
type CppSymbolParser struct{}

// Parse 解析 C++ 源码，产出函数/类/命名空间/依赖符号表。
func (p *CppSymbolParser) Parse(src string) (*SymbolTable, error) {
	lang := cpp.Language()
	if lang == nil {
		return nil, errors.New("cpp grammar 未加载")
	}
	srcBytes := []byte(src)
	tree, err := gotreesitter.NewParser(lang).Parse(srcBytes)
	if err != nil {
		return nil, err
	}
	root := tree.RootNode()
	if root == nil {
		return nil, errors.New("cpp 解析树为空")
	}
	if root.HasError() {
		return nil, errors.New("cpp 源码存在语法错误")
	}

	table := &SymbolTable{}
	var funcDefs []*gotreesitter.Node

	walkNode(root, func(n *gotreesitter.Node) {
		switch n.Type(lang) {
		case "function_definition":
			funcDefs = append(funcDefs, n)
		case "namespace_definition":
			if name := nodeText(srcBytes, n.ChildByFieldName("name", lang)); name != "" {
				scopes := cppEnclosingScopes(n, lang, srcBytes)
				table.Namespaces = append(table.Namespaces, strings.Join(append(scopes, name), "::"))
			}
		case "class_specifier", "struct_specifier", "union_specifier", "enum_specifier":
			table.Classes = append(table.Classes, cppClassSym(n, lang, srcBytes, src))
		case "preproc_include":
			if dep := cppIncludeName(n, lang, srcBytes); dep != "" {
				table.Dependencies = append(table.Dependencies, Dependency{Name: dep})
			}
		}
	})

	// 先构建函数简单名集合，再提取每个函数的调用关系（调用只映射回本程序函数）。
	nameSet := make(map[string]bool, len(funcDefs))
	for _, fn := range funcDefs {
		if name := cppFunctionSimpleName(fn, lang, srcBytes); name != "" {
			nameSet[name] = true
		}
	}
	for _, fn := range funcDefs {
		if sym := cppFunctionSym(fn, lang, srcBytes, src, nameSet); sym.Name != "" {
			table.Functions = append(table.Functions, sym)
		}
	}

	table.Namespaces = dedupOrdered(table.Namespaces)
	table.Dependencies = dedupDependencies(table.Dependencies)
	return table, nil
}

// cppEnclosingScopes 返回节点的命名空间/类祖先链名（由外到内）。
func cppEnclosingScopes(n *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte) []string {
	var chain []*gotreesitter.Node
	for a := n.Parent(); a != nil; a = a.Parent() {
		chain = append(chain, a)
	}
	var segs []string
	for i := len(chain) - 1; i >= 0; i-- {
		switch chain[i].Type(lang) {
		case "namespace_definition":
			if name := nodeText(srcBytes, chain[i].ChildByFieldName("name", lang)); name != "" {
				segs = append(segs, name)
			}
		case "class_specifier", "struct_specifier", "union_specifier":
			if name := nodeText(srcBytes, chain[i].ChildByFieldName("name", lang)); name != "" {
				segs = append(segs, name)
			}
		}
	}
	return segs
}

// cppFunctionDeclarator 定位函数定义内的 function_declarator 节点。
//
// 普通函数 declarator 字段即 function_declarator；friend operator<< 等场景的
// declarator 会被 reference_declarator 包裹，需要向下查找。
func cppFunctionDeclarator(fnDef *gotreesitter.Node, lang *gotreesitter.Language) *gotreesitter.Node {
	d := fnDef.ChildByFieldName("declarator", lang)
	if d == nil {
		d = fnDef
	}
	return findFirstDescendant(d, "function_declarator", lang)
}

// isCppNameType 判断节点类型是否为 C++ 函数名形态。
func isCppNameType(t string) bool {
	switch t {
	case "identifier", "field_identifier", "qualified_identifier", "operator_name", "destructor_name":
		return true
	}
	return false
}

// cppFunctionNameNode 定位函数定义的名字节点。
func cppFunctionNameNode(fnDef *gotreesitter.Node, lang *gotreesitter.Language) *gotreesitter.Node {
	fd := cppFunctionDeclarator(fnDef, lang)
	if fd == nil {
		return nil
	}
	if name := fd.ChildByFieldName("declarator", lang); name != nil && isCppNameType(name.Type(lang)) {
		return name
	}
	// 回退：在 function_declarator 子树中查找第一个名字节点。
	var result *gotreesitter.Node
	walkNode(fd, func(n *gotreesitter.Node) {
		if result == nil && isCppNameType(n.Type(lang)) {
			result = n
		}
	})
	return result
}

// cppFunctionSimpleName 从函数定义提取简单名（qualified_identifier 取末段）。
func cppFunctionSimpleName(fnDef *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte) string {
	nameNode := cppFunctionNameNode(fnDef, lang)
	if nameNode == nil {
		return ""
	}
	text := nodeText(srcBytes, nameNode)
	if nameNode.Type(lang) == "qualified_identifier" {
		segs := strings.Split(text, "::")
		return segs[len(segs)-1]
	}
	return text
}

// cppFunctionSym 从函数定义节点构建 FunctionSym。
func cppFunctionSym(fnDef *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte, src string, nameSet map[string]bool) FunctionSym {
	nameNode := cppFunctionNameNode(fnDef, lang)
	if nameNode == nil {
		return FunctionSym{}
	}
	nameText := nodeText(srcBytes, nameNode)
	simpleName := cppFunctionSimpleName(fnDef, lang, srcBytes)

	// 模板函数：function_definition 起点在返回类型，须上溯 template_declaration 取行号。
	startNode := fnDef
	for a := fnDef.Parent(); a != nil; a = a.Parent() {
		if a.Type(lang) == "template_declaration" {
			startNode = a
			break
		}
	}

	scopes := cppEnclosingScopes(fnDef, lang, srcBytes)
	nameSegments := strings.Split(nameText, "::")
	fullSegments := append(append([]string{}, scopes...), nameSegments...)
	qualified := strings.Join(fullSegments, "::")
	owner := ""
	if len(fullSegments) > 1 {
		owner = strings.Join(fullSegments[:len(fullSegments)-1], "::")
	}

	body := fnDef.ChildByFieldName("body", lang)
	bodyStart, bodyEnd := 0, 0
	if body != nil {
		bodyStart = int(body.StartByte())
		bodyEnd = int(body.EndByte())
	}

	return FunctionSym{
		Name:          simpleName,
		QualifiedName: qualified,
		Owner:         owner,
		LineStart:     nodeStartLine(startNode, src),
		LineEnd:       nodeEndLine(fnDef, src),
		StartByte:     int(startNode.StartByte()),
		EndByte:       int(fnDef.EndByte()),
		BodyStartByte: bodyStart,
		BodyEndByte:   bodyEnd,
		Calls:         cppCalls(body, lang, srcBytes, nameSet),
	}
}

// cppCalls 在函数体子树内收集对本程序函数的调用（按出现序去重）。
func cppCalls(body *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte, nameSet map[string]bool) []string {
	if body == nil {
		return nil
	}
	var names []string
	walkNode(body, func(n *gotreesitter.Node) {
		if n.Type(lang) != "call_expression" {
			return
		}
		callee := n.ChildByFieldName("function", lang)
		if callee == nil {
			return
		}
		if name := cppCallName(callee, lang, srcBytes); name != "" && nameSet[name] {
			names = append(names, name)
		}
	})
	return dedupOrdered(names)
}

// cppCallName 从 call_expression 的 callee 节点提取可映射回本程序函数的标识符。
func cppCallName(callee *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte) string {
	switch callee.Type(lang) {
	case "identifier", "field_identifier", "operator_name", "destructor_name":
		return nodeText(srcBytes, callee)
	case "template_function":
		if name := callee.ChildByFieldName("name", lang); name != nil {
			return nodeText(srcBytes, name)
		}
		return nodeText(srcBytes, callee)
	case "field_expression":
		if field := callee.ChildByFieldName("field", lang); field != nil {
			return nodeText(srcBytes, field)
		}
	case "qualified_identifier":
		if name := callee.ChildByFieldName("name", lang); name != nil {
			return cppCallName(name, lang, srcBytes)
		}
	}
	return ""
}

// cppIncludeName 从 preproc_include 提取依赖名（<...> 或 "..." 内文）。
func cppIncludeName(n *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte) string {
	path := n.ChildByFieldName("path", lang)
	if path == nil {
		return ""
	}
	t := nodeText(srcBytes, path)
	switch path.Type(lang) {
	case "system_lib_string": // <vector> → vector
		return strings.Trim(t, "<>")
	case "string_literal": // "foo.h" → foo.h
		return strings.Trim(t, `"`)
	default:
		return t
	}
}

// cppClassSym 从类/结构体/联合/枚举节点构建 ClassSym。
func cppClassSym(n *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte, src string) ClassSym {
	name := nodeText(srcBytes, n.ChildByFieldName("name", lang))
	scopes := cppEnclosingScopes(n, lang, srcBytes)
	full := append(append([]string{}, scopes...), name)
	return ClassSym{
		Name:          name,
		QualifiedName: strings.Join(full, "::"),
		Kind:          cppClassKind(n.Type(lang)),
		LineStart:     nodeStartLine(n, src),
		LineEnd:       nodeEndLine(n, src),
	}
}

func cppClassKind(t string) string {
	switch t {
	case "struct_specifier":
		return "struct"
	case "union_specifier":
		return "union"
	case "enum_specifier":
		return "enum"
	default:
		return "class"
	}
}

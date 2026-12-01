package sourceutil

import (
	"errors"
	"strings"

	"github.com/odvcencio/gotreesitter"
	java "github.com/odvcencio/gotreesitter/grammars/java"
)

// 本文件实现 Java 的 AST 符号解析（tree-sitter-java）：
// 精确识别方法/构造器（注解/泛型/内部类）、行号、调用关系与依赖（含 static/通配 import）。

func init() {
	registerSymbolParser("java", func() SymbolParser { return &JavaSymbolParser{} })
}

// JavaSymbolParser 是 Java 的 AST 符号解析器。
type JavaSymbolParser struct{}

// Parse 解析 Java 源码，产出方法/类/依赖符号表。
func (p *JavaSymbolParser) Parse(src string) (*SymbolTable, error) {
	lang := java.Language()
	if lang == nil {
		return nil, errors.New("java grammar 未加载")
	}
	srcBytes := []byte(src)
	tree, err := gotreesitter.NewParser(lang).Parse(srcBytes)
	if err != nil {
		return nil, err
	}
	root := tree.RootNode()
	if root == nil {
		return nil, errors.New("java 解析树为空")
	}
	if root.HasError() {
		return nil, errors.New("java 源码存在语法错误")
	}

	table := &SymbolTable{}
	// 只收录「有函数体」的方法/构造器（接口/抽象方法无 body，属声明而非定义，不误判）。
	var methodNodes []*gotreesitter.Node

	walkNode(root, func(n *gotreesitter.Node) {
		switch n.Type(lang) {
		case "method_declaration", "constructor_declaration":
			if n.ChildByFieldName("body", lang) != nil {
				methodNodes = append(methodNodes, n)
			}
		case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration":
			table.Classes = append(table.Classes, javaClassSym(n, lang, srcBytes, src))
		case "import_declaration":
			if dep := javaImportName(n, lang, srcBytes); dep != "" {
				table.Dependencies = append(table.Dependencies, Dependency{Name: dep})
			}
		}
	})

	nameSet := make(map[string]bool, len(methodNodes))
	for _, m := range methodNodes {
		if name := nodeText(srcBytes, m.ChildByFieldName("name", lang)); name != "" {
			nameSet[name] = true
		}
	}
	for _, m := range methodNodes {
		if sym := javaMethodSym(m, lang, srcBytes, src, nameSet); sym.Name != "" {
			table.Functions = append(table.Functions, sym)
		}
	}

	table.Dependencies = dedupDependencies(table.Dependencies)
	return table, nil
}

// javaClassScopes 收集外层类名（内部类的限定名由外到内）。
func javaClassScopes(n *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte) []string {
	var chain []*gotreesitter.Node
	for a := n.Parent(); a != nil; a = a.Parent() {
		chain = append(chain, a)
	}
	var segs []string
	for i := len(chain) - 1; i >= 0; i-- {
		switch chain[i].Type(lang) {
		case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration":
			if name := nodeText(srcBytes, chain[i].ChildByFieldName("name", lang)); name != "" {
				segs = append(segs, name)
			}
		}
	}
	return segs
}

// javaMethodSym 从方法/构造器节点构建 FunctionSym。
func javaMethodSym(m *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte, src string, nameSet map[string]bool) FunctionSym {
	nameNode := m.ChildByFieldName("name", lang)
	name := nodeText(srcBytes, nameNode)
	scopes := javaClassScopes(m, lang, srcBytes)
	full := append(append([]string{}, scopes...), name)
	qualified := strings.Join(full, ".")
	owner := ""
	if len(full) > 1 {
		owner = strings.Join(full[:len(full)-1], ".")
	}

	body := m.ChildByFieldName("body", lang)
	bodyStart, bodyEnd := 0, 0
	if body != nil {
		bodyStart = int(body.StartByte())
		bodyEnd = int(body.EndByte())
	}

	return FunctionSym{
		Name:          name,
		QualifiedName: qualified,
		Owner:         owner,
		LineStart:     nodeStartLine(m, src), // method_declaration 起点已含前置 @Override 注解
		LineEnd:       nodeEndLine(m, src),
		StartByte:     int(m.StartByte()),
		EndByte:       int(m.EndByte()),
		BodyStartByte: bodyStart,
		BodyEndByte:   bodyEnd,
		Calls:         javaCalls(body, lang, srcBytes, nameSet),
	}
}

// javaCalls 在方法体子树内收集对本程序方法的调用（method_invocation 的 name 字段）。
func javaCalls(body *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte, nameSet map[string]bool) []string {
	if body == nil {
		return nil
	}
	var names []string
	walkNode(body, func(n *gotreesitter.Node) {
		if n.Type(lang) != "method_invocation" {
			return
		}
		nameNode := n.ChildByFieldName("name", lang)
		if nameNode == nil {
			return
		}
		name := nodeText(srcBytes, nameNode)
		if name != "" && nameSet[name] {
			names = append(names, name)
		}
	})
	return dedupOrdered(names)
}

// javaImportName 从 import_declaration 提取依赖名（static 修饰不影响取值；通配补 .*）。
func javaImportName(n *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte) string {
	var scoped *gotreesitter.Node
	hasAsterisk := false
	walkNode(n, func(m *gotreesitter.Node) {
		switch m.Type(lang) {
		case "scoped_identifier":
			if scoped == nil {
				scoped = m
			}
		case "asterisk":
			hasAsterisk = true
		}
	})
	if scoped == nil {
		return ""
	}
	name := nodeText(srcBytes, scoped)
	if hasAsterisk {
		name += ".*"
	}
	return name
}

// javaClassSym 从类/接口/枚举节点构建 ClassSym。
func javaClassSym(n *gotreesitter.Node, lang *gotreesitter.Language, srcBytes []byte, src string) ClassSym {
	name := nodeText(srcBytes, n.ChildByFieldName("name", lang))
	scopes := javaClassScopes(n, lang, srcBytes)
	full := append(append([]string{}, scopes...), name)
	return ClassSym{
		Name:          name,
		QualifiedName: strings.Join(full, "."),
		Kind:          javaClassKind(n.Type(lang)),
		LineStart:     nodeStartLine(n, src),
		LineEnd:       nodeEndLine(n, src),
	}
}

func javaClassKind(t string) string {
	switch t {
	case "interface_declaration":
		return "interface"
	case "enum_declaration":
		return "enum"
	case "record_declaration":
		return "record"
	default:
		return "class"
	}
}

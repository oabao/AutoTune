package sourceutil

import (
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"path/filepath"
	"strings"

	"github.com/odvcencio/gotreesitter"
	cpp "github.com/odvcencio/gotreesitter/grammars/cpp"
	java "github.com/odvcencio/gotreesitter/grammars/java"
	javascript "github.com/odvcencio/gotreesitter/grammars/javascript"
	python "github.com/odvcencio/gotreesitter/grammars/python"
	rust "github.com/odvcencio/gotreesitter/grammars/rust"
)

// LocalImplementationEdit recognizes changes with positive evidence of locality.
// Compare actual syntax, including call targets, operators and declaration shapes.
// A changed numeric return value in one function is local. Structural edits,
// including algorithm or interface changes, require evidence beyond this classifier.
func LocalImplementationEdit(file, before, after string) bool {
	var lang *gotreesitter.Language
	switch strings.ToLower(filepath.Ext(file)) {
	case ".go":
		return localGoEdit(file, before, after)
	case ".js", ".mjs", ".cjs":
		lang = javascript.Language()
	case ".rs":
		lang = rust.Language()
	case ".py":
		lang = python.Language()
	case ".cpp", ".cc", ".cxx", ".hpp":
		lang = cpp.Language()
	case ".java":
		lang = java.Language()
	default:
		return false
	}
	if lang == nil {
		return false
	}
	oldSource, newSource := []byte(before), []byte(after)
	oldTree, err := gotreesitter.NewParser(lang).Parse(oldSource)
	if err != nil || oldTree == nil || oldTree.RootNode() == nil || oldTree.RootNode().HasError() {
		return false
	}
	newTree, err := gotreesitter.NewParser(lang).Parse(newSource)
	if err != nil || newTree == nil || newTree.RootNode() == nil || newTree.RootNode().HasError() {
		return false
	}
	var owner *gotreesitter.Node
	var compare func(a, b, function *gotreesitter.Node, returned bool) bool
	compare = func(a, b, function *gotreesitter.Node, returned bool) bool {
		kind := a.Type(lang)
		if kind != b.Type(lang) {
			return false
		}
		switch kind {
		case "function_definition", "function_declaration", "function_item", "method_definition", "method_declaration":
			function = a
		case "return_statement", "return_expression":
			returned = true
		case "number", "integer", "integer_literal", "float_literal", "number_literal", "decimal_integer_literal":
			// Only direct return literals inherit the parent's return context.
		default:
			returned = false
		}
		if a.ChildCount() == 0 && b.ChildCount() == 0 {
			if a.Text(oldSource) == b.Text(newSource) {
				return true
			}
			switch kind {
			case "number", "integer", "integer_literal", "float_literal", "number_literal", "decimal_integer_literal":
				if returned && function != nil && (owner == nil || owner == function) {
					owner = function
					return true
				}
			}
			return false
		}
		left := syntaxChildren(a, lang, oldSource)
		right := syntaxChildren(b, lang, newSource)
		if len(left) != len(right) {
			return false
		}
		for i := range left {
			if !compare(left[i], right[i], function, returned) {
				return false
			}
		}
		return true
	}
	return compare(oldTree.RootNode(), newTree.RootNode(), nil, false)
}

// Ignore ordinary prose line comments only. Compiler, linter and source-map
// directives (and documentation comments and literals) remain part of the tree.
func syntaxChildren(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []*gotreesitter.Node {
	out := make([]*gotreesitter.Node, 0, n.ChildCount())
	for i := 0; i < n.ChildCount(); i++ {
		child := n.Child(i)
		if child.Type(lang) == "comment" && plainLineComment(child.Text(src)) {
			continue
		}
		out = append(out, child)
	}
	return out
}

func plainLineComment(s string) bool {
	if !strings.HasPrefix(s, "// ") {
		return false
	}
	for _, c := range s[3:] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == ' ') {
			return false
		}
	}
	return true
}

func localGoEdit(file, before, after string) bool {
	type item struct {
		token    token.Token
		text     string
		returned bool
	}
	scan := func(source string) ([]item, bool) {
		files := token.NewFileSet()
		unit, err := parser.ParseFile(files, file, source, 0)
		if err != nil {
			return nil, false
		}
		returns := make(map[int]bool)
		ast.Inspect(unit, func(n ast.Node) bool {
			if ret, ok := n.(*ast.ReturnStmt); ok {
				for _, expr := range ret.Results {
					if lit, ok := expr.(*ast.BasicLit); ok && (lit.Kind == token.INT || lit.Kind == token.FLOAT) {
						returns[files.PositionFor(lit.Pos(), false).Offset] = true
					}
				}
			}
			return true
		})
		// Keep semicolon insertion, comments (including build directives),
		// strings and operators. Ignore only lexically insignificant spacing.
		var lex scanner.Scanner
		input := token.NewFileSet().AddFile(file, -1, len(source))
		lex.Init(input, []byte(source), nil, scanner.ScanComments)
		var tokens []item
		for {
			pos, kind, value := lex.Scan()
			if kind == token.EOF {
				return tokens, lex.ErrorCount == 0
			}
			tokens = append(tokens, item{kind, value, returns[input.Offset(pos)]})
		}
	}
	a, validA := scan(before)
	b, validB := scan(after)
	if !validA || !validB || len(a) != len(b) {
		return false
	}
	changed := false
	for i, old := range a {
		if old == b[i] {
			continue
		}
		if changed || old.token != b[i].token || !old.returned || !b[i].returned {
			return false
		}
		changed = true
	}
	return true
}

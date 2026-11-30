package sourceutil

import (
	"strings"

	"github.com/odvcencio/gotreesitter"
)

// 本文件提供语言无关的 AST 公共工具：字节偏移→行号、节点遍历、文本提取、去重等。

// lineOfByte 计算字节偏移对应的行号（1-based，复用现有 lineOf 语义）。
func lineOfByte(src string, off int) int {
	if off < 0 {
		return 0
	}
	if off > len(src) {
		off = len(src)
	}
	return strings.Count(src[:off], "\n") + 1
}

// nodeText 返回节点覆盖的源码文本（源以 []byte 传入，避免每节点重复转换）。
func nodeText(src []byte, n *gotreesitter.Node) string {
	if n == nil {
		return ""
	}
	return n.Text(src)
}

// walkNode 深度优先遍历所有子节点（含匿名 token），对每个节点调用 visit。
func walkNode(n *gotreesitter.Node, visit func(*gotreesitter.Node)) {
	if n == nil {
		return
	}
	visit(n)
	for i := 0; i < n.ChildCount(); i++ {
		walkNode(n.Child(i), visit)
	}
}

// findFirstDescendant 在 n 的子树（含 n 自身）中查找第一个类型为 typ 的节点。
func findFirstDescendant(n *gotreesitter.Node, typ string, lang *gotreesitter.Language) *gotreesitter.Node {
	if n == nil {
		return nil
	}
	if n.Type(lang) == typ {
		return n
	}
	for i := 0; i < n.ChildCount(); i++ {
		if r := findFirstDescendant(n.Child(i), typ, lang); r != nil {
			return r
		}
	}
	return nil
}

// nodeStartLine 返回节点起始字节对应的 1-based 行号。
func nodeStartLine(n *gotreesitter.Node, src string) int {
	if n == nil {
		return 0
	}
	return lineOfByte(src, int(n.StartByte()))
}

// nodeEndLine 返回节点结束位置（末字节，通常为函数体右括号）对应的 1-based 行号。
func nodeEndLine(n *gotreesitter.Node, src string) int {
	if n == nil {
		return 0
	}
	end := int(n.EndByte())
	if end <= 0 {
		return 0
	}
	return lineOfByte(src, end-1)
}

// dedupOrdered 按出现顺序去重字符串切片（空串一并剔除）。
func dedupOrdered(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// dedupDependencies 按 Name 去重依赖，保持声明顺序。
func dedupDependencies(in []Dependency) []Dependency {
	seen := make(map[string]bool, len(in))
	out := make([]Dependency, 0, len(in))
	for _, d := range in {
		if d.Name == "" || seen[d.Name] {
			continue
		}
		seen[d.Name] = true
		out = append(out, d)
	}
	return out
}

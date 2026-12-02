package codingagent

import (
	"log"
	"strings"

	"rsi-platform/internal/codeindex"
)

// 本文件实现「代码索引 → coding agent prompt」的可选接线：
// 有索引时，在任务描述前附加**跨文件上下文**（热点函数 + 跨文件调用关系 + 调用方），
// 让 agent 在几十万行项目里不必自己 grep 全部仓库也能定位「该改哪里」。
//
// 关键：默认不接线（index == nil），因此既有行为与测试完全不受影响。

// maxDerivedHotspots 是从任务文本自动推导热点时最多采用的符号数。
const maxDerivedHotspots = 5

// minHotspotTokenLen 是参与热点推导的最小标识符长度（过滤 of/to/a 这类噪声词）。
const minHotspotTokenLen = 3

// SetIndex 注入代码索引（可选）。非 nil 时 OptimizeSource 会在 prompt 里附带跨文件上下文。
//
// 约定：与 SetTimeout 一致，应在开始调用前设置一次；并发调用需由调用方保证不与其他调用竞争。
func (c *Client) SetIndex(idx *codeindex.Index) {
	if c == nil {
		return
	}
	c.index = idx
}

// Index 返回当前注入的代码索引（可能为 nil）。
func (c *Client) Index() *codeindex.Index {
	if c == nil {
		return nil
	}
	return c.index
}

// SetHotspots 显式指定热点符号名（可选）。未设置时按任务文本自动匹配索引符号。
func (c *Client) SetHotspots(names []string) {
	if c == nil {
		return
	}
	c.hotspots = dedupNames(names)
}

// withIndexContext 为任务描述补充跨文件上下文；无索引/无热点/构建失败时原样返回任务。
func (c *Client) withIndexContext(task string) string {
	if c == nil || c.index == nil {
		return task
	}
	hotspots := dedupNames(c.hotspots)
	if len(hotspots) == 0 {
		hotspots = deriveHotspots(c.index, task)
	}
	if len(hotspots) == 0 {
		return task
	}
	ctxText, stats, err := codeindex.BuildContextWithStats(c.index, c.index.Root, hotspots,
		codeindex.DefaultContextOptions())
	if err != nil || strings.TrimSpace(ctxText) == "" {
		log.Printf("coding agent：代码索引上下文不可用（%v），按原始任务执行", err)
		return task
	}
	log.Printf("coding agent：已附加跨文件上下文（热点 %v，符号 %d，文件 %d，字节 %d，截断 %t）",
		hotspots, stats.SymbolsIncluded, stats.FilesIncluded, stats.Bytes, stats.Truncated)
	var sb strings.Builder
	sb.WriteString("## 代码索引上下文（平台自动附加，用于定位改动位置；无需再全仓库搜索）\n\n")
	sb.WriteString(ctxText)
	sb.WriteString("\n## 任务\n\n")
	sb.WriteString(task)
	return sb.String()
}

// deriveHotspots 从任务文本中挑出能在索引里命中的符号名（保持出现顺序，去重）。
//
// 匹配规则：遇到含 `::` / `.` 的限定名走 QualifiedName 检索；普通标识符走
// Symbols 精确查表（O(1)），避免在大索引上为每个词做全表扫描。
func deriveHotspots(idx *codeindex.Index, task string) []string {
	if idx == nil || strings.TrimSpace(task) == "" {
		return nil
	}
	var out []string
	seen := make(map[string]bool, maxDerivedHotspots)
	add := func(name string) bool {
		if name == "" || seen[name] {
			return false
		}
		seen[name] = true
		out = append(out, name)
		return len(out) >= maxDerivedHotspots
	}
	for _, token := range tokenizeTask(task) {
		if len(token) < minHotspotTokenLen {
			continue
		}
		if strings.Contains(token, "::") || strings.Contains(token, ".") {
			if hits := idx.Search(codeindex.Query{Name: token, Limit: 1}); len(hits) > 0 {
				if add(token) {
					return out
				}
			}
			continue
		}
		if len(idx.Symbols[token]) > 0 {
			if add(token) {
				return out
			}
		}
	}
	return out
}

// tokenizeTask 按「非标识符字符」切分任务文本，保留 `::` 与 `.` 以支持限定名。
func tokenizeTask(task string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	runes := []rune(task)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case isIdentRune(r):
			cur.WriteRune(r)
		case r == ':' && i+1 < len(runes) && runes[i+1] == ':':
			if cur.Len() > 0 {
				cur.WriteString("::")
				i++
			}
		case r == '.':
			// 仅当后面仍跟标识符字符时保留 `.`（避免把句号粘进名字）。
			if cur.Len() > 0 && i+1 < len(runes) && isIdentRune(runes[i+1]) {
				cur.WriteRune(r)
			} else {
				flush()
			}
		default:
			flush()
		}
	}
	flush()
	return tokens
}

// isIdentRune 判断是否为标识符字符（ASCII 字母/数字/下划线）。
//
// 刻意不把中文等非 ASCII 字符当作标识符：中文任务描述里常出现「优化compact_room」这种
// 无空格连写，若把中文计入标识符会与符号名粘连而漏掉热点。
func isIdentRune(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// dedupNames 去空、去重（保持顺序）。
func dedupNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

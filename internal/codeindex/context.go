package codeindex

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// 本文件实现「跨文件上下文构建」：为给定热点从索引里挑出该给 AI 看的那一小块源码。
//
// 与 sourceutil.SliceContext 的差异（两者并存，互不影响）：
//   - SliceContext 只处理单文件模型，展开深度固定 2；
//   - BuildContext 跨文件、按预算（符号数 / 字节数）裁剪、并可选纳入调用方。

// ContextOptions 上下文构建选项。
//
// 注意默认值规则：传零值 ContextOptions{} 等同于 DefaultContextOptions()
// （即 IncludeCallers=true）。若想「要自定义预算且不要调用方」，请先取
// DefaultContextOptions() 再显式置 IncludeCallers=false。
type ContextOptions struct {
	// MaxSymbols 最多包含多少个符号的源码，默认 20。
	MaxSymbols int
	// MaxBytes 输出总字节上限，默认 200000（约 200KB）。
	MaxBytes int
	// IncludeCallers 是否把调用方也纳入（默认 true，帮助 AI 理解「谁在用这个函数」）。
	IncludeCallers bool
	// CallerDepth 调用方向上溯深度，默认 1。
	CallerDepth int
}

// 上下文预算默认值。
const (
	defaultContextMaxSymbols = 20
	defaultContextMaxBytes   = 200000
	defaultCallerDepth       = 1
)

// 符号在上下文中的角色。
const (
	roleHotspot = "hotspot"
	roleCallee  = "callee"
	roleCaller  = "caller"
)

// ContextStats 本次上下文构建的统计（用于日志/事件/HTTP 响应）。
type ContextStats struct {
	SymbolsIncluded int  `json:"symbols_included"`
	FilesIncluded   int  `json:"files_included"`
	Bytes           int  `json:"bytes"`
	Truncated       bool `json:"truncated"`
}

// DefaultContextOptions 返回默认的上下文构建选项。
func DefaultContextOptions() ContextOptions {
	return ContextOptions{
		MaxSymbols:     defaultContextMaxSymbols,
		MaxBytes:       defaultContextMaxBytes,
		IncludeCallers: true,
		CallerDepth:    defaultCallerDepth,
	}
}

// normalized 填充默认值并做边界收敛。
func (o ContextOptions) normalized() ContextOptions {
	if o == (ContextOptions{}) {
		return DefaultContextOptions()
	}
	if o.MaxSymbols <= 0 {
		o.MaxSymbols = defaultContextMaxSymbols
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = defaultContextMaxBytes
	}
	if o.CallerDepth < 0 {
		o.CallerDepth = 0
	}
	if o.IncludeCallers && o.CallerDepth == 0 {
		o.CallerDepth = defaultCallerDepth
	}
	return o
}

// plannedSymbol 是上下文计划中的一项：符号下标 + 角色 + 关系目标。
type plannedSymbol struct {
	index  int
	role   string
	target string // role=caller 时：它调用的是哪个热点
}

// BuildContext 为给定热点构建跨文件上下文。
//
// 流程：
//  1. 用 hotspotNames 在索引里定位符号（支持限定符）；
//  2. 从这些符号出发，按 Calls 向下展开（深度受 maxCalleeExpandDepth 限制）；
//  3. 可选：纳入调用方（IncludeCallers，帮助 AI 理解「谁在用这个函数」）；
//  4. 按文件分组，从磁盘按行读取各符号的实际源码；
//  5. 输出结构化文本，带文件路径与行号标注。
//
// 输出示例：
//
//	# 代码索引上下文（root=... 符号 3 文件 2 截断=false）
//
//	=== file: src/compact.cpp ===
//	[热点函数] compact_room (src/compact.cpp:120-180)
//	<源码>
//
//	=== file: src/scheduler.cpp ===
//	[调用者] scheduler::run (src/scheduler.cpp:45-60) -> compact_room
//	<源码>
//
// 单个文件读取失败只影响该文件的符号（跳过并在输出中注明），不影响整体；
// 若所有符号都无法读取源码，则返回 error。
func BuildContext(idx *Index, root string, hotspotNames []string, opts ContextOptions) (string, error) {
	text, _, err := BuildContextWithStats(idx, root, hotspotNames, opts)
	return text, err
}

// BuildContextWithStats 与 BuildContext 相同，但额外返回统计信息。
func BuildContextWithStats(idx *Index, root string, hotspotNames []string, opts ContextOptions) (string, ContextStats, error) {
	var stats ContextStats
	if idx == nil {
		return "", stats, errors.New("codeindex: 索引为空")
	}
	o := opts.normalized()
	if strings.TrimSpace(root) == "" {
		root = idx.Root
	}
	seeds := idx.locate(hotspotNames)
	if len(seeds) == 0 {
		return "", stats, fmt.Errorf("codeindex: 热点未命中索引（%s）", strings.Join(hotspotNames, ", "))
	}

	idx.ensureReady()
	idx.mu.RLock()
	plan := idx.planLocked(seeds, o)
	flat := make([]Symbol, len(idx.flat))
	copy(flat, idx.flat)
	idx.mu.RUnlock()

	// 符号数预算：按优先级从前往后截断。
	selected := plan
	if len(selected) > o.MaxSymbols {
		selected = selected[:o.MaxSymbols]
		stats.Truncated = true
	}

	reader := &sourceReader{root: root, cache: make(map[string][]string), errs: make(map[string]error)}
	sections := groupByFile(flat, selected)

	// 先渲染正文（预算 = MaxBytes - 头部），再按最终是否截断生成头部。
	header := renderContextHeader(root, len(selected), len(sections), stats.Truncated)
	body, bodyStats, readErr := renderSections(reader, flat, sections, o.MaxBytes-len(header))
	stats.SymbolsIncluded = bodyStats.symbols
	stats.FilesIncluded = bodyStats.files
	stats.Truncated = stats.Truncated || bodyStats.truncated

	if stats.SymbolsIncluded == 0 {
		if readErr != nil {
			return "", stats, fmt.Errorf("codeindex: 无法读取源码: %w", readErr)
		}
		return "", stats, errors.New("codeindex: 上下文为空（符号均无可读源码）")
	}

	header = renderContextHeader(root, stats.SymbolsIncluded, stats.FilesIncluded, stats.Truncated)
	out := header + body
	// 头部长度变化可能让总长超预算：按最终长度回裁正文。
	if limit := o.MaxBytes; len(out) > limit {
		excess := len(out) - limit
		body = trimBody(body, excess)
		stats.Truncated = true
		stats.Bytes = len(header) + len(body)
		return header + body, stats, nil
	}
	stats.Bytes = len(out)
	return out, stats, nil
}

// planLocked 生成上下文计划（调用方须已持有读锁）。
//
// 优先级：热点 → 热点向下调用的符号（BFS，逐层）→ 热点向上调用方（BFS，逐层）。
func (idx *Index) planLocked(seeds []int, o ContextOptions) []plannedSymbol {
	visited := make(map[int]bool, len(seeds)*4)
	plan := make([]plannedSymbol, 0, len(seeds)+o.MaxSymbols)

	for _, i := range seeds {
		if visited[i] {
			continue
		}
		visited[i] = true
		plan = append(plan, plannedSymbol{index: i, role: roleHotspot})
	}

	// 向下：热点调用的符号（跨文件展开的关键）。
	frontier := make([]int, 0, len(seeds))
	for _, p := range plan {
		frontier = append(frontier, p.index)
	}
	for depth := 0; depth < maxCalleeExpandDepth && len(frontier) > 0; depth++ {
		var next []int
		for _, cur := range frontier {
			for _, callee := range idx.flat[cur].Calls {
				for _, j := range idx.byName[stripQualifier(callee)] {
					if visited[j] {
						continue
					}
					visited[j] = true
					plan = append(plan, plannedSymbol{index: j, role: roleCallee})
					next = append(next, j)
				}
			}
		}
		frontier = next
	}

	// 向上：热点（及其调用方）的调用方。
	if o.IncludeCallers && o.CallerDepth > 0 {
		frontier = make([]int, 0, len(seeds))
		for _, i := range seeds {
			frontier = append(frontier, i)
		}
		for depth := 0; depth < o.CallerDepth && len(frontier) > 0; depth++ {
			var next []int
			for _, cur := range frontier {
				target := displayName(idx.flat[cur])
				for _, j := range idx.reverse[stripQualifier(idx.flat[cur].Name)] {
					if visited[j] {
						continue
					}
					visited[j] = true
					plan = append(plan, plannedSymbol{index: j, role: roleCaller, target: target})
					next = append(next, j)
				}
			}
			frontier = next
		}
	}
	return plan
}

// fileSection 是一个文件的上下文片段（符号按行号排序）。
type fileSection struct {
	file string
	syms []plannedSymbol
}

// groupByFile 按文件分组，文件顺序 = 计划中的首次出现顺序（即优先级顺序）。
func groupByFile(flat []Symbol, plan []plannedSymbol) []*fileSection {
	index := make(map[string]int, len(plan))
	sections := make([]*fileSection, 0, len(plan))
	for _, p := range plan {
		if p.index < 0 || p.index >= len(flat) {
			continue
		}
		file := flat[p.index].File
		si, ok := index[file]
		if !ok {
			si = len(sections)
			index[file] = si
			sections = append(sections, &fileSection{file: file})
		}
		sections[si].syms = append(sections[si].syms, p)
	}
	for _, s := range sections {
		sec := s
		sort.SliceStable(sec.syms, func(a, b int) bool {
			return lessSymbol(flat[sec.syms[a].index], flat[sec.syms[b].index])
		})
	}
	return sections
}

// sectionRenderStats 是正文渲染的内部统计。
type sectionRenderStats struct {
	symbols   int
	files     int
	truncated bool
}

// renderSections 渲染正文：每个文件一个 section，每个符号一个 header + 源码块。
func renderSections(reader *sourceReader, flat []Symbol, sections []*fileSection, budget int) (string, sectionRenderStats, error) {
	var st sectionRenderStats
	if budget <= 0 {
		st.truncated = len(sections) > 0
		return "", st, nil
	}
	var sb strings.Builder
	var firstErr error
	stopped := false
	for _, sec := range sections {
		sectionHeader := "=== file: " + sec.file + " ===\n"
		if sb.Len()+len(sectionHeader) > budget {
			st.truncated = true
			break
		}
		wroteSectionHeader := false
		for _, p := range sec.syms {
			if stopped {
				st.truncated = true
				break
			}
			sym := flat[p.index]
			block, ok := renderSymbolBlock(reader, sym, p)
			if !ok {
				// 源码读不到（文件被删/权限/越界路径）：跳过该符号，记录首个错误。
				if firstErr == nil {
					firstErr = reader.errFor(sym.File)
				}
				continue
			}
			remaining := budget - sb.Len()
			if remaining <= 0 {
				st.truncated = true
				stopped = true
				break
			}
			if !wroteSectionHeader {
				if len(sectionHeader) > remaining {
					st.truncated = true
					stopped = true
					break
				}
				sb.WriteString(sectionHeader)
				wroteSectionHeader = true
				st.files++
				remaining = budget - sb.Len()
			}
			if len(block) > remaining {
				sb.WriteString(truncateUTF8(block, remaining))
				st.symbols++
				st.truncated = true
				stopped = true
				break
			}
			sb.WriteString(block)
			st.symbols++
		}
		if stopped {
			break
		}
	}
	return sb.String(), st, firstErr
}

// renderSymbolBlock 渲染单个符号：role 标注 + 文件行号 + 源码。
//
// 返回 ok=false 表示源码不可读（此时不输出半截内容，由调用方跳过并记录错误）。
func renderSymbolBlock(reader *sourceReader, sym Symbol, p plannedSymbol) (string, bool) {
	var sb strings.Builder
	switch p.role {
	case roleHotspot:
		sb.WriteString(fmt.Sprintf("[热点函数] %s (%s:%d-%d)\n", displayName(sym), sym.File, sym.LineStart, sym.LineEnd))
	case roleCaller:
		sb.WriteString(fmt.Sprintf("[调用者] %s (%s:%d-%d) -> %s\n", displayName(sym), sym.File, sym.LineStart, sym.LineEnd, p.target))
	default:
		sb.WriteString(fmt.Sprintf("[被调用] %s (%s:%d-%d)\n", displayName(sym), sym.File, sym.LineStart, sym.LineEnd))
	}
	lines, err := reader.lines(sym.File)
	if err != nil {
		return "", false
	}
	if sym.LineStart < 1 || sym.LineStart > len(lines) {
		sb.WriteString("(无有效行号信息)\n\n")
		return sb.String(), true
	}
	start := sym.LineStart - 1
	end := sym.LineEnd
	if end <= sym.LineStart {
		end = sym.LineStart
	}
	if end > len(lines) {
		end = len(lines)
	}
	for i := start; i < end; i++ {
		sb.WriteString(lines[i])
		sb.WriteByte('\n')
	}
	sb.WriteByte('\n')
	return sb.String(), true
}

// renderContextHeader 渲染上下文头部（含预算与截断提示）。
func renderContextHeader(root string, symbols, files int, truncated bool) string {
	return fmt.Sprintf("# 代码索引上下文（root=%s，符号 %d，文件 %d，截断=%t）\n\n", root, symbols, files, truncated)
}

// trimBody 从正文尾部裁掉 excess 字节（保持行完整）。
func trimBody(body string, excess int) string {
	limit := len(body) - excess
	if limit <= 0 {
		return ""
	}
	cut := truncateUTF8(body, limit)
	// 保证每个 section 仍以换行结束，避免尾部悬挂半行。
	return cut
}

// truncateUTF8 把字符串截到不超过 limit 字节，且不切断 UTF-8 字符；
// 若存在换行则退到最后一个换行（保持行完整，便于阅读）。
func truncateUTF8(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if limit >= len(s) {
		return s
	}
	cut := s[:limit]
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		return cut[:i+1]
	}
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut
}

// sourceReader 按需读取源码行并缓存（一次上下文构建内复用，避免重复读盘）。
type sourceReader struct {
	root  string
	cache map[string][]string
	errs  map[string]error
}

// lines 返回文件的行切片（1-based 行号即下标 +1）。
func (r *sourceReader) lines(rel string) ([]string, error) {
	if r == nil {
		return nil, errors.New("codeindex: 源码读取器为空")
	}
	if lines, ok := r.cache[rel]; ok {
		return lines, nil
	}
	if err, ok := r.errs[rel]; ok {
		return nil, err
	}
	path, err := resolveUnderRoot(r.root, rel)
	if err != nil {
		r.errs[rel] = err
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		r.errs[rel] = err
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	r.cache[rel] = lines
	return lines, nil
}

// errFor 返回某文件的读取错误（用于「全部符号都读不到源码」时给出原因）。
func (r *sourceReader) errFor(rel string) error {
	if r == nil {
		return errors.New("codeindex: 源码读取器为空")
	}
	if err, ok := r.errs[rel]; ok {
		return err
	}
	if _, ok := r.cache[rel]; ok {
		return nil
	}
	_, err := r.lines(rel)
	return err
}

// resolveUnderRoot 把索引中的相对路径解析为磁盘路径（拒绝路径穿越）。
func resolveUnderRoot(root, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", errors.New("codeindex: 符号缺少文件路径")
	}
	slashed := normalizePath(rel)
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("codeindex: 拒绝越界路径 %q", rel)
		}
	}
	if filepath.IsAbs(slashed) {
		return filepath.Clean(slashed), nil
	}
	if strings.TrimSpace(root) == "" {
		return "", errors.New("codeindex: 未指定项目根目录")
	}
	return filepath.Join(root, filepath.FromSlash(slashed)), nil
}

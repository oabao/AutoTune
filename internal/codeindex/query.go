package codeindex

import (
	"sort"
	"strings"
)

// 本文件实现索引上的检索能力：按名检索（精确/模糊）、正/反向调用查询、调用链展开。
//
// 所有查询都返回**符号副本**，调用方可安全持有与修改；返回顺序确定（便于测试与展示）。

// Query 检索条件。
type Query struct {
	Name  string `json:"name"`  // 精确或模糊匹配符号名（支持限定名，如 math::sum）
	Fuzzy bool   `json:"fuzzy"` // true = 子串匹配，false = 精确
	Kind  string `json:"kind"`  // 可选，过滤符号类型（function / method / class / struct / interface ...）
	File  string `json:"file"`  // 可选，只在某文件内搜（支持相对路径后缀匹配）
	Limit int    `json:"limit"` // 0 = 默认 50，超过上限按上限截断
}

const (
	// defaultQueryLimit 是 Search 的默认返回条数。
	defaultQueryLimit = 50
	// maxQueryLimit 是 Search 的硬上限（防止一次查询把整个索引吐给调用方）。
	maxQueryLimit = 1000
	// defaultChainDepth 是 CallChain 在 depth <= 0 时使用的默认深度。
	defaultChainDepth = 2
	// maxChainDepth 是 CallChain 的硬上限。
	maxChainDepth = 10
	// maxCalleeExpandDepth 是跨文件上下文向下展开的最大深度。
	maxCalleeExpandDepth = 3
)

// 检索命中优先级（数值越小越优先）。
const (
	scoreExact = iota
	scorePrefix
	scoreContains
	scoreAny
)

// normalizeLimit 归一化返回条数。
func normalizeLimit(limit int) int {
	if limit <= 0 {
		return defaultQueryLimit
	}
	if limit > maxQueryLimit {
		return maxQueryLimit
	}
	return limit
}

// normalizePath 归一化路径分隔符（统一用 /，去掉 ./ 前缀）。
func normalizePath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = strings.TrimPrefix(p, "./")
	return p
}

// fileMatch 判断符号文件是否命中过滤条件（精确或路径后缀）。
func fileMatch(symFile, want string) bool {
	if want == "" {
		return true
	}
	symFile = normalizePath(symFile)
	if symFile == want {
		return true
	}
	return strings.HasSuffix(symFile, "/"+want)
}

// kindMatch 判断符号类型是否命中过滤条件（大小写不敏感，func 是 function 的别名）。
func kindMatch(symKind, want string) bool {
	if want == "" {
		return true
	}
	want = strings.ToLower(strings.TrimSpace(want))
	if want == "func" {
		want = KindFunction
	}
	return strings.EqualFold(symKind, want)
}

// Search 按条件检索符号。
//
// 排序规则：命中优先级（精确名 > 前缀 > 子串）→ 文件 → 起始行 → 符号名，
// 因此同名符号在不同文件时会按文件稳定排列。
func (idx *Index) Search(q Query) []Symbol {
	if idx == nil {
		return nil
	}
	idx.ensureReady()
	limit := normalizeLimit(q.Limit)
	name := strings.TrimSpace(q.Name)
	simple := stripQualifier(name)
	file := normalizePath(q.File)
	kind := strings.TrimSpace(q.Kind)
	lowered := strings.ToLower(name)

	idx.mu.RLock()
	defer idx.mu.RUnlock()

	type hit struct {
		sym   Symbol
		score int
	}
	hits := make([]hit, 0, 16)
	for i := range idx.flat {
		s := idx.flat[i]
		if !kindMatch(s.Kind, kind) || !fileMatch(s.File, file) {
			continue
		}
		score := scoreAny
		if name != "" {
			if !q.Fuzzy {
				if s.Name != simple && !strings.EqualFold(s.QualifiedName, name) {
					continue
				}
				score = scoreExact
			} else {
				lowerName := strings.ToLower(s.Name)
				lowerQual := strings.ToLower(s.QualifiedName)
				switch {
				case lowerName == lowered || lowerQual == lowered:
					score = scoreExact
				case strings.HasPrefix(lowerName, lowered) || strings.HasPrefix(lowerQual, lowered):
					score = scorePrefix
				case strings.Contains(lowerName, lowered) || strings.Contains(lowerQual, lowered):
					score = scoreContains
				default:
					continue
				}
			}
		}
		hits = append(hits, hit{sym: s, score: score})
	}

	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score < hits[b].score
		}
		return lessSymbol(hits[a].sym, hits[b].sym)
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Symbol, len(hits))
	for i := range hits {
		out[i] = hits[i].sym
	}
	return out
}

// CallersOf 返回直接调用 name 的符号（反向查询）。
//
// name 支持限定名与 Profile 形式（`main.compact_room` / `A::compact_room`），
// 匹配时去限定符后进行。若项目内存在多个同名符号（重载/不同文件），
// 这里会返回所有同名符号的调用方并去重——调用方可结合 Symbol.File 进一步甄别。
func (idx *Index) CallersOf(name string) []Symbol {
	if idx == nil {
		return nil
	}
	simple := stripQualifier(name)
	if simple == "" {
		return nil
	}
	idx.ensureReady()
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	out := make([]Symbol, 0, 8)
	seen := make(map[string]bool, 8)
	for _, i := range idx.reverse[simple] {
		s := idx.flat[i]
		key := symbolKey(s)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	sort.SliceStable(out, func(a, b int) bool { return lessSymbol(out[a], out[b]) })
	return out
}

// CalleesOf 返回 name 直接调用的符号。
//
// 若 name 能在限定名索引中命中（`math::sum`），只取这些符号的调用；
// 否则按简单名取全部同名符号合并调用目标。
func (idx *Index) CalleesOf(name string) []Symbol {
	if idx == nil {
		return nil
	}
	raw := strings.TrimSpace(name)
	simple := stripQualifier(raw)
	if simple == "" {
		return nil
	}
	idx.ensureReady()
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	seeds := idx.byQual[raw]
	if len(seeds) == 0 {
		seeds = idx.byName[simple]
	}
	out := make([]Symbol, 0, 8)
	seen := make(map[string]bool, 8)
	for _, seed := range seeds {
		for _, call := range idx.flat[seed].Calls {
			for _, j := range idx.byName[stripQualifier(call)] {
				s := idx.flat[j]
				key := symbolKey(s)
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, s)
			}
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return lessSymbol(out[a], out[b]) })
	return out
}

// CallChain 从 name 出发，返回深度 depth 内的调用链（去重，按 BFS 顺序）。
//
// direction = "out" 看它调用谁，"in" 看谁调用它（其它取值按 "out" 处理）。
// depth <= 0 视为默认 2，最大 10。返回值**不含起点自身**（第 1..depth 层的符号）。
func (idx *Index) CallChain(name string, depth int, direction string) []Symbol {
	if idx == nil {
		return nil
	}
	simple := stripQualifier(name)
	if simple == "" {
		return nil
	}
	if depth <= 0 {
		depth = defaultChainDepth
	}
	if depth > maxChainDepth {
		depth = maxChainDepth
	}
	inbound := strings.EqualFold(strings.TrimSpace(direction), "in")

	idx.ensureReady()
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	seeds := idx.byQual[strings.TrimSpace(name)]
	if len(seeds) == 0 {
		seeds = idx.byName[simple]
	}
	visited := make(map[int]bool, len(seeds)*4)
	frontier := make([]int, 0, len(seeds))
	for _, i := range seeds {
		if visited[i] {
			continue
		}
		visited[i] = true
		frontier = append(frontier, i)
	}

	out := make([]Symbol, 0, 16)
	for level := 0; level < depth && len(frontier) > 0; level++ {
		var next []int
		for _, cur := range frontier {
			for _, j := range idx.neighborsLocked(cur, inbound) {
				if visited[j] {
					continue
				}
				visited[j] = true
				out = append(out, idx.flat[j])
				next = append(next, j)
			}
		}
		frontier = next
	}
	return out
}

// neighborsLocked 返回一个符号在指定方向上的邻居下标（调用方须已持有读锁）。
func (idx *Index) neighborsLocked(i int, inbound bool) []int {
	if i < 0 || i >= len(idx.flat) {
		return nil
	}
	s := idx.flat[i]
	if inbound {
		return idx.reverse[stripQualifier(s.Name)]
	}
	var out []int
	seen := make(map[int]bool, len(s.Calls))
	for _, call := range s.Calls {
		for _, j := range idx.byName[stripQualifier(call)] {
			if seen[j] {
				continue
			}
			seen[j] = true
			out = append(out, j)
		}
	}
	return out
}

// KindCounts 返回符号类型分布（用于统计展示）。
func (idx *Index) KindCounts() map[string]int {
	if idx == nil {
		return nil
	}
	flat := idx.snapshot()
	counts := make(map[string]int, 8)
	for _, s := range flat {
		counts[s.Kind]++
	}
	return counts
}

// Languages 返回索引中出现的语言（按符号数量降序，用于统计展示）。
func (idx *Index) Languages() []string {
	if idx == nil {
		return nil
	}
	flat := idx.snapshot()
	counts := make(map[string]int, 4)
	for _, s := range flat {
		if s.Language != "" {
			counts[s.Language]++
		}
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.SliceStable(names, func(a, b int) bool {
		if counts[names[a]] != counts[names[b]] {
			return counts[names[a]] > counts[names[b]]
		}
		return names[a] < names[b]
	})
	return names
}

// Package codeindex 提供跨文件的代码索引与检索能力。
//
// 它解决真实大仓库（几十万行 C++ 等）上「AI 找不到该改哪里」的三个硬痛点：
//
//  1. 跨文件：热点在 a.cpp，但调用链跨 b.h / c.cpp —— 单文件模型看不到；
//  2. 反向查询：想知道「谁调用了 compact_room」—— 需要反向索引（CalledBy）；
//  3. 上下文爆炸：把整个仓库塞给 LLM 不现实 —— 需要按预算裁剪跨文件上下文。
//
// 与 internal/adapter/sourceutil 的分工：
//   - sourceutil 面向**单文件**（解析一个文件的函数/类/调用关系，切出该文件内的上下文）；
//   - codeindex 在其之上做**项目级聚合**：跨文件符号表、正/反向调用关系、按名检索、
//     跨文件上下文构建（预算控制）。
//
// sourceutil 的现有行为与本包完全解耦——本包只消费其公开 API，不修改其任何逻辑。
//
// 设计约束：
//   - 不依赖 controlplane / store 等上层包（避免循环依赖）；
//   - 不引入新依赖（标准库 + sourceutil）；
//   - 大仓库保护：MaxFiles / MaxFileSizeBytes / 超大文件与解析失败**跳过并计数**，绝不中断整体建索引。
package codeindex

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter/sourceutil"
)

// 符号类型常量（Symbol.Kind 的取值）。
const (
	KindFunction  = "function"
	KindMethod    = "method"
	KindClass     = "class"
	KindStruct    = "struct"
	KindInterface = "interface"
	KindEnum      = "enum"
	KindUnion     = "union"
)

// Symbol 索引中的一个符号（函数/方法/类/结构体/接口）。
//
// File 为**相对项目根**的路径（以 / 分隔），配合 LineStart/LineEnd 可让 AI 精确定位。
type Symbol struct {
	Name          string   `json:"name"`
	QualifiedName string   `json:"qualified_name,omitempty"`
	Kind          string   `json:"kind"` // function / method / class / struct / interface / enum / union
	File          string   `json:"file"` // 相对项目根的路径
	LineStart     int      `json:"line_start"`
	LineEnd       int      `json:"line_end"`
	Language      string   `json:"language,omitempty"`
	Owner         string   `json:"owner,omitempty"`     // 所属类/命名空间
	Calls         []string `json:"calls,omitempty"`     // 本符号调用的其它符号名
	CalledBy      []string `json:"called_by,omitempty"` // 反向索引：谁调用了我
}

// Index 项目级代码索引。
//
// 并发约定：Index 内部持有读写锁，检索方法可并发调用；但**不要按值拷贝** Index
// （始终使用 *Index），也不要并发修改导出的 Symbols / ByFile 视图（它们是只读快照）。
type Index struct {
	Root        string              `json:"root"`
	Symbols     map[string][]Symbol `json:"symbols"` // name -> 可能多个同名（不同文件）
	ByFile      map[string][]Symbol `json:"by_file"`
	Files       []string            `json:"files"`
	BuiltAt     time.Time           `json:"built_at"`
	FileCount   int                 `json:"file_count"`
	SymbolCount int                 `json:"symbol_count"`

	// SkippedCount / SkipReasons 记录建索引时「跳过」的规模与原因（大仓库保护的可观测性）。
	// 注意：excluded_dir 这一项计数的是被跳过的**目录**数，其余为被跳过的文件数。
	SkippedCount int            `json:"skipped_count"`
	SkipReasons  map[string]int `json:"skip_reasons,omitempty"`

	// 以下为内部索引（不参与 JSON 序列化）：由 flat 建立，供检索使用。
	mu      sync.RWMutex
	flat    []Symbol         // 全量符号（按 File/LineStart/Name 排序），索引的唯一真源
	byName  map[string][]int // 简单名 -> flat 下标
	byQual  map[string][]int // 限定名 -> flat 下标
	reverse map[string][]int // 被调用简单名 -> 调用方 flat 下标
}

// 建索引时跳过的原因常量（SkipReasons 的键）。
const (
	skipExcludedDir = "excluded_dir"
	skipTooLarge    = "too_large"
	skipMaxFiles    = "max_files"
	skipReadError   = "read_error"
	skipStatError   = "stat_error"
	skipWalkError   = "walk_error"
	skipSymlink     = "symlink_skipped"
	skipNoSymbols   = "no_symbols"
	skipPathError   = "path_error"
)

// LanguageByName 把语言名解析为 sourceutil 的语言预设。
//
// 返回归一化后的语言名（go / python / cpp / java），供 Symbol.Language 与默认扩展名使用。
// 目前 sourceutil 只提供这 4 种预设，其余语言返回 ok=false（由调用方显式扩展）。
func LanguageByName(name string) (lang sourceutil.Language, langName string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "go", "golang":
		return sourceutil.GoLang, "go", true
	case "python", "py", "python3":
		return sourceutil.PythonLang, "python", true
	case "cpp", "c++", "cxx", "cc", "c", "h", "hpp":
		// C 与 C++ 共用括号式函数体模型（C 无类/命名空间，正则路径完全适用）。
		return sourceutil.CppLang, "cpp", true
	case "java":
		return sourceutil.JavaLang, "java", true
	}
	return sourceutil.Language{}, "", false
}

// LanguageForFile 按文件扩展名推断语言。
func LanguageForFile(path string) (lang sourceutil.Language, langName string, ok bool) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go":
		return sourceutil.GoLang, "go", true
	case ".py":
		return sourceutil.PythonLang, "python", true
	case ".java":
		return sourceutil.JavaLang, "java", true
	case ".c", ".cc", ".cpp", ".cxx", ".c++", ".h", ".hh", ".hpp", ".hxx", ".inl", ".ipp":
		return sourceutil.CppLang, "cpp", true
	}
	return sourceutil.Language{}, "", false
}

// DefaultExtensions 返回某语言的默认索引扩展名集合。
func DefaultExtensions(langName string) []string {
	switch strings.ToLower(strings.TrimSpace(langName)) {
	case "go":
		return []string{".go"}
	case "python":
		return []string{".py"}
	case "java":
		return []string{".java"}
	case "cpp", "c":
		return []string{".cpp", ".cc", ".cxx", ".c++", ".c", ".hpp", ".hh", ".hxx", ".h", ".inl", ".ipp"}
	}
	return nil
}

// isClassKind 判断符号类型是否属于「类一族」（非 function/method）。
func isClassKind(kind string) bool {
	switch kind {
	case "", KindFunction, KindMethod:
		return false
	}
	return true
}

// displayName 返回符号的可读全名（有限定名用限定名，否则用简单名）。
func displayName(s Symbol) string {
	if s.QualifiedName != "" {
		return s.QualifiedName
	}
	return s.Name
}

// stripQualifier 去掉包/类/命名空间限定前缀与调用签名。
//
// 例：`main.parallelSum` -> `parallelSum`，`math::sum` -> `sum`，
// `obj->compact_room` -> `compact_room`，`compact_room(int)` -> `compact_room`。
func stripQualifier(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	// 去掉尾部参数列表（Profile 里可能带 `sum(int,int)` 之类）。
	if i := strings.Index(name, "("); i > 0 {
		name = name[:i]
	}
	for _, sep := range []string{"::", ".", "->", "\\"} {
		if i := strings.LastIndex(name, sep); i >= 0 {
			name = name[i+len(sep):]
		}
	}
	return strings.TrimSpace(name)
}

// lastSegment 返回限定名的最后一段（无分隔符时返回自身）。
func lastSegment(name string) string {
	return stripQualifier(name)
}

// ownerOf 从限定名推导直接归属作用域（`A::sum` -> `A`，`math::sum` -> `math`）。
func ownerOf(qualified string) string {
	q := strings.TrimSpace(qualified)
	if q == "" {
		return ""
	}
	best := -1
	for _, sep := range []string{"::", "."} {
		if i := strings.LastIndex(q, sep); i > best {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return strings.TrimSpace(q[:best])
}

// symbolKey 是符号的身份键（用于去重：同文件同限定名同行号视为同一符号）。
func symbolKey(s Symbol) string {
	return s.File + "\x00" + displayName(s) + "\x00" + strconv.Itoa(s.LineStart)
}

// lessSymbol 定义符号的确定性排序：文件 → 起始行 → 简单名 → 限定名。
func lessSymbol(a, b Symbol) bool {
	if a.File != b.File {
		return a.File < b.File
	}
	if a.LineStart != b.LineStart {
		return a.LineStart < b.LineStart
	}
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.QualifiedName < b.QualifiedName
}

// appendUnique 追加字符串并去重（保持插入顺序）。
func appendUnique(dst []string, v string) []string {
	if v == "" {
		return dst
	}
	for _, s := range dst {
		if s == v {
			return dst
		}
	}
	return append(dst, v)
}

// NewFromSymbols 用给定符号直接构建索引（不做磁盘扫描）。
//
// 用途：单元测试，以及从 JSON / 数据库恢复索引。Calls 会被保留，
// CalledBy 与内部检索索引会重新计算（避免带进过期的反向关系）。
func NewFromSymbols(root string, syms []Symbol) *Index {
	flat := make([]Symbol, 0, len(syms))
	for _, s := range syms {
		if s.Name == "" && s.QualifiedName == "" {
			continue
		}
		if s.Name == "" {
			s.Name = lastSegment(s.QualifiedName)
		}
		if s.Kind == "" {
			s.Kind = KindFunction
		}
		s.CalledBy = nil
		flat = append(flat, s)
	}
	sort.SliceStable(flat, func(i, j int) bool { return lessSymbol(flat[i], flat[j]) })
	idx := &Index{Root: root, BuiltAt: time.Now().UTC()}
	idx.finalize(flat)
	return idx
}

// ensureReady 保证内部检索索引已就绪（支持从 JSON 反序列化后直接检索）。
func (idx *Index) ensureReady() {
	if idx == nil {
		return
	}
	idx.mu.RLock()
	ready := idx.flat != nil
	idx.mu.RUnlock()
	if ready {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.flat != nil {
		return
	}
	idx.finalize(idx.collectSymbols())
}

// collectSymbols 从导出视图（Files / ByFile / Symbols）还原全量符号，按身份键去重。
func (idx *Index) collectSymbols() []Symbol {
	seen := make(map[string]bool)
	out := make([]Symbol, 0, idx.SymbolCount)
	add := func(s Symbol) {
		if s.Name == "" && s.QualifiedName == "" {
			return
		}
		if s.Name == "" {
			s.Name = lastSegment(s.QualifiedName)
		}
		if s.Kind == "" {
			s.Kind = KindFunction
		}
		key := symbolKey(s)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, s)
	}
	for _, f := range idx.Files {
		for _, s := range idx.ByFile[f] {
			add(s)
		}
	}
	for _, f := range sortedKeys(idx.ByFile) {
		for _, s := range idx.ByFile[f] {
			add(s)
		}
	}
	for _, n := range sortedKeys(idx.Symbols) {
		for _, s := range idx.Symbols[n] {
			add(s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return lessSymbol(out[i], out[j]) })
	return out
}

// sortedKeys 返回 map 的有序键（保证遍历确定性）。
func sortedKeys(m map[string][]Symbol) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// finalize 由全量符号刷新全部派生结构：Kind 修正、正/反向索引、导出视图与统计。
//
// 调用时机：Build 结束、NewFromSymbols、以及从 JSON 恢复后的首次检索。
// 注意：本函数不做加锁，调用方负责并发上下文（Build 与 NewFromSymbols 均在发布前调用）。
func (idx *Index) finalize(flat []Symbol) {
	// 1) Kind 修正：Owner 指向已知类的函数升级为 method（命名空间函数保持 function）。
	classNames := make(map[string]bool, len(flat))
	for _, s := range flat {
		if !isClassKind(s.Kind) {
			continue
		}
		classNames[s.Name] = true
		if q := lastSegment(s.QualifiedName); q != "" {
			classNames[q] = true
		}
	}
	for i := range flat {
		if flat[i].Kind == KindFunction && flat[i].Owner != "" && classNames[lastSegment(flat[i].Owner)] {
			flat[i].Kind = KindMethod
		}
	}

	// 2) 正向名索引（简单名 + 限定名）。
	byName := make(map[string][]int, len(flat))
	byQual := make(map[string][]int, len(flat))
	for i := range flat {
		byName[flat[i].Name] = append(byName[flat[i].Name], i)
		if q := flat[i].QualifiedName; q != "" {
			byQual[q] = append(byQual[q], i)
		}
	}

	// 3) 反向索引：遍历所有 Calls 填充被调用方的 CalledBy。
	reverse := make(map[string][]int, len(flat))
	for i := range flat {
		flat[i].CalledBy = nil
	}
	for i := range flat {
		for _, call := range flat[i].Calls {
			callee := stripQualifier(call)
			if callee == "" {
				continue
			}
			caller := displayName(flat[i])
			for _, j := range byName[callee] {
				flat[j].CalledBy = appendUnique(flat[j].CalledBy, caller)
			}
			reverse[callee] = append(reverse[callee], i)
		}
	}
	for k, list := range reverse {
		reverse[k] = dedupInts(list)
	}

	// 4) 导出视图 + 统计。
	symbols := make(map[string][]Symbol, len(byName))
	byFile := make(map[string][]Symbol, len(flat))
	var files []string
	kindCounts := make(map[string]int, 8)
	for i := range flat {
		symbols[flat[i].Name] = append(symbols[flat[i].Name], flat[i])
		if _, ok := byFile[flat[i].File]; !ok {
			files = append(files, flat[i].File)
		}
		byFile[flat[i].File] = append(byFile[flat[i].File], flat[i])
		kindCounts[flat[i].Kind]++
	}
	if len(idx.Files) == 0 {
		sort.Strings(files)
		idx.Files = files
	}

	idx.flat = flat
	idx.byName = byName
	idx.byQual = byQual
	idx.reverse = reverse
	idx.Symbols = symbols
	idx.ByFile = byFile
	idx.FileCount = len(idx.Files)
	idx.SymbolCount = len(flat)
	if idx.SkipReasons == nil {
		idx.SkipReasons = map[string]int{}
	}
}

// dedupInts 按出现顺序去重整数切片。
func dedupInts(in []int) []int {
	seen := make(map[int]bool, len(in))
	out := make([]int, 0, len(in))
	for _, v := range in {
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// snapshot 返回全量符号的只读快照（切片头复制，Symbol 值可用于渲染）。
func (idx *Index) snapshot() []Symbol {
	idx.ensureReady()
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.flat
}

// locate 在索引中定位给定名字的符号（限定符感知），返回 flat 下标（去重、保序）。
func (idx *Index) locate(names []string) []int {
	idx.ensureReady()
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []int
	seen := make(map[int]bool, len(names))
	add := func(list []int) {
		for _, i := range list {
			if seen[i] {
				continue
			}
			seen[i] = true
			out = append(out, i)
		}
	}
	for _, name := range names {
		raw := strings.TrimSpace(name)
		if raw == "" {
			continue
		}
		if list, ok := idx.byQual[raw]; ok {
			add(list)
			continue
		}
		add(idx.byName[stripQualifier(raw)])
	}
	return out
}

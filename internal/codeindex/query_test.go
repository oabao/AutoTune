package codeindex_test

import (
	"encoding/json"
	"testing"

	"rsi-platform/internal/codeindex"
)

// mustMarshal 序列化索引（用于模拟「索引落盘后用 JSON 恢复」）。
func mustMarshal(t *testing.T, v interface{}) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	return b
}

// mustUnmarshal 反序列化。
func mustUnmarshal(b []byte, v interface{}) error {
	return json.Unmarshal(b, v)
}

func TestSearch_ExactFuzzyKindFile(t *testing.T) {
	idx, _ := buildCpp(t)

	// 精确匹配。
	got := idx.Search(codeindex.Query{Name: "compact_room"})
	if len(got) != 1 || got[0].Name != "compact_room" {
		t.Fatalf("精确检索 compact_room 失败: %+v", got)
	}

	// 精确匹配不到（不模糊）。
	if got := idx.Search(codeindex.Query{Name: "compact"}); len(got) != 0 {
		t.Fatalf("非模糊模式不应命中子串，实际 %+v", got)
	}

	// 模糊（子串）匹配。
	got = idx.Search(codeindex.Query{Name: "compact", Fuzzy: true})
	if len(got) != 1 || got[0].Name != "compact_room" {
		t.Fatalf("模糊检索 compact 应命中 compact_room，实际 %+v", got)
	}

	// 模糊 + 大小写不敏感。
	if got := idx.Search(codeindex.Query{Name: "HELPER", Fuzzy: true}); len(got) != 1 {
		t.Fatalf("模糊检索应大小写不敏感，实际 %+v", got)
	}

	// 按 kind 过滤。
	got = idx.Search(codeindex.Query{Kind: "struct"})
	if len(got) != 1 || got[0].Name != "Room" {
		t.Fatalf("按 kind=struct 检索应只命中 Room，实际 %+v", got)
	}
	if got := idx.Search(codeindex.Query{Kind: "func"}); len(got) != 3 {
		t.Fatalf("按 kind=func 别名应命中 3 个函数，实际 %+v", got)
	}

	// 按 file 过滤（支持相对路径后缀）。
	got = idx.Search(codeindex.Query{File: "src/compact.cpp"})
	if len(got) != 2 {
		t.Fatalf("b/b.cpp 应有 2 个符号，实际 %+v", got)
	}
	if got := idx.Search(codeindex.Query{File: "compact.cpp"}); len(got) != 2 {
		t.Fatalf("文件名后缀过滤应命中 2 个符号，实际 %+v", got)
	}
	if got := idx.Search(codeindex.Query{File: "include/a.h"}); len(got) != 1 || got[0].Name != "Room" {
		t.Fatalf("a.h 应只有 Room，实际 %+v", got)
	}

	// limit 生效，且默认 limit 有值。
	all := idx.Search(codeindex.Query{})
	if len(all) < 4 {
		t.Fatalf("空条件应返回全部符号，实际 %+v", all)
	}
	if got := idx.Search(codeindex.Query{Limit: 1}); len(got) != 1 {
		t.Fatalf("limit=1 应只返回 1 个，实际 %+v", got)
	}

	// 排序确定性：重复查询结果一致。
	first := idx.Search(codeindex.Query{Fuzzy: true, Name: ""})
	second := idx.Search(codeindex.Query{Fuzzy: true, Name: ""})
	if len(first) != len(second) {
		t.Fatal("重复查询结果长度不一致")
	}
	for i := range first {
		if first[i].File != second[i].File || first[i].LineStart != second[i].LineStart {
			t.Fatalf("查询结果排序不稳定: %+v vs %+v", first[i], second[i])
		}
	}
}

func TestCallersOf_CalleesOf(t *testing.T) {
	idx, _ := buildCpp(t)

	callers := idx.CallersOf("helper")
	if len(callers) != 2 {
		t.Fatalf("helper 应有 2 个直接调用方，实际 %+v", callers)
	}
	names := map[string]bool{}
	for _, c := range callers {
		names[c.Name] = true
	}
	if !names["main"] || !names["compact_room"] {
		t.Fatalf("helper 的调用方应为 main 与 compact_room，实际 %+v", names)
	}

	// 限定符感知：传 Profile 风格的名字也能查到。
	if got := idx.CallersOf("demo.helper"); len(got) != 2 {
		t.Fatalf("带限定符的查询应去限定符后匹配，实际 %+v", got)
	}

	callees := idx.CalleesOf("main")
	if len(callees) != 2 {
		t.Fatalf("main 应有 2 个被调用符号，实际 %+v", callees)
	}
	names = map[string]bool{}
	for _, c := range callees {
		names[c.Name] = true
	}
	if !names["compact_room"] || !names["helper"] {
		t.Fatalf("main 的被调用应为 compact_room 与 helper，实际 %+v", names)
	}

	// 叶子函数没有下游。
	if got := idx.CalleesOf("helper"); len(got) != 0 {
		t.Fatalf("helper 是叶子函数，实际 %+v", got)
	}

	// 未知符号：两个方向都返回空而不是 panic。
	if got := idx.CallersOf("no_such_fn"); len(got) != 0 {
		t.Fatalf("未知符号的调用方应为空，实际 %+v", got)
	}
	if got := idx.CalleesOf("no_such_fn"); len(got) != 0 {
		t.Fatalf("未知符号的被调用应为空，实际 %+v", got)
	}
}

func TestCallChain_BothDirections(t *testing.T) {
	idx, _ := buildCpp(t)

	// out：main -> compact_room, helper
	out := idx.CallChain("main", 1, "out")
	if len(out) != 2 {
		t.Fatalf("main 的 1 层调用链应有 2 个符号，实际 %+v", out)
	}

	// out 深度 2：main -> compact_room -> helper（helper 去重，只出现一次）。
	out2 := idx.CallChain("main", 2, "out")
	if len(out2) != 2 {
		t.Fatalf("main 的 2 层调用链应去重后仍为 2 个符号，实际 %+v", out2)
	}

	// in：helper <- compact_room <- main
	in1 := idx.CallChain("helper", 1, "in")
	if len(in1) != 2 {
		t.Fatalf("helper 的 1 层反向链应有 2 个调用方，实际 %+v", in1)
	}
	in2 := idx.CallChain("helper", 2, "in")
	if len(in2) != 2 {
		t.Fatalf("helper 的 2 层反向链应去重后仍为 2 个，实际 %+v", in2)
	}

	// depth <= 0 使用默认深度；非法 direction 按 out 处理。
	if got := idx.CallChain("main", 0, ""); len(got) != 2 {
		t.Fatalf("depth=0 应使用默认深度，实际 %+v", got)
	}
	if got := idx.CallChain("main", 1, "sideways"); len(got) != 2 {
		t.Fatalf("非法 direction 应按 out 处理，实际 %+v", got)
	}
	if got := idx.CallChain("", 1, "out"); len(got) != 0 {
		t.Fatalf("空名字应返回空，实际 %+v", got)
	}
}

func TestStatsAndKindCounts(t *testing.T) {
	idx, _ := buildCpp(t)
	stats := idx.Stats("prog-1")
	if stats.ProgramID != "prog-1" || stats.FileCount != 3 || stats.SymbolCount < 4 {
		t.Fatalf("统计信息异常: %+v", stats)
	}
	if stats.Language != "cpp" {
		t.Errorf("主语言应为 cpp，实际 %q", stats.Language)
	}
	if stats.KindCounts[codeindex.KindFunction] != 3 {
		t.Errorf("function 数量应为 3，实际 %v", stats.KindCounts)
	}
	if stats.KindCounts[codeindex.KindStruct] != 1 {
		t.Errorf("struct 数量应为 1，实际 %v", stats.KindCounts)
	}
}

func TestNilIndexSafety(t *testing.T) {
	var idx *codeindex.Index
	if got := idx.Search(codeindex.Query{Name: "x"}); got != nil {
		t.Errorf("nil 索引检索应返回 nil，实际 %+v", got)
	}
	if got := idx.CallersOf("x"); got != nil {
		t.Errorf("nil 索引反向查询应返回 nil，实际 %+v", got)
	}
	if got := idx.CalleesOf("x"); got != nil {
		t.Errorf("nil 索引正向查询应返回 nil，实际 %+v", got)
	}
	if got := idx.CallChain("x", 1, "out"); got != nil {
		t.Errorf("nil 索引调用链应返回 nil，实际 %+v", got)
	}
	if got := idx.KindCounts(); got != nil {
		t.Errorf("nil 索引统计应为 nil，实际 %+v", got)
	}
}

func TestStore_PutGetDelete(t *testing.T) {
	idx, _ := buildCpp(t)
	store := codeindex.NewStore()

	if _, ok := store.Get("p1"); ok {
		t.Fatal("空 store 不应命中")
	}
	store.Put("p1", idx)
	got, ok := store.Get("p1")
	if !ok || got != idx {
		t.Fatalf("store 读取失败: ok=%t", ok)
	}
	if stats, ok := store.Stats("p1"); !ok || stats.FileCount != 3 {
		t.Fatalf("store.Stats 失败: ok=%t stats=%+v", ok, stats)
	}
	if progs := store.Programs(); len(progs) != 1 || progs[0] != "p1" {
		t.Fatalf("Programs 应含 p1，实际 %v", progs)
	}
	store.Delete("p1")
	if _, ok := store.Get("p1"); ok {
		t.Fatal("Delete 后不应命中")
	}
	// 幂等 + nil 安全。
	store.Delete("p1")
	var nilStore *codeindex.Store
	nilStore.Put("x", idx)
	if _, ok := nilStore.Get("x"); ok {
		t.Fatal("nil store 不应命中")
	}
	nilStore.Delete("x")
	if progs := nilStore.Programs(); progs != nil {
		t.Fatalf("nil store Programs 应为 nil，实际 %v", progs)
	}
}

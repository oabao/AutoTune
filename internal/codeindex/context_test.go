package codeindex_test

import (
	"strings"
	"testing"

	"rsi-platform/internal/codeindex"
)

// 本文件验证跨文件上下文构建：输出格式（文件路径 + 行号）、预算截断、调用方纳入。

func TestBuildContext_CrossFile(t *testing.T) {
	idx, root := buildCpp(t)
	text, err := codeindex.BuildContext(idx, root, []string{"main"}, codeindex.DefaultContextOptions())
	if err != nil {
		t.Fatalf("构建上下文失败: %v", err)
	}

	// 热点文件的 section 与真实源码。
	if !strings.Contains(text, "=== file: src/main.cpp ===") {
		t.Fatalf("缺少 main.cpp 的文件标注:\n%s", text)
	}
	if !strings.Contains(text, "[热点函数] main (src/main.cpp:") {
		t.Fatalf("缺少热点标注与文件行号:\n%s", text)
	}
	if !strings.Contains(text, "return compact_room(helper(2));") {
		t.Fatalf("缺少热点函数源码:\n%s", text)
	}

	// 跨文件展开：compact_room 定义在 src/compact.cpp。
	if !strings.Contains(text, "=== file: src/compact.cpp ===") {
		t.Fatalf("跨文件上下文未包含 compact.cpp:\n%s", text)
	}
	if !strings.Contains(text, "[被调用] compact_room (src/compact.cpp:") {
		t.Fatalf("缺少被调用符号标注:\n%s", text)
	}
	if !strings.Contains(text, "return helper(x) * 2;") {
		t.Fatalf("缺少被调用符号源码:\n%s", text)
	}
}

func TestBuildContext_IncludeCallers(t *testing.T) {
	idx, root := buildCpp(t)

	// 默认包含调用方：热点 compact_room 的调用方 main 应出现。
	text, err := codeindex.BuildContext(idx, root, []string{"compact_room"}, codeindex.DefaultContextOptions())
	if err != nil {
		t.Fatalf("构建上下文失败: %v", err)
	}
	if !strings.Contains(text, "[调用者] main (src/main.cpp:") {
		t.Fatalf("默认应纳入调用方 main:\n%s", text)
	}
	if !strings.Contains(text, "-> compact_room") {
		t.Fatalf("调用者应标注它调用的目标:\n%s", text)
	}

	// 显式关闭：不再出现调用方标注。
	opts := codeindex.DefaultContextOptions()
	opts.IncludeCallers = false
	opts.CallerDepth = 0
	text, err = codeindex.BuildContext(idx, root, []string{"compact_room"}, opts)
	if err != nil {
		t.Fatalf("构建上下文失败: %v", err)
	}
	if strings.Contains(text, "[调用者]") {
		t.Fatalf("关闭 IncludeCallers 后不应出现调用方:\n%s", text)
	}
	if !strings.Contains(text, "[热点函数] compact_room") {
		t.Fatalf("热点仍应保留:\n%s", text)
	}
}

func TestBuildContext_QualifiedHotspotAndRootFallback(t *testing.T) {
	idx, _ := buildCpp(t)
	// root 传空 -> 用 idx.Root；热点用限定符风格的名字。
	text, err := codeindex.BuildContext(idx, "", []string{"Room::compact_room", "main.cpp:main"}, codeindex.DefaultContextOptions())
	if err != nil {
		t.Fatalf("限定符/噪声热点应能定位: %v", err)
	}
	if !strings.Contains(text, "compact_room") || !strings.Contains(text, "main") {
		t.Fatalf("热点定位失败:\n%s", text)
	}
}

func TestBuildContext_Stats(t *testing.T) {
	idx, root := buildCpp(t)
	text, stats, err := codeindex.BuildContextWithStats(idx, root, []string{"main"}, codeindex.DefaultContextOptions())
	if err != nil {
		t.Fatalf("构建上下文失败: %v", err)
	}
	if stats.SymbolsIncluded < 2 {
		t.Errorf("应至少包含热点与被调用符号，实际 %d", stats.SymbolsIncluded)
	}
	if stats.FilesIncluded < 2 {
		t.Errorf("应跨至少 2 个文件，实际 %d", stats.FilesIncluded)
	}
	if stats.Bytes != len(text) {
		t.Errorf("统计字节数应与输出一致: %d vs %d", stats.Bytes, len(text))
	}
	if stats.Truncated {
		t.Errorf("默认预算下不应截断: %+v", stats)
	}
}

func TestBuildContext_MaxSymbolsBudget(t *testing.T) {
	idx, root := buildCpp(t)
	opts := codeindex.DefaultContextOptions()
	opts.MaxSymbols = 1

	text, stats, err := codeindex.BuildContextWithStats(idx, root, []string{"main"}, opts)
	if err != nil {
		t.Fatalf("构建上下文失败: %v", err)
	}
	if stats.SymbolsIncluded != 1 {
		t.Fatalf("MaxSymbols=1 应只含 1 个符号，实际 %d", stats.SymbolsIncluded)
	}
	if !stats.Truncated {
		t.Fatal("超预算应标记 Truncated")
	}
	if !strings.Contains(text, "[热点函数] main") {
		t.Fatalf("预算优先保留热点:\n%s", text)
	}
	if strings.Contains(text, "[被调用]") {
		t.Fatalf("预算用尽后不应再有被调用符号:\n%s", text)
	}
}

func TestBuildContext_MaxBytesBudget(t *testing.T) {
	idx, root := buildCpp(t)
	opts := codeindex.DefaultContextOptions()
	opts.MaxBytes = 200

	text, stats, err := codeindex.BuildContextWithStats(idx, root, []string{"main"}, opts)
	if err != nil {
		t.Fatalf("构建上下文失败: %v", err)
	}
	if len(text) > opts.MaxBytes {
		t.Fatalf("输出 %d 字节超过预算 %d", len(text), opts.MaxBytes)
	}
	if !stats.Truncated {
		t.Fatal("字节超预算应标记 Truncated")
	}
	if stats.Bytes > opts.MaxBytes {
		t.Fatalf("统计字节数超过预算: %d > %d", stats.Bytes, opts.MaxBytes)
	}
	if !strings.Contains(text, "# 代码索引上下文") {
		t.Fatalf("应保留头部信息:\n%s", text)
	}
}

func TestBuildContext_UnknownHotspot(t *testing.T) {
	idx, root := buildCpp(t)
	if _, err := codeindex.BuildContext(idx, root, []string{"no_such_fn"}, codeindex.DefaultContextOptions()); err == nil {
		t.Fatal("热点未命中应返回错误")
	}
	if _, err := codeindex.BuildContext(nil, root, []string{"main"}, codeindex.DefaultContextOptions()); err == nil {
		t.Fatal("nil 索引应返回错误")
	}
}

func TestBuildContext_MissingSourceFile(t *testing.T) {
	// 索引里有符号但磁盘文件已删除：应跳过而不是崩溃。
	idx := codeindex.NewFromSymbols("/nonexistent-root", []codeindex.Symbol{
		{Name: "gone", File: "gone.cpp", LineStart: 1, LineEnd: 2, Kind: codeindex.KindFunction},
	})
	if _, err := codeindex.BuildContext(idx, "/nonexistent-root", []string{"gone"}, codeindex.DefaultContextOptions()); err == nil {
		t.Fatal("源码全部不可读时应返回错误")
	}
}

func TestBuildContext_RejectsPathTraversal(t *testing.T) {
	idx := codeindex.NewFromSymbols("/tmp", []codeindex.Symbol{
		{Name: "evil", File: "../../etc/passwd", LineStart: 1, LineEnd: 2, Kind: codeindex.KindFunction},
	})
	if _, err := codeindex.BuildContext(idx, "/tmp", []string{"evil"}, codeindex.DefaultContextOptions()); err == nil {
		t.Fatal("越界路径应被拒绝")
	}
}

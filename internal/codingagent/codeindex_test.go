package codingagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/codeindex"
)

// 本文件验证「代码索引 → prompt」的可选接线（不启用时必须完全不影响既有行为）。

// writeIndexProject 造一个两文件的假项目并建立索引。
func writeIndexProject(t *testing.T) *codeindex.Index {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"a.cpp": `int helper(int v) {
    return v + 1;
}

int compact_room(int x) {
    return helper(x) * 2;
}
`,
		"main.cpp": `int main() {
    return compact_room(2);
}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatalf("写入假项目失败: %v", err)
		}
	}
	lang, _, ok := codeindex.LanguageByName("cpp")
	if !ok {
		t.Fatal("cpp 语言预设缺失")
	}
	idx, err := codeindex.Build(root, lang, codeindex.BuildOptions{})
	if err != nil {
		t.Fatalf("建立索引失败: %v", err)
	}
	return idx
}

func TestWithIndexContext_NoIndexKeepsTask(t *testing.T) {
	c := &Client{bin: "claude"}
	const task = "把 compact_room 改快一点"
	if got := c.withIndexContext(task); got != task {
		t.Fatalf("未注入索引时不应改动任务，got %q", got)
	}
	var nilClient *Client
	if got := nilClient.withIndexContext(task); got != task {
		t.Fatalf("nil client 不应改动任务，got %q", got)
	}
	if idx := nilClient.Index(); idx != nil {
		t.Fatalf("nil client 的 Index 应为 nil")
	}
}

func TestWithIndexContext_PrependsCrossFileContext(t *testing.T) {
	idx := writeIndexProject(t)
	c := &Client{bin: "claude"}
	c.SetIndex(idx)
	c.SetHotspots([]string{"compact_room"})

	got := c.withIndexContext("把 compact_room 改快一点")
	if !strings.HasPrefix(got, "## 代码索引上下文") {
		t.Fatalf("应在任务前附加索引上下文，got %q", got)
	}
	if !strings.Contains(got, "=== file: a.cpp ===") {
		t.Fatalf("上下文应含热点所在文件:\n%s", got)
	}
	if !strings.Contains(got, "return helper(x) * 2;") {
		t.Fatalf("上下文应含热点源码:\n%s", got)
	}
	if !strings.Contains(got, "## 任务") || !strings.Contains(got, "把 compact_room 改快一点") {
		t.Fatalf("原任务必须保留:\n%s", got)
	}
}

func TestWithIndexContext_DerivesHotspotsFromTask(t *testing.T) {
	idx := writeIndexProject(t)
	c := &Client{bin: "claude"}
	c.SetIndex(idx)

	// 未显式设置热点：应从任务文本里识别出 compact_room。
	got := c.withIndexContext("请优化 compact_room 的实现")
	if !strings.Contains(got, "## 代码索引上下文") {
		t.Fatalf("应自动推导热点并附加上下文:\n%s", got)
	}
	if !strings.Contains(got, "[热点函数] compact_room") {
		t.Fatalf("自动推导的热点应为 compact_room:\n%s", got)
	}
}

func TestWithIndexContext_NoHotspotKeepsTask(t *testing.T) {
	idx := writeIndexProject(t)
	c := &Client{bin: "claude"}
	c.SetIndex(idx)
	const task = "整体优化一下性能"
	if got := c.withIndexContext(task); got != task {
		t.Fatalf("任务中无索引符号时应原样返回，got %q", got)
	}
}

func TestDeriveHotspots_QualifiedAndNoise(t *testing.T) {
	idx := writeIndexProject(t)
	got := deriveHotspots(idx, "看看 of to demo.compact_room 和 helper() 与 unknown_symbol 的关系")
	names := map[string]bool{}
	for _, n := range got {
		names[n] = true
	}
	if !names["helper"] {
		t.Errorf("应识别 helper，got %v", got)
	}
	for _, noise := range []string{"of", "to", "unknown_symbol"} {
		if names[noise] {
			t.Errorf("噪声/未知符号不应作为热点: %q，got %v", noise, got)
		}
	}
	if len(got) > maxDerivedHotspots {
		t.Errorf("热点数应不超过 %d，got %v", maxDerivedHotspots, got)
	}
}

func TestTokenizeTask(t *testing.T) {
	tokens := tokenizeTask("优化 A::compact_room 与 main.cpp 里的 helper(2)。")
	want := map[string]bool{"A::compact_room": true, "main.cpp": true, "helper": true, "2": true}
	for _, tok := range tokens {
		if !want[tok] {
			t.Errorf("出现未预期的 token: %q（全部 %v）", tok, tokens)
		}
		delete(want, tok)
	}
	for missing := range want {
		t.Errorf("缺少 token: %q（实际 %v）", missing, tokens)
	}
}

func TestSetHotspots_DedupAndTrim(t *testing.T) {
	c := &Client{bin: "claude"}
	c.SetHotspots([]string{" a ", "a", "", "b"})
	if len(c.hotspots) != 2 || c.hotspots[0] != "a" || c.hotspots[1] != "b" {
		t.Fatalf("SetHotspots 应去空去重，got %v", c.hotspots)
	}
}

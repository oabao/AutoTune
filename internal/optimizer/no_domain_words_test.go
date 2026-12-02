package optimizer

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// 本测试把「RSI Core 不依赖任何具体领域实现」从约定变成可执行断言（设计 C9 / F-补2）。
//
// 与 internal/benchmark/no_domain_words_test.go 是同一套规则的两份入口：核心层的
// benchmark（采集/聚合）与 optimizer（决策环）都必须与领域无关，任一包泄漏领域词
// 都会让平台退化成某个系统的定制工具，因此不能只守一边。
//
// # 为什么需要它
//
// serve 模式引入压测后，最容易被顺手写进核心层的就是领域词汇（「顺手把 checksum 叫成
// row_count」）。一旦写进来，平台就从「通用调优平台」退化成一个特定系统的定制工具，
// 而这种退化**不会**以编译错误或测试失败的形式暴露——只会在某天变成「为什么换个项目
// 就不适用了」。所以把它做成 CI 断言。
//
// # 扫描什么
//
// 包内全部 .go 文件的**注释 + 字符串字面量 + 标识符**（全部文本）。注释必须扫：
// 注释是下一个人的设计输入，写「某系统的 compaction 有变化」同样会把领域假设带进来。
// 跳过 *_test.go（测试需要构造违规样例，见下方自检用例）与被扫描文件自身。
//
// # 匹配规则（避免误伤是关键）
//
//   - **大小写敏感**：只匹配小写形式。`Rows` / `RowCount` 不命中，`rows` 命中；
//   - **词边界**：`_` 与标点视为边界，字母/数字不算边界。因此 `foo_row_bar` 命中 `row`，
//     而 `arrow` / `narrow` 不命中，`rowIndex` 也不命中（驼峰里的字母算同一个词）；
//   - **优先改名而不是豁免**：白名单是最后手段，且每条都要写理由（当前为空）。

// domainWordDenylist 是禁词表（F-补2 定稿）。
var domainWordDenylist = []string{
	// 数据/查询域
	"query", "queries",
	"sql",
	"table", "tables",
	"row", "rows",
	"column", "columns",
	"lookup",
	"scan", "scans",
	"join", "joins",
	"compaction",
	"buffer_pool",
	"seq_scan", "index_scan",
	"primary_key", "foreign_key",
	// 消息/流式域（设计 F-补2：归档、订阅、组消费这三类词一旦出现，说明核心层
	// 已经假设了「被优化的对象是某种消息中间件」）
	"partition", "topic", "broker",
}

// domainWordHit 是一条违规命中。
type domainWordHit struct {
	// Line 是 1-based 行号。
	Line int
	// Word 是命中的禁词。
	Word string
	// Text 是命中所在的整行（截断到可读长度，便于定位）。
	Text string
}

// TestOptimizerPackageHasNoDomainWords 扫描 internal/optimizer 包源码。
//
// optimizer 与 benchmark 同属平台核心层（决策环本身必须与领域无关：搜索什么、
// 比较什么、淘汰什么，不能假设被优化的对象是某种特定系统），因此两边各有一份守卫入口。
func TestOptimizerPackageHasNoDomainWords(t *testing.T) {
	violations, err := scanDomainWords(".", domainWordDenylist, "no_domain_words_test.go")
	if err != nil {
		t.Fatalf("扫描包目录失败: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("optimizer 包出现领域词汇（平台会退化成某个系统的定制工具），请改名而不是加白名单：\n%s",
			strings.Join(violations, "\n"))
	}
}

// TestDomainWordGuardCatchesRealViolation 是守卫的自检用例。
//
// 没有它，词表写错（例如拼成 "compation"）或正则写错（例如加了 (?i) 又加了 \b 边界导致
// 永远不命中）时，守卫会「永远绿」——一个永远通过的断言比没有断言更危险，因为它会让人
// 以为约束已经被守住了。
func TestDomainWordGuardCatchesRealViolation(t *testing.T) {
	text := strings.Join([]string{
		"package demo",
		"",
		"// 某系统的 compaction 策略有变化，这里顺手记一笔",
		"var compactionInterval = 1",
		"",
		"func handle(row int) int {",
		"\treturn row + compactionInterval",
		"}",
	}, "\n")
	hits := domainWordHits(text, domainWordDenylist)
	if len(hits) == 0 {
		t.Fatal("守卫没有抓到 compaction：词表或匹配规则写错了（一个永远通过的守卫毫无价值）")
	}
	found := map[string]int{}
	for _, hit := range hits {
		found[hit.Word] = hit.Line
	}
	if _, ok := found["compaction"]; !ok {
		t.Fatalf("应抓到注释与标识符里的 compaction，实际命中：%v", found)
	}
	if _, ok := found["row"]; !ok {
		t.Fatalf("应抓到标识符里的 row，实际命中：%v", found)
	}
	if line := found["compaction"]; line != 3 {
		t.Fatalf("compaction 应命中第 3 行（1-based），实际第 %d 行", line)
	}
}

// TestDomainWordGuardCatchesViolationInFile 让自检覆盖「真的去读文件」的那条路径。
func TestDomainWordGuardCatchesViolationInFile(t *testing.T) {
	dir := t.TempDir()
	body := "package demo\n\n// 参考某系统的 buffer_pool 参数\nvar x = 1\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.go"), []byte(body), 0o600); err != nil {
		t.Fatalf("写入样例文件失败: %v", err)
	}
	violations, err := scanDomainWords(dir, domainWordDenylist, "no_domain_words_test.go")
	if err != nil {
		t.Fatalf("扫描临时目录失败: %v", err)
	}
	if len(violations) == 0 {
		t.Fatal("守卫没有抓到文件里的 buffer_pool")
	}
	if !strings.Contains(violations[0], "sample.go:3") {
		t.Fatalf("违规信息应带「文件名:行号」，实际：%s", violations[0])
	}
}

// TestDomainWordGuardIgnoresLookalikes 断言匹配规则不会误伤。
//
// `row` 是最容易误伤的词（arrow / narrow / Rows），也是最该守的词——它是「矩阵被写成
// 数据表」的典型信号。两边都要测，否则守卫要么形同虚设、要么天天误报被注释掉。
func TestDomainWordGuardIgnoresLookalikes(t *testing.T) {
	text := strings.Join([]string{
		"var arrow = 1",
		"var narrow = 2",
		"var Rows = 3",
		"var RowCount = 4",
		"var rowIndex = 5",
		"var scanner = 6",
		"var joined = 7",
	}, "\n")
	if hits := domainWordHits(text, domainWordDenylist); len(hits) != 0 {
		words := make([]string, 0, len(hits))
		for _, hit := range hits {
			words = append(words, hit.Word+"@"+hit.Text)
		}
		t.Fatalf("不应误伤 %s", strings.Join(words, "; "))
	}
}

// TestDomainWordGuardTreatsUnderscoreAsBoundary 断言 `_` 被当作词边界。
func TestDomainWordGuardTreatsUnderscoreAsBoundary(t *testing.T) {
	hits := domainWordHits("var foo_rows_per_sec = 1", domainWordDenylist)
	if len(hits) == 0 {
		t.Fatal("foo_rows_per_sec 里的 rows 应命中（下划线是词边界）")
	}
	if hits[0].Word != "rows" {
		t.Fatalf("应命中 rows，实际 %q", hits[0].Word)
	}
}

// scanDomainWords 扫描 dir 下全部 .go 文件，返回「文件:行 禁词」形式的违规清单。
func scanDomainWords(dir string, forbidden []string, selfName string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	violations := make([]string, 0, 4)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || name == selfName || strings.HasSuffix(name, "_test.go") {
			continue
		}
		blob, readErr := os.ReadFile(filepath.Join(dir, name))
		if readErr != nil {
			return nil, readErr
		}
		for _, hit := range domainWordHits(string(blob), forbidden) {
			violations = append(violations, name+":"+strconv.Itoa(hit.Line)+": 禁词 "+hit.Word+" → "+strings.TrimSpace(hit.Text))
		}
	}
	return violations, nil
}

// domainWordHits 按「大小写敏感 + 词边界（字母/数字之外都是边界）」找出全部命中。
//
// 不用 `\b`：Go 的 `\b` 把「字母/数字/下划线」都算作词字符，`foo_row_bar` 里的 row
// 两侧都是下划线，用 `\b` 反而**不**命中——而它恰恰是最典型的一种写法。
func domainWordHits(text string, forbidden []string) []domainWordHit {
	if text == "" {
		return nil
	}
	hits := make([]domainWordHit, 0, 4)
	for _, word := range forbidden {
		if word == "" {
			continue
		}
		offset := 0
		for {
			rel := strings.Index(text[offset:], word)
			if rel < 0 {
				break
			}
			pos := offset + rel
			offset = pos + len(word)
			if !isDomainWordBoundary(text, pos-1) || !isDomainWordBoundary(text, pos+len(word)) {
				continue
			}
			hits = append(hits, domainWordHit{
				Line: lineNumberAt(text, pos),
				Word: word,
				Text: lineTextAt(text, pos),
			})
		}
	}
	return hits
}

// isDomainWordBoundary 判断 index 处是否是词边界（越界视为边界）。
func isDomainWordBoundary(text string, index int) bool {
	if index < 0 || index >= len(text) {
		return true
	}
	c := text[index]
	isDigit := c >= '0' && c <= '9'
	isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	return !isDigit && !isLetter
}

// lineNumberAt 返回字节偏移对应的 1-based 行号。
func lineNumberAt(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	return strings.Count(text[:pos], "\n") + 1
}

// lineTextAt 返回字节偏移所在的整行文本。
func lineTextAt(text string, pos int) string {
	start := strings.LastIndexByte(text[:pos], '\n') + 1
	end := strings.IndexByte(text[pos:], '\n')
	if end < 0 {
		return text[start:]
	}
	return text[start : pos+end]
}

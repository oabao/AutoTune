package adapter

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// 本文件守住 P1e #30 的**判据 A**：`internal/adapter` 下每个目录都必须显式表态
// —— 要么声明实现了 DependencyObserver，要么在例外清单里写明为什么它不是适配器。
//
// # 为什么需要它
//
// `DependencyObserver` 是**可选接口**（`dependency.go`），不在 `sdk.go` 的 `Adapter`
// 方法集里。现有 10 个适配器都有编译期断言 `var _ adapter.DependencyObserver = ...`，
// 所以**删掉实现会编译不过**（自愈）。但**新增一个适配器目录时，没有任何机制要求它表态** ——
// 它可以既不实现、也不写断言，而全仓测试仍全绿。
//
// # 这条判据能证明什么，不能证明什么
//
// 能证明：每个目录**声明了要实现**（编译期断言存在，写错会编译失败）。
// **不能**证明：实现是有意义的。`adapter.NoExternalDependencyFacts()` 返回空切片，
// 而它的文档明确写着「本函数绝不能用来表达『无法观测』」—— 空返回的正规含义是
// 「观测过了，没有外部依赖」，对纯计算的语言类适配器是**正确**的实现。
//
// ⇒ 任何要求「返回值非空」的判据都是错的。判据的能力上界是「声明了要实现」。
//
// # 判据的主语怎么产生
//
// 磁盘枚举（`os.ReadDir`），不解析 AST、不用 `bootstrap.Instances()`。
// 后者是**手写清单**（`bootstrap.go` 里 10 个 `New()` 逐个列出），用它当主语
// 等于把「新增自动纳入」换成「另一份需要人维护的清单」，只是多包了一层。
var dependencyObserverDirExceptions = map[string]string{
	"bootstrap":  "组合根：负责把内置适配器注册进 Registry，本身不实现 Adapter",
	"sourceutil": "工具包：给源码优化适配器复用的辅助函数，本身不实现 Adapter",
	"remote": "运行时注入 Type（external_manifest.go / manager.go 从外部 manifest / DB 行取），" +
		"静态无 Type 声明 —— 这是设计使然，不是缺陷；见 docs/governance/p1e-design.md §3.1 的边界表",
}

// dependencyObserverAssertRe 匹配编译期断言。
//
// # 为什么先剔注释行、再压平空白，而不是逐行带行首锚匹配
//
// 两个要求同时成立，逐行匹配满足不了第二个：
//
//  1. **注释形式的示例不得命中** —— `dependency.go` 里有一行
//     `//		var _ adapter.DependencyObserver = (*Adapter)(nil)`，
//     用 `strings.Contains` 会把它当真断言（命中到示例文本那一类错误）。
//  2. **多行断言必须命中** —— 下面这种写法是合法 Go，且 gofmt 不会合并：
//     ```
//     var _ adapter.DependencyObserver =
//     (*KotlinAdapter)(nil)
//     ```
//     逐行匹配时两行都不中 ⇒ 一个**合法**适配器被判红（假红）。
//
// 正解：先**整行剔除注释**（行首 `//`），再**压平全部空白**，然后**不锚行首**地匹配。
// 行首锚原本的目的是「排除注释」，而不是「排除换行」—— 注释剔除后它就不再必需。
// 压平后 `var _ X =\n (*T)(nil)` 变成 `var _ X = (*T)(nil)`，一次匹配即中。
//
// 同时兼容两种写法：`var _ X = ...` 与 `var (...)` 分组内的 `_ X = ...`，
// 以及 `(*Adapter)` / `(*GoAdapter)` 这类不同的接收者类型名。
var dependencyObserverAssertRe = regexp.MustCompile(
	`(?:^|\s)(?:var\s+)?_\s+adapter\.DependencyObserver\s*=\s*\(\*[A-Za-z0-9_.]+\)\(nil\)`)

// blockCommentRe 匹配块注释 `/* … */`（含跨行，`(?s)` 让 `.` 匹配换行）。
//
// 为什么必须单独处理：本函数只剔「行首 `//` 的整行」，而块注释里的示例声明
// 在压平空白后照样能被断言正则匹配上 ⇒ 一个只有块注释示例的目录会被判「已声明」（假绿）。
// 实测反例（不要删掉这个说明，它是这条处理存在的理由）：
//
//	package x
//	/*
//	var _ adapter.DependencyObserver = (*BlockAdapter)(nil)
//	*/
//
// 上例没有任何真断言，但它曾是 GREEN。
var blockCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)

// hasDependencyObserverAssert 判断一段 Go 源码里是否有编译期断言。
//
// 它**只做三步**：剔块注释 → 剔行首 `//` 整行 → 压平空白 → 整段匹配。
// 见 dependencyObserverAssertRe 与 blockCommentRe 的说明。
//
// 正因为「只做这三步」，它的**能力上界**可以自己推出来 —— 凡是不属于
// 「块注释 / 行首 `//`」这两种载体的**示例文本**都不会被剔除，例如：
//
//	s := "var _ adapter.DependencyObserver = (*T)(nil)"   // 双引号字符串
//	s := `var _ adapter.DependencyObserver = (*T)(nil)`   // 反引号原始字符串
//
// 二者在真实代码里不出现；若出现，本判据会判为「已声明」（假绿）。
// ⇒ **能力上界是「声明存在」，不是「声明有效」。** 这与文件头的
// 「不能证明实现是有意义的」是同一个上界，登记为已知边界，不逐个载体追。
//
// 为什么写成「只做了三步」而不是「不支持字符串」：正向表述让读者能自己
// 推出所有漏网形态，否定式只能让人确认被点名的那一个。
func hasDependencyObserverAssert(src string) bool {
	src = blockCommentRe.ReplaceAllString(src, " ") // 先剔块注释，否则压平后它会冒充真断言
	var code strings.Builder
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue // 整行注释：示例代码不得冒充真断言
		}
		code.WriteString(line)
		code.WriteByte('\n')
	}
	return dependencyObserverAssertRe.MatchString(strings.Join(strings.Fields(code.String()), " "))
}

// minAdapterDirs 是判据的**地板**：当前 internal/adapter 下有 13 个目录。
//
// 用 `>=` 而不是 `==` 是有意的：新增一个**合格**适配器目录会让实际值变大，
// 那是允许的（它会同时被下面的逐目录检查覆盖）。地板只用来防「遍历没扫到东西」——
// 目录被误删、走错路径、或 ReadDir 失败时，N 会掉下来，判据必须红。
const minAdapterDirs = 13

// TestEveryAdapterDirDeclaresDependencyObserver 遍历 internal/adapter 的每个子目录，
// 要求它「有编译期断言」或「在例外清单里」，二者必居其一。
//
// 活性证明（负向对照）：
//   - 删掉任一适配器 dependency.go 里的断言 ⇒ 该目录掉进 unexpected ⇒ 红
//   - 新建一个目录（不放断言）⇒ 掉进 unexpected ⇒ 红
//   - 把 remote 从例外清单移除 ⇒ 它掉进 unexpected ⇒ 红
//
// 反例（不得触发）：
//   - 往例外清单里加一个有断言的新适配器目录 ⇒ 仍绿（不影响）
//   - 新增一个带断言的语言类适配器 ⇒ 仍绿（N 变大，地板仍满足）
func TestEveryAdapterDirDeclaresDependencyObserver(t *testing.T) {
	// 1) 主语：磁盘上的子目录（不依赖任何 import 或手写清单）
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("读取 internal/adapter 目录失败: %v", err)
	}
	var dirs []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		switch e.Name() {
		case "testdata", "vendor":
			continue
		}
		dirs = append(dirs, e.Name())
	}
	sort.Strings(dirs)

	// 2) 每个目录内是否含编译期断言（只看非测试 .go 文件，复用同包既有 helper）
	asserted := make(map[string]bool, len(dirs))
	walkGoFiles(t, ".", func(rel, src string) {
		top, _, ok := strings.Cut(rel, "/")
		if !ok || top == rel {
			return // 顶层 .go 文件，不属于任何适配器目录
		}
		if asserted[top] {
			return
		}
		if hasDependencyObserverAssert(src) {
			asserted[top] = true
		}
	})

	// 3) 分类：declared / excepted / unexpected
	var declared, excepted, unexpected []string
	for _, d := range dirs {
		switch {
		case asserted[d]:
			declared = append(declared, d)
		case dependencyObserverDirExceptions[d] != "":
			excepted = append(excepted, d)
		default:
			unexpected = append(unexpected, d)
		}
	}

	// 4) 汇报扫描规模 —— 让「扫了什么」可见。没有这一行，判据绿了也
	// 无法区分「都合格」与「什么都没扫到」。
	t.Logf("扫描 %d 个目录：%d 声明 DependencyObserver，%d 例外",
		len(dirs), len(declared), len(excepted))
	t.Logf("  已声明：%s", strings.Join(declared, " "))
	if len(excepted) > 0 {
		t.Logf("  例外  ：%s", strings.Join(excepted, " "))
	}

	// 5) 地板：防判据因遍历失败/目录被删而静默变空
	if len(dirs) < minAdapterDirs {
		t.Fatalf("只扫到 %d 个目录（地板 %d）—— 遍历路径或目录结构变了，"+
			"判据已不可信；请先修判据再看结果", len(dirs), minAdapterDirs)
	}

	// 6) 例外清单自身不得有过期条目。
	//
	// 为什么必须查：名单里的条目如果指向一个已不存在的目录，它就成了「死项」——
	// 平时无害，但如果将来有个**适配器**用了同一个名字（比如 sourceutil 被改成
	// 一个真适配器），它会被这条死项**静默放行**，而判据看起来完全正常。
	// 死项不会自己消失，只会随重命名越积越多。
	dirSet := make(map[string]bool, len(dirs))
	for _, d := range dirs {
		dirSet[d] = true
	}
	var stale []string
	for name := range dependencyObserverDirExceptions {
		if !dirSet[name] {
			stale = append(stale, name)
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("例外清单里有 %d 个条目指向不存在的目录：%v\n"+
			"它们会静默放行未来任何同名目录（包括真适配器）。请删掉这些条目，"+
			"或修正目录名。", len(stale), stale)
	}

	// 7) 例外清单与断言集合**不得有交集**。
	//
	// 为什么必须查：分类逻辑里 `case asserted[d]` 在 `case 例外清单` 之前命中，
	// 所以一个**已经补上断言**的目录如果还留在例外清单里，它会被判为 declared、
	// 判据仍然绿 —— 而那条例外条目已经成了**永久误导的死说明**。
	// 这正是本条判据想消灭的「人工清单腐烂」，只换了腐烂点。
	//
	// 这条断言验的是「清单里每一条都还成立」，比「理由写得好不好」硬得多。
	var both []string
	for _, d := range declared {
		if _, ok := dependencyObserverDirExceptions[d]; ok {
			both = append(both, d)
		}
	}
	if len(both) > 0 {
		sort.Strings(both)
		t.Fatalf("以下 %d 个目录**既有断言又在例外清单里**：%v\n"+
			"分类逻辑会判它为 declared，判据仍绿，而例外条目已成误导死说明。\n"+
			"请从 dependencyObserverDirExceptions 里删掉这些条目。",
			len(both), both)
	}

	// 8) 主断言：没有「既不断言、也不在例外清单」的目录
	if len(unexpected) > 0 {
		var b strings.Builder
		for _, d := range unexpected {
			b.WriteString("\n  - internal/adapter/" + d)
		}
		t.Fatalf("以下 %d 个目录既没有 `_ adapter.DependencyObserver` 编译期断言，"+
			"也不在例外清单里：%s\n\n"+
			"`DependencyObserver` 是可选接口，缺了不会编译失败，所以要显式表态：\n"+
			"  1. 若它是适配器 ⇒ 在其 dependency.go 里加\n"+
			"       var _ adapter.DependencyObserver = (*<YourAdapter>)(nil)\n"+
			"     并实现 ObserveDependencies（纯计算负载可返回 adapter.NoExternalDependencyFacts()）\n"+
			"  2. 若它不是适配器（组合根/工具包等）⇒ 在 dependencyObserverDirExceptions 里\n"+
			"     登记该目录并写清理由\n"+
			"不要为了让本条变绿而删目录或改判据。",
			len(unexpected), b.String())
	}
}

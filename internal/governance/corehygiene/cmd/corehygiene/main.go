// corehygiene 是 Core 卫生守卫的命令行入口（与门禁同一口径）。
//
// 判定逻辑只有一个真相源：internal/governance/corehygiene.Check。本命令不重新实现任何口径，
// 它只把 Check 的报告打成人读的汇总或机器可解析的逐文件表 —— 这样「命令行数字」与「门禁数字」
// 结构性不可能不一致。
//
// 用法：
//
//	corehygiene                       # 汇总
//	corehygiene --by-file             # 逐文件 TSV（首行表头，末行 TOTAL）
//	corehygiene --root /path/to/repo  # 指定扫描根（等价 --root=/path/to/repo）
//
// 退出码（docs/governance/p7b-design.md §4 Q4）：
//
//	0  PASS（违规 0 条且禁止依赖边 0 条）
//	3  FAIL（Core 存在产品名违规或禁止依赖边 —— 判定完成了，结论是不通过）
//	1  ERROR（无法判定：口径不符 / 0 文件 / 缺目录 / 目录空壳 / 解析失败 / 依赖图扫不动）
//	2  用法错误（未知参数 / 位置参数 / 缺值 / --root 不可用）
//
// ★ 为什么 FAIL 必须非 0：P7b 起 CLI 与门禁同口径。若 FAIL 仍 exit 0，
// 「fail 模式」在命令行这条路径上就是假的 —— 谁按老习惯跑 `corehygiene | grep status=`
// 验收，会看到 exit 0 而误判做完，出现「CLI 绿、门禁红」的分裂。
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"rsi-platform/internal/governance/corehygiene"
)

// 退出码。消费点：parseArgs / main 的 os.Exit；main_test.go 用构建后的二进制逐条验收。
const (
	exitOK        = 0 // PASS：违规 0 条且禁止依赖边 0 条
	exitUndecided = 1 // 无法判定（ERROR）
	exitUsage     = 2 // 用法错误
	exitFail      = 3 // FAIL：判定完成，结论是不通过
)

// exitHelp 是内部标记：-h/--help 已经处理完，main 直接返回 0。
// 消费点：main 的 switch。
const exitHelp = -1

// usage 是用法说明。消费点：parseArgs 的错误路径（stderr）与 -h（stdout）。
const usage = `用法: corehygiene [--root PATH] [--by-file]

  --root PATH   扫描根目录（默认 "."），也接受 --root=PATH
  --by-file     输出逐文件 TSV（首行 # kind/path/ident/comment/string，末行 TOTAL）

退出码: 0 PASS / 3 FAIL / 1 无法判定 / 2 用法错误`

// byFileHeader 是 --by-file 的固定表头（与 scripts/prototype/corescan 一致，便于对账）。
//
// 消费点：printByFile；main_test.go 的首行断言。
const byFileHeader = "# kind\tpath\tident\tcomment\tstring"

// cliOptions 是解析后的参数。
//
// 消费点：main。
type cliOptions struct {
	// Root 扫描根（默认 "."）。
	// 消费点：main 的 filepath.Abs + Check。
	Root string
	// ByFile 是否输出逐文件 TSV。
	// 消费点：main 的输出分派（TSV vs 汇总）。
	ByFile bool
}

func main() {
	opts, code := parseArgs(os.Args[1:])
	switch code {
	case exitHelp:
		return
	case exitOK:
	default:
		os.Exit(code)
	}

	abs, err := filepath.Abs(opts.Root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "corehygiene: 解析根目录失败: %v\n", err)
		os.Exit(exitUndecided)
	}
	// ★ 必须在进 Check 之前预检：`--root` 打错属于**用法错误**（exit 2），
	// 不能一路走到 Check 才报，更不能被读成 ErrNoCoreFiles（那是「仓库/环境坏了」）。
	if st, statErr := os.Stat(abs); statErr != nil || !st.IsDir() {
		fmt.Fprintf(os.Stderr, "corehygiene: 根目录不可用: %s\n", abs)
		os.Exit(exitUsage)
	}

	report, checkErr := corehygiene.Check(abs)

	// 先把输出全部写完，再决定退出码：--by-file 下 stdout 必须是完整纯 TSV（末行 TOTAL），
	// 不许因为要非零退出就截断它。
	if opts.ByFile {
		// stdout = 机器口径（纯 TSV，tail -1 是 TOTAL），stderr = 人读口径（汇总，含 status=）。
		printSummaryTo(os.Stderr, report)
		printByFile(report)
	} else {
		printSummary(report)
	}

	switch {
	case checkErr != nil:
		// 口径不符 / 0 文件 / 缺目录 / 目录空壳 / 解析失败 / 依赖图扫不动：一律无法判定。
		fmt.Fprintf(os.Stderr, "\ncorehygiene: 无法判定（不是通过）：%v\n", checkErr)
		for _, e := range report.Errors {
			fmt.Fprintf(os.Stderr, "  - %s\n", e)
		}
		os.Exit(exitUndecided)
	case report.Status == "FAIL":
		printDiff(report, diffTarget(opts.ByFile))
		fmt.Fprintf(os.Stderr,
			"corehygiene: 判定 FAIL：Core 存在产品名违规或禁止依赖边（违规 %d 条 / 依赖边 %d 条）\n",
			report.ViolationTotal, len(report.DependencyEdges.Current))
		os.Exit(exitFail)
	default:
		os.Exit(exitOK)
	}
}

// parseArgs 手工解析参数。
//
// 为什么不用 flag 包：`flag.Parse()` **不会**替你拦位置参数（多余的留在 flag.Args() 里
// 被静默忽略），而「位置参数被当成 root」正是那个假通过的根因。
//
// 消费点：main；main_test.go 的四种用法错误用例。
func parseArgs(args []string) (cliOptions, int) {
	opts := cliOptions{Root: "."}
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--by-file":
			opts.ByFile = true
		case a == "--root":
			if i+1 >= len(args) {
				usageError("--root 缺少参数值")
			}
			i++
			opts.Root = args[i]
		case strings.HasPrefix(a, "--root="):
			opts.Root = strings.TrimPrefix(a, "--root=")
			if opts.Root == "" {
				usageError("--root 的参数值为空")
			}
		case a == "-h" || a == "--help":
			fmt.Println(usage)
			return opts, exitHelp
		case strings.HasPrefix(a, "-"):
			usageError(fmt.Sprintf("未知参数 %q", a))
		default:
			usageError(fmt.Sprintf("不接受位置参数 %q（目录请用 --root）", a))
		}
	}
	return opts, exitOK
}

// usageError 打印用法错误并以 exit 2 结束（用法错误只有一种处置）。
//
// 消费点：parseArgs。
func usageError(msg string) {
	fmt.Fprintf(os.Stderr, "corehygiene: %s\n%s\n", msg, usage)
	os.Exit(exitUsage)
}

// diffTarget 决定违规明细打到哪：汇总模式给人看（stdout），
// 逐文件模式必须保持 stdout 是纯 TSV（明细走 stderr）。
//
// 消费点：main 的 FAIL 分支。
func diffTarget(byFile bool) *os.File {
	if byFile {
		return os.Stderr
	}
	return os.Stdout
}

// printSummary 输出汇总到 stdout（默认模式）。
//
// 消费点：main（默认模式）；验收命令 `corehygiene | grep 'status='`。
func printSummary(report corehygiene.Report) {
	printSummaryTo(os.Stdout, report)
}

// printSummaryTo 把汇总写到指定 writer。
//
// 为什么带 writer：`--by-file` 模式的 **stdout 必须是纯 TSV**（`tail -1` 要拿到 TOTAL），
// 但人类汇总不能因此丢掉 —— 它走 stderr（终端照样可见）。这样「同一个命令在两种分派模式
// 下输出结构不同」的口径漂移就不存在了。
//
// 消费点：main 的两条输出分派。
func printSummaryTo(w io.Writer, report corehygiene.Report) {
	fmt.Fprintf(w, "扫描根 %s\n", report.Root)
	fmt.Fprintf(w, "文件 %d  违规 %d  依赖边 %d\n\n",
		report.FilesScanned, report.ViolationTotal, len(report.DependencyEdges.Current))

	printByClassTo(w, report)
	printByTokenTo(w, report)
	printByPackageTo(w, report)

	fmt.Fprintln(w, "--- 判定 ---")
	fmt.Fprintf(w, "status=%s  违规 %d  依赖边 %d\n",
		report.Status, report.ViolationTotal, len(report.DependencyEdges.Current))
	fmt.Fprintf(w, "口径指纹 %s（钉死 %s）\n",
		report.CoreDirDigest, report.ScopeDigestPinned)
}

// printByClassTo 输出按类别的计数（类别的取值域固定为 C1/C2/C3）。
//
// 消费点：printSummaryTo。
func printByClassTo(w io.Writer, report corehygiene.Report) {
	fmt.Fprintln(w, "--- 按类别 ---")
	filesByClass := make(map[string]map[string]struct{}, 3)
	for _, v := range report.Violations {
		if filesByClass[v.Class] == nil {
			filesByClass[v.Class] = make(map[string]struct{}, 8)
		}
		filesByClass[v.Class][v.Path] = struct{}{}
	}
	for _, class := range []string{"C1", "C2", "C3"} {
		fmt.Fprintf(w, "%s %4d 条（%d 个文件）\n", class, report.ByClass[class], len(filesByClass[class]))
	}
	fmt.Fprintln(w)
}

// printByTokenTo 输出按产品词的计数（取值域来自扫描结果，不硬编码词表）。
//
// 消费点：printSummaryTo。
func printByTokenTo(w io.Writer, report corehygiene.Report) {
	fmt.Fprintln(w, "--- 按产品 ---")
	tokens := make([]string, 0, len(report.ByToken))
	for tok := range report.ByToken {
		tokens = append(tokens, tok)
	}
	sort.Strings(tokens)
	for _, tok := range tokens {
		fmt.Fprintf(w, "%-10s %4d 条\n", tok, report.ByToken[tok])
	}
	fmt.Fprintln(w)
}

// printByPackageTo 输出按目录的聚合（按违规数降序，只打有违规的目录以免几百行噪音）。
//
// 消费点：printSummaryTo。
func printByPackageTo(w io.Writer, report corehygiene.Report) {
	fmt.Fprintln(w, "--- 按目录 ---")
	stats := append([]corehygiene.PackageStat(nil), report.ByPackage...)
	sort.SliceStable(stats, func(i, j int) bool {
		if stats[i].Violations != stats[j].Violations {
			return stats[i].Violations > stats[j].Violations
		}
		return stats[i].Package < stats[j].Package
	})
	for _, st := range stats {
		if st.Violations == 0 {
			continue
		}
		fmt.Fprintf(w, "%-42s files=%-4d violations=%d\n", st.Package, st.Files, st.Violations)
	}
	fmt.Fprintln(w)
}

// fileCounts 是单个文件的分类计数（列序对齐 byFileHeader：ident / comment / string）。
//
// 消费点：printByFile。
type fileCounts struct {
	// Ident C1 标识符条数。
	// 消费点：TSV 的 ident 列。
	Ident int
	// Comment C3 注释条数。
	// 消费点：TSV 的 comment 列。
	Comment int
	// String C2 字符串条数。
	// 消费点：TSV 的 string 列。
	String int
}

// printByFile 输出逐文件 TSV：表头 + 每个文件的 path×class 计数 + 固定的 TOTAL 收尾行。
//
// ★ 计数**只能**从 Report.Violations 按 path × class 分组得出，不许另写一套统计 ——
// 否则统计数字与门禁数字会不一致，而「两套口径」正是本守卫反复警告的失败形态。
//
// 输出只有 TSV（不给人类表格加料）：这样 `head -1` 是表头、`tail -1` 是 TOTAL、
// `grep -c '^PROD\|^TEST'` 是文件数，三条机器读法都稳。
//
// 消费点：main（--by-file）；main_test.go；验收命令 `--by-file | tail -1`。
func printByFile(report corehygiene.Report) {
	byPath := make(map[string]*fileCounts, 64)
	for _, v := range report.Violations {
		c := byPath[v.Path]
		if c == nil {
			c = &fileCounts{}
			byPath[v.Path] = c
		}
		switch v.Class {
		case "C1":
			c.Ident++
		case "C2":
			c.String++
		case "C3":
			c.Comment++
		}
	}

	paths := make([]string, 0, len(byPath))
	for p := range byPath {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	fmt.Println(byFileHeader)
	for _, p := range paths {
		c := byPath[p]
		fmt.Printf("%s\t%s\t%d\t%d\t%d\n", kindOf(p), p, c.Ident, c.Comment, c.String)
	}
	fmt.Printf("TOTAL\tfiles=%d\titems=%d\tscanned=%d\n",
		len(paths), report.ViolationTotal, report.FilesScanned)
}

// kindOf 区分生产文件与测试文件（与 Report 的 kind 语义同源：只看文件后缀）。
//
// 消费点：printByFile 的 TSV 首列。
func kindOf(path string) string {
	if strings.HasSuffix(path, "_test.go") {
		return "TEST"
	}
	return "PROD"
}

// printDiff 输出违规与禁止依赖边明细（FAIL 时的人读定位信息）。
//
// 绝对零模式下没有「新增 / 待扣」之分：`Violations` 与 `DependencyEdges.Current` 就是
// 判 FAIL 的全部证据，直接逐条打出来。
//
// 消费点：main 的 FAIL 分支。
func printDiff(report corehygiene.Report, out *os.File) {
	if len(report.Violations) > 0 {
		fmt.Fprintf(out, "\n违规 %d 条（必须改代码）：\n", len(report.Violations))
		for _, v := range report.Violations {
			fmt.Fprintf(out, "  ! %s:%d %s/%s %s %q\n", v.Path, v.Line, v.Class, v.Token, v.AnchorKind, v.Text)
		}
	}
	if len(report.DependencyEdges.Current) > 0 {
		fmt.Fprintf(out, "\n禁止依赖边 %d 条：\n", len(report.DependencyEdges.Current))
		for _, e := range report.DependencyEdges.Current {
			fmt.Fprintf(out, "  ! %s → %s (%s) %s\n", e.From, e.To, e.Kind, strings.Join(e.Chain, " > "))
		}
	}
}

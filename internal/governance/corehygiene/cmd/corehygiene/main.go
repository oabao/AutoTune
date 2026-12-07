// corehygiene 是 Core 卫生守卫的**统计**入口（不是门禁）。
//
// 判定逻辑只有一个真相源：internal/governance/corehygiene.Check。本命令不重新实现任何口径，
// 它只把 Check 的报告打成人读的汇总或机器可解析的逐文件表 —— 这样「统计数字」与「门禁数字」
// 结构性不可能不一致。
//
// 用法：
//
//	corehygiene                       # 汇总
//	corehygiene --by-file             # 逐文件 TSV（首行表头，末行 TOTAL）
//	corehygiene --root /path/to/repo  # 指定扫描根（等价 --root=/path/to/repo）
//
// 退出码三分法（docs/governance/p7a-design.md §11.2）：
//
//	0  报告成功产出（PASS / FAIL / NO-BASELINE 都算）
//	1  无法判定（Check 返回 err 且不是「基线缺失」：口径漂移 / 0 文件 / 解析失败 / schema 非法）
//	2  用法错误（未知参数 / 位置参数 / 缺值 / --root 不可用）
//
// ★ 为什么 FAIL 也退出 0：调用方 scripts/core-product-names.sh 用的是 `set -euo pipefail`
// + `exec`。P1 期间按设计一定有违规，若 FAIL 返回非 0，团队最需要统计工具的时候它每一步
// 都失败。门禁是 `go test ./tests -run TestNoProductNamesInCore`，不是本命令。为了防止
// 「退出 0」被误读成「通过」，FAIL 时往 stderr 打一行显式声明。
//
// ★ 为什么 CLI 没有 --update：基线是审批物，写路径只能有一条
// （RSI_COREHYGIENE_UPDATE=1 go test ... -run TestRegenerateBaselineShrinkOnly，
// 它强制「只减不增」且必然过 code review）。读可以多渠道，写只能一条。
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"rsi-platform/internal/governance/corehygiene"
)

// 退出码。消费点：parseArgs / main 的 os.Exit；MN16 用构建后的二进制逐条验收。
const (
	exitOK        = 0 // 报告成功产出（PASS / FAIL / NO-BASELINE）
	exitUndecided = 1 // 无法判定
	exitUsage     = 2 // 用法错误
)

// exitHelp 是内部标记：-h/--help 已经处理完，main 直接返回 0。
// 消费点：main 的 switch。
const exitHelp = -1

// statusNoBaseline 是 CLI 专有的第四种结论：基线缺失时**只输出统计**。
//
// 它不是 PASS 的别名，也不是门禁口径的一部分：go test 与 HTTP API 在缺基线时仍然是 ERROR。
// 消费点：main（ErrBaselineMissing 分支）；MN16 的 `基线缺失 ⇒ status=NO-BASELINE 且 exit 0`。
const statusNoBaseline = "NO-BASELINE"

// usage 是用法说明。消费点：parseArgs 的错误路径（stderr）与 -h（stdout）。
const usage = `用法: corehygiene [--root PATH] [--by-file]

  --root PATH   扫描根目录（默认 "."），也接受 --root=PATH
  --by-file     输出逐文件 TSV（首行 # kind/path/ident/comment/string，末行 TOTAL）

退出码: 0 报告已产出（PASS/FAIL/NO-BASELINE）/ 1 无法判定 / 2 用法错误`

// byFileHeader 是 --by-file 的固定表头（与 scripts/prototype/corescan 一致，便于对账）。
//
// 消费点：printByFile；MN16 的首行断言。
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
	noBaseline := errors.Is(checkErr, corehygiene.ErrBaselineMissing)
	if noBaseline {
		report.Status = statusNoBaseline
	}

	if opts.ByFile {
		// stdout = 机器口径（纯 TSV，tail -1 是 TOTAL），stderr = 人读口径（汇总，含 status=）。
		// 这样「同一个命令在两种分派模式下输出结构不同」的漂移被彻底消除（§11.2）。
		printSummaryTo(os.Stderr, report)
		printByFile(report)
	} else {
		printSummary(report)
	}

	switch {
	case noBaseline:
		// 只此一种降级：照常输出全部计数，结论行明写 NO-BASELINE。
		os.Exit(exitOK)
	case checkErr != nil:
		// 口径漂移 / 0 文件 / 解析失败 / schema 非法：一律无法判定，不许降级。
		fmt.Fprintf(os.Stderr, "\ncorehygiene: 无法判定（不是通过）：%v\n", checkErr)
		for _, e := range report.Errors {
			fmt.Fprintf(os.Stderr, "  - %s\n", e)
		}
		os.Exit(exitUndecided)
	case report.Status == "FAIL":
		// 报告产出成功 ⇒ 退出 0；明细给人读，结论声明给脚本读。
		printDiff(report, diffTarget(opts.ByFile))
		fmt.Fprintf(os.Stderr,
			"corehygiene: 判定 FAIL（新增 %d / 待扣 %d）— 本工具只做统计，不是门禁；"+
				"门禁是 go test ./tests -run TestNoProductNamesInCore\n",
			len(report.Added), len(report.Removed))
		os.Exit(exitOK)
	default:
		os.Exit(exitOK)
	}
}

// parseArgs 手工解析参数。
//
// 为什么不用 flag 包：`flag.Parse()` **不会**替你拦位置参数（多余的留在 flag.Args() 里
// 被静默忽略），而「位置参数被当成 root」正是 §0.4 D1 那个假通过的根因。
//
// 消费点：main；MN16 的四种用法错误用例。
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

// verdictLabel 把状态翻成结论行文案：NO-BASELINE 必须自带「不是通过」的说明，
// 否则「只统计」会被读成「干净」。
//
// 消费点：printSummary 的 status= 行；--by-file 模式下打到 stderr 的同一行。
func verdictLabel(status string) string {
	if status == statusNoBaseline {
		return statusNoBaseline + "（仅统计，不是通过）"
	}
	return status
}

// diffTarget 决定 added/removed 明细打到哪：汇总模式给人看（stdout），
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
// 下输出结构不同」的口径漂移就不存在了（§11.2：stdout = 机器口径，stderr = 人读口径）。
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
	fmt.Fprintf(w, "status=%s  基线违规=%d  当前违规=%d  基线依赖边=%d  当前依赖边=%d\n",
		verdictLabel(report.Status), report.BaselineViolationTotal, report.ViolationTotal,
		report.BaselineEdgeTotal, len(report.DependencyEdges.Current))
	fmt.Fprintf(w, "口径指纹 %s  基线 %s（present=%v schema=%d）\n",
		report.CoreDirDigest, report.BaselinePath,
		report.BaselinePresent, report.BaselineSchemaVersion)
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
// 否则统计数字与门禁数字会不一致，而「两套口径」正是 §0.3/§0.4 反复警告的失败形态。
//
// 输出只有 TSV（不给人类表格加料）：这样 `head -1` 是表头、`tail -1` 是 TOTAL、
// `grep -c '^PROD\|^TEST'` 是文件数，三条机器读法都稳。
//
// 消费点：main（--by-file）；MN16；验收命令 `--by-file | tail -1`。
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

// printDiff 输出 added / removed 明细（FAIL 时的人读定位信息）。
//
// 消费点：main 的 FAIL 分支。
func printDiff(report corehygiene.Report, out *os.File) {
	if len(report.Added) > 0 {
		fmt.Fprintf(out, "\n新增违规 %d 条（必须改代码，不能用 regenerate 洗掉）：\n", len(report.Added))
		for _, v := range report.Added {
			fmt.Fprintf(out, "  + %s:%d %s/%s %s %q\n", v.Path, v.Line, v.Class, v.Token, v.AnchorKind, v.Text)
		}
	}
	if len(report.Removed) > 0 {
		fmt.Fprintf(out, "\n已消除但基线未扣除 %d 条（跑 shrink-only 收缩基线）：\n", len(report.Removed))
		for _, v := range report.Removed {
			fmt.Fprintf(out, "  - %s %s/%s %s %q\n", v.Path, v.Class, v.Token, v.AnchorKind, v.Text)
		}
	}
	if len(report.DependencyEdges.Added) > 0 {
		fmt.Fprintf(out, "\n新增依赖边 %d 条：\n", len(report.DependencyEdges.Added))
		for _, e := range report.DependencyEdges.Added {
			fmt.Fprintf(out, "  + %s → %s (%s) %s\n", e.From, e.To, e.Kind, strings.Join(e.Chain, " > "))
		}
	}
	if len(report.DependencyEdges.Removed) > 0 {
		fmt.Fprintf(out, "\n已消除但基线未扣除的依赖边 %d 条：\n", len(report.DependencyEdges.Removed))
		for _, e := range report.DependencyEdges.Removed {
			fmt.Fprintf(out, "  - %s → %s (%s) %s\n", e.From, e.To, e.Kind, strings.Join(e.Chain, " > "))
		}
	}
}

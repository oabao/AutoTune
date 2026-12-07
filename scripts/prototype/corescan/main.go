package main

// corescan 是 Core 产品名统计的**原型/对照物**。
//
// 权威实现在 internal/governance/corehygiene（含指纹、多重集判定、依赖边）。
// 本原型只保留最小统计能力，用途有两条：
//  1. 正式实现尚未落地时，scripts/core-product-names.sh 有一个可用后备；
//  2. P7a 期间作为独立第二实现，与正式实现互相对账（两套独立代码得出同一数字，
//     才说明那个数字不是某一处实现错误的产物）。
//
// 与权威实现的口径差异（刻意保留，用于对账时解释数字差）：
//   - 按**节点**计而非按 token 计：同一行同时提到 StarRocks 与 Pulsar 时记 1 条，
//     权威实现记 2 条（每 token 一条）。
//   - 不做依赖边检查。
//
// # 参数契约（与正式 CLI 一致，见 docs/governance/p7a-design.md §11.2）
//
// 只接受 --root PATH / --by-file / -h；位置参数与未知参数一律拒绝、退出码 2。
//
// 这一条是踩出来的：第一版把 os.Args[1] 无条件当 root，
// 于是 `--by-file` 变成 Walk("--by-file/internal/adapter")，
// os.Stat 失败被 `err != nil { return nil }` 吞掉 ⇒ **0 命中、退出码 0**。
// 测量工具自己假通过是最坏的一种：它会让「已清零」看起来成立。
import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const usage = `用法: corescan [--root PATH] [--by-file]

  --root PATH   扫描根目录（默认 "."）
  --by-file     输出逐文件统计

退出码: 0 成功产出报告 / 1 无法判定 / 2 用法错误`

// tokens 是产品名词表。大小写不敏感（ToLower + Contains），不写枚举表：
// 枚举会漏掉没预料到的变体（实测已出现 7 种：starrocks/StarRocks/STARROCKS/
// Starrocks/pulsar/Pulsar/PULSAR），Contains 不会。
//
// 不用正则 `\b`：`_` 与字母都是 word 字符，`\bstarrocks\b` 匹配不上
// `starrocks_be_engine_requests_total`，也匹配不上 `xxxStarRocksYyy` 这种
// CamelCase 内嵌 —— 而 positioning §10.2 前三行要拦的正是这类符号名。
//
// （这里刻意用**构造出来的名字**而不是仓库里某个真实符号：
// 实例符号会被后续批次改名或删除，注释就变成悬空指针 —— 本条注释自己
// 就已经因为原例（一个真实的产品接口类型名）在 P1a 被删而过期过一次。）
var tokens = []string{"starrocks", "pulsar"}

// exemptPrefixes 是豁免区（相对仓库根的路径前缀）。
// bootstrap 是 Composition Root，职责就是收敛全部具体 Adapter 的 import；
// starrocks/pulsar 是领域 Adapter。三者按定位都**应该**出现产品名。
var exemptPrefixes = []string{
	"internal/adapter/bootstrap/",
	"internal/adapter/starrocks/",
	"internal/adapter/pulsar/",
}

// checkedDirs 是递归扫描的 Core 包；checkedFlat 只扫顶层 *.go。
var checkedDirs = []string{
	"controlplane", "optimizer", "benchmark", "model", "agent",
	"worker", "knowledge", "meta", "global", "codingagent",
}

type fileStat struct {
	path       string
	ident, cmt int
	str        int
}

func main() {
	root := "."
	byFile := false

	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--by-file":
			byFile = true
		case a == "--root":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "corescan: --root 缺少参数值\n"+usage)
				os.Exit(2)
			}
			i++
			root = args[i]
		case strings.HasPrefix(a, "--root="):
			root = strings.TrimPrefix(a, "--root=")
		case a == "-h" || a == "--help":
			fmt.Println(usage)
			return
		default:
			fmt.Fprintf(os.Stderr, "corescan: 未知参数 %q\n%s\n", a, usage)
			os.Exit(2)
		}
	}

	// --root 不存在必须在进扫描前拦住，否则每个 Walk 都失败、被吞成 0 命中，
	// 看起来像「仓库干净」。
	abs, err := filepath.Abs(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "corescan: 解析根目录失败: %v\n", err)
		os.Exit(1)
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		fmt.Fprintf(os.Stderr, "corescan: 根目录不可用: %s\n", abs)
		os.Exit(1)
	}

	stats, filesScanned, err := scan(abs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "corescan: 扫描失败: %v\n", err)
		os.Exit(1)
	}

	if byFile {
		fmt.Println("# kind\tpath\tident\tcomment\tstring")
	}
	items := 0
	for _, s := range stats {
		n := s.ident + s.cmt + s.str
		items += n
		if byFile {
			kind := "PROD"
			if strings.HasSuffix(s.path, "_test.go") {
				kind = "TEST"
			}
			fmt.Printf("%s\t%s\t%d\t%d\t%d\n", kind, s.path, s.ident, s.cmt, s.str)
		}
	}
	if byFile {
		fmt.Printf("TOTAL\tfiles=%d\titems=%d\tscanned=%d\n", len(stats), items, filesScanned)
		return
	}
	fmt.Printf("扫描 %d 个文件，%d 个含产品名，共 %d 条\n", filesScanned, len(stats), items)
}

// scan 返回逐文件统计。**任何遍历/解析错误都必须返回 error，不许吞**。
// 吞错误会让「没扫到」和「扫到且干净」不可区分 —— 这正是守卫假绿的固定形态之一。
func scan(root string) ([]fileStat, int, error) {
	var out []fileStat
	scanned := 0

	targets := make([]string, 0, len(checkedDirs)+1)
	for _, d := range checkedDirs {
		targets = append(targets, filepath.Join(root, "internal", d))
	}
	// adapter 只扫顶层 *.go（子目录是领域/语言 Adapter，允许产品名）
	targets = append(targets, filepath.Join(root, "internal", "adapter"))

	for _, dir := range targets {
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				// 目录不存在是可以接受的（例如某 Core 包被删除），但要区分
				// 「不存在」与「权限/IO 错误」。
				if os.IsNotExist(err) {
					return nil
				}
				return fmt.Errorf("遍历 %s: %w", path, err)
			}
			if info.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			rel, rerr := filepath.Rel(root, path)
			if rerr != nil {
				return rerr
			}
			rel = filepath.ToSlash(rel)
			if isExempt(rel) {
				return nil
			}
			// adapter 只算顶层文件
			if strings.HasPrefix(rel, "internal/adapter/") && strings.Contains(strings.TrimPrefix(rel, "internal/adapter/"), "/") {
				return nil
			}
			st, perr := scanFile(path, rel)
			if perr != nil {
				return perr
			}
			scanned++
			if st.ident+st.cmt+st.str > 0 {
				out = append(out, st)
			}
			return nil
		})
		if err != nil {
			return nil, 0, err
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, scanned, nil
}

func isExempt(rel string) bool {
	for _, p := range exemptPrefixes {
		if strings.HasPrefix(rel, p) {
			return true
		}
	}
	return false
}

func scanFile(abs, rel string) (fileStat, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, abs, nil, parser.ParseComments)
	if err != nil {
		return fileStat{}, fmt.Errorf("解析 %s: %w", rel, err)
	}

	st := fileStat{path: rel}
	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.Ident:
			if containsToken(v.Name) {
				st.ident++
			}
		case *ast.BasicLit:
			if v.Kind == token.STRING && containsToken(v.Value) {
				st.str++
			}
		}
		return true
	})
	// 注释按**单行**（*ast.Comment）计，不按 CommentGroup：
	// 按组计会把 4 行文档算成 1 条，且 Text() 是拼接后的串、无法定位到某一行。
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if containsToken(c.Text) {
				st.cmt++
			}
		}
	}
	return st, nil
}

func containsToken(s string) bool {
	low := strings.ToLower(s)
	for _, t := range tokens {
		if strings.Contains(low, t) {
			return true
		}
	}
	return false
}

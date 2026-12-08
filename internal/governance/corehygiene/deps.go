package corehygiene

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// 依赖边的类型。消费点：Edge.Kind；面板用红/橙 Tag 区分（prod 立即 FAIL，test 是迁移目标）。
const (
	edgeKindProd = "prod" // Core 生产文件声明的 import
	edgeKindTest = "test" // Core 测试文件声明的 import
)

// 为什么依赖边必须单独做（文本守卫完全抓不到）：
// 实测有大量文件「零文本违规但 import 了具体 Adapter / bootstrap」——它们只写了
// `jsadapter.New()`，没有产品名。只做文本扫描时这些耦合会全部隐形。
// 这也是「bootstrap 自身豁免 ≠ Core 可依赖它」的落地方式。

// importGraph 是本模块全部包的 import 图（生产边与测试边分离）。
//
// 消费点：scanDeps。
type importGraph struct {
	// prod 生产 import：pkg → 目标包集合（排序后）。
	// 消费点：walkEdges 的传递闭包（G_prod）。
	prod map[string][]string
	// test 测试 import：pkg → 目标包集合。**只属于该包自己的测试二进制**。
	// 消费点：walkEdges 的测试边起点（绝不跨包传递）。
	test map[string][]string
	// prodFiles pkg → 目标 → 制造这条 import 的文件（相对路径）。
	// 消费点：Edge.ViaFiles（面板「制造文件」列）。
	prodFiles map[string]map[string][]string
	// testFiles 同上，测试侧。
	// 消费点：Edge.ViaFiles。
	testFiles map[string]map[string][]string
	// parseFailures internal/ 下解析失败的文件（fail closed 的依据）。
	// 消费点：scanDeps 的错误返回。
	parseFailures []string
}

// buildImportGraph 用 AST 扫描 import（不用 `go list -deps`：本项目 go 不在标准 PATH，
// 且需要「哪个文件制造了这条边」的信息）。
//
// 消费点：scanDeps。
func buildImportGraph(root string) (*importGraph, error) {
	g := &importGraph{
		prod:          make(map[string][]string, 128),
		test:          make(map[string][]string, 128),
		prodFiles:     make(map[string]map[string][]string, 128),
		testFiles:     make(map[string]map[string][]string, 128),
		parseFailures: make([]string, 0, 4),
	}
	fset := token.NewFileSet()

	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		pkg := packageOf(rel)
		isTest := strings.HasSuffix(d.Name(), "_test.go")

		// 只要 import 段，ImportsOnly 比整棵 AST 快一个数量级。
		f, perr := parser.ParseFile(fset, p, nil, parser.ImportsOnly|parser.SkipObjectResolution)
		if perr != nil {
			// 只关心 Core 相关的解析失败：internal/ 下解析不了就无法证明它没有禁止依赖。
			if strings.HasPrefix(pkg, "internal/") || pkg == "internal" {
				g.parseFailures = append(g.parseFailures, rel)
			}
			return nil
		}
		for _, imp := range f.Imports {
			pathVal, uerr := strconv.Unquote(imp.Path.Value)
			if uerr != nil {
				continue
			}
			if !strings.HasPrefix(pathVal, modulePrefix) {
				continue // 第三方 / 标准库不在本账本内
			}
			g.add(pkg, strings.TrimPrefix(pathVal, modulePrefix), rel, isTest)
		}
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("扫描 import 图失败: %w", walkErr)
	}
	g.normalize()
	sort.Strings(g.parseFailures)
	return g, nil
}

// add 记录一条 import。
//
// 消费点：buildImportGraph。
func (g *importGraph) add(pkg, target, file string, isTest bool) {
	targets := &g.prod
	files := g.prodFiles
	if isTest {
		targets = &g.test
		files = g.testFiles
	}
	if *targets == nil {
		*targets = map[string][]string{}
	}
	(*targets)[pkg] = append((*targets)[pkg], target)
	if files[pkg] == nil {
		files[pkg] = map[string][]string{}
	}
	files[pkg][target] = append(files[pkg][target], file)
}

// normalize 去重并排序，保证边与 via 文件输出确定。
//
// 消费点：buildImportGraph。
func (g *importGraph) normalize() {
	for _, targets := range []map[string][]string{g.prod, g.test} {
		if targets == nil {
			continue
		}
		for pkg, list := range targets {
			targets[pkg] = sortedUnique(list)
		}
	}
	for _, files := range []map[string]map[string][]string{g.prodFiles, g.testFiles} {
		if files == nil {
			continue
		}
		for _, byTarget := range files {
			for target, list := range byTarget {
				byTarget[target] = sortedUnique(list)
			}
		}
	}
}

// sortedUnique 排序去重。
//
// 消费点：normalize（buildImportGraph 末尾，保证边与 via 文件输出确定）。
func sortedUnique(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	cp := append([]string(nil), in...)
	sort.Strings(cp)
	out := cp[:0]
	for i, s := range cp {
		if i == 0 || s != cp[i-1] {
			out = append(out, s)
		}
	}
	return append([]string(nil), out...)
}

// packageOf 把仓库相对文件路径转成包目录（/ 分隔）。
//
// 消费点：buildImportGraph。
func packageOf(rel string) string {
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." {
		return ""
	}
	return dir
}

// isForbiddenTarget 判断一个 import 目标是否为「Core 不得依赖」的目录。
//
//   - bootstrap 是 Composition Root：Core 依赖它等于把接线层当库用；
//     bootstrap 自己豁免**文本扫描** ≠ 它可以被依赖。
//   - internal/adapter/<sub> 是具体产品 Adapter；sourceutil 是语言无关的中性共享包，
//     明确允许（若它将来开始 import 具体 Adapter，会在 chain 里露出来）。
//
// 消费点：walkEdges。
func isForbiddenTarget(importPath string) bool {
	rel := strings.TrimPrefix(importPath, modulePrefix)
	if rel == "internal/adapter/bootstrap" || strings.HasPrefix(rel, "internal/adapter/bootstrap/") {
		return true
	}
	if strings.HasPrefix(rel, "internal/adapter/") {
		sub := strings.SplitN(strings.TrimPrefix(rel, "internal/adapter/"), "/", 2)[0]
		return sub != "sourceutil"
	}
	return false
}

// edgeFingerprint 计算依赖边身份（sha256 前 16 位）。
//
// via_files **不进指纹**：多加一个文件 import 同一目标不构成新增耦合面（但仍记进报告供人看）。
//
// 消费点：walkEdges；check_test.go 的 MN06/MN13。
func edgeFingerprint(e Edge) string {
	h := sha256.New()
	fmt.Fprintf(h, "corehygiene/edge/v1\n%s\n%s\n%s", e.From, e.To, strings.Join(e.Chain, ">"))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// scanDeps 找出「Core 包 → 禁止目标」的依赖边。
//
// 传递规则（§4.3）：
//  1. 生产边沿 G_prod 做传递闭包；
//  2. 测试边只从 T[cp] 的**直接目标**起步，再沿 G_prod 传递；
//  3. 测试边**绝不跨包传递**其他包的测试边 —— 否则每个 Core 包都会「传递依赖」bootstrap
//     （因为大家都 import controlplane），边数会虚增一倍，真信号被噪音淹掉。
//
// 消费点：checkWith；check_test.go 的 MN06/MN13。
func scanDeps(root string, cfg scanConfig) ([]Edge, error) {
	g, err := buildImportGraph(root)
	if err != nil {
		return nil, err
	}
	if len(g.parseFailures) > 0 {
		return nil, fmt.Errorf("解析失败 %d 个文件（无法证明无禁止依赖）：%s",
			len(g.parseFailures), strings.Join(g.parseFailures, ", "))
	}
	corePkgs, err := corePackages(root, cfg)
	if err != nil {
		return nil, err
	}

	edges := make([]Edge, 0, 32)
	for _, pkg := range corePkgs {
		edges = append(edges, g.walkEdges(pkg, g.prod[pkg], g.prodFiles[pkg], edgeKindProd)...)
		edges = append(edges, g.walkEdges(pkg, g.test[pkg], g.testFiles[pkg], edgeKindTest)...)
	}
	sortEdges(edges)
	return edges, nil
}

// walkEdges 从某个 Core 包的直接 import 出发，记录所有到达禁止目标的路径。
//
// chain 的首元素固定是 Core 包自己，末元素是禁止目标；中间元素用来识别中性包装包。
//
// 消费点：scanDeps。
func (g *importGraph) walkEdges(origin string, direct []string, directFiles map[string][]string, kind string) []Edge {
	type item struct {
		target string
		chain  []string
		via    []string
	}

	queue := make([]item, 0, len(direct))
	for _, t := range direct {
		var via []string
		if directFiles != nil {
			via = directFiles[t]
		}
		queue = append(queue, item{
			target: t,
			chain:  []string{origin, t},
			via:    append([]string(nil), via...),
		})
	}

	edges := make([]Edge, 0, 4)
	seen := make(map[string]struct{}, 4)
	visited := make(map[string]struct{}, 8)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		if isForbiddenTarget(modulePrefix + cur.target) {
			e := Edge{
				From:     origin,
				To:       cur.target,
				Kind:     kind,
				Chain:    append([]string(nil), cur.chain...),
				ViaFiles: append([]string(nil), cur.via...),
			}
			e.Fingerprint = edgeFingerprint(e)
			if _, dup := seen[e.Fingerprint]; !dup {
				seen[e.Fingerprint] = struct{}{}
				edges = append(edges, e)
			}
			continue // 禁止目标是叶子：不再往下钻（否则会把自己那条边的下游算成新边）
		}
		if _, done := visited[cur.target]; done {
			continue // 同一个中间包只沿 G_prod 展开一次，避免环与重复路径
		}
		visited[cur.target] = struct{}{}
		for _, next := range g.prod[cur.target] {
			chain := append(append([]string(nil), cur.chain...), next)
			queue = append(queue, item{target: next, chain: chain, via: cur.via})
		}
	}
	return edges
}

// corePackages 枚举 Core 包目录（递归口径），用于依赖边的起点。
//
// 与文本扫描共用同一份目录常量：Core 是「递归」的概念，
// 所以 internal/knowledge/domain 也是 Core（它属于 internal/knowledge 的子包）。
//
// 消费点：scanDeps。
func corePackages(root string, cfg scanConfig) ([]string, error) {
	seen := make(map[string]struct{}, 32)
	out := make([]string, 0, 32)

	for _, dir := range cfg.Packages {
		abs := filepath.Join(root, filepath.FromSlash(dir))
		walkErr := filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				return nil
			}
			hasGo, perr := dirHasGoFiles(p)
			if perr != nil {
				return perr
			}
			if !hasGo {
				return nil
			}
			rel, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return rerr
			}
			pkg := filepath.ToSlash(rel)
			if _, ok := seen[pkg]; !ok {
				seen[pkg] = struct{}{}
				out = append(out, pkg)
			}
			return nil
		})
		if walkErr != nil {
			// 目录不存在不是错误：文本扫描已经把它记成 MissingDirs 并让判定进入 ERROR。
			continue
		}
	}

	for _, dir := range cfg.FlatDirs {
		abs := filepath.Join(root, filepath.FromSlash(dir))
		hasGo, err := dirHasGoFiles(abs)
		if err != nil || !hasGo {
			continue
		}
		if _, ok := seen[dir]; !ok {
			seen[dir] = struct{}{}
			out = append(out, dir)
		}
	}

	sort.Strings(out)
	return out, nil
}

// dirHasGoFiles 判断目录下（不含子目录）是否有 .go 文件。
//
// 消费点：corePackages。
func dirHasGoFiles(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
			return true, nil
		}
	}
	return false, nil
}

// sortEdges 让边输出确定（From → To → Kind → chain）。
//
// 消费点：scanDeps。
func sortEdges(edges []Edge) {
	sort.SliceStable(edges, func(i, j int) bool {
		a, b := edges[i], edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return strings.Join(a.Chain, ">") < strings.Join(b.Chain, ">")
	})
}

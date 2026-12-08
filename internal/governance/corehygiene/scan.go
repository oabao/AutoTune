package corehygiene

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// 违规类别。消费点：Violation.Class；面板 by_class 与明细表筛选器。
const (
	classIdent   = "C1" // 标识符（声明名 + 每一处引用）
	classString  = "C2" // 字符串字面量（含 struct tag）
	classComment = "C3" // 注释（按 *ast.Comment 单行统计）
)

// C3 的所属实体位置。分类顺序见 anchorAt（②spec 先于 ③decl，①doc 先于 ④after）。
// 消费点：Violation.AnchorKind；面板「所属位置」列。
const (
	anchorDoc    = "doc"    // 该注释组就是某个声明或 spec 的文档注释（①）
	anchorInside = "inside" // 落在 spec 或声明体内（②/③）
	anchorAfter  = "after"  // 游离注释，归给前面最近的实体（④）
	anchorHeader = "header" // 文件头（package 之前），归给包名（⑤）
)

// scanConfig 是一次扫描的口径。默认值来自 naming.go 的三个常量；
// 测试用 t.TempDir() 造 fixture 时注入自己的目录，从而不往仓库里塞违规样本。
//
// 消费点：scan / scanDeps / checkWith；check_test.go 的 fixture 注入。
type scanConfig struct {
	// Packages 递归扫描的目录（相对仓库根）。
	// 消费点：enumerateFiles 的 WalkDir 起点；corePackages 的 Core 包枚举。
	Packages []string
	// FlatDirs 只扫顶层的目录（相对仓库根）。
	// 消费点：enumerateFiles 的 ReadDir 起点；corePackages。
	FlatDirs []string
	// Tokens 小写产品词表。
	// 消费点：matchAll（C1/C2/C3 三处）。
	Tokens []string
	// ExemptDirs 仅用于「豁免真的生效」断言，不参与扫描路径构造。
	// 消费点：check_test.go 的 TestExemptDirsAreActuallyExempt。
	ExemptDirs []string
	// Digest 是本口径**声明**的期望指纹：生产 = pinnedCoreDirDigest 常量；fixture = 自算值。
	//
	// 为什么不是「比 pinnedCoreDirDigest 常量」：checkWith 被约 30 个 t.TempDir fixture 用
	// fixtureConfig("internal/core") 调用，其 digest 必然不等于生产常量，直接比常量会让
	// 全部 fixture 测试变成 ErrDirDigestMismatch。改成「比 cfg 声明的期望值」后生产强度不变
	// （常量是字面量、不跟 cfg 走），fixture 自算即通过，且测试可以「改 cfg.Packages 但保留
	// 旧 Digest」造出口径漂移 ERROR —— 那正是「偷偷删掉一个 Core 目录来变绿」的攻击形态。
	// 消费点：checkWith 的 ④a 口径门；newReport 的 scope_digest_pinned。
	Digest string
}

// defaultConfig 返回仓库的正式口径。
//
// 消费点：Check（唯一导出入口）；CLI。
func defaultConfig() scanConfig {
	return scanConfig{
		Packages:   append([]string(nil), checkedPackages...),
		FlatDirs:   append([]string(nil), checkedFlatDirs...),
		Tokens:     append([]string(nil), productTokens...),
		ExemptDirs: append([]string(nil), exemptDirs...),
		Digest:     pinnedCoreDirDigest,
	}
}

// declInfo 是一个「可命名实体」的定位信息（顶层声明或 GenDecl 内的 spec）。
//
// 锚定到**实体**而不是行号，是为了让违规身份在「插空行、挪函数、块首加常量」之后不变。
//
// 消费点：anchorAt（C1/C2 的 ②③④）与 anchorOfComment（C3 的 ① 之后）。
type declInfo struct {
	// Name 实体名（FuncDecl / TypeSpec / ValueSpec 的名字；GenDecl 取首个 spec 名；import 组取 "import"）。
	// 消费点：anchorAt/anchorOfComment 的返回值，最终进 Violation.Anchor。
	Name string
	// Pos/End 实体在 token 空间里的起止位置。
	// 消费点：anchorAt 的「落在实体体内」与「最后一个 End() < pos」判定。
	Pos token.Pos
	End token.Pos
	// SpecFrom/SpecTo 是该 GenDecl 自有的 spec 在 specs 切片中的半开区间 [from,to)；
	// 非 GenDecl 或 import 组为 [-1,-1]。
	//
	// 用途：GenDecl 的名字是**首个 spec 名**，块首插入一个常量就会变 ⇒ 不稳定。
	// 所以凡是落到 GenDecl 上的锚定（②之外的 ③/④），都要再细化到**块内最近的 spec**，
	// 否则那 5 个多 spec 块（含 skip_cause.go 的 138 spec 块）会因块首增删而假红。
	// 消费点：refineToSpec。
	SpecFrom int
	SpecTo   int
}

// scanResult 是一次文件扫描的原始结果（判定所需的事实，不含任何「存量」概念）。
//
// 消费点：checkWith（构造 Report / 决定 Status）。
type scanResult struct {
	// FilesScanned 枚举到并尝试解析的 .go 文件数。
	// 消费点：Report.FilesScanned；checkWith 的「0 文件 ⇒ ErrNoCoreFiles」判定。
	FilesScanned int
	// Files 仓库相对路径（/ 分隔，已排序）。
	// 消费点：by_package 聚合；TestExemptDirsAreActuallyExempt / TestScannerDoesNotScanItself。
	Files []string
	// Violations 扫描出的全部违规（已排序）。
	// 消费点：Report.Violations；checkWith 的 ⑥ 绝对零判定。
	Violations []Violation
	// ParseFailures 解析失败的文件（fail closed 的依据）。
	// 消费点：checkWith 的「解析失败 ⇒ ErrParseFailed」判定。
	ParseFailures []string
	// MissingDirs 不存在的 Core 目录（删掉目录不能变绿）。
	// 消费点：checkWith 的「Core 目录缺失 ⇒ ErrCoreDirMissing」判定。
	MissingDirs []string
	// EmptyCoreDirs 存在但**一个 .go 都没扫到**的登记目录（把目录清空不能变绿）。
	//
	// 与 MissingDirs 互斥：目录不存在只记 MissingDirs，不再重复记入这里 ——
	// 否则同一件事会有两句文案，前端与运维都无法判断到底是哪种。
	// 消费点：checkWith 的 ④b「目录空壳 ⇒ ErrCoreDirMissing」判定。
	EmptyCoreDirs []string
	// FilesByDir 每个**登记目录**贡献的 .go 文件数（含 0 与缺失项记 0）。
	//
	// 必须是「全部登记目录」而不是「有文件的目录」：前端靠它渲染完整口径清单，
	// 只列有文件的目录会让「某个目录一个文件都没扫到」在 UI 上完全隐形。
	// 消费点：Report.ScopeFilesByDir。
	FilesByDir map[string]int
}

// scan 枚举 Core 目录下的全部 *.go 并用 AST 找出 C1/C2/C3 违规。
//
// 返回 error 仅表示 I/O 级失败（遍历失败等）；「解析失败 / 目录缺失 / 目录空壳 / 0 文件」
// 记在 scanResult 里，由 checkWith 转成 ERROR 状态。
//
// 消费点：checkWith（判定主路径）；check_test.go 的 MN01/MN02/MN03/MN10/MN12。
func scan(root string, cfg scanConfig) (scanResult, error) {
	res := scanResult{Violations: []Violation{}}

	files, missing, empty, byDir, err := enumerateFiles(root, cfg)
	if err != nil {
		return res, err
	}
	res.Files = files
	res.MissingDirs = missing
	res.EmptyCoreDirs = empty
	res.FilesByDir = byDir
	res.FilesScanned = len(files)

	// 全部文件共用一个 FileSet：省内存，且行号在同一个 token 空间里可比。
	fset := token.NewFileSet()
	for _, rel := range files {
		vs, perr := scanFile(fset, root, rel, cfg.Tokens)
		if perr != nil {
			res.ParseFailures = append(res.ParseFailures, rel)
			continue
		}
		res.Violations = append(res.Violations, vs...)
	}
	sortViolations(res.Violations)
	if res.ParseFailures == nil {
		res.ParseFailures = []string{}
	}
	if res.MissingDirs == nil {
		res.MissingDirs = []string{}
	}
	if res.EmptyCoreDirs == nil {
		res.EmptyCoreDirs = []string{}
	}
	return res, nil
}

// enumerateFiles 按口径枚举 .go 文件（去重 + 字典序），并逐起点报告缺失与空壳。
//
// 不跳过 *_test.go、不跳过 `_` 开头或 testdata/ 下的文件：它们在 Core 目录里就属于 Core。
//
// 「按目录身份」而不是「按总数」：每个登记目录**各自**统计贡献文件数，
// 少扫某个目录的全部文件会红；多扫另一个目录不会让前者变绿。总数下限做不到这一点
// （少扫 A 的 27 个、多扫 B 的 27 个，总数不变）。
//
// ★ 计数口径：对每个起点**独立**收集它枚举到的文件集合，再按目录取并集计数。
// **不能**用「全局去重后 len(files) 的增量」：若两个起点的扫描面重叠（例如某目录
// 同时出现在 Packages 与 FlatDirs），后扫的非空目录的文件已全部被前者计入全局集合，
// 增量会变成 0 ⇒ 被误判成「空壳」⇒ 判定假红。按起点独立成集就不会有这个问题。
// 目录重复登记时展示键去重（map），但不改写 Packages / FlatDirs 的语义（仍各扫一次）。
//
// 返回：files（去重排序后）、missing（目录不存在）、empty（目录存在但 0 个 .go）、
// byDir（**全部登记目录**的文件数，缺失与空壳都记 0）。
//
// 消费点：scan。
func enumerateFiles(root string, cfg scanConfig) (files, missing, empty []string, byDir map[string]int, err error) {
	files = make([]string, 0, 512)
	missing = make([]string, 0, 4)
	empty = make([]string, 0, 4)
	byDir = make(map[string]int, len(cfg.Packages)+len(cfg.FlatDirs))
	seen := make(map[string]struct{}, 512)
	// perDir 是「起点目录 → 该起点独立枚举到的文件集合」。
	perDir := make(map[string]map[string]struct{}, len(cfg.Packages)+len(cfg.FlatDirs))
	// missingSet 用来区分「目录不存在」与「目录存在但空」：前者只记 MissingDirs。
	missingSet := make(map[string]struct{}, 4)

	setOf := func(dir string) map[string]struct{} {
		if s, ok := perDir[dir]; ok {
			return s
		}
		s := make(map[string]struct{}, 8)
		perDir[dir] = s
		return s
	}
	// addTo 把文件记进该起点自己的集合，同时（全局去重地）记进 files。
	addTo := func(set map[string]struct{}, rel string) {
		set[rel] = struct{}{}
		if _, ok := seen[rel]; ok {
			return
		}
		seen[rel] = struct{}{}
		files = append(files, rel)
	}
	// finalize 按目录算贡献数：重复登记只记一次，缺失不记入空壳。
	finalize := func(dir string) {
		if _, done := byDir[dir]; done {
			return
		}
		n := len(perDir[dir])
		byDir[dir] = n
		if _, miss := missingSet[dir]; miss {
			return
		}
		if n == 0 {
			empty = append(empty, dir)
		}
	}

	for _, dir := range cfg.Packages {
		abs := filepath.Join(root, filepath.FromSlash(dir))
		info, statErr := os.Stat(abs)
		if statErr != nil || !info.IsDir() {
			// 目录不存在：只记缺失（不重复记入空壳，否则同一件事有两句文案）。
			missing = append(missing, dir)
			missingSet[dir] = struct{}{}
			setOf(dir) // 保留空集合，保证 byDir 覆盖全部登记目录
			continue
		}
		set := setOf(dir)
		walkErr := filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}
			rel, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return rerr
			}
			addTo(set, filepath.ToSlash(rel))
			return nil
		})
		if walkErr != nil {
			return nil, nil, nil, nil, fmt.Errorf("遍历 %s 失败: %w", dir, walkErr)
		}
	}

	for _, dir := range cfg.FlatDirs {
		abs := filepath.Join(root, filepath.FromSlash(dir))
		entries, readErr := os.ReadDir(abs)
		if readErr != nil {
			missing = append(missing, dir)
			missingSet[dir] = struct{}{}
			setOf(dir)
			continue
		}
		set := setOf(dir)
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
				continue
			}
			rel, rerr := filepath.Rel(root, filepath.Join(abs, e.Name()))
			if rerr != nil {
				return nil, nil, nil, nil, fmt.Errorf("解析相对路径失败: %w", rerr)
			}
			addTo(set, filepath.ToSlash(rel))
		}
	}

	// 汇总顺序固定为「Packages 声明顺序 → FlatDirs 声明顺序」，输出确定。
	for _, dir := range cfg.Packages {
		finalize(dir)
	}
	for _, dir := range cfg.FlatDirs {
		finalize(dir)
	}

	sort.Strings(files)
	return files, missing, empty, byDir, nil
}

// scanFile 解析单个文件并收集 C1/C2/C3。
//
// 消费点：scan。
func scanFile(fset *token.FileSet, root, rel string, tokens []string) ([]Violation, error) {
	abs := filepath.Join(root, filepath.FromSlash(rel))
	// ParseComments 必需（C3 靠它）；SkipObjectResolution 省内存（本守卫不用 ast.Object）。
	f, err := parser.ParseFile(fset, abs, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}

	decls, specs, docOwners := collectAnchors(f)
	pkgName := f.Name.Name
	out := make([]Violation, 0, 8)

	// C1 标识符 + C2 字符串：遍历全部节点（声明名与每一处引用都计入）。
	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.Ident:
			hits := matchAll(v.Name, tokens)
			if len(hits) == 0 {
				return true
			}
			kind, anchor := anchorAt(v.Pos(), decls, specs, pkgName)
			line := fset.Position(v.Pos()).Line
			for _, tok := range hits {
				out = append(out, newViolation(rel, classIdent, tok, kind, anchor, v.Name, v.Name, line))
			}
		case *ast.BasicLit:
			// token.CHAR 不计：产品名塞不进一个 rune，计入只会产生不可达分支。
			if v.Kind != token.STRING {
				return true
			}
			text, ok := unquoteLiteral(v.Value)
			if !ok {
				text = v.Value
			}
			hits := matchAll(text, tokens)
			if len(hits) == 0 {
				return true
			}
			kind, anchor := anchorAt(v.Pos(), decls, specs, pkgName)
			line := fset.Position(v.Pos()).Line
			for _, tok := range hits {
				out = append(out, newViolation(rel, classString, tok, kind, anchor, text, text, line))
			}
		}
		return true
	})

	// C3 注释：★ 必须逐 *ast.Comment 统计，不能对 CommentGroup.Text() 判断。
	// 按组判断时，一个 4 行文档组只要有 1 行提到产品名，就会把 4 行记成 1 条且 text 变成拼接
	// ⇒ 既多算（组内无关行被牵连）又少算（无法定位具体哪行）。
	//
	// ★ 只在这里产出行：decl.Doc / spec.Doc 的注释组指针同时存在于 f.Comments 里，
	// 若再对它们产出一次就是**双计**。docOwners 只用于 ① 的指针比较（判 anchorKind）。
	for _, cg := range f.Comments {
		kind, anchor := anchorOfComment(cg, docOwners, decls, specs, pkgName)
		for _, c := range cg.List {
			norm := normalizeCommentText(c.Text)
			hits := matchAll(norm, tokens)
			if len(hits) == 0 {
				continue
			}
			line := fset.Position(c.Pos()).Line
			text := strings.TrimSpace(c.Text)
			for _, tok := range hits {
				out = append(out, newViolation(rel, classComment, tok, kind, anchor, text, norm, line))
			}
		}
	}
	return out, nil
}

// collectAnchors 收集两级可命名实体（顶层声明 + GenDecl 内的 spec），
// 并建立「注释组 → 所有者名字」的反查表。
//
// ★ 为什么必须有 spec 级（②）：Core 里有 5 个多 spec 的 GenDecl 块内含产品名
// （adapter/manifest.go L14/L58、param_reconcile.go L48/L96、skip_cause.go L44 有 138 个 spec）。
// 若只锚到 GenDecl（= 首个 spec 名），**在块首插入一个常量会让块内所有违规的 anchor 一起漂移**
// —— 那 138 spec 的块里 3 条违规会同时变成「删旧 + 增新」式的身份漂移，凭空 3 条假红。
// spec 级锚定把漂移限制在「被改动的那一个 spec 内」。
//
// 反查表是 C3 ①（doc）判定的依据：**① 必须先于 ④（after）判断**，否则
// `// FooBar 是…` 这种 doc 注释会被归给上一个实体。
//
// （原先这里举的例子是一个真实的产品接口名，P1a 把它删掉了 ⇒ 注释指向了不存在的符号。
// 已改为占位名 FooBar，规则本身不变。指向已删符号的注释和悬空指针同性质：
// 读者会去找一个根本不存在的东西。）
//
// 消费点：scanFile（C1/C2 的 anchorAt 与 C3 的 anchorOfComment）。
func collectAnchors(f *ast.File) (decls, specs []declInfo, docOwners map[*ast.CommentGroup]string) {
	decls = make([]declInfo, 0, len(f.Decls))
	specs = make([]declInfo, 0, 16)
	docOwners = make(map[*ast.CommentGroup]string, len(f.Decls))

	for _, d := range f.Decls {
		switch v := d.(type) {
		case *ast.FuncDecl:
			name := ""
			if v.Name != nil {
				name = v.Name.Name
			}
			decls = append(decls, declInfo{Name: name, Pos: v.Pos(), End: v.End(), SpecFrom: -1, SpecTo: -1})
			if v.Doc != nil {
				docOwners[v.Doc] = name
			}
		case *ast.GenDecl:
			name := genDeclName(v)
			specFrom := len(specs)
			// 组内每个 spec 都是独立实体：它自己的 doc / 行尾注释归给它**自己**，
			// 而不是整组的名字（这就是 ② 的粒度）。
			for _, spec := range v.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					specName := ""
					if s.Name != nil {
						specName = s.Name.Name
					}
					specs = append(specs, declInfo{Name: specName, Pos: s.Pos(), End: s.End(), SpecFrom: -1, SpecTo: -1})
					if s.Doc != nil {
						docOwners[s.Doc] = specName
					}
					if s.Comment != nil {
						docOwners[s.Comment] = specName
					}
				case *ast.ValueSpec:
					specName := ""
					if len(s.Names) > 0 {
						specName = s.Names[0].Name
					}
					specs = append(specs, declInfo{Name: specName, Pos: s.Pos(), End: s.End(), SpecFrom: -1, SpecTo: -1})
					if s.Doc != nil {
						docOwners[s.Doc] = specName
					}
					if s.Comment != nil {
						docOwners[s.Comment] = specName
					}
				}
			}
			specTo := len(specs)
			if specTo == specFrom {
				specFrom, specTo = -1, -1
			}
			decls = append(decls, declInfo{
				Name: name, Pos: v.Pos(), End: v.End(),
				SpecFrom: specFrom, SpecTo: specTo,
			})
			if v.Doc != nil {
				docOwners[v.Doc] = name
			}
		}
	}
	sort.SliceStable(decls, func(i, j int) bool { return decls[i].Pos < decls[j].Pos })
	sort.SliceStable(specs, func(i, j int) bool { return specs[i].Pos < specs[j].Pos })
	return decls, specs, docOwners
}

// genDeclName 取 GenDecl 的首个 spec 名。import 组用 "import" 作为可读锚点。
//
// 消费点：topLevelDecls。
func genDeclName(d *ast.GenDecl) string {
	if d.Tok == token.IMPORT {
		return "import"
	}
	for _, spec := range d.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			return s.Name.Name
		case *ast.ValueSpec:
			if len(s.Names) > 0 {
				return s.Names[0].Name
			}
		}
	}
	return ""
}

// anchorAt 实现 §2.5 的 ②→③→④→⑤（①由 anchorOfComment 先判）：
//
//	② spec   : pos ∈ [TypeSpec/ValueSpec.Pos, End] → (inside, spec 名)      ★ 比 GenDecl 更细
//	③ decl   : pos ∈ [顶层声明.Pos, End]           → (inside, 名)           ★ GenDecl 细化到最近 spec
//	④ after  : 最后一个 End() < pos 的实体         → (after, 名)            ★ GenDecl 细化到块内最后 spec
//	⑤ header : 无任何前驱实体                      → (header, "<pkg>")
//
// 「细化到 spec」是 ③/④ 共同的规则：GenDecl 的名字取的是**首个 spec 名**，
// 块首插入一个常量它就变了 —— 那会让块内所有锚定到块名的违规「删旧增新」。
//
// C1/C2/C3 走**同一套**解析：否则同一文件里 C1 与 C3 的 anchor 语义会不一致，
// 面板「所属声明」列会互相矛盾。
//
// 消费点：scanFile 的 C1/C2 分支；anchorOfComment 在 ① 未命中后复用它。
func anchorAt(pos token.Pos, decls, specs []declInfo, pkgName string) (string, string) {
	for _, s := range specs {
		if s.Pos > pos {
			break // specs 已按 Pos 排序
		}
		if pos <= s.End {
			return anchorInside, s.Name // ②
		}
	}
	for _, d := range decls {
		if d.Pos > pos {
			break
		}
		if pos <= d.End {
			// ③：落在声明体内。GenDecl 的名字是**首个 spec 名**（块首增删就会变），
			// 所以再细化到块内最近的 spec —— 否则块内两 spec 之间的游离注释会锚到块名。
			if name, ok := refineToSpec(d, pos, specs); ok {
				return anchorInside, name
			}
			return anchorInside, d.Name
		}
	}
	// ④：最后一个 End() < pos 的实体。
	//
	// 为什么只遍历 decl 再细化到 spec，而不是把 spec 与 decl 一起按 End 比大小：
	// 顶层声明的区间互不重叠，且 decl.End 覆盖其全部 spec.End ⇒ 「spec 或 decl 取最近」
	// 的结果必然是那条 decl。但 decl 的名字是块首 spec 名（不稳定），所以**必须**细化到
	// 块内最后一个 pos 之前的 spec（架构师 §2.5 的明确要求）：
	// `var ( … )` 块后面的游离注释要锚到块内最后一个 spec，而不是块名。
	for i := len(decls) - 1; i >= 0; i-- {
		if decls[i].End < pos {
			if name, ok := refineToSpec(decls[i], pos, specs); ok {
				return anchorAfter, name
			}
			return anchorAfter, decls[i].Name
		}
	}
	return anchorHeader, "<" + pkgName + ">"
}

// refineToSpec 把一个「落在 GenDecl 上」的锚定细化到块内**最近的 spec**（最后一个 Pos ≤ pos 的 spec）。
//
// 返回 false 表示该声明不是多 spec 的 GenDecl，或块内还没有任何 spec 开始（只能锚到块名）。
//
// 消费点：anchorAt 的 ③ 与 ④ 分支；check_test.go 的 MN18 / TestAnchorCoreHygieneAfterFloatingCommentPrefersSpec。
func refineToSpec(d declInfo, pos token.Pos, specs []declInfo) (string, bool) {
	if d.SpecFrom < 0 || d.SpecTo <= d.SpecFrom || d.SpecTo > len(specs) {
		return "", false
	}
	name := ""
	for i := d.SpecFrom; i < d.SpecTo; i++ {
		if specs[i].Pos > pos {
			break
		}
		name = specs[i].Name
	}
	if name == "" {
		return "", false
	}
	return name, true
}

// anchorOfComment 实现 C3 的四分类，顺序**必须**是 ①→②→③→④→⑤。
//
// ① doc 先于 ④ after：doc 注释在实体 Pos() 之前，若先判 ④ 就会归给上一个实体
// （同类陷阱见 internal/worker/failure_facts_test.go 的 MN17）。
//
// 消费点：scanFile 的 C3 分支；check_test.go 的 MN12 / TestAnchorCoreHygieneClassification。
func anchorOfComment(cg *ast.CommentGroup, docOwners map[*ast.CommentGroup]string, decls, specs []declInfo, pkgName string) (string, string) {
	if name, ok := docOwners[cg]; ok {
		return anchorDoc, name
	}
	if cg == nil || len(cg.List) == 0 {
		return anchorHeader, "<" + pkgName + ">"
	}
	return anchorAt(cg.List[0].Pos(), decls, specs, pkgName)
}

// matchAll 返回 s 命中的**全部**产品词（小写比较、Contains 匹配）。
//
// §2.4：每个「节点 × 出现的 token」= 一条违规，所以同一行注释写
// `// StarRocks / Pulsar 一类` 产生 2 条（指纹因 token 不同而不同）；
// 而同一节点内同一 token 出现多次只算 1 条（词频不能影响指纹）。
//
// 消费点：scanFile 的 C1/C2/C3 三处。
func matchAll(s string, tokens []string) []string {
	lower := strings.ToLower(s)
	var hits []string
	for _, t := range tokens {
		if matchToken(lower, t) {
			hits = append(hits, t)
		}
	}
	return hits
}

// matchToken 是 §2.3 的 `contains` 唯一定义（lower 由调用方预先小写化）。
//
// 不用正则 `\b`：`_` 在正则里是 word 字符，`\bstarrocks\b` 匹配不上
// `starrocks_be_engine_requests_total`。
//
// 消费点：matchAll。
func matchToken(lower, tok string) bool {
	return strings.Contains(lower, tok)
}

// unquoteLiteral 解引号；失败时回退原始字面量（`"x"` 改成反引号形式不该算新身份）。
//
// 消费点：scanFile 的 C2 分支。
func unquoteLiteral(raw string) (string, bool) {
	s, err := strconv.Unquote(raw)
	if err != nil {
		return raw, false
	}
	return s, true
}

// normalizeCommentText 归一化注释文本：TrimSpace → 剥掉 `//` 或 `/* */` 外壳 →
// 连续空白折叠为单个空格 → 保留大小写。
//
// 缩进/换行风格变化不该算新身份；措辞变化**应该**算新身份（需人确认，MN14）。
//
// 消费点：scanFile 的 C3 分支（指纹的 normText）。
func normalizeCommentText(s string) string {
	t := strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(t, "//"):
		t = t[2:]
	case strings.HasPrefix(t, "/*"):
		t = strings.TrimSuffix(strings.TrimPrefix(t, "/*"), "*/")
	}
	return strings.Join(strings.Fields(t), " ")
}

// fingerprintInput 是指纹的输入（与 Violation 解耦，避免给 Violation 加不可序列化字段）。
//
// 消费点：fingerprint。
type fingerprintInput struct {
	// Path 仓库相对路径（/ 分隔）。
	Path string
	// Class C1|C2|C3。
	Class string
	// Token 命中的产品词（小写）。
	Token string
	// AnchorKind doc|inside|after|header。
	AnchorKind string
	// Anchor 顶层声明名或 "<pkg>"。
	Anchor string
	// NormText 归一化后的命中内容；**不含行号**（MN10 反证）。
	NormText string
}

// fingerprint 计算违规身份指纹（sha256 前 16 位）。
//
// 唯一不包含的自由度就是**行号**：插入空行、挪动函数都不改变指纹。
// 同一 anchor 内的重复违规按**条数**各自成一条（同一指纹出现两次就是两条）——
// 绝对零判据下任何一条都 FAIL，不存在「额度」，因此也不需要多重集增量比对。
//
// 消费点：newViolation；check_test.go 的 MN10/MN11（指纹稳定 + 条数不被合并）。
func fingerprint(in fingerprintInput) string {
	h := sha256.New()
	fmt.Fprintf(h, "corehygiene/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		in.Path, in.Class, in.Token, in.AnchorKind, in.Anchor, in.NormText)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// newViolation 组装一条违规并算好指纹。
//
// text 是给人看/给明细表定位的命中内容；norm 是归一化后进指纹的形态（C1/C2 与 text 相同）。
//
// 消费点：scanFile。
func newViolation(path, class, tok, anchorKind, anchor, text, norm string, line int) Violation {
	return Violation{
		Fingerprint: fingerprint(fingerprintInput{
			Path: path, Class: class, Token: tok,
			AnchorKind: anchorKind, Anchor: anchor, NormText: norm,
		}),
		Path:       path,
		Class:      class,
		Token:      tok,
		AnchorKind: anchorKind,
		Anchor:     anchor,
		Text:       text,
		Line:       line,
	}
}

// sortViolations 让输出确定（同输入必得同顺序），面板表格与测试断言才稳定。
//
// 消费点：scan。
func sortViolations(vs []Violation) {
	sort.SliceStable(vs, func(i, j int) bool {
		a, b := vs[i], vs[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Class != b.Class {
			return a.Class < b.Class
		}
		if a.Token != b.Token {
			return a.Token < b.Token
		}
		if a.AnchorKind != b.AnchorKind {
			return a.AnchorKind < b.AnchorKind
		}
		if a.Anchor != b.Anchor {
			return a.Anchor < b.Anchor
		}
		return a.Text < b.Text
	})
}

package corehygiene

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 判定三态。消费点：Report.Status；面板 StatusBanner 的绿/红/灰红三分支。
//
//	PASS  新增与待扣基线均为空，且无任何 Error
//	FAIL  新增（added）或待扣（removed）非空 —— 结论是「不通过」，但判定本身完成了
//	ERROR 无法判定（缺基线 / 缺目录 / 解析失败 / 0 文件 / 口径漂移）
const (
	statusPass  = "PASS"
	statusFail  = "FAIL"
	statusError = "ERROR"
)

// 以下 6+2 个 sentinel 的消费点：check_test.go 的 errors.Is 断言（MN07/MN08/MN09 等）、
// cmd/rsi-web 的 statusToHTTP（全部 → 500）。
var (
	// ErrRootMissing 仓库根不存在。
	// 消费点：Check 的入参校验；statusToHTTP 500。
	ErrRootMissing = errors.New("corehygiene: 仓库根不存在")
	// ErrNoCoreFiles 扫描到 0 个 .go 文件 —— **空扫描不等于零违规**。
	// 消费点：checkWith 的 fail closed 判定（MN07）。
	ErrNoCoreFiles = errors.New("corehygiene: 扫描到 0 个 .go 文件，结论无效")
	// ErrBaselineMissing 基线文件缺失。
	// 消费点：checkWith（MN08）。
	ErrBaselineMissing = errors.New("corehygiene: 基线文件缺失")
	// ErrBaselineInvalid 基线内容非法（JSON / schema 版本 / 读失败）。
	// 消费点：checkWith；面板「无法判定」横幅。
	ErrBaselineInvalid = errors.New("corehygiene: 基线内容非法")
	// ErrDirDigestMismatch Core 目录口径与基线不一致（删掉一个 Core 目录想变绿就撞这里）。
	// 消费点：checkWith（MN09）。
	ErrDirDigestMismatch = errors.New("corehygiene: Core 目录口径与基线不一致")
	// ErrParseFailed 有文件解析失败（解析不了就无法证明它干净）。
	// 消费点：checkWith；面板 errors 列表。
	ErrParseFailed = errors.New("corehygiene: 有文件解析失败")
	// ErrCoreDirMissing 某个登记的 Core 目录不存在。删掉目录不能变绿。
	// 消费点：checkWith；面板 errors 列表。
	ErrCoreDirMissing = errors.New("corehygiene: Core 目录缺失")
	// ErrScanIOFailed 扫描阶段的 I/O 级失败（遍历失败 / 依赖图扫描失败）。
	// 消费点：checkWith；statusToHTTP 500。
	ErrScanIOFailed = errors.New("corehygiene: 扫描失败")
)

// Report 是一次判定的全部结果。
//
// 字段表（每个字段都必须写消费点 —— AGENTS.md「不许无消费者字段」）：
//
//	Status                 → 消费点：CoreHygienePage StatusBanner（PASS 绿 / FAIL 红 / ERROR 灰红）
//	Root                   → 消费点：页面副标题「扫描根」
//	BaselinePath           → 消费点：BaselineCard 路径行
//	BaselinePresent        → 消费点：BaselineCard（缺基线时红字提示）
//	BaselineSchemaVersion  → 消费点：BaselineCard「schema 版本」
//	BaselineGeneratedAt    → 消费点：BaselineCard「基线生成时间」
//	BaselineViolationTotal → 消费点：KPI「基线违规」与当前值并排对比
//	BaselineEdgeTotal      → 消费点：KPI「基线依赖边」
//	CoreDirDigest          → 消费点：BaselineCard「口径指纹（前 8 位）」
//	FilesScanned           → 消费点：KPI 卡 + `===0` 时红色无效横幅
//	DurationMS             → 消费点：页头「耗时 Nms」（证明是现扫不是缓存）
//	ViolationTotal         → 消费点：KPI「当前违规」主数字
//	ByClass                → 消费点：ClassBreakdown 三行 Progress
//	ByToken                → 消费点：TokenBreakdown 两行 Progress
//	ByPackage              → 消费点：「按目录」Table（package/files/violations）
//	Violations             → 消费点：「违规明细」Table（含筛选与文本搜索）
//	Added                  → 消费点：红色 Alert「新增违规（必须修掉，不能用基线洗白）」
//	Removed                → 消费点：橙色 Alert「已消除但基线未扣除」
//	DependencyEdges        → 消费点：「依赖边」Table + 两个 Alert
//	Errors                 → 消费点：顶部红色 Alert；非空时强制渲染成「无法判定」
type Report struct {
	// Status 判定三态（PASS|FAIL|ERROR）。
	Status string `json:"status"`
	// Root 本次扫描的绝对路径（让人确认扫的是不是自己以为的工作区）。
	Root string `json:"root"`
	// BaselinePath 基线相对路径。
	BaselinePath string `json:"baseline_path"`
	// BaselinePresent 基线文件是否成功读取。
	BaselinePresent bool `json:"baseline_present"`
	// BaselineSchemaVersion 基线格式版本。
	BaselineSchemaVersion int `json:"baseline_schema_version"`
	// BaselineGeneratedAt 基线生成时间。
	BaselineGeneratedAt string `json:"baseline_generated_at"`
	// BaselineViolationTotal 基线承认的违规条数。
	BaselineViolationTotal int `json:"baseline_violation_total"`
	// BaselineEdgeTotal 基线承认的依赖边条数。
	BaselineEdgeTotal int `json:"baseline_edge_total"`
	// CoreDirDigest 当前口径指纹。
	CoreDirDigest string `json:"core_dir_digest"`
	// FilesScanned 本次扫描文件数。
	FilesScanned int `json:"files_scanned"`
	// DurationMS 本次判定耗时（毫秒）。
	DurationMS int64 `json:"duration_ms"`
	// ViolationTotal 当前违规条数。
	ViolationTotal int `json:"violation_total"`
	// ByClass 按类别（C1/C2/C3）的计数。
	ByClass map[string]int `json:"by_class"`
	// ByToken 按产品词的计数。
	ByToken map[string]int `json:"by_token"`
	// ByPackage 按目录的聚合。
	ByPackage []PackageStat `json:"by_package"`
	// Violations 当前全部违规（含行号，供人定位）。
	Violations []Violation `json:"violations"`
	// Added 本次新增或超量的违规（**必须修代码，不许 regenerate 洗掉**）。
	Added []Violation `json:"added"`
	// Removed 已消除但基线未扣除的违规（额度不能复用）。
	Removed []Violation `json:"removed"`
	// DependencyEdges 依赖边的三份清单。
	DependencyEdges EdgeReport `json:"dependency_edges"`
	// Errors 无法判定的原因（非空 ⇒ 前端强制按 ERROR 渲染）。
	Errors []string `json:"errors"`
}

// Violation 是一条违规身份。同时用于运行时报告与基线文件（forBaseline 归一化后）。
//
// 字段表（每个字段都必须写消费点 —— AGENTS.md「不许无消费者字段」）：
//
//	Fingerprint → 消费点：toMultiset/diff（判定的唯一键）
//	Path        → 消费点：明细表「文件」列；added/removed 报告里用于人读定位
//	Class       → 消费点：明细表「类别」列 + 筛选器；面板 by_class 计数
//	Token       → 消费点：明细表「产品」列 + 面板 by_token 分布
//	AnchorKind  → 消费点：明细表「所属位置」列（doc/inside/after/header）
//	Anchor      → 消费点：明细表「所属声明」列（最近的可命名实体，判断违规是否随实体迁走）
//	Text        → 消费点：明细表「命中内容」列（基线 review 的主要可读证据）
//	Line        → 消费点：明细表「行」列；**基线里必须为空**（MN15）
type Violation struct {
	// Fingerprint 违规身份（16 位 hex，不含行号）。
	Fingerprint string `json:"fingerprint"`
	// Path 仓库相对路径（/ 分隔）。
	Path string `json:"path"`
	// Class C1|C2|C3。
	Class string `json:"class"`
	// Token 命中的产品词（小写）。
	Token string `json:"token"`
	// AnchorKind doc|inside|after|header。
	AnchorKind string `json:"anchor_kind"`
	// Anchor 最近的可命名实体名（声明名或 spec 名；或 "<pkg>" / "import"）。
	// 语义是「最近的实体」，不是「一定是函数/类型名」—— GenDecl 块内的 const/var/type
	// 逐个 spec 锚定（§2.5 ②），所以它可能是某个常量名。
	Anchor string `json:"anchor"`
	// Text 命中内容原文（C1 标识符 / C2 解引号后的字符串 / C3 注释文本）。
	Text string `json:"text"`
	// Line 行号（仅运行时；基线里 omitempty 且被 forBaseline 置 0）。
	Line int `json:"line,omitempty"`
}

// forBaseline 返回可落盘的副本：Line 置 0（行号会漂移）、Text 截断到 baselineTextLimit。
//
// 消费点：normalizeBaseline ← writeBaseline ← baseline_update_test.go（MN15）。
func (v Violation) forBaseline() Violation {
	out := v
	out.Line = 0
	out.Text = truncateRunes(v.Text, baselineTextLimit)
	return out
}

// PackageStat 是按目录的聚合。
//
// 字段表（每个字段都必须写消费点）：
//
//	Package    → 消费点：「按目录」Table 第一列
//	Files      → 消费点：「按目录」Table 第二列（含违规文件数，各包之和 = 报告 files 总数口径）
//	Violations → 消费点：「按目录」Table 第三列（默认排序键）
type PackageStat struct {
	// Package 目录（仓库相对，/ 分隔）。
	Package string `json:"package"`
	// Files 该目录**含违规**的文件数（不是被扫描文件数，理由见 fillFromScan）。
	Files int `json:"files"`
	// Violations 该目录的违规条数。
	Violations int `json:"violations"`
}

// Edge 是 Core 包到禁止目标的依赖边。
//
// 字段表（每个字段都必须写消费点）：
//
//	Fingerprint → 消费点：toMultiset/diff（与违规共用同一套比较器）
//	From        → 消费点：「依赖边」Table「From」列
//	To          → 消费点：「依赖边」Table「To」列
//	Kind        → 消费点：「依赖边」Table 的红色/橙色 Tag（prod 立即 FAIL，test 是迁移目标）
//	Chain       → 消费点：「依赖边」Table「路径链」列（识别中性包装包）
//	ViaFiles    → 消费点：「依赖边」Table「制造文件」列；**基线里必须为空**（MN15）
type Edge struct {
	// Fingerprint 边身份（from+to+chain，不含 via 文件）。
	Fingerprint string `json:"fingerprint"`
	// From Core 包目录。
	From string `json:"from"`
	// To 禁止目标包目录。
	To string `json:"to"`
	// Kind prod|test。
	Kind string `json:"kind"`
	// Chain 依赖路径（首元素是 Core 包，末元素是禁止目标）。
	Chain []string `json:"chain"`
	// ViaFiles 制造这条边的文件（仅运行时）。
	ViaFiles []string `json:"via_files,omitempty"`
}

// forBaseline 返回可落盘的副本：ViaFiles 置 nil（多一个文件 import 同一目标不算新增耦合面）。
//
// 消费点：normalizeBaseline ← writeBaseline（MN15）。
func (e Edge) forBaseline() Edge {
	out := e
	out.ViaFiles = nil
	return out
}

// EdgeReport 是依赖边的三份清单。
//
// 字段表（每个字段都必须写消费点）：
//
//	Current → 消费点：「依赖边」Table 数据源
//	Added   → 消费点：红色 Alert（本次新增耦合）
//	Removed → 消费点：橙色 Alert（已消除但基线未扣除）
type EdgeReport struct {
	// Current 当前扫描到的全部禁止边。
	Current []Edge `json:"current"`
	// Added 本次新增或超量的边。
	Added []Edge `json:"added"`
	// Removed 已消除但基线未扣除的边。
	Removed []Edge `json:"removed"`
}

// Check 是唯一导出入口：扫描 + 读基线 + 判定。
//
// 返回 (Report, nil) 表示判定完成（Status 为 PASS 或 FAIL）；
// 返回 (Report, err) 表示**无法判定**（Status 为 ERROR，Errors 非空）。
//
// 硬约束：「扫描结果为空」永远不等于「零违规」。缺基线、缺目录、解析失败、0 文件
// 四种情况都是「无法判定」，不是「通过」——允许它们变成 PASS 的那一刻，最省力的作弊
// 方式就从「改代码」变成「改环境」。
//
// 消费点：cmd/rsi-web handleCoreHygiene；tests/core_hygiene_test.go；CLI。
func Check(root string) (Report, error) {
	return checkWith(root, defaultConfig())
}

// checkWith 是 Check 的可注入版本：测试用 t.TempDir() 造 Core 目录做 fixture。
//
// 消费点：Check；check_test.go 的 MN04/MN05/MN08/MN09/MN11/MN14。
func checkWith(root string, cfg scanConfig) (rep Report, repErr error) {
	started := time.Now()
	rep = newReport(root, cfg)
	defer func() { rep.DurationMS = time.Since(started).Milliseconds() }()

	abs, err := filepath.Abs(root)
	if err != nil {
		return errorReport(rep, ErrRootMissing, "无法解析仓库根路径："+root)
	}
	info, statErr := os.Stat(abs)
	if statErr != nil || !info.IsDir() {
		return errorReport(rep, ErrRootMissing, "仓库根不存在："+abs)
	}
	rep.Root = abs

	res, scanErr := scan(abs, cfg)
	if scanErr != nil {
		return errorReport(rep, ErrScanIOFailed, "扫描失败："+scanErr.Error())
	}
	rep.FilesScanned = res.FilesScanned
	rep.fillFromScan(res)

	// ① 空扫描必须 fail closed（删掉目录 / 改错 root 就全绿是最致命的假绿）。
	if res.FilesScanned == 0 {
		return errorReport(rep, ErrNoCoreFiles, ErrNoCoreFiles.Error())
	}
	// ② Core 目录缺失：删掉一个 Core 目录不能变绿。
	if len(res.MissingDirs) > 0 {
		return errorReport(rep, ErrCoreDirMissing,
			"Core 目录缺失："+strings.Join(res.MissingDirs, ", "))
	}
	// ③ 解析失败：解析不了就无法证明它干净。
	if len(res.ParseFailures) > 0 {
		return errorReport(rep, ErrParseFailed, fmt.Sprintf("解析失败 %d 个文件：%s",
			len(res.ParseFailures), strings.Join(res.ParseFailures, ", ")))
	}

	// ④ 基线：缺失 / schema 不符 / 口径漂移 都是「无法判定」。
	base, baseErr := LoadBaseline(abs)
	if baseErr != nil {
		return errorReport(rep, classifyBaselineErr(baseErr), baseErr.Error())
	}
	rep.BaselinePresent = true
	rep.BaselineSchemaVersion = base.SchemaVersion
	rep.BaselineGeneratedAt = base.GeneratedAt
	rep.BaselineViolationTotal = len(base.Violations)
	rep.BaselineEdgeTotal = len(base.DependencyEdges)
	if base.FilesScanned <= 0 {
		return errorReport(rep, ErrNoCoreFiles, "基线 files_scanned 为空，基线内容无效")
	}
	if base.CoreDirDigest != rep.CoreDirDigest {
		return errorReport(rep, ErrDirDigestMismatch, fmt.Sprintf(
			"Core 目录口径已变更（基线 %s / 当前 %s），请重生成基线",
			shortDigest(base.CoreDirDigest), shortDigest(rep.CoreDirDigest)))
	}

	// ⑤ 依赖边：Core 生产/测试代码到具体 Adapter / bootstrap 的耦合面。
	curEdges, depErr := scanDeps(abs, cfg)
	if depErr != nil {
		return errorReport(rep, ErrScanIOFailed, "依赖边扫描失败："+depErr.Error())
	}
	rep.DependencyEdges.Current = curEdges

	// ⑥ 多重集比对：added 与 removed **都** FAIL。
	addedV, removedV := diffViolations(base.Violations, res.Violations)
	addedE, removedE := diffEdges(base.DependencyEdges, curEdges)
	rep.Added = addedV
	rep.Removed = removedV
	rep.DependencyEdges.Added = addedE
	rep.DependencyEdges.Removed = removedE

	if len(addedV) > 0 || len(removedV) > 0 || len(addedE) > 0 || len(removedE) > 0 {
		rep.Status = statusFail
		return rep, nil
	}
	rep.Status = statusPass
	return rep, nil
}

// newReport 造一个字段全部初始化的空报告。
//
// ★ 这里每个切片/map **必须**初始化，不是风格问题：Go 的 nil 切片序列化成 `null`，
// 而 §5.2 要求数组不出现 null。更实际的问题是「0 条」与「没扫」在 JSON 上必须可区分 ——
// nil ⇒ null ⇒ 前端 Array.isArray 为 false ⇒ 读成「这个字段没有」。
// 依赖边三份清单尤其要注意：ERROR 态下 scanDeps 根本没跑，正是靠 `current: []`
// （而不是 null）表达「扫过、但为 0 条」与「没扫」的差别。
// 证据：cmd/rsi-web 的 TestDumpHygieneResponseBodies 会对真实响应体逐键断言非 null。
//
// 消费点：checkWith。
func newReport(root string, cfg scanConfig) Report {
	return Report{
		Status:        statusError,
		Root:          root,
		BaselinePath:  BaselinePath,
		CoreDirDigest: coreDirDigest(cfg.Packages, cfg.FlatDirs),
		ByClass:       make(map[string]int, 3),
		ByToken:       make(map[string]int, 2),
		ByPackage:     []PackageStat{},
		Violations:    []Violation{},
		Added:         []Violation{},
		Removed:       []Violation{},
		DependencyEdges: EdgeReport{
			Current: []Edge{},
			Added:   []Edge{},
			Removed: []Edge{},
		},
		Errors: []string{},
	}
}

// errorReport 把一个「无法判定」的结果打包成 (Report, error)。
//
// 消费点：checkWith 的全部 ERROR 分支。
func errorReport(rep Report, code error, msgs ...string) (Report, error) {
	rep.Status = statusError
	rep.Errors = append(rep.Errors, msgs...)
	return rep, code
}

// classifyBaselineErr 把 LoadBaseline 的包装错误还原成 sentinel（供 errors.Is 断言）。
//
// 消费点：checkWith 的基线分支。
func classifyBaselineErr(err error) error {
	switch {
	case errors.Is(err, ErrBaselineMissing):
		return ErrBaselineMissing
	case errors.Is(err, ErrBaselineInvalid):
		return ErrBaselineInvalid
	}
	return ErrBaselineInvalid
}

// fillFromScan 把扫描结果聚合进 Report（明细 / by_class / by_token / by_package）。
//
// ★ by_package.Files 是**含违规的文件数**，不是「被扫描的文件数」：
// §5.2 的样例是 `internal/controlplane files=18`（该包 199 条违规、18 个文件有违规），
// 而 §0.2 的「含违规文件数 58」正好等于各包 files 之和 —— 两者互为自证。
// 若这里填成被扫描文件数（214），面板「按目录」列的语义就变成「目录有多大」，
// 与「哪个目录最脏」的问题无关，且与 §0.2 的 58 对不上。
//
// 消费点：checkWith。
func (r *Report) fillFromScan(res scanResult) {
	r.Violations = res.Violations
	r.ViolationTotal = len(res.Violations)

	for _, v := range res.Violations {
		r.ByClass[v.Class]++
		r.ByToken[v.Token]++
	}

	// 每个目录：违规条数 + 有违规的文件集合（用集合而不是计数，避免同一文件多类重复计）。
	violByPkg := make(map[string]int, 32)
	filesByPkg := make(map[string]map[string]struct{}, 32)
	for _, v := range res.Violations {
		pkg := packageOf(v.Path)
		violByPkg[pkg]++
		if filesByPkg[pkg] == nil {
			filesByPkg[pkg] = make(map[string]struct{}, 8)
		}
		filesByPkg[pkg][v.Path] = struct{}{}
	}

	stats := make([]PackageStat, 0, len(violByPkg))
	for pkg, n := range violByPkg {
		stats = append(stats, PackageStat{Package: pkg, Files: len(filesByPkg[pkg]), Violations: n})
	}
	// 默认排序：violations 降序、同数按目录名升序（面板默认排序键，§5.2）。
	sort.SliceStable(stats, func(i, j int) bool {
		if stats[i].Violations != stats[j].Violations {
			return stats[i].Violations > stats[j].Violations
		}
		return stats[i].Package < stats[j].Package
	})
	r.ByPackage = stats
}

// multiset 是「身份指纹 → 重数」。
//
// 为什么必须是多重集而不是集合：同一 anchor 内出现 6 处完全相同的违规时，集合只能表达
// 「有」；删掉一处（6→5）集合不变 ⇒ 静默通过。多重集才能表达「额度不能复用」。
//
// 消费点：diffViolations / diffEdges。
type multiset map[string]int

// toMultiset 统计每个指纹的重数。
//
// 消费点：diffViolations / diffEdges。
func toMultiset(fps []string) multiset {
	ms := make(multiset, len(fps))
	for _, fp := range fps {
		ms[fp]++
	}
	return ms
}

// diff 计算 added / removed（返回的切片里指纹按重数重复出现）。
//
// 消费点：diffViolations / diffEdges；check_test.go 的 MN04/MN11。
func diff(base, cur multiset) (added, removed []string) {
	for fp, n := range cur {
		if extra := n - base[fp]; extra > 0 {
			for i := 0; i < extra; i++ {
				added = append(added, fp)
			}
		}
	}
	for fp, n := range base {
		if missing := n - cur[fp]; missing > 0 {
			for i := 0; i < missing; i++ {
				removed = append(removed, fp)
			}
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return added, removed
}

// diffViolations 比对新旧违规账本，返回带明细的 added / removed。
//
// 消费点：checkWith。
func diffViolations(base, cur []Violation) (added, removed []Violation) {
	baseMS := toMultiset(violationFingerprints(base))
	curMS := toMultiset(violationFingerprints(cur))
	addedFPs, removedFPs := diff(baseMS, curMS)
	return pickViolations(cur, addedFPs), pickViolations(base, removedFPs)
}

// diffEdges 比对新旧依赖边账本（与违规共用同一套比较器与判定规则）。
//
// 消费点：checkWith。
func diffEdges(base, cur []Edge) (added, removed []Edge) {
	baseMS := toMultiset(edgeFingerprints(base))
	curMS := toMultiset(edgeFingerprints(cur))
	addedFPs, removedFPs := diff(baseMS, curMS)
	return pickEdges(cur, addedFPs), pickEdges(base, removedFPs)
}

// violationFingerprints 抽出指纹列表。
//
// 消费点：diffViolations。
func violationFingerprints(vs []Violation) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.Fingerprint)
	}
	return out
}

// edgeFingerprints 抽出指纹列表。
//
// 消费点：diffEdges。
func edgeFingerprints(es []Edge) []string {
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, e.Fingerprint)
	}
	return out
}

// pickViolations 按指纹（含重数）从池子里取明细；取不到时退化为池内同指纹的最后一条。
//
// 消费点：diffViolations。
func pickViolations(pool []Violation, fps []string) []Violation {
	return pickByFingerprint(pool, fps, violationFingerprint, sortViolations)
}

// pickEdges 按指纹取边明细（与 pickViolations 共用同一份重数语义，避免两处实现漂移）。
//
// 消费点：diffEdges。
func pickEdges(pool []Edge, fps []string) []Edge {
	return pickByFingerprint(pool, fps, edgeFingerprintOf, sortEdges)
}

// violationFingerprint 取违规指纹（泛型取键函数）。
//
// 消费点：pickViolations。
func violationFingerprint(v Violation) string { return v.Fingerprint }

// edgeFingerprintOf 取边指纹（泛型取键函数）。
//
// 消费点：pickEdges。
func edgeFingerprintOf(e Edge) string { return e.Fingerprint }

// pickByFingerprint 是「按指纹重数取明细」的唯一实现。
//
// 为什么需要它：diff 只回指纹（含重数），但报告要的是**明细**（文件/行/文本），
// 否则 added 列表在面板上只有一串 hash，人无法定位。
//
// 消费点：pickViolations / pickEdges。
func pickByFingerprint[T any](pool []T, fps []string, fingerprintOf func(T) string, sortFn func([]T)) []T {
	byFP := make(map[string][]T, len(pool))
	for _, item := range pool {
		fp := fingerprintOf(item)
		byFP[fp] = append(byFP[fp], item)
	}
	out := make([]T, 0, len(fps))
	used := make(map[string]int, len(fps))
	for _, fp := range fps {
		list := byFP[fp]
		if len(list) == 0 {
			continue
		}
		idx := used[fp]
		if idx >= len(list) {
			idx = len(list) - 1
		}
		out = append(out, list[idx])
		used[fp] = idx + 1
	}
	sortFn(out)
	return out
}

// truncateRunes 按 rune 截断（中文不会被切成半个字）。
//
// 消费点：Violation.forBaseline。
func truncateRunes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit])
}

// shortDigest 取指纹前 8 位用于人读的错误文案。
//
// 消费点：checkWith 的口径漂移报错。
func shortDigest(digest string) string {
	if len(digest) <= 8 {
		return digest
	}
	return digest[:8]
}

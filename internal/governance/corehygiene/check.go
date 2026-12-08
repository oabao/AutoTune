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
//	PASS  违规 0 条且禁止依赖边 0 条（绝对零 —— 没有任何「合法存量额度」）
//	FAIL  违规或依赖边非零 —— 结论是「不通过」，但判定本身完成了
//	ERROR 无法判定（缺目录 / 目录空壳 / 解析失败 / 0 文件 / 口径不符 / 依赖图扫不动）
const (
	statusPass  = "PASS"
	statusFail  = "FAIL"
	statusError = "ERROR"
)

// 以下 6 个 sentinel 的消费点：check_test.go 的 errors.Is 断言（TestCoreHygieneSentinelCoverage、
// TestInsufficientEvidenceNeverPasses 等）、cmd/rsi-web 的 statusToHTTP（全部 → 500）。
//
// P7b 删除了两个「基线」相关 sentinel（缺失 / 非法）：基线机制整体消失后它们再无生产者，
// 留着就是「无消费者字段」，还会让 sentinel 覆盖表变成假清单。
var (
	// ErrRootMissing 仓库根不存在。
	// 消费点：Check 的入参校验；statusToHTTP 500。
	ErrRootMissing = errors.New("corehygiene: 仓库根不存在")
	// ErrNoCoreFiles 扫描到 0 个 .go 文件 —— **空扫描不等于零违规**。
	// 消费点：checkWith 的 ① 判定（TestZeroFilesNeverPasses）。
	ErrNoCoreFiles = errors.New("corehygiene: 扫描到 0 个 .go 文件，结论无效")
	// ErrDirDigestMismatch 运行时口径指纹与**声明的期望口径**不一致
	// （改小了目录清单想变绿就撞这里）。
	// 消费点：checkWith 的 ④a；statusToHTTP 500。
	ErrDirDigestMismatch = errors.New("corehygiene: Core 目录口径与声明口径不一致")
	// ErrParseFailed 有文件解析失败（解析不了就无法证明它干净）。
	// 消费点：checkWith 的 ③；面板 errors 列表。
	ErrParseFailed = errors.New("corehygiene: 有文件解析失败")
	// ErrCoreDirMissing 某个登记的 Core 目录不存在，或存在但一个 .go 都扫不到。
	// 删掉目录 / 清空目录都不能变绿。
	// 消费点：checkWith 的 ②（缺失）与 ④b（空壳）；面板 errors 列表。
	ErrCoreDirMissing = errors.New("corehygiene: Core 目录缺失")
	// ErrScanIOFailed 扫描阶段的 I/O 级失败（遍历失败 / 依赖图扫描失败）。
	// 消费点：checkWith 的 ⑤；statusToHTTP 500。
	ErrScanIOFailed = errors.New("corehygiene: 扫描失败")
)

// Report 是一次判定的全部结果。
//
// 字段表（每个字段都必须写消费点 —— AGENTS.md「不许无消费者字段」）：
//
//	Status            → 消费点：CoreHygienePage StatusBanner（PASS 绿 / FAIL 红 / ERROR 灰红）
//	Root              → 消费点：页面副标题「扫描根」
//	CoreDirDigest     → 消费点：ScopeCard「口径指纹」；checkWith 的 ④a 与 ScopeDigestPinned 比对
//	ScopeDigestPinned → 消费点：ScopeCard「声明口径」（与 CoreDirDigest 并排显示，事实陈述不借状态色）
//	FilesScanned      → 消费点：KPI 卡 + `===0` 时红色无效横幅
//	ScopeFilesByDir   → 消费点：ScopeCard「每目录扫到文件数」（含 0 项，回答「真 0 还是没扫」）
//	DurationMS        → 消费点：页头「耗时 Nms」（证明是现扫不是缓存）
//	ViolationTotal    → 消费点：KPI「违规」主数字；⑥ 的绝对零判定
//	ByClass           → 消费点：ClassBreakdown 三行 Progress
//	ByToken           → 消费点：TokenBreakdown 两行 Progress
//	ByPackage         → 消费点：「按目录」Table（package/files/violations）
//	Violations        → 消费点：「违规明细」Table（FAIL 的全部证据）+ CLI / 门禁的失败明细
//	DependencyEdges   → 消费点：「依赖边」Table（FAIL 的另一半证据）
//	Errors            → 消费点：顶部红色 Alert；非空时强制渲染成「无法判定」
type Report struct {
	// Status 判定三态（PASS|FAIL|ERROR）。
	Status string `json:"status"`
	// Root 本次扫描的绝对路径（让人确认扫的是不是自己以为的工作区）。
	Root string `json:"root"`
	// CoreDirDigest 本次**运行时**口径指纹（由 cfg 的目录清单算出）。
	CoreDirDigest string `json:"core_dir_digest"`
	// ScopeDigestPinned 本口径**声明**的期望指纹（生产 = 钉死常量）。
	ScopeDigestPinned string `json:"scope_digest_pinned"`
	// FilesScanned 本次扫描文件数。
	FilesScanned int `json:"files_scanned"`
	// ScopeFilesByDir 每个登记目录贡献的 .go 文件数（含 0 与缺失项记 0）。
	ScopeFilesByDir map[string]int `json:"scope_files_by_dir"`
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
	// DependencyEdges 当前禁止依赖边（只有 current 一份清单：绝对零没有「增量」概念）。
	DependencyEdges EdgeReport `json:"dependency_edges"`
	// Errors 无法判定的原因（非空 ⇒ 前端强制按 ERROR 渲染）。
	Errors []string `json:"errors"`
}

// Violation 是一条违规身份（运行时报告与明细表共用）。
//
// 字段表（每个字段都必须写消费点 —— AGENTS.md「不许无消费者字段」）：
//
//	Fingerprint → 消费点：明细表行键；测试断言「无关改动不改变违规身份」（sortedFingerprints）
//	Path        → 消费点：明细表「文件」列
//	Class       → 消费点：明细表「类别」列 + 筛选器；面板 by_class 计数
//	Token       → 消费点：明细表「产品」列 + 面板 by_token 分布
//	AnchorKind  → 消费点：明细表「所属位置」列（doc/inside/after/header）
//	Anchor      → 消费点：明细表「所属声明」列（最近的可命名实体，判断违规是否随实体迁走）
//	Text        → 消费点：明细表「命中内容」列（人读定位的主要证据）
//	Line        → 消费点：明细表「行」列（**不参与指纹**，否则每次插空行都假红）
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
	// 逐个 spec 锚定，所以它可能是某个常量名。
	Anchor string `json:"anchor"`
	// Text 命中内容原文（C1 标识符 / C2 解引号后的字符串 / C3 注释文本）。
	Text string `json:"text"`
	// Line 行号（仅运行时展示；进指纹会让无关提交假红）。
	Line int `json:"line,omitempty"`
}

// PackageStat 是按目录的聚合。
//
// 字段表（每个字段都必须写消费点）：
//
//	Package    → 消费点：「按目录」Table 第一列
//	Files      → 消费点：「按目录」Table 第二列（含违规文件数，各包之和 = 含违规文件总数）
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
//	Fingerprint → 消费点：边去重键（scanDeps）；测试断言边身份稳定
//	From        → 消费点：「依赖边」Table「From」列
//	To          → 消费点：「依赖边」Table「To」列
//	Kind        → 消费点：「依赖边」Table 的红色/橙色 Tag（prod 立即 FAIL，test 是迁移目标）
//	Chain       → 消费点：「依赖边」Table「路径链」列（识别中性包装包）
//	ViaFiles    → 消费点：「依赖边」Table「制造文件」列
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

// EdgeReport 是禁止依赖边的清单。
//
// 字段表（每个字段都必须写消费点）：
//
//	Current → 消费点：「依赖边」Table 数据源；⑥ 的绝对零判定（ERROR 态一律空数组，是否真扫过只看 Status）
type EdgeReport struct {
	// Current 当前扫描到的全部禁止边。
	Current []Edge `json:"current"`
}

// Check 是唯一导出入口：扫描 + 判定（绝对零）。
//
// 返回 (Report, nil) 表示判定完成（Status 为 PASS 或 FAIL）；
// 返回 (Report, err) 表示**无法判定**（Status 为 ERROR，Errors 非空）。
//
// 硬约束：「扫描结果为空 / 扫描口径被改小 / 目录空壳」永远不等于「零违规」。
// 0 文件、缺目录、目录空壳、解析失败、口径不符、依赖图扫不动 —— 六种情况都是「无法判定」，
// 不是「通过」。允许它们变成 PASS 的那一刻，最省力的作弊方式就从「改代码」变成「改环境」。
//
// 消费点：cmd/rsi-web handleCoreHygiene；tests/core_hygiene_test.go；CLI。
func Check(root string) (Report, error) {
	return checkWith(root, defaultConfig())
}

// checkWith 是 Check 的可注入版本：测试用 t.TempDir() 造 Core 目录做 fixture。
//
// 判定链（顺序**不可调换**，见 docs/governance/p7b-design.md §3）：
//
//	① res.FilesScanned == 0                    → ERROR ErrNoCoreFiles
//	② len(res.MissingDirs) > 0                 → ERROR ErrCoreDirMissing
//	③ len(res.ParseFailures) > 0               → ERROR ErrParseFailed
//	④a rep.CoreDirDigest != cfg.Digest         → ERROR ErrDirDigestMismatch
//	④b len(res.EmptyCoreDirs) > 0              → ERROR ErrCoreDirMissing
//	⑤ scanDeps 失败                            → ERROR ErrScanIOFailed
//	⑥ 违规或禁止依赖边非零                      → FAIL，否则 PASS
//
// ④ 必须在 ⑤ 之前：口径门提前中止时不去跑 scanDeps，避免在一堆「已扫出的边」里
// 反推「到底是口径不符还是依赖图坏了」。注意 `dependency_edges.current` 在 ERROR 态下
// 一律是 `[]`（⑤ 也在成功后才回填），但 `[]` **不能**区分「没扫」与「扫了 0 条 / 扫了但失败」
// —— 两者在数据层同形；真正区分「这一步跑没跑」的是 Status=ERROR + Errors 文案，不是数组空不空。
// （TestCoreHygieneScopeGatePrecedesDepScan 钉住「④ 先于 ⑤」。）
//
// ⑥ 的附注（别以为漏了反作弊）：P7a 里 `removed` 非空也判 FAIL，是为了防
// 「删旧增新复用额度」。绝对零下**不需要替代** —— 不存在任何「合法存量额度」，
// 也就不存在「删旧增新复用额度」的攻击面：删掉一条违规只会让条数变少，而 PASS 要求它为 0。
//
// 消费点：Check；check_test.go 的全部判定用例。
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
	// ④a 口径钉死：运行时口径必须等于**声明的**期望口径。
	// 生产下声明值就是 pinnedCoreDirDigest 字面量 —— 改小了目录清单必须同时改常量，
	// 两处都在同一个 diff 里，评审时无法只看到一半。
	if rep.CoreDirDigest != cfg.Digest {
		return errorReport(rep, ErrDirDigestMismatch, fmt.Sprintf(
			"Core 目录口径与声明口径不符（运行时 %s / 声明 %s）：增删登记目录必须同步改 pinnedCoreDirDigest",
			shortDigest(rep.CoreDirDigest), shortDigest(cfg.Digest)))
	}
	// ④b 逐目录非空：目录在但一个 .go 都没扫到 ⇒ 扫描面被悄悄挖空了。
	// 文案必须与 ② 明显不同：同一个 sentinel 承载两种语义，文案是唯一区分手段。
	if len(res.EmptyCoreDirs) > 0 {
		return errorReport(rep, ErrCoreDirMissing,
			"Core 目录存在但未扫到任何 .go 文件："+strings.Join(res.EmptyCoreDirs, ", "))
	}

	// ⑤ 依赖边：Core 生产/测试代码到具体 Adapter / bootstrap 的耦合面。
	curEdges, depErr := scanDeps(abs, cfg)
	if depErr != nil {
		return errorReport(rep, ErrScanIOFailed, "依赖边扫描失败："+depErr.Error())
	}
	rep.DependencyEdges.Current = curEdges

	// ⑥ 绝对零：任何一条违规或依赖边都 FAIL（比 P7a 的 added/removed 判据严格得多）。
	if len(res.Violations) > 0 || len(curEdges) > 0 {
		rep.Status = statusFail
		return rep, nil
	}
	rep.Status = statusPass
	return rep, nil
}

// newReport 造一个字段全部初始化的空报告。
//
// ★ 这里每个切片/map **必须**初始化，不是风格问题：Go 的 nil 切片序列化成 `null`，
// 而契约要求数组不出现 null（前端 Array.isArray 对 null 为 false ⇒ 读成「字段缺失」而非「空清单」）。
// 注意：`[]` 本身**不能**区分「没扫描」与「扫描结果为零」—— 两者 JSON 上都是 `[]`；
// 初始化切片只为保证「字段一定存在且是数组」，不承担「表达有没有扫」的语义。
// 真正区分「跑没跑」的是判定完成状态（Status=ERROR + Errors 非空 vs PASS/FAIL）——
// ERROR 也可能来自 ⑤：scanDeps 跑完后失败，此时 `current` 同样是 `[]`。
// 证据：cmd/rsi-web 的 TestDumpHygieneResponseBodies 会对真实响应体逐键断言非 null。
//
// 消费点：checkWith。
func newReport(root string, cfg scanConfig) Report {
	return Report{
		Status:            statusError,
		Root:              root,
		CoreDirDigest:     coreDirDigest(cfg.Packages, cfg.FlatDirs),
		ScopeDigestPinned: cfg.Digest,
		ScopeFilesByDir:   map[string]int{},
		ByClass:           make(map[string]int, 3),
		ByToken:           make(map[string]int, 2),
		ByPackage:         []PackageStat{},
		Violations:        []Violation{},
		DependencyEdges:   EdgeReport{Current: []Edge{}},
		Errors:            []string{},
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

// fillFromScan 把扫描结果聚合进 Report（明细 / by_class / by_token / by_package / 每目录文件数）。
//
// ★ by_package.Files 是**含违规的文件数**，不是「被扫描的文件数」：
// 面板「按目录」列要回答的是「哪个目录最脏」，不是「目录有多大」。
// 若填成被扫描文件数，语义就退化成后者。
//
// 消费点：checkWith。
func (r *Report) fillFromScan(res scanResult) {
	r.Violations = res.Violations
	r.ViolationTotal = len(res.Violations)
	// 每目录文件数：直接来自逐起点统计（含 0 与缺失项），供 ScopeCard 渲染完整口径清单。
	r.ScopeFilesByDir = res.FilesByDir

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
	// 默认排序：violations 降序、同数按目录名升序（面板默认排序键）。
	sort.SliceStable(stats, func(i, j int) bool {
		if stats[i].Violations != stats[j].Violations {
			return stats[i].Violations > stats[j].Violations
		}
		return stats[i].Package < stats[j].Package
	})
	r.ByPackage = stats
}

// shortDigest 取指纹前 8 位用于人读的错误文案。
//
// 消费点：checkWith 的口径不符报错（运维要能一眼比对「哪一位不一样」）。
func shortDigest(digest string) string {
	if len(digest) <= 8 {
		return digest
	}
	return digest[:8]
}

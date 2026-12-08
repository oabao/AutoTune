package corehygiene

// 本文件是守卫自己的变异测试（docs/governance/p7b-design.md §7 的 MN01–MN14 + MN-exempt
// + MN-self + MN-frozen）。每一条都对应一种「守卫看起来在守、其实漏了」的失败方式：
//
//	MN01 只扫标识符 ⇒ 144 条 C3 全部隐形
//	MN02 漏 *ast.BasicLit ⇒ positioning §10.2 点名的 "starrocks-be" 那行检查等于没写
//	MN03 只扫引用不扫声明 ⇒ 接口名/类型名/字段名全部漏
//	MN04 判定退化成「总数不变就算过」⇒ 同数互换永远合法
//	MN05 按文件白名单判定 ⇒ 新增文件被静默放过
//	MN06 只查文本不查依赖边 ⇒ 零文本违规的耦合全部隐形
//	MN07 空扫描当 PASS ⇒ 改错 root / 删目录就全绿（最致命的假绿）
//	MN08 信息不足当「无违规可对照」（P7b：拆成 TestInsufficientEvidenceNeverPasses 等 6 条）
//	MN09 偷偷删掉一个 Core 目录来变绿
//	MN10 反向：行号混进指纹 ⇒ 每次无关提交假红
//	MN11 计数退化成 set ⇒ 复制一条违规静默通过
//	MN12 按 CommentGroup 判断 ⇒ 4 行文档组算 1 条且不可定位
//	MN13 只查直接 import ⇒ 中性包装包形成的传递依赖隐形
//	MN14 指纹不含 text ⇒ 改措辞就能绕过
//
// ★ P7b 起判定是**绝对零**（Core 产品名违规 0 条且禁止依赖边 0 条），基线机制整体删除：
// 因此 MN04/MN05/MN11/MN13/MN14 的断言从「added/removed 增量」改成
// violation_total / violations / dependency_edges.current / status —— 测试意图不变，
// 判据反而更强（任何非零都 FAIL，不再有「合法存量额度」）。MN10/MN18 这类**反向**用例
// 不再断言 PASS（绝对零下 fixture 自带违规 ⇒ 恒 FAIL），改成断言「指纹多重集不变 + 判定
// 结果不变」，它守的仍然是「无关改动不得改变违规身份」。
//
// 所有 fixture 都造在 t.TempDir() 里：仓库里不允许出现违规样本，否则 fixture 与真实仓库互相污染。

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// repoRoot 定位仓库根（tests 需要读真实文件做 MN10 的「真实内容」）。
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("取工作目录失败: %v", err)
	}
	for i := 0; i < 8; i++ {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("找不到 go.mod（当前工作目录之上 8 层内）")
	return ""
}

// fixtureConfig 造一个只扫 fixture 目录的口径（词表仍用真实产品词）。
//
// Digest 是**声明**的期望口径指纹：fixture 的目录清单必然不等于生产口径，
// 所以这里自算（coreDirDigest 是纯函数）。生产路径走 defaultConfig()
// （Digest = pinnedCoreDirDigest 字面量），两者强度不同源、互不影响。
func fixtureConfig(packages ...string) scanConfig {
	return scanConfig{
		Packages:   packages,
		FlatDirs:   nil,
		Tokens:     append([]string(nil), productTokens...),
		ExemptDirs: append([]string(nil), exemptDirs...),
		Digest:     coreDirDigest(packages, nil),
	}
}

// sortedCopy 返回排序后的副本（不就地排序入参，避免污染包级常量）。
//
// 用于把「顺序敏感」的切片比较改成「集合身份」比较：合法重排不应假红，但仍要比身份。
func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// writeFixture 在 fixture 根下写一个文件（自动建目录）。
func writeFixture(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("建目录 %s 失败: %v", filepath.Dir(abs), err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatalf("写 %s 失败: %v", rel, err)
	}
}

// scanFixture 对 fixture 跑一次扫描。
func scanFixture(t *testing.T, root string, cfg scanConfig) scanResult {
	t.Helper()
	res, err := scan(root, cfg)
	if err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	return res
}

// classCount 统计某类别的条数。
func classCount(vs []Violation, class string) int {
	n := 0
	for _, v := range vs {
		if v.Class == class {
			n++
		}
	}
	return n
}

// ---- MN01 / MN02 / MN03：三类违规各自能被抓到 ----

// TestScanCoreHygieneDetectsCommentViolation 是 MN01：只有一行注释也必须被 C3 抓到。
func TestScanCoreHygieneDetectsCommentViolation(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", `package core

// StarRocks 是数据库
func A() {}
`)
	res := scanFixture(t, root, fixtureConfig("internal/core"))
	if len(res.Violations) != 1 {
		t.Fatalf("期望恰 1 条违规（MN01），实得 %d 条：%+v\n"+
			"若为 0 ⇒ 扫描退化成「只扫标识符」，C3 这一类整类隐形", len(res.Violations), res.Violations)
	}
	if got := res.Violations[0].Class; got != classComment {
		t.Fatalf("期望 class=C3，实得 %s", got)
	}
	if res.Violations[0].Token != "starrocks" {
		t.Fatalf("期望 token=starrocks，实得 %s", res.Violations[0].Token)
	}
}

// TestScanCoreHygieneDetectsStringViolation 是 MN02："starrocks-be" 这种字面量必须被抓到。
func TestScanCoreHygieneDetectsStringViolation(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", `package core

func F() string {
	x := "starrocks-be"
	return x
}
`)
	res := scanFixture(t, root, fixtureConfig("internal/core"))
	if len(res.Violations) != 1 {
		t.Fatalf("期望恰 1 条 C2（MN02），实得 %d 条：%+v", len(res.Violations), res.Violations)
	}
	if got := res.Violations[0].Class; got != classString {
		t.Fatalf("期望 class=C2，实得 %s", got)
	}
	if res.Violations[0].Text != "starrocks-be" {
		t.Fatalf("期望 text 是解引号后的 starrocks-be，实得 %q", res.Violations[0].Text)
	}
}

// TestScanCoreHygieneDetectsIdentifierViolation 是 MN03：零引用的声明名同样是违规。
func TestScanCoreHygieneDetectsIdentifierViolation(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", `package core

type StarRocksFoo struct{}
`)
	res := scanFixture(t, root, fixtureConfig("internal/core"))
	if len(res.Violations) != 1 {
		t.Fatalf("期望恰 1 条 C1（MN03），实得 %d 条：%+v\n"+
			"只扫引用或只扫声明都会在这里露出来", len(res.Violations), res.Violations)
	}
	if got := res.Violations[0].Class; got != classIdent {
		t.Fatalf("期望 class=C1，实得 %s", got)
	}
}

// ---- MN04 / MN14：同文件删旧增新必须被拒 ----

// TestSameCountCoreHygieneSwapIsRejected 是 MN04：总数不变（1→1）也必须 FAIL。
//
// ★ P7b 保留测试意图、换断言方式：绝对零判据下「同数互换」比 P7a 的「总数 ≤ 基线」
// 更直接地红（任何一条违规都 FAIL）。同时仍然断言**指纹随内容变** —— 否则
// 「把一条违规改写成另一条」会被读成「没有变化」。
func TestSameCountCoreHygieneSwapIsRejected(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/f.go", `package core

type StarRocksBar struct{}
`)
	before := scanFixture(t, root, cfg)
	if len(before.Violations) != 1 {
		t.Fatalf("fixture 自检：期望恰 1 条违规，实得 %d 条：%+v", len(before.Violations), before.Violations)
	}

	writeFixture(t, root, "internal/core/f.go", `package core

type StarRocksBaz struct{}
`)

	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error（应 PASS/FAIL）：%v", err)
	}
	if rep.ViolationTotal != 1 {
		t.Fatalf("期望 violation_total=1（同数互换），实得 %d\n若为 0 ⇒ 判定退化成「总数不变就算过」", rep.ViolationTotal)
	}
	if rep.Status != statusFail {
		t.Fatalf("期望 status=FAIL（绝对零：任何一条违规都不通过），实得 %s", rep.Status)
	}
	if reflect.DeepEqual(sortedFingerprints(before.Violations), sortedFingerprints(rep.Violations)) {
		t.Fatalf("互换后指纹没变：StarRocksBar 与 StarRocksBaz 必须是两个不同身份（指纹含 anchor/normText）")
	}
}

// TestRewordCoreHygieneKeepsViolationVisible 是 MN14：改措辞但保留产品名，身份就变了。
func TestRewordCoreHygieneKeepsViolationVisible(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", `package core

// StarRocks 是数据库
func A() {}
`)
	before, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if before.Status != statusFail || before.ViolationTotal != 1 {
		t.Fatalf("fixture 自检：期望 FAIL + 1 条违规，实得 %s + %d 条", before.Status, before.ViolationTotal)
	}

	writeFixture(t, root, "internal/core/a.go", `package core

// StarRocks 是分析型数据库
func A() {}
`)
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if rep.Status != statusFail || rep.ViolationTotal != 1 {
		t.Fatalf("期望 FAIL + 1 条（改写措辞不得让违规消失），实得 %s + %d", rep.Status, rep.ViolationTotal)
	}
	if reflect.DeepEqual(sortedFingerprints(before.Violations), sortedFingerprints(rep.Violations)) {
		t.Fatalf("改写措辞后指纹没变 ⇒ 指纹里没把 text 计入，「改写一下」就能绕过（MN14）")
	}
}

// ---- MN05：新增文件必须被拒 ----

// TestNewFileCoreHygieneIsRejected 是 MN05：新文件带违规 ⇒ FAIL（不存在「基线没覆盖」这回事）。
//
// ★ P7b：断言从 added 改成 violation_total + 明细路径 —— 绝对零下新增文件与存量文件
// 一样被逐条计数，不依赖任何「文件白名单」。
func TestNewFileCoreHygieneIsRejected(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", `package core

type StarRocksA struct{}
`)

	writeFixture(t, root, "internal/core/b.go", `package core

type PulsarB struct{}
`)
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if rep.ViolationTotal == 0 {
		t.Fatalf("期望 violation_total 非空（MN05），实得 0\n" +
			"若为 0 ⇒ 判定按「文件白名单」而不是逐项身份，新增文件被静默放过")
	}
	foundNewFile := false
	for _, v := range rep.Violations {
		if v.Path == "internal/core/b.go" {
			foundNewFile = true
		}
	}
	if !foundNewFile {
		t.Fatalf("期望违规明细里出现 internal/core/b.go，实得：%+v", rep.Violations)
	}
	if rep.Status != statusFail {
		t.Fatalf("期望 status=FAIL，实得 %s", rep.Status)
	}
}

// ---- MN06 / MN13：依赖边 ----

// TestBootstrapCoreHygieneDependencyIsRejected 是 MN06：bootstrap 自身豁免 ≠ Core 可依赖它。
//
// ★ P7b：断言从 dependency_edges.added 改成 dependency_edges.current —— 绝对零下
// 任何一条禁止边都 FAIL，`current` 就是 FAIL 的全部证据。
func TestBootstrapCoreHygieneDependencyIsRejected(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/pkgx")
	writeFixture(t, root, "internal/pkgx/a.go", `package pkgx

func A() {}
`)

	writeFixture(t, root, "internal/pkgx/a.go", `package pkgx

import _ "rsi-platform/internal/adapter/bootstrap"

func A() {}
`)
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if len(rep.DependencyEdges.Current) == 0 {
		t.Fatalf("期望 dependency_edges.current 非空（MN06），实得 0\n" +
			"只查文本不查依赖边时，零文本违规的耦合会全部隐形")
	}
	edge := rep.DependencyEdges.Current[0]
	if edge.From != "internal/pkgx" || edge.To != "internal/adapter/bootstrap" {
		t.Fatalf("期望边 internal/pkgx → internal/adapter/bootstrap，实得 %s → %s", edge.From, edge.To)
	}
	if edge.Kind != edgeKindProd {
		t.Fatalf("期望 kind=prod（生产 import），实得 %s", edge.Kind)
	}
	if rep.Status != statusFail {
		t.Fatalf("期望 status=FAIL，实得 %s", rep.Status)
	}
}

// TestTransitiveCoreHygieneDependencyIsReported 是 MN13：中性包装包形成的传递依赖必须报出来。
func TestTransitiveCoreHygieneDependencyIsReported(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/pkga")
	writeFixture(t, root, "internal/pkga/a.go", `package pkga

func A() {}
`)

	// pkga → neutral → bootstrap：pkga 自己**不**直接 import bootstrap。
	writeFixture(t, root, "internal/pkga/a.go", `package pkga

import _ "rsi-platform/internal/neutral"

func A() {}
`)
	writeFixture(t, root, "internal/neutral/n.go", `package neutral

import _ "rsi-platform/internal/adapter/bootstrap"
`)

	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if len(rep.DependencyEdges.Current) != 1 {
		t.Fatalf("期望恰 1 条禁止边（MN13），实得 %d 条：%+v", len(rep.DependencyEdges.Current), rep.DependencyEdges.Current)
	}
	edge := rep.DependencyEdges.Current[0]
	if edge.From != "internal/pkga" || edge.To != "internal/adapter/bootstrap" {
		t.Fatalf("期望边 internal/pkga → internal/adapter/bootstrap，实得 %s → %s", edge.From, edge.To)
	}
	wantChain := []string{"internal/pkga", "internal/neutral", "internal/adapter/bootstrap"}
	if !reflect.DeepEqual(edge.Chain, wantChain) {
		t.Fatalf("期望 chain=%v，实得 %v\n只查直接 import 时这里会是 [pkga bootstrap]", wantChain, edge.Chain)
	}
}

// ---- MN07 / MN08 / MN09：空扫描与缺信息不得 PASS ----

// TestEmptyRootCoreHygieneIsNotPass 是 MN07：空目录必须是 ErrNoCoreFiles + ERROR。
func TestEmptyRootCoreHygieneIsNotPass(t *testing.T) {
	rep, err := Check(t.TempDir())
	if !errors.Is(err, ErrNoCoreFiles) {
		t.Fatalf("期望 ErrNoCoreFiles（MN07），实得 err=%v", err)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s\n把空扫描当 PASS 是最致命的假绿", rep.Status)
	}
	if len(rep.Errors) == 0 {
		t.Fatalf("期望 Errors 非空（无法判定的原因必须可见）")
	}
}

// ---- MN08 家族（§4 Q2）：每种「信息不足 / 口径被改小」形态都不得 PASS ----
//
// 原 MN08 断言的是「缺基线不得当作无违规可对照」。基线机制在 P7b 整体删除，
// 但它守护的**不是那个错误码**，而是 check.go 的不变式：
// 「信息不足 / 扫描口径被改小」永远不等于「零违规」。
//
// 迁移成 6 个独立用例 + 1 个表驱动汇总。每个 builder 只造该形态**唯一**的坏条件，
// 其余一律干净 —— 这样每个独立用例都能断言自己的可观测差异（信息源不同），
// 而不是 6 个用例断言同一句「status=ERROR」。
// 判据活性：删掉判定链的对应一环，对应用例立刻红（规格 §7 的 V1–V6）。

// cleanGoBody 是 fixture 里的干净 Go 源（每个登记目录至少一个，否则 EmptyCoreDirs 会 ERROR）。
const cleanGoBody = "package probe\n\nfunc Probe() {}\n"

// fixtureZeroFiles 造「登记目录存在但一个 .go 都没有」（① 的形态）。
func fixtureZeroFiles(t *testing.T) (string, scanConfig) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "internal", "core"), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	return root, fixtureConfig("internal/core")
}

// fixtureScanIOFailure 造「scan() 自身在遍历阶段就 I/O 失败」的形态。
//
// 与 fixtureDepScanFailure 的区别：后者是**文本扫描已成功**、只在 scanDeps 失败（⑤）；
// 本 fixture 是 enumerateFiles 的 WalkDir 直接失败，走的是 checkWith 里 `scanErr != nil`
// 那一支（在 ①~⑤ 全部之前）。两条路径共用 ErrScanIOFailed，因此必须靠**错误文案**
// 区分（「扫描失败：遍历」vs「依赖边扫描失败」），否则删掉其中一支测试仍会绿。
//
// 权限 000 目录是当前唯一能造出真实 WalkDir 错误的手段。以 root 跑时权限位不生效，
// 那时本 fixture 自检会直接 t.Fatalf（红），**绝不 t.Skip** —— 静默跳过的「覆盖」
// 正是本组测试要防的病；宁可红，不可假绿。
func fixtureScanIOFailure(t *testing.T) (string, scanConfig) {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", cleanGoBody)
	locked := filepath.Join(root, "internal", "core", "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatalf("建子目录失败: %v", err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatalf("chmod 000 失败: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	// 夹具自检：造不出权限拒绝就不许往下走（否则「全绿」只证明夹具没生效）。
	if _, err := os.ReadDir(locked); err == nil {
		t.Fatalf("权限 000 目录仍可列举（可能以 root 运行）：本 fixture 无法制造 scan I/O 错误，拒绝静默跳过")
	}
	return root, fixtureConfig("internal/core")
}

// fixtureMissingCoreDir 造「登记的 Core 目录根本不存在」（② 的形态）。
func fixtureMissingCoreDir(t *testing.T) (string, scanConfig) {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", cleanGoBody)
	return root, fixtureConfig("internal/core", "internal/optimizer")
}

// fixtureParseFailure 造「有文件解析不了」（③ 的形态）。
func fixtureParseFailure(t *testing.T) (string, scanConfig) {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", cleanGoBody)
	writeFixture(t, root, "internal/core/broken.go", "package core\n\nfunc Broken( {\n")
	return root, fixtureConfig("internal/core")
}

// fixtureDepScanFailure 造「依赖图遍历失败」（⑤ 的形态）。
//
// 刻意**不**用「权限 000 目录」：以 root 跑测试时权限位不生效，那条 fixture 只能 t.Skip ——
// 而「覆盖被静默跳过」正是本组测试要防的病。改用确定性路线：非 Core 包的 import 段
// 解析失败 ⇒ 依赖图无法证明它干净 ⇒ fail closed。
func fixtureDepScanFailure(t *testing.T) (string, scanConfig) {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", cleanGoBody)
	// internal/notcore 不在 Core 列表里（文本扫描看不见它），但依赖图要证明它没有禁止依赖。
	writeFixture(t, root, "internal/notcore/bad.go", "package notcore\n\nimport \"unclosed\n")
	return root, fixtureConfig("internal/core")
}

// fixtureScopeDrift 造「声明口径与运行时口径不符」（④a 的形态）。
//
// 手法：清单不变、Digest 故意写错一个字符 —— 等价于「有人改了 checkedPackages
// 却没同步改 pinnedCoreDirDigest」。
func fixtureScopeDrift(t *testing.T) (string, scanConfig) {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", cleanGoBody)
	cfg := fixtureConfig("internal/core")
	cfg.Digest = "0000000000000000"
	return root, cfg
}

// fixtureEmptyCoreDir 造「登记目录存在但 0 个 .go」（④b 的形态）。
//
// 与 fixtureMissingCoreDir 的区别：目录**在**（os.Stat 成功），只是里面没有 Go 文件。
// 它是「把某个 Core 目录的 .go 全删掉」这种攻击的唯一防线（层 1/层 3 都拦不住）。
func fixtureEmptyCoreDir(t *testing.T) (string, scanConfig) {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", cleanGoBody)
	if err := os.MkdirAll(filepath.Join(root, "internal", "worker"), 0o755); err != nil {
		t.Fatalf("建空壳目录失败: %v", err)
	}
	return root, fixtureConfig("internal/core", "internal/worker")
}

// TestZeroFilesNeverPasses：0 文件 ⇒ ErrNoCoreFiles + ERROR。
//
// 可观测差异：files_scanned == 0（这是「判定毫无意义」的唯一证据）。
func TestZeroFilesNeverPasses(t *testing.T) {
	root, cfg := fixtureZeroFiles(t)
	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrNoCoreFiles) {
		t.Fatalf("期望 ErrNoCoreFiles（①），实得 err=%v（status=%s）", err, rep.Status)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s —— 0 文件时「零违规」毫无意义", rep.Status)
	}
	if rep.FilesScanned != 0 {
		t.Fatalf("期望 files_scanned=0（它是「判定无效」的证据），实得 %d", rep.FilesScanned)
	}
	if len(rep.Errors) == 0 {
		t.Fatalf("期望 errors 非空：无法判定的原因必须可见")
	}
}

// TestMissingCoreDirNeverPasses：登记的 Core 目录不存在 ⇒ ErrCoreDirMissing + ERROR。
//
// 可观测差异：错误文案点出**缺失的目录名**（不是「空壳」那句，两句必须明显不同）。
func TestMissingCoreDirNeverPasses(t *testing.T) {
	root, cfg := fixtureMissingCoreDir(t)
	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrCoreDirMissing) {
		t.Fatalf("期望 ErrCoreDirMissing（②），实得 err=%v", err)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s", rep.Status)
	}
	joined := strings.Join(rep.Errors, "；")
	if !strings.Contains(joined, "Core 目录缺失") || !strings.Contains(joined, "internal/optimizer") {
		t.Fatalf("errors 必须点明缺失的目录（internal/optimizer），实得 %v", rep.Errors)
	}
	if strings.Contains(joined, "存在但未扫到任何 .go 文件") {
		t.Fatalf("目录不存在不该报成「空壳」：%v", rep.Errors)
	}
	if rep.FilesScanned == 0 {
		t.Fatalf("fixture 自检：这条路径的文件数应 >0（否则走的是 ① 而不是 ②）")
	}
}

// TestParseFailureNeverPasses：有文件解析失败 ⇒ ErrParseFailed + ERROR。
//
// 可观测差异：错误文案列出解析失败的文件。
func TestParseFailureNeverPasses(t *testing.T) {
	root, cfg := fixtureParseFailure(t)
	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrParseFailed) {
		t.Fatalf("期望 ErrParseFailed（③），实得 err=%v", err)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s", rep.Status)
	}
	joined := strings.Join(rep.Errors, "；")
	if !strings.Contains(joined, "解析失败") || !strings.Contains(joined, "broken.go") {
		t.Fatalf("errors 必须点明解析失败的文件，实得 %v", rep.Errors)
	}
}

// TestDepScanFailureNeverPasses：依赖图遍历失败 ⇒ ErrScanIOFailed + ERROR。
//
// 可观测差异：文本扫描成功（files_scanned>0、0 违规），只有依赖边这一步失败。
func TestDepScanFailureNeverPasses(t *testing.T) {
	root, cfg := fixtureDepScanFailure(t)
	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrScanIOFailed) {
		t.Fatalf("期望 ErrScanIOFailed（⑤），实得 err=%v", err)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s", rep.Status)
	}
	if rep.FilesScanned == 0 {
		t.Fatalf("fixture 自检：文本扫描应当成功（files_scanned>0），实得 0")
	}
	if len(rep.DependencyEdges.Current) != 0 {
		t.Fatalf("依赖图失败时 current 必须是空（「没扫」），实得 %d 条", len(rep.DependencyEdges.Current))
	}
}

// TestScanIOFailureNeverPasses：scan() 自身 I/O 失败 ⇒ ErrScanIOFailed + ERROR。
//
// QA 变异实测：把 check.go 的 `res, scanErr := scan(...); if scanErr != nil { ... }`
// 整支删成 `res, _ := scan(...)` 后，原有四包全绿（res 零值 ⇒ FilesScanned=0 ⇒ ①
// 仍 ERROR，判定不会假绿），但「扫描失败」这个**原因**被降级成「0 个文件」，
// 面板就无法回答「真 0 还是没跑」。本用例用真实文件系统错误堵住这个缺口。
//
// 可观测差异：错误文案必须是「扫描失败：遍历 …」，且**不能**是 ① 的「0 个 .go 文件」
// 或 ⑤ 的「依赖边扫描失败」—— 三条共用 ERROR，只有文案能区分。
func TestScanIOFailureNeverPasses(t *testing.T) {
	root, cfg := fixtureScanIOFailure(t)
	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrScanIOFailed) {
		t.Fatalf("期望 ErrScanIOFailed（scan() 自身失败），实得 err=%v（status=%s）", err, rep.Status)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s —— 扫描没跑完不许出判定", rep.Status)
	}
	joined := strings.Join(rep.Errors, "；")
	if !strings.Contains(joined, "扫描失败：遍历") {
		t.Fatalf("errors 必须点明「扫描失败：遍历 …」，实得 %v", rep.Errors)
	}
	if strings.Contains(joined, "0 个 .go 文件") {
		t.Fatalf("扫描 I/O 失败不该退化报成「0 个 .go 文件」（① 的文案），实得 %v", rep.Errors)
	}
	if strings.Contains(joined, "依赖边扫描失败") {
		t.Fatalf("扫描 I/O 失败不该报成「依赖边扫描失败」（⑤ 的文案），实得 %v", rep.Errors)
	}
	if rep.FilesScanned != 0 {
		t.Fatalf("scan 失败时 res 应为零值，files_scanned=0，实得 %d", rep.FilesScanned)
	}
}

// TestScopeDriftNeverPasses：声明口径与运行时口径不符 ⇒ ErrDirDigestMismatch + ERROR。
//
// 可观测差异：core_dir_digest != scope_digest_pinned。
func TestScopeDriftNeverPasses(t *testing.T) {
	root, cfg := fixtureScopeDrift(t)
	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrDirDigestMismatch) {
		t.Fatalf("期望 ErrDirDigestMismatch（④a），实得 err=%v", err)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s —— 口径不符必须可见，否则改小清单就能变绿", rep.Status)
	}
	if rep.CoreDirDigest == rep.ScopeDigestPinned {
		t.Fatalf("fixture 自检：漂移态下 core_dir_digest 不应等于 scope_digest_pinned")
	}
	joined := strings.Join(rep.Errors, "；")
	if !strings.Contains(joined, "口径") || !strings.Contains(joined, shortDigest(cfg.Digest)) {
		t.Fatalf("errors 必须点明口径不符并显示期望指纹短码，实得 %v", rep.Errors)
	}
}

// TestEmptyCoreDirNeverPasses：登记目录存在但 0 个 .go ⇒ ErrCoreDirMissing + ERROR。
//
// 可观测差异：文案「Core 目录存在但未扫到任何 .go 文件：…」—— 与 ② 的「Core 目录缺失：…」
// **明显不同**（同一 sentinel 承载两种语义，文案是唯一区分手段）。
func TestEmptyCoreDirNeverPasses(t *testing.T) {
	root, cfg := fixtureEmptyCoreDir(t)
	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrCoreDirMissing) {
		t.Fatalf("期望 ErrCoreDirMissing（④b），实得 err=%v", err)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s", rep.Status)
	}
	joined := strings.Join(rep.Errors, "；")
	if !strings.Contains(joined, "存在但未扫到任何 .go 文件") || !strings.Contains(joined, "internal/worker") {
		t.Fatalf("errors 必须用「空壳」文案并点明目录，实得 %v", rep.Errors)
	}
	if strings.Contains(joined, "Core 目录缺失：") {
		t.Fatalf("目录存在却报成「缺失」，两句话必须明显不同：%v", rep.Errors)
	}
	if rep.FilesScanned == 0 {
		t.Fatalf("fixture 自检：这条路径总文件数应 >0（否则走的是 ①）")
	}
	// scope_files_by_dir 必须覆盖**全部登记目录**（含 0 的那一项）：前端靠它渲染完整口径清单，
	// 只列有文件的目录会让「某个目录其实一个文件都没扫到」在 UI 上完全隐形。
	if got := rep.ScopeFilesByDir["internal/worker"]; got != 0 {
		t.Fatalf("scope_files_by_dir[internal/worker] 期望 0（空壳目录也必须出现在清单里），实得 %d", got)
	}
	if got := rep.ScopeFilesByDir["internal/core"]; got != 1 {
		t.Fatalf("scope_files_by_dir[internal/core] 期望 1，实得 %d", got)
	}
}

// fixtureMissingRoot 造「仓库根不存在」（入参校验，① 之前的最后一道）。
//
// 它是「信息不足」里最基础的一种：连扫描面都没有，任何「0 违规」都毫无意义。
func fixtureMissingRoot(t *testing.T) (string, scanConfig) {
	t.Helper()
	return filepath.Join(t.TempDir(), "not-a-real-root"), fixtureConfig("internal/core")
}

// TestInsufficientEvidenceNeverPasses 是 MN08 的表驱动汇总：每种形态逐条证过，
// 并断言 6 条 sentinel 集合**恰好**被覆盖（少一条就红，不靠人记得）。
func TestInsufficientEvidenceNeverPasses(t *testing.T) {
	cases := []struct {
		name   string
		want   error
		reason string // errors 里必须出现的片段（各形态的可观测差异）
		build  func(*testing.T) (string, scanConfig)
	}{
		{"仓库根不存在", ErrRootMissing, "仓库根不存在", fixtureMissingRoot},
		{"0 文件", ErrNoCoreFiles, "0 个 .go 文件", fixtureZeroFiles},
		{"登记目录不存在", ErrCoreDirMissing, "Core 目录缺失", fixtureMissingCoreDir},
		{"有文件解析失败", ErrParseFailed, "解析失败", fixtureParseFailure},
		{"依赖图遍历失败", ErrScanIOFailed, "依赖边扫描失败", fixtureDepScanFailure},
		{"口径指纹不符", ErrDirDigestMismatch, "口径", fixtureScopeDrift},
		{"登记目录是空壳", ErrCoreDirMissing, "存在但未扫到任何 .go 文件", fixtureEmptyCoreDir},
	}

	seen := make(map[error]bool, len(cases))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, cfg := tc.build(t)
			rep, err := checkWith(root, cfg)
			if !errors.Is(err, tc.want) {
				t.Fatalf("期望 sentinel %v，实得 err=%v（status=%s）", tc.want, err, rep.Status)
			}
			if rep.Status != statusError {
				t.Fatalf("期望 status=ERROR，实得 %s\n「信息不足」必须是 ERROR，不是 PASS/FAIL", rep.Status)
			}
			if len(rep.Errors) == 0 {
				t.Fatalf("期望 errors 非空：原因列不出来，面板就退化成只报红不报因的红灯")
			}
			if joined := strings.Join(rep.Errors, "；"); !strings.Contains(joined, tc.reason) {
				t.Fatalf("errors 应包含 %q（本形态的可观测差异），实得 %v", tc.reason, rep.Errors)
			}
			seen[tc.want] = true
		})
	}

	// 6 条 sentinel 必须全部被覆盖（两个基线 sentinel 已随基线机制删除）。
	all := []error{
		ErrRootMissing, ErrCoreDirMissing, ErrNoCoreFiles, ErrScanIOFailed,
		ErrParseFailed, ErrDirDigestMismatch,
	}
	if len(all) != 6 {
		t.Fatalf("「无法判定」的 sentinel 应当恰 6 条（基线机制已删除），实得 %d 条", len(all))
	}
	for _, want := range all {
		if !seen[want] {
			t.Fatalf("sentinel %v 没有任何 fixture（6 条「信息不足」路径必须逐条证过）", want)
		}
	}
}

// TestDigestMismatchCoreHygieneIsNotPass 是 MN09：口径被改小必须是 ERROR。
//
// 造法与 TestScopeDriftNeverPasses 不同：这里**真的把清单改小**（cfg.Packages 少一项），
// 而声明的 Digest 仍是改小之前的值 —— 正是「偷偷删掉一个 Core 目录来变绿」的攻击形态。
func TestDigestMismatchCoreHygieneIsNotPass(t *testing.T) {
	root := t.TempDir()
	full := fixtureConfig("internal/core", "internal/worker")
	writeFixture(t, root, "internal/core/a.go", cleanGoBody)
	writeFixture(t, root, "internal/worker/w.go", "package worker\n\nfunc W() {}\n")

	shrunk := fixtureConfig("internal/core") // 清单被改小
	shrunk.Digest = full.Digest              // 声明值没跟着改

	rep, err := checkWith(root, shrunk)
	if !errors.Is(err, ErrDirDigestMismatch) {
		t.Fatalf("期望 ErrDirDigestMismatch（MN09），实得 err=%v", err)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s\n口径漂移必须可见，否则删掉一个 Core 目录就能变绿", rep.Status)
	}
}

// ---- MN10：反向用例 —— 行号漂移不得改变任何结论 ----

// TestFingerprintIgnoresCoreHygieneLineDrift 是 MN10（反向：指纹与判定结果都必须不变）。
//
// ★ P7b 起**不再断言 PASS**：绝对零判据下 fixture 自带的这条违规必然 FAIL，
// 「插入空行后仍 PASS」在绝对零下永远不可能成立（PASS 只允许 0 违规 0 边）。
// 改成两条等价且更强的性质：
//
//	① 指纹多重集逐字节不变 ⇒ 行号没有进指纹；
//	② 判定结果不变（Status 与 ViolationTotal 前后相同）⇒ 无关改动不改变结论。
//
// fixture 用**注入违规的合成内容**（不修改仓库里的文件）：本变异要测的是「行号不进指纹」，
// 它只需要「一份能被扫出违规的 Go 源码」，不必绑到某个真实文件的清理进度上
// （绑上去会让本变异每清一批就假红一次）。
func TestFingerprintIgnoresCoreHygieneLineDrift(t *testing.T) {
	// 合成 fixture：必须是**当前口径**下的违规（一个产品 token 的字符串字面量）。
	blob := []byte("package core\n\n// 合成 fixture：用于「行号不进指纹」的反向变异。\nconst violationFixtureToken = \"starrocks\"\n")

	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/component.go", string(blob))
	before, beforeErr := checkWith(root, cfg)
	if beforeErr != nil {
		t.Fatalf("判定不应返回 error: %v", beforeErr)
	}
	if before.ViolationTotal == 0 {
		t.Fatalf("fixture 里的内容应当含违规（否则本变异测不到东西）—— 检查 violationFixtureToken 是否还是产品 token")
	}

	// 顶部插入 20 个空行：不改任何内容，只改行号。
	writeFixture(t, root, "internal/core/component.go", strings.Repeat("\n", 20)+string(blob))

	after, afterErr := checkWith(root, cfg)
	if afterErr != nil {
		t.Fatalf("插入空行后判定不应返回 error: %v", afterErr)
	}
	if !reflect.DeepEqual(sortedFingerprints(before.Violations), sortedFingerprints(after.Violations)) {
		t.Fatalf("插入空行后指纹多重集变了：行号绝不能进指纹（否则每次无关提交都会假红）")
	}
	if after.Status != before.Status || after.ViolationTotal != before.ViolationTotal {
		t.Fatalf("插入空行改变了判定结果：%s/%d 条 → %s/%d 条（无关改动不得影响结论）",
			before.Status, before.ViolationTotal, after.Status, after.ViolationTotal)
	}
}

// sortedFingerprints 取排好序的指纹列表（用于逐字节比较身份集合）。
func sortedFingerprints(vs []Violation) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.Fingerprint)
	}
	sort.Strings(out)
	return out
}

// ---- MN11：计数必须是「逐条」，不是「集合里有就算一条」 ----

// TestDuplicateWithinCoreHygieneAnchorCounts 是 MN11：同一 anchor 内复制一份违规 ⇒ 条数必须 +1。
//
// ★ P7b：断言从 added 改成 violation_total。绝对零下**条数**就是判定输入，
// 计数退化成 set（同一指纹只算一条）会让「复制一份违规」在数据上完全隐形。
func TestDuplicateWithinCoreHygieneAnchorCounts(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", `package core

func F() {
	// StarRocks 是数据库
}
`)
	before, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if before.ViolationTotal != 1 {
		t.Fatalf("fixture 自检：期望 1 条违规，实得 %d 条", before.ViolationTotal)
	}

	writeFixture(t, root, "internal/core/a.go", `package core

func F() {
	// StarRocks 是数据库
	// StarRocks 是数据库
}
`)
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if rep.ViolationTotal != 2 {
		t.Fatalf("期望 violation_total=2（MN11），实得 %d\n"+
			"计数退化成 set 时，复制一份违规不改变条数 ⇒ 静默通过", rep.ViolationTotal)
	}
	if got := len(rep.Violations); got != 2 {
		t.Fatalf("期望 violations 明细 2 条（含重数），实得 %d 条", got)
	}
	if rep.Status != statusFail {
		t.Fatalf("期望 status=FAIL，实得 %s", rep.Status)
	}
}

// ---- MN12：C3 必须逐 *ast.Comment 统计 ----

// TestCommentGroupCoreHygieneCountsPerLine 是 MN12：3 行 doc 组只有第 2 行命中 ⇒ 恰 1 条。
func TestCommentGroupCoreHygieneCountsPerLine(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", `package core

// Foo 做点事。
// 这里提到 StarRocks 仅此一行。
// 收尾一行。
func Foo() {}
`)
	res := scanFixture(t, root, fixtureConfig("internal/core"))
	if got := classCount(res.Violations, classComment); got != 1 {
		t.Fatalf("期望恰 1 条 C3（MN12），实得 %d 条：%+v\n"+
			"得 3 条 ⇒ 按 CommentGroup.Text() 判断（组内无关行被牵连，text 变成 3 行拼接）；"+
			"得 0 条 ⇒ 只取了组首行", got, res.Violations)
	}
	if got := res.Violations[0].AnchorKind; got != anchorDoc {
		t.Fatalf("期望 anchor_kind=doc，实得 %s\n"+
			"若为 after ⇒ 判定顺序错了（doc 必须先于 after，否则注释被归给上一个声明）", got)
	}
	if got := res.Violations[0].Anchor; got != "Foo" {
		t.Fatalf("期望 anchor=Foo，实得 %s", got)
	}
	if strings.Contains(res.Violations[0].Text, "收尾一行") {
		t.Fatalf("text 被拼接了（%q）：命中内容必须可定位到具体那一行", res.Violations[0].Text)
	}
}

// ---- MN-exempt / MN-self：豁免与自扫描 ----

// TestExemptDirsCoreHygieneAreActuallyExempt 遍历 exemptDirs，断言每条豁免真的没被扫到。
//
// 死豁免比没有豁免更坏：它让人以为某个目录被守住了。
func TestExemptDirsCoreHygieneAreActuallyExempt(t *testing.T) {
	root := repoRoot(t)
	res := scanFixture(t, root, defaultConfig())
	if res.FilesScanned == 0 {
		t.Fatalf("扫真实仓库得到 0 个文件，本测试无法证明豁免生效")
	}
	for _, dir := range exemptDirs {
		prefix := strings.TrimSuffix(dir, "/") + "/"
		for _, f := range res.Files {
			if strings.HasPrefix(f, prefix) {
				t.Fatalf("豁免目录 %s 的文件 %s 出现在扫描结果里（死豁免 / 豁免失效）", dir, f)
			}
		}
	}
}

// TestScannerCoreHygieneDoesNotScanItself 断言守卫没把自己扫进去。
//
// 扫到自己 ⇒ 词表命中自己 ⇒ 扫描器与自身循环依赖，永远无法收敛。
func TestScannerCoreHygieneDoesNotScanItself(t *testing.T) {
	root := repoRoot(t)
	res := scanFixture(t, root, defaultConfig())
	for _, f := range res.Files {
		if strings.HasPrefix(f, "internal/governance/") {
			t.Fatalf("扫描结果包含守卫自身文件 %s（MN-self）", f)
		}
		if strings.HasPrefix(f, "tests/") {
			t.Fatalf("扫描结果包含验收用例层文件 %s（MN-self）", f)
		}
	}
}

// ---- MN-frozen：字段集冻结 + 每个字段都写了消费点 ----

// TestFieldSetCoreHygieneIsFrozen 冻结字段集，并要求每个字段在源码注释里写出消费点。
//
// 写法照 internal/worker/failure_facts_test.go：**逐行**匹配，不用「附近有字」的窗口式匹配
// （窗口式匹配会让下一个字段的标注替上一个字段过关）。
func TestFieldSetCoreHygieneIsFrozen(t *testing.T) {
	cases := []struct {
		name   string
		typ    reflect.Type
		fields []string
	}{
		{"Report", reflect.TypeOf(Report{}), []string{
			"Status", "Root", "CoreDirDigest", "ScopeDigestPinned", "FilesScanned",
			"ScopeFilesByDir", "DurationMS", "ViolationTotal", "ByClass", "ByToken",
			"ByPackage", "Violations", "DependencyEdges", "Errors",
		}},
		{"Violation", reflect.TypeOf(Violation{}), []string{
			"Fingerprint", "Path", "Class", "Token", "AnchorKind", "Anchor", "Text", "Line",
		}},
		{"PackageStat", reflect.TypeOf(PackageStat{}), []string{
			"Package", "Files", "Violations",
		}},
		{"Edge", reflect.TypeOf(Edge{}), []string{
			"Fingerprint", "From", "To", "Kind", "Chain", "ViaFiles",
		}},
		{"EdgeReport", reflect.TypeOf(EdgeReport{}), []string{
			"Current",
		}},
	}

	source := readPackageSources(t, "check.go")

	for _, tc := range cases {
		if tc.typ.NumField() != len(tc.fields) {
			t.Fatalf("%s 现有 %d 个字段，期望 %d 个：**加字段前请先回答「它的消费点在哪」**，\n"+
				"并在 check.go 的字段表里写出 `名称 → 消费点：…`（写不出就不许加）；同时更新本测试",
				tc.name, tc.typ.NumField(), len(tc.fields))
		}
		for _, name := range tc.fields {
			field, ok := tc.typ.FieldByName(name)
			if !ok {
				t.Fatalf("%s 缺少字段 %s（字段集应与本测试一致）", tc.name, name)
			}
			if tag := field.Tag.Get("json"); tag == "" {
				t.Fatalf("%s.%s 缺 json tag（协议字段必须显式声明）", tc.name, name)
			}
			if !hasConsumerLine(source, name) {
				t.Fatalf("%s.%s 没有 `名称 → 消费点：…` 这一行：\n"+
					"写不出消费点的字段不许加（AGENTS.md 硬规矩）", tc.name, name)
			}
		}
	}
}

// readPackageSources 拼接包内若干源文件的内容。
func readPackageSources(t *testing.T, names ...string) string {
	t.Helper()
	var sb strings.Builder
	for _, name := range names {
		blob, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", name, err)
		}
		sb.Write(blob)
		sb.WriteByte('\n')
	}
	return sb.String()
}

// hasConsumerLine 判断源码里是否存在「以字段名开头且含消费点标注」的那一行。
//
// 只认**这一行**：早先的窗口式匹配会被相邻字段的标注替过去（failure_facts_test.go 的 MN17）。
func hasConsumerLine(source, field string) bool {
	for _, candidate := range strings.Split(source, "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(candidate), "//"))
		if !strings.HasPrefix(line, field) {
			continue
		}
		if strings.Contains(line, "→ 消费点：") {
			return true
		}
	}
	return false
}

// ---- 附加：C3 anchor 分类的正确性（MN17' 同类陷阱） ----

// TestAnchorCoreHygieneClassification 逐条验证 doc / inside / after / header 的分类。
func TestAnchorCoreHygieneClassification(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", `// Package core 的头部注释提到 StarRocks。
package core

// DocA 的文档注释提到 StarRocks。
func DocA() {
	// StarRocks 在函数体内
}

// StarRocks 是一段游离注释

func Other() {}
`)
	res := scanFixture(t, root, fixtureConfig("internal/core"))

	want := map[string]string{
		"// Package core 的头部注释提到 StarRocks。": anchorHeader,
		"// DocA 的文档注释提到 StarRocks。":         anchorDoc,
		"// StarRocks 在函数体内":                 anchorInside,
		"// StarRocks 是一段游离注释":               anchorAfter,
	}
	if len(res.Violations) != len(want) {
		t.Fatalf("期望 %d 条 C3，实得 %d 条：%+v", len(want), len(res.Violations), res.Violations)
	}
	for _, v := range res.Violations {
		got, ok := want[v.Text]
		if !ok {
			t.Fatalf("出现了未预期的命中内容 %q", v.Text)
		}
		if v.AnchorKind != got {
			t.Fatalf("注释 %q 期望 anchor_kind=%s，实得 %s\n"+
				"顺序必须是 ①doc → ②inside → ③after → ④header", v.Text, got, v.AnchorKind)
		}
	}
}

// TestFingerprintCoreHygieneIsStableAcrossTokenCase 验证大小写不敏感匹配但指纹保留原文。
func TestFingerprintCoreHygieneIsStableAcrossTokenCase(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", `package core

func F() {
	_ = "STARROCKS_BE_HTTP"
	_ = "starrocks_be_engine_requests_total"
}
`)
	res := scanFixture(t, root, fixtureConfig("internal/core"))
	if got := classCount(res.Violations, classString); got != 2 {
		t.Fatalf("期望 2 条 C2（一个带下划线、一个全大写），实得 %d 条\n"+
			"用正则 \\b 时 `_` 是 word 字符，starrocks_be_* 这一形态会漏掉", got)
	}
	if res.Violations[0].Token != "starrocks" || res.Violations[1].Token != "starrocks" {
		t.Fatalf("两条都该归到 token=starrocks，实得 %q / %q",
			res.Violations[0].Token, res.Violations[1].Token)
	}
}

// TestScanCoreHygieneDoubleTokenCommentCountsTwice 验证一行注释两个产品词 = 2 条。
func TestScanCoreHygieneDoubleTokenCommentCountsTwice(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", `package core

// StarRocks 与 Pulsar 是两类产品
func A() {}
`)
	res := scanFixture(t, root, fixtureConfig("internal/core"))
	if len(res.Violations) != 2 {
		t.Fatalf("期望 2 条（每 token 一条），实得 %d 条：%+v", len(res.Violations), res.Violations)
	}
	tokens := []string{res.Violations[0].Token, res.Violations[1].Token}
	sort.Strings(tokens)
	if !reflect.DeepEqual(tokens, []string{"pulsar", "starrocks"}) {
		t.Fatalf("期望 token 集合 {pulsar, starrocks}，实得 %v", tokens)
	}
}

// TestScanCoreHygieneCountsReferencesNotJustDeclarations 验证「声明 + 每处引用」都计数。
func TestScanCoreHygieneCountsReferencesNotJustDeclarations(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", `package core

type StarRocksThing struct{}

func F() StarRocksThing {
	var v StarRocksThing
	return v
}
`)
	res := scanFixture(t, root, fixtureConfig("internal/core"))
	if got := classCount(res.Violations, classIdent); got != 3 {
		t.Fatalf("期望 3 条 C1（1 处声明 + 2 处引用），实得 %d 条：%+v\n"+
			"只守声明会让「留旧引用」漏过去", got, res.Violations)
	}
}

// TestScanCoreHygieneSortsOutput 验证输出顺序确定（面板表格与测试断言才能稳定）。
func TestScanCoreHygieneSortsOutput(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/b.go", `package core

// Pulsar 是消息队列
func B() {}
`)
	writeFixture(t, root, "internal/core/a.go", `package core

type StarRocksA struct{}
`)
	first := scanFixture(t, root, cfg)
	second := scanFixture(t, root, cfg)
	if !reflect.DeepEqual(first.Violations, second.Violations) {
		t.Fatalf("两次扫描结果不一致：输出必须确定（排序缺失）")
	}
	for i := 1; i < len(first.Violations); i++ {
		if first.Violations[i-1].Path > first.Violations[i].Path {
			t.Fatalf("违规未按路径排序：%s 在 %s 之前",
				first.Violations[i-1].Path, first.Violations[i].Path)
		}
	}
	if first.Violations[0].Path != "internal/core/a.go" {
		t.Fatalf("期望 a.go 排在前面，实得 %s", first.Violations[0].Path)
	}
}

// ---- MN18：anchor 必须是 spec 级，不是 GenDecl 块级（反向：结论必须不变） ----

// TestAnchorCoreHygieneIsSpecLevelNotBlockLevel 是 MN18（反向用例：插入后结论必须不变）。
//
// 失败方式：若 anchor 只到 GenDecl（= 块首 spec 名），在块首插入 `Z = 0` 会让块内所有违规的
// anchor 一起从 `B` 变成 `Z` ⇒ 违规身份无故漂移 ⇒ 假红。
// 实测 Core 里有 5 个这类多 spec 块（skip_cause.go 一个块就有 138 个 spec、内含 3 条违规）。
//
// ★ P7b 起不再断言 PASS（绝对零下 fixture 自带违规必然 FAIL），改成断言
// 「指纹多重集不变 + Status/ViolationTotal 不变」—— 它守的仍然是「无关改动不得改变违规身份」。
//
// 与 MN10 是一对：MN10 守「指纹不含行号」，MN18 守「指纹不含块内相对位置」。
func TestAnchorCoreHygieneIsSpecLevelNotBlockLevel(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")

	writeFixture(t, root, "internal/core/a.go", `package core

const (
	A = 1

	// StarRocksMatrixRequest 定义请求体
	B = 2
)
`)
	before := scanFixture(t, root, cfg)
	if len(before.Violations) != 1 {
		t.Fatalf("期望恰 1 条违规（fixture 自检），实得 %d 条：%+v", len(before.Violations), before.Violations)
	}
	if got := before.Violations[0].Anchor; got != "B" {
		t.Fatalf("期望 anchor=B（spec 级），实得 %q\n若为 A ⇒ 锚在了块首 spec 上，MN18 的失败方式", got)
	}

	// 块首插入一个新 spec：不改任何违规内容，只改块内相对位置。
	writeFixture(t, root, "internal/core/a.go", `package core

const (
	Z = 0
	A = 1

	// StarRocksMatrixRequest 定义请求体
	B = 2
)
`)
	after := scanFixture(t, root, cfg)
	if len(after.Violations) != len(before.Violations) {
		t.Fatalf("插入 spec 后条数变了：%d → %d（MN18）", len(before.Violations), len(after.Violations))
	}
	if !reflect.DeepEqual(sortedFingerprints(before.Violations), sortedFingerprints(after.Violations)) {
		t.Fatalf("插入 spec 后指纹变了（MN18）：before=%v after=%v\n"+
			"anchor 退化成了 GenDecl 级 —— 块首加一个常量就让块内所有违规身份漂移",
			sortedFingerprints(before.Violations), sortedFingerprints(after.Violations))
	}

	// 判定层面结论必须不变：Status 与 ViolationTotal 前后一致。
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if rep.ViolationTotal != len(before.Violations) {
		t.Fatalf("插入 spec 后判定条数变了：%d → %d（MN18）", len(before.Violations), rep.ViolationTotal)
	}
	if rep.Status != statusFail {
		t.Fatalf("期望 FAIL（绝对零下 fixture 自带 1 条违规），实得 %s", rep.Status)
	}
}

// TestAnchorCoreHygieneC1UsesSpecLevel 验证 C1 与 C3 走**同一套** anchor 解析。
//
// 若 C1 仍锚到 GenDecl（块首 spec 名）而 C3 锚到 spec，同一文件里两类的「所属声明」列会
// 互相矛盾；而且 C1 会成为 MN18 那个漂移源的漏网入口（C1 有 83 条）。
func TestAnchorCoreHygieneC1UsesSpecLevel(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")

	writeFixture(t, root, "internal/core/a.go", `package core

const (
	A = 1
	StarRocksLimit = 2
)
`)
	before := scanFixture(t, root, cfg)
	if got := classCount(before.Violations, classIdent); got != 1 {
		t.Fatalf("期望恰 1 条 C1（fixture 自检），实得 %d 条：%+v", got, before.Violations)
	}
	if got := before.Violations[0].Anchor; got != "StarRocksLimit" {
		t.Fatalf("期望 C1 的 anchor=StarRocksLimit（spec 级），实得 %q\n"+
			"若为 A ⇒ C1 没走 spec 级解析，与 C3 语义不一致", got)
	}
	if got := before.Violations[0].AnchorKind; got != anchorInside {
		t.Fatalf("期望 anchor_kind=inside（②），实得 %s", got)
	}

	writeFixture(t, root, "internal/core/a.go", `package core

const (
	Z = 0
	A = 1
	StarRocksLimit = 2
)
`)
	after := scanFixture(t, root, cfg)
	if !reflect.DeepEqual(sortedFingerprints(before.Violations), sortedFingerprints(after.Violations)) {
		t.Fatalf("块首插入 spec 后 C1 指纹变了：anchor 不是 spec 级")
	}
}

// TestByPackageCoreHygieneCountsDirtyFiles 钉住 by_package.Files 的语义。
//
// §5.2 的样例是 `internal/controlplane files=18`（199 条违规、18 个文件有违规），
// 而 §0.2 的「含违规文件数 58」正好等于各包 files 之和 —— 两者互为自证。
// 若 Files 填成「被扫描文件数」（controlplane 有 214 个），面板「按目录」列就从
// 「哪个目录最脏」退化成「目录有多大」，且与 §0.2 的 58 对不上。
//
// ★ 恒等式（架构师要求写进注释，别只断言单点数字）：**所有 PackageStat.Files 之和
// 必须等于「含违规文件总数」，不是 files_scanned**。真仓库上这个和是 58、files_scanned
// 是 503 —— 谁把语义改回去，这条恒等式立刻不成立。
func TestByPackageCoreHygieneCountsDirtyFiles(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/clean.go", `package core

func Clean() {}
`)
	writeFixture(t, root, "internal/core/dirty1.go", `package core

// StarRocks 是数据库
func D1() {}
`)
	writeFixture(t, root, "internal/core/dirty2.go", `package core

type PulsarX struct{}
`)

	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if rep.FilesScanned != 3 {
		t.Fatalf("fixture 自检：应扫描 3 个文件，实得 %d", rep.FilesScanned)
	}
	if len(rep.ByPackage) != 1 {
		t.Fatalf("期望只有 1 个目录条目（只列有违规的目录），实得 %d：%+v", len(rep.ByPackage), rep.ByPackage)
	}
	got := rep.ByPackage[0]
	if got.Files != 2 {
		t.Fatalf("期望 files=2（含违规文件数），实得 %d\n若为 3 ⇒ 填成了被扫描文件数，与 §0.2 的「含违规文件数 58」口径冲突", got.Files)
	}
	if got.Violations != 2 {
		t.Fatalf("期望 violations=2，实得 %d", got.Violations)
	}

	// 恒等式：各包 Files 之和 = 含违规文件总数（不是 files_scanned）。
	dirty := make(map[string]struct{}, len(rep.Violations))
	sumFiles := 0
	for _, st := range rep.ByPackage {
		sumFiles += st.Files
	}
	for _, v := range rep.Violations {
		dirty[v.Path] = struct{}{}
	}
	if sumFiles != len(dirty) {
		t.Fatalf("恒等式不成立：Σ PackageStat.Files=%d，含违规文件数=%d（files_scanned=%d）",
			sumFiles, len(dirty), rep.FilesScanned)
	}
}

// TestAnchorCoreHygieneAfterFloatingCommentPrefersSpec 钉住 ④ 的「细化到 spec」规则。
//
// §2.5 原文：「④ after：最后一个满足 End() < pos 的 spec 或 decl，取最近的」。
// 顶层声明的区间互不重叠、decl.End 覆盖其全部 spec.End ⇒ 按 End 比大小必然是那条 decl，
// 而 **decl 的名字是块首 spec 名（不稳定）**。所以命中 GenDecl 时必须再细化到块内最后一个
// pos 之前的 spec —— 否则 `var (...)` 块后面的游离注释会锚到块名，块首加一个变量就假红。
func TestAnchorCoreHygieneAfterFloatingCommentPrefersSpec(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")

	writeFixture(t, root, "internal/core/a.go", `package core

var (
	A = 1
	B = 2
)

// StarRocks 是块外的游离注释

func Other() {}
`)
	res := scanFixture(t, root, cfg)
	if len(res.Violations) != 1 {
		t.Fatalf("期望恰 1 条 C3（fixture 自检），实得 %d 条：%+v", len(res.Violations), res.Violations)
	}
	v := res.Violations[0]
	if v.AnchorKind != anchorAfter {
		t.Fatalf("期望 anchor_kind=after，实得 %s", v.AnchorKind)
	}
	if v.Anchor != "B" {
		t.Fatalf("期望 anchor=B（块内最后一个 spec），实得 %q\n"+
			"若为 A ⇒ 锚到了块名（= 块首 spec 名），块首插入一个变量就会让这条违规假红", v.Anchor)
	}

	// 反向：块首插入一个 spec ⇒ 指纹多重集与判定结果都必须不变。
	//
	// ★ P7b 起不再断言 PASS（绝对零下 fixture 自带 1 条违规必然 FAIL），
	// 改成断言「身份稳定 + Status/ViolationTotal 前后相同」—— 它守的仍然是
	// 「无关改动不得改变违规身份，也不得改变结论」。
	beforeRep, beforeErr := checkWith(root, cfg)
	if beforeErr != nil {
		t.Fatalf("判定不应返回 error: %v", beforeErr)
	}
	writeFixture(t, root, "internal/core/a.go", `package core

var (
	Z = 0
	A = 1
	B = 2
)

// StarRocks 是块外的游离注释

func Other() {}
`)
	after := scanFixture(t, root, cfg)
	if !reflect.DeepEqual(sortedFingerprints(res.Violations), sortedFingerprints(after.Violations)) {
		t.Fatalf("块首插入 spec 后指纹变了：after 分支锚在了不稳定的块名上")
	}
	afterRep, afterErr := checkWith(root, cfg)
	if afterErr != nil {
		t.Fatalf("插入 spec 后判定不应返回 error: %v", afterErr)
	}
	if afterRep.Status != beforeRep.Status || afterRep.ViolationTotal != beforeRep.ViolationTotal {
		t.Fatalf("插入 spec 改变了判定结果：%s/%d 条 → %s/%d 条（无关改动不得影响结论）",
			beforeRep.Status, beforeRep.ViolationTotal, afterRep.Status, afterRep.ViolationTotal)
	}
}

// TestAnchorCoreHygieneInterSpecCommentPrefersSpec 钉住 ③ 的「细化到 spec」规则。
//
// 块内两个 spec 之间的游离注释，pos 落在 GenDecl 内（②不匹配、③匹配）。
// 若直接返回块名（= 首个 spec 名），则块首增删会让它假红 ⇒ 必须细化到前面最近的 spec。
func TestAnchorCoreHygieneInterSpecCommentPrefersSpec(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")

	writeFixture(t, root, "internal/core/a.go", `package core

const (
	A = 1
	B = 2

	// StarRocks 在两个 spec 之间

	C = 3
)
`)
	before := scanFixture(t, root, cfg)
	if len(before.Violations) != 1 {
		t.Fatalf("期望恰 1 条 C3（fixture 自检），实得 %d 条：%+v", len(before.Violations), before.Violations)
	}
	if got := before.Violations[0].Anchor; got != "B" {
		t.Fatalf("期望 anchor=B（前面最近的 spec），实得 %q\n"+
			"若为 A ⇒ 锚到了块名（块首 spec 名），块首插入常量就会假红", got)
	}

	writeFixture(t, root, "internal/core/a.go", `package core

const (
	Z = 0
	A = 1
	B = 2

	// StarRocks 在两个 spec 之间

	C = 3
)
`)
	after := scanFixture(t, root, cfg)
	if !reflect.DeepEqual(sortedFingerprints(before.Violations), sortedFingerprints(after.Violations)) {
		t.Fatalf("块首插入 spec 后指纹变了：块内游离注释锚在了块名上")
	}
}

// ---- 前端四态判定（p7b-design §4 Q6）所依赖的**后端不变量** ----

// TestVerdictCoreHygieneContractForFrontend 把「前端 decideVerdict 依赖的后端承诺」变成断言。
//
// 为什么放在后端：四态里的 `INVALID` 是**矛盾兜底**（PASS 却有违规、FAIL 却皆 0）。
// 它只该在「后端违反自己承诺」时出现 —— 如果它真的亮了，前端会渲染红色
// 「无效：状态与数据矛盾」，那时最该被查的是后端而不是 UI。所以这里把五条承诺钉死：
//
//	P① ViolationTotal == len(Violations)（不截断、不分页）
//	P② status==PASS ⇒ 违规 0 条 + 依赖边 0 条 + errors 空
//	P③ status==FAIL ⇒ 违规或依赖边至少一侧非零   ⇒ 永不落到 INVALID
//	P④ status==ERROR ⇒ errors 非空，且状态不是 PASS/FAIL
//	P⑤ err==nil ⇒ status ∈ {PASS, FAIL} 且 files_scanned > 0（「0 文件 + 通过」必须不可能）
//
// 三档真实场景各跑一遍：绿（0 违规 0 边）、红（只违规 / 只依赖边）、灰红（无法判定）。
func TestVerdictCoreHygieneContractForFrontend(t *testing.T) {
	// ① 绿档：PASS 且 0 违规 0 边（绝对零模式下唯一允许的状态）。
	t.Run("PASS+0违规0边", func(t *testing.T) {
		root := t.TempDir()
		cfg := fixtureConfig("internal/core")
		writeFixture(t, root, "internal/core/a.go", cleanGoBody)
		rep, err := checkWith(root, cfg)
		if err != nil {
			t.Fatalf("判定不应返回 error: %v", err)
		}
		assertFrontendInvariants(t, rep, err)
		if rep.Status != statusPass || rep.ViolationTotal != 0 || len(rep.DependencyEdges.Current) != 0 {
			t.Fatalf("期望 PASS + 0 违规 0 边（绿档），实得 %s + %d 条 + %d 条边",
				rep.Status, rep.ViolationTotal, len(rep.DependencyEdges.Current))
		}
	})

	// ② 红档（只违规）：任何一条产品名违规都 FAIL。
	t.Run("FAIL+违规", func(t *testing.T) {
		root := t.TempDir()
		cfg := fixtureConfig("internal/core")
		writeFixture(t, root, "internal/core/a.go", `package core

// StarRocks 是数据库
func A() {}
`)
		rep, err := checkWith(root, cfg)
		if err != nil {
			t.Fatalf("判定不应返回 error: %v", err)
		}
		assertFrontendInvariants(t, rep, err)
		if rep.Status != statusFail || rep.ViolationTotal == 0 {
			t.Fatalf("期望 FAIL + 违规非空（红档），实得 %s + %d 条", rep.Status, rep.ViolationTotal)
		}
	})

	// ③ 红档（只依赖边）：零文本违规的耦合同样 FAIL。
	t.Run("FAIL+依赖边", func(t *testing.T) {
		root := t.TempDir()
		cfg := fixtureConfig("internal/core")
		writeFixture(t, root, "internal/core/a.go", `package core

import _ "rsi-platform/internal/adapter/bootstrap"

func A() {}
`)
		rep, err := checkWith(root, cfg)
		if err != nil {
			t.Fatalf("判定不应返回 error: %v", err)
		}
		assertFrontendInvariants(t, rep, err)
		if rep.Status != statusFail || len(rep.DependencyEdges.Current) == 0 || rep.ViolationTotal != 0 {
			t.Fatalf("期望 FAIL + 只有依赖边（红档），实得 %s + %d 违规 + %d 边",
				rep.Status, rep.ViolationTotal, len(rep.DependencyEdges.Current))
		}
	})

	// ④ 灰红档：无法判定（解析失败）。
	t.Run("ERROR+解析失败", func(t *testing.T) {
		root, cfg := fixtureParseFailure(t)
		rep, err := checkWith(root, cfg)
		if !errors.Is(err, ErrParseFailed) {
			t.Fatalf("期望 ErrParseFailed，实得 %v", err)
		}
		assertFrontendInvariants(t, rep, err)
		if rep.Status != statusError || len(rep.Errors) == 0 {
			t.Fatalf("期望 ERROR + errors 非空（灰红档），实得 %s + errors=%d", rep.Status, len(rep.Errors))
		}
	})
}

// assertFrontendInvariants 断言四态判定所依赖的五条后端承诺（P①–P⑤）。
//
// 消费点：TestVerdictCoreHygieneContractForFrontend；web/src/pages/governance/CoreHygienePage.tsx 的 decideVerdict。
func assertFrontendInvariants(t *testing.T, rep Report, err error) {
	t.Helper()

	// P① 不截断、不分页（任何一态都成立）。
	if rep.ViolationTotal != len(rep.Violations) {
		t.Fatalf("P① 破了：violation_total=%d 但 violations 有 %d 条（分页/截断会让前端的兜底断言失效）",
			rep.ViolationTotal, len(rep.Violations))
	}

	switch rep.Status {
	case statusPass:
		// P② PASS ⇒ 违规 0 条 + 依赖边 0 条 + errors 空（否则前端会判 INVALID 红）。
		if rep.ViolationTotal != 0 || len(rep.DependencyEdges.Current) != 0 || len(rep.Errors) != 0 {
			t.Fatalf("P② 破了：PASS 但违规=%d 边=%d errors=%d —— 出现「通过了却仍有问题」的矛盾数据",
				rep.ViolationTotal, len(rep.DependencyEdges.Current), len(rep.Errors))
		}
	case statusFail:
		// P③ FAIL ⇒ 违规或边至少一侧非零（皆 0 则前端会判 INVALID 红）。
		if rep.ViolationTotal+len(rep.DependencyEdges.Current) == 0 {
			t.Fatalf("P③ 破了：FAIL 但违规与依赖边皆 0 —— 前端会渲染「无效：状态与数据矛盾」")
		}
	case statusError:
		// P④ ERROR ⇒ errors 非空（前端的「无法判定」必须有原因可列）。
		if len(rep.Errors) == 0 {
			t.Fatalf("P④ 破了：ERROR 但 errors 为空，前端只能显示一句没有信息量的「无法判定」")
		}
	default:
		t.Fatalf("出现了三态之外的 status=%q —— 前端四态判定的兜底分支会渲染成 UNKNOWN", rep.Status)
	}

	// P⑤ err==nil ⇒ 判定真的完成了：Status ∈ {PASS, FAIL} 且 files_scanned > 0。
	//
	// 为什么要单列这一条：「0 文件 + PASS」是这个守卫**最坏的可能输出** —— 传错 root、
	// 把某个 Core 目录清空、或扫描器枚举逻辑坏掉，都会让「违规 0 条」看起来完美通过。
	// 前端 decideVerdict 看不到 files_scanned，所以这条不变量只能由后端钉住；
	// 它一旦破了，面板会显示一片绿，而没有任何人会发现。
	if err == nil {
		if rep.Status != statusPass && rep.Status != statusFail {
			t.Fatalf("P⑤ 破了：err==nil 但 status=%q —— err 与 status 自相矛盾（判定没完成却回了成功）", rep.Status)
		}
		if rep.FilesScanned <= 0 {
			t.Fatalf("P⑤ 破了：err==nil 且 files_scanned=%d、status=%s —— 「0 文件 + 通过」是最坏的一种假通过",
				rep.FilesScanned, rep.Status)
		}
	}
}

// ---- 口径指纹（core_dir_digest）的语义性质 ----

// TestCoreDirDigestCoreHygieneProperties 钉住 digest 的四条性质（§3.4 精确定义）。
//
// 这些不是「算出来是多少」的断言，而是**语义性质**：
// 它们正是 §10.1「新增目录必须先登记」能被机械执法、而不是靠人记得的原因。
func TestCoreDirDigestCoreHygieneProperties(t *testing.T) {
	base := coreDirDigest([]string{"internal/controlplane", "internal/adapter"}, []string{"internal/adapter"})

	// ① 重排不改 digest：集合语义，声明顺序无关。
	if got := coreDirDigest([]string{"internal/adapter", "internal/controlplane"}, []string{"internal/adapter"}); got != base {
		t.Fatalf("重排 packages 后 digest 变了：%s != %s（排序实现被破坏？）", got, base)
	}

	// ② 在两组之间移动必须改 digest。
	//
	// 没有 `--flat--` 分隔符时这两组会拼出**同一个字符串**：
	//
	//	packages=[internal/a]            flat=[internal/b, internal/c]
	//	packages=[internal/a, internal/b] flat=[internal/c]
	//	→ 两种拼法都是 "internal/a\ninternal/b\ninternal/c"
	//
	// 也就是「internal/b 从 flat 移到 packages」这件事不可见 —— 口径从「只扫顶层」
	// 变成「递归全部」而判定毫无感觉。分隔符就是为这个真实碰撞存在的，
	// 谁把它「优化」掉，这条立刻红。
	//
	// ★ 注意用例必须选**边界对齐**的这一对：若选 (packages=[a,b], flat=[]) vs
	// (packages=[a], flat=[b])，尾部换行差异会让实现即使没有分隔符也「侥幸不同」，
	// 断言就变成了一条自我安慰的空断言（第一版正是这样，变异时没红）。
	if coreDirDigest([]string{"internal/a"}, []string{"internal/b", "internal/c"}) ==
		coreDirDigest([]string{"internal/a", "internal/b"}, []string{"internal/c"}) {
		t.Fatalf("把路径从 flat 移到 packages 后 digest 没变：两组之间的 `--flat--` 分隔符失效，" +
			"口径从「只扫顶层」变成「递归全部」却判定无感")
	}

	// ③ 增删目录必须改 digest（否则删掉一个 Core 目录就能悄悄放宽口径）。
	if got := coreDirDigest([]string{"internal/controlplane"}, []string{"internal/adapter"}); got == base {
		t.Fatalf("删掉一个 Core 目录后 digest 没变：§10.1 的「新增目录必须登记」无法被机械执法")
	}

	// ④ 排序必须作用在副本上：调用后入参顺序不能变。
	//
	// 就地排序会让「常量声明顺序」与「实际扫描顺序」悄悄分叉，
	// 后来人读常量列表时会误判扫描顺序。
	pkgs := []string{"internal/b", "internal/a"}
	flats := []string{"internal/z", "internal/y"}
	_ = coreDirDigest(pkgs, flats)
	if !reflect.DeepEqual(pkgs, []string{"internal/b", "internal/a"}) {
		t.Fatalf("coreDirDigest 就地排序了入参：%v（必须排副本）", pkgs)
	}
	if !reflect.DeepEqual(flats, []string{"internal/z", "internal/y"}) {
		t.Fatalf("coreDirDigest 就地排序了入参：%v（必须排副本）", flats)
	}
}

// ---- §7.1 补充覆盖：6 个 sentinel 各自的 fixture ----

// TestCoreHygieneSentinelCoverage 为 6 条「无法判定」返回路径各造一个 fixture。
//
// 为什么必须有它（P7a 验收时指出的覆盖洞）：sentinel 声明了不等于那几条路径被证过，
// 只读代码想象出来的覆盖面不是覆盖面。其中 ErrCoreDirMissing 最危险：
// 它是「删掉一个 Core 目录 / 把目录清空就能悄悄缩小扫描面」的唯一防线。
//
// ★ P7b 起 sentinel 从 8 条收敛成 6 条（两个「基线」sentinel 随基线机制整体删除，
// 已无生产者）；空出来的位置补上 ④b 的「目录被清空」case ——
// 它与「目录不存在」共用 ErrCoreDirMissing，但走的是判定链的另一环，必须单独证过。
//
// 每行断言同一个三元组：errors.Is(err, want) && Status=="ERROR" && len(Errors)>0。
// 缺 Errors 的检查会让「无法判定」退化成一句没有信息量的红灯。
func TestCoreHygieneSentinelCoverage(t *testing.T) {
	cases := []struct {
		name  string
		want  error
		setup func(t *testing.T) (root string, cfg scanConfig)
	}{
		{
			name: "ErrRootMissing_root 指向不存在的路径",
			want: ErrRootMissing,
			setup: func(t *testing.T) (string, scanConfig) {
				return filepath.Join(t.TempDir(), "not-a-real-root"), fixtureConfig("internal/core")
			},
		},
		{
			name:  "ErrCoreDirMissing_少了一个登记的 Core 目录",
			want:  ErrCoreDirMissing,
			setup: fixtureMissingCoreDir,
		},
		{
			// ★ 目录**在**但一个 .go 都没有：与上一条同一个 sentinel，另一条判定链路径。
			name:  "ErrEmptyCoreDir_目录被清空",
			want:  ErrCoreDirMissing,
			setup: fixtureEmptyCoreDir,
		},
		{
			name:  "ErrNoCoreFiles_登记目录存在但零个 go 文件",
			want:  ErrNoCoreFiles,
			setup: fixtureZeroFiles,
		},
		{
			name:  "ErrScanIOFailed_非 Core 包解析失败，依赖图无法证明干净",
			want:  ErrScanIOFailed,
			setup: fixtureDepScanFailure,
		},
		{
			name:  "ErrParseFailed_语法错误的 go 文件",
			want:  ErrParseFailed,
			setup: fixtureParseFailure,
		},
		{
			name:  "ErrDirDigestMismatch_口径不符",
			want:  ErrDirDigestMismatch,
			setup: fixtureScopeDrift,
		},
	}

	// 断言「表里恰好覆盖了全部 6 个 sentinel」—— 少写一行就红，不靠人记得。
	seen := make(map[error]bool, len(cases))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, cfg := tc.setup(t)
			rep, err := checkWith(root, cfg)
			if !errors.Is(err, tc.want) {
				t.Fatalf("期望 sentinel %v，实得 err=%v（status=%s）", tc.want, err, rep.Status)
			}
			if rep.Status != statusError {
				t.Fatalf("期望 status=ERROR，实得 %s\n「无法判定」必须是 ERROR，不是 PASS/FAIL", rep.Status)
			}
			if len(rep.Errors) == 0 {
				t.Fatalf("期望 errors 非空：原因列不出来，面板就退化成只报红不报因的红灯")
			}
		})
		seen[tc.want] = true
	}

	all := []error{
		ErrRootMissing, ErrCoreDirMissing, ErrNoCoreFiles, ErrScanIOFailed,
		ErrParseFailed, ErrDirDigestMismatch,
	}
	if len(all) != 6 {
		t.Fatalf("「无法判定」的 sentinel 应当恰 6 条（基线机制已删除），实得 %d 条", len(all))
	}
	for _, want := range all {
		if !seen[want] {
			t.Fatalf("sentinel %v 没有任何 fixture（6 条「无法判定」路径必须逐条证过）", want)
		}
	}
}

// TestCoreHygieneNoFilesBeatsCoreDirMissing 钉住两条 sentinel 的**优先级**（§7.1 备注）。
//
// 0 文件的判定必须**先于**目录缺失：空 root 同时满足「0 文件」与「所有 Core 目录都不存在」，
// 若顺序反了，报错文案会变成「Core 目录缺失」而把「扫描面是空的」这个更要命的事实藏起来。
func TestCoreHygieneNoFilesBeatsCoreDirMissing(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core", "internal/optimizer")

	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrNoCoreFiles) {
		t.Fatalf("期望 ErrNoCoreFiles（0 文件优先），实得 err=%v", err)
	}
	if errors.Is(err, ErrCoreDirMissing) {
		t.Fatalf("优先级错了：空 root 报成了 ErrCoreDirMissing，掩盖了「0 文件」这个更根本的问题")
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s", rep.Status)
	}
}

// TestCoreHygieneZeroFileScanNeverPasses 是「0 文件 + PASS」这个最坏输出的专门防线。
//
// 场景刻意造成**最难分辨**的一种：登记目录都在、声明口径完全匹配、扫描结果「0 违规」
// 在数据上完全正确 —— 之后把唯一那个 .go 删掉。此时唯一能识别出「这次判定毫无意义」
// 的证据就是 files_scanned == 0。若这条防线被去掉，报告会是一个完美的 PASS（前端一片绿），
// 而实际什么都没扫。
func TestCoreHygieneZeroFileScanNeverPasses(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", cleanGoBody)

	if err := os.Remove(filepath.Join(root, "internal", "core", "a.go")); err != nil {
		t.Fatalf("删 fixture 文件失败: %v", err)
	}

	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrNoCoreFiles) {
		t.Fatalf("期望 ErrNoCoreFiles，实得 err=%v（status=%s）—— 0 文件绝不能是「干净」", err, rep.Status)
	}
	if rep.Status == statusPass {
		t.Fatalf("0 文件竟然被判成 PASS：这是守卫最坏的可能输出（口径完全匹配也救不了它）")
	}
	if rep.FilesScanned != 0 {
		t.Fatalf("期望 files_scanned=0（它是「判定无效」的证据），实得 %d", rep.FilesScanned)
	}
}

// TestCoreHygieneScopeGatePrecedesDepScan 钉住「口径门先于依赖边扫描」这个**顺序**。
//
// 为什么需要它：前端用「`dependency_edges.current` 为空 ⇒ 依赖边没扫」反推 UI，
// 这个代理成立的前提就是 `checkWith` 里口径判定（④）在 `scanDeps`（⑤）之前。顺序本身
// 没有任何断言保护 —— 谁把 `scanDeps` 提前（「早点报依赖问题」是个很自然的念头），
// 代理立刻失效，而且不会有任何红。
//
// ★ P7b 用「声明的口径指纹故意错」造提前中止（基线机制已删除）。
// 并且**单独证过** fixture 里确实有一条禁止依赖边（import bootstrap）—— 否则
// 「current 为 0 条」既可以解释成「没扫」，也可以解释成「确实没有禁止依赖」，
// 那这条断言就退化成了空断言。
func TestCoreHygieneScopeGatePrecedesDepScan(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	cfg.Digest = "0000000000000000" // 口径不符 ⇒ 判定必须在此中止
	writeFixture(t, root, "internal/core/a.go", `package core

import _ "rsi-platform/internal/adapter/bootstrap"

func A() {}
`)

	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrDirDigestMismatch) {
		t.Fatalf("期望 ErrDirDigestMismatch，实得 %v", err)
	}
	if n := len(rep.DependencyEdges.Current); n != 0 {
		t.Fatalf("口径不符时依赖边却已扫出 %d 条：`checkWith` 的顺序变了（scanDeps 跑到了口径判定之前）。\n"+
			"后果：前端用「依赖边为空」反推「这一项没扫」的代理会失效。\n"+
			"若这个提前是有意的，必须同时给 Report 加 `dependency_edges.scanned` 字段并同步前端，不要只改顺序", n)
	}

	// fixture 自检：这份源码里**真的**有一条禁止边。
	edges, depErr := scanDeps(root, cfg)
	if depErr != nil {
		t.Fatalf("fixture 自检失败：依赖边扫描报错: %v", depErr)
	}
	if len(edges) == 0 {
		t.Fatalf("fixture 自检失败：这里本应有一条禁止边（import bootstrap），否则「0 条」无法区分「没扫」")
	}
}

// ---- §4 Q5：绝对零模式下的「构造自洽」交叉校验 ----

// TestZeroModeConstructionCrossCheck 在**同一套 fixture 上依次变形**，每一步都调 checkWith
// 断言判定随输入变化。它替代了 P7a 的三段式（跑守卫 → 写盘 → 回读），而且更强：
// 原测试只证「账本与扫描一致」，本测试证「判定真的随输入变化」——
// 步 2 / 步 4 删掉任一 FAIL 判定都会红（判据活性）。
func TestZeroModeConstructionCrossCheck(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core", "internal/worker")
	cleanCoreSrc := "package core\n\nfunc A() {}\n"
	cleanWorkerSrc := "package worker\n\nfunc W() {}\n"
	writeFixture(t, root, "internal/core/a.go", cleanCoreSrc)
	writeFixture(t, root, "internal/worker/w.go", cleanWorkerSrc)

	decided := func(t *testing.T) Report {
		t.Helper()
		rep, err := checkWith(root, cfg)
		if err != nil {
			t.Fatalf("这一步不应是「无法判定」：%v（errors=%v）", err, rep.Errors)
		}
		return rep
	}

	// 步 1：干净 Core 仓库 ⇒ PASS、0 违规、0 边。
	if rep := decided(t); rep.Status != statusPass || rep.ViolationTotal != 0 || len(rep.DependencyEdges.Current) != 0 {
		t.Fatalf("步 1：期望 PASS + 0 违规 + 0 边，实得 %s + %d + %d",
			rep.Status, rep.ViolationTotal, len(rep.DependencyEdges.Current))
	}

	// 步 2：加 1 条 starrocks 违规 ⇒ FAIL，且恰好 1 条。
	writeFixture(t, root, "internal/core/a.go", "package core\n\n// StarRocks 是数据库\nfunc A() {}\n")
	if rep := decided(t); rep.Status != statusFail || rep.ViolationTotal != 1 {
		t.Fatalf("步 2：期望 FAIL + 恰 1 条违规，实得 %s + %d（若 PASS ⇒ ⑥ 的违规判据失效）",
			rep.Status, rep.ViolationTotal)
	}

	// 步 3：删掉该违规 ⇒ 回到 PASS。
	writeFixture(t, root, "internal/core/a.go", cleanCoreSrc)
	if rep := decided(t); rep.Status != statusPass || rep.ViolationTotal != 0 {
		t.Fatalf("步 3：删除违规后期望回到 PASS + 0 条，实得 %s + %d", rep.Status, rep.ViolationTotal)
	}

	// 步 4：加 1 条禁止依赖边（零文本违规）⇒ FAIL，且恰好 1 条边。
	writeFixture(t, root, "internal/worker/w.go", `package worker

import _ "rsi-platform/internal/adapter/bootstrap"

func W() {}
`)
	if rep := decided(t); rep.Status != statusFail || len(rep.DependencyEdges.Current) != 1 || rep.ViolationTotal != 0 {
		t.Fatalf("步 4：期望 FAIL + 恰 1 条边 + 0 违规，实得 %s + %d 边 + %d 违规（若 PASS ⇒ ⑥ 的依赖边判据失效）",
			rep.Status, len(rep.DependencyEdges.Current), rep.ViolationTotal)
	}

	// 步 5：删掉该边 ⇒ 回到 PASS。
	writeFixture(t, root, "internal/worker/w.go", cleanWorkerSrc)
	if rep := decided(t); rep.Status != statusPass || len(rep.DependencyEdges.Current) != 0 {
		t.Fatalf("步 5：删除依赖边后期望回到 PASS + 0 边，实得 %s + %d", rep.Status, len(rep.DependencyEdges.Current))
	}

	// 步 6：cfg.Packages 删一项而 Digest 保持旧值 ⇒ ERROR ErrDirDigestMismatch。
	//
	// ★ 前提隔离：`shrunk` 是 cfg 的**副本**，只改它的 Packages —— cfg 本身没动，
	// 所以步 7 回到完整口径，不会因为「清单少了一项」先撞 digest 错误。
	shrunk := cfg
	shrunk.Packages = []string{"internal/core"} // Digest 仍是两目录时的声明值
	step6Rep, step6Err := checkWith(root, shrunk)
	if !errors.Is(step6Err, ErrDirDigestMismatch) {
		t.Fatalf("步 6：清单被改小应 ErrDirDigestMismatch，实得 err=%v（status=%s）", step6Err, step6Rep.Status)
	}
	if step6Rep.Status != statusError {
		t.Fatalf("步 6：期望 status=ERROR，实得 %s", step6Rep.Status)
	}
	if errors.Is(step6Err, ErrCoreDirMissing) || errors.Is(step6Err, ErrNoCoreFiles) {
		t.Fatalf("步 6：命中了别的 sentinel（%v）—— 口径门必须排在缺目录 / 0 文件之后、依赖边之前", step6Err)
	}

	// 步 7：清空一个登记目录的 .go ⇒ ERROR ErrCoreDirMissing（层 2 唯一防线）。
	//
	// ★ 前提隔离：只清 internal/worker，**另一个**登记目录 internal/core 仍有 a.go，
	// 所以不是「0 文件」（① 会抢先命中）；口径也没变（cfg 是完整的两目录）。
	if err := os.Remove(filepath.Join(root, "internal", "worker", "w.go")); err != nil {
		t.Fatalf("删 fixture 文件失败: %v", err)
	}
	step7Rep, step7Err := checkWith(root, cfg)
	if !errors.Is(step7Err, ErrCoreDirMissing) {
		t.Fatalf("步 7：目录被清空应 ErrCoreDirMissing，实得 err=%v（status=%s）", step7Err, step7Rep.Status)
	}
	if step7Rep.Status != statusError {
		t.Fatalf("步 7：期望 status=ERROR，实得 %s", step7Rep.Status)
	}
	if errors.Is(step7Err, ErrNoCoreFiles) {
		t.Fatalf("步 7：命中 ErrNoCoreFiles —— 说明另一个登记目录也被清空了，测的就不是「空壳」这一环")
	}
	if joined := strings.Join(step7Rep.Errors, "；"); !strings.Contains(joined, "存在但未扫到任何 .go 文件") {
		t.Fatalf("步 7：errors 必须用「空壳」文案，实得 %v", step7Rep.Errors)
	}
}

// ---- §4 Q3 的测试层：口径与词表必须被「代码可枚举的字面量」钉住 ----

// TestPinnedScopeMatchesRuntimeConfig 用**字面量切片**钉住运行时口径（规格 §4 Q3 层 3）。
//
// 为什么必须写字面量：拿 checkedPackages 自己比自己（或从它派生期望值）是恒真的假断言。
// 这一层拦的是「同时改清单 + 同步改常量」的等量替换变体，也堵住「词表被改小」的通道
// （productTokens 删掉 pulsar ⇒ 所有 pulsar 违规消失，而 digest 完全不覆盖词表）。
func TestPinnedScopeMatchesRuntimeConfig(t *testing.T) {
	wantPackages := []string{
		"internal/controlplane",
		"internal/optimizer",
		"internal/benchmark",
		"internal/model",
		"internal/agent",
		"internal/worker",
		"internal/knowledge",
		"internal/meta",
		"internal/global",
		"internal/codingagent",
	}
	// 顺序无关：coreDirDigest 对清单**排序后**才算 hash，合法重排不应假红。
	// 但必须比**身份**（同一组字符串），不是比数量 —— 否则「删一个再加一个」会漏过。
	if !reflect.DeepEqual(sortedCopy(checkedPackages), sortedCopy(wantPackages)) {
		t.Fatalf("checkedPackages 与钉死的 10 项目录清单不一致：\n实得 %v\n期望 %v\n"+
			"增删目录必须同时改 pinnedCoreDirDigest 并更新本测试", checkedPackages, wantPackages)
	}

	wantFlatDirs := []string{"internal/adapter"}
	if !reflect.DeepEqual(sortedCopy(checkedFlatDirs), sortedCopy(wantFlatDirs)) {
		t.Fatalf("checkedFlatDirs 与钉死的清单不一致：实得 %v，期望 %v", checkedFlatDirs, wantFlatDirs)
	}

	wantTokens := []string{"starrocks", "pulsar"}
	if !reflect.DeepEqual(sortedCopy(productTokens), sortedCopy(wantTokens)) {
		t.Fatalf("productTokens 与钉死的词表不一致：实得 %v，期望 %v\n"+
			"少一个词 ⇒ 该产品的全部违规静默消失，而口径指纹完全不覆盖词表", productTokens, wantTokens)
	}

	if got := coreDirDigest(checkedPackages, checkedFlatDirs); got != pinnedCoreDirDigest {
		t.Fatalf("运行时口径指纹 %s 与钉死常量 %s 不一致：改清单必须同步改 pinnedCoreDirDigest",
			got, pinnedCoreDirDigest)
	}
}

// TestScannerRecursesIntoSubdirs 是本规格 §4 Q3 层 4：遍历必须真的递归。
//
// 变异：把 enumerateFiles 的 filepath.WalkDir 换成 os.ReadDir ⇒ 本用例红。
// 层 1/2/3 全都挡不住这个变异（顶层仍有文件，每个登记目录仍 ≥1）。
func TestScannerRecursesIntoSubdirs(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/sub/child.go", `package sub

// StarRocks 在子目录里
func Child() {}
`)

	res := scanFixture(t, root, fixtureConfig("internal/core"))
	if len(res.Violations) != 1 {
		t.Fatalf("子目录里的违规未被扫到（实得 %d 条）：遍历退化成了「只扫顶层」？", len(res.Violations))
	}
	if res.Violations[0].Path != "internal/core/sub/child.go" {
		t.Fatalf("期望命中 internal/core/sub/child.go，实得 %s", res.Violations[0].Path)
	}
	if got := res.FilesByDir["internal/core"]; got != 1 {
		t.Fatalf("FilesByDir[internal/core] 应计入子目录贡献的 1 个文件，实得 %d", got)
	}
}

// TestProductTokensAreActuallyUsed 是本规格 §4 Q3 层 5：词表里的每个词都必须真的生效。
//
// 变异：从 productTokens 删掉任一词 ⇒ 对应子例红。这层堵「层 3 的字面量断言通过、
// 但匹配逻辑根本没用到词表」的空转。
func TestProductTokensAreActuallyUsed(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{"starrocks", "package core\n\n// StarRocks 是数据库\nfunc A() {}\n"},
		{"pulsar", "package core\n\n// Pulsar 是消息队列\nfunc A() {}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, "internal/core/a.go", tc.source)
			res := scanFixture(t, root, fixtureConfig("internal/core"))
			if len(res.Violations) != 1 {
				t.Fatalf("词 %q 未被匹配到（实得 %d 条）：词表里该词被删掉或匹配逻辑绕过了词表",
					tc.name, len(res.Violations))
			}
			if res.Violations[0].Token != tc.name {
				t.Fatalf("期望 token=%s，实得 %s", tc.name, res.Violations[0].Token)
			}
		})
	}
}

// TestProductionConfigWiresBothProductTokens 是本规格 §4 Q3 的**生产接线**层（codex 复核补的洞）：
// 它走公开的 Check()（→ defaultConfig()），而不是 checkWith/fixtureConfig。
//
// 为什么必须单独测：TestProductTokensAreActuallyUsed 与 TestPinnedScopeMatchesRuntimeConfig
// 都只触到包级变量 productTokens / fixtureConfig；若有人**只**把 defaultConfig().Tokens 改成
// []string{"starrocks"}（保留 productTokens 不变），这两条测试全绿，而层 3/层 5 全看不见 ——
// pulsar 违规在生产路径上静默消失。本用例用两个不同 Core 目录各注入一条 C1 违规，经 Check()
// 断言两条都被统计到，钉死「defaultConfig().Tokens 必须接上完整词表」这条接线。
func TestProductionConfigWiresBothProductTokens(t *testing.T) {
	packages, flatDirs := CheckedDirs()
	root := t.TempDir()

	// 每个登记目录都造 1 个干净 .go（否则默认口径会因缺目录 / 目录空壳 ⇒ ERROR）。
	allDirs := append(append([]string(nil), packages...), flatDirs...)
	for _, d := range allDirs {
		writeFixture(t, root, d+"/probe.go", cleanGoBody)
	}

	// 两个**不同**的 Core 目录分别注入一条 C1 违规（pulsar 与 starrocks 都在 productTokens 里）。
	if len(packages) < 2 {
		t.Fatalf("登记目录不足 2 个（实得 %d），无法在两个 Core 目录分别注入违规", len(packages))
	}
	writeFixture(t, root, packages[0]+"/star_probe.go",
		"package probe\n\nvar zzStarrocksProbe = 1\n")
	writeFixture(t, root, packages[1]+"/pulsar_probe.go",
		"package probe\n\nvar zzPulsarProbe = 1\n")

	// 走公开生产入口 Check()（defaultConfig().Tokens 这条接线），不是 checkWith。
	rep, err := Check(root)
	if err != nil {
		// Check 用 defaultConfig()，其 Digest = pinnedCoreDirDigest。这里 ERROR 只可能是
		// 登记目录清单与钉死口径漂移（或 fixture 造错），**绝不许当通过**。
		t.Fatalf("Check 返回 ERROR（登记目录清单与 pinnedCoreDirDigest 漂移？本测试依赖 CheckedDirs 自洽）：%v；errors=%v",
			err, rep.Errors)
	}
	if rep.Status != statusFail {
		t.Fatalf("status 期望 FAIL，实得 %s（违规 %d 条）", rep.Status, rep.ViolationTotal)
	}
	if rep.ViolationTotal != 2 {
		t.Fatalf("违规总数期望 2（starrocks 1 + pulsar 1），实得 %d：\n%v",
			rep.ViolationTotal, rep.Violations)
	}
	if got := rep.ByToken["starrocks"]; got != 1 {
		t.Fatalf("ByToken[starrocks] 期望 1，实得 %d（defaultConfig().Tokens 漏了 starrocks？ByToken=%v）",
			got, rep.ByToken)
	}
	if got := rep.ByToken["pulsar"]; got != 1 {
		t.Fatalf("ByToken[pulsar] 期望 1，实得 %d（defaultConfig().Tokens 只接了 starrocks、漏了 pulsar？ByToken=%v）",
			got, rep.ByToken)
	}
}

// TestScopeFilesByDirCountsPerStartIndependently 钉住 ScopeFilesByDir 的计数口径。
//
// 失败方式（评审点）：若用「全局去重后 len(files) 的增量」计数，重叠扫描面的第二个起点
// 会算出 0 —— 它的文件早被外层起点计入全局集合 —— 于是被误判成「目录空壳」，
// 干净仓库凭空 ERROR。本用例用**嵌套登记**（internal/core 与 internal/core/sub）
// 造出重叠扫描面，断言两侧计数各自独立、且不产生空壳。
func TestScopeFilesByDirCountsPerStartIndependently(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/core/a.go", cleanGoBody)
	writeFixture(t, root, "internal/core/sub/child.go", "package sub\n\nfunc Child() {}\n")

	cfg := fixtureConfig("internal/core", "internal/core/sub")
	res := scanFixture(t, root, cfg)
	if got := res.FilesByDir["internal/core"]; got != 2 {
		t.Fatalf("internal/core 应计入自身 1 个 + 子目录 1 个 = 2，实得 %d", got)
	}
	if got := res.FilesByDir["internal/core/sub"]; got != 1 {
		t.Fatalf("internal/core/sub 应独立计入 1 个（不是「全局新增 0」），实得 %d\n"+
			"得 0 ⇒ 用了全局去重增量计数 ⇒ 该目录会被误判成空壳、干净仓库凭空 ERROR", got)
	}
	if len(res.EmptyCoreDirs) != 0 {
		t.Fatalf("嵌套登记不应产生空壳目录，实得 %v", res.EmptyCoreDirs)
	}
	if res.FilesScanned != 2 {
		t.Fatalf("全局去重后应扫 2 个文件，实得 %d", res.FilesScanned)
	}

	// 判定层面：干净 + 无空壳 + 口径自洽 ⇒ PASS。
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v（errors=%v）", err, rep.Errors)
	}
	if rep.Status != statusPass {
		t.Fatalf("期望 PASS，实得 %s（%d 违规 / %d 边）",
			rep.Status, rep.ViolationTotal, len(rep.DependencyEdges.Current))
	}
}

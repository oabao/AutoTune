package corehygiene

// 本文件是守卫自己的变异测试（docs/governance/p7a-design.md §7 的 MN01–MN15 + MN-exempt
// + MN-self + MN-frozen）。每一条都对应一种「守卫看起来在守、其实漏了」的失败方式：
//
//	MN01 只扫标识符 ⇒ 144 条 C3 全部隐形
//	MN02 漏 *ast.BasicLit ⇒ positioning §10.2 点名的 "starrocks-be" 那行检查等于没写
//	MN03 只扫引用不扫声明 ⇒ 接口名/类型名/字段名全部漏
//	MN04 判定退化成「总数 ≤ 基线」⇒ 删旧增新永远合法（codex Q2 的一号绕过）
//	MN05 按文件白名单判定 ⇒ 新增文件被静默放过
//	MN06 只查文本不查依赖边 ⇒ 零文本违规的耦合全部隐形
//	MN07 空扫描当 PASS ⇒ 改错 root / 删目录就全绿（最致命的假绿）
//	MN08 缺基线当「无违规可对照」
//	MN09 偷偷删掉一个 Core 目录来变绿
//	MN10 反向：行号混进指纹 ⇒ 每次无关提交假红 ⇒ 逼人无脑 regenerate
//	MN11 用 set 而不是 multiset ⇒ 复制一条违规静默通过
//	MN12 按 CommentGroup 判断 ⇒ 4 行文档组算 1 条且不可定位
//	MN13 只查直接 import ⇒ 中性包装包形成的传递依赖隐形
//	MN14 指纹不含 text ⇒ 改措辞就能绕过
//	MN15 行号 / via 文件进基线 ⇒ 每次 P1 提交都是无意义 diff
//
// 所有 fixture 都造在 t.TempDir() 里：仓库里不允许出现违规样本，否则基线与测试互相污染。

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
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
func fixtureConfig(packages ...string) scanConfig {
	return scanConfig{
		Packages:   packages,
		FlatDirs:   nil,
		Tokens:     append([]string(nil), productTokens...),
		ExemptDirs: append([]string(nil), exemptDirs...),
	}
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

// baselineFromScan 用**当前 fixture 状态**生成基线并落盘（测试侧的写盘入口）。
//
// 生产代码里没有导出任何写入 API：写盘只发生在 _test.go，天然共享包内函数，
// 不会出现「无消费者的导出函数」。
func baselineFromScan(t *testing.T, root string, cfg scanConfig) Baseline {
	t.Helper()
	res, err := scan(root, cfg)
	if err != nil {
		t.Fatalf("扫描 fixture 失败: %v", err)
	}
	edges, err := scanDeps(root, cfg)
	if err != nil {
		t.Fatalf("扫描 fixture 依赖边失败: %v", err)
	}
	b := Baseline{
		SchemaVersion:   baselineSchemaVersion,
		CoreDirDigest:   coreDirDigest(cfg.Packages, cfg.FlatDirs),
		GeneratedAt:     time.Now().UTC().Format(time.RFC3339),
		FilesScanned:    res.FilesScanned,
		Violations:      res.Violations,
		DependencyEdges: edges,
	}
	if err := writeBaseline(root, b); err != nil {
		t.Fatalf("写 fixture 基线失败: %v", err)
	}
	return b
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
func TestSameCountCoreHygieneSwapIsRejected(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/f.go", `package core

type StarRocksBar struct{}
`)
	baselineFromScan(t, root, cfg) // 基线承认 StarRocksBar

	writeFixture(t, root, "internal/core/f.go", `package core

type StarRocksBaz struct{}
`)

	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error（应 PASS/FAIL）：%v", err)
	}
	if len(rep.Added) != 1 || len(rep.Removed) != 1 {
		t.Fatalf("期望 added=1 removed=1（MN04），实得 added=%d removed=%d\n"+
			"若两者都为 0 ⇒ 判定退化成了「总数 ≤ 基线」", len(rep.Added), len(rep.Removed))
	}
	if rep.Status != statusFail {
		t.Fatalf("期望 status=FAIL，实得 %s", rep.Status)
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
	baselineFromScan(t, root, cfg)

	writeFixture(t, root, "internal/core/a.go", `package core

// StarRocks 是分析型数据库
func A() {}
`)
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if len(rep.Added) != 1 || len(rep.Removed) != 1 || rep.Status != statusFail {
		t.Fatalf("期望 added=1 removed=1 status=FAIL（MN14），实得 added=%d removed=%d status=%s\n"+
			"若变绿 ⇒ 指纹里没把 text 计入，「改写一下」就能绕过", len(rep.Added), len(rep.Removed), rep.Status)
	}
}

// ---- MN05：新增文件必须被拒 ----

// TestNewFileCoreHygieneIsRejected 是 MN05：基线没覆盖的新文件带违规 ⇒ FAIL。
func TestNewFileCoreHygieneIsRejected(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", `package core

type StarRocksA struct{}
`)
	baselineFromScan(t, root, cfg)

	writeFixture(t, root, "internal/core/b.go", `package core

type PulsarB struct{}
`)
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if len(rep.Added) == 0 {
		t.Fatalf("期望 added 非空（MN05），实得 0\n" +
			"若为 0 ⇒ 判定按「文件白名单」而不是逐项身份，新增文件被静默放过")
	}
	if rep.Added[0].Path != "internal/core/b.go" {
		t.Fatalf("期望新增项指向 internal/core/b.go，实得 %s", rep.Added[0].Path)
	}
	if rep.Status != statusFail {
		t.Fatalf("期望 status=FAIL，实得 %s", rep.Status)
	}
}

// ---- MN06 / MN13：依赖边 ----

// TestBootstrapCoreHygieneDependencyIsRejected 是 MN06：bootstrap 自身豁免 ≠ Core 可依赖它。
func TestBootstrapCoreHygieneDependencyIsRejected(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/pkgx")
	writeFixture(t, root, "internal/pkgx/a.go", `package pkgx

func A() {}
`)
	baselineFromScan(t, root, cfg)

	writeFixture(t, root, "internal/pkgx/a.go", `package pkgx

import _ "rsi-platform/internal/adapter/bootstrap"

func A() {}
`)
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if len(rep.DependencyEdges.Added) == 0 {
		t.Fatalf("期望 dependency_edges.added 非空（MN06），实得 0\n" +
			"只查文本不查依赖边时，零文本违规的耦合会全部隐形")
	}
	edge := rep.DependencyEdges.Added[0]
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
	baselineFromScan(t, root, cfg)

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
	if len(rep.DependencyEdges.Added) != 1 {
		t.Fatalf("期望恰 1 条新增边（MN13），实得 %d 条：%+v", len(rep.DependencyEdges.Added), rep.DependencyEdges.Added)
	}
	edge := rep.DependencyEdges.Added[0]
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

// TestMissingBaselineCoreHygieneIsNotPass 是 MN08：缺基线不得当作「无违规可对照」。
func TestMissingBaselineCoreHygieneIsNotPass(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", `package core

func A() {}
`)
	// 故意不生成基线。
	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrBaselineMissing) {
		t.Fatalf("期望 ErrBaselineMissing（MN08），实得 err=%v", err)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s", rep.Status)
	}
	if rep.BaselinePresent {
		t.Fatalf("基线没读到，BaselinePresent 不应为 true")
	}
}

// TestDigestMismatchCoreHygieneIsNotPass 是 MN09：口径漂移必须是 ERROR。
func TestDigestMismatchCoreHygieneIsNotPass(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", `package core

func A() {}
`)
	b := baselineFromScan(t, root, cfg)
	b.CoreDirDigest = "0000000000000000" // 任意别的值
	if err := writeBaseline(root, b); err != nil {
		t.Fatalf("改写基线失败: %v", err)
	}

	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrDirDigestMismatch) {
		t.Fatalf("期望 ErrDirDigestMismatch（MN09），实得 err=%v", err)
	}
	if rep.Status != statusError {
		t.Fatalf("期望 status=ERROR，实得 %s\n口径漂移必须可见，否则删掉一个 Core 目录就能变绿", rep.Status)
	}
}

// ---- MN10：反向用例，行号漂移必须仍然 PASS ----

// TestFingerprintIgnoresCoreHygieneLineDrift 是 MN10（反向：必须绿）。
//
// 用**注入违规的合成内容**做 fixture（不修改仓库里的文件）：只插入 20 个空行，
// 指纹必须逐字节不变、判定必须仍然 PASS。
//
// ★ fixture 的两次换代，都是「前置断言显式报错」逼出来的，不是沉默跳过：
//
//	P1a：原 fixture 源 controlplane/component.go 被 P1a 清零 ⇒ 换成 controlplane/programs.go
//	     （同包、同属当时范围、仍含违规）。当时就写明：「若哪天连它也清零了……
//	     那时应把 fixture 指向任意仍含违规的真实 Core 文件，或改成注入违规的合成内容」。
//	P1b：programs.go 也被清零（本批目标）。于是按那句话的后半句执行 ——
//	     **换成合成内容**，而不是再挑一个「暂时还没被清」的真实文件：
//	     挑真实文件会把本变异偷偷绑到别的批次的进度上（P1c–P1f 每清一批就再红一次），
//	     而本变异要测的是「行号不进指纹」，它只需要「一份能被扫出违规的 Go 源码」。
//
// 断言与变异逻辑一字未改；下面的前置断言仍然保留 —— 它守的是「fixture 真的含违规，
// 否则本变异测不到东西」，换成合成内容后这条守卫反而更强（内容就在本文件里，
// 谁把它改成合规内容，立刻红）。
func TestFingerprintIgnoresCoreHygieneLineDrift(t *testing.T) {
	// 合成 fixture：必须含至少一条**当前口径**下的违规（一个产品 token 的字符串字面量）。
	// 保持最小：一个 package 声明 + 一条含 token 的常量，避免与其它变异用例的期望耦合。
	blob := []byte("package core\n\n// 合成 fixture（P1b）：用于「行号不进指纹」的反向变异。\nconst violationFixtureToken = \"starrocks\"\n")

	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/component.go", string(blob))
	before := scanFixture(t, root, cfg)
	if len(before.Violations) == 0 {
		t.Fatalf("fixture 里的内容应当含违规（否则本变异测不到东西）—— 检查 violationFixtureToken 是否还是产品 token")
	}
	baselineFromScan(t, root, cfg)

	// 顶部插入 20 个空行：不改任何内容，只改行号。
	writeFixture(t, root, "internal/core/component.go", strings.Repeat("\n", 20)+string(blob))

	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("插入空行后判定不应返回 error: %v", err)
	}
	if rep.Status != statusPass {
		t.Fatalf("期望 status=PASS（MN10 反向），实得 %s：added=%d removed=%d\n"+
			"若变红 ⇒ 行号混进了指纹，每次无关提交都会假红，最终逼人无脑 regenerate",
			rep.Status, len(rep.Added), len(rep.Removed))
	}
	if !reflect.DeepEqual(sortedFingerprints(before.Violations), sortedFingerprints(rep.Violations)) {
		t.Fatalf("插入空行后指纹集合发生了变化：行号绝不能进指纹")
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

// ---- MN11：多重集，不是集合 ----

// TestDuplicateWithinCoreHygieneAnchorCounts 是 MN11：同一 anchor 内复制一份违规 ⇒ FAIL。
func TestDuplicateWithinCoreHygieneAnchorCounts(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", `package core

func F() {
	// StarRocks 是数据库
}
`)
	baselineFromScan(t, root, cfg)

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
	if len(rep.Added) == 0 {
		t.Fatalf("期望 added 非空（MN11），实得 0\n" +
			"用 set 而不是 multiset 时，复制一份违规不改变集合 ⇒ 静默通过")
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

// ---- MN15：基线不得含易漂移字段 ----

// TestBaselineHasNoCoreHygieneVolatileFields 是 MN15：基线里不许出现 line / via_files。
func TestBaselineHasNoCoreHygieneVolatileFields(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core", "internal/pkgx")
	writeFixture(t, root, "internal/core/a.go", `package core

// StarRocks 是数据库
func A() {}
`)
	writeFixture(t, root, "internal/pkgx/x.go", `package pkgx

import _ "rsi-platform/internal/adapter/bootstrap"

func X() {}
`)
	b := baselineFromScan(t, root, cfg)
	if len(b.Violations) == 0 || len(b.DependencyEdges) == 0 {
		t.Fatalf("fixture 必须同时含违规与依赖边，否则本变异测不到两条路径")
	}

	blob, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(BaselinePath)))
	if err != nil {
		t.Fatalf("读取基线失败: %v", err)
	}
	text := string(blob)
	if strings.Contains(text, `"line":`) {
		t.Fatalf("基线里出现了 line 字段（MN15）\n行号会漂移 ⇒ 每次 P1 提交都产生无意义 diff ⇒ 逼人无脑 regenerate")
	}
	if strings.Contains(text, "via_files") {
		t.Fatalf("基线里出现了 via_files 字段（MN15）")
	}

	var decoded map[string]interface{}
	if err := json.Unmarshal(blob, &decoded); err != nil {
		t.Fatalf("基线不是合法 JSON: %v", err)
	}
	if v, _ := decoded["schema_version"].(float64); int(v) != baselineSchemaVersion {
		t.Fatalf("基线 schema_version=%v，期望 %d", decoded["schema_version"], baselineSchemaVersion)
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
// 扫到自己 ⇒ 词表命中自己 ⇒ 基线与自身循环依赖，永远无法收敛。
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
			"Status", "Root", "BaselinePath", "BaselinePresent", "BaselineSchemaVersion",
			"BaselineGeneratedAt", "BaselineViolationTotal", "BaselineEdgeTotal",
			"CoreDirDigest", "FilesScanned", "DurationMS", "ViolationTotal",
			"ByClass", "ByToken", "ByPackage", "Violations", "Added", "Removed",
			"DependencyEdges", "Errors",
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
			"Current", "Added", "Removed",
		}},
		{"Baseline", reflect.TypeOf(Baseline{}), []string{
			"SchemaVersion", "CoreDirDigest", "GeneratedAt", "FilesScanned",
			"Violations", "DependencyEdges",
		}},
	}

	source := readPackageSources(t, "check.go", "baseline.go")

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

// TestScanCoreHygieneSortsOutput 验证输出顺序确定（基线与面板 diff 才能稳定）。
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

// ---- MN18：anchor 必须是 spec 级，不是 GenDecl 块级（反向：必须绿） ----

// TestAnchorCoreHygieneIsSpecLevelNotBlockLevel 是 MN18（反向用例：插入后必须仍然绿）。
//
// 失败方式：若 anchor 只到 GenDecl（= 块首 spec 名），在块首插入 `Z = 0` 会让块内所有违规的
// anchor 一起从 `B` 变成 `Z` ⇒ 同时「删旧 + 增新」⇒ 凭空假红 ⇒ 有人去 regenerate 基线。
// 实测 Core 里有 5 个这类多 spec 块（skip_cause.go 一个块就有 138 个 spec、内含 3 条违规）。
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
	baselineFromScan(t, root, cfg)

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
			"anchor 退化成了 GenDecl 级 —— 块首加一个常量就让块内所有违规「删旧增新」",
			sortedFingerprints(before.Violations), sortedFingerprints(after.Violations))
	}

	// 判定层面必须仍然 PASS（基线是插入前生成的）。
	rep, err := checkWith(root, cfg)
	if err != nil {
		t.Fatalf("判定不应返回 error: %v", err)
	}
	if rep.Status != statusPass {
		t.Fatalf("期望 PASS（MN18 反向），实得 %s：added=%d removed=%d",
			rep.Status, len(rep.Added), len(rep.Removed))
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
	baselineFromScan(t, root, cfg)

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

	// 反向：块首插入一个 spec，指纹必须不变。
	baselineFromScan(t, root, cfg)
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

// ---- 前端六态判定（§6.3.1）所依赖的**后端不变量** ----

// TestVerdictCoreHygieneContractForFrontend 把「前端 decideVerdict 依赖的后端承诺」变成断言。
//
// 为什么放在后端：§6.3.1 的六态里有两档是**矛盾兜底**（`INVALID`：PASS 却有增量、
// FAIL 却无增量）。这两档只该在「后端违反自己承诺」时出现 —— 如果它们真的亮了，前端会渲染
// 红色「无效：状态与增量矛盾」，那时最该被查的是后端而不是 UI。所以这里把四条承诺钉死：
//
//	P① ViolationTotal == len(Violations)（不截断、不分页）
//	P② status==PASS ⇒ added / removed（含依赖边）+ errors 全空
//	P③ status==FAIL ⇒ added 或 removed（含依赖边）至少一侧非空  ⇒ 永不落到 INVALID
//	P④ status==ERROR ⇒ errors 非空，且状态不是 PASS/FAIL
//	P⑤ err==nil ⇒ status ∈ {PASS, FAIL} 且 files_scanned > 0（「0 文件 + 通过」必须不可能）
//
// 四档真实场景各跑一遍：绿（零违规）、青（基线内）、红（新增）、橙（待扣）、灰红（无法判定）。
func TestVerdictCoreHygieneContractForFrontend(t *testing.T) {
	// ① 绿档：PASS 且零违规（唯一允许绿色的状态）。
	t.Run("PASS+0条", func(t *testing.T) {
		root := t.TempDir()
		cfg := fixtureConfig("internal/core")
		writeFixture(t, root, "internal/core/a.go", "package core\n\nfunc A() {}\n")
		baselineFromScan(t, root, cfg)
		rep, err := checkWith(root, cfg)
		if err != nil {
			t.Fatalf("判定不应返回 error: %v", err)
		}
		assertFrontendInvariants(t, rep, err)
		if rep.Status != statusPass || rep.ViolationTotal != 0 {
			t.Fatalf("期望 PASS + 0 条（绿色档），实得 %s + %d 条", rep.Status, rep.ViolationTotal)
		}
	})

	// ② 青档：PASS 但存量 > 0（P1 迁移期的正常状态，绝不允许变绿）。
	t.Run("BASELINE_OK", func(t *testing.T) {
		root := t.TempDir()
		cfg := fixtureConfig("internal/core")
		writeFixture(t, root, "internal/core/a.go", `package core

// StarRocks 是数据库
func A() {}
`)
		baselineFromScan(t, root, cfg)
		rep, err := checkWith(root, cfg)
		if err != nil {
			t.Fatalf("判定不应返回 error: %v", err)
		}
		assertFrontendInvariants(t, rep, err)
		if rep.Status != statusPass || rep.ViolationTotal == 0 {
			t.Fatalf("期望 PASS + 存量>0（青档），实得 %s + %d 条", rep.Status, rep.ViolationTotal)
		}
	})

	// ③ 红档：新增债。
	t.Run("FAIL_ADDED", func(t *testing.T) {
		root := t.TempDir()
		cfg := fixtureConfig("internal/core")
		writeFixture(t, root, "internal/core/a.go", "package core\n\nfunc A() {}\n")
		baselineFromScan(t, root, cfg)
		writeFixture(t, root, "internal/core/b.go", `package core

type PulsarB struct{}
`)
		rep, err := checkWith(root, cfg)
		if err != nil {
			t.Fatalf("判定不应返回 error: %v", err)
		}
		assertFrontendInvariants(t, rep, err)
		if rep.Status != statusFail || len(rep.Added) == 0 {
			t.Fatalf("期望 FAIL + added 非空（红档），实得 %s + added=%d", rep.Status, len(rep.Added))
		}
	})

	// ④ 橙档：只消除了、基线没扣账。
	t.Run("FAIL_PENDING", func(t *testing.T) {
		root := t.TempDir()
		cfg := fixtureConfig("internal/core")
		writeFixture(t, root, "internal/core/a.go", `package core

// StarRocks 是数据库
func A() {}
`)
		baselineFromScan(t, root, cfg)
		writeFixture(t, root, "internal/core/a.go", "package core\n\nfunc A() {}\n")
		rep, err := checkWith(root, cfg)
		if err != nil {
			t.Fatalf("判定不应返回 error: %v", err)
		}
		assertFrontendInvariants(t, rep, err)
		if rep.Status != statusFail || len(rep.Added) != 0 || len(rep.Removed) == 0 {
			t.Fatalf("期望 FAIL + added=0 + removed>0（橙档），实得 %s + added=%d removed=%d",
				rep.Status, len(rep.Added), len(rep.Removed))
		}
	})

	// ⑤ 灰红档：无法判定。
	t.Run("UNKNOWN", func(t *testing.T) {
		root := t.TempDir()
		cfg := fixtureConfig("internal/core")
		writeFixture(t, root, "internal/core/a.go", "package core\n\nfunc A() {}\n")
		// 故意不生成基线。
		rep, err := checkWith(root, cfg)
		if !errors.Is(err, ErrBaselineMissing) {
			t.Fatalf("期望 ErrBaselineMissing，实得 %v", err)
		}
		assertFrontendInvariants(t, rep, err)
		if rep.Status != statusError || len(rep.Errors) == 0 {
			t.Fatalf("期望 ERROR + errors 非空（灰红档），实得 %s + errors=%d", rep.Status, len(rep.Errors))
		}
	})
}

// assertFrontendInvariants 断言 §6.3.1 六态判定所依赖的五条后端承诺（P①–P⑤）。
//
// 消费点：TestVerdictCoreHygieneContractForFrontend；web/src/pages/governance/CoreHygienePage.tsx 的 decideVerdict。
func assertFrontendInvariants(t *testing.T, rep Report, err error) {
	t.Helper()

	// P⑤ 成功返回的前提：err==nil ⇒ 只可能是 PASS/FAIL，且一定扫到了文件。
	//
	// 为什么单列一条：`0 文件 + PASS` 是这个守卫**最坏的可能输出** —— 删掉目录 / 传错 root
	// 就能造成，而且看起来完美。它现在被 ErrNoCoreFiles 间接挡住，但没有任何断言咬住
	// 「err==nil 时 FilesScanned 必 >0」。P①–P④ 都是字段之间的一致性，P⑤ 是唯一一条
	// 「成功」本身的前提，防的是有人给 Check 加一条 early-return。
	if err == nil {
		if rep.Status != statusPass && rep.Status != statusFail {
			t.Fatalf("P⑤ 破了：err==nil 但 status=%s（成功返回只允许 PASS/FAIL）", rep.Status)
		}
		if rep.FilesScanned <= 0 {
			t.Fatalf("P⑤ 破了：err==nil 但 files_scanned=%d —— 0 文件却给出了判定，这是最坏的假通过", rep.FilesScanned)
		}
	}

	// P① 不截断、不分页。
	if rep.ViolationTotal != len(rep.Violations) {
		t.Fatalf("P① 破了：violation_total=%d 但 violations 有 %d 条（分页/截断会让前端的兜底断言失效）",
			rep.ViolationTotal, len(rep.Violations))
	}

	edgeAdded := len(rep.DependencyEdges.Added)
	edgeRemoved := len(rep.DependencyEdges.Removed)

	switch rep.Status {
	case statusPass:
		// P② PASS ⇒ 增量与 errors 全空（否则前端会判 INVALID 红）。
		if len(rep.Added) != 0 || len(rep.Removed) != 0 || edgeAdded != 0 || edgeRemoved != 0 || len(rep.Errors) != 0 {
			t.Fatalf("P② 破了：PASS 但 added=%d removed=%d edgeAdded=%d edgeRemoved=%d errors=%d",
				len(rep.Added), len(rep.Removed), edgeAdded, edgeRemoved, len(rep.Errors))
		}
	case statusFail:
		// P③ FAIL ⇒ 至少一侧增量非空（均为空则前端会判 INVALID 红）。
		if len(rep.Added)+len(rep.Removed)+edgeAdded+edgeRemoved == 0 {
			t.Fatalf("P③ 破了：FAIL 但 added/removed/边增量全空 —— 前端会渲染「无效：状态与增量矛盾」")
		}
	case statusError:
		// P④ ERROR ⇒ errors 非空（前端的「无法判定」必须有原因可列）。
		if len(rep.Errors) == 0 {
			t.Fatalf("P④ 破了：ERROR 但 errors 为空，前端只能显示一句没有信息量的「无法判定」")
		}
	default:
		t.Fatalf("出现了三态之外的 status=%q —— 前端六态判定的 ⑥ 分支会兜底成 UNKNOWN", rep.Status)
	}

	// P⑤ err==nil ⇒ 判定真的完成了：Status ∈ {PASS, FAIL} 且 files_scanned > 0。
	//
	// 为什么要单列这一条：「0 文件 + PASS」是这个守卫**最坏的可能输出** —— 传错 root、
	// 把某个 Core 目录清空、或扫描器枚举逻辑坏掉，都会让「违规 0 条」看起来完美通过。
	// 前端的 decideVerdict 只看 status/added/removed/errors，看不到 files_scanned，
	// 所以这条不变量只能由后端钉住；它一旦破了，面板会显示一片绿，而没有任何人会发现。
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
// 这些不是「算出来是多少」的断言（那是基线的活），而是**语义性质**：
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

// ---- §7.1 补充覆盖：8 个 sentinel 各自的 fixture ----

// TestCoreHygieneSentinelCoverage 为 8 条「无法判定」返回路径各造一个 fixture。
//
// 为什么必须有它（架构师在 P7a 验收时指出的覆盖洞）：8 个 sentinel 里有 5 个
// **没有任何 errors.Is 消费点** —— ErrRootMissing / ErrCoreDirMissing / ErrScanIOFailed /
// ErrParseFailed / ErrBaselineInvalid。只声明 sentinel 不等于那 8 条路径被证过，
// 那只是「照读代码想象出来的覆盖面」。其中 ErrCoreDirMissing 最危险：
// 它是「删掉一个 Core 目录就能悄悄缩小扫描面」的唯一防线。
//
// 每行断言同一个三元组：errors.Is(err, want) && Status=="ERROR" && len(Errors)>0。
// 缺 Errors 的检查会让「无法判定」退化成一句没有信息量的红灯（§6.3 UI 约束）。
func TestCoreHygieneSentinelCoverage(t *testing.T) {
	cleanCore := "package core\n\nfunc A() {}\n"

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
			name: "ErrCoreDirMissing_少了一个登记的 Core 目录",
			want: ErrCoreDirMissing,
			setup: func(t *testing.T) (string, scanConfig) {
				root := t.TempDir()
				// 口径登记两个 Core 目录，但只造一个：删目录不能变绿。
				cfg := fixtureConfig("internal/core", "internal/optimizer")
				writeFixture(t, root, "internal/core/a.go", cleanCore)
				return root, cfg
			},
		},
		{
			name: "ErrNoCoreFiles_核心目录存在但零个 go 文件",
			want: ErrNoCoreFiles,
			setup: func(t *testing.T) (string, scanConfig) {
				root := t.TempDir()
				if err := os.MkdirAll(filepath.Join(root, "internal", "core"), 0o755); err != nil {
					t.Fatalf("建目录失败: %v", err)
				}
				return root, fixtureConfig("internal/core")
			},
		},
		{
			// ★ 这条刻意**不**用「权限 000 目录」造 I/O 失败：以 root 跑测试时权限位不生效，
			// 那条 fixture 只能 t.Skip —— 而「覆盖被静默跳过」正是本测试要防的病本身。
			// 改成确定性路线：非 Core 包的 import 段解析失败 ⇒ 依赖图无法证明它干净 ⇒ fail closed。
			name: "ErrScanIOFailed_非 Core 包解析失败，依赖图无法证明干净",
			want: ErrScanIOFailed,
			setup: func(t *testing.T) (string, scanConfig) {
				root := t.TempDir()
				cfg := fixtureConfig("internal/core")
				writeFixture(t, root, "internal/core/a.go", cleanCore)
				// scanDeps 在基线校验**之后**才跑，所以先让基线成立。
				baselineFromScan(t, root, cfg)
				// internal/notcore 不在 Core 列表里（文本扫描看不见它），但 §4 的依赖图要
				// 证明它没有禁止依赖 —— 解析不了就必须 fail closed，不许当成「它不存在」。
				writeFixture(t, root, "internal/notcore/bad.go", "package notcore\n\nimport \"unclosed\n")
				return root, cfg
			},
		},
		{
			name: "ErrParseFailed_语法错误的 go 文件",
			want: ErrParseFailed,
			setup: func(t *testing.T) (string, scanConfig) {
				root := t.TempDir()
				writeFixture(t, root, "internal/core/broken.go", "package core\n\nfunc Broken( {\n")
				return root, fixtureConfig("internal/core")
			},
		},
		{
			name: "ErrBaselineMissing_没有基线文件",
			want: ErrBaselineMissing,
			setup: func(t *testing.T) (string, scanConfig) {
				root := t.TempDir()
				writeFixture(t, root, "internal/core/a.go", cleanCore)
				return root, fixtureConfig("internal/core")
			},
		},
		{
			name: "ErrBaselineInvalid_schema 版本不认识",
			want: ErrBaselineInvalid,
			setup: func(t *testing.T) (string, scanConfig) {
				root := t.TempDir()
				writeFixture(t, root, "internal/core/a.go", cleanCore)
				// 直接写裸 JSON：writeBaseline 会强制归一化 schema，造不出坏基线。
				writeFixture(t, root, BaselinePath, `{"schema_version": 99}`)
				return root, fixtureConfig("internal/core")
			},
		},
		{
			name: "ErrDirDigestMismatch_口径指纹被改",
			want: ErrDirDigestMismatch,
			setup: func(t *testing.T) (string, scanConfig) {
				root := t.TempDir()
				cfg := fixtureConfig("internal/core")
				writeFixture(t, root, "internal/core/a.go", cleanCore)
				b := baselineFromScan(t, root, cfg)
				b.CoreDirDigest = "0000000000000000"
				if err := writeBaseline(root, b); err != nil {
					t.Fatalf("改写基线失败: %v", err)
				}
				return root, cfg
			},
		},
	}

	// 断言「表里恰好覆盖了全部 8 个 sentinel」—— 少写一行就红，不靠人记得。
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
				t.Fatalf("期望 Errors 非空：原因列不出来，面板就退化成只报红不报因的红灯")
			}
		})
		seen[tc.want] = true
	}

	all := []error{
		ErrRootMissing, ErrCoreDirMissing, ErrNoCoreFiles, ErrScanIOFailed,
		ErrParseFailed, ErrBaselineMissing, ErrBaselineInvalid, ErrDirDigestMismatch,
	}
	for _, want := range all {
		if !seen[want] {
			t.Fatalf("sentinel %v 没有任何 fixture（8 条「无法判定」路径必须逐条证过）", want)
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
// 场景刻意造成**最难分辨**的一种：基线合法、digest 匹配、基线里本来就是 0 条违规，
// 之后把 Core 目录里的 .go 全删掉。此时扫描结果「0 违规」在数据上完全正确、
// 基线也完全匹配 —— 唯一能识别出「这次判定毫无意义」的证据就是 files_scanned == 0。
// 若这条防线被去掉，报告会是一个完美的 PASS（前端一片绿），而实际什么都没扫。
func TestCoreHygieneZeroFileScanNeverPasses(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", "package core\n\nfunc A() {}\n")
	baselineFromScan(t, root, cfg) // 基线：files_scanned=1、0 条违规、digest 匹配

	if err := os.Remove(filepath.Join(root, "internal", "core", "a.go")); err != nil {
		t.Fatalf("删 fixture 文件失败: %v", err)
	}

	rep, err := checkWith(root, cfg)
	if !errors.Is(err, ErrNoCoreFiles) {
		t.Fatalf("期望 ErrNoCoreFiles，实得 err=%v（status=%s）—— 0 文件绝不能是「干净」", err, rep.Status)
	}
	if rep.Status == statusPass {
		t.Fatalf("0 文件竟然被判成 PASS：这是守卫最坏的可能输出（基线合法 + digest 匹配都救不了它）")
	}
	if rep.FilesScanned != 0 {
		t.Fatalf("期望 files_scanned=0（它是「判定无效」的证据），实得 %d", rep.FilesScanned)
	}
}

// TestCoreHygieneBaselineGatePrecedesDepScan 钉住「基线校验先于依赖边扫描」这个**顺序**。
//
// 为什么需要它：前端用「`dependency_edges.current` 为空 ⇒ 依赖边没扫」反推 UI（§6.3.2），
// 这个代理成立的前提就是 `checkWith` 里 `LoadBaseline` 在 `scanDeps` 之前。顺序本身
// 没有任何断言保护 —— 谁把 `scanDeps` 提前（「早点报依赖问题」是个很自然的念头），
// 代理立刻失效，而且不会有任何红。
//
// ★ 按 §7.2 的教训构造输入：fixture 里**真的有一条禁止依赖边**（import bootstrap）。
// 否则「0 条」既可以解释成「没扫」，也可以解释成「确实没有禁止依赖」——
// 那这条断言就退化成了上一轮那种「看起来会红其实不会」的空断言。
func TestCoreHygieneBaselineGatePrecedesDepScan(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig("internal/core")
	writeFixture(t, root, "internal/core/a.go", `package core

import _ "rsi-platform/internal/adapter/bootstrap"

func A() {}
`)

	rep, err := checkWith(root, cfg) // 没有基线
	if !errors.Is(err, ErrBaselineMissing) {
		t.Fatalf("期望 ErrBaselineMissing，实得 %v", err)
	}
	if n := len(rep.DependencyEdges.Current); n != 0 {
		t.Fatalf("基线缺失时依赖边却已扫出 %d 条：`checkWith` 的顺序变了（scanDeps 跑到了 LoadBaseline 之前）。\n"+
			"后果：前端用「依赖边为空」反推「这一项没扫」的代理会失效（§6.3.2）。\n"+
			"若这个提前是有意的，必须同时给 Report 加 `dependency_edges.scanned` 字段并同步前端，不要只改顺序", n)
	}
}

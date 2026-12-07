package corehygiene

// 本文件是基线的**唯一写盘入口**（docs/governance/p7a-design.md §3.5）。
//
// 为什么放在 _test.go 而不是 cmd/：多一个二进制就多一条构建/发布路径（Makefile 要加 target、
// bin/ 要加产物），而这个操作频率是「每个 P1 PR 一次」。放测试里零新增发布面，且天然共享
// 包内函数 —— 不用导出任何写入 API，也就不会出现「无消费者的导出函数」。
//
// 用法（P1 每批都走这条）：
//
//	# 1) 改完代码跑守卫 → 预期红
//	CGO_ENABLED=0 go test ./internal/governance/corehygiene ./tests -run CoreHygiene -v
//	# 2) 只有 removed（只做了删除/改名，没引入新身份）→ 收缩基线
//	RSI_COREHYGIENE_UPDATE=1 CGO_ENABLED=0 go test ./internal/governance/corehygiene \
//	  -run TestRegenerateBaselineShrinkOnly -v
//	# 3) 再跑一次 → 预期绿
//
// **只减不增**：任何 added 非空 ⇒ 直接 t.Fatal，一个字节都不写。新增身份永远要人改代码，
// 不许用 regenerate 洗掉 —— 那正是「基线是审批物，不是缓存」的落地点。

import (
	"errors"
	"os"
	"testing"
	"time"
)

// updateEnvVar 是基线更新开关的环境变量名。
//
// 消费点：TestRegenerateBaselineShrinkOnly（未设置则 Skip，避免普通 go test 改仓库文件）。
const updateEnvVar = "RSI_COREHYGIENE_UPDATE"

// TestRegenerateBaselineShrinkOnly 生成/收缩基线，规则见文件头注释。
func TestRegenerateBaselineShrinkOnly(t *testing.T) {
	if os.Getenv(updateEnvVar) != "1" {
		t.Skipf("设置 %s=1 才允许改基线（默认只读，避免普通 go test 改仓库文件）", updateEnvVar)
	}

	root := repoRoot(t)
	cfg := defaultConfig()

	res, err := scan(root, cfg)
	if err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	if res.FilesScanned == 0 {
		t.Fatalf("扫描到 0 个 .go 文件：拒绝写盘（空扫描不能当零违规）")
	}
	if len(res.MissingDirs) > 0 {
		t.Fatalf("Core 目录缺失：%v（拒绝写盘）", res.MissingDirs)
	}
	if len(res.ParseFailures) > 0 {
		t.Fatalf("解析失败 %d 个文件：%v（拒绝写盘）", len(res.ParseFailures), res.ParseFailures)
	}

	edges, err := scanDeps(root, cfg)
	if err != nil {
		t.Fatalf("依赖边扫描失败: %v", err)
	}

	next := Baseline{
		SchemaVersion:   baselineSchemaVersion,
		CoreDirDigest:   coreDirDigest(cfg.Packages, cfg.FlatDirs),
		GeneratedAt:     time.Now().UTC().Format(time.RFC3339),
		FilesScanned:    res.FilesScanned,
		Violations:      res.Violations,
		DependencyEdges: edges,
	}

	old, oldErr := LoadBaseline(root)
	if oldErr != nil && !errors.Is(oldErr, ErrBaselineMissing) {
		t.Fatalf("读现有基线失败: %v", oldErr)
	}
	firstRun := errors.Is(oldErr, ErrBaselineMissing)

	addedV, removedV := diffViolations(old.Violations, next.Violations)
	addedE, removedE := diffEdges(old.DependencyEdges, next.DependencyEdges)

	if firstRun {
		// 首次生成：只写「当前扫描结果」，不涉及任何历史额度。
		if err := writeBaseline(root, next); err != nil {
			t.Fatalf("写基线失败: %v", err)
		}
		t.Logf("基线首次生成：文件 %d，违规 %d，依赖边 %d（口径 %s）",
			next.FilesScanned, len(next.Violations), len(next.DependencyEdges), next.CoreDirDigest)
		return
	}

	// ★ 只减不增：新增身份必须人改代码，一个字节都不写。
	if len(addedV) > 0 || len(addedE) > 0 {
		for _, v := range addedV {
			t.Logf("新增违规：%s:%d %s/%s %s %q", v.Path, v.Line, v.Class, v.Token, v.AnchorKind, v.Text)
		}
		for _, e := range addedE {
			t.Logf("新增依赖边：%s → %s (%s)", e.From, e.To, e.Kind)
		}
		t.Fatalf("added 非空（违规 %d / 边 %d）：基线**只减不增**，拒绝写盘。\n"+
			"新增身份必须改代码，不许用 regenerate 洗掉 —— 否则基线就从审批物退化成了缓存",
			len(addedV), len(addedE))
	}

	if err := writeBaseline(root, next); err != nil {
		t.Fatalf("写基线失败: %v", err)
	}
	t.Logf("基线 %d → %d 条违规，%d → %d 条依赖边（文件 %d → %d，已消除项 %d / 边 %d）",
		len(old.Violations), len(next.Violations),
		len(old.DependencyEdges), len(next.DependencyEdges),
		old.FilesScanned, next.FilesScanned,
		len(removedV), len(removedE))

	// 写完立刻回读校验：基线必须能被判定链重新接受（否则 CI 下一步还是会红）。
	after, err := LoadBaseline(root)
	if err != nil {
		t.Fatalf("回读刚写的基线失败: %v", err)
	}
	if after.CoreDirDigest != next.CoreDirDigest {
		t.Fatalf("回读口径指纹不一致：%s != %s", after.CoreDirDigest, next.CoreDirDigest)
	}
	if len(after.Violations) != len(next.Violations) {
		t.Fatalf("回读违规条数不一致：%d != %d", len(after.Violations), len(next.Violations))
	}
}

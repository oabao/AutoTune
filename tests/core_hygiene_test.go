// Package e2e 提供跨模块的端到端集成测试。
//
// 本文件是 Core 卫生守卫的**仓库级门禁**（docs/governance/p7b-design.md §9）：
// 调用 internal/governance/corehygiene 的**同一个** Check，断言当前工作区满足
// **绝对零**：Core 产品名违规 0 条、Core 禁止依赖边 0 条。
//
// 为什么必须有这一条（而不是只跑包内测试）：包内测试全部用 t.TempDir() 造 fixture，
// 它们只能证明「扫描器逻辑正确」，不能证明「这个仓库现在是干净的」。
// 这条测试就是 CI 上的那个红/绿信号 —— 一旦出现违规或禁止依赖边，它立刻红。
package e2e

import (
	"strings"
	"testing"

	"rsi-platform/internal/governance/corehygiene"
)

// coreHygieneRepoRoot 是仓库根相对 tests/ 的位置（go test 的工作目录是包目录）。
const coreHygieneRepoRoot = ".."

// TestNoProductNamesInCoreHygiene 断言：Core 目录零产品名、Core 代码零禁止依赖边。
//
// 失败信息逐条打印违规与依赖边，让人不用翻文档就知道下一步该做什么。
// 没有「重生成」「豁免」这类出口：绝对零模式下唯一的修法是改代码。
func TestNoProductNamesInCoreHygiene(t *testing.T) {
	report, err := corehygiene.Check(coreHygieneRepoRoot)
	if err != nil {
		// 无法判定 ≠ 通过：缺目录 / 目录空壳 / 解析失败 / 0 文件 / 口径不符 / 依赖图扫不动。
		t.Fatalf("Core 卫生守卫无法判定（不是通过）：%v\n"+
			"errors：%s\n"+
			"复现：CGO_ENABLED=0 go test ./internal/governance/corehygiene -v",
			err, strings.Join(report.Errors, "；"))
	}

	if report.Status != "PASS" {
		for _, v := range report.Violations {
			t.Logf("产品名违规：%s:%d %s/%s %s %q", v.Path, v.Line, v.Class, v.Token, v.AnchorKind, v.Text)
		}
		for _, e := range report.DependencyEdges.Current {
			t.Logf("禁止依赖边：%s → %s (%s) %s", e.From, e.To, e.Kind, strings.Join(e.Chain, " > "))
		}
		t.Fatalf("Core 卫生判定 = %s（违规 %d 条 / 依赖边 %d 条），绝对零要求两者皆为 0\n"+
			"唯一修法是改代码：把产品名移出 Core，或把禁止依赖改成中性抽象",
			report.Status, report.ViolationTotal, len(report.DependencyEdges.Current))
	}

	// ★ 前端 INVALID 档的后端对应：PASS 必须真的意味着「违规 0 条 + 依赖边 0 条」。
	// 若 status=PASS 却带着明细，前端会渲染红色「无效：状态与数据矛盾」——
	// 这条断言让那种矛盾在 CI 上就红，而不是等人打开面板才发现。
	if report.ViolationTotal != 0 || len(report.DependencyEdges.Current) != 0 {
		t.Fatalf("status=PASS 但违规 %d 条 / 依赖边 %d 条：状态与数据自相矛盾（前端会判 INVALID）",
			report.ViolationTotal, len(report.DependencyEdges.Current))
	}

	if report.FilesScanned <= 0 {
		// 理论上 Check 已经拦住了，这里是第二道：磁盘上 0 个文件永远不是「干净」。
		t.Fatalf("扫描到 0 个文件，结论无效")
	}
}

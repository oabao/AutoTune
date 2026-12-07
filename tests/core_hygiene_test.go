// Package e2e 提供跨模块的端到端集成测试。
//
// 本文件是 P7a 的**仓库级守卫**（docs/governance/p7a-design.md §8 T04）：
// 调用 internal/governance/corehygiene 的**同一个** Check，断言当前工作区相对基线是绿的。
//
// 为什么必须有这一条（而不是只跑包内测试）：包内测试全部用 t.TempDir() 造 fixture，
// 它们只能证明「扫描器逻辑正确」，不能证明「这个仓库现在是干净的」。
// 这条测试就是 CI 上的那个红/绿信号 —— 违规新增时它会以 added 明细失败，
// 修掉后由 P1 那批的 shrink-only 更新把基线扣减、重新变绿。
package e2e

import (
	"strings"
	"testing"

	"rsi-platform/internal/governance/corehygiene"
)

// coreHygieneRepoRoot 是仓库根相对 tests/ 的位置（go test 的工作目录是包目录）。
const coreHygieneRepoRoot = ".."

// TestNoProductNamesInCoreHygiene 断言：Core 目录零产品名、Core 生产代码零禁止依赖边。
//
// 失败信息刻意打成「每条 added/removed 一行 + 可复制的复现命令」，
// 让人不用翻文档就知道下一步该做什么。
func TestNoProductNamesInCoreHygiene(t *testing.T) {
	report, err := corehygiene.Check(coreHygieneRepoRoot)
	if err != nil {
		// 无法判定 ≠ 通过：缺基线 / 缺目录 / 解析失败 / 0 文件都会走到这里。
		t.Fatalf("Core 卫生守卫无法判定（不是通过）：%v\n"+
			"errors：%s\n"+
			"复现：CGO_ENABLED=0 go test ./internal/governance/corehygiene -run CoreHygiene -v",
			err, strings.Join(report.Errors, "；"))
	}

	if report.Status != "PASS" {
		for _, v := range report.Added {
			t.Logf("新增违规：%s:%d %s/%s %s %q", v.Path, v.Line, v.Class, v.Token, v.AnchorKind, v.Text)
		}
		for _, v := range report.Removed {
			t.Logf("已消除但基线未扣除：%s %s/%s %s %q", v.Path, v.Class, v.Token, v.AnchorKind, v.Text)
		}
		for _, e := range report.DependencyEdges.Added {
			t.Logf("新增依赖边：%s → %s (%s) %s", e.From, e.To, e.Kind, strings.Join(e.Chain, " > "))
		}
		for _, e := range report.DependencyEdges.Removed {
			t.Logf("已消除但基线未扣除的依赖边：%s → %s (%s)", e.From, e.To, e.Kind)
		}
		t.Fatalf("Core 卫生判定 = %s（当前 %d 条违规 / 基线 %d 条；当前 %d 条依赖边 / 基线 %d 条）\n"+
			"新增身份**必须改代码**，不许 regenerate 基线；"+
			"只做了删除/改名时用：RSI_COREHYGIENE_UPDATE=1 go test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly -v",
			report.Status, report.ViolationTotal, report.BaselineViolationTotal,
			len(report.DependencyEdges.Current), report.BaselineEdgeTotal)
	}

	if report.FilesScanned <= 0 {
		// 理论上 Check 已经拦住了，这里是第二道：磁盘上 0 个文件永远不是「干净」。
		t.Fatalf("扫描到 0 个文件，结论无效")
	}
}

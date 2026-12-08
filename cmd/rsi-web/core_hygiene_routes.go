// Core 卫生守卫 HTTP API（docs/governance/p7b-design.md §4 Q6）。
//
// 路由（挂在 /api/v1 认证组下）：
//
//	GET /api/v1/governance/core-hygiene    扫描 Core 目录并判定（绝对零），返回完整判定报告
//
// 两个刻意的取舍：
//  1. **不缓存**。每次请求现扫（503 文件 <100ms）。面板的全部价值是「我刚改完，红没红」，
//     缓存会让它说谎。
//  2. **判定 FAIL 也回 200**（§5.3）：判定完成了，结论是「不通过」；只有「无法判定」
//     才是 500。把 FAIL 映射成 4xx 会让前端把「红」误当成「请求失败」。
package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/governance/corehygiene"
	"rsi-platform/internal/rbac"
)

// coreHygieneRootEnv 是扫描根的环境变量名（相对路径按进程工作目录解析）。
//
// 消费点：handleCoreHygiene；运维/测试用它把面板指向别的工作区。
const coreHygieneRootEnv = "RSI_CORE_HYGIENE_ROOT"

// coreHygieneCheck 是判定入口的间接层，测试可替换（避免在 cmd 测试里重造仓库目录树）。
//
// 消费点：handleCoreHygiene；core_hygiene_routes_test.go 的状态映射用例。
var coreHygieneCheck = corehygiene.Check

// mountCoreHygieneRoutes 挂载 Core 卫生守卫 API。
//
// 权限用 rbac.ActionView 而不是 ActionViewAudit（§5.1）：报告是静态仓库元数据
// （文件路径 + 声明名 + 命中文本），不含用户数据/密钥/业务记录，不构成审计信息；
// 且 developer / performance_engineer 正是修红的人，看不到就无法自查。
//
// 消费点：cmd/rsi-web/main.go 在 mountCodeIndexRoutes 旁调用。
func mountCoreHygieneRoutes(api *gin.RouterGroup) {
	if api == nil {
		return
	}
	api.GET("/governance/core-hygiene", controlplane.RequirePermission(rbac.ActionView), handleCoreHygiene)
}

// handleCoreHygiene 现扫 Core 目录并返回判定报告。
//
// 消费点：GET /api/v1/governance/core-hygiene（web/src/pages/governance/CoreHygienePage.tsx）。
func handleCoreHygiene(c *gin.Context) {
	root := strings.TrimSpace(os.Getenv(coreHygieneRootEnv))
	if root == "" {
		root = "."
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		// 连扫描根都解析不出来 ⇒ 无法判定（不是通过）。
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":      "ERROR",
			"root":        root,
			"errors":      []string{"无法解析扫描根：" + root},
			"duration_ms": 0,
		})
		return
	}

	report, checkErr := coreHygieneCheck(abs)
	if checkErr != nil {
		// 判定入口报错 ⇒ 一律「无法判定」：即使它顺手回了一个 PASS 也不许显示通过。
		report.Status = "ERROR"
		if len(report.Errors) == 0 {
			report.Errors = []string{checkErr.Error()}
		}
	}
	// 双保险：errors 非空时**绝不允许**回 PASS（否则面板会显示绿色「通过」）。
	enforceErrorStatus(&report)
	c.JSON(statusToHTTP(report.Status), report)
}

// enforceErrorStatus 把「有 errors 却标 PASS」的荒谬组合纠正成 ERROR。
//
// Check 本身不会产出这种组合，这里是给未来改动留的护栏（前端也有一份同样的判断）。
//
// 消费点：handleCoreHygiene；core_hygiene_routes_test.go 的 TestCoreHygieneErrorsForceErrorStatus。
func enforceErrorStatus(report *corehygiene.Report) {
	if report == nil {
		return
	}
	if len(report.Errors) > 0 && report.Status != "ERROR" {
		report.Status = "ERROR"
	}
}

// statusToHTTP 把判定三态映射成 HTTP 状态码。
//
//	PASS  → 200（判定完成，通过）
//	FAIL  → 200（判定完成，不通过 —— 不是请求失败）
//	ERROR → 500（无法判定：口径不符 / 0 文件 / 缺目录 / 目录空壳 / 解析失败 / 依赖图扫不动）
//
// 6 个 sentinel error 全部映射到 500：它们的语义都是「无法判定」。
//
// 消费点：handleCoreHygiene；core_hygiene_routes_test.go 的三态用例。
func statusToHTTP(status string) int {
	switch status {
	case "PASS", "FAIL":
		return http.StatusOK
	default:
		return http.StatusInternalServerError
	}
}

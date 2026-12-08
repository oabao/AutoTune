package main

// 本文件验证 Core 卫生守卫 API 的挂载、鉴权与状态码映射：
//
//	PASS  → 200
//	FAIL  → 200（判定完成，结论是不通过）
//	ERROR → 500（无法判定）
//	无 view 权限 → 403
//	errors 非空 ⇒ 绝不允许回 PASS
//
// 判定本身由 internal/governance/corehygiene 的测试覆盖，
// 仓库级「Core 现在是干净的（绝对零）」由 tests/core_hygiene_test.go 覆盖。
// 这里只钉「HTTP 层怎么表达三态」，所以用可替换的判定入口注入报告 ——
// 否则要在 cmd 测试里重造整棵 internal/ 目录树才能到达 PASS 分支。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/governance/corehygiene"
	"rsi-platform/internal/rbac"
)

// withCoreHygieneCheck 临时替换判定入口，返回恢复函数。
func withCoreHygieneCheck(t *testing.T, fn func(string) (corehygiene.Report, error)) {
	t.Helper()
	original := coreHygieneCheck
	coreHygieneCheck = fn
	t.Cleanup(func() { coreHygieneCheck = original })
}

// newCoreHygieneTestServer 造一个只挂守卫路由的测试服务器（带指定角色身份）。
func newCoreHygieneTestServer(role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1", func(c *gin.Context) {
		// 模拟 RequireAuth 写入的身份（RequirePermission 依赖 user_role）。
		c.Set("user_id", "u-1")
		c.Set("user_role", role)
		c.Next()
	})
	mountCoreHygieneRoutes(api)
	return r
}

// callCoreHygiene 发一次 GET 并解码响应体。
func callCoreHygiene(t *testing.T, r *gin.Engine) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/governance/core-hygiene", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var decoded map[string]interface{}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("响应体不是合法 JSON: %v（原文 %s）", err, w.Body.String())
		}
	}
	return w.Code, decoded
}

// TestCoreHygieneRouteStatusMapping 钉住三态 → HTTP 状态码的映射。
func TestCoreHygieneRouteStatusMapping(t *testing.T) {
	cases := []struct {
		name       string
		report     corehygiene.Report
		wantCode   int
		wantStatus string
	}{
		{
			name:       "PASS 判定完成 → 200",
			report:     corehygiene.Report{Status: "PASS", FilesScanned: 3, Violations: []corehygiene.Violation{}},
			wantCode:   http.StatusOK,
			wantStatus: "PASS",
		},
		{
			name: "FAIL 判定完成 → 200（不是请求失败）",
			report: corehygiene.Report{Status: "FAIL", FilesScanned: 3, Violations: []corehygiene.Violation{{
				Fingerprint: "x", Path: "internal/controlplane/a.go", Class: "C3", Token: "starrocks",
			}}, ViolationTotal: 1},
			wantCode:   http.StatusOK,
			wantStatus: "FAIL",
		},
		{
			name:       "ERROR 无法判定 → 500",
			report:     corehygiene.Report{Status: "ERROR", Errors: []string{"解析失败 1 个文件：internal/controlplane/broken.go"}},
			wantCode:   http.StatusInternalServerError,
			wantStatus: "ERROR",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withCoreHygieneCheck(t, func(string) (corehygiene.Report, error) {
				return tc.report, nil
			})
			code, body := callCoreHygiene(t, newCoreHygieneTestServer(rbac.RoleViewer))
			if code != tc.wantCode {
				t.Fatalf("期望 HTTP %d，实得 %d", tc.wantCode, code)
			}
			if got, _ := body["status"].(string); got != tc.wantStatus {
				t.Fatalf("期望响应 status=%s，实得 %q", tc.wantStatus, body["status"])
			}
		})
	}
}

// TestCoreHygieneRouteRequiresViewPermission 钉住 403：非 ActionView 角色被拒。
func TestCoreHygieneRouteRequiresViewPermission(t *testing.T) {
	withCoreHygieneCheck(t, func(string) (corehygiene.Report, error) {
		return corehygiene.Report{Status: "PASS"}, nil
	})
	// 空角色 = 无任何权限点（rbac.HasPermission 对未知角色返回 false）。
	code, body := callCoreHygiene(t, newCoreHygieneTestServer(""))
	if code != http.StatusForbidden {
		t.Fatalf("期望 HTTP 403（RequirePermission 既有行为），实得 %d", code)
	}
	if got, _ := body["error"].(string); got != "权限不足" {
		t.Fatalf("期望 error=权限不足，实得 %q", body["error"])
	}
}

// TestCoreHygieneRouteViewerCanRead 钉住「7 个角色都能自查」这条设计决策。
func TestCoreHygieneRouteViewerCanRead(t *testing.T) {
	withCoreHygieneCheck(t, func(string) (corehygiene.Report, error) {
		return corehygiene.Report{Status: "PASS", FilesScanned: 1}, nil
	})
	for _, role := range []string{
		rbac.RoleOrgAdmin, rbac.RoleProjectOwner, rbac.RoleDeveloper,
		rbac.RolePerfEngineer, rbac.RoleApprover, rbac.RoleAuditor, rbac.RoleViewer,
	} {
		code, _ := callCoreHygiene(t, newCoreHygieneTestServer(role))
		if code != http.StatusOK {
			t.Fatalf("角色 %s 期望可读（200），实得 %d —— developer/perf_engineer 修红时无法自查", role, code)
		}
	}
}

// TestCoreHygieneErrorsForceErrorStatus 钉住双保险：errors 非空 ⇒ 绝不允许 PASS。
func TestCoreHygieneErrorsForceErrorStatus(t *testing.T) {
	withCoreHygieneCheck(t, func(string) (corehygiene.Report, error) {
		// 故意造一个「status=PASS 但 errors 非空」的荒谬组合。
		return corehygiene.Report{Status: "PASS", Errors: []string{"扫描到 0 个文件"}}, nil
	})
	code, body := callCoreHygiene(t, newCoreHygieneTestServer(rbac.RoleViewer))
	if code != http.StatusInternalServerError {
		t.Fatalf("期望 HTTP 500，实得 %d", code)
	}
	if got, _ := body["status"].(string); got == "PASS" {
		t.Fatalf("errors 非空却回了 PASS：面板会显示绿色「通过」，这是最致命的假通过")
	}
	if got, _ := body["status"].(string); got != "ERROR" {
		t.Fatalf("期望强制成 ERROR，实得 %q", got)
	}
}

// TestCoreHygieneRootEnvIsHonored 钉住扫描根来自环境变量并转成绝对路径。
func TestCoreHygieneRootEnvIsHonored(t *testing.T) {
	var gotRoot string
	withCoreHygieneCheck(t, func(root string) (corehygiene.Report, error) {
		gotRoot = root
		return corehygiene.Report{Status: "PASS", Root: root, FilesScanned: 1}, nil
	})
	t.Setenv(coreHygieneRootEnv, t.TempDir())

	code, body := callCoreHygiene(t, newCoreHygieneTestServer(rbac.RoleViewer))
	if code != http.StatusOK {
		t.Fatalf("期望 200，实得 %d", code)
	}
	if gotRoot == "" || !filepathIsAbs(gotRoot) {
		t.Fatalf("扫描根必须转成绝对路径（Check 要求），实得 %q", gotRoot)
	}
	if got, _ := body["root"].(string); got != gotRoot {
		t.Fatalf("响应 root 应与实际扫描根一致：%q vs %q", body["root"], gotRoot)
	}
}

// filepathIsAbs 判断路径是否绝对（避免为一行判断引入 filepath 之外的东西）。
func filepathIsAbs(p string) bool {
	return len(p) > 0 && p[0] == '/'
}

// ---- 真实响应体形状（默认执行） ----

// TestCoreHygieneResponseShapeDefault 默认执行地钉住响应体形状（规格 §7 V13 的守门人）。
//
// 为什么它必须**默认执行**：TestDumpHygieneResponseBodies 为了不在普通 go test 里写盘，
// 默认 t.Skip —— 而「newReport 少初始化一份切片 ⇒ JSON 里出现 null」这个变异
// （V13）正是靠响应体形状断言抓的。把断言放在一个会被 skip 的测试里，
// 等于这条判据在默认 CI 上根本不存在。
//
// ★ V13 只在 **ERROR 态**才可能露头：PASS/FAIL 态下 `dependency_edges.current`
// 会被 scanDeps 的返回值覆盖成非 nil 空切片，即使 newReport 忘了初始化也看不出问题。
// 只有「判定链在 ⑤ 之前中止」时（这里用解析失败）它才保持 newReport 里的初值 ——
// 所以两个态都必须断言，少一个就等于没守。
//
// 走真实链路：真 gin.Engine + 真 mountCoreHygieneRoutes + 真 RequirePermission +
// 真 handleCoreHygiene + 真 corehygiene.Check（只跳过传输层与 DB）。
func TestCoreHygieneResponseShapeDefault(t *testing.T) {
	// ① PASS 态：干净 fixture ⇒ 三份数组都是字面量 `[]`。
	t.Run("PASS", func(t *testing.T) {
		root := hygieneCleanRoot(t)
		body, status := dumpHygieneBody(t, root)
		if status != http.StatusOK {
			t.Fatalf("干净 fixture 期望 HTTP 200，实得 %d（body: %s）", status, truncateForLog(body))
		}
		shape := decodeHygieneShape(t, body)
		if shape.Status != "PASS" {
			t.Fatalf("干净 fixture 期望 status=PASS，实得 %q（errors: %v）", shape.Status, shape.Errors)
		}

		// ★ 形状断言：三份数组不得为 null（V13：newReport 不初始化 Current ⇒ null）。
		shape.assertNoNullArrays(t)
		// PASS 是绝对零：字面量必须都是 `[]`，不是 null、也不是缺键。
		assertEmptyArrayLiteral(t, shape.raw, "violations", "violations")
		assertEmptyArrayLiteral(t, shape.raw, "errors", "errors")
		assertEmptyArrayLiteral(t, shape.raw, "by_package", "by_package")
		assertEmptyArrayLiteral(t, shape.edgesRaw, "current", "dependency_edges.current")
		if shape.ViolationTotal != 0 || shape.ViolationsLen != 0 || shape.EdgesCurrentLen != 0 {
			t.Fatalf("PASS 必须是绝对零：violation_total=%d 明细=%d 边=%d",
				shape.ViolationTotal, shape.ViolationsLen, shape.EdgesCurrentLen)
		}

		// ★ scope_files_by_dir 必须是对象（非 null），且覆盖**全部登记目录**：
		// 只列「有文件的目录」会让「某个目录一个文件都没扫到」在 UI 上完全隐形。
		rawByDir, ok := shape.raw["scope_files_by_dir"]
		if !ok {
			t.Fatalf("响应里缺少 scope_files_by_dir（前端 ScopeCard 的口径清单数据源）")
		}
		trimmed := strings.TrimSpace(string(rawByDir))
		if trimmed == "null" {
			t.Fatalf("scope_files_by_dir 是 null：前端无法区分「扫出 0 个目录」与「没扫」")
		}
		if !strings.HasPrefix(trimmed, "{") {
			t.Fatalf("scope_files_by_dir 不是对象：%s", trimmed)
		}
		var byDir map[string]int
		if err := json.Unmarshal(rawByDir, &byDir); err != nil {
			t.Fatalf("scope_files_by_dir 不是 map[string]int: %v", err)
		}
		packages, flatDirs := corehygiene.CheckedDirs()
		for _, dir := range append(packages, flatDirs...) {
			n, ok := byDir[dir]
			if !ok {
				t.Fatalf("scope_files_by_dir 缺少登记目录 %s（必须覆盖全部登记目录，含 0 项）", dir)
			}
			if n < 1 {
				t.Fatalf("scope_files_by_dir[%s]=%d：干净 fixture 的每个登记目录都写了 1 个 .go", dir, n)
			}
		}
	})

	// ② ERROR 态：判定链在 ⑤ 之前中止（解析失败）⇒ current 必须仍是 `[]` 而不是 null。
	t.Run("ERROR", func(t *testing.T) {
		root := hygieneParseFailRoot(t)
		body, status := dumpHygieneBody(t, root)
		if status != http.StatusInternalServerError {
			t.Fatalf("解析失败期望 HTTP 500，实得 %d（body: %s）", status, truncateForLog(body))
		}
		shape := decodeHygieneShape(t, body)
		if shape.Status != "ERROR" {
			t.Fatalf("期望 status=ERROR，实得 %q", shape.Status)
		}
		// V13 的正面证据：ERROR 态下 scanDeps 没跑，current 只能是 newReport 的初值。
		assertEmptyArrayLiteral(t, shape.edgesRaw, "current", "dependency_edges.current")
		// 明细与 errors 不得为 null：前者是「扫描其实成功了」的证据，后者是「为什么没结论」。
		shape.assertNoNullArrays(t)
		if len(shape.Errors) == 0 {
			t.Fatalf("ERROR 态 errors 必须非空（判不出结论就得说清原因）")
		}
		if shape.ViolationsLen == 0 {
			t.Fatalf("ERROR 态明细应当是现扫的真数据（非空），实得 0 —— 会掩盖「扫描其实成功了」")
		}
	})

	// ③ 真实仓库根（真口径 + 真判定）：绝对零 PASS，且口径指纹自证一致。
	//
	// 为什么还需要这一态：前两个子测试跑的是临时 fixture，能钉住「形状」，
	// 却钉不住「生产口径下这 11 个登记目录都真的出现在清单里」。
	// 直接打真实仓库根，键数必须等于全部登记目录数 —— 少一行正是口径悄悄收窄的样子。
	t.Run("RepoRoot", func(t *testing.T) {
		body, status := dumpHygieneBody(t, hygieneRepoRoot(t))
		if status != http.StatusOK {
			t.Fatalf("真实仓库根期望 HTTP 200，实得 %d（body: %s）", status, truncateForLog(body))
		}
		shape := decodeHygieneShape(t, body)
		if shape.Status != "PASS" || shape.ViolationTotal != 0 {
			t.Fatalf("真实仓库根期望 status=PASS 且 violation_total=0，实得 %q/%d（errors: %v）",
				shape.Status, shape.ViolationTotal, shape.Errors)
		}
		shape.assertNoNullArrays(t)

		rawByDir, ok := shape.raw["scope_files_by_dir"]
		if !ok {
			t.Fatalf("响应里缺少 scope_files_by_dir（前端 ScopeCard 的口径清单数据源）")
		}
		trimmed := strings.TrimSpace(string(rawByDir))
		if trimmed == "null" || !strings.HasPrefix(trimmed, "{") {
			t.Fatalf("scope_files_by_dir 必须是对象（非 null），实得 %s", trimmed)
		}
		var byDir map[string]json.RawMessage
		if err := json.Unmarshal(rawByDir, &byDir); err != nil {
			t.Fatalf("scope_files_by_dir 无法按对象解码: %v", err)
		}
		packages, flatDirs := corehygiene.CheckedDirs()
		if want := len(packages) + len(flatDirs); len(byDir) != want {
			t.Fatalf("scope_files_by_dir 键数 = %d，期望 %d（%d 个包目录 + %d 个平铺目录）",
				len(byDir), want, len(packages), len(flatDirs))
		}
		for dir, value := range byDir {
			if literal := strings.TrimSpace(string(value)); !isJSONIntLiteral(literal) {
				t.Fatalf("scope_files_by_dir[%s] 不是数字：%s", dir, literal)
			}
		}

		// 口径指纹必须自证一致：不一致意味着「按 A 口径扫、拿 B 口径当标准」。
		var digests struct {
			CoreDirDigest     string `json:"core_dir_digest"`
			ScopeDigestPinned string `json:"scope_digest_pinned"`
		}
		if err := json.Unmarshal(body, &digests); err != nil {
			t.Fatalf("解码口径指纹失败: %v", err)
		}
		if digests.CoreDirDigest == "" || digests.ScopeDigestPinned == "" {
			t.Fatalf("口径指纹不得为空：core_dir_digest=%q scope_digest_pinned=%q",
				digests.CoreDirDigest, digests.ScopeDigestPinned)
		}
		if digests.CoreDirDigest != digests.ScopeDigestPinned {
			t.Fatalf("core_dir_digest=%s 与 scope_digest_pinned=%s 不一致：判定口径已与声明口径漂移",
				digests.CoreDirDigest, digests.ScopeDigestPinned)
		}
	})
}

// isJSONIntLiteral 判断字面量是否为非负整数（scope_files_by_dir 的取值口径）。
//
// 为什么直接看字面量而不 Unmarshal 成 map[string]int：这里要的证据是
// 「原始 JSON 里写的就是数字」，看字面量最直白，也顺手挡住 `"12"` 这种字符串计数。
//
// 消费点：TestCoreHygieneResponseShapeDefault 的 RepoRoot 态。
func isJSONIntLiteral(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// assertEmptyArrayLiteral 断言某个键存在且字面量恰为 `[]`。
//
// 为什么要求「恰为 []」而不是「是数组」：非空的 PASS 响应就是矛盾数据，
// 而 `[]` 与 `null` 的区别正是「扫过且为 0」与「没扫」的唯一数据层证据。
//
// 消费点：TestCoreHygieneResponseShapeDefault。
func assertEmptyArrayLiteral(t *testing.T, raw map[string]json.RawMessage, key, label string) {
	t.Helper()
	value, ok := raw[key]
	if !ok {
		t.Fatalf("响应里缺少 %s 字段（前端会读成 undefined）", label)
	}
	if got := strings.TrimSpace(string(value)); got != "[]" {
		t.Fatalf("%s 期望字面量 []，实得 %s（null 表示「没扫」，非空表示「有数据」）", label, got)
	}
}

// hygieneCleanRoot 造一个「登记目录齐全、每目录 1 个中性 .go、零违规」的临时仓库根。
//
// 目录清单来自 corehygiene.CheckedDirs()：不硬编码（会与 naming.go 漂移），
// 也保证每个登记目录都有文件 —— 否则「目录空壳」判据会先命中，本测试就测不到 PASS 形状。
//
// 消费点：TestCoreHygieneResponseShapeDefault。
func hygieneCleanRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	packages, flatDirs := corehygiene.CheckedDirs()
	for _, dir := range append(append([]string(nil), packages...), flatDirs...) {
		writeHygieneFixture(t, root, filepath.Join(dir, "zz_shape_probe.go"),
			"package probe\n\n// 探针：仅用于响应体形状断言。\nfunc shapeProbe() {}\n")
	}
	return root
}

// ---- 真实响应体转储（供前端验收回放，默认 skip） ----

// TestDumpHygieneResponseBodies 把**真实链路**产生的响应体原样落盘。
//
// 「真实链路」= 真 gin.Engine + 真 mountCoreHygieneRoutes + 真 RequirePermission + 真
// handleCoreHygiene + 真 corehygiene.Check；只有传输层（TLS/端口）和 DB 跳过。
// 前端本机没有 Go 工具链、起不了 rsi-web，而 T05 的 V2 证据要求「真实响应体回放」，
// 所以这里把 body 落盘给它，**不补字段、不裁剪、不美化**。
//
// 默认 t.Skip：只有设了 RSI_COREHYGIENE_DUMP=<dir> 才写文件，避免普通 go test 往磁盘写东西。
//
//	RSI_COREHYGIENE_DUMP=/tmp/p7a/fe CGO_ENABLED=0 go test ./cmd/rsi-web -run TestDumpHygieneResponseBodies -v
func TestDumpHygieneResponseBodies(t *testing.T) {
	outDir := strings.TrimSpace(os.Getenv("RSI_COREHYGIENE_DUMP"))
	if outDir == "" {
		t.Skip("设置 RSI_COREHYGIENE_DUMP=<dir> 才写盘（避免普通 go test 产生副作用）")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("创建输出目录失败: %v", err)
	}

	// ① 正常态：root = 真实仓库根（真口径、真判定 = 绝对零 PASS）。
	passRoot := hygieneRepoRoot(t)
	passBody, passStatus := dumpHygieneBody(t, passRoot)
	if passStatus != http.StatusOK {
		t.Fatalf("正常态期望 HTTP 200，实得 %d（body: %s）", passStatus, truncateForLog(passBody))
	}
	passShape := decodeHygieneShape(t, passBody)
	if passShape.Status != "PASS" {
		t.Fatalf("正常态期望 status=PASS，实得 %q", passShape.Status)
	}
	// ★ 绝对零：PASS 必须是「违规 0 条 + 明细 0 条 + 依赖边 0 条」。
	// 三者任一非零而 status 仍为 PASS，就是前端 INVALID 兜底要抓的矛盾数据。
	if passShape.ViolationTotal != 0 || passShape.ViolationsLen != 0 || passShape.EdgesCurrentLen != 0 {
		t.Fatalf("PASS 态必须是绝对零：violation_total=%d 明细=%d 依赖边=%d\n"+
			"若违反 ⇒「PASS」与「仍有违规」在数据层矛盾（前端会渲染 INVALID）",
			passShape.ViolationTotal, passShape.ViolationsLen, passShape.EdgesCurrentLen)
	}

	// ② 无法判定态：临时 root（登记目录齐全、每目录 ≥1 干净文件、含一个语法错误文件）⇒ ErrParseFailed。
	//
	// 为什么用临时 root 而不是动真实仓库：挪/改仓库文件会在测试里制造不可控副作用，
	// 而这里要验的只是「无法判定这条路径的响应形状」。
	errorRoot := hygieneParseFailRoot(t)
	errorBody, errorStatus := dumpHygieneBody(t, errorRoot)
	if errorStatus != http.StatusInternalServerError {
		t.Fatalf("解析失败期望 HTTP 500，实得 %d（body: %s）", errorStatus, truncateForLog(errorBody))
	}
	errorShape := decodeHygieneShape(t, errorBody)
	if errorShape.Status != "ERROR" {
		t.Fatalf("解析失败期望 status=ERROR，实得 %q", errorShape.Status)
	}
	if len(errorShape.Errors) == 0 || !strings.Contains(strings.Join(errorShape.Errors, "；"), "解析失败") {
		t.Fatalf("解析失败的 errors 必须点明原因（解析失败），实得 %v", errorShape.Errors)
	}
	if errorShape.ViolationsLen == 0 {
		t.Fatalf("ERROR 态下明细应当是**现扫的真数据**（非空），实得 0 —— 这会掩盖「扫描其实成功了」")
	}
	// ★ 架构师与前端要钉的结构事实：ERROR 态下三份数组是 `[]` 而不是 `null`。
	// 契约要求数组不出现 null（前端 `.length` 会炸），这里用原始 JSON 逐键验证。
	errorShape.assertNoNullArrays(t)

	// ③ 原样落盘（一个字节都不改）。
	writeDump(t, filepath.Join(outDir, "real-pass.json"), passBody)
	writeDump(t, filepath.Join(outDir, "real-error.json"), errorBody)

	meta := fmt.Sprintf(`{
  "note": "由 cmd/rsi-web TestDumpHygieneResponseBodies 生成：真 gin 路由 + 真中间件 + 真 handler，仅跳过传输层与 DB",
  "pass": {"file": "real-pass.json", "http_status": %d, "root": %q, "root_kind": "真实仓库根（绝对零：违规 0 / 依赖边 0）"},
  "error": {"file": "real-error.json", "http_status": %d, "root": %q, "root_kind": "临时 fixture 根（登记目录齐全、每目录 ≥1 干净文件、含一个解析失败文件）"}
}
`, passStatus, passRoot, errorStatus, errorRoot)
	writeDump(t, filepath.Join(outDir, "real-meta.json"), []byte(meta))

	t.Logf("已写出 %s/{real-pass.json, real-error.json, real-meta.json}（pass=%d error=%d）",
		outDir, passStatus, errorStatus)
}

// hygieneShape 是响应体的形状摘要（只取判定需要的字段，不重造整个契约）。
type hygieneShape struct {
	Status          string
	ViolationTotal  int
	ViolationsLen   int
	Errors          []string
	EdgesCurrentLen int
	// raw 是原始 JSON 的键值视图，用于验证「数组不是 null」。
	raw      map[string]json.RawMessage
	edgesRaw map[string]json.RawMessage
}

// assertNoNullArrays 断言「数组不出现 null」。
//
// ★ 为什么值得单独断言：前端用 `Array.isArray()` 归一化，null 和 [] 都不会崩，
// 但 null 会被读成「这个字段没有」——同一份 0 条数据，「扫过且为 0」与「没扫」
// 在语义上完全不同，而两者在 UI 上都显示 0。
func (h hygieneShape) assertNoNullArrays(t *testing.T) {
	t.Helper()
	for _, key := range []string{"violations", "errors"} {
		assertNotNullOrMissing(t, h.raw, key, key)
	}
	for _, key := range []string{"current"} {
		assertNotNullOrMissing(t, h.edgesRaw, key, "dependency_edges."+key)
	}
}

// assertNotNullOrMissing 检查某个键存在且字面量不是 null。
//
// 消费点：hygieneShape.assertNoNullArrays。
func assertNotNullOrMissing(t *testing.T, raw map[string]json.RawMessage, key, label string) {
	t.Helper()
	value, ok := raw[key]
	if !ok {
		t.Fatalf("响应里缺少 %s 字段（前端会读成 undefined）", label)
	}
	trimmed := string(bytes.TrimSpace(value))
	if trimmed == "null" {
		t.Fatalf("%s 是 null，§5.2 要求数组不出现 null —— 「扫过且为 0」与「没扫」会变得不可区分", label)
	}
	if !strings.HasPrefix(trimmed, "[") {
		t.Fatalf("%s 不是数组：%s", label, trimmed)
	}
}

// decodeHygieneShape 解析响应体的形状摘要。
//
// 消费点：TestDumpHygieneResponseBodies。
func decodeHygieneShape(t *testing.T, body []byte) hygieneShape {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("响应体不是合法 JSON: %v（body: %s）", err, truncateForLog(body))
	}
	shape := hygieneShape{raw: raw}

	var decoded struct {
		Status         string            `json:"status"`
		ViolationTotal int               `json:"violation_total"`
		Violations     []json.RawMessage `json:"violations"`
		Errors         []string          `json:"errors"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("按契约字段解码失败: %v", err)
	}
	shape.Status = decoded.Status
	shape.ViolationTotal = decoded.ViolationTotal
	shape.ViolationsLen = len(decoded.Violations)
	shape.Errors = decoded.Errors

	if edges, ok := raw["dependency_edges"]; ok {
		if err := json.Unmarshal(edges, &shape.edgesRaw); err == nil {
			var cur []json.RawMessage
			if err := json.Unmarshal(shape.edgesRaw["current"], &cur); err == nil {
				shape.EdgesCurrentLen = len(cur)
			}
		}
	}
	return shape
}

// dumpHygieneBody 走真路由取一次响应体与状态码。
//
// 只做一件事：把 RSI_CORE_HYGIENE_ROOT 指向 root（t.Setenv 自动恢复），然后发一次真实请求。
//
// 消费点：TestDumpHygieneResponseBodies。
func dumpHygieneBody(t *testing.T, root string) ([]byte, int) {
	t.Helper()
	t.Setenv(coreHygieneRootEnv, root)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/governance/core-hygiene", nil)
	w := httptest.NewRecorder()
	newCoreHygieneTestServer(rbac.RoleViewer).ServeHTTP(w, req)
	return w.Body.Bytes(), w.Code
}

// hygieneRepoRoot 定位仓库根（cwd 是 cmd/rsi-web）。
//
// 消费点：TestDumpHygieneResponseBodies 的正常态、TestCoreHygieneResponseShapeDefault 的 RepoRoot 态。
func hygieneRepoRoot(t *testing.T) string {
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
	t.Fatalf("找不到 go.mod")
	return ""
}

// hygieneParseFailRoot 造一个「登记目录齐全、能扫出违规、但有一个文件解析失败」的临时仓库根。
//
// 目录清单来自 corehygiene.CheckedDirs()（不硬编码：硬编码会与 naming.go 漂移，
// 而漂移后的 fixture 会替 bug 背书）。每个登记目录都要有 ≥1 个 .go ——
// 否则「目录空壳」判据会先于解析失败命中，测到的就不是本意要测的那条路径。
//
// 消费点：TestDumpHygieneResponseBodies 的无法判定态。
func hygieneParseFailRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	packages, flatDirs := corehygiene.CheckedDirs()
	if len(packages) == 0 {
		t.Fatal("corehygiene.CheckedDirs() 返回了空的包清单")
	}
	for _, dir := range append(append([]string(nil), packages...), flatDirs...) {
		writeHygieneFixture(t, root, filepath.Join(dir, "zz_dump_probe.go"),
			"package probe\n\n// 探针：仅用于响应体转储。\nfunc dumpProbe() {}\n")
	}

	// 放一个含违规的探针文件：让 ERROR 态下明细**非空**（这正是要验的形状）。
	probe := "package probe\n\n" +
		"// StarRocks 探针：仅用于响应体转储，验证 ERROR 态下明细仍为现扫的真数据。\n" +
		"type starRocksDumpProbe struct{}\n"
	writeHygieneFixture(t, root, filepath.Join(packages[0], "zz_dump_violation_probe.go"), probe)

	// 再放一个语法错误的文件：③ 解析失败 ⇒ ErrParseFailed（无法判定）。
	writeHygieneFixture(t, root, filepath.Join(packages[0], "zz_dump_broken.go"),
		"package probe\n\nfunc Broken( {\n")
	return root
}

// writeHygieneFixture 在 fixture 根下写一个文件（自动建目录）。
//
// 消费点：hygieneParseFailRoot。
func writeHygieneFixture(t *testing.T, root, rel, body string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		t.Fatalf("写 %s 失败: %v", rel, err)
	}
}

// writeDump 原样落盘（不美化、不裁剪、不加换行）。
//
// 消费点：TestDumpHygieneResponseBodies。
func writeDump(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatalf("写 %s 失败: %v", path, err)
	}
}

// truncateForLog 截断日志里的 body（避免几百 KB 把测试输出冲掉）。
//
// 消费点：TestDumpHygieneResponseBodies 的失败信息。
func truncateForLog(body []byte) string {
	const limit = 600
	text := string(body)
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…（已截断）"
}

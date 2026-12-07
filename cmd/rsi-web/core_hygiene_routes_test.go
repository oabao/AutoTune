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
// 仓库级「当前基线是绿的」由 tests/core_hygiene_test.go 覆盖。
// 这里只钉「HTTP 层怎么表达三态」，所以用可替换的判定入口注入报告 ——
// 否则要在 cmd 测试里重造整棵 internal/ 目录树才能到达 PASS 分支。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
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
			report: corehygiene.Report{Status: "FAIL", FilesScanned: 3, Added: []corehygiene.Violation{{
				Fingerprint: "x", Path: "internal/controlplane/a.go", Class: "C3", Token: "starrocks",
			}}},
			wantCode:   http.StatusOK,
			wantStatus: "FAIL",
		},
		{
			name:       "ERROR 无法判定 → 500",
			report:     corehygiene.Report{Status: "ERROR", Errors: []string{"基线缺失"}},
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

// ---- 真实响应体转储（供前端 V2 验收回放） ----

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

	// ① 正常态：root = 真实仓库根（真基线、真判定 = PASS/BASELINE_OK）。
	passRoot := hygieneRepoRoot(t)
	passBody, passStatus := dumpHygieneBody(t, passRoot)
	if passStatus != http.StatusOK {
		t.Fatalf("正常态期望 HTTP 200，实得 %d（body: %s）", passStatus, truncateForLog(passBody))
	}
	passShape := decodeHygieneShape(t, passBody)
	if passShape.Status != "PASS" {
		t.Fatalf("正常态期望 status=PASS，实得 %q", passShape.Status)
	}
	if passShape.ViolationTotal == 0 || passShape.ViolationsLen == 0 {
		t.Fatalf("正常态期望有存量违规（P1 迁移期），实得 violation_total=%d 明细=%d",
			passShape.ViolationTotal, passShape.ViolationsLen)
	}
	if passShape.EdgesCurrentLen == 0 {
		t.Fatalf("正常态期望依赖边非空（实测 24 条），实得 0")
	}

	// ② 无法判定态：临时 root（Core 目录骨架齐全、**没有基线**）⇒ ErrBaselineMissing。
	//
	// 为什么用临时 root 而不是「把仓库基线挪走」：挪仓库文件会在测试里制造不可控副作用
	// （中途失败就丢了基线），而这里要验的只是「缺基线这一条路径的响应形状」。
	errorRoot := hygieneNoBaselineRoot(t)
	errorBody, errorStatus := dumpHygieneBody(t, errorRoot)
	if errorStatus != http.StatusInternalServerError {
		t.Fatalf("缺基线期望 HTTP 500，实得 %d（body: %s）", errorStatus, truncateForLog(errorBody))
	}
	errorShape := decodeHygieneShape(t, errorBody)
	if errorShape.Status != "ERROR" {
		t.Fatalf("缺基线期望 status=ERROR，实得 %q", errorShape.Status)
	}
	if len(errorShape.Errors) == 0 || !strings.Contains(strings.Join(errorShape.Errors, "；"), "基线") {
		t.Fatalf("缺基线的 errors 必须点明原因，实得 %v", errorShape.Errors)
	}
	if errorShape.ViolationsLen == 0 {
		t.Fatalf("ERROR 态下明细应当是**现扫的真数据**（非空），实得 0 —— 这会掩盖「扫描其实成功了」")
	}
	// ★ 架构师与前端要钉的结构事实：ERROR 态下三份数组是 `[]` 而不是 `null`。
	// §5.2 要求数组不出现 null（前端 `.length` 会炸），这里用原始 JSON 逐键验证。
	errorShape.assertNoNullArrays(t)

	// ③ 原样落盘（一个字节都不改）。
	writeDump(t, filepath.Join(outDir, "real-pass.json"), passBody)
	writeDump(t, filepath.Join(outDir, "real-error.json"), errorBody)

	meta := fmt.Sprintf(`{
  "note": "由 cmd/rsi-web TestDumpHygieneResponseBodies 生成：真 gin 路由 + 真中间件 + 真 handler，仅跳过传输层与 DB",
  "pass": {"file": "real-pass.json", "http_status": %d, "root": %q, "root_kind": "真实仓库根（基线存在）"},
  "error": {"file": "real-error.json", "http_status": %d, "root": %q, "root_kind": "临时 fixture 根（Core 目录齐全、无基线文件）"}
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

// assertNoNullArrays 断言 §5.2 的「数组不出现 null」。
//
// ★ 为什么值得单独断言：前端用 `Array.isArray()` 归一化，null 和 [] 都不会崩，
// 但 null 会被读成「这个字段没有」——同一份 0 条数据，「扫过且为 0」与「没扫」
// 在语义上完全不同，而两者在 UI 上都显示 0。
func (h hygieneShape) assertNoNullArrays(t *testing.T) {
	t.Helper()
	for _, key := range []string{"violations", "added", "removed", "errors"} {
		assertNotNullOrMissing(t, h.raw, key, key)
	}
	for _, key := range []string{"current", "added", "removed"} {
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
// 消费点：TestDumpHygieneResponseBodies 的正常态。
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

// hygieneNoBaselineRoot 造一个「Core 目录骨架齐全、但没有基线」的临时仓库根。
//
// 目录骨架**从真实仓库的 internal/ 镜像**（不硬编码 Core 清单）：硬编码会与
// checkedPackages 漂移，而漂移后的 fixture 会替 bug 背书。
//
// 消费点：TestDumpHygieneResponseBodies 的无法判定态。
func hygieneNoBaselineRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repo := hygieneRepoRoot(t)

	walkErr := filepath.WalkDir(filepath.Join(repo, "internal"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(repo, p)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if rel == "internal/governance" || strings.HasPrefix(rel, "internal/governance/") {
			return nil // 守卫自身不是 Core，镜像它只会制造噪音
		}
		return os.MkdirAll(filepath.Join(root, filepath.FromSlash(rel)), 0o755)
	})
	if walkErr != nil {
		t.Fatalf("镜像 internal/ 目录树失败: %v", walkErr)
	}

	// 放一个含违规的探针文件：让 ERROR 态下明细**非空**（这正是要验的形状）。
	probe := "package controlplane\n\n" +
		"// StarRocks 探针：仅用于响应体转储，验证 ERROR 态下明细仍为现扫的真数据。\n" +
		"type StarRocksDumpProbe struct{}\n"
	if err := os.WriteFile(filepath.Join(root, "internal", "controlplane", "zz_dump_probe.go"), []byte(probe), 0o644); err != nil {
		t.Fatalf("写探针文件失败: %v", err)
	}
	return root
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

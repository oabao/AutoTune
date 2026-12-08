package controlplane

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// newProgramTestEnv 构造「桩 Adapter 集合的 Registry + 纯内存 Handler + 路由」。
//
// 刻意**不注入** ProgramDecl：本文件的断言以「内置程序数量 == builtinPrograms()」
// 为基准（6 处），注入领域声明会让那个基准失效。需要领域程序的用例用
// newStubRegistry（见 component_test.go / load_dimensions_exposure_test.go）。
func newProgramTestEnv(t *testing.T) (*Registry, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	reg := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	r := gin.New()
	NewProgramHandler(reg, nil).Register(r)
	return reg, r
}

// doJSON 发起 JSON 请求并返回状态码 + 原始响应体。
func doProgramJSON(t *testing.T, r *gin.Engine, method, path string, body interface{}) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("编码请求体失败: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

// decodeProgram 解析响应体为 Program DTO。
func decodeProgramDTO(t *testing.T, body []byte) Program {
	t.Helper()
	var p Program
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("解析 Program 响应失败: %v, body=%s", err, string(body))
	}
	return p
}

// sampleProgramRequest 返回一个带完整环境配置 + 构建契约的创建请求。
func sampleProgramRequest(id string) ProgramRequest {
	return ProgramRequest{
		ID:            id,
		Name:          "我的订单服务",
		Language:      "Go",
		AdapterID:     "go-adapter",
		Minimize:      []string{"cpu_seconds", "p99_latency_ms"},
		Workers:       8,
		WarmupSeconds: 2,
		ProgramType:   "service",
		SourceType:    "source",
		ContextConfig: map[string]interface{}{"size": float64(1000000)},
		Environments: &adapter.ProgramEnvironments{
			Build:   &adapter.Environment{Kind: adapter.EnvDocker, Image: "golang:1.22", CPULimit: 4, MemLimitMB: 4096},
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "myservice:latest", CPULimit: 2, MemLimitMB: 2048, Network: "host"},
			Client:  &adapter.Environment{Kind: adapter.EnvLocal},
		},
		BuildSpec: &adapter.BuildSpec{
			SourceDir:                ".",
			BuildCommand:             "go build -o bin/app ./cmd/app",
			BuildTimeoutSeconds:      1800,
			TestCommand:              "go test ./...",
			ValidationCmd:            "curl -f http://localhost:8080/health",
			ValidationTimeoutSeconds: 120,
		},
	}
}

// TestProgramCreateGetUpdateDelete 覆盖用户程序注册的完整 CRUD 生命周期。
func TestProgramCreateGetUpdateDelete(t *testing.T) {
	reg, r := newProgramTestEnv(t)
	req := sampleProgramRequest("my-service")

	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("创建程序期望 201，实际 %d: %s", code, string(body))
	}
	created := decodeProgramDTO(t, body)
	if created.ID != "my-service" || created.Name != "我的订单服务" {
		t.Fatalf("创建响应字段错误: %+v", created)
	}
	if created.Builtin {
		t.Fatalf("用户程序 Builtin 应为 false")
	}
	if created.Environments == nil || created.Environments.Runtime == nil ||
		created.Environments.Runtime.Image != "myservice:latest" {
		t.Fatalf("创建响应缺少环境配置: %+v", created.Environments)
	}
	if created.BuildSpec == nil || created.BuildSpec.BuildTimeoutSeconds != 1800 {
		t.Fatalf("创建响应缺少构建契约: %+v", created.BuildSpec)
	}
	if !reg.Exists("my-service") {
		t.Fatalf("Registry 内未注册程序")
	}

	// GET 单程序详情
	code, body = doProgramJSON(t, r, http.MethodGet, "/programs/my-service", nil)
	if code != http.StatusOK {
		t.Fatalf("查询程序期望 200，实际 %d: %s", code, string(body))
	}
	got := decodeProgramDTO(t, body)
	if got.AdapterID != "go-adapter" || got.Workers != 8 || got.WarmupSeconds != 2 {
		t.Fatalf("详情字段错误: %+v", got)
	}

	// 环境配置已接线到 adapter.Context
	actx := reg.Context("my-service")
	if actx.Environments == nil || actx.Environments.Build == nil || actx.Environments.Build.Image != "golang:1.22" {
		t.Fatalf("Context.Environments 未接线: %+v", actx.Environments)
	}
	if spec := reg.GetBuildSpec("my-service"); spec == nil || spec.BuildTimeoutSeconds != 1800 {
		t.Fatalf("BuildSpec 未接线: %+v", spec)
	}

	// PUT 全量更新
	updated := sampleProgramRequest("my-service")
	updated.Name = "我的订单服务 v2"
	updated.Workers = 16
	updated.Environments = &adapter.ProgramEnvironments{
		Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "myservice:v2"},
		Client:  &adapter.Environment{Kind: adapter.EnvDocker, Image: "wrk:latest"},
	}
	code, body = doProgramJSON(t, r, http.MethodPut, "/programs/my-service", updated)
	if code != http.StatusOK {
		t.Fatalf("更新程序期望 200，实际 %d: %s", code, string(body))
	}
	got = decodeProgramDTO(t, body)
	if got.Name != "我的订单服务 v2" || got.Workers != 16 {
		t.Fatalf("更新未生效: %+v", got)
	}
	if reg.ProgramEnvironments("my-service").Build != nil {
		t.Fatalf("全量更新应清空未声明的 build 环境")
	}

	// DELETE
	code, body = doProgramJSON(t, r, http.MethodDelete, "/programs/my-service", nil)
	if code != http.StatusNoContent {
		t.Fatalf("删除程序期望 204，实际 %d: %s", code, string(body))
	}
	if reg.Exists("my-service") {
		t.Fatalf("删除后 Registry 仍存在该程序")
	}
	code, _ = doProgramJSON(t, r, http.MethodGet, "/programs/my-service", nil)
	if code != http.StatusNotFound {
		t.Fatalf("删除后查询期望 404，实际 %d", code)
	}
}

// TestProgramAutoID 验证不填 id 时自动生成合法且不冲突的 id。
func TestProgramAutoID(t *testing.T) {
	reg, r := newProgramTestEnv(t)

	req := sampleProgramRequest("")
	req.Name = "Order Service"
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("创建期望 201，实际 %d: %s", code, string(body))
	}
	first := decodeProgramDTO(t, body)
	if first.ID != "order-service" {
		t.Fatalf("auto id 期望 order-service，实际 %s", first.ID)
	}

	// 同名再创建一次：应生成不冲突的 id
	code, body = doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("同名创建期望 201，实际 %d: %s", code, string(body))
	}
	second := decodeProgramDTO(t, body)
	if second.ID == first.ID {
		t.Fatalf("自动 id 冲突: %s", second.ID)
	}
	if !reg.Exists(second.ID) {
		t.Fatalf("自动生成的 id 未注册: %s", second.ID)
	}

	// 纯中文名无法生成 slug 时应回退 program / program-N 形式
	req.Name = "订单服务"
	code, body = doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("中文名创建期望 201，实际 %d: %s", code, string(body))
	}
	if id := decodeProgramDTO(t, body).ID; id == "" {
		t.Fatalf("中文名程序 id 不应为空")
	}
}

// TestProgramCreateValidation 覆盖参数校验（adapter 未注册 / minimize 为空 / 非法枚举 / docker 无 image）。
func TestProgramCreateValidation(t *testing.T) {
	_, r := newProgramTestEnv(t)

	cases := []struct {
		name string
		req  ProgramRequest
		want string
	}{
		{
			name: "adapter 未注册",
			req: func() ProgramRequest {
				req := sampleProgramRequest("p1")
				req.AdapterID = "not-exists-adapter"
				return req
			}(),
			want: "adapter_id 未注册",
		},
		{
			name: "adapter 为空",
			req: func() ProgramRequest {
				req := sampleProgramRequest("p2")
				req.AdapterID = ""
				return req
			}(),
			want: "adapter_id 不能为空",
		},
		{
			name: "minimize 为空",
			req: func() ProgramRequest {
				req := sampleProgramRequest("p3")
				req.Minimize = []string{}
				return req
			}(),
			want: "minimize 不能为空",
		},
		{
			name: "name 为空",
			req: func() ProgramRequest {
				req := sampleProgramRequest("p4")
				req.Name = ""
				return req
			}(),
			want: "name 不能为空",
		},
		{
			name: "非法 program_type",
			req: func() ProgramRequest {
				req := sampleProgramRequest("p5")
				req.ProgramType = "microservice"
				return req
			}(),
			want: "非法 program_type",
		},
		{
			name: "非法 source_type",
			req: func() ProgramRequest {
				req := sampleProgramRequest("p6")
				req.SourceType = "jar"
				return req
			}(),
			want: "非法 source_type",
		},
		{
			name: "docker 环境缺 image",
			req: func() ProgramRequest {
				req := sampleProgramRequest("p7")
				req.Environments = &adapter.ProgramEnvironments{
					Runtime: &adapter.Environment{Kind: adapter.EnvDocker},
				}
				return req
			}(),
			want: "必须指定 image",
		},
		{
			name: "非法环境类型",
			req: func() ProgramRequest {
				req := sampleProgramRequest("p8")
				req.Environments = &adapter.ProgramEnvironments{
					Runtime: &adapter.Environment{Kind: adapter.EnvKind("vmware")},
				}
				return req
			}(),
			want: "非法环境类型",
		},
		{
			name: "非法程序 id",
			req:  sampleProgramRequest("../etc/passwd"),
			want: "非法程序 id",
		},
		{
			name: "构建超时为负",
			req: func() ProgramRequest {
				req := sampleProgramRequest("p9")
				req.BuildSpec = &adapter.BuildSpec{BuildCommand: "make", BuildTimeoutSeconds: -1}
				return req
			}(),
			want: "不能为负",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, body := doProgramJSON(t, r, http.MethodPost, "/programs", c.req)
			if code != http.StatusBadRequest {
				t.Fatalf("期望 400，实际 %d: %s", code, string(body))
			}
			var resp struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(body, &resp); err != nil {
				t.Fatalf("解析错误响应失败: %v", err)
			}
			if !bytes.Contains([]byte(resp.Error), []byte(c.want)) {
				t.Fatalf("错误信息期望包含 %q，实际 %q", c.want, resp.Error)
			}
		})
	}
}

// TestProgramCreateDuplicateID 验证重复 id 返回 409。
func TestProgramCreateDuplicateID(t *testing.T) {
	_, r := newProgramTestEnv(t)
	if code, body := doProgramJSON(t, r, http.MethodPost, "/programs", sampleProgramRequest("dup")); code != http.StatusCreated {
		t.Fatalf("首次创建期望 201，实际 %d: %s", code, string(body))
	}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", sampleProgramRequest("dup"))
	if code != http.StatusConflict {
		t.Fatalf("重复创建期望 409，实际 %d: %s", code, string(body))
	}
}

// TestBuiltinProgramProtected 验证内置 demo 仍可用、标记 builtin、且不可删除。
func TestBuiltinProgramProtected(t *testing.T) {
	reg, r := newProgramTestEnv(t)

	if got, want := len(reg.Programs()), len(builtinPrograms()); got != want {
		t.Fatalf("内置程序应保持 %d 个，实际 %d", want, got)
	}
	code, body := doProgramJSON(t, r, http.MethodGet, "/programs/go-demo", nil)
	if code != http.StatusOK {
		t.Fatalf("内置程序详情期望 200，实际 %d: %s", code, string(body))
	}
	info := decodeProgramDTO(t, body)
	if !info.Builtin {
		t.Fatalf("go-demo 应标记 builtin")
	}
	// 历史约定曾回退成 <程序ID>-adapter（该 ID 并不存在，导致负载维度查不到）；
	// 现在内置程序必须暴露「真实已注册」的 Adapter ID。
	if info.Adapter != "go-adapter" {
		t.Fatalf("内置程序 adapter 应是真实已注册的 Adapter，实际 %s", info.Adapter)
	}
	if info.AdapterID != "go-adapter" {
		t.Fatalf("内置程序 adapter_id 应是真实已注册的 Adapter，实际 %q", info.AdapterID)
	}
	if !reg.AdapterExists(info.Adapter) {
		t.Fatalf("内置程序 adapter 必须是已注册 Adapter: %s", info.Adapter)
	}

	code, body = doProgramJSON(t, r, http.MethodDelete, "/programs/go-demo", nil)
	if code != http.StatusForbidden {
		t.Fatalf("删除内置程序期望 403，实际 %d: %s", code, string(body))
	}
	if !reg.Exists("go-demo") {
		t.Fatalf("内置程序被误删")
	}

	// 内置程序可以配置环境（PUT 合法），且不影响其它内置程序
	req := ProgramRequest{
		Name:     "Go 示例程序（并行求和负载）",
		Minimize: []string{"cpu_seconds"},
		Workers:  32,
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "golang:1.22"},
		},
	}
	code, body = doProgramJSON(t, r, http.MethodPut, "/programs/go-demo", req)
	if code != http.StatusOK {
		t.Fatalf("为内置程序配置环境期望 200，实际 %d: %s", code, string(body))
	}
	if got := decodeProgramDTO(t, body); !got.Builtin {
		t.Fatalf("更新后 builtin 标记丢失")
	}
	if reg.ProgramEnvironments("go-demo") == nil {
		t.Fatalf("内置程序环境配置未生效")
	}
	if got, want := len(reg.Programs()), len(builtinPrograms()); got != want {
		t.Fatalf("更新内置程序后程序数量应仍为 %d，实际 %d", want, got)
	}
}

// TestUpdateUnknownProgram 验证更新不存在的程序返回 404。
func TestUpdateUnknownProgram(t *testing.T) {
	_, r := newProgramTestEnv(t)
	code, _ := doProgramJSON(t, r, http.MethodPut, "/programs/nope", sampleProgramRequest("nope"))
	if code != http.StatusNotFound {
		t.Fatalf("更新未知程序期望 404，实际 %d", code)
	}
}

// TestEnvironmentWarnings 覆盖「环境未隔离 → 任务响应告警」的判定规则。
func TestEnvironmentWarnings(t *testing.T) {
	reg, _ := newProgramTestEnv(t)

	// 内置 demo 未配置环境：不告警（历史行为，本机执行是默认路径）
	if got := reg.EnvironmentWarnings("go-demo"); len(got) != 0 {
		t.Fatalf("内置 demo 不应告警，实际 %v", got)
	}

	// 用户程序未配置环境：告警
	userNoEnv := programDef{ID: "u-noenv", Name: "u", Minimize: []string{"cpu_seconds"}}
	if err := reg.RegisterProgram(userNoEnv); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if got := reg.EnvironmentWarnings("u-noenv"); len(got) != 1 {
		t.Fatalf("用户程序未配环境应告警，实际 %v", got)
	}

	// runtime/client 同为 local → 未隔离 → 告警
	sameLocal := &adapter.ProgramEnvironments{
		Runtime: &adapter.Environment{Kind: adapter.EnvLocal},
		Client:  &adapter.Environment{Kind: adapter.EnvLocal},
	}
	if sameLocal.Isolated() {
		t.Fatalf("runtime/client 同为 local 不应判定为已隔离")
	}
	if err := reg.RegisterProgram(programDef{ID: "u-local", Name: "u", Minimize: []string{"cpu_seconds"}, Environments: sameLocal}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if got := reg.EnvironmentWarnings("u-local"); len(got) != 1 {
		t.Fatalf("未隔离程序应告警，实际 %v", got)
	}

	// runtime=docker / client=local → 已隔离 → 不告警
	isolated := &adapter.ProgramEnvironments{
		Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "svc:latest"},
		Client:  &adapter.Environment{Kind: adapter.EnvLocal},
	}
	if !isolated.Isolated() {
		t.Fatalf("runtime=docker / client=local 应判定为已隔离")
	}
	if err := reg.RegisterProgram(programDef{ID: "u-iso", Name: "u", Minimize: []string{"cpu_seconds"}, Environments: isolated}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if got := reg.EnvironmentWarnings("u-iso"); len(got) != 0 {
		t.Fatalf("已隔离程序不应告警，实际 %v", got)
	}

	// 未知程序：不告警（不制造噪音）
	if got := reg.EnvironmentWarnings("not-exists"); len(got) != 0 {
		t.Fatalf("未知程序不应告警，实际 %v", got)
	}
}

// TestSyncProgramsWithoutDB 验证 DB 不可用时保持内置程序可用（降级不丢 demo）。
func TestSyncProgramsWithoutDB(t *testing.T) {
	reg := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	if err := SyncPrograms(reg, nil); err != nil {
		t.Fatalf("repo 为 nil 时应静默降级，实际错误: %v", err)
	}
	if got, want := len(reg.Programs()), len(builtinPrograms()); got != want {
		t.Fatalf("降级后内置程序应仍为 %d 个，实际 %d", want, got)
	}
}

// TestSyncProgramsPersistsInjectedDomainPrograms 钉住 p1b-design §2.2(1) 的静默回归点。
//
// SyncPrograms 曾遍历 builtinPrograms()（代码里的字面量函数）。P1b 把领域程序外置成
// Composition Root 注入的 adapter.ProgramDecl 之后，那些程序**不在**那个函数里 ——
// 若仍用 builtinPrograms()，全新 DB 上它们不再落库：用户给它们配的容器环境无法持久化，
// BuildSpec 回填表里也没有它们。
//
// 这条不会红（没有症状）、守卫也看不见（不含产品 token），所以必须由测试显式钉住。
// 断言用中性桩程序（stub-domain-program），不引入产品名。
func TestSyncProgramsPersistsInjectedDomainPrograms(t *testing.T) {
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)

	reg := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t), stubProgramDecls()...)
	if err := SyncPrograms(reg, repo); err != nil {
		t.Fatalf("同步失败: %v", err)
	}

	records, err := repo.ListRegistryPrograms()
	if err != nil {
		t.Fatalf("ListRegistryPrograms 失败: %v", err)
	}
	byID := map[string]model.ProgramRegistry{}
	for _, rec := range records {
		byID[rec.ID] = rec
	}
	// 落库的条数必须是「语言 demo + 注入的领域程序」的并集（漏掉任一来源都不对）。
	if got, want := len(records), len(builtinPrograms())+len(stubProgramDecls()); got != want {
		t.Fatalf("应落库 %d 条内置程序（9 语言 + 1 注入），实际 %d", want, got)
	}
	rec, ok := byID["stub-domain-program"]
	if !ok {
		t.Fatal("注入的领域程序没有被 SyncPrograms 落库（说明取数口径还是 builtinPrograms()）")
	}
	if !rec.Builtin {
		t.Error("注入的领域程序应标记 builtin")
	}
	// program_type / source_type 必须原样落库：这两列是资源链与组合的取值来源。
	if rec.ProgramType != "distributed" || rec.SourceType != "docker" {
		t.Errorf("注入程序的类型字段落库错误: program_type=%q source_type=%q", rec.ProgramType, rec.SourceType)
	}
}

// TestProgramPersistenceRoundTrip 验证落库后「重启」能重新加载（含环境与构建契约），
// 内置程序不因 DB 同步而丢失或重复。
func TestProgramPersistenceRoundTrip(t *testing.T) {
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	gin.SetMode(gin.TestMode)

	// 第一次启动：内置同步 + 用户注册
	reg1 := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	if err := SyncPrograms(reg1, repo); err != nil {
		t.Fatalf("首次同步失败: %v", err)
	}
	r1 := gin.New()
	NewProgramHandler(reg1, repo).Register(r1)
	if code, body := doProgramJSON(t, r1, http.MethodPost, "/programs", sampleProgramRequest("persisted-svc")); code != http.StatusCreated {
		t.Fatalf("创建期望 201，实际 %d: %s", code, string(body))
	}

	// 模拟重启：全新 Registry + 从 DB 同步
	reg2 := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	if err := SyncPrograms(reg2, repo); err != nil {
		t.Fatalf("重启同步失败: %v", err)
	}
	if !reg2.Exists("persisted-svc") {
		t.Fatalf("重启后用户程序丢失")
	}
	if got, want := len(reg2.Programs()), len(builtinPrograms())+1; got != want {
		t.Fatalf("重启后应有 %d 内置 + 1 用户程序，实际 %d", want-1, got)
	}
	envs := reg2.ProgramEnvironments("persisted-svc")
	if envs == nil || envs.Build == nil || envs.Build.Image != "golang:1.22" || envs.Build.MemLimitMB != 4096 {
		t.Fatalf("重启后环境配置丢失或失真: %+v", envs)
	}
	if envs.Runtime == nil || envs.Runtime.Network != "host" {
		t.Fatalf("重启后 runtime 环境字段失真: %+v", envs.Runtime)
	}
	spec := reg2.GetBuildSpec("persisted-svc")
	if spec == nil || spec.BuildCommand != "go build -o bin/app ./cmd/app" || spec.BuildTimeoutSeconds != 1800 {
		t.Fatalf("重启后构建契约丢失或失真: %+v", spec)
	}
	if info, ok := reg2.ProgramInfo("persisted-svc"); !ok || info.Builtin {
		t.Fatalf("重启后用户程序不应标记 builtin: %+v", info)
	}

	// 删除后重启不再出现
	r2 := gin.New()
	NewProgramHandler(reg2, repo).Register(r2)
	if code, body := doProgramJSON(t, r2, http.MethodDelete, "/programs/persisted-svc", nil); code != http.StatusNoContent {
		t.Fatalf("删除期望 204，实际 %d: %s", code, string(body))
	}
	reg3 := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	if err := SyncPrograms(reg3, repo); err != nil {
		t.Fatalf("第三次同步失败: %v", err)
	}
	if reg3.Exists("persisted-svc") {
		t.Fatalf("删除后重启仍加载到该程序")
	}
	if got, want := len(reg3.Programs()), len(builtinPrograms()); got != want {
		t.Fatalf("删除后应回到 %d 个内置程序，实际 %d", want, got)
	}
}

// TestBuiltinEnvironmentSurvivesRestart 验证「为内置 demo 配置的环境」重启后仍在，
// 且内置程序本身不会被 DB 记录覆盖丢字段。
func TestBuiltinEnvironmentSurvivesRestart(t *testing.T) {
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	gin.SetMode(gin.TestMode)

	reg1 := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	if err := SyncPrograms(reg1, repo); err != nil {
		t.Fatalf("首次同步失败: %v", err)
	}
	r1 := gin.New()
	NewProgramHandler(reg1, repo).Register(r1)
	req := ProgramRequest{
		Name:     "Go 示例程序（并行求和负载）",
		Minimize: []string{"cpu_seconds", "memory_bytes"},
		Workers:  32,
		Environments: &adapter.ProgramEnvironments{
			Build:   &adapter.Environment{Kind: adapter.EnvDocker, Image: "golang:1.22"},
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "go-demo:latest"},
			Client:  &adapter.Environment{Kind: adapter.EnvDocker, Image: "wrk:latest"},
		},
	}
	if code, body := doProgramJSON(t, r1, http.MethodPut, "/programs/go-demo", req); code != http.StatusOK {
		t.Fatalf("配置内置程序环境期望 200，实际 %d: %s", code, string(body))
	}

	reg2 := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	if err := SyncPrograms(reg2, repo); err != nil {
		t.Fatalf("重启同步失败: %v", err)
	}
	envs := reg2.ProgramEnvironments("go-demo")
	if envs == nil || envs.Runtime == nil || envs.Runtime.Image != "go-demo:latest" {
		t.Fatalf("重启后内置程序环境配置丢失: %+v", envs)
	}
	// 内置程序的代码声明字段仍以代码为准（零回归）
	if got := reg2.Name("go-demo"); got != "Go 示例程序（并行求和负载）" {
		t.Fatalf("内置程序名称被 DB 覆盖，实际 %q", got)
	}
	if got := reg2.Language("go-demo"); got != "Go" {
		t.Fatalf("内置程序语言被 DB 覆盖，实际 %q", got)
	}
	if got, want := len(reg2.Programs()), len(builtinPrograms()); got != want {
		t.Fatalf("内置程序数量应仍为 %d，实际 %d", want, got)
	}
}

// TestSyncProgramsPersistsBuiltinBuildSpec 守住「内置程序的构建契约必须落库」这条不变量。
//
// 真实事故：SyncPrograms 落库时把 BuildSpec 传成了 nil，DB 里所有内置程序的 build_spec
// 全是空。同一次进程内因为内存里还有代码默认值兜着，症状没显现；但只要内存是从 DB
// 重建的（重启、回读、集群内其它实例），SourceDir 就丢了 —— adapter.ContractWorkDir
// 退回 WorkDir，源码优化拼出的目标文件路径整体错位，报「源文件不存在: <repo>/index.js」。
//
// 本用例覆盖三件事：
//  1. 首次同步：内置程序的 build_spec 必须非空；
//  2. 历史空值修复：DB 里已被写成空 build_spec 的内置程序，下次同步要按代码补齐；
//  3. 用户改过的 build_spec 不得被代码覆盖（内置程序的构建契约用户可改）。
func TestSyncProgramsPersistsBuiltinBuildSpec(t *testing.T) {
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)

	// 1. 首次同步：js-demo 的 SourceDir 必须已经落库。
	reg := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	if err := SyncPrograms(reg, repo); err != nil {
		t.Fatalf("首次同步失败: %v", err)
	}
	row, gerr := repo.GetRegistryProgram("js-demo")
	if gerr != nil {
		t.Fatalf("读取 js-demo 记录失败: %v", gerr)
	}
	spec, _ := row.BuildSpec["source_dir"].(string)
	if filepath.ToSlash(spec) != "examples/js-demo" {
		t.Fatalf("js-demo 的 build_spec.source_dir 应落库为 examples/js-demo，实际 %v（这就是源码优化找不到源文件的根因）", row.BuildSpec)
	}

	// 2. 模拟历史脏数据：把 build_spec 清空，再次同步必须按代码补齐。
	if uerr := repo.UpdateRegistryProgramBuildSpec("js-demo", nil); uerr != nil {
		t.Fatalf("构造空 build_spec 失败: %v", uerr)
	}
	reg2 := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	if err := SyncPrograms(reg2, repo); err != nil {
		t.Fatalf("第二次同步失败: %v", err)
	}
	row2, _ := repo.GetRegistryProgram("js-demo")
	if spec2, _ := row2.BuildSpec["source_dir"].(string); filepath.ToSlash(spec2) != "examples/js-demo" {
		t.Fatalf("空 build_spec 应按代码回填，实际 %v", row2.BuildSpec)
	}
	if got := reg2.GetBuildSpec("js-demo"); got == nil || got.SourceDir == "" {
		t.Fatalf("内存里的构建契约也应恢复，实际 %+v", got)
	}

	// 3. 用户改过的构建契约不得被覆盖。
	custom := map[string]interface{}{"source_dir": "examples/js-demo", "build_command": "node build-custom.js"}
	if uerr := repo.UpdateRegistryProgramBuildSpec("js-demo", custom); uerr != nil {
		t.Fatalf("写入用户构建契约失败: %v", uerr)
	}
	reg3 := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t))
	if err := SyncPrograms(reg3, repo); err != nil {
		t.Fatalf("第三次同步失败: %v", err)
	}
	row3, _ := repo.GetRegistryProgram("js-demo")
	if cmd, _ := row3.BuildSpec["build_command"].(string); cmd != "node build-custom.js" {
		t.Fatalf("用户的构建契约被代码覆盖了，实际 %v", row3.BuildSpec)
	}
}

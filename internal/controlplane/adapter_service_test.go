package controlplane

import (
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/store"
)

// newStubAdapterService 构造「桩 Adapter 集合」上的治理服务（无 DB）。
//
// 断言只涉及 Core 的过滤/状态语义，与「内置集合由哪些产品组成」无关 ——
// 后者由 tests/controlplanewiring 的真实 Adapter 用例继续钉住（p1b-design §4.2）。
func newStubAdapterService(t *testing.T) *AdapterService {
	t.Helper()
	return NewAdapterService(stubAdapterRegistry(t), nil)
}

func TestAdapterServiceListAll(t *testing.T) {
	svc := newStubAdapterService(t)
	list := svc.List(AdapterFilter{})
	// 数量以桩集合为准（stubAdapterRegistry 的 4 个），避免数魔法数字。
	if want := len(stubAdapterRegistry(t).List()); len(list) != want {
		t.Fatalf("应返回 %d 个 Adapter，实际 %d", want, len(list))
	}
}

func TestAdapterServiceListFilters(t *testing.T) {
	svc := newStubAdapterService(t)

	if got := svc.List(AdapterFilter{Type: "domain"}); len(got) != 1 {
		t.Errorf("type=domain 应返回 1 个，实际 %d", len(got))
	}
	// language=cpp 命中 cpp-adapter 与 stub-domain-adapter（Language 归一匹配）。
	// 这条断言是「归一匹配」语义的唯一防线：桩集合里必须同时有一个 cpp 语言 Adapter
	// 与一个 cpp 领域 Adapter，否则它会因为「只命中 1 个」而失效。
	if got := svc.List(AdapterFilter{Language: "cpp"}); len(got) != 2 {
		t.Errorf("language=cpp 应返回 2 个，实际 %d", len(got))
	}
	if got := svc.List(AdapterFilter{Status: string(adapter.StatusEnabled)}); len(got) != len(stubAdapterRegistry(t).List()) {
		t.Errorf("status=enabled 应返回 %d 个，实际 %d", len(stubAdapterRegistry(t).List()), len(got))
	}
	if got := svc.List(AdapterFilter{Status: string(adapter.StatusDisabled)}); len(got) != 0 {
		t.Errorf("status=disabled 应返回 0 个，实际 %d", len(got))
	}
}

func TestAdapterServiceGet(t *testing.T) {
	svc := newStubAdapterService(t)
	info, err := svc.Get("go-adapter")
	if err != nil || info.AdapterID != "go-adapter" {
		t.Fatalf("Get(go-adapter) 失败: %v info=%v", err, info)
	}
	if info.Permissions != "内置（无隔离）" {
		t.Errorf("permissions 应为 内置（无隔离），实际 %s", info.Permissions)
	}
	if _, err := svc.Get("nope"); !errors.Is(err, adapter.ErrAdapterNotFound) {
		t.Errorf("Get(nope) 应返回 ErrAdapterNotFound，实际 %v", err)
	}
}

func TestAdapterServiceSetStatusDBUnavailable(t *testing.T) {
	svc := newStubAdapterService(t)
	if err := svc.SetStatus("go-adapter", adapter.StatusDisabled); !errors.Is(err, ErrDBUnavailable) {
		t.Errorf("repo 为 nil 应返回 ErrDBUnavailable，实际 %v", err)
	}
}

func TestAdapterServiceSetStatusInvalid(t *testing.T) {
	svc := newStubAdapterService(t)
	err := svc.SetStatus("go-adapter", adapter.AdapterStatus("bogus"))
	if err == nil {
		t.Fatal("非法状态应报错")
	}
	if errors.Is(err, ErrDBUnavailable) || errors.Is(err, adapter.ErrAdapterNotFound) {
		t.Errorf("非法状态不应被误判为 503/404: %v", err)
	}
}

func TestAdapterServiceSetStatusNotFound(t *testing.T) {
	svc := newStubAdapterService(t)
	if err := svc.SetStatus("nope", adapter.StatusDisabled); !errors.Is(err, adapter.ErrAdapterNotFound) {
		t.Errorf("未注册应返回 ErrAdapterNotFound，实际 %v", err)
	}
}

func TestAdapterServiceExternalBranch(t *testing.T) {
	areg := adapter.NewRegistry()
	pm := &adapter.PermissionManifest{AllowedOperations: []string{"discover", "inspect"}}
	m := &adapter.Manifest{
		AdapterID: "ext-1", Name: "Ext", Type: adapter.AdapterTypeDomain,
		Version: "1.0.0", SDKVersion: "1.0",
		Capabilities:       []string{adapter.CapProgramDiscovery},
		PermissionManifest: pm,
	}
	_ = areg.Register(stubAdapter{m: m})
	_ = areg.SetArtifactURI("ext-1", "/tmp/ext.tar.gz")
	_ = areg.SetErrorReason("ext-1", "healthz 超时")
	_ = areg.SetCompatibility("ext-1", &adapter.CompatibilityResult{
		SDKCompatible: true, OSCompatible: true, ArchCompatible: true,
		IsolationLevel: adapter.IsolationBestEffort,
	})

	svc := NewAdapterService(areg, nil)
	info, err := svc.Get("ext-1")
	if err != nil {
		t.Fatalf("Get(ext-1) 失败: %v", err)
	}
	if info.Source != "external" {
		t.Errorf("source 应为 external，实际 %s", info.Source)
	}
	if info.Permissions != "外部（受限子进程）" {
		t.Errorf("permissions 应为外部（受限子进程），实际 %s", info.Permissions)
	}
	if info.ArtifactURI != "/tmp/ext.tar.gz" {
		t.Errorf("artifact_uri 不匹配: %s", info.ArtifactURI)
	}
	if info.ErrorReason != "healthz 超时" {
		t.Errorf("error_reason 不匹配: %s", info.ErrorReason)
	}
	if info.PermissionManifest == nil {
		t.Error("外部插件 permission_manifest 不应为 nil")
	}
	if info.Compatibility == nil || info.Compatibility.IsolationLevel != adapter.IsolationBestEffort {
		t.Errorf("compatibility 不匹配: %+v", info.Compatibility)
	}

	// 内置插件仍为 builtin + 内置（无隔离）+ 无制品。
	builtin, err := svc.Get("go-adapter")
	if err == nil && builtin.Source != "builtin" {
		t.Errorf("内置 source 应为 builtin，实际 %s", builtin.Source)
	}
}

func TestAdapterServiceSetStatusIdempotent(t *testing.T) {
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	svc := NewAdapterService(stubAdapterRegistry(t), repo)
	if err := svc.SyncFromRegistry(); err != nil {
		t.Fatalf("SyncFromRegistry 失败: %v", err)
	}

	// 幂等：连续两次停用、连续两次启用均不报错。
	if err := svc.SetStatus("go-adapter", adapter.StatusDisabled); err != nil {
		t.Fatalf("首次停用失败: %v", err)
	}
	if err := svc.SetStatus("go-adapter", adapter.StatusDisabled); err != nil {
		t.Fatalf("重复停用应幂等: %v", err)
	}
	if st, _ := svc.areg.Status("go-adapter"); st != adapter.StatusDisabled {
		t.Fatalf("内存 status 应为 disabled，实际 %s", st)
	}
	if st, err := repo.GetAdapterStatus("go-adapter"); err != nil || st != "disabled" {
		t.Fatalf("DB status 应为 disabled，实际 %s err=%v", st, err)
	}
	if err := svc.SetStatus("go-adapter", adapter.StatusEnabled); err != nil {
		t.Fatalf("启用失败: %v", err)
	}
	if err := svc.SetStatus("go-adapter", adapter.StatusEnabled); err != nil {
		t.Fatalf("重复启用应幂等: %v", err)
	}
	if st, _ := svc.areg.Status("go-adapter"); st != adapter.StatusEnabled {
		t.Fatalf("内存 status 应为 enabled，实际 %s", st)
	}
}

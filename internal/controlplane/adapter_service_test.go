package controlplane

import (
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/store"
)

func newBuiltinAdapterService() *AdapterService {
	return NewAdapterService(bootstrap.Builtins(), nil)
}

func TestAdapterServiceListAll(t *testing.T) {
	svc := newBuiltinAdapterService()
	list := svc.List(AdapterFilter{})
	if len(list) != 6 {
		t.Fatalf("应返回 6 个 Adapter，实际 %d", len(list))
	}
}

func TestAdapterServiceListFilters(t *testing.T) {
	svc := newBuiltinAdapterService()

	if got := svc.List(AdapterFilter{Type: "domain"}); len(got) != 2 {
		t.Errorf("type=domain 应返回 2 个，实际 %d", len(got))
	}
	// language=cpp 命中 cpp-adapter 与 starrocks-adapter（Language 归一匹配）。
	if got := svc.List(AdapterFilter{Language: "cpp"}); len(got) != 2 {
		t.Errorf("language=cpp 应返回 2 个，实际 %d", len(got))
	}
	if got := svc.List(AdapterFilter{Status: string(adapter.StatusEnabled)}); len(got) != 6 {
		t.Errorf("status=enabled 应返回 6 个，实际 %d", len(got))
	}
	if got := svc.List(AdapterFilter{Status: string(adapter.StatusDisabled)}); len(got) != 0 {
		t.Errorf("status=disabled 应返回 0 个，实际 %d", len(got))
	}
}

func TestAdapterServiceGet(t *testing.T) {
	svc := newBuiltinAdapterService()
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
	svc := newBuiltinAdapterService()
	if err := svc.SetStatus("go-adapter", adapter.StatusDisabled); !errors.Is(err, ErrDBUnavailable) {
		t.Errorf("repo 为 nil 应返回 ErrDBUnavailable，实际 %v", err)
	}
}

func TestAdapterServiceSetStatusInvalid(t *testing.T) {
	svc := newBuiltinAdapterService()
	err := svc.SetStatus("go-adapter", adapter.AdapterStatus("bogus"))
	if err == nil {
		t.Fatal("非法状态应报错")
	}
	if errors.Is(err, ErrDBUnavailable) || errors.Is(err, adapter.ErrAdapterNotFound) {
		t.Errorf("非法状态不应被误判为 503/404: %v", err)
	}
}

func TestAdapterServiceSetStatusNotFound(t *testing.T) {
	svc := newBuiltinAdapterService()
	if err := svc.SetStatus("nope", adapter.StatusDisabled); !errors.Is(err, adapter.ErrAdapterNotFound) {
		t.Errorf("未注册应返回 ErrAdapterNotFound，实际 %v", err)
	}
}

func TestAdapterServiceSetStatusIdempotent(t *testing.T) {
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	svc := NewAdapterService(bootstrap.Builtins(), repo)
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

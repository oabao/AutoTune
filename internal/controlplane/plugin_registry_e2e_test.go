package controlplane

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/store"
)

// newPluginE2ERepo 构造 controlplane 专用测试库（与 store 并行测试分库隔离）。
func newPluginE2ERepo(t *testing.T) *store.Repository {
	t.Helper()
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	return store.NewRepository(db)
}

// TestPluginRegistryE2E 覆盖端到端闭环：
// 启动落库 → 停用 → Resolve 降级 → 缓存失效 → 重启读 status → 重新启用恢复。
//
// 用桩集合而不是真实内置集合：这里被测的是**状态机**，Adapter ID 只是「哪个被停用
// 与被解析」的键，产品身份不参与任何语义（p1b-design §3.9）。真实内置集合的
// 组成事实由 tests/controlplanewiring 的用例继续钉住。
func TestPluginRegistryE2E(t *testing.T) {
	repo := newPluginE2ERepo(t)

	// 启动：桩 Adapter 集合 → upsert 落库 + DB status 覆盖内存态。
	areg := stubAdapterRegistry(t)
	svc := NewAdapterService(areg, repo)
	if err := svc.SyncFromRegistry(); err != nil {
		t.Fatalf("SyncFromRegistry 失败: %v", err)
	}

	statuses, err := repo.ListAdapterStatuses()
	if err != nil {
		t.Fatalf("ListAdapterStatuses 失败: %v", err)
	}
	if want := len(stubAdapterRegistry(t).List()); len(statuses) != want {
		t.Fatalf("应落库 %d 个 Adapter，实际 %d", want, len(statuses))
	}
	for id, st := range statuses {
		if st != string(adapter.StatusEnabled) {
			t.Errorf("%s 初始 status 应为 enabled，实际 %s", id, st)
		}
	}

	// 缓存生效：先解析桩领域程序成功。
	reg := NewRegistryWithAdapters(t.TempDir(), t.TempDir(), areg, stubProgramDecls()...)
	if _, err := reg.Resolve("stub-domain-program"); err != nil {
		t.Fatalf("停用前 Resolve(stub-domain-program) 应成功: %v", err)
	}

	// 停用 stub-domain-adapter 并失效缓存。
	if err := svc.SetStatus("stub-domain-adapter", adapter.StatusDisabled); err != nil {
		t.Fatalf("停用失败: %v", err)
	}
	reg.InvalidateResolutions()

	// 停用后 Resolve 应降级报错。
	if _, err := reg.Resolve("stub-domain-program"); err == nil {
		t.Fatalf("停用后 Resolve(stub-domain-program) 应报错")
	}
	// 纯语言程序不受影响。
	if _, err := reg.Resolve("go-demo"); err != nil {
		t.Fatalf("停用领域 Adapter 后 go-demo 仍应成功: %v", err)
	}

	// DB 持久化 status 应为 disabled。
	if st, err := repo.GetAdapterStatus("stub-domain-adapter"); err != nil || st != "disabled" {
		t.Fatalf("DB status 应为 disabled，实际 %s err=%v", st, err)
	}

	// 重启：新建内存态 + 重新 SyncFromRegistry，DB status 覆盖内存态。
	areg2 := stubAdapterRegistry(t)
	svc2 := NewAdapterService(areg2, repo)
	if err := svc2.SyncFromRegistry(); err != nil {
		t.Fatalf("重启 SyncFromRegistry 失败: %v", err)
	}
	st, err := areg2.Status("stub-domain-adapter")
	if err != nil || st != adapter.StatusDisabled {
		t.Fatalf("重启后 stub-domain-adapter status 应为 disabled，实际 %s err=%v", st, err)
	}

	// 重新启用后恢复解析。
	if err := svc2.SetStatus("stub-domain-adapter", adapter.StatusEnabled); err != nil {
		t.Fatalf("启用失败: %v", err)
	}
	reg2 := NewRegistryWithAdapters(t.TempDir(), t.TempDir(), areg2, stubProgramDecls()...)
	reg2.InvalidateResolutions()
	if _, err := reg2.Resolve("stub-domain-program"); err != nil {
		t.Fatalf("启用后 Resolve(stub-domain-program) 应成功: %v", err)
	}
}

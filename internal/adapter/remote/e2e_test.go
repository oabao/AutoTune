package remote

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/store"
)

// buildE2EArtifact 打包一个真实可运行的测试插件制品（domain 型，entrypoint=编译后的 Go 插件）。
func buildE2EArtifact(t *testing.T, dir, adapterID, sdkVersion string, ops []string) string {
	t.Helper()
	pluginBin := buildTestPlugin(t)
	binData, err := os.ReadFile(pluginBin)
	if err != nil {
		t.Fatalf("读取插件二进制失败: %v", err)
	}
	manifest := `{
		"adapter_id": "` + adapterID + `",
		"name": "E2E Remote Adapter",
		"type": "domain",
		"version": "1.0.0",
		"sdk_version": "` + sdkVersion + `",
		"capability_level": "L1",
		"capabilities": ["program_discovery"],
		"supported_program_types": ["cli"],
		"runtime_requirements": {
			"supported_os": ["` + runtime.GOOS + `"],
			"supported_architectures": ["` + runtime.GOARCH + `"]
		},
		"permission_manifest": {"allowed_operations": [` + joinQuoted(ops) + `]},
		"entrypoint": "plugin"
	}`
	artifact := dir + "/e2e.tar.gz"
	writeTarGz(t, artifact, map[string]tarFile{
		"manifest.json": {data: []byte(manifest)},
		"plugin":        {data: binData, mode: 0o755},
	})
	return artifact
}

// TestManagerRegisterE2E 端到端：注册 → ResolveDomainByID → 调用真实 Result → 越权拦截 + 审计。
func TestManagerRegisterE2E(t *testing.T) {
	dir := t.TempDir()
	var auditCalls []string
	m := NewManager(ManagerConfig{
		ArtifactsDir: dir + "/plugins",
		Runtime: adapter.RuntimeInfo{
			OS:           runtime.GOOS,
			Architecture: runtime.GOARCH,
			SDKVersion:   adapter.CurrentSDKVersion,
		},
		ReadyTimeout: 5 * time.Second,
		Audit: func(action, resource, result, detail string) {
			auditCalls = append(auditCalls, action+"|"+resource+"|"+result+"|"+detail)
		},
	}, nil)
	areg := adapter.NewRegistry()

	artifact := buildE2EArtifact(t, dir, "remote-e2e-adapter", "1.0", []string{"discover", "inspect", "health_check"})
	mf, err := m.Register(areg, RegisterSpec{AdapterID: "remote-e2e-adapter", ArtifactURI: artifact})
	if err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if mf == nil || mf.PermissionManifest == nil {
		t.Fatal("注册成功应返回含 PermissionManifest 的 manifest")
	}
	defer m.Stop("remote-e2e-adapter")

	// 命中 ResolveDomainByID。
	a, rm, err := areg.ResolveDomainByID("remote-e2e-adapter")
	if err != nil {
		t.Fatalf("ResolveDomainByID 失败: %v", err)
	}
	if rm.AdapterID != "remote-e2e-adapter" {
		t.Fatalf("解析到错误 adapter: %s", rm.AdapterID)
	}

	// 调用已授权方法返回真实 Result。
	res, err := a.Discover(&adapter.Context{ProgramID: "p"})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("Discover 应成功: res=%+v err=%v", res, err)
	}
	if v, _ := res.Data["remote"].(bool); !v {
		t.Fatalf("Discover 数据应由真实插件返回: %+v", res.Data)
	}

	// 越权调用（apply_configuration 不在白名单）被拦截并写审计。
	denied, err := a.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{"x": 1})
	if err != nil {
		t.Fatalf("越权应返回结构化失败而非 error: %v", err)
	}
	if denied.Status != adapter.StatusFailed || !strings.Contains(denied.Error, "permission denied") {
		t.Fatalf("越权应返回 permission denied: %+v", denied)
	}
	if len(auditCalls) != 1 || auditCalls[0] != "adapter.permission_denied|remote-e2e-adapter|DENIED|apply_configuration" {
		t.Fatalf("越权应写审计: %v", auditCalls)
	}
}

// TestManagerRegisterDynamicFailure 拉起后 healthz 超时 → error + error_reason。
func TestManagerRegisterDynamicFailure(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(ManagerConfig{
		ArtifactsDir: dir + "/plugins",
		Runtime: adapter.RuntimeInfo{
			OS:           runtime.GOOS,
			Architecture: runtime.GOARCH,
			SDKVersion:   adapter.CurrentSDKVersion,
		},
		ReadyTimeout: 1 * time.Second,
	}, nil)
	areg := adapter.NewRegistry()

	manifest := `{
		"adapter_id": "remote-fail-adapter",
		"name": "Fail",
		"type": "domain",
		"version": "1.0.0",
		"sdk_version": "1.0",
		"capabilities": ["program_discovery"],
		"runtime_requirements": {
			"supported_os": ["` + runtime.GOOS + `"],
			"supported_architectures": ["` + runtime.GOARCH + `"]
		},
		"permission_manifest": {"allowed_operations": ["discover"]},
		"entrypoint": "plugin"
	}`
	artifact := dir + "/fail.tar.gz"
	writeTarGz(t, artifact, map[string]tarFile{
		"manifest.json": {data: []byte(manifest)},
		"plugin":        {data: []byte("#!/bin/sh\nexit 1\n"), mode: 0o755},
	})

	mf, err := m.Register(areg, RegisterSpec{AdapterID: "remote-fail-adapter", ArtifactURI: artifact})
	if err == nil {
		t.Fatal("动态失败应返回 error")
	}
	if mf == nil {
		t.Fatal("动态失败也应返回 manifest")
	}
	st, _ := areg.Status("remote-fail-adapter")
	if st != adapter.StatusError {
		t.Fatalf("动态失败状态应为 error，实际 %s", st)
	}
	if reason := areg.ErrorReason("remote-fail-adapter"); reason == "" {
		t.Fatal("动态失败应持久化 error_reason")
	}
}

// TestManagerReloadPersisted 跨重启恢复：注册落库 → 新 Manager + 新 Registry Reload → 恢复可解析。
func TestManagerReloadPersisted(t *testing.T) {
	repo := newRemoteRepo(t)
	dir := t.TempDir()

	mkManager := func() *Manager {
		return NewManager(ManagerConfig{
			ArtifactsDir: dir + "/plugins",
			Runtime: adapter.RuntimeInfo{
				OS:           runtime.GOOS,
				Architecture: runtime.GOARCH,
				SDKVersion:   adapter.CurrentSDKVersion,
			},
			ReadyTimeout: 5 * time.Second,
		}, repo)
	}

	areg := adapter.NewRegistry()
	m := mkManager()
	artifact := buildE2EArtifact(t, dir, "remote-reload-adapter", "1.0", []string{"discover", "inspect", "health_check"})
	if _, err := m.Register(areg, RegisterSpec{AdapterID: "remote-reload-adapter", ArtifactURI: artifact}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	// 模拟进程退出（重启前的清理）。
	if err := m.Stop("remote-reload-adapter"); err != nil {
		t.Fatalf("停止失败: %v", err)
	}

	// 重启：新 Registry + 新 Manager，从 DB Reload。
	areg2 := adapter.NewRegistry()
	m2 := mkManager()
	defer m2.Stop("remote-reload-adapter")
	if err := m2.ReloadPersisted(areg2); err != nil {
		t.Fatalf("ReloadPersisted 失败: %v", err)
	}

	a, _, err := areg2.ResolveDomainByID("remote-reload-adapter")
	if err != nil {
		t.Fatalf("重载后 ResolveDomainByID 失败: %v", err)
	}
	res, err := a.Discover(&adapter.Context{})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("重载后调用失败: res=%+v err=%v", res, err)
	}
}

// TestManagerReloadPersistedDegradedToError 制品失效且 DB 为 enabled 时，Reload 应降级 error 并写 error_reason。
func TestManagerReloadPersistedDegradedToError(t *testing.T) {
	repo := newRemoteRepo(t)
	dir := t.TempDir()
	mkManager := func() *Manager {
		return NewManager(ManagerConfig{
			ArtifactsDir: dir + "/plugins",
			Runtime: adapter.RuntimeInfo{
				OS:           runtime.GOOS,
				Architecture: runtime.GOARCH,
				SDKVersion:   adapter.CurrentSDKVersion,
			},
			ReadyTimeout: 5 * time.Second,
		}, repo)
	}

	areg := adapter.NewRegistry()
	m := mkManager()
	artifact := buildE2EArtifact(t, dir, "remote-degrade-adapter", "1.0", []string{"discover", "inspect", "health_check"})
	if _, err := m.Register(areg, RegisterSpec{AdapterID: "remote-degrade-adapter", ArtifactURI: artifact}); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if err := m.Stop("remote-degrade-adapter"); err != nil {
		t.Fatalf("停止失败: %v", err)
	}
	// 删除制品文件，模拟重启后 artifact_uri 失效。
	if err := os.Remove(artifact); err != nil {
		t.Fatalf("删除制品失败: %v", err)
	}

	areg2 := adapter.NewRegistry()
	m2 := mkManager()
	if err := m2.ReloadPersisted(areg2); err != nil {
		t.Fatalf("ReloadPersisted 失败: %v", err)
	}
	st, _ := areg2.Status("remote-degrade-adapter")
	if st != adapter.StatusError {
		t.Fatalf("制品失效且 DB 为 enabled 时应降级 error，实际 %s", st)
	}
	if reason := areg2.ErrorReason("remote-degrade-adapter"); reason == "" {
		t.Fatal("降级 error 应写 error_reason")
	}
}

// newRemoteRepo 连接 remote 专用测试库；不存在则尝试创建（Postgres 未就绪则 skip）。
func newRemoteRepo(t *testing.T) *store.Repository {
	t.Helper()
	db, err := store.Open(store.TestDSNRemote)
	if err != nil {
		admin, aerr := store.Open(store.DefaultDSN)
		if aerr != nil {
			t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
		}
		_ = admin.Exec("CREATE DATABASE rsi_test_remote").Error
		if sqlDB, e := admin.DB(); e == nil {
			_ = sqlDB.Close()
		}
		db, err = store.Open(store.TestDSNRemote)
		if err != nil {
			t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
		}
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	return store.NewRepository(db)
}

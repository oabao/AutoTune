package remote

import (
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// writeDemoArtifact 写一个最小合法的外部插件制品（entrypoint 为可执行空文件）。
// 用于触发静态校验路径（不真正 spawn）。
func writeDemoArtifact(t *testing.T, dir, adapterID, sdkVersion string, osList, archList []string, ops []string) string {
	t.Helper()
	manifest := `{
		"adapter_id": "` + adapterID + `",
		"name": "demo",
		"type": "domain",
		"version": "1.0.0",
		"sdk_version": "` + sdkVersion + `",
		"capability_level": "L1",
		"capabilities": ["program_discovery"],
		"supported_program_types": ["cli"],
		"runtime_requirements": {
			"supported_os": [` + joinQuoted(osList) + `],
			"supported_architectures": [` + joinQuoted(archList) + `]
		},
		"permission_manifest": {"allowed_operations": [` + joinQuoted(ops) + `]},
		"entrypoint": "plugin"
	}`
	artifact := dir + "/demo.tar.gz"
	writeTarGz(t, artifact, map[string]tarFile{
		"manifest.json": {data: []byte(manifest)},
		"plugin":        {data: []byte("#!/bin/sh\nexit 0\n"), mode: 0o755},
	})
	return artifact
}

func joinQuoted(list []string) string {
	out := ""
	for i, s := range list {
		if i > 0 {
			out += ","
		}
		out += `"` + s + `"`
	}
	return out
}

func newTestManager(artifactsDir string) *Manager {
	return NewManager(ManagerConfig{
		ArtifactsDir: artifactsDir,
		Runtime: adapter.RuntimeInfo{
			OS:           "darwin",
			Architecture: "amd64",
			SDKVersion:   adapter.CurrentSDKVersion,
		},
		HTTPTimeout: 0,
	}, nil)
}

func TestManagerRegisterStaticCompatRejected(t *testing.T) {
	dir := t.TempDir()
	m := newTestManager(dir)
	areg := adapter.NewRegistry()

	// SDK 主版本不匹配（2.0 vs 1.0）。
	artifact := writeDemoArtifact(t, dir, "remote-demo", "2.0", []string{"darwin"}, []string{"amd64"}, []string{"discover"})
	if _, err := m.Register(areg, RegisterSpec{AdapterID: "remote-demo", ArtifactURI: artifact}); err == nil || !strings.Contains(err.Error(), "SDK 版本不兼容") {
		t.Fatalf("SDK 主版本不匹配应 400 拒绝，实际 %v", err)
	}
	if _, err := areg.GetManifest("remote-demo"); err == nil {
		t.Fatal("静态拒绝后不应落库/进内存")
	}
}

func TestManagerRegisterMissingOSArchRejected(t *testing.T) {
	dir := t.TempDir()
	m := newTestManager(dir)
	areg := adapter.NewRegistry()

	// 未声明 OS（supported_os 为空）。
	artifact := writeDemoArtifact(t, dir, "remote-demo", "1.0", []string{}, []string{"amd64"}, []string{"discover"})
	if _, err := m.Register(areg, RegisterSpec{AdapterID: "remote-demo", ArtifactURI: artifact}); err == nil || !strings.Contains(err.Error(), "必须声明 OS/架构") {
		t.Fatalf("未声明 OS 应拒绝，实际 %v", err)
	}
}

func TestManagerRegisterOSMismatchRejected(t *testing.T) {
	dir := t.TempDir()
	m := newTestManager(dir)
	areg := adapter.NewRegistry()

	artifact := writeDemoArtifact(t, dir, "remote-demo", "1.0", []string{"linux"}, []string{"amd64"}, []string{"discover"})
	if _, err := m.Register(areg, RegisterSpec{AdapterID: "remote-demo", ArtifactURI: artifact}); err == nil || !strings.Contains(err.Error(), "OS 不兼容") {
		t.Fatalf("OS 不匹配应拒绝，实际 %v", err)
	}
}

func TestManagerRegisterDuplicateRejected(t *testing.T) {
	dir := t.TempDir()
	m := newTestManager(dir)
	areg := adapter.NewRegistry()
	// 预置同名 manifest 模拟已存在。
	_ = areg.Register(stubAdapter{id: "remote-demo"})

	artifact := writeDemoArtifact(t, dir, "remote-demo", "1.0", []string{"darwin"}, []string{"amd64"}, []string{"discover"})
	if _, err := m.Register(areg, RegisterSpec{AdapterID: "remote-demo", ArtifactURI: artifact}); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("重复注册应拒绝，实际 %v", err)
	}
}

func TestManagerRegisterOciRejected(t *testing.T) {
	m := newTestManager(t.TempDir())
	if _, err := m.Register(adapter.NewRegistry(), RegisterSpec{AdapterID: "x", ArtifactURI: "oci://foo/bar"}); err == nil || !strings.Contains(err.Error(), "不支持") {
		t.Fatalf("oci:// 应拒绝，实际 %v", err)
	}
}

func TestNormalizeArtifactURI(t *testing.T) {
	if got := normalizeArtifactURI("oci://foo/bar"); got != "oci://foo/bar" {
		t.Errorf("oci:// 应原样保留，实际 %s", got)
	}
	if got := normalizeArtifactURI(""); got != "" {
		t.Errorf("空串应原样保留，实际 %s", got)
	}
	want, _ := filepath.Abs("x.tar.gz")
	if got := normalizeArtifactURI("x.tar.gz"); got != want {
		t.Errorf("相对路径应归一化绝对路径：got=%s want=%s", got, want)
	}
	if got := normalizeArtifactURI(want); got != want {
		t.Errorf("绝对路径应保持不变：got=%s want=%s", got, want)
	}
}

// stubAdapter 是一个最小 Adapter stub（仅用于占位已存在条目，不属于生产代码）。
type stubAdapter struct{ id string }

func (s stubAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID: s.id, Version: "1.0.0", SDKVersion: "1.0",
		Type: adapter.AdapterTypeDomain, Capabilities: []string{adapter.CapProgramDiscovery},
	}
}
func (s stubAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (s stubAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

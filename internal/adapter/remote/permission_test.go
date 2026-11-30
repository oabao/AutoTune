package remote

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

func TestValidatePermissionManifestOK(t *testing.T) {
	pm := &adapter.PermissionManifest{
		AllowedOperations: []string{"discover", "inspect"},
		NetworkAccess:     adapter.NetworkNone,
		Filesystem: adapter.FilesystemPermissions{
			ReadOnly:  []string{"/data"},
			ReadWrite: []string{"/workspace"},
			Deny:      []string{"/etc"},
		},
		ResourceLimits: &adapter.ResourceLimits{MemoryMB: 256, CPUCores: 1, TimeoutSeconds: 30},
	}
	if err := ValidatePermissionManifest(pm); err != nil {
		t.Fatalf("合法清单不应报错: %v", err)
	}
	// 平台兜底 deny 合并。
	found := false
	for _, p := range pm.Filesystem.Deny {
		if p == "/proc" {
			found = true
		}
	}
	if !found {
		t.Fatalf("deny 应合并平台兜底路径，实际 %v", pm.Filesystem.Deny)
	}
}

func TestValidatePermissionManifestUnknownOperation(t *testing.T) {
	pm := &adapter.PermissionManifest{AllowedOperations: []string{"hack_the_planet"}}
	if err := ValidatePermissionManifest(pm); err == nil || !strings.Contains(err.Error(), "非法操作名") {
		t.Fatalf("非法操作名应报错，实际 %v", err)
	}
}

func TestValidatePermissionManifestEmptyOperations(t *testing.T) {
	pm := &adapter.PermissionManifest{}
	if err := ValidatePermissionManifest(pm); err == nil || !strings.Contains(err.Error(), "不能为空") {
		t.Fatalf("空白名单应报错，实际 %v", err)
	}
}

func TestValidatePermissionManifestAllowlistNeedsHosts(t *testing.T) {
	pm := &adapter.PermissionManifest{
		AllowedOperations: []string{"discover"},
		NetworkAccess:     adapter.NetworkAllowlist,
	}
	if err := ValidatePermissionManifest(pm); err == nil || !strings.Contains(err.Error(), "allowed_hosts") {
		t.Fatalf("allowlist 无主机应报错，实际 %v", err)
	}
}

func TestValidatePermissionManifestPathConflict(t *testing.T) {
	pm := &adapter.PermissionManifest{
		AllowedOperations: []string{"discover"},
		Filesystem: adapter.FilesystemPermissions{
			ReadOnly:  []string{"/data"},
			ReadWrite: []string{"/data"},
		},
	}
	if err := ValidatePermissionManifest(pm); err == nil || !strings.Contains(err.Error(), "路径冲突") {
		t.Fatalf("read_only/read_write 冲突应报错，实际 %v", err)
	}
}

func TestValidatePermissionManifestBadResource(t *testing.T) {
	pm := &adapter.PermissionManifest{
		AllowedOperations: []string{"discover"},
		ResourceLimits:    &adapter.ResourceLimits{MemoryMB: -1},
	}
	if err := ValidatePermissionManifest(pm); err == nil || !strings.Contains(err.Error(), "memory_mb") {
		t.Fatalf("非法资源上限应报错，实际 %v", err)
	}
}

func TestValidatePermissionManifestZeroResourceRejected(t *testing.T) {
	pm := &adapter.PermissionManifest{
		AllowedOperations: []string{"discover"},
		ResourceLimits:    &adapter.ResourceLimits{MemoryMB: 0, CPUCores: 1, TimeoutSeconds: 30},
	}
	if err := ValidatePermissionManifest(pm); err == nil || !strings.Contains(err.Error(), "memory_mb") {
		t.Fatalf("resource_limits.memory_mb=0 应拒绝，实际 %v", err)
	}
}

func TestValidatePermissionManifestOmittedResourceAllowed(t *testing.T) {
	pm := &adapter.PermissionManifest{
		AllowedOperations: []string{"discover"},
		ResourceLimits:    nil, // 省略 resource_limits 应允许，缺省用平台默认值。
	}
	if err := ValidatePermissionManifest(pm); err != nil {
		t.Fatalf("省略 resource_limits 应允许，实际 %v", err)
	}
}

func TestPermissionManifestAllows(t *testing.T) {
	pm := &adapter.PermissionManifest{AllowedOperations: []string{"discover"}}
	if !pm.Allows(adapter.OpDiscover) {
		t.Error("discover 应在白名单")
	}
	if !pm.Allows(adapter.OpDescribe) {
		t.Error("describe 应恒放行")
	}
	if pm.Allows(adapter.OpStart) {
		t.Error("start 不在白名单应拒绝")
	}
	var nilPM *adapter.PermissionManifest
	if !nilPM.Allows(adapter.OpDescribe) {
		t.Error("describe 对 nil 清单也应放行")
	}
	if nilPM.Allows(adapter.OpStart) {
		t.Error("nil 清单对其它操作应拒绝")
	}
}

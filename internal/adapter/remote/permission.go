package remote

import (
	"errors"
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
)

// MandatoryDenyPaths 是平台强制兜底 deny 集合（即使插件未声明也合并）。
// 对齐 §9 安全隔离：/etc、/root、docker.sock、/proc、/sys 恒拒绝。
var MandatoryDenyPaths = []string{"/etc", "/root", "/var/run/docker.sock", "/proc", "/sys"}

// validOperation 判断操作名是否属于 12 方法集合。
func validOperation(op string) bool {
	for _, o := range adapter.AllOperations {
		if o == op {
			return true
		}
	}
	return false
}

// ValidatePermissionManifest 注册时静态校验权限清单，并合并平台 deny 兜底。
//
// 校验点（strict schema 由 JSON 解码 DisallowUnknownFields 保证，见 artifact.go）：
//   - allowed_operations 非空且取值 ∈ 12 方法集合；
//   - network_access ∈ {none, localhost, allowlist}；allowlist 必须非空 allowed_hosts；
//   - filesystem：read_only ∩ read_write ∩ deny = ∅（路径冲突拒绝）；
//   - resource_limits：memory_mb/cpu_cores/timeout_seconds > 0 且上限有界；
//   - 合并 MandatoryDenyPaths。
func ValidatePermissionManifest(pm *adapter.PermissionManifest) error {
	if pm == nil {
		return errors.New("permission_manifest 不能为空")
	}
	if len(pm.AllowedOperations) == 0 {
		return errors.New("permission_manifest.allowed_operations 不能为空")
	}
	seen := make(map[string]bool, len(pm.AllowedOperations))
	for _, op := range pm.AllowedOperations {
		if !validOperation(op) {
			return fmt.Errorf("permission_manifest.allowed_operations 非法操作名 %q", op)
		}
		if seen[op] {
			return fmt.Errorf("permission_manifest.allowed_operations 重复 %q", op)
		}
		seen[op] = true
	}

	switch pm.NetworkAccess {
	case "", adapter.NetworkNone, adapter.NetworkLocalhost, adapter.NetworkAllowlist:
	default:
		return fmt.Errorf("permission_manifest.network_access 非法取值 %q", pm.NetworkAccess)
	}
	if pm.NetworkAccess == adapter.NetworkAllowlist && len(pm.AllowedHosts) == 0 {
		return errors.New("permission_manifest.network_access=allowlist 必须声明 allowed_hosts")
	}

	if err := validateFilesystem(&pm.Filesystem); err != nil {
		return err
	}
	if err := validateResourceLimits(pm.ResourceLimits); err != nil {
		return err
	}

	// 合并平台强制兜底 deny（去重）。
	pm.Filesystem.Deny = mergeUnique(pm.Filesystem.Deny, MandatoryDenyPaths)
	return nil
}

// validateFilesystem 校验只读/可写/拒绝三类路径两两无交集。
func validateFilesystem(fs *adapter.FilesystemPermissions) error {
	if fs == nil {
		return nil
	}
	ro := setOf(fs.ReadOnly)
	rw := setOf(fs.ReadWrite)
	deny := setOf(fs.Deny)
	for p := range ro {
		if rw[p] {
			return fmt.Errorf("filesystem 路径冲突: %q 同时声明 read_only 与 read_write", p)
		}
		if deny[p] {
			return fmt.Errorf("filesystem 路径冲突: %q 同时声明 read_only 与 deny", p)
		}
	}
	for p := range rw {
		if deny[p] {
			return fmt.Errorf("filesystem 路径冲突: %q 同时声明 read_write 与 deny", p)
		}
	}
	return nil
}

// validateResourceLimits 校验资源上限数值合法且有界。
// 省略（rl == nil）允许，使用平台默认值；出现时各项必须 > 0。
func validateResourceLimits(rl *adapter.ResourceLimits) error {
	if rl == nil {
		return nil
	}
	if rl.MemoryMB <= 0 {
		return errors.New("resource_limits.memory_mb 必须 > 0")
	}
	if rl.CPUCores <= 0 {
		return errors.New("resource_limits.cpu_cores 必须 > 0")
	}
	if rl.TimeoutSeconds <= 0 {
		return errors.New("resource_limits.timeout_seconds 必须 > 0")
	}
	// 上限有界，防资源滥用。
	if rl.MemoryMB > 65536 {
		return errors.New("resource_limits.memory_mb 超过上限 65536MB")
	}
	if rl.CPUCores > 1024 {
		return errors.New("resource_limits.cpu_cores 超过上限 1024")
	}
	if rl.TimeoutSeconds > 86400 {
		return errors.New("resource_limits.timeout_seconds 超过上限 86400s")
	}
	return nil
}

func setOf(list []string) map[string]bool {
	out := make(map[string]bool, len(list))
	for _, p := range list {
		p = strings.TrimSpace(p)
		if p != "" {
			out[p] = true
		}
	}
	return out
}

func mergeUnique(a, b []string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, p := range append(a, b...) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

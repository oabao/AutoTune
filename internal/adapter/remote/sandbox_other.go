//go:build !linux

package remote

import (
	"os/exec"

	"rsi-platform/internal/adapter"
)

// sandboxIsolation 返回当前宿主的隔离级别：非 Linux 一律 best_effort（无 namespace/uid 切换能力）。
func sandboxIsolation() string {
	return adapter.IsolationBestEffort
}

// prepareSandbox 非 Linux 无资源限制能力，no-op（隔离层降级 best_effort，不拒绝加载）。
func prepareSandbox(cmd *exec.Cmd, pm adapter.PermissionManifest) {}

// applyResourceLimits 非 Linux 尽力而为：no-op（不阻断加载）。
func applyResourceLimits(pid int, pm adapter.PermissionManifest) error { return nil }

//go:build linux

package remote

import (
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"

	"rsi-platform/internal/adapter"
)

// sandboxIsolation 返回当前宿主的隔离级别：
// Linux + root（可 uid 切换 + rlimit）→ process_sandbox；其余 → best_effort。
func sandboxIsolation() string {
	if os.Geteuid() == 0 {
		return adapter.IsolationProcessSandbox
	}
	return adapter.IsolationBestEffort
}

// prepareSandbox 在 spawn 前设置 SysProcAttr（低权限用户切换）。
func prepareSandbox(cmd *exec.Cmd, pm adapter.PermissionManifest) {
	if os.Geteuid() != 0 {
		return // 非 root 无法降权，同用户运行（best_effort）
	}
	if u, err := user.Lookup("nobody"); err == nil {
		uid, err1 := strconv.Atoi(u.Uid)
		gid, err2 := strconv.Atoi(u.Gid)
		if err1 == nil && err2 == nil {
			if cmd.SysProcAttr == nil {
				cmd.SysProcAttr = &syscall.SysProcAttr{}
			}
			cmd.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
		}
	}
}

// applyResourceLimits 对已 spawn 的子进程尽力设置资源上限（unix.Prlimit）。
// 失败不影响加载（尽力而为 + 降级可见）。
func applyResourceLimits(pid int, pm adapter.PermissionManifest) error {
	if pm.ResourceLimits != nil && pm.ResourceLimits.MemoryMB > 0 {
		limit := uint64(pm.ResourceLimits.MemoryMB) * 1024 * 1024
		if err := unix.Prlimit(pid, unix.RLIMIT_AS, &unix.Rlimit{Cur: limit, Max: limit}, nil); err != nil {
			return err
		}
	}
	// 进程数 / 文件描述符有界（防 fork bomb / fd 耗尽）。
	_ = unix.Prlimit(pid, unix.RLIMIT_NPROC, &unix.Rlimit{Cur: 64, Max: 64}, nil)
	_ = unix.Prlimit(pid, unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: 256, Max: 256}, nil)
	return nil
}

// Package sandbox 实现实验执行隔离（D04 §6、§7）。
//
// MVP 边界（诚实声明）：
//   - 真实强制：执行超时（context + 进程组 kill）、工作目录隔离、子进程隔离、CPU/MaxRSS 采集。
//   - 检测式：内存上限在执行后依据真实 MaxRSS 判定超限（非 cgroup 强制）。
//   - 字段预留：CPU 配额 / Disk / PID / Network 在本机（darwin）无 cgroup/namespace，
//     参数已建模，真实强制在部署层（D08/P8）落地，本阶段仅记录。
package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"syscall"
	"time"
)

// Limits 是实验资源限制（D04 §6.2）。
type Limits struct {
	CPUQuota       float64 `json:"cpu_quota"`        // 核数（cgroup 参数，本机仅记录）
	MemoryLimitMB  int64   `json:"memory_limit_mb"`  // 内存上限（检测式）
	DiskLimitMB    int64   `json:"disk_limit_mb"`    // 磁盘上限（预留）
	PIDLimit       int     `json:"pid_limit"`        // PID 上限（预留）
	NetworkAllowed bool    `json:"network_allowed"`  // 是否允许网络（预留）
	TimeoutSeconds int     `json:"timeout_seconds"`  // 执行超时（真实强制）
	ReadOnlyRootFS bool    `json:"read_only_rootfs"` // 只读根（预留，需 mount namespace）
}

// Result 是沙箱执行的结构化结果。
type Result struct {
	ExitCode   int     `json:"exit_code"`
	Stdout     string  `json:"stdout"`
	Stderr     string  `json:"stderr"`
	CPUSeconds float64 `json:"cpu_seconds"`
	MaxRSSKB   int64   `json:"max_rss_kb"`
	TimedOut   bool    `json:"timed_out"`
}

var (
	ErrTimeout        = errors.New("execution timed out")
	ErrMemoryExceeded = errors.New("memory limit exceeded")
)

// Sandbox 是执行隔离单元。
type Sandbox struct {
	limits  Limits
	workDir string
}

// NewSandbox 创建默认工作目录的沙箱。
func NewSandbox(limits Limits) *Sandbox {
	return &Sandbox{limits: limits}
}

// NewSandboxWithWorkDir 创建指定隔离工作目录的沙箱。
func NewSandboxWithWorkDir(limits Limits, workDir string) *Sandbox {
	return &Sandbox{limits: limits, workDir: workDir}
}

// Run 在隔离环境中执行命令，返回结构化结果。
//
// error 仅在基础设施失败（命令不存在、超时、内存超限）时返回；
// 程序自身非零退出码通过 Result.ExitCode 表达，不视为沙箱错误。
func (s *Sandbox) Run(ctx context.Context, name string, args []string, env []string) (*Result, error) {
	timeout := time.Duration(s.limits.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	c := exec.CommandContext(cctx, name, args...)
	c.Env = env
	if s.workDir != "" {
		c.Dir = s.workDir
	}
	// 独立进程组，便于超时后整组 kill，避免子进程残留（D04 §7.2 强制清理）。
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// WaitDelay 确保孙进程持有管道写端时，Wait 不会永久阻塞。
	c.WaitDelay = 500 * time.Millisecond

	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr

	if err := c.Start(); err != nil {
		return nil, fmt.Errorf("沙箱执行失败: %w", err)
	}

	// 监听 ctx 取消，立即 kill 整个进程组（主进程 + 孙进程），不依赖 Wait 返回。
	stop := make(chan struct{})
	go func() {
		select {
		case <-cctx.Done():
			_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		case <-stop:
		}
	}()

	runErr := c.Wait()
	close(stop)

	res := &Result{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
	if c.ProcessState != nil {
		res.ExitCode = c.ProcessState.ExitCode()
		if ru, ok := c.ProcessState.SysUsage().(*syscall.Rusage); ok {
			res.CPUSeconds = timevalSeconds(ru.Utime) + timevalSeconds(ru.Stime)
			res.MaxRSSKB = maxRSSKB(ru)
		}
	}

	// 超时处理。
	if cctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		return res, ErrTimeout
	}

	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			// 程序自身失败，非沙箱错误。
			return res, nil
		}
		return res, fmt.Errorf("沙箱执行失败: %w", runErr)
	}

	// 检测式内存限制（D04 §6.4：区分进程内存与限制）。
	if s.limits.MemoryLimitMB > 0 && res.MaxRSSKB > s.limits.MemoryLimitMB*1024 {
		return res, ErrMemoryExceeded
	}
	return res, nil
}

func timevalSeconds(tv syscall.Timeval) float64 {
	return float64(tv.Sec) + float64(tv.Usec)/1e6
}

// maxRSSKB 归一化 MaxRSS 到 KB：darwin 的 Maxrss 单位是 bytes，linux 是 KB。
func maxRSSKB(ru *syscall.Rusage) int64 {
	if runtime.GOOS == "darwin" {
		return ru.Maxrss / 1024
	}
	return ru.Maxrss
}

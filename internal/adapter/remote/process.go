package remote

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"rsi-platform/internal/adapter"
)

// Supervisor 管理一个外部插件子进程（专用目录 / 最小环境 / 端口分配 / token 注入）。
type Supervisor struct {
	adapterID string
	workDir   string
	port      int
	token     string
	cmd       *exec.Cmd
}

// Port 返回平台分配给插件的回环端口。
func (s *Supervisor) Port() int { return s.port }

// Token 返回注入插件的鉴权 token。
func (s *Supervisor) Token() string { return s.token }

// StartProcess spawn 受限子进程并立即返回（不等待就绪）。
//
// 端口由平台分配（127.0.0.1 空闲端口），token 随机生成，经 RSI_PLUGIN_* 环境变量注入。
func StartProcess(adapterID, workDir, entrypoint string, pm adapter.PermissionManifest) (*Supervisor, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	token := randomToken()

	cmd := exec.Command(entrypoint)
	cmd.Dir = workDir
	cmd.Env = minimalEnv(adapterID, port, token, pm)

	// 平台侧沙箱：Linux root 切低权限用户 / 尽力 rlimit；非 Linux 降级 best_effort。
	prepareSandbox(cmd, pm)

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动子进程失败: %w", err)
	}
	// rlimit 作用于子进程（Linux unix.Prlimit；非 Linux no-op）。
	_ = applyResourceLimits(cmd.Process.Pid, pm)

	return &Supervisor{adapterID: adapterID, workDir: workDir, port: port, token: token, cmd: cmd}, nil
}

// WaitReady 轮询 GET /healthz 直到就绪或超时。
func (s *Supervisor) WaitReady(timeout time.Duration) error {
	client := NewHTTPClient(s.port, s.token, timeout)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := client.Healthz(); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("healthz 超时（%s）", timeout)
}

// Stop 优雅终止子进程（SIGTERM，5s 后 SIGKILL），幂等。
func (s *Supervisor) Stop() error {
	if s == nil || s.cmd == nil || s.cmd.Process == nil {
		return nil
	}
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()
	select {
	case <-done:
		return nil
	case <-time.After(5 * time.Second):
		_ = s.cmd.Process.Kill()
		<-done
		return nil
	}
}

// freePort 在 127.0.0.1 上分配一个空闲端口（监听后立即释放，小概率竞态可接受）。
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("分配端口失败: %w", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port, nil
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// minimalEnv 清空宿主环境，仅保留最小白名单 + RSI_PLUGIN_* 注入。
func minimalEnv(adapterID string, port int, token string, pm adapter.PermissionManifest) []string {
	pathListSep := string(os.PathListSeparator)
	cpuCores := 0
	if pm.ResourceLimits != nil {
		cpuCores = pm.ResourceLimits.CPUCores
	}
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"TMPDIR=" + orDefault(os.Getenv("TMPDIR"), os.TempDir()),
		"LANG=" + orDefault(os.Getenv("LANG"), "C.UTF-8"),
		"RSI_PLUGIN_ADAPTER_ID=" + adapterID,
		"RSI_PLUGIN_PORT=" + strconv.Itoa(port),
		"RSI_PLUGIN_TOKEN=" + token,
		"RSI_PLUGIN_FS_RO=" + strings.Join(pm.Filesystem.ReadOnly, pathListSep),
		"RSI_PLUGIN_FS_RW=" + strings.Join(pm.Filesystem.ReadWrite, pathListSep),
		"RSI_PLUGIN_FS_DENY=" + strings.Join(pm.Filesystem.Deny, pathListSep),
		"RSI_PLUGIN_ALLOWED_HOSTS=" + strings.Join(pm.AllowedHosts, ","),
		"RSI_PLUGIN_NETWORK=" + string(pm.NetworkAccess),
		"RSI_PLUGIN_ALLOW_SHELL=" + strconv.FormatBool(pm.AllowShell),
		"RSI_PLUGIN_CPU_CORES=" + strconv.Itoa(cpuCores),
	}
	return env
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// entrypointPath 返回制品解压后的 entrypoint 绝对路径。
func entrypointPath(finalDir, entrypoint string) string {
	return filepath.Join(finalDir, filepath.Clean(entrypoint))
}

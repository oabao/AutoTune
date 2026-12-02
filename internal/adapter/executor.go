package adapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ExecRequest 一次命令执行请求。
//
// Env 为 nil 时表示本地执行（等价于 EnvLocal），这是 6 个内置 demo 程序走的路径。
type ExecRequest struct {
	// Env 目标环境；nil = 本地执行。
	Env *Environment
	// WorkDir 宿主机工作目录。
	// 本地执行时作为进程工作目录；docker 执行时作为默认挂载源（宿主目录 → 容器 WorkDir）。
	WorkDir string
	// Command 待执行的 shell 命令（以 `sh -c` 语义解释）。
	Command string
	// Timeout 执行超时；<= 0 时使用默认的 shellTimeout（600s）。
	Timeout time.Duration
	// EnvVars 追加的环境变量，形如 "KEY=VALUE"。
	EnvVars []string
	// NetworkOverride 非空时覆盖 Env.Network 的渲染值。
	//
	// 为什么需要它：压测客户端必须加入「任务专属」网络（rsi-eval-<task>），
	// 而网络名由平台在运行时生成，用户无法在 Environment.Network 里预先填写；
	// 直接改 Env 会污染用户配置对象（且可能被并发复用）。
	//
	// 语义边界：
	//   - 只影响 `docker run` 的 `--network` 渲染，**不影响**任何端口发布
	//     （一次性执行本来就不发布端口，长驻 serve 的 -p 127.0.0.1::cport 恒存在）；
	//   - local 执行器忽略该字段（本机没有网络命名空间可切）。
	NetworkOverride string
}

// ExecResult 执行结果。
type ExecResult struct {
	// Output 是 stdout 与 stderr 的合并输出（与历史 RunShellCommand 语义一致）。
	Output []byte
	// ExitCode 命令退出码（超时被强制终止时为 -1 或终止信号码）。
	ExitCode int
	// TimedOut 是否因超时被强制终止。
	TimedOut bool
	// Duration 命令耗时。
	Duration time.Duration
}

// Executor 在指定环境执行命令。
//
// 约定：
//   - 返回的 *ExecResult 恒不为 nil（即使出错也返回已采集到的部分输出），
//     调用方可安全地读取 Output / ExitCode；
//   - 命令以非零退出码结束时返回 error（本地执行保留原始 *exec.ExitError，
//     以便既有调用方 continue 依赖该类型断言）；
//   - 环境不可用（docker daemon 未运行、镜像缺失、remote 未支持）返回可辨识的 error。
type Executor interface {
	// Exec 在环境中执行命令。
	Exec(ctx context.Context, req ExecRequest) (*ExecResult, error)
	// Kind 返回此执行器处理的环境类型。
	Kind() EnvKind
}

// defaultExecutorInstance 是无状态分派器的单例，避免每次调用重复分配。
var defaultExecutorInstance Executor = dispatcherExecutor{}

// DefaultExecutor 按 EnvKind 分派到具体实现（local / docker / remote）。
func DefaultExecutor() Executor {
	return defaultExecutorInstance
}

// ExecutorFor 返回处理指定环境类型的具体执行器。
func ExecutorFor(kind EnvKind) (Executor, error) {
	switch kind {
	case "", EnvLocal:
		return LocalExecutor{}, nil
	case EnvDocker:
		return DockerExecutor{}, nil
	case EnvRemote:
		return nil, ErrRemoteUnsupported
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownEnvKind, kind)
	}
}

// dispatcherExecutor 按请求里的环境类型分派；本字段无状态，可安全并发复用。
type dispatcherExecutor struct{}

// Kind 分派器本身默认按本地执行处理（真正的类型由请求中的 Environment.Kind 决定）。
func (dispatcherExecutor) Kind() EnvKind { return EnvLocal }

// Exec 实现 Executor。
func (dispatcherExecutor) Exec(ctx context.Context, req ExecRequest) (*ExecResult, error) {
	kind := effectiveKind(req.Env)
	ex, err := ExecutorFor(kind)
	if err != nil {
		return &ExecResult{}, err
	}
	return ex.Exec(ctx, req)
}

// LocalExecutor 在平台进程所在机器执行命令（仅 demo / 快速验证使用，无资源隔离）。
type LocalExecutor struct{}

// Kind 实现 Executor。
func (LocalExecutor) Kind() EnvKind { return EnvLocal }

// Exec 实现 Executor：`sh -c <command>`，合并 stdout/stderr，带超时。
//
// 命令非零退出时返回原始 *exec.ExitError（既有 contract.go 依赖该类型断言）。
func (LocalExecutor) Exec(ctx context.Context, req ExecRequest) (*ExecResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = shellTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cctx, "sh", "-c", req.Command)
	if strings.TrimSpace(req.WorkDir) != "" {
		cmd.Dir = req.WorkDir
	}
	if len(req.EnvVars) > 0 {
		cmd.Env = append(os.Environ(), req.EnvVars...)
	}
	// WaitDelay 确保孙进程仍持有输出管道时 Wait 不会永久阻塞（与 internal/sandbox 一致）。
	cmd.WaitDelay = 500 * time.Millisecond

	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	start := time.Now()
	runErr := cmd.Run()
	res := &ExecResult{Output: buf.Bytes(), Duration: time.Since(start), ExitCode: -1}
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	}

	if cctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		return res, fmt.Errorf("命令执行超时（%s）: %s", timeout, strings.TrimSpace(req.Command))
	}
	return res, runErr
}

// ExecExitError 表示命令在目标环境中以非零退出码结束（属于「命令失败」，而非基础设施故障）。
//
// 本地执行路径仍返回原始 *exec.ExitError 以兼容历史调用方；
// docker 执行路径无法拿到宿主机的 ProcessState，因此使用本类型表达同样的语义。
type ExecExitError struct {
	// Env 是执行环境类型。
	Env EnvKind
	// ExitCode 是命令退出码。
	ExitCode int
	// Output 是合并输出（可能被截断，仅用于错误提示）。
	Output string
}

// Error 实现 error。
func (e *ExecExitError) Error() string {
	detail := truncateOutput(e.Output, 800)
	if detail == "" {
		return fmt.Sprintf("命令执行失败（%s 环境，exit=%d）", e.Env, e.ExitCode)
	}
	return fmt.Sprintf("命令执行失败（%s 环境，exit=%d）: %s", e.Env, e.ExitCode, detail)
}

// RunInEnvironment 在指定环境中执行命令，返回合并输出。
//
// env 为 nil 或 Kind 为空/local 时本地执行，行为与 RunShellCommand 完全一致；
// timeout <= 0 时使用默认超时 shellTimeout。
func RunInEnvironment(ctx context.Context, env *Environment, workDir, command string, timeout time.Duration) ([]byte, error) {
	return RunSpecified(ctx, env, workDir, command, secondsOf(timeout))
}

// RunSpecified 与 RunInEnvironment 相同，但超时以「秒」表达（贴合 BuildSpec 的 *TimeoutSeconds 字段）。
//
// timeoutSeconds <= 0 时使用默认超时 shellTimeout。
func RunSpecified(ctx context.Context, env *Environment, workDir, command string, timeoutSeconds int) ([]byte, error) {
	timeout := shellTimeout
	if timeoutSeconds > 0 {
		timeout = time.Duration(timeoutSeconds) * time.Second
	}
	res, err := DefaultExecutor().Exec(ctx, ExecRequest{
		Env:     env,
		WorkDir: workDir,
		Command: command,
		Timeout: timeout,
	})
	if res == nil {
		return nil, err
	}
	return res.Output, err
}

// secondsOf 把 time.Duration 向上取整为秒；<= 0 返回 0（表示使用默认值）。
func secondsOf(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	secs := int(d / time.Second)
	if d%time.Second != 0 {
		secs++
	}
	return secs
}

// truncateOutput 把输出截断到 max 字节以内并去除首尾空白，用于错误信息展示。
func truncateOutput(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// 环境相关的哨兵错误，便于调用方用 errors.Is 判定。
var (
	// ErrDockerUnavailable 表示 docker CLI 或 docker daemon 不可用。
	ErrDockerUnavailable = errors.New("Docker 不可用，请检查 docker daemon 是否已启动")
	// ErrImageNotFound 表示容器镜像不存在。
	ErrImageNotFound = errors.New("容器镜像不存在，请先执行 docker pull")
	// ErrRemoteUnsupported 表示 remote 环境尚未支持。
	ErrRemoteUnsupported = errors.New("remote 环境本轮未支持，请使用 local 或 docker")
	// ErrUnknownEnvKind 表示环境类型无法识别。
	ErrUnknownEnvKind = errors.New("未知的程序环境类型")
)

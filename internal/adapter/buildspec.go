package adapter

import (
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/timeparse"
)

// EnvBuildTimeout 是用户声明 shell 命令默认超时的环境变量。
//
// 取值示例：`10m`（默认 600s）、`30m`、`2h`、`2d`（两天）、`0`（不设上限）。
// 大型开源项目（StarRocks / Pulsar 一类）编译 + 打包动辄十几分钟到数小时，
// 固定的 10 分钟会把正常编译直接掐断，故必须可配。
const EnvBuildTimeout = "RSI_BUILD_TIMEOUT"

// defaultShellTimeout 是未配置 EnvBuildTimeout 时的默认超时（保持历史行为：600s）。
const defaultShellTimeout = 600 * time.Second

// unlimitedShellTimeout 是「不设上限」（RSI_BUILD_TIMEOUT=0）的等价表达。
//
// 为什么不直接用 0：LocalExecutor / RunSpecified 的历史契约把 `Timeout <= 0`
// 解释为「用默认值 shellTimeout」，若把 shellTimeout 本身置 0，会退化成
// `context.WithTimeout(ctx, 0)` —— 命令一启动就被取消。故用 365 天作为
// 「事实上不设上限」的等价时长，语义与执行层契约都不需要改动。
const unlimitedShellTimeout = 365 * 24 * time.Hour

var (
	// shellTimeout 是生效的默认超时。
	//
	// 注意：本变量被 executor.go / context.go（TimeoutOrDefault）直接读取，
	// 因此必须保持「进程启动时（或测试内）一次性写入」的语义，运行期不再变更，
	// 以免与并发执行的命令读取产生数据竞争。
	shellTimeout = defaultShellTimeout

	// shellTimeoutUnlimited 记录用户是否显式声明了 `0`（不设上限）。
	shellTimeoutUnlimited bool

	// shellTimeoutMu 保护 shellTimeout / shellTimeoutUnlimited 的写入。
	shellTimeoutMu sync.RWMutex
)

// init 在进程启动时读取一次 RSI_BUILD_TIMEOUT（库被 import 即生效）。
//
// 保持「启动时生效」而不是「每次调用时读环境变量」：超时是进程级配置，
// 启动时确定后写入日志，便于运维核对（构建慢时优先怀疑这里被设小了）。
func init() {
	InitShellTimeoutFromEnv()
}

// InitShellTimeoutFromEnv 从 RSI_BUILD_TIMEOUT 读取默认超时；未配置保持默认 600s。
//
// 解析失败时记日志并回退默认 600s（不阻断启动：超时配置错不应让平台起不来）。
// 返回最终生效的超时，便于 composition root 打日志 / 测试断言。
func InitShellTimeoutFromEnv() time.Duration {
	raw := os.Getenv(EnvBuildTimeout)
	effective, err := applyShellTimeout(raw)
	if err != nil {
		log.Printf("警告：%s=%q 无法解析（支持 30m / 2h / 2d / 0），回退默认 %s: %v",
			EnvBuildTimeout, raw, defaultShellTimeout, err)
	}
	if strings.TrimSpace(raw) != "" {
		log.Printf("shell 命令默认超时: %s（来自 %s=%q）", DescribeShellTimeout(), EnvBuildTimeout, raw)
	}
	return effective
}

// applyShellTimeout 应用一次配置值（raw 可为空，表示未配置）。
//
// 抽出为独立函数便于单测：不依赖真实环境变量即可验证解析与回退语义。
func applyShellTimeout(raw string) (time.Duration, error) {
	d, err := timeparse.Parse(raw, defaultShellTimeout)
	if err != nil {
		setShellTimeout(defaultShellTimeout, false)
		return defaultShellTimeout, err
	}
	if d <= 0 {
		// `0` = 不设上限（timeparse 返回 0）。
		setShellTimeout(unlimitedShellTimeout, true)
		return unlimitedShellTimeout, nil
	}
	setShellTimeout(d, false)
	return d, nil
}

// setShellTimeout 原子写入生效超时（调用方不得在命令并发执行期间调用）。
func setShellTimeout(d time.Duration, unlimited bool) {
	shellTimeoutMu.Lock()
	shellTimeout = d
	shellTimeoutUnlimited = unlimited
	shellTimeoutMu.Unlock()
}

// SetShellTimeout 显式设置默认超时（d <= 0 表示不设上限）。
//
// 供测试与 composition root 覆盖环境变量；正常情况下应通过 RSI_BUILD_TIMEOUT 配置。
func SetShellTimeout(d time.Duration) {
	if d <= 0 {
		setShellTimeout(unlimitedShellTimeout, true)
		return
	}
	setShellTimeout(d, false)
}

// ShellTimeout 返回当前生效的默认超时（「不设上限」时为 365 天的等价时长）。
func ShellTimeout() time.Duration {
	shellTimeoutMu.RLock()
	defer shellTimeoutMu.RUnlock()
	return shellTimeout
}

// ShellTimeoutUnlimited 报告当前默认超时是否来自「不设上限」（RSI_BUILD_TIMEOUT=0）。
func ShellTimeoutUnlimited() bool {
	shellTimeoutMu.RLock()
	defer shellTimeoutMu.RUnlock()
	return shellTimeoutUnlimited
}

// DescribeShellTimeout 返回人类可读的默认超时描述（供启动日志展示）。
func DescribeShellTimeout() string {
	if ShellTimeoutUnlimited() {
		return "不设上限（0，由上层 ctx 取消控制）"
	}
	return ShellTimeout().String()
}

// RunShellCommand 在 workDir 下执行一条 shell 命令，返回合并输出。
//
// 用于执行用户在 BuildSpec 中声明的构建/测试/验证命令（D03 §3.3），
// 以及正确性契约中用户声明的校验命令（D06 §4.6）。
// 默认超时为 RSI_BUILD_TIMEOUT（未配置 600s，0 表示不设上限），
// 超时后强制终止子进程并返回含「超时」字样的错误。
//
// 该函数固定走本地执行（LocalExecutor），保持历史行为不变；
// 需要指定程序环境（如独立容器）时请使用 RunInEnvironment / RunSpecified。
func RunShellCommand(workDir, command string) ([]byte, error) {
	return RunShellCommandTimeout(workDir, command, ShellTimeout())
}

// RunShellCommandTimeout 与 RunShellCommand 相同，但允许调用方指定超时。
//
// timeout <= 0 时回退到默认的 shellTimeout，避免误传导致命令被立即取消。
// workDir 为空白时使用当前进程工作目录；输出为 stdout 与 stderr 的合并结果。
// 超时后返回 `命令执行超时（<timeout>）` 形式的错误，调用方可用字符串包含「超时」判断。
//
// 实现委托给 LocalExecutor，因此：
//   - 命令非零退出时仍返回原始 *exec.ExitError（contract.go 依赖该类型断言）；
//   - 输出仍为 stdout+stderr 合并结果。
func RunShellCommandTimeout(workDir, command string, timeout time.Duration) ([]byte, error) {
	if timeout <= 0 {
		// 保持「<=0 回退默认」的历史契约（Executor 亦如此解释）。
		timeout = ShellTimeout()
	}
	res, err := LocalExecutor{}.Exec(context.Background(), ExecRequest{
		WorkDir: workDir,
		Command: command,
		Timeout: timeout,
	})
	if res == nil {
		return nil, err
	}
	return res.Output, err
}

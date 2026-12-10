// Package codingagent 封装本地 coding agent（Claude Code CLI）的 headless 调用。
//
// 源码优化（L3）的「编码」环节委托给本地 coding agent：平台生成明确任务，
// agent 在 worktree 副本上自主完成「读代码 → 改代码 → 编译 → 测试」的多轮迭代，
// 平台仍保留编译/正确性/Benchmark 硬门禁（对齐「LLM 生成的代码是不可信输入」的安全原则）。
package codingagent

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"rsi-platform/internal/codeindex"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/timeparse"
)

// EnvTimeout 是 coding agent 单次改码的超时配置环境变量。
//
// 取值示例：`5m`（默认行为）、`2h`、`48h`、`2d`（两天）、`0`（不设超时，依赖上层取消）。
// 一轮大规模源码优化可能持续数小时到数天，故必须可配（此前硬编码 5 分钟会中途掐断改码）。
const EnvTimeout = "RSI_CODING_AGENT_TIMEOUT"

// defaultTimeout 是未配置 EnvTimeout 时的默认超时（保持既有 5 分钟行为不变）。
const defaultTimeout = 5 * time.Minute

// Client 封装本地 coding agent 的调用。
type Client struct {
	bin     string
	env     []string
	timeout time.Duration

	// index / hotspots 是可选的代码索引接入（默认 nil，行为与未接入时完全一致）。
	// 见 SetIndex：非 nil 时 OptimizeSource 会在 prompt 前附带跨文件上下文。
	index    *codeindex.Index
	hotspots []string
}

// NewFromConfig 从模型配置构造 coding agent 客户端（DeepSeek 后端经 ANTHROPIC_* 环境变量）。
// cfg 应为 optimizer_source 角色的配置（APIKey 已解密）。配置不全时返回 nil。
//
// 超时取 TimeoutFromEnv()（未配置时为默认 5 分钟）。
func NewFromConfig(cfg llm.Config) *Client {
	if cfg.BaseURL == "" || cfg.APIKey == "" || cfg.Model == "" {
		return nil
	}
	return &Client{
		bin:     "claude",
		timeout: TimeoutFromEnv(),
		env: []string{
			"ANTHROPIC_BASE_URL=" + cfg.BaseURL,
			"ANTHROPIC_AUTH_TOKEN=" + cfg.APIKey,
			"ANTHROPIC_MODEL=" + cfg.Model,
		},
	}
}

// NewFromEnv 复用平台进程的 ANTHROPIC_* 环境变量构造客户端；未设置时返回 nil。
//
// 超时取 TimeoutFromEnv()（未配置时为默认 5 分钟）。
func NewFromEnv() *Client {
	if os.Getenv("ANTHROPIC_BASE_URL") == "" && os.Getenv("ANTHROPIC_AUTH_TOKEN") == "" {
		return nil
	}
	return &Client{bin: "claude", timeout: TimeoutFromEnv()}
}

// TimeoutFromEnv 读取并解析 EnvTimeout；未配置时返回默认 5 分钟，解析失败时记日志并回退默认。
func TimeoutFromEnv() time.Duration {
	raw := os.Getenv(EnvTimeout)
	d, err := ParseTimeout(raw)
	if err != nil {
		log.Printf("警告：%s=%q 无法解析（支持 Go duration 与 Nd 语法），回退默认 %s: %v",
			EnvTimeout, raw, defaultTimeout, err)
	}
	return d
}

// ParseTimeout 解析超时配置字符串。
//
// 支持格式：
//   - 空串（未配置）→ 默认 5 分钟；
//   - "0" → 0，表示**不设超时**（由上层 ctx 取消控制，允许「一轮跑两天」）；
//   - Go 的 time.ParseDuration 语法："5m" / "2h" / "48h" / "7200s" / "1h30m"；
//   - 天语法："2d" / "1.5d"（= N × 24h，允许小数天）。
//
// 解析失败或为负数时返回 (defaultTimeout, error)，调用方据此回退默认值。
//
// 语法解析统一委托 internal/timeparse（与 RSI_BUILD_TIMEOUT 等配置共用一套规则），
// 本函数只负责提供 coding agent 自己的默认值（5 分钟）。
func ParseTimeout(raw string) (time.Duration, error) {
	return timeparse.Parse(raw, defaultTimeout)
}

// SetTimeout 覆盖单次调用的超时（<=0 表示不设超时）。
//
// 供 composition root 或调用方在创建 Client 后按任务规模动态调整；
// 并发调用需由调用方自行保证不与其他调用竞争（通常在任务开始前设置一次）。
func (c *Client) SetTimeout(d time.Duration) {
	if c == nil {
		return
	}
	c.timeout = d
}

// Timeout 返回当前超时（0 表示不设超时）。
func (c *Client) Timeout() time.Duration {
	if c == nil {
		return 0
	}
	return c.timeout
}

// OptimizeSource 委托 coding agent 在 workDir 上完成源码优化，返回 agent 的改动说明。
//
// workDir 应为隔离的 worktree 副本目录（agent 的改动只落在副本上，不污染原文件）。
// timeout <= 0 时不叠加自身超时，完全依赖上游 ctx 的取消（支持长跑改码）。
func (c *Client) OptimizeSource(ctx context.Context, workDir, task string) (string, error) {
	// 源码优化会附带代码索引上下文（有索引时），帮助 agent 跨文件理解调用关系；
	// 无索引时 withIndexContext 原样返回，行为不变。
	return c.run(ctx, workDir, c.withIndexContext(task), true)
}

// RunTask 在 workDir 上执行一个**通用**任务，返回 agent 的文本输出。
//
// # 为什么需要它（而不复用 OptimizeSource）
//
// 平台有三个环节（瓶颈分析 / 策略规划 / 候选生成）本质上是「请判断一下，然后按约定格式
// 交出结论」。以前这三处直接调模型 API（CompleteJSON），模型看不到任何本地事实：
//
//   - 看不到源码，只能从平台拼好的一段摘要里猜；
//   - 看不到运行环境，判断「并发度该给多少」时没有依据；
//   - 不能自己跑命令验证，任何结论都只是语言层面的推断。
//
// 而 RSI 的本质是「按证据归因」：证据该由**判断者自己**去取。这个函数把 agent 放进程序
// 工作目录（cmd.Dir = workDir），它能自己读文件、跑命令、执行程序、采集系统信息 ——
// 平台不预设「该查什么」。
//
// 与 OptimizeSource 的唯一差别：不附带代码索引上下文（这三个环节要判断的是运行表现，
// 不是跨文件调用关系；把索引塞进去只会挤占上下文，且与「不预设查什么」冲突）。
func (c *Client) RunTask(ctx context.Context, workDir, task string) (string, error) {
	return c.run(ctx, workDir, task, false)
}

// run 是两条对外入口（OptimizeSource / RunTask）共用的执行体。
func (c *Client) run(ctx context.Context, workDir, task string, isolated bool) (string, error) {
	if c == nil || c.bin == "" {
		return "", fmt.Errorf("coding agent 不可用")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	args := []string{"-p", task, "--dangerously-skip-permissions", "--output-format", "text"}
	cmd := exec.CommandContext(ctx, c.bin, args...)
	if isolated {
		var cleanup func()
		var err error
		cmd, cleanup, err = isolatedSourceCommand(ctx, workDir, c.bin, args)
		if err != nil {
			return "", err
		}
		defer cleanup()
	}
	// ★ 工作目录决定 agent 能看到什么：workDir 是程序的工作目录，agent 在这里可以
	// 读源码、跑命令、执行目标程序，自行决定需要哪些事实。
	cmd.Dir = workDir
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, c.env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("coding agent 调用被中断（%s）: %w\n%s", c.timeoutDesc(), ctx.Err(), strings.TrimSpace(stderr.String()))
		}
		return "", fmt.Errorf("coding agent 执行失败: %w\n%s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// timeoutDesc 返回可读的超时描述（用于错误信息）。
func (c *Client) timeoutDesc() string {
	if c.timeout <= 0 {
		return "无超时，仅依赖上层取消"
	}
	return "超时 " + c.timeout.String()
}

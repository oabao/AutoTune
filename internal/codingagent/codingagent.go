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
	"os"
	"os/exec"
	"strings"
	"time"

	"rsi-platform/internal/llm"
)

// Client 封装本地 coding agent 的调用。
type Client struct {
	bin     string
	env     []string
	timeout time.Duration
}

// NewFromConfig 从模型配置构造 coding agent 客户端（DeepSeek 后端经 ANTHROPIC_* 环境变量）。
// cfg 应为 optimizer_source 角色的配置（APIKey 已解密）。配置不全时返回 nil。
func NewFromConfig(cfg llm.Config) *Client {
	if cfg.BaseURL == "" || cfg.APIKey == "" || cfg.Model == "" {
		return nil
	}
	return &Client{
		bin:     "claude",
		timeout: 5 * time.Minute,
		env: []string{
			"ANTHROPIC_BASE_URL=" + cfg.BaseURL,
			"ANTHROPIC_AUTH_TOKEN=" + cfg.APIKey,
			"ANTHROPIC_MODEL=" + cfg.Model,
		},
	}
}

// NewFromEnv 复用平台进程的 ANTHROPIC_* 环境变量构造客户端；未设置时返回 nil。
func NewFromEnv() *Client {
	if os.Getenv("ANTHROPIC_BASE_URL") == "" && os.Getenv("ANTHROPIC_AUTH_TOKEN") == "" {
		return nil
	}
	return &Client{bin: "claude", timeout: 5 * time.Minute}
}

// OptimizeSource 委托 coding agent 在 workDir 上完成源码优化，返回 agent 的改动说明。
//
// workDir 应为隔离的 worktree 副本目录（agent 的改动只落在副本上，不污染原文件）。
func (c *Client) OptimizeSource(ctx context.Context, workDir, task string) (string, error) {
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
	cmd.Dir = workDir
	if len(c.env) > 0 {
		cmd.Env = append(os.Environ(), c.env...)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("coding agent 执行失败: %w\n%s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

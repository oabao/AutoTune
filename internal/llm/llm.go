// Package llm 提供可插拔的大模型客户端，兼容两种主流协议：
//   - OpenAI 兼容 /chat/completions
//   - Anthropic 兼容 /v1/messages（DeepSeek 等通过 /anthropic 端点提供）
//
// 配置完全来自环境变量，不硬编码任何端点或密钥：
//   - RSI_LLM_BASE_URL      服务端点（如 https://api.deepseek.com/v1 或 .../anthropic）
//   - RSI_LLM_API_KEY       访问密钥
//   - RSI_LLM_MODEL         模型名（如 deepseek-chat / deepseek-flash）
//   - RSI_LLM_API_FORMAT    openai（默认）| anthropic
//   - RSI_LLM_MAX_TOKENS    最大输出 token（Anthropic 必填，默认 4096）
//   - RSI_LLM_TIMEOUT       请求超时（默认 60s）
//   - RSI_LLM_TEMPERATURE   采样温度（默认 0.3）
//
// 兼容 ANTHROPIC_* 环境变量（Claude Code 风格），未设置 RSI_LLM_* 时自动回退读取：
//   - ANTHROPIC_BASE_URL / ANTHROPIC_AUTH_TOKEN / ANTHROPIC_MODEL
//
// 未配置 BASE_URL 时视为「无模型」，上层应回退到规则化搜索。
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Message 是对话消息。
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// API 格式常量。
const (
	FormatOpenAI    = "openai"
	FormatAnthropic = "anthropic"
)

// Config 是客户端配置。
type Config struct {
	BaseURL     string
	APIKey      string
	Model       string
	Timeout     time.Duration
	Temperature float64
	MaxTokens   int
	APIFormat   string // openai | anthropic
}

// ConfigFromEnv 从环境变量加载配置；未设置 BASE_URL 时返回 ok=false。
//
// 优先读 RSI_LLM_*；未命中时回退读取 ANTHROPIC_*（自动切到 anthropic 格式）。
func ConfigFromEnv() (Config, bool) {
	base := strings.TrimSpace(os.Getenv("RSI_LLM_BASE_URL"))
	key := strings.TrimSpace(os.Getenv("RSI_LLM_API_KEY"))
	model := strings.TrimSpace(os.Getenv("RSI_LLM_MODEL"))
	format := strings.TrimSpace(os.Getenv("RSI_LLM_API_FORMAT"))

	if base == "" {
		// Claude Code 风格 ANTHROPIC_* 回退。
		if ab := strings.TrimSpace(os.Getenv("ANTHROPIC_BASE_URL")); ab != "" {
			base = ab
			if format == "" {
				format = FormatAnthropic
			}
			if key == "" {
				key = strings.TrimSpace(os.Getenv("ANTHROPIC_AUTH_TOKEN"))
			}
			if model == "" {
				model = strings.TrimSpace(os.Getenv("ANTHROPIC_MODEL"))
			}
		}
	}
	if base == "" {
		return Config{}, false
	}
	if format == "" {
		// 端点含 /anthropic 时自动判定为 Anthropic 格式。
		if strings.Contains(base, "/anthropic") {
			format = FormatAnthropic
		} else {
			format = FormatOpenAI
		}
	}

	timeout := 60 * time.Second
	if v := os.Getenv("RSI_LLM_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			timeout = d
		}
	}
	temp := 0.3
	if v := os.Getenv("RSI_LLM_TEMPERATURE"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			temp = f
		}
	}
	maxTokens := 4096
	if v := os.Getenv("RSI_LLM_MAX_TOKENS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			maxTokens = n
		}
	}

	return Config{
		BaseURL:     strings.TrimRight(base, "/"),
		APIKey:      key,
		Model:       stripContextSuffix(model),
		Timeout:     timeout,
		Temperature: temp,
		MaxTokens:   maxTokens,
		APIFormat:   format,
	}, true
}

// stripContextSuffix 去掉模型名里的上下文标注（如 "deepseek-flash[1m]" → "deepseek-flash"）。
func stripContextSuffix(model string) string {
	if i := strings.Index(model, "["); i >= 0 {
		return strings.TrimSpace(model[:i])
	}
	return model
}

// Client 是聊天补全客户端（OpenAI 或 Anthropic 协议）。
type Client struct {
	cfg Config
	hc  *http.Client
}

// New 创建客户端。
func New(cfg Config) *Client {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	if cfg.Temperature == 0 {
		cfg.Temperature = 0.3
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 4096
	}
	if cfg.APIFormat == "" {
		cfg.APIFormat = FormatOpenAI
	}
	return &Client{cfg: cfg, hc: &http.Client{Timeout: cfg.Timeout}}
}

// Config 返回客户端配置（含解密后的 APIKey，供本地 coding agent 复用）。
func (c *Client) Config() Config {
	return c.cfg
}

// Complete 发送一次非流式补全，返回 assistant 文本内容。
func (c *Client) Complete(ctx context.Context, messages []Message) (string, error) {
	if c.cfg.Model == "" {
		return "", fmt.Errorf("llm: 未配置模型名（RSI_LLM_MODEL）")
	}
	if c.cfg.APIFormat == FormatAnthropic {
		return c.completeAnthropic(ctx, messages)
	}
	return c.completeOpenAI(ctx, messages)
}

// ---- OpenAI 兼容 /chat/completions ----

type openAIChatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature,omitempty"`
	Stream      bool      `json:"stream"`
}

type openAIErrorBody struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *openAIErrorBody `json:"error"`
}

func (c *Client) completeOpenAI(ctx context.Context, messages []Message) (string, error) {
	body, err := json.Marshal(openAIChatRequest{
		Model:       c.cfg.Model,
		Messages:    messages,
		Temperature: c.cfg.Temperature,
		Stream:      false,
	})
	if err != nil {
		return "", err
	}
	raw, err := c.doPost(ctx, c.cfg.BaseURL+"/chat/completions", map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + c.cfg.APIKey,
	}, body)
	if err != nil {
		return "", err
	}
	var cr openAIChatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return "", fmt.Errorf("llm: 响应解析失败: %w", err)
	}
	if cr.Error != nil {
		return "", fmt.Errorf("llm: 服务端错误: %s", cr.Error.Message)
	}
	if len(cr.Choices) == 0 {
		return "", fmt.Errorf("llm: 空响应（无 choices）")
	}
	return strings.TrimSpace(cr.Choices[0].Message.Content), nil
}

// ---- Anthropic 兼容 /v1/messages ----

type anthropicRequest struct {
	Model       string    `json:"model"`
	MaxTokens   int       `json:"max_tokens"`
	System      string    `json:"system,omitempty"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature,omitempty"`
}

type anthropicContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type anthropicErrorBody struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type anthropicResponse struct {
	Content []anthropicContent  `json:"content"`
	Error   *anthropicErrorBody `json:"error"`
}

func (c *Client) completeAnthropic(ctx context.Context, messages []Message) (string, error) {
	// Anthropic 的 system 是顶层字段，其余为 messages。
	system := ""
	rest := make([]Message, 0, len(messages))
	for _, m := range messages {
		if m.Role == "system" {
			if system != "" {
				system += "\n\n"
			}
			system += m.Content
			continue
		}
		rest = append(rest, m)
	}
	body, err := json.Marshal(anthropicRequest{
		Model:       c.cfg.Model,
		MaxTokens:   c.cfg.MaxTokens,
		System:      system,
		Messages:    rest,
		Temperature: c.cfg.Temperature,
	})
	if err != nil {
		return "", err
	}
	raw, err := c.doPost(ctx, c.cfg.BaseURL+"/v1/messages", map[string]string{
		"Content-Type":      "application/json",
		"x-api-key":         c.cfg.APIKey,
		"anthropic-version": "2023-06-01",
	}, body)
	if err != nil {
		return "", err
	}
	var ar anthropicResponse
	if err := json.Unmarshal(raw, &ar); err != nil {
		return "", fmt.Errorf("llm: 响应解析失败: %w", err)
	}
	if ar.Error != nil {
		return "", fmt.Errorf("llm: 服务端错误(%s): %s", ar.Error.Type, ar.Error.Message)
	}
	var sb strings.Builder
	for _, c := range ar.Content {
		if c.Type == "text" {
			sb.WriteString(c.Text)
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		return "", fmt.Errorf("llm: 空响应（无文本内容）")
	}
	return out, nil
}

// doPost 发送 POST 并校验状态码，返回响应体。
func (c *Client) doPost(ctx context.Context, url string, headers map[string]string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("llm: 请求失败: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("llm: HTTP %d: %s", resp.StatusCode, truncate(string(raw), 500))
	}
	return raw, nil
}

// CompleteJSON 发送补全并解析为 JSON 结构。
//
// 兼容不支持 response_format 的服务：要求模型输出 JSON，再从返回文本中提取首个 {...} 块解析。
func (c *Client) CompleteJSON(ctx context.Context, system, user string, out interface{}) error {
	content, err := c.Complete(ctx, []Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	})
	if err != nil {
		return err
	}
	jsonStr := extractJSONObject(content)
	if jsonStr == "" {
		return fmt.Errorf("llm: 输出中未找到 JSON 对象: %s", truncate(content, 300))
	}
	if err := json.Unmarshal([]byte(jsonStr), out); err != nil {
		return fmt.Errorf("llm: JSON 解析失败: %w\n%s", err, truncate(jsonStr, 500))
	}
	return nil
}

// extractJSONObject 从文本中提取第一个平衡的 JSON 对象（容忍前后缀与代码围栏）。
func extractJSONObject(s string) string {
	start := strings.Index(s, "{")
	if start < 0 {
		return ""
	}
	depth := 0
	inStr := false
	escaped := false
	for i := start; i < len(s); i++ {
		ch := s[i]
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

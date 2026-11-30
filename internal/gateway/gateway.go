// Package gateway 实现 DB 支撑的模型网关（DEC-009，对齐《总体技术架构》§9.4 模型网关）。
//
// 职责：从 PostgreSQL 加载「角色→模型配置」，按角色路由返回 llm.Client，未配置回退 default；
// 缓存配置，变更后 Refresh 失效。auth_token 经 internal/secret 加密存储，读取时解密，不对外暴露。
package gateway

import (
	"sync"
	"time"

	"rsi-platform/internal/llm"
	"rsi-platform/internal/model"
	"rsi-platform/internal/secret"
	"rsi-platform/internal/store"
)

// ProfileInfo 是对外展示的模型配置摘要（不含密钥）。
type ProfileInfo struct {
	Role      string `json:"role"`
	BaseURL   string `json:"base_url"`
	APIFormat string `json:"api_format"`
	Model     string `json:"model"`
	Enabled   bool   `json:"enabled"`
}

// ProfileInput 是新增/更新模型配置的输入（auth_token 为明文输入，存储时加密）。
type ProfileInput struct {
	Role           string
	BaseURL        string
	APIFormat      string
	Model          string
	AuthToken      string
	Temperature    float64
	MaxTokens      int
	TimeoutSeconds int
	Enabled        bool
}

// Gateway 是 DB 支撑的模型网关，实现 llm.Resolver。
type Gateway struct {
	repo      *store.Repository
	secretKey []byte
	mu        sync.RWMutex
	cache     map[string]llm.Config
}

// New 创建网关（初始为空，需 Refresh 或 SeedDefault 后可用）。secretKey 为 nil 时 auth_token 明文存储。
func New(repo *store.Repository, secretKey []byte) *Gateway {
	return &Gateway{repo: repo, secretKey: secretKey, cache: map[string]llm.Config{}}
}

// Refresh 从数据库重新加载全部启用的模型配置。
func (g *Gateway) Refresh() error {
	list, err := g.repo.ListModelProfiles()
	if err != nil {
		return err
	}
	m := make(map[string]llm.Config, len(list))
	for _, p := range list {
		if !p.Enabled {
			continue
		}
		m[p.Role] = g.toConfig(p)
	}
	g.mu.Lock()
	g.cache = m
	g.mu.Unlock()
	return nil
}

// SeedDefault 用一份基础配置为 default + 全部角色槽写入数据库（首次启动引导）。
func (g *Gateway) SeedDefault(cfg llm.Config) error {
	if cfg.APIFormat == "" {
		cfg.APIFormat = llm.FormatOpenAI
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 4096
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}

	roles := append([]string{llm.RoleDefault}, llm.Roles...)
	for _, role := range roles {
		if err := g.UpsertProfile(ProfileInput{
			Role:           role,
			BaseURL:        cfg.BaseURL,
			APIFormat:      cfg.APIFormat,
			Model:          cfg.Model,
			AuthToken:      cfg.APIKey,
			Temperature:    cfg.Temperature,
			MaxTokens:      cfg.MaxTokens,
			TimeoutSeconds: int(timeout.Seconds()),
			Enabled:        true,
		}); err != nil {
			return err
		}
	}
	return g.Refresh()
}

// UpsertProfile 新增或更新某角色配置（auth_token 加密存储）。
func (g *Gateway) UpsertProfile(in ProfileInput) error {
	encToken, err := secret.Encrypt(in.AuthToken, g.secretKey)
	if err != nil {
		return err
	}
	if in.APIFormat == "" {
		in.APIFormat = llm.FormatOpenAI
	}
	if in.Temperature <= 0 {
		in.Temperature = 0.3
	}
	if in.MaxTokens <= 0 {
		in.MaxTokens = 4096
	}
	if in.TimeoutSeconds <= 0 {
		in.TimeoutSeconds = 60
	}
	p := model.NewModelProfile(in.Role, in.BaseURL, in.APIFormat, in.Model, encToken)
	p.Temperature = in.Temperature
	p.MaxTokens = in.MaxTokens
	p.TimeoutSeconds = in.TimeoutSeconds
	p.Enabled = in.Enabled
	if err := g.repo.UpsertModelProfile(p); err != nil {
		return err
	}
	return g.Refresh()
}

// ClientFor 按角色返回客户端（default 兜底）。
func (g *Gateway) ClientFor(role string) *llm.Client {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return llm.ClientFromProfiles(g.cache, role)
}

// Enabled 报告是否存在任何可用模型。
func (g *Gateway) Enabled() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return len(g.cache) > 0
}

// List 返回各角色模型配置摘要（不含密钥），供 /config 展示。
func (g *Gateway) List() []ProfileInfo {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]ProfileInfo, 0, len(g.cache))
	for role, cfg := range g.cache {
		out = append(out, ProfileInfo{
			Role:      role,
			BaseURL:   cfg.BaseURL,
			APIFormat: cfg.APIFormat,
			Model:     cfg.Model,
			Enabled:   true,
		})
	}
	return out
}

// toConfig 将数据库实体转换为 llm.Config（auth_token 解密）。
func (g *Gateway) toConfig(p model.ModelProfile) llm.Config {
	timeout := time.Duration(p.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	token, err := secret.Decrypt(p.AuthToken, g.secretKey)
	if err != nil {
		token = ""
	}
	return llm.Config{
		BaseURL:     p.BaseURL,
		APIKey:      token,
		Model:       p.Model,
		APIFormat:   p.APIFormat,
		Temperature: p.Temperature,
		MaxTokens:   p.MaxTokens,
		Timeout:     timeout,
	}
}

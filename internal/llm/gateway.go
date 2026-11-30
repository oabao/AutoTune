package llm

// 模型槽（角色）常量，对齐 DEC-009「按角色路由」。
// 未配置的槽回退 default；全未配置则上层回退规则化搜索。
const (
	RoleDefault         = "default"
	RoleAnalyst         = "analyst"
	RoleHypothesis      = "hypothesis"
	RoleOptimizerParam  = "optimizer_param"
	RoleOptimizerSource = "optimizer_source"
	RoleMetaOptimizer   = "meta_optimizer"
	RoleReport          = "report"
)

// Roles 是全部可配置的角色槽（不含 default）。
var Roles = []string{
	RoleAnalyst, RoleHypothesis, RoleOptimizerParam,
	RoleOptimizerSource, RoleMetaOptimizer, RoleReport,
}

// Resolver 按角色返回模型客户端。
//
// Agent 只依赖该接口取模型，不感知 DB/网关实现（对齐 §9.4「模型切换不影响 RSI Core 业务数据结构」）。
type Resolver interface {
	// ClientFor 返回某角色的客户端；未配置返回 nil。
	ClientFor(role string) *Client
	// Enabled 报告是否存在任何可用模型。
	Enabled() bool
}

// ClientFromProfiles 从配置 map 按角色解析客户端（含 default 兜底）。
func ClientFromProfiles(profiles map[string]Config, role string) *Client {
	cfg, ok := profiles[role]
	if !ok || cfg.BaseURL == "" {
		cfg = profiles[RoleDefault]
	}
	if cfg.BaseURL == "" || cfg.Model == "" {
		return nil
	}
	return New(cfg)
}

// Gateway 是内存态模型网关（按角色路由）。
type Gateway struct {
	profiles map[string]Config
}

// NewGateway 用配置 map 构造内存网关。
func NewGateway(profiles map[string]Config) *Gateway {
	if profiles == nil {
		profiles = map[string]Config{}
	}
	return &Gateway{profiles: profiles}
}

// ClientFor 按角色返回客户端（default 兜底）。
func (g *Gateway) ClientFor(role string) *Client {
	return ClientFromProfiles(g.profiles, role)
}

// Enabled 报告是否存在任何可用模型。
func (g *Gateway) Enabled() bool {
	for _, cfg := range g.profiles {
		if cfg.BaseURL != "" && cfg.Model != "" {
			return true
		}
	}
	return false
}

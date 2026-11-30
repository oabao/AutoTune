package llm

import "testing"

func TestGateway_RouteByRoleWithDefaultFallback(t *testing.T) {
	g := NewGateway(map[string]Config{
		RoleDefault:        {BaseURL: "https://api.deepseek.com/anthropic", APIFormat: FormatAnthropic, Model: "deepseek-flash"},
		RoleOptimizerParam: {BaseURL: "https://api.deepseek.com/v1", APIFormat: FormatOpenAI, Model: "deepseek-flash-param"},
	})

	// 显式配置的角色用专属模型。
	c := g.ClientFor(RoleOptimizerParam)
	if c == nil {
		t.Fatal("optimizer_param 应有客户端")
	}
	if c.cfg.Model != "deepseek-flash-param" || c.cfg.APIFormat != FormatOpenAI {
		t.Fatalf("optimizer_param 路由错误: %+v", c.cfg)
	}

	// 未配置的角色回退 default。
	c2 := g.ClientFor(RoleAnalyst)
	if c2 == nil {
		t.Fatal("analyst 应回退 default")
	}
	if c2.cfg.Model != "deepseek-flash" || c2.cfg.APIFormat != FormatAnthropic {
		t.Fatalf("analyst 应回退 default，got %+v", c2.cfg)
	}

	if !g.Enabled() {
		t.Fatal("有配置时 Enabled 应为 true")
	}
}

func TestGateway_EmptyIsDisabled(t *testing.T) {
	g := NewGateway(map[string]Config{})
	if g.Enabled() {
		t.Fatal("空网关 Enabled 应为 false")
	}
	if c := g.ClientFor(RoleAnalyst); c != nil {
		t.Fatal("空网关应返回 nil 客户端")
	}
}

func TestGateway_MissingModelReturnsNil(t *testing.T) {
	g := NewGateway(map[string]Config{
		RoleDefault: {BaseURL: "https://api.example.com", Model: ""}, // 缺 model
	})
	if c := g.ClientFor(RoleAnalyst); c != nil {
		t.Fatal("缺 model 应返回 nil")
	}
	if g.Enabled() {
		t.Fatal("缺 model 时 Enabled 应为 false")
	}
}

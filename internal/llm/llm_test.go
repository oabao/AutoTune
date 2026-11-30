package llm

import (
	"testing"
)

func TestExtractJSONObject(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"纯对象", `{"a":1,"b":"x"}`, `{"a":1,"b":"x"}`},
		{"带围栏", "```json\n{\"a\":1}\n```", `{"a":1}`},
		{"带前后缀", `好的，结果如下：{"a":1,"b":[1,2]}谢谢`, `{"a":1,"b":[1,2]}`},
		{"嵌套对象", `{"a":{"b":{"c":1}},"d":[1,{"e":2}]}`, `{"a":{"b":{"c":1}},"d":[1,{"e":2}]}`},
		{"字符串含大括号", `{"a":"x{y}z"}`, `{"a":"x{y}z"}`},
		{"无对象", `没有 JSON`, ``},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := extractJSONObject(c.in); got != c.want {
				t.Fatalf("extractJSONObject(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestConfigFromEnv_Unset(t *testing.T) {
	t.Setenv("RSI_LLM_BASE_URL", "")
	if _, ok := ConfigFromEnv(); ok {
		t.Fatal("未设置 BASE_URL 时应返回 ok=false")
	}
}

func TestConfigFromEnv_Parses(t *testing.T) {
	t.Setenv("RSI_LLM_BASE_URL", "https://api.example.com/v1/")
	t.Setenv("RSI_LLM_API_KEY", "sk-test")
	t.Setenv("RSI_LLM_MODEL", "deepseek-chat")
	t.Setenv("RSI_LLM_TIMEOUT", "30s")
	t.Setenv("RSI_LLM_TEMPERATURE", "0.7")

	cfg, ok := ConfigFromEnv()
	if !ok {
		t.Fatal("应返回 ok=true")
	}
	if cfg.BaseURL != "https://api.example.com/v1" {
		t.Fatalf("BaseURL 未去尾斜杠: %q", cfg.BaseURL)
	}
	if cfg.Model != "deepseek-chat" || cfg.APIKey != "sk-test" {
		t.Fatalf("Model/APIKey 解析错误: %+v", cfg)
	}
	if cfg.Timeout.String() != "30s" {
		t.Fatalf("Timeout 解析错误: %v", cfg.Timeout)
	}
	if cfg.Temperature != 0.7 {
		t.Fatalf("Temperature 解析错误: %v", cfg.Temperature)
	}
	if cfg.APIFormat != FormatOpenAI {
		t.Fatalf("默认格式应为 openai，got %q", cfg.APIFormat)
	}
}

func TestConfigFromEnv_AnthropicFallback(t *testing.T) {
	t.Setenv("RSI_LLM_BASE_URL", "")
	t.Setenv("RSI_LLM_API_KEY", "")
	t.Setenv("RSI_LLM_MODEL", "")
	t.Setenv("ANTHROPIC_BASE_URL", "https://api.deepseek.com/anthropic")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "sk-xxx")
	t.Setenv("ANTHROPIC_MODEL", "deepseek-flash[1m]")

	cfg, ok := ConfigFromEnv()
	if !ok {
		t.Fatal("ANTHROPIC_* 回退应生效")
	}
	if cfg.APIFormat != FormatAnthropic {
		t.Fatalf("应判定为 anthropic 格式，got %q", cfg.APIFormat)
	}
	if cfg.BaseURL != "https://api.deepseek.com/anthropic" {
		t.Fatalf("BaseURL 错误: %q", cfg.BaseURL)
	}
	if cfg.APIKey != "sk-xxx" {
		t.Fatalf("APIKey 错误: %q", cfg.APIKey)
	}
	if cfg.Model != "deepseek-flash" {
		t.Fatalf("模型名应去掉 [1m] 后缀，got %q", cfg.Model)
	}
}

func TestStripContextSuffix(t *testing.T) {
	cases := map[string]string{
		"deepseek-flash[1m]": "deepseek-flash",
		"deepseek-chat":      "deepseek-chat",
		"gpt-4o":             "gpt-4o",
	}
	for in, want := range cases {
		if got := stripContextSuffix(in); got != want {
			t.Fatalf("stripContextSuffix(%q) = %q, want %q", in, got, want)
		}
	}
}

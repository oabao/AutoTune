package codingagent

import (
	"testing"
	"time"

	"rsi-platform/internal/llm"
)

// TestParseTimeout 覆盖默认 / Go duration / 天语法 / 无超时 / 非法值回退。
func TestParseTimeout(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{name: "空串回退默认", raw: "", want: 5 * time.Minute},
		{name: "默认分钟", raw: "5m", want: 5 * time.Minute},
		{name: "小时", raw: "48h", want: 48 * time.Hour},
		{name: "秒", raw: "7200s", want: 7200 * time.Second},
		{name: "复合语法", raw: "1h30m", want: 90 * time.Minute},
		{name: "两天", raw: "2d", want: 48 * time.Hour},
		{name: "半天小数", raw: "0.5d", want: 12 * time.Hour},
		{name: "零表示无超时", raw: "0", want: 0},
		{name: "零含空白", raw: "  0  ", want: 0},
		{name: "前后空白裁剪", raw: " 2d ", want: 48 * time.Hour},
		{name: "非法值回退默认", raw: "abc", want: 5 * time.Minute, wantErr: true},
		{name: "缺数字回退默认", raw: "d", want: 5 * time.Minute, wantErr: true},
		{name: "负数回退默认", raw: "-5m", want: 5 * time.Minute, wantErr: true},
		{name: "负数天回退默认", raw: "-1d", want: 5 * time.Minute, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseTimeout(c.raw)
			if (err != nil) != c.wantErr {
				t.Fatalf("ParseTimeout(%q) err = %v, wantErr = %v", c.raw, err, c.wantErr)
			}
			if got != c.want {
				t.Fatalf("ParseTimeout(%q) = %s, want %s", c.raw, got, c.want)
			}
		})
	}
}

// TestTimeoutFromEnv 验证环境变量驱动（含未配置的默认值）。
func TestTimeoutFromEnv(t *testing.T) {
	t.Setenv(EnvTimeout, "2d")
	if got := TimeoutFromEnv(); got != 48*time.Hour {
		t.Fatalf("应读取 2d → 48h，实际 %s", got)
	}
	t.Setenv(EnvTimeout, "0")
	if got := TimeoutFromEnv(); got != 0 {
		t.Fatalf("0 应表示无超时，实际 %s", got)
	}
	t.Setenv(EnvTimeout, "非法值")
	if got := TimeoutFromEnv(); got != 5*time.Minute {
		t.Fatalf("非法值应回退默认 5m，实际 %s", got)
	}
	t.Setenv(EnvTimeout, "")
	if got := TimeoutFromEnv(); got != 5*time.Minute {
		t.Fatalf("未配置应回退默认 5m，实际 %s", got)
	}
}

// TestNewFromConfigUsesEnvTimeout 验证 NewFromConfig / NewFromEnv 读取环境变量超时。
func TestNewFromConfigUsesEnvTimeout(t *testing.T) {
	t.Setenv(EnvTimeout, "48h")
	c := NewFromConfig(llm.Config{BaseURL: "http://x", APIKey: "k", Model: "m"})
	if c == nil {
		t.Fatal("完整配置应返回 client")
	}
	if c.Timeout() != 48*time.Hour {
		t.Fatalf("NewFromConfig 应使用环境变量超时 48h，实际 %s", c.Timeout())
	}

	t.Setenv("ANTHROPIC_BASE_URL", "http://x")
	ce := NewFromEnv()
	if ce == nil {
		t.Fatal("设置了 ANTHROPIC_* 应返回 client")
	}
	if ce.Timeout() != 48*time.Hour {
		t.Fatalf("NewFromEnv 应使用环境变量超时 48h，实际 %s", ce.Timeout())
	}
}

// TestSetTimeout 验证 SetTimeout 可覆盖超时（含 0 = 无超时）与 nil 安全。
func TestSetTimeout(t *testing.T) {
	c := NewFromConfig(llm.Config{BaseURL: "http://x", APIKey: "k", Model: "m"})
	c.SetTimeout(0)
	if c.Timeout() != 0 {
		t.Fatalf("SetTimeout(0) 后应为 0（无超时），实际 %s", c.Timeout())
	}
	c.SetTimeout(36 * time.Hour)
	if c.Timeout() != 36*time.Hour {
		t.Fatalf("SetTimeout 未生效，实际 %s", c.Timeout())
	}

	var nilC *Client
	nilC.SetTimeout(time.Hour) // 不应 panic
	if nilC.Timeout() != 0 {
		t.Fatalf("nil client 的 Timeout 应为 0")
	}
}

// TestTimeoutDesc 验证超时描述（错误信息可读性）。
func TestTimeoutDesc(t *testing.T) {
	c := &Client{timeout: 0}
	if got := c.timeoutDesc(); got == "" {
		t.Fatal("无超时也应有描述")
	}
	c.SetTimeout(2 * time.Hour)
	if got := c.timeoutDesc(); got != "超时 2h0m0s" {
		t.Fatalf("描述不符: %q", got)
	}
}

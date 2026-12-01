package adapter

import (
	"testing"
	"time"
)

// TestResolveBuildTimeoutFromEnv 覆盖 RSI_BUILD_TIMEOUT 的解析：默认 / 自定义 / 0=不设上限 / 非法回退。
func TestResolveBuildTimeoutFromEnv(t *testing.T) {
	// 测试结束后恢复默认，避免影响同包其他用例（shellTimeout 是进程级配置）。
	t.Cleanup(func() { setShellTimeout(defaultShellTimeout, false) })

	cases := []struct {
		name          string
		raw           string
		wantTimeout   time.Duration
		wantUnlimited bool
		wantErr       bool
	}{
		{"未配置保持 600s", "", 600 * time.Second, false, false},
		{"自定义 30m", "30m", 30 * time.Minute, false, false},
		{"自定义 2h", "2h", 2 * time.Hour, false, false},
		{"两天", "2d", 48 * time.Hour, false, false},
		{"零=不设上限", "0", unlimitedShellTimeout, true, false},
		{"非法配置回退默认", "十个分钟", 600 * time.Second, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setShellTimeout(defaultShellTimeout, false)
			got, err := applyShellTimeout(c.raw)
			if c.wantErr && err == nil {
				t.Fatalf("applyShellTimeout(%q) 期望错误，实际 nil", c.raw)
			}
			if !c.wantErr && err != nil {
				t.Fatalf("applyShellTimeout(%q) 意外错误: %v", c.raw, err)
			}
			if got != c.wantTimeout {
				t.Fatalf("applyShellTimeout(%q) = %s, 期望 %s", c.raw, got, c.wantTimeout)
			}
			if ShellTimeout() != c.wantTimeout {
				t.Fatalf("ShellTimeout() = %s, 期望 %s", ShellTimeout(), c.wantTimeout)
			}
			if ShellTimeoutUnlimited() != c.wantUnlimited {
				t.Fatalf("ShellTimeoutUnlimited() = %v, 期望 %v", ShellTimeoutUnlimited(), c.wantUnlimited)
			}
		})
	}
}

// TestShellTimeoutFlowsIntoBuildSpecDefault 验证配置生效后 BuildSpec 的默认超时随之变化。
func TestShellTimeoutFlowsIntoBuildSpecDefault(t *testing.T) {
	t.Cleanup(func() { setShellTimeout(defaultShellTimeout, false) })

	SetShellTimeout(45 * time.Minute)
	if got := TimeoutOrDefault(0); got != int((45 * time.Minute).Seconds()) {
		t.Fatalf("TimeoutOrDefault(0) = %d, 期望 %d", got, int((45 * time.Minute).Seconds()))
	}
	// 显式声明的超时优先级高于全局默认。
	if got := TimeoutOrDefault(120); got != 120 {
		t.Fatalf("TimeoutOrDefault(120) = %d, 期望 120", got)
	}

	SetShellTimeout(0)
	if got := TimeoutOrDefault(0); got != int(unlimitedShellTimeout.Seconds()) {
		t.Fatalf("不设上限时 TimeoutOrDefault(0) = %d, 期望 %d", got, int(unlimitedShellTimeout.Seconds()))
	}
	if desc := DescribeShellTimeout(); desc == "" {
		t.Fatalf("DescribeShellTimeout 不应为空")
	}
}

// TestRunShellCommandUsesConfiguredTimeout 验证命令执行走配置后的超时（短命令不受影响）。
func TestRunShellCommandUsesConfiguredTimeout(t *testing.T) {
	t.Cleanup(func() { setShellTimeout(defaultShellTimeout, false) })

	SetShellTimeout(30 * time.Second)
	out, err := RunShellCommand(t.TempDir(), "echo rsi-build-timeout-ok")
	if err != nil {
		t.Fatalf("RunShellCommand 失败: %v", err)
	}
	if string(out) == "" {
		t.Fatalf("RunShellCommand 输出为空")
	}
}

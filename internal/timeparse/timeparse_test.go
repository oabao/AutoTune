package timeparse

import (
	"testing"
	"time"
)

// TestParse 覆盖空串 / 零（不设上限）/ Go duration / 天语法 / 非法值回退。
func TestParse(t *testing.T) {
	def := 10 * time.Minute
	cases := []struct {
		name    string
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{"未配置回退默认", "", def, false},
		{"空白回退默认", "   ", def, false},
		{"零表示不设上限", "0", 0, false},
		{"带符号零", "+0", 0, false},
		{"分钟语法", "30m", 30 * time.Minute, false},
		{"小时语法", "2h", 2 * time.Hour, false},
		{"天语法", "2d", 48 * time.Hour, false},
		{"小数天语法", "1.5d", 36 * time.Hour, false},
		{"组合语法", "1h30m", 90 * time.Minute, false},
		{"负数非法", "-5m", def, true},
		{"垃圾输入非法", "abc", def, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Parse(c.raw, def)
			if c.wantErr {
				if err == nil {
					t.Fatalf("Parse(%q) 期望返回错误，实际 nil", c.raw)
				}
			} else if err != nil {
				t.Fatalf("Parse(%q) 意外错误: %v", c.raw, err)
			}
			if got != c.want {
				t.Fatalf("Parse(%q) = %s, 期望 %s", c.raw, got, c.want)
			}
		})
	}
}

// TestParseZeroDefault 验证调用方没有默认值（def=0）时空串保持 0（不设上限）。
func TestParseZeroDefault(t *testing.T) {
	got, err := Parse("", 0)
	if err != nil {
		t.Fatalf("Parse(\"\", 0) 意外错误: %v", err)
	}
	if got != 0 {
		t.Fatalf("Parse(\"\", 0) = %s, 期望 0", got)
	}
}

package codingagent

import (
	"strings"
	"testing"

	"rsi-platform/internal/llm"
)

func TestNewFromConfig_EmptyReturnsNil(t *testing.T) {
	if c := NewFromConfig(llm.Config{}); c != nil {
		t.Fatalf("空配置应返回 nil，got %v", c)
	}
	if c := NewFromConfig(llm.Config{BaseURL: "http://x", Model: "m"}); c != nil {
		t.Fatalf("缺 APIKey 应返回 nil")
	}
	if c := NewFromConfig(llm.Config{BaseURL: "http://x", APIKey: "k", Model: "m"}); c == nil {
		t.Fatalf("完整配置应返回 client")
	}
}

func TestOptimizeSource_NilClientError(t *testing.T) {
	var c *Client
	_, err := c.OptimizeSource(nil, "/tmp", "task")
	if err == nil || !strings.Contains(err.Error(), "不可用") {
		t.Fatalf("nil client 应报「不可用」，got %v", err)
	}
}

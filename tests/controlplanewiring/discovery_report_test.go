package controlplanewiring

// 本文件是「发现报告字段」的产品接线验收：领域程序的 domain_adapter / 领域能力数量
// 与「L4 受限提示」都由真实领域 Adapter 的 Manifest 决定，只有真实实现能回答（J1+J2）。

import (
	"testing"

	"rsi-platform/internal/controlplane"
)

func TestDiscoveryReportFieldsRegression(t *testing.T) {
	r := newRegistryWithBuiltins(t)

	reports := map[string]*controlplane.DiscoveryReport{}
	for _, id := range []string{"go-demo", "py-demo", "cpp-demo", "java-demo", "starrocks", "pulsar"} {
		rep, err := r.Discover(id)
		if err != nil {
			t.Fatalf("Discover(%s) 失败: %v", id, err)
		}
		reports[id] = rep
	}

	// 语言/领域适配器字段（P0-3 组合结果）。
	if reports["go-demo"].LanguageAdapter != "go-adapter" {
		t.Errorf("go-demo language_adapter 应为 go-adapter，实际 %s", reports["go-demo"].LanguageAdapter)
	}
	if reports["starrocks"].LanguageAdapter != "cpp-adapter" || reports["starrocks"].DomainAdapter != "starrocks-adapter" {
		t.Errorf("starrocks 适配器字段错误: language=%s domain=%s", reports["starrocks"].LanguageAdapter, reports["starrocks"].DomainAdapter)
	}
	if reports["pulsar"].LanguageAdapter != "java-adapter" || reports["pulsar"].DomainAdapter != "pulsar-adapter" {
		t.Errorf("pulsar 适配器字段错误: language=%s domain=%s", reports["pulsar"].LanguageAdapter, reports["pulsar"].DomainAdapter)
	}

	// 领域能力数量回归（P0-5）。
	if n := len(reports["starrocks"].DomainCapabilities); n != 6 {
		t.Errorf("starrocks domain_capabilities 应为 6，实际 %d", n)
	}
	if n := len(reports["pulsar"].DomainCapabilities); n != 8 {
		t.Errorf("pulsar domain_capabilities 应为 8，实际 %d", n)
	}
	for _, id := range []string{"go-demo", "py-demo", "cpp-demo", "java-demo"} {
		if n := len(reports[id].DomainCapabilities); n != 0 {
			t.Errorf("%s domain_capabilities 应为 0，实际 %d", id, n)
		}
	}

	// 能力清单与受限能力（语言 Adapter 不含 L3/L4，领域 Adapter 同理）。
	if len(reports["go-demo"].Capabilities) == 0 {
		t.Errorf("go-demo capabilities 不应为空")
	}
	if !containsStr(reports["go-demo"].Limitations, "源码优化（需 L3 能力）") {
		t.Errorf("go-demo 应含源码优化受限提示")
	}
	if !containsStr(reports["starrocks"].Limitations, "分布式联合调优（需 L4 能力）") {
		t.Errorf("starrocks 应含分布式联合调优受限提示")
	}
}

// containsStr 判断字符串列表是否包含指定值（测试断言辅助）。
func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

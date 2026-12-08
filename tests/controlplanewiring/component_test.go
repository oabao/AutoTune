package controlplanewiring

// 本文件是领域能力清单的产品接线验收（P0-5 / P1a §2.4 的产品侧对应物）。
//
// 为什么迁出（J1）：断言里逐个点名了某个领域 Adapter 的 op 名、中文 Label 与
// Description —— 这些是**产品事实**，改成中性串就等于把「验证真实声明」换成
// 「验证我自己写的常量」。
//
// 留侧（internal/controlplane/component_test.go）保留用中性桩钉住的不变量：
// 「实现了 DomainOperationInvoker ≠ 支持所有 op」（决策 D4）。

import (
	"testing"

	"rsi-platform/internal/controlplane"
)

func TestDomainCapabilitiesStarRocks(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	caps := r.DomainCapabilities("starrocks")
	if len(caps) != 6 {
		t.Fatalf("starrocks 应返回 6 项领域能力，实际 %d", len(caps))
	}
	want := []controlplane.DomainCapability{
		{Name: "get_be_configs", Label: "BE 配置读取", Description: "读取 BE 全部配置项（key=value）", Available: true},
		{Name: "collect_compaction_metrics", Label: "Compaction 指标", Description: "采集 base/cumulative/update 三类 Compaction 的耗时、字节、delta、请求数与 IO", Available: true},
		{Name: "collect_query_profile", Label: "查询 Profile", Description: "统计查询延迟分布（P50/P99/max），刻画查询干扰", Available: true},
		{Name: "apply_be_config", Label: "BE 配置变更", Description: "安全变更 BE 配置（记录旧值，可回滚）", Available: true},
		{Name: "validate_data", Label: "数据正确性验证", Description: "校验基准表 sum(val) 与解析解一致", Available: true},
		{Name: "rollback_config", Label: "配置回滚", Description: "回滚 BE 配置到上次变更前", Available: true},
	}
	for i, w := range want {
		got := caps[i]
		if got.Name != w.Name || got.Label != w.Label || got.Description != w.Description || got.Available != w.Available {
			t.Errorf("第 %d 项不匹配: got=%+v want=%+v", i, got, w)
		}
	}
}

func TestDomainCapabilitiesPulsar(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	caps := r.DomainCapabilities("pulsar")
	if len(caps) != 8 {
		t.Fatalf("pulsar 应返回 8 项领域能力，实际 %d", len(caps))
	}
	names := []string{
		"get_broker_config", "collect_publish_metrics", "collect_consume_metrics",
		"collect_backlog_metrics", "validate_message_integrity", "validate_recovery",
		"apply_broker_config", "rollback_config",
	}
	for i, n := range names {
		if caps[i].Name != n {
			t.Errorf("第 %d 项应为 %s，实际 %s", i, n, caps[i].Name)
		}
		if !caps[i].Available {
			t.Errorf("pulsar 领域能力 %s 应可用", n)
		}
	}
}

// TestSupportsDomainOpDispatch 钉住「跨产品的 op 名互不支持」。
//
// 等价改写（p1b-design §3.5）：原用例调的是未导出的 r.supportsDomainOp，
// 迁出后不可见。这里改用导出面 DomainCapabilities 断言**能力清单里根本不出现**该 op
// —— 等价且更强：不只看 bool，还看清单本身（清单里出现就说明声明错了）。
func TestSupportsDomainOpDispatch(t *testing.T) {
	r := newRegistryWithBuiltins(t)

	sr, err := r.Resolve("starrocks")
	if err != nil {
		t.Fatalf("Resolve(starrocks) 失败: %v", err)
	}
	srNames := map[string]bool{}
	for _, c := range r.DomainCapabilities("starrocks") {
		srNames[c.Name] = true
	}
	if !srNames["get_be_configs"] {
		t.Errorf("starrocks 应支持 get_be_configs，实际能力清单 %v", srNames)
	}
	if srNames["collect_backlog_metrics"] {
		t.Errorf("starrocks 能力清单不应包含 collect_backlog_metrics")
	}

	pl, err := r.Resolve("pulsar")
	if err != nil {
		t.Fatalf("Resolve(pulsar) 失败: %v", err)
	}
	plNames := map[string]bool{}
	for _, c := range r.DomainCapabilities("pulsar") {
		plNames[c.Name] = true
	}
	if !plNames["collect_backlog_metrics"] {
		t.Errorf("pulsar 应支持 collect_backlog_metrics，实际能力清单 %v", plNames)
	}
	if plNames["get_be_configs"] {
		t.Errorf("pulsar 能力清单不应包含 get_be_configs")
	}

	// 两个领域 Adapter 必须是不同的实例（否则上面两组断言其实在验同一个对象）。
	if sr.DomainAdapter == pl.DomainAdapter {
		t.Errorf("starrocks 与 pulsar 应解析出不同的领域 Adapter，实际都是 %v", sr.DomainAdapter)
	}
}

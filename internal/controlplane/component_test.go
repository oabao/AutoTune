package controlplane

import (
	"testing"
)

func TestDomainCapabilitiesStarRocks(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	caps := r.DomainCapabilities("starrocks")
	if len(caps) != 6 {
		t.Fatalf("starrocks 应返回 6 项领域能力，实际 %d", len(caps))
	}
	want := []DomainCapability{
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

func TestDomainCapabilitiesDemoNil(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	for _, id := range []string{"go-demo", "py-demo", "cpp-demo", "java-demo"} {
		if caps := r.DomainCapabilities(id); caps != nil {
			t.Errorf("%s 应无领域能力，实际 %v", id, caps)
		}
	}
}

func TestSupportsDomainOpDispatch(t *testing.T) {
	r := newRegistryWithBuiltins(t)

	sr, err := r.Resolve("starrocks")
	if err != nil {
		t.Fatalf("Resolve(starrocks) 失败: %v", err)
	}
	if !r.supportsDomainOp(sr.DomainAdapter, "get_be_configs") {
		t.Errorf("starrocks 应支持 get_be_configs")
	}
	if r.supportsDomainOp(sr.DomainAdapter, "collect_backlog_metrics") {
		t.Errorf("starrocks 不应支持 collect_backlog_metrics")
	}

	pl, err := r.Resolve("pulsar")
	if err != nil {
		t.Fatalf("Resolve(pulsar) 失败: %v", err)
	}
	if !r.supportsDomainOp(pl.DomainAdapter, "collect_backlog_metrics") {
		t.Errorf("pulsar 应支持 collect_backlog_metrics")
	}
	if r.supportsDomainOp(pl.DomainAdapter, "get_be_configs") {
		t.Errorf("pulsar 不应支持 get_be_configs")
	}
}

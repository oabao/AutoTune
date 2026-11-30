package starrocks

import "testing"

func TestParseVarzConfigs(t *testing.T) {
	html := `<html><head><title>StarRocks</title></head><body>
<a>MemTracker</a><a>Memory</a><a>Configs</a>
<div>Configurations</div>
<pre>abort_on_large_memory_allocation=false
compact_threads=4
compaction_max_memory_limit=-1
base_compaction_interval_seconds_since_last_operation=86400
</pre>
<div>Memory</div>
</body></html>`
	cfg := parseVarzConfigs(html)
	if cfg["compact_threads"] != "4" {
		t.Fatalf("compact_threads 应为 4，got %q", cfg["compact_threads"])
	}
	if cfg["compaction_max_memory_limit"] != "-1" {
		t.Fatalf("compaction_max_memory_limit 应为 -1，got %q", cfg["compaction_max_memory_limit"])
	}
	if len(cfg) != 4 {
		t.Fatalf("应提取 4 个配置项，got %d: %v", len(cfg), cfg)
	}
}

func TestParseVarzConfigs_NoConfigurations(t *testing.T) {
	if cfg := parseVarzConfigs("<html><body>nothing</body></html>"); cfg != nil {
		t.Fatalf("无 Configurations 区块应返回 nil，got %v", cfg)
	}
}

func TestParseCompactionMetrics(t *testing.T) {
	text := `# TYPE starrocks_be_base_compaction_task_cost_time_ms gauge
starrocks_be_base_compaction_task_cost_time_ms 18
starrocks_be_base_compaction_task_byte_per_second 46227
starrocks_be_compaction_bytes_total{type="base"} 4505989
starrocks_be_compaction_bytes_total{type="cumulative"} 0
starrocks_be_compaction_deltas_total{type="update"} 4036
starrocks_be_engine_requests_total{status="total",type="base_compaction"} 123
starrocks_be_engine_requests_total{status="total",type="publish"} 9999
starrocks_be_io_read_bytes{tag="COMPACTION"} 1983033
starrocks_be_io_write_bytes{tag="COMPACTION"} 1843858
`
	m := parseCompactionMetrics(text)
	if m["base_compaction_cost_time_ms"] != 18 {
		t.Fatalf("base_compaction_cost_time_ms 应为 18，got %v", m["base_compaction_cost_time_ms"])
	}
	if m["compaction_bytes_base"] != 4505989 {
		t.Fatalf("compaction_bytes_base 应为 4505989，got %v", m["compaction_bytes_base"])
	}
	if m["base_compaction_requests"] != 123 {
		t.Fatalf("base_compaction_requests 应为 123，got %v", m["base_compaction_requests"])
	}
	// 非 compaction 的 engine_requests 应被过滤。
	if _, ok := m["publish_requests"]; ok {
		t.Fatalf("publish 请求不应出现在 compaction 指标中")
	}
	if m["compaction_io_read_bytes"] != 1983033 {
		t.Fatalf("compaction_io_read_bytes 应为 1983033，got %v", m["compaction_io_read_bytes"])
	}
}

func TestCompactionMetricUnit(t *testing.T) {
	cases := map[string]string{
		"base_compaction_cost_time_ms":    "ms",
		"base_compaction_byte_per_second": "byte_per_sec",
		"compaction_bytes_base":           "bytes",
		"compaction_deltas_base":          "count",
	}
	for name, want := range cases {
		if got := compactionMetricUnit(name); got != want {
			t.Fatalf("%s 单位应为 %s，got %s", name, want, got)
		}
	}
}

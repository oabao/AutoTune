package starrocks

import (
	"os"
	"testing"

	"rsi-platform/internal/adapter"
)

// testDSN 从环境变量读取 StarRocks 连接串，默认本机 allin1。
func testDSN() string {
	if dsn := os.Getenv("STARROCKS_DSN"); dsn != "" {
		return dsn
	}
	return "root@tcp(127.0.0.1:9030)/"
}

// newTestAdapter 创建 Adapter，连接失败则跳过测试。
func newTestAdapter(t *testing.T) *Adapter {
	t.Helper()
	a := New(testDSN())
	if _, err := a.connect(); err != nil {
		t.Skipf("StarRocks 不可用，跳过: %v", err)
	}
	return a
}

func TestStarRocksDescribe(t *testing.T) {
	a := New(testDSN())
	m := a.Describe()
	if m.AdapterID != "starrocks-adapter" {
		t.Errorf("AdapterID 错误: %s", m.AdapterID)
	}
	if m.Type != adapter.AdapterTypeDomain {
		t.Errorf("Type 应为 domain，实际 %s", m.Type)
	}
	if m.CapabilityLevel != adapter.CapabilityBenchmark {
		t.Errorf("能力分级应为 L2，实际 %s", m.CapabilityLevel)
	}
}

func TestStarRocksDiscover(t *testing.T) {
	a := newTestAdapter(t)
	r, err := a.Discover(&adapter.Context{})
	if err != nil {
		t.Fatalf("Discover 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("Discover 应成功: %s", r.Error)
	}
	if r.Data["version"] == "" {
		t.Errorf("应识别版本")
	}
	if r.Data["fe_count"] == nil || r.Data["be_count"] == nil {
		t.Errorf("应发现 FE/BE 节点数")
	}
	t.Logf("Discover: %+v", r.Data)
}

func TestStarRocksValidateEnvironment(t *testing.T) {
	a := newTestAdapter(t)
	r, _ := a.ValidateEnvironment(&adapter.Context{})
	if r.Status != adapter.StatusSuccess {
		t.Errorf("连接应成功: %s", r.Error)
	}
}

func TestStarRocksInspect(t *testing.T) {
	a := newTestAdapter(t)
	r, _ := a.Inspect(&adapter.Context{})
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("Inspect 应成功: %s", r.Error)
	}
	if r.Data["version"] == "" {
		t.Errorf("Inspect 应含版本")
	}
}

func TestStarRocksDiscoverParameters(t *testing.T) {
	a := newTestAdapter(t)
	r, _ := a.DiscoverParameters(&adapter.Context{})
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("DiscoverParameters 应成功: %s", r.Error)
	}
	if len(r.Parameters) == 0 {
		t.Errorf("应发现 FE 配置参数")
	}
	t.Logf("发现 %d 个参数", len(r.Parameters))
}

func TestStarRocksCollectMetrics(t *testing.T) {
	a := newTestAdapter(t)
	r, _ := a.CollectMetrics(&adapter.Context{})
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("CollectMetrics 应成功: %s", r.Error)
	}
	if _, ok := r.Metrics["cpu_used_pct"]; !ok {
		t.Errorf("应采集 BE CPU 使用率")
	}
	if _, ok := r.Metrics["mem_used_pct"]; !ok {
		t.Errorf("应采集 BE 内存使用率")
	}
	t.Logf("Metrics: %+v", r.Metrics)
}

func TestStarRocksBenchmark(t *testing.T) {
	a := newTestAdapter(t)
	r, err := a.Benchmark(&adapter.Context{})
	if err != nil {
		t.Fatalf("Benchmark 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("Benchmark 应成功: %s", r.Error)
	}
	if r.Metrics["query_latency_ms"].Value < 0 {
		t.Errorf("查询延迟应为非负")
	}
	if r.Data["checksum"] == nil {
		t.Errorf("应输出 checksum")
	}
	t.Logf("Benchmark: latency=%vms rows=%v checksum=%v",
		r.Metrics["query_latency_ms"].Value, r.Metrics["rows_scanned"].Value, r.Data["checksum"])
}

func TestStarRocksValidateCorrectness(t *testing.T) {
	a := newTestAdapter(t)
	// 先跑一次 Benchmark 建表并导入数据。
	_, _ = a.Benchmark(&adapter.Context{})
	r, err := a.ValidateCorrectness(&adapter.Context{})
	if err != nil {
		t.Fatalf("ValidateCorrectness 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("正确性应通过: %s", r.Error)
	}
	if r.Data["passed"] != true {
		t.Errorf("正确性应通过")
	}
}

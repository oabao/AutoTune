package pulsar

import (
	"os"
	"testing"

	"rsi-platform/internal/adapter"
)

func testAdminURL() string {
	if u := os.Getenv("PULSAR_ADMIN_URL"); u != "" {
		return u
	}
	return "http://127.0.0.1:8080"
}

func newTestAdapter(t *testing.T) *Adapter {
	t.Helper()
	a := New(testAdminURL(), "pulsar://127.0.0.1:6650")
	if _, err := a.connect(); err != nil {
		t.Skipf("Pulsar 不可用，跳过: %v", err)
	}
	return a
}

func TestPulsarDescribe(t *testing.T) {
	a := New(testAdminURL(), "")
	m := a.Describe()
	if m.AdapterID != "pulsar-adapter" {
		t.Errorf("AdapterID 错误: %s", m.AdapterID)
	}
	if m.Type != adapter.AdapterTypeDomain {
		t.Errorf("Type 应为 domain，实际 %s", m.Type)
	}
}

func TestPulsarDiscover(t *testing.T) {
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
	if r.Data["broker_count"] == nil {
		t.Errorf("应发现 broker 数")
	}
	t.Logf("Discover: %+v", r.Data)
}

func TestPulsarValidateEnvironment(t *testing.T) {
	a := newTestAdapter(t)
	r, _ := a.ValidateEnvironment(&adapter.Context{})
	if r.Status != adapter.StatusSuccess {
		t.Errorf("连接应成功: %s", r.Error)
	}
}

func TestPulsarDiscoverParameters(t *testing.T) {
	a := newTestAdapter(t)
	r, _ := a.DiscoverParameters(&adapter.Context{})
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("DiscoverParameters 应成功: %s", r.Error)
	}
	if len(r.Parameters) == 0 {
		t.Errorf("应发现 broker 配置参数")
	}
	t.Logf("发现 %d 个参数", len(r.Parameters))
}

func TestPulsarCollectMetrics(t *testing.T) {
	a := newTestAdapter(t)
	r, _ := a.CollectMetrics(&adapter.Context{})
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("CollectMetrics 应成功: %s", r.Error)
	}
	// 应含消息速率或积压指标。
	if len(r.Metrics) == 0 {
		t.Errorf("应采集 broker 指标")
	}
	t.Logf("Metrics: %+v", r.Metrics)
}

func TestPulsarBenchmark(t *testing.T) {
	a := newTestAdapter(t)
	r, err := a.Benchmark(&adapter.Context{})
	if err != nil {
		t.Fatalf("Benchmark 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("Benchmark 应成功: %s", r.Error)
	}
	if r.Metrics["produce_rate"].Value <= 0 {
		t.Errorf("生产速率应为正")
	}
	t.Logf("Benchmark: produce_rate=%v msg/sec", r.Metrics["produce_rate"].Value)
}

func TestPulsarValidateCorrectness(t *testing.T) {
	a := newTestAdapter(t)
	r, err := a.ValidateCorrectness(&adapter.Context{})
	if err != nil {
		t.Fatalf("ValidateCorrectness 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("正确性应通过（消息无丢失）: %s", r.Error)
	}
	if r.Data["passed"] != true {
		t.Errorf("正确性应通过")
	}
	t.Logf("正确性通过，收到 %v 条消息", r.Data["received"])
}

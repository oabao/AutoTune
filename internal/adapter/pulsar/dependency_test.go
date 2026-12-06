package pulsar

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件测试 Pulsar Adapter 的执行期依赖采集（对账节点 13）。

// TestObserveUnconfiguredIsUnobserved 验证两个地址都空时报「无法观测」。
//
// 不能报 observed=true + 空事实：那会让对账判 BLOCKED（断言集群全下线），
// 而真实原因是「没配地址」。
func TestObserveUnconfiguredIsUnobserved(t *testing.T) {
	a := New("", "")
	obs := a.ObserveDependencyStatus()
	if obs.Observed {
		t.Fatal("未配置地址时必须 observed=false")
	}
	if len(obs.Facts) != 0 {
		t.Fatalf("未观测不应产出事实: %v", obs.Facts)
	}
	if obs.Reason == "" {
		t.Fatal("应说明缺什么配置")
	}
}

// TestObserveNilAdapterIsUnobserved 验证 nil 接收者不 panic 且不撒谎。
func TestObserveNilAdapterIsUnobserved(t *testing.T) {
	var a *Adapter
	obs := a.ObserveDependencyStatus()
	if obs.Observed {
		t.Fatal("nil Adapter 不知道集群地址，observed 必须为 false")
	}
}

// TestObserveProbesBrokerAndService 验证两条通路都被真实探测。
//
// Admin 用 httptest 起真实 HTTP 服务、service 用真实监听端口：
// 这条测试要证明「探测发生了」，而不是「返回了某个常量」。
func TestObserveProbesBrokerAndService(t *testing.T) {
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/admin/v2/brokers/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer admin.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer ln.Close()
	svcAddr := ln.Addr().String()

	a := New(admin.URL, "pulsar://"+svcAddr)
	obs := a.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("配了地址就是观测过")
	}
	broker := pulsarFactByID(t, obs.Facts, "pulsar-broker")
	if !broker.Healthy {
		t.Fatalf("/admin/v2/brokers/health 返回 200 应判健康: %+v", broker)
	}
	if broker.Kind != "http" {
		t.Fatalf("broker 观测方式应为 http，实际 %s", broker.Kind)
	}
	service := pulsarFactByID(t, obs.Facts, "pulsar-service")
	if !service.Healthy {
		t.Fatalf("二进制端口 %s 正在监听，应判健康: %+v", svcAddr, service)
	}
	if service.Endpoint != svcAddr {
		t.Fatalf("service 端点应为解析后的 host:port（%s），实际 %s", svcAddr, service.Endpoint)
	}
	if service.Kind != "tcp" {
		t.Fatalf("service 观测方式应为 tcp，实际 %s", service.Kind)
	}
}

// TestObserveReportsUnhealthyWhenBrokerDown 验证 Admin 报错时判不健康。
func TestObserveReportsUnhealthyWhenBrokerDown(t *testing.T) {
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer admin.Close()

	a := New(admin.URL, "pulsar://127.0.0.1:1")
	obs := a.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("地址配了就是观测过（连不上不等于没观测）")
	}
	if pulsarFactByID(t, obs.Facts, "pulsar-broker").Healthy {
		t.Fatal("Admin 返回 503 不该判健康")
	}
	if pulsarFactByID(t, obs.Facts, "pulsar-service").Healthy {
		t.Fatal("端口 1 无人监听，不该判健康")
	}
}

// TestServiceTCPAddr 覆盖 serviceURL 解析的边界。
func TestServiceTCPAddr(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
		ok   bool
	}{
		{"标准", "pulsar://127.0.0.1:6650", "127.0.0.1:6650", true},
		{"ssl", "pulsar+ssl://broker:6651", "broker:6651", true},
		{"裸 host:port", "127.0.0.1:6650", "127.0.0.1:6650", true},
		{"缺端口补默认", "pulsar://127.0.0.1", "127.0.0.1:6650", true},
		{"空串", "", "", false},
		{"只有 scheme", "pulsar://", "", false},
	}
	for _, c := range cases {
		got, ok := serviceTCPAddr(c.in)
		if ok != c.ok {
			t.Fatalf("%s: ok 应为 %v，实际 %v（in=%q）", c.name, c.ok, ok, c.in)
		}
		if ok && got != c.want {
			t.Fatalf("%s: 期望 %q，实际 %q", c.name, c.want, got)
		}
	}
}

// TestObserveUnparsableServiceURLIsNotProbed 验证解析不出地址时记「没探」。
//
// 与「不健康」区分：解析不出目标地址时平台**根本没机会去看**，
// 说「不健康」是编造结论。Admin 那一侧配了就照常探，整体仍 observed=true。
func TestObserveUnparsableServiceURLIsNotProbed(t *testing.T) {
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer admin.Close()

	a := New(admin.URL, "pulsar://") // 只有 scheme，解析不出 host:port
	obs := a.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("Admin 配了就是观测过（一侧解析失败不等于整体没观测）")
	}
	if !pulsarFactByID(t, obs.Facts, "pulsar-broker").Probed() {
		t.Fatal("broker 端点配了，应是探测结果")
	}
	service := pulsarFactByID(t, obs.Facts, "pulsar-service")
	if service.Probed() {
		t.Fatalf("Service 地址解析不出来，这条不该是探测结果: %+v", service)
	}
	if service.UnhealthyNow() {
		t.Fatal("「没探」不能表达成「不健康」")
	}
	if service.NotProbed == "" {
		t.Fatal("未探测必须说明原因")
	}
	if service.Endpoint != "" {
		t.Fatalf("未探测不该带端点: %q", service.Endpoint)
	}
}

// TestObserveDependenciesMatchesStatus 验证两个接口口径一致。
func TestObserveDependenciesMatchesStatus(t *testing.T) {
	a := New("", "")
	facts := a.ObserveDependencies()
	obs := a.ObserveDependencyStatus()
	if len(facts) != len(obs.Facts) {
		t.Fatalf("两个接口口径不一致: %d vs %d", len(facts), len(obs.Facts))
	}
}

// TestPulsarImplementsObserverInterfaces 验证接口真的被实现。
func TestPulsarImplementsObserverInterfaces(t *testing.T) {
	var a any = New("", "")
	if _, ok := a.(adapter.DependencyObserver); !ok {
		t.Fatal("Adapter 必须实现 adapter.DependencyObserver")
	}
	if _, ok := a.(adapter.DependencyObservationReporter); !ok {
		t.Fatal("Adapter 必须实现 adapter.DependencyObservationReporter")
	}
}

// pulsarFactByID 取出指定 ID 的事实（不存在即失败）。
func pulsarFactByID(t *testing.T, facts []adapter.LiveDependencyFact, id string) adapter.LiveDependencyFact {
	t.Helper()
	for _, f := range facts {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("缺少事实 %s: %+v", id, facts)
	return adapter.LiveDependencyFact{}
}

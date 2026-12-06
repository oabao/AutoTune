package starrocks

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件测试 StarRocks Adapter 的执行期依赖采集（对账节点 13）。
//
// 这是唯一"有真实外部依赖"的验收点：必须证明它**真的探测**，
// 而不是恒定返回某个值。

// TestObserveUnconfiguredIsUnobserved 验证没配 DSN 时报「无法观测」。
//
// 这是本 Adapter 最关键的一条诚实例：拿不到集群地址时，平台**不知道**
// 依赖状况。报 observed=false（UNOBSERVED）而不是 observed=true + 空事实
// （那会判 BLOCKED，等于断言「集群全下线了」—— 而实际上压根没配）。
func TestObserveUnconfiguredIsUnobserved(t *testing.T) {
	a := New("")
	obs := a.ObserveDependencyStatus()
	if obs.Observed {
		t.Fatal("未配置 DSN 时必须 observed=false（不知道连哪，不能假装查过了）")
	}
	if len(obs.Facts) != 0 {
		t.Fatalf("未观测不应产出事实: %v", obs.Facts)
	}
	if !strings.Contains(obs.Reason, "DSN") {
		t.Fatalf("原因应说明缺什么: %q", obs.Reason)
	}
}

// TestObserveSkipsProbingWhenDSNUnparsable 验证解析失败也不假装观测过。
func TestObserveSkipsProbingWhenDSNUnparsable(t *testing.T) {
	a := New("root@localhost/")
	obs := a.ObserveDependencyStatus()
	if obs.Observed {
		t.Fatal("DSN 里没有 tcp(...) 地址时应 observed=false")
	}
	if len(obs.Facts) != 0 {
		t.Fatalf("不应产出事实: %v", obs.Facts)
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

// TestObserveProbesLiveFEPort 验证 FE 端口活着时被观测为健康。
//
// 用真实监听端口而不是 mock：这里要证明的就是「探测真的发生了」。
// 恒定返回 Healthy=true 的实现也能过「不健康→false」的测试（只要它
// 恰好不返回 true），所以两个方向都要测。
func TestObserveProbesLiveFEPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer ln.Close()
	addr := ln.Addr().String()

	// BE 也指到一个真实在听的 HTTP 服务，避免测试受本机 8040 状态影响。
	be := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"status":"OK","version":"3.1.4"}`))
	}))
	defer be.Close()
	t.Setenv("STARROCKS_BE_HTTP", be.URL)

	a := New("root@tcp(" + addr + ")/")
	obs := a.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("配置齐全时必须 observed=true")
	}
	fe := factByID(t, obs.Facts, "starrocks-fe")
	if !fe.Healthy {
		t.Fatalf("FE 端口 %s 正在监听，应判健康: %+v", addr, fe)
	}
	if fe.Endpoint != addr {
		t.Fatalf("FE 端点应为 DSN 里的地址 %s，实际 %s", addr, fe.Endpoint)
	}
	if fe.Kind != "tcp" {
		t.Fatalf("FE 观测方式应为 tcp，实际 %s", fe.Kind)
	}
	beFact := factByID(t, obs.Facts, "starrocks-be")
	if !beFact.Healthy {
		t.Fatalf("BE /api/health 返回 200 应判健康: %+v", beFact)
	}
	if beFact.Version != "3.1.4" {
		t.Fatalf("应解析出 BE 版本，实际 %q", beFact.Version)
	}
	if beFact.Kind != "http" {
		t.Fatalf("BE 观测方式应为 http，实际 %s", beFact.Kind)
	}
}

// TestObserveReportsUnhealthyWhenPortClosed 验证连不上时判**不健康**但**观测过**。
//
// 两个断言的组合才是关键：
//	observed=true  + Healthy=false ⇒ BLOCKED（依赖不可用，环境问题可重试）
//	observed=false                ⇒ UNOBSERVED（没核对过）
// 集群地址配了、连不上，属于前者。
func TestObserveReportsUnhealthyWhenPortClosed(t *testing.T) {
	// 拿一个刚释放的端口：此刻必然无人监听。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	be := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer be.Close()
	t.Setenv("STARROCKS_BE_HTTP", be.URL)

	a := New("root@tcp(" + addr + ")/")
	obs := a.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("地址配了就是观测过（连不上不等于没观测）")
	}
	fe := factByID(t, obs.Facts, "starrocks-fe")
	if fe.Healthy {
		t.Fatalf("端口 %s 已关闭，不该判健康", addr)
	}
	if beFact := factByID(t, obs.Facts, "starrocks-be"); beFact.Healthy {
		t.Fatal("BE 返回 500 不该判健康")
	}
}

// TestFEEndpointFromDSN 覆盖 DSN 解析的边界。
//
// 解析错了会让探测打到一个不存在的地址，结论永远是「不健康」——
// 症状是「集群明明好的，对账一直 BLOCKED」。
func TestFEEndpointFromDSN(t *testing.T) {
	cases := []struct {
		name string
		dsn  string
		want string
		ok   bool
	}{
		{"标准", "root@tcp(127.0.0.1:9030)/", "127.0.0.1:9030", true},
		{"带库名", "root:pw@tcp(db.fe:9031)/rsi_bench", "db.fe:9031", true},
		{"缺端口补默认", "root@tcp(127.0.0.1)/", "127.0.0.1:9030", true},
		{"裸端口", "root@tcp(:9030)/", "127.0.0.1:9030", true},
		{"多余 scheme", "root@tcp(http://10.0.0.1:9030)/", "10.0.0.1:9030", true},
		{"空地址", "root@tcp()/", "", false},
		{"无 tcp 段", "root@localhost/", "", false},
		{"空串", "", "", false},
	}
	for _, c := range cases {
		got, ok := feEndpointFromDSN(c.dsn)
		if ok != c.ok {
			t.Fatalf("%s: ok 应为 %v，实际 %v（dsn=%q）", c.name, c.ok, ok, c.dsn)
		}
		if ok && got != c.want {
			t.Fatalf("%s: 期望 %q，实际 %q", c.name, c.want, got)
		}
	}
}

// TestBEBaseURLFromEnvReportsConfigured 验证「配置了没有」能被调用方知道。
//
// 这个 bool 是 T01 修假事实的关键：调用方必须能区分「用户配的端点」
// 与「平台猜的端点」。猜的端点不能用来判健康 —— 控制面与集群不同机时
// 它必然连不上，于是「没配环境变量」会被报成「BE 挂了」。
func TestBEBaseURLFromEnvReportsConfigured(t *testing.T) {
	t.Setenv("STARROCKS_BE_HTTP", "")
	if u, ok := beBaseURLFromEnv(); ok || u != "" {
		t.Fatalf("未配置时应返回 ok=false 且空端点，实际 %q/%v", u, ok)
	}

	t.Setenv("STARROCKS_BE_HTTP", "http://10.0.0.9:8040/")
	u, ok := beBaseURLFromEnv()
	if !ok {
		t.Fatal("配置了应返回 ok=true")
	}
	if u != "http://10.0.0.9:8040" {
		t.Fatalf("应去掉尾斜杠，实际 %q", u)
	}
}

// TestObserveUnconfiguredBENotProbed 验证 BE 端点未配置时记「没探」。
//
// T01 之前这里用缺省 http://127.0.0.1:8040 去探，控制面与集群不同机时
// 必然连不上 ⇒ Healthy=false ⇒ 所有没设 STARROCKS_BE_HTTP 的实验被判不健康。
func TestObserveUnconfiguredBENotProbed(t *testing.T) {
	t.Setenv("STARROCKS_BE_HTTP", "")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer ln.Close()

	a := New("root@tcp(" + ln.Addr().String() + ")/")
	obs := a.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("DSN 配了就是观测过")
	}
	be := factByID(t, obs.Facts, "starrocks-be")
	if be.Probed() {
		t.Fatalf("STARROCKS_BE_HTTP 未配置，BE 这条不该是探测结果: %+v", be)
	}
	if be.UnhealthyNow() {
		t.Fatal("「没探」不能表达成「不健康」")
	}
	if be.Endpoint != "" {
		t.Fatalf("未配置时不能使用猜测端点（127.0.0.1:8040）: %q", be.Endpoint)
	}
	if !strings.Contains(be.NotProbed, "STARROCKS_BE_HTTP") {
		t.Fatalf("未探测原因应点名缺哪个配置: %q", be.NotProbed)
	}
}

// TestObserveDependenciesMatchesStatus 验证两个接口口径一致。
func TestObserveDependenciesMatchesStatus(t *testing.T) {
	a := New("")
	facts := a.ObserveDependencies()
	obs := a.ObserveDependencyStatus()
	if len(facts) != len(obs.Facts) {
		t.Fatalf("两个接口口径不一致: %d vs %d", len(facts), len(obs.Facts))
	}
}

// TestStarrocksImplementsObserverInterfaces 验证接口真的被实现。
func TestStarrocksImplementsObserverInterfaces(t *testing.T) {
	var a any = New("")
	if _, ok := a.(adapter.DependencyObserver); !ok {
		t.Fatal("Adapter 必须实现 adapter.DependencyObserver")
	}
	if _, ok := a.(adapter.DependencyObservationReporter); !ok {
		t.Fatal("Adapter 必须实现 adapter.DependencyObservationReporter")
	}
}

// factByID 取出指定 ID 的事实（不存在即失败）。
func factByID(t *testing.T, facts []adapter.LiveDependencyFact, id string) adapter.LiveDependencyFact {
	t.Helper()
	for _, f := range facts {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("缺少事实 %s: %+v", id, facts)
	return adapter.LiveDependencyFact{}
}

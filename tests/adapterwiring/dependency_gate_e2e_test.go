package adapterwiring

// 本文件是 P1-3 T01 的**端到端**验收：真实 Adapter → CollectLiveFacts →
// GateDependencies。
//
// 为什么放在本包（tests/adapterwiring）而不是 internal/adapter：本文件以**真实产品
// Adapter** 为被测对象（import starrocks/pulsar/goadapter）。Core 不得依赖具体
// Adapter（platform-positioning §10.1），故这类用例只能落在 tests/ 层。
// 原注释说的「放外部测试包是为了避免循环依赖」在本批之后已不是理由 —— 现在
// internal/adapter 顶层出现任何具体 Adapter 的 import，corehygiene 会直接报
// 「新增依赖边」并让 TestNoProductNamesInCoreHygiene 变红。
//
// # 它守的是什么
//
// 两份假事实（T01 之前）会让门禁在**没做过任何探测**的情况下产出结论：
//
//	starrocks 没配 STARROCKS_BE_HTTP ⇒ 猜一个 127.0.0.1:8040 去探 ⇒ 连不上
//	                                ⇒ Healthy=false ⇒ 「BE 不健康」
//	pulsar 没配 adminURL            ⇒ Endpoint="admin://未配置" + Healthy=false
//
// 后果不是「保守」，是把**接线缺省**当成环境故障：所有没设那个环境变量的
// 实验都会被判不健康或阻断。这两条测试就是防止它回来。

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/adapter/pulsar"
	"rsi-platform/internal/adapter/starrocks"
)

// liveTCPStub 起一个真实监听端口，返回其地址。
//
// 用真实监听而不是 mock：这些用例要证明的是「探测真的发生了」——
// 恒定返回常量的实现也能过单方向断言，只有一对方向（活着/死了）都测，
// 才能把「探过」与「没探」区分开。
func liveTCPStub(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().String()
}

// liveAdminStub 起一个真实 HTTP 服务，模拟 broker 健康端点。
func liveAdminStub(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/admin/v2/brokers/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// deadHTTPURL 返回一个此刻必然无人监听、也不会被复用的 http 地址。
func deadHTTPURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return "http://" + addr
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

// snapshot 用采集结果构造门禁输入（与未来 optimizer 侧的 SnapshotDependencies 同形）。
func snapshot(observer any, expected ...string) adapter.DependencySnapshot {
	facts, observed := adapter.CollectLiveFacts(observer)
	return adapter.DependencySnapshot{
		Observed:   observed,
		Live:       facts,
		Expected:   expected,
		ProbeScope: "control_plane",
	}
}

// TestGateUnobservedForUnconfiguredAdapters 是缺陷 ① 的端到端断言。
//
// 两个领域 Adapter 在**完全没配置**时自报 Observed=false（没法观测）。
// 没有声明时，结论必须是 UNOBSERVED（该对但没法对），而**不是**
// NO_DEPENDENCIES/SKIPPED（无需核对）。
func TestGateUnobservedForUnconfiguredAdapters(t *testing.T) {
	cases := []struct {
		name     string
		observer any
	}{
		{"starrocks(未配置 DSN)", starrocks.New("")},
		{"pulsar(未配置地址)", pulsar.New("", "")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			snap := snapshot(c.observer)
			if snap.Observed {
				t.Fatal("前置条件不成立：完全没配置时适配器应自报 Observed=false")
			}
			v := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
			if v.Status != adapter.GateUnobserved {
				t.Fatalf("没法核对 ⇒ UNOBSERVED，实际 %s（%s）", v.Status, v.Reason)
			}
			if len(v.QualificationCodes) != 1 ||
				v.QualificationCodes[0] != adapter.QualDependencyUnobserved {
				t.Fatalf("应剥夺资格: %v", v.QualificationCodes)
			}
			if v.Block {
				t.Fatal("零值策略是宽松，不该阻断")
			}
			// 严格模式：调用方显式立场 ⇒ 阻断。
			strict := adapter.GateDependencies(snap, adapter.DependencyPolicy{RequireObservable: true})
			if strict.Status != adapter.GateBlocked || !strict.Block {
				t.Fatalf("严格模式应 BLOCKED，实际 %s Block=%v", strict.Status, strict.Block)
			}
		})
	}
}

// TestPulsarUnconfiguredSideIsNotProbed 是缺陷 ②（pulsar）的回归。
//
// 只配 adminURL、没配 serviceURL：service 那条通路一次探测都没做。
// 必须表达为 NotProbed，而不是 Healthy=false。
func TestPulsarUnconfiguredSideIsNotProbed(t *testing.T) {
	// 用真实在听的端口证明「探过的那一条真的探了」，避免测试依赖 6650。
	adminURL := liveAdminStub(t)
	a := pulsar.New(adminURL, "")
	obs := a.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("配了 adminURL 就该 observed=true")
	}

	broker := factByID(t, obs.Facts, "pulsar-broker")
	if !broker.Probed() || !broker.Healthy {
		t.Fatalf("admin 端点返回 200，应判「探过且健康」: %+v", broker)
	}

	service := factByID(t, obs.Facts, "pulsar-service")
	if service.Probed() {
		t.Fatalf("serviceURL 未配置，这条不该是一次探测结果: %+v", service)
	}
	if service.NotProbed == "" {
		t.Fatal("未探测必须说明原因（否则下游无法与「探了不健康」区分）")
	}
	if service.Endpoint != "" {
		t.Fatalf("未探测不该带端点（把「未配置」写进 Endpoint 就再也分不清真假）: %q",
			service.Endpoint)
	}
	if service.UnhealthyNow() {
		t.Fatal("没探过的依赖不是「不健康」")
	}
	if !strings.Contains(obs.Reason, "未探测") {
		t.Fatalf("观测结论应点明哪一侧没探: %q", obs.Reason)
	}

	// 门禁：无声明，探过的那条健康 ⇒ LIVE_HEALTHY，且点名未探测项。
	v := adapter.GateDependencies(snapshot(a), adapter.DependencyPolicy{})
	if v.Status != adapter.GateLiveHealthy {
		t.Fatalf("应 LIVE_HEALTHY（未探项不参与健康判定），实际 %s（%s）", v.Status, v.Reason)
	}
	if len(v.Unhealthy) != 0 {
		t.Fatalf("未探项不该进不健康列表: %v", v.Unhealthy)
	}
	if len(v.NotProbed) != 1 || v.NotProbed[0] != "pulsar-service" {
		t.Fatalf("应列出未探测项: %v", v.NotProbed)
	}
	if len(v.NotProbedNotes) != 1 || !strings.Contains(v.NotProbedNotes[0], "Service 地址") {
		t.Fatalf("应带出未探测原因（用户据此知道配什么）: %v", v.NotProbedNotes)
	}
}

// TestPulsarUnconfiguredAdminIsNotProbed 是缺陷 ②（pulsar）的另一个方向。
//
// 只配 serviceURL、没配 adminURL —— 这正是决策文档点名的那条假事实：
// 原实现仍发一条 pulsar-broker 事实，Endpoint 写 "admin://未配置"、
// Healthy=false（一次探测都没做却宣称不健康）。
//
// 两个方向都要测：只测一个方向时，「哪一侧被漏探测」写反了照样能通过。
func TestPulsarUnconfiguredAdminIsNotProbed(t *testing.T) {
	// service 指向一个必然无人监听的端口：让它成为「探了且不健康」的对照组。
	a := pulsar.New("", "pulsar://127.0.0.1:1")
	obs := a.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("配了 serviceURL 就该 observed=true")
	}

	broker := factByID(t, obs.Facts, "pulsar-broker")
	if broker.Probed() {
		t.Fatalf("adminURL 未配置，这条不该是一次探测结果: %+v", broker)
	}
	if broker.UnhealthyNow() {
		t.Fatal("没探过的 broker 不是「不健康」")
	}
	if broker.Endpoint != "" {
		t.Fatalf("未探测不该带端点（原实现塞了 \"admin://未配置\"）: %q", broker.Endpoint)
	}
	if broker.NotProbed == "" {
		t.Fatal("未探测必须说明原因")
	}

	// service 是探过的对照组：端口 1 无人监听 ⇒ 真的不健康。
	service := factByID(t, obs.Facts, "pulsar-service")
	if !service.Probed() || !service.UnhealthyNow() {
		t.Fatalf("端口 1 无人监听，service 应是「探过且不健康」: %+v", service)
	}

	v := adapter.GateDependencies(snapshot(a), adapter.DependencyPolicy{})
	if v.Status != adapter.GateLiveUnhealthy {
		t.Fatalf("只有 service 真的不健康 ⇒ LIVE_UNHEALTHY，实际 %s（%s）", v.Status, v.Reason)
	}
	if len(v.Unhealthy) != 1 || v.Unhealthy[0] != "pulsar-service" {
		t.Fatalf("不健康列表只该有 service: %v", v.Unhealthy)
	}
	if len(v.NotProbed) != 1 || v.NotProbed[0] != "pulsar-broker" {
		t.Fatalf("未探测列表只该有 broker: %v", v.NotProbed)
	}
}

// TestStarrocksUnconfiguredBEIsNotProbed 是缺陷 ②（starrocks）的回归。
//
// STARROCKS_BE_HTTP 未配置时**不得**用猜的 127.0.0.1:8040 去探并报不健康。
func TestStarrocksUnconfiguredBEIsNotProbed(t *testing.T) {
	t.Setenv("STARROCKS_BE_HTTP", "")
	feAddr := liveTCPStub(t)
	a := starrocks.New("root@tcp(" + feAddr + ")/")
	obs := a.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("配了 DSN 就该 observed=true")
	}

	fe := factByID(t, obs.Facts, "starrocks-fe")
	if !fe.Probed() || !fe.Healthy {
		t.Fatalf("FE 端口正在监听，应判「探过且健康」: %+v", fe)
	}

	be := factByID(t, obs.Facts, "starrocks-be")
	if be.Probed() {
		t.Fatalf("BE 端点未配置，这条不该是一次探测结果: %+v", be)
	}
	if be.Endpoint != "" {
		t.Fatalf("未配置时不能使用猜测端点（控制面与集群不同机时必然判不健康）: %q", be.Endpoint)
	}
	if !strings.Contains(be.NotProbed, "STARROCKS_BE_HTTP") {
		t.Fatalf("未探测原因应点名缺哪个配置: %q", be.NotProbed)
	}
	if be.UnhealthyNow() {
		t.Fatal("没探过的 BE 不是「不健康」")
	}

	v := adapter.GateDependencies(snapshot(a), adapter.DependencyPolicy{})
	if v.Status != adapter.GateLiveHealthy {
		t.Fatalf("应 LIVE_HEALTHY，实际 %s（%s）", v.Status, v.Reason)
	}
	if len(v.NotProbed) != 1 || v.NotProbed[0] != "starrocks-be" {
		t.Fatalf("应列出未探测项: %v", v.NotProbed)
	}
	// 用户自救的唯一线索：缺哪个环境变量。只给 ID 时用户不知道该设什么。
	if len(v.NotProbedNotes) != 1 || !strings.Contains(v.NotProbedNotes[0], "STARROCKS_BE_HTTP") {
		t.Fatalf("应带出「缺哪个配置」的说明: %v", v.NotProbedNotes)
	}
}

// TestStarrocksConfiguredButDownIsUnhealthy 是对照组：配了端点且探到失败。
//
// 与上一条一起才构成「真的探测了」的证明 ——
// 恒定返回 NotProbed 的实现能过「未配置 ⇒ NotProbed」，
// 恒定返回 Healthy 的实现能过「配置了 ⇒ 健康」。
func TestStarrocksConfiguredButDownIsUnhealthy(t *testing.T) {
	// 拿一个刚释放的端口当 BE：此刻必然无人监听。
	deadURL := deadHTTPURL(t)
	t.Setenv("STARROCKS_BE_HTTP", deadURL)

	feAddr := liveTCPStub(t)
	a := starrocks.New("root@tcp(" + feAddr + ")/")
	obs := a.ObserveDependencyStatus()
	be := factByID(t, obs.Facts, "starrocks-be")
	if !be.Probed() {
		t.Fatalf("配了端点就必须是探测结果: %+v", be)
	}
	if !be.UnhealthyNow() {
		t.Fatalf("端点配置了但连不上 ⇒ 不健康: %+v", be)
	}

	v := adapter.GateDependencies(snapshot(a), adapter.DependencyPolicy{})
	if v.Status != adapter.GateLiveUnhealthy {
		t.Fatalf("应 LIVE_UNHEALTHY，实际 %s（%s）", v.Status, v.Reason)
	}
	if len(v.Unhealthy) != 1 || v.Unhealthy[0] != "starrocks-be" {
		t.Fatalf("不健康列表不对: %v", v.Unhealthy)
	}
}

// TestGateNoDependenciesForPureComputeAdapter 覆盖 8 个纯计算 Adapter 的分支 ②。
//
// 它们恒返回「观测过 + 零事实」⇒ NO_DEPENDENCIES，不挂任何资格码。
// 若这里变成 PASSED/UNOBSERVED，8 个 demo 程序的报告会凭空多出噪音。
func TestGateNoDependenciesForPureComputeAdapter(t *testing.T) {
	snap := snapshot(goadapter.New())
	if !snap.Observed {
		t.Fatal("纯计算 Adapter 必须自报观测过（零事实 = 查过了没有）")
	}
	v := adapter.GateDependencies(snap, adapter.DependencyPolicy{})
	if v.Status != adapter.GateNoDependencies {
		t.Fatalf("应 NO_DEPENDENCIES，实际 %s（%s）", v.Status, v.Reason)
	}
	if v.Block || len(v.QualificationCodes) != 0 {
		t.Fatalf("不阻断不挂资格: Block=%v codes=%v", v.Block, v.QualificationCodes)
	}
}

// TestDomainAdapterDeclarationsMatchObservedFacts 是「声明与观测逐字对齐」的守门测试。
//
// # 为什么这条最要紧
//
// 声明少了或拼错了，会产出一个**比不判更糟**的结论：未声明但观测到 ⇒
// 进 Unexpected ⇒ DRIFTED ⇒ 剥夺资格。也就是说，**配置完全正确的用户**
// 会被判「环境与声明不符」，而报告里只会写「未声明的依赖：starrocks-be」。
//
// 所以声明集与观测集必须**逐字一致、且与配置无关**：
// 同一个 Adapter 在「全都配了」和「只配了一部分」两种情况下，产出的 ID 集合
// 必须相同（只是某些条目从「探过」变成「未探测」）。这条测试同时钉住
// 「补了新的探测点却忘了声明」和「声明了一个没人产出的名字」两个方向。
//
// ★ 比较基准是「观察器在**所有**配置分支下可能产出的 ID 并集」，不是某一次
// 观察的结果 —— 因此下面的用例表必须覆盖每条会产出事实的分支。
// **新增配置分支（例如 DSN 指向只读集群、或再拆一条通路）时，必须同步扩这张表**，
// 否则「并集」会悄悄变小而这条测试仍然绿 —— 那时它守的不再是「集合相等」，
// 只是「这一次两边碰巧对上了」。
func TestDomainAdapterDeclarationsMatchObservedFacts(t *testing.T) {
	feAddr := liveTCPStub(t)
	beStub := liveAdminStub(t)

	cases := []struct {
		name     string
		observer adapter.Adapter
	}{
		{"starrocks(FE+BE 都配了)", starrocks.New("root@tcp(" + feAddr + ")/")},
		{"pulsar(broker+service 都配了)", pulsar.New(beStub, "pulsar://127.0.0.1:1")},
		{"pulsar(只配 service)", pulsar.New("", "pulsar://127.0.0.1:1")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// starrocks 的 BE 端点来自环境变量，两条 starrocks 用例分别覆盖
			// 「配了」与「没配」，都必须产出 starrocks-be 这个 ID。
			if strings.Contains(c.name, "starrocks") && strings.Contains(c.name, "都配了") {
				t.Setenv("STARROCKS_BE_HTTP", beStub)
			}
			observer := c.observer.(adapter.DependencyObservationReporter)
			obs := observer.ObserveDependencyStatus()

			declared := c.observer.Describe().Dependencies
			if len(declared) == 0 {
				t.Fatalf("%s 没有声明任何依赖：未声明时门禁只能做 LIVE_* 判定，"+
					"对账的期望侧缺失", c.name)
			}

			observedIDs := make(map[string]bool, len(obs.Facts))
			for _, f := range obs.Facts {
				if observedIDs[f.ID] {
					t.Fatalf("观测产出了重复 ID %q（对账按 ID 建索引，重复会静默丢事实）", f.ID)
				}
				observedIDs[f.ID] = true
			}
			declaredSet := make(map[string]bool, len(declared))
			for _, id := range declared {
				if declaredSet[id] {
					t.Fatalf("声明里有重复 ID %q", id)
				}
				declaredSet[id] = true
			}

			for id := range observedIDs {
				if !declaredSet[id] {
					t.Fatalf("观测到 %q 但没声明：正确配置的用户会被判 Unexpected ⇒ DRIFTED ⇒ 剥夺资格",
						id)
				}
			}
			for id := range declaredSet {
				if !observedIDs[id] {
					t.Fatalf("声明了 %q 但观测侧从不产出该事实：⇒ 永久「缺失」⇒ BLOCKED", id)
				}
			}
		})
	}

	// 第三条：starrocks 的 BE 端点未配置时，ID 集合必须不变（只是变成未探测）。
	t.Run("starrocks(BE 未配置)", func(t *testing.T) {
		t.Setenv("STARROCKS_BE_HTTP", "")
		a := starrocks.New("root@tcp(" + feAddr + ")/")
		obs := a.ObserveDependencyStatus()
		ids := make([]string, 0, len(obs.Facts))
		for _, f := range obs.Facts {
			ids = append(ids, f.ID)
		}
		if len(ids) != 2 || !strings.Contains(strings.Join(ids, ","), "starrocks-fe") ||
			!strings.Contains(strings.Join(ids, ","), "starrocks-be") {
			t.Fatalf("BE 未配置时仍必须产出两条事实（BE 那条是 NotProbed），实际 %v", ids)
		}
		if len(a.Describe().Dependencies) != 2 {
			t.Fatalf("声明条数必须与事实条数一致: %v", a.Describe().Dependencies)
		}
	})
}

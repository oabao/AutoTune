package pulsar

// 本文件实现 Pulsar Domain Adapter 的执行期依赖采集（对账节点 13）。
//
// # 为什么这里要真的探测
//
// Pulsar 是真外部依赖：控制面的 discover/benchmark 都经 Admin REST（8080）
// 与二进制协议（6650）。接入时集群健康，几小时后某个 broker 掉了 —— 这时
// 拿接入时的基线判「依赖正常」，实验会在残缺集群上跑。对账要的是执行期
// **重新看一眼**。
//
// # 探测口径：两条通路各一条事实
//
//	broker（http）：GET {admin}/admin/v2/brokers/health 返回 200
//	service（tcp） ：serviceURL（pulsar://host:6650）能否建 TCP 连接
//
// 分成两条而不是合成一条「健康/不健康」：
// 两种故障的排障方向完全不同 —— Admin 挂了可能是鉴权或 broker 进程问题，
// 二进制端口不可达是网络/监听问题。合成一条会在报告里丢掉这个区别。
//
// 刻意**不**用 /admin/v2/brokers/version 之外的重量级接口：对账在候选循环
// 里跑，观测本身不该成为被测集群的负载来源。
//
// # observed 语义
//
//	adminURL 与 serviceURL 都为空 ⇒ observed=false：
//	  平台**不知道**集群在哪，这是「不知道有没有依赖」（UNOBSERVED），
//	  不是「依赖全下线」（BLOCKED）。两者排障方向完全不同。
//	配了地址但连不上 ⇒ observed=true + Healthy=false：「查了，连不上」。

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// 编译期断言：漏实现就编译不过，而不是运行期退化成 UNOBSERVED。
var (
	_ adapter.DependencyObserver            = (*Adapter)(nil)
	_ adapter.DependencyObservationReporter = (*Adapter)(nil)
)

const (
	// defaultPulsarServicePort 是 broker 二进制协议默认端口。
	defaultPulsarServicePort = "6650"
)

// ObserveDependencies 采集执行期依赖事实（不带观测结论的版本）。
func (a *Adapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return a.ObserveDependencyStatus().Facts
}

// ObserveDependencyStatus 探测 broker Admin 与二进制端口并返回观测结论。
func (a *Adapter) ObserveDependencyStatus() adapter.DependencyObservation {
	if a == nil {
		return adapter.DependencyObservation{
			Observed: false,
			Reason:   "Pulsar Adapter 为 nil，无法确定集群地址，未做执行期依赖采集",
		}
	}
	adminURL := strings.TrimSpace(a.adminURL)
	serviceURL := strings.TrimSpace(a.serviceURL)
	if adminURL == "" && serviceURL == "" {
		return adapter.DependencyObservation{
			Observed: false,
			Reason:   "未配置 Pulsar Admin/Service 地址，无法确定集群位置，未做执行期依赖采集",
		}
	}

	now := time.Now().UnixMilli()
	facts := make([]adapter.LiveDependencyFact, 0, 2)

	// broker（Admin REST 健康端点）。
	brokerEndpoint := adminURL
	if brokerEndpoint == "" {
		brokerEndpoint = "admin://未配置"
	}
	brokerHealthy := false
	if adminURL != "" {
		brokerHealthy = probePulsarAdminHealth(adminURL, adapter.DependencyProbeTimeout)
	}
	facts = append(facts, adapter.LiveDependencyFact{
		ID:           "pulsar-broker",
		Kind:         "http",
		Endpoint:     brokerEndpoint,
		Healthy:      brokerHealthy,
		ObservedAtMs: now,
	})

	// service（二进制协议端口存活性）。
	serviceAddr, addrOK := serviceTCPAddr(serviceURL)
	serviceEndpoint := serviceURL
	if addrOK {
		serviceEndpoint = serviceAddr
	}
	serviceHealthy := false
	if addrOK {
		serviceHealthy = adapter.ProbeTCPAlive(serviceAddr, adapter.DependencyProbeTimeout)
	}
	facts = append(facts, adapter.LiveDependencyFact{
		ID:           "pulsar-service",
		Kind:         "tcp",
		Endpoint:     serviceEndpoint,
		Healthy:      serviceHealthy,
		ObservedAtMs: now,
	})

	return adapter.DependencyObservation{
		Facts:    facts,
		Observed: true,
		Reason:   "已探测 Pulsar broker（http /admin/v2/brokers/health）与二进制端口（tcp）",
	}
}

// serviceTCPAddr 从 pulsar://host:port 解析出 host:port。
//
// 容忍几类常见写法：pulsar+ssl://、http://、无 scheme（裸 host:port）。
// 缺端口时补 6650。解析不出来返回 false —— 由调用方把它记成「该条不健康」，
// 而不是让整个观测判 observed=false（Admin 那条事实仍然有效）。
func serviceTCPAddr(serviceURL string) (string, bool) {
	raw := strings.TrimSpace(serviceURL)
	if raw == "" {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "pulsar://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", false
	}
	host := u.Hostname()
	port := u.Port()
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = defaultPulsarServicePort
	}
	return net.JoinHostPort(host, port), true
}

// probePulsarAdminHealth 探测 broker 健康端点（200 即健康）。
func probePulsarAdminHealth(adminURL string, timeout time.Duration) bool {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(strings.TrimRight(adminURL, "/") + "/admin/v2/brokers/health")
	if err != nil {
		return false
	}
	// 关连接的错误不影响结论。
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode == http.StatusOK
}

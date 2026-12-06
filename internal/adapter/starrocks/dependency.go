package starrocks

// 本文件实现 StarRocks Domain Adapter 的执行期依赖采集（对账节点 13）。
//
// # 为什么这里必须真的探测
//
// StarRocks 是**真外部依赖**的载体：控制面连 FE 的 MySQL 协议（9030），
// BE 的 HTTP 接口（8040）。接入（Discovery）时集群可能是好的，几小时后
// 某个 BE 挂了、FE 重启了 —— 这时拿接入时的基线去判「依赖正常」，实验会
// 在降级的集群上跑出**看起来正常但不可比**的数字。对账的全部价值就在
// 「执行期重新看一眼」。
//
// # 探测口径：只探存活性，不做重量级探测
//
//	FE：DSN 里那个 tcp(host:port) 能不能建 TCP 连接
//	BE：GET /api/health 返回 200
//
// 刻意不在这里跑 SQL、不查 version()、不读 /varz：观测点在对账节点，
// 它会被每个候选复用；在这里做重量级探测等于给每次对账加一次集群查询，
// 反而污染被测系统的负载（对账本身不该成为被测对象的干扰源）。
//
// # 为什么「拿不到配置」要报 observed=false
//
//	配置缺失（DSN 为空 / 解析不出地址）⇒ 平台**不知道**这个集群在哪。
//	  这是「不知道有没有依赖」，不是「依赖全下线」：前者是 UNOBSERVED
//	  （报告上明写「未核对依赖现状」），后者是 BLOCKED（环境问题，可重试）。
//	  两者排障方向完全不同 —— 报错方向搞反会让人去查一个根本没配的东西
//	  对应的集群，或者反过来把「压根没配」当环境故障反复重试。
//
//	配置齐全但探测失败 ⇒ observed=true + 对应事实 Health=false：
//	  「查了，连不上」。这才是 BLOCKED。
//
//	配置**部分**齐全（FE 有 DSN、BE 端点没配）⇒ observed=true，
//	  没配的那一条进 Facts 但 NotProbed 非空：「这条没去看」。
//	  ★ 不能报 Healthy=false —— 那会把「没配置」记成「BE 挂了」，
//	  于是每一个没设 STARROCKS_BE_HTTP 的实验都被判不健康。这是 T01 修的缺陷。
//
// 注意最小接口 ObserveDependencies 无法表达前者，所以本 Adapter 同时实现
// 可选的 adapter.DependencyObservationReporter。

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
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
	// defaultFEMySQLPort 是 FE 的默认 MySQL 协议端口。
	defaultFEMySQLPort = "9030"

	// 依赖 ID：**声明侧（Manifest.Dependencies）与观测侧共用这两个常量**。
	//
	// 为什么不用字面量各写一遍：两侧比对的就是这个字符串，手抄一次就多一次
	// 漂移机会，而漂移的后果是静默的 —— 声明写了 "starrocks-fe"、观测写成
	// "starrocks_fe"，结果是永久「缺失」（BLOCKED）+ 永久「未声明的依赖」（DRIFTED），
	// 两条结论都是假的，且没有任何报错指向这个拼写差异。
	dependencyIDFE = "starrocks-fe"
	dependencyIDBE = "starrocks-be"
)

// dsnAddrRe 从 MySQL DSN 中提取 tcp(...) 里的地址。
//
//	go-sql-driver 的 DSN 形如 "root@tcp(127.0.0.1:9030)/"，用正则而不是
//	net/url：DSN 不是标准 URL（没有 scheme，且 user:pass@ 是拼接形式）。
var dsnAddrRe = regexp.MustCompile(`tcp\(([^)]+)\)`)

// ObserveDependencies 采集执行期依赖事实（不带观测结论的版本）。
func (a *Adapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return a.ObserveDependencyStatus().Facts
}

// ObserveDependencyStatus 探测 FE/BE 并返回带观测结论的结果。
func (a *Adapter) ObserveDependencyStatus() adapter.DependencyObservation {
	if a == nil {
		return adapter.DependencyObservation{
			Observed: false,
			Reason:   "StarRocks Adapter 为 nil，无法确定集群地址，未做执行期依赖采集",
		}
	}
	dsn := strings.TrimSpace(a.dsn)
	if dsn == "" {
		return adapter.DependencyObservation{
			Observed: false,
			Reason:   "未配置 FE DSN，无法确定集群地址，未做执行期依赖采集",
		}
	}
	feAddr, ok := feEndpointFromDSN(dsn)
	if !ok {
		return adapter.DependencyObservation{
			Observed: false,
			Reason:   "FE DSN 无法解析出 FE 地址（需形如 root@tcp(127.0.0.1:9030)/），未做执行期依赖采集",
		}
	}

	now := time.Now().UnixMilli()
	facts := make([]adapter.LiveDependencyFact, 0, 2)

	// FE：TCP 存活性。这是控制面自己用的那条通路，最能代表「集群能否服务」。
	facts = append(facts, adapter.ProbedFact(
		dependencyIDFE,
		"tcp",
		feAddr,
		adapter.ProbeTCPAlive(feAddr, adapter.DependencyProbeTimeout),
		"",
		now,
	))

	// BE：HTTP /api/health。BE 全挂了但 FE 还在是常见故障形态，
	// 只看 FE 会把这种集群判成健康 —— 而实验里的写入全部失败。
	//
	// ★ 端点未配置时**不探**、也**不猜**：
	// T01 之前这里用缺省 http://127.0.0.1:8040 去探，控制面与集群不同机
	// 时必然连不上 ⇒ Healthy=false ⇒ 所有没设 STARROCKS_BE_HTTP 的实验
	// 被判「BE 不健康 / 依赖阻断」。那是把**接线缺省**当成环境故障。
	// 现在改成 NotProbed：既不说健康，也不说不健康，而是说「没去看」。
	beURL, beConfigured := beBaseURLFromEnv()
	if !beConfigured {
		facts = append(facts, adapter.NotProbedFact(
			dependencyIDBE,
			"http",
			"", // 不填猜测端点：填了就会被当成真端点去建连、去聚合
			"STARROCKS_BE_HTTP 未配置，无法确定 BE 端点，未做 BE 健康探测",
			now,
		))
		return adapter.DependencyObservation{
			Facts:    facts,
			Observed: true,
			Reason: "已探测 StarRocks FE（tcp）；BE 端点未配置（STARROCKS_BE_HTTP 为空），" +
				"**未探测 BE**",
		}
	}

	beHealthy, beVersion := probeBEHealth(beURL, adapter.DependencyProbeTimeout)
	facts = append(facts, adapter.ProbedFact(
		dependencyIDBE,
		"http",
		beURL,
		beHealthy,
		beVersion,
		now,
	))

	return adapter.DependencyObservation{
		Facts:    facts,
		Observed: true,
		Reason:   "已探测 StarRocks FE（tcp）与 BE（http /api/health）",
	}
}

// feEndpointFromDSN 从 MySQL DSN 解析出 FE 的 host:port。
//
// 缺端口时补 9030（FE 默认端口）；地址以 ":" 开头（如 ":9030"）时补
// 127.0.0.1 —— 与 net.Dial 对空主机的约定保持一致，避免把
// ":9030" 当成「本地 9030」而实际拨号到空主机。
func feEndpointFromDSN(dsn string) (string, bool) {
	m := dsnAddrRe.FindStringSubmatch(dsn)
	if m == nil {
		return "", false
	}
	addr := strings.TrimSpace(m[1])
	if addr == "" {
		return "", false
	}
	// 去重多余的 scheme 前缀（用户可能写成 tcp(http://host:port)，虽不合法但别崩）。
	if i := strings.Index(addr, "://"); i >= 0 {
		addr = addr[i+3:]
	}
	addr = strings.TrimSuffix(addr, "/")
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	if !strings.Contains(addr, ":") {
		addr += ":" + defaultFEMySQLPort
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || port == "" {
		return "", false
	}
	return addr, true
}

// beBaseURLFromEnv 返回 BE HTTP 基地址（环境变量 STARROCKS_BE_HTTP）
// 与**是否已配置**。
//
// 第二个返回值是 T01 加的，也是这个函数存在的理由之一：调用方必须知道
// 拿到的是「用户配置的端点」还是「平台猜的端点」。猜的端点不能用来判健康 ——
// 控制面与集群不同机时它必然连不上，于是「没配环境变量」会被报成
// 「BE 不健康」。宁可说「没探」，也不能拿猜测值栽一个环境故障。
//
// 与 beBaseURL(ctx) 分开：DependencyObserver 接口不带 Context（对账方在
// 节点 13 上没有 per-adapter 的 ctx），所以这里只能读进程环境变量。
// 注意 beBaseURL(ctx)（组件操作路径）保留 127.0.0.1:8040 缺省值：那条路径
// 是**用户显式下达的组件操作**，端点缺省时操作失败并报错是正确的；
// 而观测路径不允许用猜测值制造结论。
func beBaseURLFromEnv() (string, bool) {
	if u := strings.TrimSpace(os.Getenv("STARROCKS_BE_HTTP")); u != "" {
		return strings.TrimRight(u, "/"), true
	}
	return "", false
}

// probeBEHealth 探测 BE /api/health，返回健康状态与（能拿到时的）版本。
//
// BE 只在自认为健康时返回 200，所以「200 即健康」是这个端点的语义，
// 不需要我们再解析一遍内部状态。版本是 best-effort：
// 老版本返回纯文本 OK，拿不到版本就留空（空版本表示「没观测到」，
// 对账只有在**声明了**期望版本且双方都非空时才比版本）。
func probeBEHealth(baseURL string, timeout time.Duration) (healthy bool, version string) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/api/health")
	if err != nil {
		return false, ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return false, ""
	}
	var payload struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		// 有些版本带 status 字段；带了且明确不是 OK 时以它为准。
		if payload.Status != "" && !strings.EqualFold(payload.Status, "OK") {
			return false, strings.TrimSpace(payload.Version)
		}
		return true, strings.TrimSpace(payload.Version)
	}
	return true, ""
}

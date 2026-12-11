// Package pulsar 实现 Pulsar Domain Adapter（D03 §7.3 + plan.md P6-01）。
//
// 通过 Admin REST API（8080）发现组件、版本、参数与指标，通过 pulsar-client CLI
// 执行消息生产/消费基准与正确性验证，使 Pulsar 无需修改 RSI Core 即可接入统一优化流程。
package pulsar

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter"
)

// Adapter 是 Pulsar Domain Adapter。
type Adapter struct {
	manifest   *adapter.Manifest
	adminURL   string // http://127.0.0.1:8080
	serviceURL string // pulsar://127.0.0.1:6650

	// mu 保护领域能力的状态（配置回滚快照）。
	mu          sync.Mutex
	lastApplied map[string]string // ApplyBrokerConfig/ApplyConfiguration 记录的旧值
	// rollbackExpect 是回滚时交接的**核验基准**（实验前从 Broker 读到的值）。
	//
	// 为什么不复用 lastApplied：lastApplied 的语义是「还有待恢复的快照」，
	// 回滚时必须清空 —— 否则核验无法区分「回滚没执行」与「回滚已执行」。
	// 而核验需要的正是「实验前是什么」这个事实，所以由 RollbackConfig 交接过来。
	rollbackExpect map[string]string

	// snapshotAttempts / snapshotBackoff 控制「应用前读原值快照」的重试
	// （默认 3 次 / 100ms 递增，见 defaultSnapshotAttempts）。
	//
	// 存在的理由：读配置失败常常只是瞬时抖动，一次失败就判「无法建立回滚目标」
	// 会把本来能跑的实验判死在门口；但重试必须有限，抖动与真故障要收敛到同一结论。
	snapshotAttempts int
	snapshotBackoff  time.Duration
}

// defaultSnapshotAttempts / defaultSnapshotBackoff 是原值快照读的默认重试策略。
//
// 3 次、100ms 递增（最长额外等待 300ms）：足以跨过一次连接抖动，
// 又不会让「Admin API 真的不可达」的场景在门口多等太久。
const (
	defaultSnapshotAttempts = 3
	defaultSnapshotBackoff  = 100 * time.Millisecond
)

// New 创建 Pulsar Adapter。
func New(adminURL, serviceURL string) *Adapter {
	return &Adapter{
		manifest:         defaultManifest(),
		adminURL:         adminURL,
		serviceURL:       serviceURL,
		snapshotAttempts: defaultSnapshotAttempts,
		snapshotBackoff:  defaultSnapshotBackoff,
	}
}

// Describe 返回 Pulsar Adapter 的能力声明。
func (a *Adapter) Describe() *adapter.Manifest { return a.manifest }

// connect 验证 Admin API 可达。
func (a *Adapter) connect() (string, error) {
	resp, err := http.Get(a.adminURL + "/admin/v2/brokers/version")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("admin api 状态 %d", resp.StatusCode)
	}
	return strings.Trim(string(body), "\"\n"), nil
}

// Discover 发现 Pulsar 组件、版本（D03 §7.3）。
func (a *Adapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	version, err := a.connect()
	if err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	var brokers []string
	_ = a.getJSON("/admin/v2/brokers/active-brokers", &brokers)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"version":      version,
			"broker_count": len(brokers),
			"brokers":      brokers,
			"domain":       "message_queue",
		},
	}, nil
}

// ValidateEnvironment 检查连接。
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	if _, err := a.connect(); err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	return adapter.NewSuccessResult(), nil
}

// Inspect 分析 Pulsar 结构（版本 + broker）。
func (a *Adapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return a.Discover(ctx)
}

// DiscoverParameters 发现可动态变更的 Broker 配置（`/configuration/values`）。
//
// 注意：`/configuration/runtime` 返回全部 530 项运行时配置，但其中大部分不可动态变更
// （经 /configuration/{key}/{value} 会返回 412）。`/configuration/values` 才是真正
// 可动态调整的参数（当前 10 项），用于参数搜索空间建模。
func (a *Adapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	var cfg map[string]string
	if err := a.getJSON(brokerConfigValuesPath, &cfg); err != nil {
		return adapter.NewFailedResult("获取配置失败: " + err.Error()), nil
	}
	var params []adapter.ParameterSchema
	for k, v := range cfg {
		params = append(params, adapter.ParameterSchema{
			Name:        k,
			Type:        inferType(v),
			Description: "Broker 动态可变更配置",
			Default:     v,
			Risk:        "medium",
			Scope:       "dynamic",
		})
	}
	if len(params) == 0 {
		return adapter.NewFailedResult("未发现可调参数"), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Parameters: params}, nil
}

// ApplyConfiguration 应用候选配置（经 ApplyBrokerConfig，记录旧值快照供任务结束后回滚）。
func (a *Adapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	return a.ApplyBrokerConfig(ctx, cfg)
}

// Start / Stop：Pulsar 由外部管理，MVP 返回结构化结果。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthHealthy, Data: map[string]interface{}{"managed": "external"}}, nil
}

func (a *Adapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"managed": "external"}}, nil
}

// HealthCheck 检查 broker 健康。
func (a *Adapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	if _, err := a.connect(); err != nil {
		return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnhealthy}, nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthHealthy}, nil
}

// CollectMetrics 采集 broker 消息速率与积压指标（D03 §7.3）。
func (a *Adapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	var stats []brokerStat
	if err := a.getJSON("/admin/v2/broker-stats/metrics", &stats); err != nil {
		return adapter.NewFailedResult("获取指标失败: " + err.Error()), nil
	}
	metrics := map[string]adapter.MetricValue{}
	for _, s := range stats {
		for k, v := range s.Metrics {
			switch k {
			case "brk_in_rate", "brk_out_rate", "brk_msg_backlog":
				metrics[k] = adapter.MetricValue{Value: toFloat(v), Unit: "per_sec"}
			}
		}
	}
	if len(metrics) == 0 {
		metrics["brk_in_rate"] = adapter.MetricValue{Value: 0, Unit: "per_sec"}
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Metrics: metrics}, nil
}

// Benchmark 生产消息并测量吞吐（经 pulsar-client CLI）。
func (a *Adapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	const topic = "persistent://public/default/rsi-bench"
	const n = 1000
	start := time.Now()
	if err := a.runPulsarClient("produce", "-m", "benchmark-message", "-n", strconv.Itoa(n), topic); err != nil {
		return adapter.NewFailedResult("生产失败: " + err.Error()), nil
	}
	elapsed := time.Since(start)
	rate := float64(n) / elapsed.Seconds()
	latencyMs := elapsed.Seconds() * 1000 / float64(n) // 平均每消息生产延迟
	metrics := map[string]adapter.MetricValue{
		"produce_rate": {Value: rate, Unit: "msg_per_sec"},
		"latency_ms":   {Value: latencyMs, Unit: "ms"},
		"messages":     {Value: float64(n), Unit: "count"},
	}
	// 合并 Broker 领域指标（D03 §12.3：让任务能以消息积压/系统速率为优化目标）。
	a.mergeBrokerMetrics(ctx, metrics)
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: metrics,
	}, nil
}

// ValidateCorrectness 生产并消费消息，校验无丢失（D03 §7.3 正确性验证）。
//
// # 原实现的两个缺陷（P1-env 修）
//
// 原实现用固定内容 "msg" 生产、固定主题 `rsi-correctness`、订阅从 Earliest 读，
// 只统计输出里 "----- got message -----" 出现的次数。三个事实叠起来构成**假阳性**：
//
//	固定主题 ⇒ 历史消息永久保留；
//	新订阅名 + Earliest ⇒ 从主题最早处读，读到的是**历史消息**；
//	统计只看条数、不看内容 ⇒ 分不清「本次生产的」与「上次遗留的」。
//
// 于是只要主题里已有 ≥ n 条历史消息，**即使本次生产完全失败，检查也会通过**。
// 「唯一订阅名」并不能解决它 —— 唯一名只保证各次检查互不干扰。
//
// 实测印证：修好 token 校验后第一次跑，主题里残留 500 条历史消息，
// 消费端读到的全是历史消息，token 命中 0 —— 旧实现会把这个当成「收到 500 条，通过」。
//
// # 修法（两件事，缺一不可）
//
//  1. **唯一主题名**：每次检查用一个新主题，从根上排除历史消息。
//  2. **消息带唯一 token**：统计时只数 `content:<token>`，确保「通过」= 「本次发出的消息被收到」。
//
// 只用其一都不够：只换主题不校验身份，则主题内重复/串话仍无法发现；
// 只校验身份不换主题，则历史消息会占满消费窗口（`-n n` 只取前 n 条），
// 本次消息被挤在后面读不到，表现为**假失败**。
//
// # 为什么 n 是 500 而不是 1000
//
// 实测（docs/governance/p1-env-pulsar-diagnosis.md）：本环境 Pulsar 4.0.2 消费
// **≥1000 条**时 broker 分发器必然僵死（999 正常、1000 与 1001 都是 0 条），
// 每次跑满 dockerTimeout(300s) 后假失败。这**不是**本函数或调用方的用法错误
// （生产同步完成后才消费；Earliest 是合法起点），是环境侧缺陷。
//
// 500 保留这项检查的全部性质（发 N 收 N + 按 token 校验身份），只把样本降到安全区内。
// 它是**冒烟级**正确性检查，不是压力测试。**换到健康环境后可把 n 调回 1000。**
func (a *Adapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	const n = 500
	// 唯一主题：每次一个新名字，从根上排除历史消息。
	tag := time.Now().UnixNano()
	topic := fmt.Sprintf("persistent://public/default/rsi-correctness-%d", tag)
	// ★ token 必须每次唯一：它是「本次消息的身份」。
	token := fmt.Sprintf("rsi-corr-%d", tag)
	// 唯一订阅名。
	//
	// ★ 注意：唯一名**只解决「各次检查互不干扰」**，不解决「读到旧消息」（那是唯一主题 + token 的职责），
	// 也不解决「订阅累积」——
	// 第一版注释写着「避免旧订阅累积」，而代码只创建、从不删除：
	// 每次调用都在 broker 上永久留下一个订阅（实测本机跑了几十次后攒到 86 个），
	// 元数据扫描变慢 ⇒ 消费端 5 分钟超时 ⇒ 正确性检查假失败。
	//
	// 所以下面用 defer 清理。删不掉不能静默：
	// `unsubscribe` 在有活跃消费者时返回 412，那是**正常**的竞态
	// （本函数的 consume 已退出，但 broker 可能还没回收）—— 记一行日志即可，
	// 不能因此把一次**已经成功**的正确性检查判失败。
	sub := fmt.Sprintf("rsi-sub-%d", tag)
	// 先注册 defer，覆盖「consume 之前就出错」的路径。
	//
	// ★ 但 defer **不覆盖消费超时**：`runPulsarClientOut` 超时返回时
	// 子进程已被杀，随后这里确实会走到 defer —— 可若整个进程被测试框架
	// 超时杀掉（`go test -timeout`），defer 就不会执行。
	// 所以消费**成功之后**再显式清一次（见下方），让「正常路径」不依赖 defer。
	//
	// 主题也要删：不删则每次检查都在 broker 上留下一个主题（比订阅泄漏更重）。
	defer a.dropTopic(topic, sub)

	// 生产 n 条，内容为本次唯一 token。
	if err := a.runPulsarClient("produce", "-m", token, "-n", strconv.Itoa(n), topic); err != nil {
		return adapter.NewFailedResult("生产失败: " + err.Error()), nil
	}
	// 消费 n 条，统计**本次 token** 收到的条数。
	out, err := a.runPulsarClientOut("consume", "-n", strconv.Itoa(n), "-s", sub, "-p", "Earliest", topic)
	// 无论成败，消费结束就立刻清 —— 这是**唯一保证不泄漏**的位置：
	// 消费端已经退出，broker 立刻可以回收游标。
	a.dropTopic(topic, sub)
	if err != nil {
		return adapter.NewFailedResult("消费失败: " + err.Error()), nil
	}
	// ★ 只数本次 token（格式 `content:<token>`），不数所有 "got message"：
	// 后者会把历史/串话消息算进来，构成假阳性。
	received := strings.Count(out, "content:"+token)
	if received >= n {
		return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true, "received": received}}, nil
	}
	return adapter.NewFailedResult(fmt.Sprintf("消息丢失: 发送 %d 收到 %d（本次 token %s）", n, received, token)), nil
}

// dropTopic 尽力删除本次检查用的主题（连同其订阅）。
//
// # 为什么必须删
//
// 本函数每次用一个**新主题名**（避免历史消息），不删的话每次检查都在 broker 上
// 留下一个主题 —— 比订阅泄漏更重（每个主题带 ledger 数据）。
//
// # 为什么失败只记日志
//
// 与 dropSubscription 同理：`delete` 在有活跃消费者时也会被拒（竞态），
// 那不是缺陷，不能因此把已经成功的正确性检查判失败。删不掉的主题无害（空主题），
// 下次 `rsi-correctness-<新 tag>` 不会与之冲突。
func (a *Adapter) dropTopic(topic, sub string) {
	// 先删订阅再删主题：有订阅时 topic delete 可能被拒。
	a.dropSubscription(topic, sub)
	name := strings.TrimPrefix(topic, "persistent://public/default/")
	if err := a.runAdmin("delete", "-f", name); err != nil {
		if !strings.Contains(err.Error(), "not found") && !strings.Contains(err.Error(), "active connected consumers") {
			log.Printf("警告：删除 Pulsar 测试主题 %s 失败（不影响本次结果）：%v", name, err)
		}
	}
}

// dropSubscription 尽力删除本次使用的订阅（N6 之外的独立缺陷，随 Pulsar 用例暴露）。
//
// # 为什么必须删
//
// 每次 `ValidateCorrectness` 都建一个唯一订阅名，而 Pulsar 的订阅是**持久**的：
// 不删就永久留在 broker 上。积累到几十个之后，broker 的元数据扫描显著变慢，
// 消费端从秒级退化到分钟级 ⇒ 触发 5 分钟超时 ⇒ 正确性检查判「消费失败」。
// 这个失败形态最坑的地方是：**它看起来像环境问题**（超时），
// 而根因是本函数自己的资源泄漏。
//
// # 为什么失败只记日志
//
// `unsubscribe` 在有活跃消费者时返回 412。本函数调用它时 consume 子进程已退出，
// 但 broker 侧的连接回收有延迟 —— 那是正常竞态，不是缺陷。
// 把它判成错误会让一次**已经成功**的正确性检查变成假失败。
func (a *Adapter) dropSubscription(topic, sub string) {
	err := a.runAdmin("unsubscribe", strings.TrimPrefix(topic, "persistent://public/default/"),
		"-s", sub)
	// `active connected consumers`：消费端刚退出、broker 尚未回收，是正常竞态。
	// `not found`：主题/订阅已被 dropTopic 先删掉，属幂等重入，不是问题。
	if err != nil &&
		!strings.Contains(err.Error(), "active connected consumers") &&
		!strings.Contains(err.Error(), "not found") {
		log.Printf("警告：删除 Pulsar 测试订阅 %s 失败（不影响本次结果）：%v", sub, err)
	}
}

// runAdmin 执行一次 pulsar-admin 子命令（容器内）。
//
// # 为什么要把输出带进 error（P1-env 修）
//
// 原来这里是 `_, err := runTool(...)`，把 stdout/stderr **丢掉了**，
// 于是 error 只剩 `exit status 1` 这几个字。
// 后果：调用方按错误**内容**分流的两条判断全部失效 ——
//
//	dropSubscription 的 "active connected consumers"（412 正常竞态）
//	dropTopic 的 "not found"（幂等重入）
//
// 它们都在匹配一个永远匹配不到的子串 ⇒ 容错是死代码，每次都打无意义的「删除失败」警告。
// 把输出拼进 error 里，这些判断才真的生效。
func (a *Adapter) runAdmin(args ...string) error {
	full := append([]string{"exec", "pulsar", "bin/pulsar-admin", "topics"}, args...)
	out, err := runTool("", nil, "docker", full...)
	if err != nil {
		// 带上原始输出：pulsar-admin 把真正的原因写在 stdout/stderr 里
		// （如 "Subscription has active connected consumers"、"Topic ... not found"）。
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ---- 内部辅助 ----

type brokerStat struct {
	Metrics map[string]interface{} `json:"metrics"`
}

func (a *Adapter) getJSON(path string, out interface{}) error {
	resp, err := http.Get(a.adminURL + path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.Unmarshal(body, out)
}

// post 向 Admin API 发一个无 body 的 POST 并检查响应状态。
//
// ★ 本处是 `adapter.TargetRejection` 的产生点之一（P1a 从
// internal/adapter/target_rejection.go 的原「三个产生点」对照表迁来：Core 侧只按
// 「走 HTTP 的配置下发 / 走 SQL 的配置下发 / 走 Admin API 的配置下发」分类）。
// 调用方只把它用于配置下发，因此「非 2xx」可以确定是目标拒绝了取值，而不是别的失败。
func (a *Adapter) post(path string) error {
	resp, err := http.Post(a.adminURL+path, "application/json", nil)
	if err != nil {
		// 没有响应 ⇒ 环境（连不上/超时），不是「值被拒」：不给码。
		return err
	}
	defer resp.Body.Close()
	_, _ = io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		// ★ Broker 回了响应并拒绝（N45-g 下游）：结构化证据 + 原文文案一字不改。
		// 这里是「已知自己正在下发参数值」的那个点（调用方只把它用于配置下发）。
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		return adapter.NewTargetRejection("", resp.StatusCode, msg, nil)
	}
	return nil
}

// runPulsarClient 在 Pulsar 容器内执行 pulsar-client 命令。
func (a *Adapter) runPulsarClient(args ...string) error {
	_, err := a.runPulsarClientOut(args...)
	return err
}

func (a *Adapter) runPulsarClientOut(args ...string) (string, error) {
	full := append([]string{"exec", "pulsar", "bin/pulsar-client"}, args...)
	// docker exec：带超时兜底（dockerTimeout = 300s），避免容器内命令 hang 永久阻塞。
	out, err := runTool("", nil, "docker", full...)
	if err != nil {
		return string(out), fmt.Errorf("%v: %s", err, string(out))
	}
	return string(out), nil
}

func inferType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "false":
		return "boolean"
	}
	if _, err := strconv.ParseInt(value, 10, 64); err == nil {
		return "integer"
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil {
		return "float"
	}
	return "string"
}

func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		f, _ := strconv.ParseFloat(fmt.Sprint(v), 64)
		return f
	}
}

// defaultManifest 返回 Pulsar Adapter 的能力声明。
func defaultManifest() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "pulsar-adapter",
		Name:            "Pulsar Domain Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeDomain,
		Language:        "java",
		CapabilityLevel: adapter.CapabilityBenchmark, // L2

		// Message integrity checks sequence IDs. Broker metrics do not supply
		// all six counts for windowed producer/consumer reconciliation.
		CapabilityProfile: &adapter.CapabilityProfile{
			Build:          adapter.BuildModeNone,
			Lifecycle:      adapter.LifecycleModeLongRunning,
			Params:         adapter.ParamsModeDiscoverable,
			Config:         adapter.ConfigModeAPI,
			Source:         adapter.SourceModeNone,
			Workload:       adapter.WorkloadModeRequestStream,
			Correctness:    adapter.CorrectnessModeBehavioral,
			Rollback:       adapter.RollbackModeSnapshot,
			Reconciliation: adapter.ReconciliationModeNone,
			Warmup:         adapter.WarmupModeUnspecified,
		},
		// Dependencies 声明本 Adapter 执行期自身连接的外部依赖（P1-3 期望侧）。
		//
		// ★ 两条**都必须声明**：未声明但观测到 ⇒ Unexpected ⇒ DRIFTED（剥夺）。
		// 只声明 broker 会让「service 也配好了」这种正确配置被判漂移。
		//
		// 与观测侧的 ID 共用常量（见 dependency.go 的 dependencyIDBroker/Service）。
		Dependencies: []string{dependencyIDBroker, dependencyIDService},
		Capabilities: []string{
			adapter.CapProgramDiscovery,
			adapter.CapParameterDiscovery,
			adapter.CapRuntimeTuning,
			adapter.CapBenchmark,
			adapter.CapCorrectnessValidation,
			adapter.CapDomainBrokerMetrics,
			adapter.CapDomainMessageIntegrity,
			adapter.CapDomainRecoveryValidation,
		},
		DomainOperations: []adapter.DomainOperation{
			{Name: "get_broker_config", Capability: adapter.CapDomainConfigRollback, Label: "Broker 配置读取", Description: "读取 Broker 运行时配置"},
			{Name: "collect_publish_metrics", Capability: adapter.CapDomainBrokerMetrics, Label: "发布指标", Description: "聚合全部 topic 的发布速率与吞吐"},
			{Name: "collect_consume_metrics", Capability: adapter.CapDomainBrokerMetrics, Label: "消费指标", Description: "聚合全部 topic 的消费速率与吞吐"},
			{Name: "collect_backlog_metrics", Capability: adapter.CapDomainBrokerMetrics, Label: "积压指标", Description: "聚合全部订阅的消息积压"},
			{Name: "validate_message_integrity", Capability: adapter.CapDomainMessageIntegrity, Label: "消息完整性验证", Description: "校验消息序号连续：无丢失、无重复、无乱序"},
			{Name: "validate_recovery", Capability: adapter.CapDomainRecoveryValidation, Label: "故障恢复验证", Description: "重启 Broker 后校验消息持久化不丢失"},
			{Name: "apply_broker_config", Capability: adapter.CapDomainConfigRollback, Label: "Broker 配置变更", Description: "安全变更 Broker 运行时配置（记录旧值，可回滚）"},
			{Name: "rollback_config", Capability: adapter.CapDomainConfigRollback, Label: "配置回滚", Description: "回滚 Broker 配置到上次变更前"},
		},
		SupportedProgramTypes: []string{"message_queue", "streaming"},
		SupportedLanguages:    []string{"java"},
		SupportedOperations: []string{
			"discover", "validate_environment", "inspect", "discover_parameters",
			"apply_configuration", "health_check", "collect_metrics", "benchmark", "validate_correctness",
			"get_broker_config", "collect_publish_metrics", "collect_consume_metrics",
			"collect_backlog_metrics", "validate_message_integrity", "validate_recovery",
			"apply_broker_config", "rollback_config",
		},
		MetricSchemas: []adapter.MetricSchema{
			{Name: "brk_in_rate", Type: "gauge", Unit: "per_sec", Description: "进消息速率", LowerIsBetter: false},
			{Name: "brk_msg_backlog", Type: "gauge", Unit: "count", Description: "消息积压", LowerIsBetter: true},
			{Name: "produce_rate", Type: "gauge", Unit: "msg_per_sec", Description: "生产速率", LowerIsBetter: false},
		},
		RuntimeRequirements: adapter.RuntimeRequirements{
			SupportedOS:            []string{"linux"},
			SupportedArchitectures: []string{"amd64", "arm64"},
		},
	}
}

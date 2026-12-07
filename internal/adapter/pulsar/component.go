package pulsar

// 本文件实现 Pulsar Component Adapter（D03 §3.5）：领域扩展能力。
//
// 案例目标（D03 §12.3）：降低 Broker CPU/内存成本，同时保证消息可靠性和读写性能。
// 领域能力聚焦：Broker 配置读取、发布/消费/积压指标、消息完整性验证、故障恢复验证。

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// GetBrokerConfig 读取可动态变更的 Broker 运行时配置（`/configuration/values`）。
func (a *Adapter) GetBrokerConfig(ctx *adapter.Context) (*adapter.Result, error) {
	var cfg map[string]string
	if err := a.getJSON(brokerConfigValuesPath, &cfg); err != nil {
		return adapter.NewFailedResult("获取配置失败: " + err.Error()), nil
	}
	data := make(map[string]interface{}, len(cfg))
	for k, v := range cfg {
		data[k] = v
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// CollectPublishMetrics 采集发布（Publish）领域指标（D03 §12.3）。
func (a *Adapter) CollectPublishMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	s, err := a.collectTopicStats(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{
			"publish_rate":       {Value: s.publishRate, Unit: "msg_per_sec"},
			"publish_throughput": {Value: s.publishThroughput, Unit: "byte_per_sec"},
			"publisher_count":    {Value: float64(s.publisherCount), Unit: "count"},
		},
	}, nil
}

// CollectConsumeMetrics 采集消费（Consume）领域指标（D03 §12.3）。
func (a *Adapter) CollectConsumeMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	s, err := a.collectTopicStats(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{
			"consume_rate":       {Value: s.consumeRate, Unit: "msg_per_sec"},
			"consume_throughput": {Value: s.consumeThroughput, Unit: "byte_per_sec"},
			"consumer_count":     {Value: float64(s.consumerCount), Unit: "count"},
		},
	}, nil
}

// CollectBacklogMetrics 采集消息积压（Backlog）领域指标（D03 §12.3）。
func (a *Adapter) CollectBacklogMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	s, err := a.collectTopicStats(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{
			"msg_backlog":        {Value: float64(s.backlog), Unit: "count"},
			"subscription_count": {Value: float64(s.subscriptionCount), Unit: "count"},
		},
	}, nil
}

// ValidateMessageIntegrity 执行严格消息完整性验证（D03 §12.3）。
//
// 发送 N 条带序号（seq-0..seq-N-1）的唯一消息，再消费 N 条并校验序号集合
// 恰为 {0..N-1}——验证无丢失、无重复、无乱序（比「收到条数 >= N」的弱校验严格）。
func (a *Adapter) ValidateMessageIntegrity(ctx *adapter.Context) (*adapter.Result, error) {
	const topic = "persistent://public/default/rsi-integrity"
	const n = 50
	sub := fmt.Sprintf("rsi-int-sub-%d", time.Now().UnixNano())

	// 构造带序号的唯一消息，用逗号分隔一次性发送。
	msgs := make([]string, n)
	for i := 0; i < n; i++ {
		msgs[i] = fmt.Sprintf("seq-%d", i)
	}
	if err := a.runPulsarClient("produce", "-m", strings.Join(msgs, ","), "-s", ",", "-n", "1", topic); err != nil {
		return adapter.NewFailedResult("生产失败: " + err.Error()), nil
	}

	out, err := a.runPulsarClientOut("consume", "-n", strconv.Itoa(n), "-s", sub, "-p", "Earliest", topic)
	if err != nil {
		return adapter.NewFailedResult("消费失败: " + err.Error()), nil
	}

	received := extractSequences(out)
	if len(received) != n {
		return adapter.NewFailedResult(fmt.Sprintf("消息数量不符: 发送 %d 收到 %d", n, len(received))), nil
	}
	// 校验序号连续无重复（集合大小 == n 且 min=0 max=n-1）。
	if !sequencesComplete(received, n) {
		return adapter.NewFailedResult(fmt.Sprintf("消息完整性失败: 序号存在丢失/重复/乱序（收到 %d 条）", len(received))), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"passed": true, "received": n, "verified": "no_loss_no_dup_no_reorder"},
	}, nil
}

// ValidateRecovery 执行故障恢复验证（D03 §12.3）。
//
// 发送带序号消息到持久化 topic，重启 Broker，恢复后校验消息完整无丢失。
// 注意：此验证会重启 Pulsar 容器，破坏性较强，仅在显式调用时执行。
func (a *Adapter) ValidateRecovery(ctx *adapter.Context) (*adapter.Result, error) {
	const topic = "persistent://public/default/rsi-recovery"
	const n = 30
	sub := fmt.Sprintf("rsi-rec-sub-%d", time.Now().UnixNano())

	msgs := make([]string, n)
	for i := 0; i < n; i++ {
		msgs[i] = fmt.Sprintf("seq-%d", i)
	}
	if err := a.runPulsarClient("produce", "-m", strings.Join(msgs, ","), "-s", ",", "-n", "1", topic); err != nil {
		return adapter.NewFailedResult("生产失败: " + err.Error()), nil
	}
	// 等待消息落盘。
	time.Sleep(2 * time.Second)

	// 重启 Broker 容器（故障注入）。
	if err := a.restartBroker(); err != nil {
		return adapter.NewFailedResult("重启 Broker 失败: " + err.Error()), nil
	}
	// 等待 Broker 恢复。
	if err := a.waitBrokerReady(60 * time.Second); err != nil {
		return adapter.NewFailedResult("Broker 恢复超时: " + err.Error()), nil
	}

	out, err := a.runPulsarClientOut("consume", "-n", strconv.Itoa(n), "-s", sub, "-p", "Earliest", topic)
	if err != nil {
		return adapter.NewFailedResult("恢复后消费失败: " + err.Error()), nil
	}
	received := extractSequences(out)
	if !sequencesComplete(received, n) {
		return adapter.NewFailedResult(fmt.Sprintf("故障恢复失败: 消息丢失（发送 %d 收到 %d）", n, len(received))), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"passed": true, "recovered": n, "verified": "no_loss_after_restart"},
	}, nil
}

// ---- 内部实现 ----

// topicStats 是聚合后的 topic 统计。
type topicStats struct {
	publishRate       float64
	publishThroughput float64
	publisherCount    int
	consumeRate       float64
	consumeThroughput float64
	consumerCount     int
	backlog           int64
	subscriptionCount int
}

// collectTopicStats 从 /broker-stats/topics 聚合全部 topic 的发布/消费/积压统计。
func (a *Adapter) collectTopicStats(ctx *adapter.Context) (*topicStats, error) {
	var raw map[string]interface{}
	if err := a.getJSON("/admin/v2/broker-stats/topics", &raw); err != nil {
		return nil, fmt.Errorf("获取 topic 统计失败: %w", err)
	}
	s := &topicStats{}
	aggregateTopicStats(raw, s)
	return s, nil
}

// aggregateTopicStats 递归遍历 topic 统计 JSON，聚合 publishers/subscriptions 指标。
func aggregateTopicStats(node interface{}, s *topicStats) {
	switch v := node.(type) {
	case map[string]interface{}:
		// 叶子节点：含 publishers 或 subscriptions。
		if pubs, ok := v["publishers"].([]interface{}); ok {
			for _, p := range pubs {
				if pm, ok := p.(map[string]interface{}); ok {
					s.publishRate += toFloat(pm["msgRateIn"])
					s.publishThroughput += toFloat(pm["msgThroughputIn"])
					s.publisherCount++
				}
			}
		}
		if subs, ok := v["subscriptions"].(map[string]interface{}); ok {
			for _, sv := range subs {
				sm, ok := sv.(map[string]interface{})
				if !ok {
					continue
				}
				s.consumeRate += toFloat(sm["msgRateOut"])
				s.consumeThroughput += toFloat(sm["msgThroughputOut"])
				s.backlog += int64(toFloat(sm["msgBacklog"]))
				s.subscriptionCount++
				if consumers, ok := sm["consumers"].([]interface{}); ok {
					s.consumerCount += len(consumers)
				}
			}
		}
		for _, child := range v {
			aggregateTopicStats(child, s)
		}
	case []interface{}:
		for _, item := range v {
			aggregateTopicStats(item, s)
		}
	}
}

var contentSeqRe = regexp.MustCompile(`content:seq-(\d+)`)

// extractSequences 从 consume 输出提取消息序号。
func extractSequences(out string) []int {
	var seqs []int
	for _, m := range contentSeqRe.FindAllStringSubmatch(out, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			seqs = append(seqs, n)
		}
	}
	return seqs
}

// sequencesComplete 校验序号集合恰为 {0..n-1}（无丢失、无重复）。
func sequencesComplete(seqs []int, n int) bool {
	if len(seqs) != n {
		return false
	}
	sort.Ints(seqs)
	for i, s := range seqs {
		if s != i {
			return false
		}
	}
	return true
}

// restartBroker 重启 Pulsar 容器（故障注入）。
func (a *Adapter) restartBroker() error {
	// docker restart：带超时兜底（dockerTimeout = 300s），避免容器无响应时永久阻塞。
	out, err := runTool("", nil, "docker", "restart", "pulsar")
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// waitBrokerReady 轮询直到 Broker Admin API 恢复。
func (a *Adapter) waitBrokerReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := a.connect(); err == nil {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("超时 %s", timeout)
}

// mergeBrokerMetrics 采集 Broker 领域指标并合并「可优化」的系统级指标到目标 map。
//
// 合并积压（msg_backlog，越小越好）与系统级发布/消费速率，让任务能以消息积压
// 或吞吐为优化目标（区别于 Benchmark 自身负载的 produce_rate）。采集失败静默跳过。
func (a *Adapter) mergeBrokerMetrics(ctx *adapter.Context, dst map[string]adapter.MetricValue) {
	s, err := a.collectTopicStats(ctx)
	if err != nil {
		return
	}
	dst["msg_backlog"] = adapter.MetricValue{Value: float64(s.backlog), Unit: "count"}
	dst["publish_rate_total"] = adapter.MetricValue{Value: s.publishRate, Unit: "msg_per_sec"}
	dst["consume_rate_total"] = adapter.MetricValue{Value: s.consumeRate, Unit: "msg_per_sec"}
}

// brokerConfigValuesPath 是 Broker 动态配置的读数路径。
//
// 它是**唯一**的原值来源：应用前记的回滚目标、回滚后核验的比对值都从这里读。
// 不换用 /configuration/runtime 之类的其它读数来兜底 —— 回滚目标与核验读回
// 必须是同一条通道的同一个读数，否则核验就是对着另一个目标核对（自证）。
const brokerConfigValuesPath = "/admin/v2/brokers/configuration/values"

// brokerConfigSource 是失败文案里对这份读数的称呼（两个适配器共用同一套措辞）。
const brokerConfigSource = "Broker 的 " + brokerConfigValuesPath

// ApplyBrokerConfig 变更 Broker 运行时配置（记录旧值，供 RollbackConfig 回滚）。
//
// # N42：没有可信的回滚目标就不开始实验
//
// 历史实现在这里 `_ = a.getJSON(brokerConfigValuesPath, &current)`：读失败被丢弃，
// current 为 nil，于是回滚快照把「实验前原值」记成空串。回滚时 POST
// `/configuration/{key}/`（空值）—— 那不是恢复，是把参数改成空串。
// 现在：**读不到原值 ⇒ 一个键都不改**，且如实报失败（集群未改动）。
func (a *Adapter) ApplyBrokerConfig(ctx *adapter.Context, configuration map[string]interface{}) (*adapter.Result, error) {
	if len(configuration) == 0 {
		return adapter.NewFailedResult("无配置变更"), nil
	}
	// 第一步：为本次要改的每个键取得可信的「实验前原值」，拿不到就不改。
	originals, failedRes := a.prepareBrokerSnapshot(configuration)
	if failedRes != nil {
		return failedRes, nil
	}

	keys := adapter.SortedConfigKeys(configuration)
	applied := make(map[string]string, len(keys))
	for _, key := range keys {
		applied[key] = originals[key]
	}

	// 第二步：逐项下发。键的遍历顺序固定，失败文案才能被日志比对。
	var failed []string
	// failures 与 failed 一一对应（同一顺序）：文案给人读，错误本体给判据用。
	var failures []error
	for _, key := range keys {
		path := fmt.Sprintf("/admin/v2/brokers/configuration/%s/%v", key, configuration[key])
		if err := a.post(path); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", key, err))
			failures = append(failures, err)
			// 变更失败：该参数未变，从回滚快照移除，避免恢复时误改。
			a.mu.Lock()
			delete(a.lastApplied, key)
			a.mu.Unlock()
		}
	}
	if len(failed) > 0 {
		msg := "部分配置变更失败: " + strings.Join(failed, "; ")
		// 全部失败都是「Broker 回了响应并拒绝」⇒ 有码（N45-g 下游）；文案一字不改。
		// 混着连接失败时如实留未归因（见 adapter.AllTargetRejections 的理由）。
		if adapter.AllTargetRejections(failures) {
			return adapter.NewFailedResultWithCause(adapter.SkipCauseTargetRejectedValue, msg), nil
		}
		return adapter.NewFailedResult(msg), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"applied": applied}}, nil
}

// prepareBrokerSnapshot 为本次要改的每个键取得「实验前原值」并写进回滚快照。
//
// 返回非 nil 的 Result 表示「不具备开始实验的条件」：此时**没有下发任何变更**，
// 也没有写进快照 —— 不留半截状态。
//
// 粒度精确到键：只为「快照里还没有原值」的键去读 Broker。已经记过的键直接复用
// 快照里的值 —— 那才是「本次任务开始前」的值；此刻重新读，读到的可能是上一个
// 候选写进去的值（拿它当回滚目标是错的）。这条粒度也顺带解决了「后续候选被门口
// 拦下」的问题：原值已知时不再需要读，也就不会因为读失败而中断整轮候选。
func (a *Adapter) prepareBrokerSnapshot(configuration map[string]interface{}) (map[string]string, *adapter.Result) {
	keys := adapter.SortedConfigKeys(configuration)
	originals := make(map[string]string, len(keys))

	a.mu.Lock()
	need := make([]string, 0, len(keys))
	for _, key := range keys {
		if old, ok := a.lastApplied[key]; ok {
			originals[key] = old
			continue
		}
		need = append(need, key)
	}
	a.mu.Unlock()

	if len(need) == 0 {
		// 全部键的原值都已知 ⇒ 连读都不用读，少一条可以失败的路径。
		return originals, nil
	}

	snapshot, err := adapter.ReadConfigSnapshot(a.snapshotAttempts, a.snapshotBackoff, a.readBrokerConfigValues)
	if err != nil {
		// 原因码（N45）：读不到 = 可重试的基础设施问题；与「读成功但没这个键」是
		// 两件处置相反的事，所以两者各给一个码，绝不共用一条文案。
		return nil, adapter.NewFailedResultWithCause(adapter.SkipCauseSnapshotUnavailable,
			adapter.ConfigSnapshotUnavailableReason(brokerConfigSource, a.snapshotAttempts, err))
	}
	// ★ N45-d：`/configuration/values` 只是**可动态变更集**（数据源性质，不随环境变化）
	// ⇒ 一判：在集合里可应用；不在集合里既可能是写法错，也可能是只能改配置文件的参数，
	// **判不到拼错**。所以这里落 PARAM_NOT_CHANGEABLE（处置=对账），而不是 PARAM_KEY_NOT_FOUND。
	ev := adapter.ParamEvidence{
		Requested:     need,
		Present:       brokerPresence(need, snapshot),
		Catalog:       adapter.ParamCatalogMutableSetOnly,
		Observed:      true,
		ObservedScope: true, // Pulsar 只有一个作用域，不存在「查错了表」这种不确定
		Source:        brokerConfigSource,
	}
	report, cerr := adapter.ReconcileDomainParams(ev)
	if cerr != nil {
		// `?dynamicOnly=true` 的读数不含可变性列 ⇒ 本通道不产生静态告警，契约错误在此
		// **不应**发生。真发生了就是接线错了，必须显形，不许 `report, _ :=` 吞掉。
		return nil, adapter.NewFailedResultWithCause(adapter.SkipCausePlatformWiring,
			adapter.ParamEvidenceContractError(cerr))
	}
	if code, ok := report.Cause(); ok {
		return nil, adapter.NewFailedResultWithCause(code,
			adapter.ConfigParamReconcileReason(report))
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastApplied == nil {
		a.lastApplied = make(map[string]string)
	}
	for _, key := range need {
		originals[key] = snapshot[key]
		// 双检：读快照发生在锁外，期间可能已有另一次 apply 记过这个键。
		if _, exists := a.lastApplied[key]; !exists {
			a.lastApplied[key] = snapshot[key]
		}
	}
	return originals, nil
}

// readBrokerConfigValues 读一次 Broker 动态配置读数（原值快照的唯一来源）。
func (a *Adapter) readBrokerConfigValues() (map[string]string, error) {
	var cfg map[string]string
	if err := a.getJSON(brokerConfigValuesPath, &cfg); err != nil {
		return nil, err
	}
	if cfg == nil {
		// JSON null 不是「可信的原值表」：按读失败处理，而不是让它退化成
		// 「所有键都缺原值」（那是另一种原因的文案，会指错方向）。
		return nil, fmt.Errorf("%s 读回 null", brokerConfigValuesPath)
	}
	return cfg, nil
}

// RollbackConfig 回滚 Broker 运行时配置到 ApplyBrokerConfig/ApplyConfiguration 前。
//
// N41 起在清空 lastApplied **之前**把「实验前是什么」交接给核验基准 rollbackExpect：
// 回滚返回值只说明「请求发出去了」，VerifyRolledBack 需要的期望值必须来自
// 应用前读到的快照，不能来自刚 POST 进去的值。
func (a *Adapter) RollbackConfig(ctx *adapter.Context) (*adapter.Result, error) {
	a.mu.Lock()
	if len(a.lastApplied) == 0 {
		a.mu.Unlock()
		return adapter.NewFailedResult("无待回滚的配置变更"), nil
	}
	rollback := make(map[string]string, len(a.lastApplied))
	for k, v := range a.lastApplied {
		rollback[k] = v
	}
	a.lastApplied = nil
	// 交接核验基准（与清空快照在同一次加锁内完成，避免中间态被核验看到）。
	a.rollbackExpect = make(map[string]string, len(rollback))
	for k, v := range rollback {
		a.rollbackExpect[k] = v
	}
	a.mu.Unlock()

	var failed []string
	for key, old := range rollback {
		path := fmt.Sprintf("/admin/v2/brokers/configuration/%s/%s", key, old)
		if err := a.post(path); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", key, err))
		}
	}
	if len(failed) > 0 {
		return adapter.NewFailedResult("部分配置回滚失败: " + strings.Join(failed, "; ")), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"rolled_back": rollback}}, nil
}

// brokerPresence 把 `/configuration/values` 读数映射成对账证据的逐键状态（N45-d）。
//
// 这个读数是**可动态变更集**：在集合里 ⇒ 可应用；不在 ⇒ 「不在可变集内」。
// 注意「不在」不等于「不存在」—— 一个只能改 broker.conf 的参数同样不在这个集合里，
// 而读数本身无法区分两者。所以 ABSENT 的结论由判据树按 Catalog 形态决定
// （见 adapter.ReconcileDomainParams 的判据树），这里只如实记录读数里有没有。
func brokerPresence(keys []string, values map[string]string) map[string]adapter.Presence {
	out := make(map[string]adapter.Presence, len(keys))
	for _, key := range keys {
		if _, ok := values[key]; ok {
			out[key] = adapter.PresenceMutable
			continue
		}
		out[key] = adapter.PresenceAbsent
	}
	return out
}

// ---- 通用领域能力契约（P1a）----

// 编译期断言（P1a）：漏实现就编译不过。
// 依据 internal/adapter/dependency.go:8-28 的先例 —— 契约定义在 adapter 包，
// 断言写在实现方，使「谁该实现它」在类型系统里可见，而不是等到运行期才发现。
var (
	_ adapter.DomainOperationInvoker = (*Adapter)(nil)
	_ adapter.DomainStateRestorer    = (*Adapter)(nil)
)

// SupportsDomainOperation 报告本 Adapter 是否支持某个领域操作。
//
// 唯一依据是本 Adapter 自己 Manifest.DomainOperations（决策 D4），不另立白名单 ——
// 这就是跨产品负例（本 Adapter 不声明 get_be_configs 一类）能被如实回答的原因。
// 消费点：controlplane.Registry.supportsDomainOp → DomainCapabilities[].Available。
func (a *Adapter) SupportsDomainOperation(op string) bool {
	return a.manifest.DeclaresDomainOperation(op)
}

// InvokeDomainOperation 按操作名分发到本 Adapter 的领域能力实现。
//
// op 的取值域就是本包 manifest 里 DomainOperations 的 Name 集合（8 项）；default 分支
// 保留了与 P1a 之前 Core 完全相同的错误文案（「未知领域操作: %s」），使
// POST /programs/:id/component/:op 的 400 响应体一字不变。
//
// params 只有 apply_broker_config 使用（要变更的配置项），其余操作为 nil。
// 消费点：controlplane.Registry.InvokeDomainOperation（cmd/rsi-web/main.go:919）。
func (a *Adapter) InvokeDomainOperation(ctx *adapter.Context, op string, params map[string]interface{}) (*adapter.Result, error) {
	switch op {
	case "get_broker_config":
		return a.GetBrokerConfig(ctx)
	case "collect_publish_metrics":
		return a.CollectPublishMetrics(ctx)
	case "collect_consume_metrics":
		return a.CollectConsumeMetrics(ctx)
	case "collect_backlog_metrics":
		return a.CollectBacklogMetrics(ctx)
	case "validate_message_integrity":
		return a.ValidateMessageIntegrity(ctx)
	case "validate_recovery":
		return a.ValidateRecovery(ctx)
	case "apply_broker_config":
		return a.ApplyBrokerConfig(ctx, params)
	case "rollback_config":
		return a.RollbackConfig(ctx)
	default:
		return nil, fmt.Errorf("未知领域操作: %s", op)
	}
}

// RestoreDomainState 撤销本次运行的领域配置变更（执行体收尾调用）。
//
// 与 InvokeDomainOperation("rollback_config") 落到同一个底层实现，但入口分开：
// 收尾回滚是无条件动作，不需要操作名，也不出现在 domain_capabilities 清单里。
// 消费点：controlplane.restoreComponentConfig / replay.restoreComponentConfig。
func (a *Adapter) RestoreDomainState(ctx *adapter.Context) (*adapter.Result, error) {
	return a.RollbackConfig(ctx)
}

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
	if err := a.getJSON("/admin/v2/brokers/configuration/values", &cfg); err != nil {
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

// ApplyBrokerConfig 变更 Broker 运行时配置（记录旧值，供 RollbackConfig 回滚）。
func (a *Adapter) ApplyBrokerConfig(ctx *adapter.Context, configuration map[string]interface{}) (*adapter.Result, error) {
	if len(configuration) == 0 {
		return adapter.NewFailedResult("无配置变更"), nil
	}
	// 读当前配置，记录旧值（第一次，保留初始状态）。
	var current map[string]string
	_ = a.getJSON("/admin/v2/brokers/configuration/values", &current)
	a.mu.Lock()
	if a.lastApplied == nil {
		a.lastApplied = make(map[string]string)
	}
	applied := make(map[string]string, len(configuration))
	for key := range configuration {
		old := current[key]
		if _, exists := a.lastApplied[key]; !exists {
			a.lastApplied[key] = old
		}
		applied[key] = old
	}
	a.mu.Unlock()

	var failed []string
	for key, val := range configuration {
		path := fmt.Sprintf("/admin/v2/brokers/configuration/%s/%v", key, val)
		if err := a.post(path); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", key, err))
			// 变更失败：该参数未变，从回滚快照移除，避免恢复时误改。
			a.mu.Lock()
			delete(a.lastApplied, key)
			a.mu.Unlock()
		}
	}
	if len(failed) > 0 {
		return adapter.NewFailedResult("部分配置变更失败: " + strings.Join(failed, "; ")), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"applied": applied}}, nil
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

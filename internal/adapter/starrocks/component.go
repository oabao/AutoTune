package starrocks

// 本文件实现 StarRocks Component Adapter（D03 §3.5）：领域扩展能力。
//
// 案例目标（D03 §12.2）：降低 BE Compaction CPU 峰值，同时降低查询干扰。
// 领域能力聚焦：BE 配置读取、Compaction 指标、查询 Profile、BE 配置安全变更与回滚、数据正确性验证。

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// beBaseURL 返回 BE HTTP 基地址（默认 127.0.0.1:8040，可用环境变量覆盖）。
func beBaseURL(ctx *adapter.Context) string {
	if ctx != nil && ctx.Environment != nil {
		if u := ctx.Environment["STARROCKS_BE_HTTP"]; u != "" {
			return strings.TrimRight(u, "/")
		}
	}
	return "http://127.0.0.1:8040"
}

// GetBEConfigs 读取 BE 配置（从 /varz HTML 提取 Configurations 区块的 key=value）。
func (a *Adapter) GetBEConfigs(ctx *adapter.Context) (*adapter.Result, error) {
	cfg, err := a.fetchBEConfigs(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	data := make(map[string]interface{}, len(cfg))
	for k, v := range cfg {
		data[k] = v
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// CollectCompactionMetrics 采集 BE Compaction 领域指标（D03 §12.2）。
//
// 从 BE /metrics 解析 base/cumulative/update 三类 compaction 的耗时、字节、delta、
// 请求数与 IO 读写量，用于刻画「Compaction CPU 峰值」的来源。
func (a *Adapter) CollectCompactionMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	raw, err := httpGet(beBaseURL(ctx) + "/metrics")
	if err != nil {
		return adapter.NewFailedResult("获取 BE 指标失败: " + err.Error()), nil
	}
	m := parseCompactionMetrics(raw)
	if len(m) == 0 {
		return adapter.NewFailedResult("未发现 compaction 指标"), nil
	}
	metrics := map[string]adapter.MetricValue{}
	for k, v := range m {
		metrics[k] = adapter.MetricValue{Value: v, Unit: compactionMetricUnit(k)}
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Metrics: metrics}, nil
}

// CollectQueryProfile 采集查询延迟分布（P50/P99/max，Query P99 验证，D03 §12.2）。
//
// 跑 N 次聚合查询，统计延迟分布，刻画查询干扰水平。
func (a *Adapter) CollectQueryProfile(ctx *adapter.Context) (*adapter.Result, error) {
	db, err := a.connect()
	if err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	if err := ensureBenchData(db); err != nil {
		return adapter.NewFailedResult("准备基准数据失败: " + err.Error()), nil
	}
	const samples = 20
	var latencies []float64
	for i := 0; i < samples; i++ {
		start := time.Now()
		var sum int64
		if err := db.QueryRow("select sum(val) from rsi_bench.t").Scan(&sum); err != nil {
			return adapter.NewFailedResult("查询失败: " + err.Error()), nil
		}
		_ = sum
		latencies = append(latencies, float64(time.Since(start).Milliseconds()))
	}
	sort.Float64s(latencies)
	p50 := latencies[len(latencies)/2]
	p99 := latencies[int(float64(len(latencies)-1)*0.99)]
	max := latencies[len(latencies)-1]
	metrics := map[string]adapter.MetricValue{
		"query_latency_p50_ms": {Value: p50, Unit: "ms"},
		"query_latency_p99_ms": {Value: p99, Unit: "ms"},
		"query_latency_max_ms": {Value: max, Unit: "ms"},
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Metrics: metrics}, nil
}

// ApplyBEConfig 变更 BE 配置（安全：记录旧值，供 RollbackConfig 回滚）。
//
// # N42：没有可信的回滚目标就不开始实验
//
// 读失败在历史实现里已经会报错，但「读成功、却读不到这个键」同样会把原值记成空串
// （`old := current[key]` 没有 comma-ok），回滚时等于把参数设成空串。现在两种
// 「拿不到可信原值」都在下发前拦住，且都不改动集群。
//
// # N43：目标对未知 key 返回 200 却什么都不做（本 Adapter 的具体形态）
//
// StarRocks BE 的 `/api/update_config` 对不认识的 key 回 200、但不生效 —— 于是
// 「apply 成功」与「参数真的改了」是两件事。这是 param_validation.go 里
// 「白名单必须真正生效」那条论证的原型案例。（P1a 从 `internal/adapter/param_validation.go`
// 迁来：Core 侧只保留中性表述「目标对未知 key 返回 200 却什么都不做」。）
//
// # 真机实测：静态参数也能就地变更（P1a 从 `internal/adapter/param_reconcile.go` 迁来）
//
// 原始记录源：`ReconcileDomainParams` 上方「存在即结论」那段论证（Core 侧已中性化）。
// 本 Adapter 侧的具体事实是：
//
//	通道：FE 的 `admin set frontend config ("<key>" = "<value>")`
//	样本：audit_log_json_format   初始 false / IsMutable=false
//	下发：没有任何报错
//	之后：true / IsMutable=true
//
// ⇒ `IsMutable` 是**当前状态**，不是**能力约束**。用实验前的 IsMutable 判「不可改」会把
// 改得动的合法候选静默拒掉。所以 FE 通道只把 IsMutable=false 的键记进
// `adapter.ParamEvidence.StaticNotes`（键+告警文案同源，见 param_warnings.go），
// **不**据此拒绝；BE 的 /varz 读数不含可变性列，本通道不填该字段。
func (a *Adapter) ApplyBEConfig(ctx *adapter.Context, configuration map[string]interface{}) (*adapter.Result, error) {
	if len(configuration) == 0 {
		return adapter.NewFailedResult("无配置变更"), nil
	}
	keys := adapter.SortedConfigKeys(configuration)
	need, known := a.keysNeedingSnapshot(keys)

	current := known
	if len(need) > 0 {
		var full map[string]string
		snapshot, err := adapter.ReadConfigSnapshot(a.snapshotAttempts, a.snapshotBackoff,
			func() (map[string]string, error) {
				read, readErr := a.fetchBEConfigs(ctx)
				if readErr != nil {
					return nil, readErr
				}
				full = read
				return read, nil
			})
		if err != nil {
			// 读不到 ⇒ 可重试（N45 原因码）；文案一字不改，只在结果上多一个码。
			return adapter.NewFailedResultWithCause(adapter.SkipCauseSnapshotUnavailable,
				adapter.ConfigSnapshotUnavailableReason(beConfigSource, a.snapshotAttempts, err)), nil
		}
		// ★ N45-d：/varz 是**全量**配置表（数据源性质，不随环境变化）⇒ 两判：
		// 存在（可变性未知，留给下发的真实结果）/ 不存在（PARAM_KEY_NOT_FOUND）。
		// 作用域必须观测过：BE 参数集没读到过时不能断言「BE 里没有这个键」。
		ev := adapter.ParamEvidence{
			Requested:     need,
			Present:       bePresence(need, full),
			Catalog:       adapter.ParamCatalogFull,
			Observed:      true,
			ObservedScope: a.scopeObserved(paramScopeBE),
			Source:        beConfigSource,
		}
		report, cerr := adapter.ReconcileDomainParams(ev)
		if cerr != nil {
			// BE 的 /varz 读数不含可变性列 ⇒ 本通道不产生静态告警，契约错误在此**不应**发生。
			// 真发生了就是接线错了（证据被填成了半份），必须显形，不许吞。
			return adapter.NewFailedResultWithCause(adapter.SkipCausePlatformWiring,
				adapter.ParamEvidenceContractError(cerr)), nil
		}
		if code, ok := report.Cause(); ok {
			return adapter.NewFailedResultWithCause(code,
				adapter.ConfigParamReconcileReason(report)), nil
		}
		a.recordSnapshot(need, snapshot)
		for _, key := range need {
			current[key] = snapshot[key]
		}
	}

	applied := make(map[string]string, len(keys))
	for _, key := range keys {
		applied[key] = current[key]
	}

	var failed []string
	// failures 与 failed 一一对应（同一顺序）：文案给人读，错误本体给判据用。
	var failures []error
	for _, key := range keys {
		if err := a.setBEConfig(ctx, key, fmt.Sprintf("%v", configuration[key])); err != nil {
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
		// 全部失败都是「目标回了响应并拒绝」⇒ 有码（N45-g 下游）；文案一字不改。
		// 混着连接失败时如实留未归因（见 adapter.AllTargetRejections 的理由）。
		if adapter.AllTargetRejections(failures) {
			return adapter.NewFailedResultWithCause(adapter.SkipCauseTargetRejectedValue, msg), nil
		}
		return adapter.NewFailedResult(msg), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"applied": applied}}, nil
}

// RollbackConfig 回滚配置到 ApplyBEConfig/ApplyConfiguration 前的值（按 FE/BE 作用域路由）。
//
// N41 起多了一件事：在清空 lastApplied **之前**，把「实验前是什么」交接给核验基准
// （a.rollbackExpect + a.rollbackBEURL）。理由：
//
//	lastApplied 的语义是「还有待恢复的快照」，回滚完成后必须清空；
//	而 VerifyRolledBack 需要「期望值」才能按事实比对。
//	两者混用一个字段会二选一地丢掉一种能力 —— 要么无法判断「回滚没执行」，
//	要么只能拿「刚写进去的值」当期望（那是自证）。
func (a *Adapter) RollbackConfig(ctx *adapter.Context) (*adapter.Result, error) {
	// BE 基地址在回滚这一刻固定下来，核验时沿用它（同一条路径推导）。
	beURL := beBaseURL(ctx)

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
	a.mu.Unlock()

	// 交接核验基准：作用域在回滚时定好，核验不再重新查 paramScope（避免两个真相来源）。
	expect := make(map[string]rollbackExpectation, len(rollback))
	for key, old := range rollback {
		expect[key] = rollbackExpectation{old: old, scope: a.paramScope(key)}
	}
	a.mu.Lock()
	a.rollbackExpect = expect
	a.rollbackBEURL = beURL
	a.mu.Unlock()

	// 按作用域分离 FE/BE，分别恢复。
	feCfg := make(map[string]string)
	beCfg := make(map[string]string)
	for key, e := range expect {
		if e.scope == "be" {
			beCfg[key] = e.old
		} else {
			feCfg[key] = e.old
		}
	}

	var failed []string
	// BE 参数：BE HTTP /api/update_config 恢复。
	for key, old := range beCfg {
		if err := a.setBEConfig(ctx, key, old); err != nil {
			failed = append(failed, fmt.Sprintf("BE %s: %v", key, err))
		}
	}
	// FE 参数：`admin set frontend config` 恢复。
	//
	// 走与「读原值」同一条通道（feConsole）而不是另开一个 connect+Exec：
	// 回滚目标与回滚通道必须是同一条路径，否则核验对的不是实际用过的那条链路。
	if len(feCfg) > 0 {
		console := a.feConsoleOrDefault()
		for _, key := range sortedStringKeys(feCfg) {
			if err := console.Set(key, feCfg[key]); err != nil {
				failed = append(failed, fmt.Sprintf("FE %s: %v", key, err))
			}
		}
	}
	if len(failed) > 0 {
		return adapter.NewFailedResult("部分配置回滚失败: " + strings.Join(failed, "; ")), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"rolled_back": rollback}}, nil
}

// ValidateData 执行领域数据正确性验证（D03 §12.2 数据正确性验证）。
//
// 校验 rsi_bench.t 的 sum(val) 与解析解一致（val = id % 1000，1..1000000）。
func (a *Adapter) ValidateData(ctx *adapter.Context) (*adapter.Result, error) {
	return a.ValidateCorrectness(ctx)
}

// ---- 内部实现 ----

// setBEConfig 通过 BE HTTP POST /api/update_config 变更单项配置。
//
// ★ 本处是 `adapter.TargetRejection` 的产生点之一（P1a 从
// internal/adapter/target_rejection.go 的原「三个产生点」对照表迁来：Core 侧只按
// 「走 HTTP 的配置下发 / 走 SQL 的配置下发 / 走 Admin API 的配置下发」分类）。
// 判据是结构性的：**我们发出了请求，目标回了响应且说不行** —— 不是靠文案关键词猜。
func (a *Adapter) setBEConfig(ctx *adapter.Context, key, value string) error {
	url := fmt.Sprintf("%s/api/update_config?%s=%s", beBaseURL(ctx), key, value)
	req, err := http.NewRequest(http.MethodPost, url, nil)
	if err != nil {
		return err
	}
	resp, err := beHTTPClient.Do(req)
	if err != nil {
		// 没有响应 ⇒ 环境（连不上/超时），不是「值被拒」：不给码。
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// ★ 目标回了响应并拒绝（N45-g 下游）：结构化证据 + 原文文案一字不改。
		// 这里是「已知自己正在下发参数值」的那个点，所以码由代码给，不从文案猜。
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		return adapter.NewTargetRejection(key, resp.StatusCode, msg, nil)
	}
	return nil
}

// fetchBEConfigs 从 BE /varz 提取 Configurations 区块的 key=value。
func (a *Adapter) fetchBEConfigs(ctx *adapter.Context) (map[string]string, error) {
	return fetchBEConfigsFrom(beBaseURL(ctx))
}

// fetchBEConfigsFrom 按给定基地址读回 BE 配置。
//
// 抽出来的理由：核验（VerifyRolledBack）拿不到 *adapter.Context（接口签名是标准库
// context），只能使用回滚时记录的基地址；而「怎么读 /varz」必须与读写路径完全同一份实现，
// 否则核验对的是另一条链路。
func fetchBEConfigsFrom(base string) (map[string]string, error) {
	if strings.TrimSpace(base) == "" {
		return nil, fmt.Errorf("BE 基地址为空，无法读取配置")
	}
	raw, err := httpGet(strings.TrimRight(base, "/") + "/varz")
	if err != nil {
		return nil, err
	}
	cfg := parseVarzConfigs(raw)
	if len(cfg) == 0 {
		return nil, fmt.Errorf("未能从 /varz 解析出配置")
	}
	return cfg, nil
}

var (
	// htmlTagRe 匹配 HTML 标签，用于把 /varz HTML 还原为纯文本。
	htmlTagRe = regexp.MustCompile(`<[^>]*>`)
	// kvLineRe 匹配 Configurations 区块中的 key=value 行。
	//
	// ★ 值部分必须是 `(\S*)` 而不是 `(\S+)`：真实 BE 的 /varz 里有大量**空值**参数
	// （实测本机集群有 15 个：default_query_options= / jaeger_endpoint= /
	// object_storage_access_key_id= 等）。用 `\S+` 会把它们整行丢掉，
	// 后果是这些参数**永远读不到原值**：
	//
	//	N42 之前  快照记空串，回滚"空串→空串"恰好无害（纯属运气）
	//	N42 之后  候选想调它们 ⇒ apply 直接失败「快照缺少该参数」⇒ 再也调不动
	//
	// 「原值是空串」与「没有原值」是两件事（同 MissingSnapshotKeys 用 comma-ok 的理由）。
	kvLineRe = regexp.MustCompile(`^([a-z_][a-z0-9_]*)=(\S*)$`)
	// promMetricRe 匹配 Prometheus 文本指标：name{labels} value。
	promMetricRe = regexp.MustCompile(`(?m)^([a-z_][a-z0-9_]*)(\{[^}]*\})?\s+([0-9.eE+-]+)$`)
)

// parseVarzConfigs 从 /varz HTML 提取 Configurations 区块的配置。
func parseVarzConfigs(html string) map[string]string {
	text := htmlTagRe.ReplaceAllString(html, "\n")
	// 定位 Configurations 区块。
	idx := strings.Index(text, "Configurations")
	if idx < 0 {
		return nil
	}
	out := map[string]string{}
	// 从区块标记之后提取 key=value 行，直到遇到空行块或下一个区块（如 Memory/MemTracker）。
	for _, line := range strings.Split(text[idx:], "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := kvLineRe.FindStringSubmatch(line); m != nil {
			out[m[1]] = m[2]
			continue
		}
		// 一旦遇到非 key=value 行且已提取到配置，说明区块结束。
		if len(out) > 0 {
			break
		}
	}
	return out
}

// parseCompactionMetrics 从 Prometheus 文本提取 compaction 相关指标（归一化命名）。
func parseCompactionMetrics(text string) map[string]float64 {
	out := map[string]float64{}
	for _, m := range promMetricRe.FindAllStringSubmatch(text, -1) {
		name := m[1]
		labels := m[2]
		val, _ := strconv.ParseFloat(m[3], 64)
		switch {
		case name == "starrocks_be_base_compaction_task_cost_time_ms":
			out["base_compaction_cost_time_ms"] = val
		case name == "starrocks_be_base_compaction_task_byte_per_second":
			out["base_compaction_byte_per_second"] = val
		case name == "starrocks_be_cumulative_compaction_task_cost_time_ms":
			out["cumulative_compaction_cost_time_ms"] = val
		case name == "starrocks_be_compaction_execute_time_ns_total":
			// Compaction 任务执行的累计耗时（ns），比「最后一次任务耗时」更适合做增量。
			out["compaction_execute_time_ns"] = val
		case name == "starrocks_be_compaction_control_execute_time_ns_total":
			// Compaction 调度线程池的累计执行耗时（ns）。
			out["compaction_control_execute_time_ns"] = val
		case name == "starrocks_be_compaction_bytes_total":
			out["compaction_bytes_"+labelVal(labels, "type")] = val
		case name == "starrocks_be_compaction_deltas_total":
			out["compaction_deltas_"+labelVal(labels, "type")] = val
		case name == "starrocks_be_engine_requests_total" && labelVal(labels, "status") == "total":
			// 只保留 compaction 类型的引擎请求（过滤 clone/create_tablet/publish 等）。
			switch labelVal(labels, "type") {
			case "base_compaction", "cumulative_compaction", "update_compaction":
				out[labelVal(labels, "type")+"_requests"] = val
			}
		case name == "starrocks_be_io_read_bytes" && labelVal(labels, "tag") == "COMPACTION":
			out["compaction_io_read_bytes"] = val
		case name == "starrocks_be_io_write_bytes" && labelVal(labels, "tag") == "COMPACTION":
			out["compaction_io_write_bytes"] = val
		}
	}
	return out
}

// labelVal 从 Prometheus label 串 {type="base",status="total"} 提取指定 label 的值。
func labelVal(labels, key string) string {
	m := regexp.MustCompile(key + `="([^"]*)"`).FindStringSubmatch(labels)
	if m == nil {
		return ""
	}
	return m[1]
}

// compactionMetricUnit 返回 compaction 指标的单位（用于 MetricValue）。
func compactionMetricUnit(name string) string {
	switch {
	case strings.Contains(name, "cost_time_ms"):
		return "ms"
	case strings.Contains(name, "byte_per_second"):
		return "byte_per_sec"
	case strings.Contains(name, "bytes"):
		return "bytes"
	case strings.Contains(name, "deltas"), strings.Contains(name, "requests"):
		return "count"
	default:
		return ""
	}
}

// optimizableCompactionMetrics 是「适合作为优化目标」的 compaction 指标（瞬时值/gauge）。
//
// 累计值（bytes_total / deltas_total / requests / io_*）会单调递增，不适合作为
// minimize 目标，故仅将「任务耗时 / 速率」这类瞬时值合并进优化目标函数。
var optimizableCompactionMetrics = map[string]bool{
	"base_compaction_cost_time_ms":          true,
	"base_compaction_byte_per_second":       true,
	"cumulative_compaction_cost_time_ms":    true,
	"cumulative_compaction_byte_per_second": true,
}

// mergeCompactionMetrics 采集 Compaction 领域指标并合并「可优化」的瞬时值到目标 map。
//
// 采集失败时静默跳过（compaction 指标是优化目标的补充，不是硬性依赖）。
func mergeCompactionMetrics(ctx *adapter.Context, dst map[string]adapter.MetricValue) {
	raw, err := httpGet(beBaseURL(ctx) + "/metrics")
	if err != nil {
		return
	}
	for k, v := range parseCompactionMetrics(raw) {
		if !optimizableCompactionMetrics[k] {
			continue
		}
		dst[k] = adapter.MetricValue{Value: v, Unit: compactionMetricUnit(k)}
	}
}

// httpGet 访问 BE HTTP 接口并返回响应体。
//
// 统一走 beHTTPClient（带 15s 超时），避免 BE 无响应时请求永久挂死。
func httpGet(url string) (string, error) {
	return httpGetContext(context.Background(), url)
}

// bePresence 把 BE 的 /varz 读数映射成对账证据的逐键状态（N45-d）。
//
// BE 的读数**没有可变性列**，所以这里只会产出两种状态：
//
//	在读数里   ⇒ PresencePresent（存在即可应用；能不能改留给下发的真实结果 ——
//	             不可变更时 BE 会拒绝，那时由 TARGET_REJECTED_VALUE 承接）
//	不在读数里 ⇒ PresenceAbsent（/varz 是全量表，所以「没有」是可判的）
//
// 刻意不产出 PresenceMutable：那等于凭空断言「可动态变更」，而我们并不知道。
func bePresence(keys []string, full map[string]string) map[string]adapter.Presence {
	out := make(map[string]adapter.Presence, len(keys))
	for _, key := range keys {
		if _, ok := full[key]; ok {
			out[key] = adapter.PresencePresent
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
// 这就是跨产品负例（本 Adapter 不声明 collect_backlog_metrics 一类）能被如实回答的原因。
// 消费点：controlplane.Registry.supportsDomainOp → DomainCapabilities[].Available。
func (a *Adapter) SupportsDomainOperation(op string) bool {
	return a.manifest.DeclaresDomainOperation(op)
}

// InvokeDomainOperation 按操作名分发到本 Adapter 的领域能力实现。
//
// op 的取值域就是本包 manifest 里 DomainOperations 的 Name 集合（6 项）；default 分支
// 保留了与 P1a 之前 Core 完全相同的错误文案（「未知领域操作: %s」），使
// POST /programs/:id/component/:op 的 400 响应体一字不变。
//
// params 只有 apply_be_config 使用（要变更的配置项），其余操作为 nil。
// 消费点：controlplane.Registry.InvokeDomainOperation（cmd/rsi-web/main.go:919）。
func (a *Adapter) InvokeDomainOperation(ctx *adapter.Context, op string, params map[string]interface{}) (*adapter.Result, error) {
	switch op {
	case "get_be_configs":
		return a.GetBEConfigs(ctx)
	case "collect_compaction_metrics":
		return a.CollectCompactionMetrics(ctx)
	case "collect_query_profile":
		return a.CollectQueryProfile(ctx)
	case "apply_be_config":
		return a.ApplyBEConfig(ctx, params)
	case "validate_data":
		return a.ValidateData(ctx)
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

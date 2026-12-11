// Package starrocks 实现 StarRocks Domain Adapter（D03 §7.4 + plan.md P6-02）。
//
// 通过 MySQL 协议（FE 9030）与 BE HTTP 接口（8040）发现组件、版本、参数与指标，
// 使 StarRocks 无需修改 RSI Core 即可接入统一优化流程。
package starrocks

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"rsi-platform/internal/adapter"
)

// Adapter 是 StarRocks Domain Adapter。
type Adapter struct {
	manifest *adapter.Manifest
	dsn      string
	db       *sql.DB

	// mu 保护领域能力的状态（配置回滚快照、参数 scope 缓存）。
	mu          sync.Mutex
	lastApplied map[string]string // ApplyBEConfig 记录的旧值，供 RollbackConfig 回滚
	paramScopes map[string]string // 参数名 → fe/be（DiscoverParameters 时填充）

	// ★ 作用域记账（N45-d）：这两张参数表**有没有被观测过**。
	//
	// 为什么必须记账：paramScope 对未知键默认判 fe，所以「一个 BE 参数被路由到 FE」
	// 在今天无论如何都「找不到」。若不加这两个布尔就去判「键不存在（PARAM_KEY_NOT_FOUND）」，
	// **必然冤死候选** —— 那正是本项最怕的错方向（把环境问题算成候选的错）。
	//
	// BE 发现失败那条被吞掉的错误（`if beParams, err := ...; err == nil`）正好在这里被记账：
	// 读不到 BE 参数集 ⇒ beObserved=false ⇒ 不下「BE 里没有这个键」的结论。
	feObserved bool
	beObserved bool

	// rollbackExpect 是回滚时交接的**核验基准**（实验前读到的原值 + 作用域）。
	//
	// 为什么不复用 lastApplied：lastApplied 的语义是「还有待恢复的快照」，
	// 回滚时必须清空 —— 否则核验无法区分「回滚没执行」与「回滚已执行」这两种
	// 完全不同的现场（前者要报未回滚，后者要按读回值比对）。
	// 与 rustadapter 的 tomlBackups（待回滚）/ restoreRecords（核验基准）同构。
	rollbackExpect map[string]rollbackExpectation
	// rollbackBEURL 是回滚时使用的 BE 基地址：核验必须用**同一条**路径推导读回，
	// 不能自己另算一个（另算一个就等于对着另一个目标核对）。
	rollbackBEURL string
	// verifyFEValues 是核验时读回 FE 配置的注入缝（nil = 生产路径 connect + queryFrontendConfig）。
	//
	// 存在的理由：核验接口只给标准库 context，而 FE 读回需要 MySQL。
	// 单测没有 FE 集群，用它替换「读回」这一个动作，比对逻辑本身仍是被测对象。
	verifyFEValues func() (map[string]string, error)

	// feAPI 是 FE 参数读写通道的注入缝（nil = 生产实现 mysqlFEConsole，见 fe_console.go）。
	//
	// 存在的理由：N42 的判据「拿不到可信原值就不改」发生在**写之前**，
	// 若读原值这一步不可替换，这条语义就只能靠读代码相信。
	feAPI feConsole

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
// 又不会让「集群真的不可达」的场景在门口多等太久（那种情况后面每一步都会超时）。
const (
	defaultSnapshotAttempts = 3
	defaultSnapshotBackoff  = 100 * time.Millisecond
)

// New 创建 StarRocks Adapter。dsn 形如 "root@tcp(127.0.0.1:9030)/"。
func New(dsn string) *Adapter {
	return &Adapter{
		manifest:         defaultManifest(),
		dsn:              dsn,
		snapshotAttempts: defaultSnapshotAttempts,
		snapshotBackoff:  defaultSnapshotBackoff,
	}
}

// Describe 返回 StarRocks Adapter 的能力声明。
func (a *Adapter) Describe() *adapter.Manifest { return a.manifest }

// connect 建立（或复用）到 FE 的 MySQL 连接。
func (a *Adapter) connect() (*sql.DB, error) {
	if a.db != nil {
		if err := a.db.Ping(); err == nil {
			return a.db, nil
		}
		_ = a.db.Close()
		a.db = nil
	}
	db, err := sql.Open("mysql", a.dsn)
	if err != nil {
		return nil, err
	}
	db.SetConnMaxLifetime(3 * time.Minute)
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	a.db = db
	return db, nil
}

// Discover 发现 StarRocks 组件、版本与运行环境（D03 §7.4）。
func (a *Adapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	db, err := a.connect()
	if err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	version, err := queryVersion(db)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	feCount, _ := countRows(db, "show frontends")
	beCount, _ := countRows(db, "show backends")
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"version":  version,
			"fe_count": feCount,
			"be_count": beCount,
			"domain":   "olap",
		},
	}, nil
}

// ValidateEnvironment 检查连接是否可用。
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	db, err := a.connect()
	if err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	if err := db.Ping(); err != nil {
		return adapter.NewFailedResult("ping 失败: " + err.Error()), nil
	}
	return adapter.NewSuccessResult(), nil
}

// Inspect 分析 StarRocks 结构（版本 + FE/BE 节点）。
func (a *Adapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return a.Discover(ctx)
}

// DiscoverParameters 发现 FE/BE 可调参数（D03 §7.4）。
//
// FE 参数来自 `admin show frontend config`（IsMutable=true 者可动态调整）；
// BE 参数来自 BE HTTP /varz（key=value）。
func (a *Adapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	db, err := a.connect()
	if err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	// 两个读数在这里发生（FE 走 MySQL、BE 走 HTTP）；**记账与装配**在下面那个函数里，
	// 与测试共用同一条代码 —— 否则「生产路径能两判」就只是一句没有证据的声明。
	feParams, feErr := queryFrontendConfig(db)
	beParams, beErr := a.queryBackendConfig(ctx)
	return a.assembleDiscoveredParams(feParams, feErr, beParams, beErr), nil
}

// assembleDiscoveredParams 把「两处读数」装配成发现结果，并**记账作用域是否观测过**（N45-d）。
//
// 抽成独立函数只有一个理由：作用域记账是两判（PARAM_KEY_NOT_FOUND）的**唯一前提**，
// 而它只发生在这里。把它留在 DiscoverParameters 里，这条生产路径在 CI 里就是死的
// （连 FE 要真 MySQL），于是「生产路径能判缺键」永远无法被验证。
// 抽取后，测试可以喂两个读数结果，走的是**同一个函数**、同一段记账、同一份返回。
func (a *Adapter) assembleDiscoveredParams(feParams []feConfig, feErr error,
	beParams []kv, beErr error) *adapter.Result {
	var params []adapter.ParameterSchema
	scopes := make(map[string]string)

	// 记账：FE 参数集读到了 ⇒ 之后可以判「FE 里没有这个键」。
	a.mu.Lock()
	a.feObserved = feErr == nil
	a.mu.Unlock()
	if feErr == nil {
		for _, p := range feParams {
			scopes[p.Key] = paramScopeFE
			params = append(params, adapter.ParameterSchema{
				Name:            p.Key,
				Type:            inferType(p.Value),
				Description:     "FE 配置",
				Default:         p.Value,
				Mutability:      map[bool]string{true: "dynamic", false: "static"}[p.IsMutable],
				Risk:            "medium",
				RestartRequired: !p.IsMutable,
				Scope:           "runtime",
			})
		}
	}
	// 记账：BE 参数集读到了 ⇒ 之后可以判「BE 里没有这个键」。
	// 读失败时 beObserved=false ⇒ 不判「键不存在」（保守方向，不会有假结论）。
	a.mu.Lock()
	a.beObserved = beErr == nil
	a.mu.Unlock()
	if beErr == nil {
		for _, kv := range beParams {
			scopes[kv.key] = paramScopeBE
			params = append(params, adapter.ParameterSchema{
				Name:        kv.key,
				Type:        inferType(kv.value),
				Description: "BE 配置",
				Default:     kv.value,
				Risk:        "medium",
				Scope:       "runtime",
			})
		}
	}
	if len(params) == 0 {
		return adapter.NewFailedResult("未发现可调参数")
	}
	// 缓存参数 scope（供 ApplyConfiguration 路由 FE/BE 变更路径）。
	a.mu.Lock()
	a.paramScopes = scopes
	a.mu.Unlock()
	return &adapter.Result{Status: adapter.StatusSuccess, Parameters: params}
}

// 参数作用域取值（DiscoverParameters 记账与路由共用，避免两处写字面量漂移）。
const (
	paramScopeFE = "fe"
	paramScopeBE = "be"
)

// scopeObserved 报告某个作用域的参数集**有没有被观测过**（N45-d）。
//
// 只有观测过的表才能用来判「这个键不存在」。未观测 ⇒ 不可判（SNAPSHOT_KEY_MISSING）。
func (a *Adapter) scopeObserved(scope string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch scope {
	case paramScopeFE:
		return a.feObserved
	case paramScopeBE:
		return a.beObserved
	default:
		return false
	}
}

// paramScope 返回参数所属作用域（fe/be），未知默认 fe。
func (a *Adapter) paramScope(key string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.paramScopes != nil {
		if s := a.paramScopes[key]; s != "" {
			return s
		}
	}
	return paramScopeFE
}

// ApplyConfiguration 应用候选配置。
//
// 按参数作用域路由：BE 参数走 BE HTTP /api/update_config（ApplyBEConfig），
// FE 参数走 `admin set frontend config`。避免把 BE 参数（如 compaction 相关）
// 误发给 FE 导致失败。
func (a *Adapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	feCfg := make(map[string]interface{})
	beCfg := make(map[string]interface{})
	for key, val := range cfg {
		if a.paramScope(key) == "be" {
			beCfg[key] = val
		} else {
			feCfg[key] = val
		}
	}

	// 本次 apply 的告警（N45-d §1.3）：成功路径也要带出去 —— 它们说的正是
	// 「这次成功可能不算数」。清空起点在函数开头，不跨调用残留。
	var feWarnings []string

	// BE 参数：走 BE HTTP（经 ApplyBEConfig，记录旧值快照供任务结束后回滚）。
	if len(beCfg) > 0 {
		if res, err := a.ApplyBEConfig(ctx, beCfg); err != nil || res == nil || res.Status != adapter.StatusSuccess {
			if res != nil {
				return res, nil
			}
			return adapter.NewFailedResult("BE 参数变更失败: " + err.Error()), nil
		}
	}
	// FE 参数：走 admin set frontend config（记录旧值快照供任务结束后回滚）。
	if len(feCfg) > 0 {
		// N42：先拿到可信的「实验前原值」，拿不到就一个键都不改（见 prepareFESnapshot）。
		warnings, failedRes := a.prepareFESnapshot(feCfg)
		if failedRes != nil {
			return failedRes, nil
		}
		feWarnings = warnings
		console := a.feConsoleOrDefault()
		for _, key := range adapter.SortedConfigKeys(feCfg) {
			if err := console.Set(key, fmt.Sprintf("%v", feCfg[key])); err != nil {
				// 快照里保留该键：回滚会把它写回原值（幂等、无害）。
				// 删掉反而会漏掉「写其实成功了但报错」的情形 —— 那种情况必须能回滚。
				//
				// ★ 目标回了错误包并拒绝这条 set（N45-g 下游）⇒ 带码；文案一字不改。
				// 连接失败（没有响应）⇒ 无码，如实留未归因。
				if adapter.IsTargetRejection(err) {
					return adapter.NewFailedResultWithCause(adapter.SkipCauseTargetRejectedValue, err.Error()), nil
				}
				return adapter.NewFailedResult(err.Error()), nil
			}
		}
	}
	// 成功路径也要把告警带出去：它们说的正是「这次成功可能不算数」（§1.3）。
	res := adapter.NewSuccessResult()
	res.Warnings = feWarnings
	return res, nil
}

// feConfigSource / beConfigSource 是失败文案里对两个读数的称呼。
//
// 与 pulsar 共用 adapter.ConfigSnapshot*Reason 的措辞：同一类问题在两个适配器
// 里必须听起来是同一类问题，否则看起来像两个不同的缺陷。
const (
	feConfigSource = "FE 的 admin show frontend config"
	beConfigSource = "BE 的 /varz Configurations 区块"
)

// keysNeedingSnapshot 把 keys 分成「快照里已有原值」与「需要去读」两组。
//
// 返回的 known 是已记录过的原值（**任务开始前**的值），need 是需要新读的键。
// 已有原值时不再读：此刻读到的可能已经是上一个候选写进去的值（拿它当回滚目标是错的），
// 而且少读一次就少一条可以失败的路径 —— 后续候选不该被读快照的抖动拦在门口。
func (a *Adapter) keysNeedingSnapshot(keys []string) (need []string, known map[string]string) {
	known = make(map[string]string, len(keys))
	a.mu.Lock()
	defer a.mu.Unlock()
	need = make([]string, 0, len(keys))
	for _, key := range keys {
		if old, ok := a.lastApplied[key]; ok {
			known[key] = old
			continue
		}
		need = append(need, key)
	}
	return need, known
}

// recordSnapshot 把新读到的原值写进回滚快照（只写第一次，保留初始状态）。
//
// 双检 exists：读快照发生在锁外，期间可能已有另一次 apply 记过同一个键。
func (a *Adapter) recordSnapshot(need []string, snapshot map[string]string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastApplied == nil {
		a.lastApplied = make(map[string]string)
	}
	for _, key := range need {
		if _, exists := a.lastApplied[key]; !exists {
			a.lastApplied[key] = snapshot[key]
		}
	}
}

// prepareFESnapshot 为 FE 侧要改的每个键取得可信原值；拿不到就返回失败结果。
//
// 返回非 nil ⇒ **一项都没改**、快照也没动（不留半截状态）。
func (a *Adapter) prepareFESnapshot(feCfg map[string]interface{}) ([]string, *adapter.Result) {
	need, _ := a.keysNeedingSnapshot(adapter.SortedConfigKeys(feCfg))
	if len(need) == 0 {
		return nil, nil
	}
	console := a.feConsoleOrDefault()
	var reading feReading
	snapshot, err := adapter.ReadConfigSnapshot(a.snapshotAttempts, a.snapshotBackoff, func() (map[string]string, error) {
		r, readErr := readFEParams(console)
		if readErr != nil {
			return nil, readErr
		}
		reading = r
		return r.snapshot, nil
	})
	if err != nil {
		// 读不到 ⇒ 可重试（N45 原因码）；文案一字不改，只在结果上多一个码。
		return nil, adapter.NewFailedResultWithCause(adapter.SkipCauseSnapshotUnavailable,
			adapter.ConfigSnapshotUnavailableReason(feConfigSource, a.snapshotAttempts, err))
	}
	// ★ N45-d：读数带全貌时才判「为什么这个键没生效」；读数不带全貌时
	// observed=false ⇒ 下面是**今天一字不差**的行为。
	warnings, failed := a.judgeFEParams(need, reading)
	if failed != nil {
		return nil, failed
	}
	a.recordSnapshot(need, snapshot)
	return warnings, nil
}

// judgeFEParams 按 FE 读数判定「这些要改的键能不能改」（N45-d）。
//
// 判据树在 adapter.ReconcileDomainParams（纯函数）。这里只负责把**现场读数**
// 变成证据，并把结论翻译成一次失败结果：
//
//	读数带全貌（Catalog）    ⇒ 三判：可变 / 不可变 / 不存在
//	读数不带全貌（只有值）   ⇒ Observed=false ⇒ 回到今天：缺键即 SNAPSHOT_KEY_MISSING
//
// 「作用域是否观测」来自 DiscoverParameters 的记账：FE 的参数集没读到过，
// 就不能断言「这个键在 FE 里不存在」。
func (a *Adapter) judgeFEParams(need []string, reading feReading) ([]string, *adapter.Result) {
	if reading.catalog == nil {
		// 不可判：走今天的路径（缺键 ⇒ SNAPSHOT_KEY_MISSING）。文案与码都不变。
		if missing := adapter.MissingSnapshotKeys(need, reading.snapshot); len(missing) > 0 {
			return nil, adapter.NewFailedResultWithCause(adapter.SkipCauseSnapshotKeyMissing,
				adapter.ConfigSnapshotMissingReason(feConfigSource, missing))
		}
		return nil, nil
	}
	ev := adapter.ParamEvidence{
		Requested:     need,
		Present:       fePresence(need, reading.catalog),
		Catalog:       adapter.ParamCatalogFull,
		Observed:      true,
		ObservedScope: a.scopeObserved(paramScopeFE),
		Source:        feConfigSource,
		// ★ 只用于出告警，不参与判定（§1.3）：真机证明这类参数改得动、值真的变。
		// 键与文案同源同表（见 param_warnings.go）：门控位不可能与文案不一致。
		StaticNotes: staticParamNotes(need, reading.catalog),
	}
	report, cerr := adapter.ReconcileDomainParams(ev)
	if cerr != nil {
		// 契约错误（本 Adapter 声明了静态键却没给文案）⇒ 平台接线缺口，重试与换候选都无效。
		// 绝不 `report, _ :=` 吞掉：静默会让静态告警消失，报告看起来却是完整的。
		return nil, adapter.NewFailedResultWithCause(adapter.SkipCausePlatformWiring,
			adapter.ParamEvidenceContractError(cerr))
	}
	if code, ok := report.Cause(); ok {
		return nil, adapter.NewFailedResultWithCause(code, adapter.ConfigParamReconcileReason(report))
	}
	// 判不通过的路径已经在上面返回；这里只剩「放行」的告警（可能为空）。
	// 告警不拒绝、不放行、不进码表 —— 它限定的是「这份测量结果能不能当证据」。
	return report.Warnings, nil
}

// 判据分叉：judgeFEParams 现在还会带出告警，用 Adapter 上的一个短生命周期槽位
// 把它交给 ApplyConfiguration 的成功结果。放在 Adapter 上是不得已：prepareFESnapshot
// 的签名被既有测试与调用点依赖，返回值只能表达「失败」。槽位在每次 apply 开始时清空。

// Start / Stop：StarRocks 由外部（集群/容器）管理，MVP 返回结构化「外部管理」结果。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthHealthy, Data: map[string]interface{}{"managed": "external"}}, nil
}

func (a *Adapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"managed": "external"}}, nil
}

// HealthCheck 检查 FE/BE 健康状态。
func (a *Adapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	db, err := a.connect()
	if err != nil {
		return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnhealthy}, nil
	}
	beCount, _ := countRows(db, "show backends where Alive = true")
	if err := db.Ping(); err != nil || beCount == 0 {
		return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnhealthy}, nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthHealthy}, nil
}

// CollectMetrics 采集 BE 资源指标（CPU/内存/运行查询数，D03 §7.4）。
func (a *Adapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	db, err := a.connect()
	if err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	metrics, err := queryBackendMetrics(db)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	out := map[string]adapter.MetricValue{
		"cpu_used_pct":        {Value: metrics.cpuUsedPct, Unit: "percent"},
		"mem_used_pct":        {Value: metrics.memUsedPct, Unit: "percent"},
		"num_running_queries": {Value: float64(metrics.numRunningQueries), Unit: "count"},
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Metrics: out}, nil
}

// Benchmark 执行领域 Benchmark。
//
// 按 ctx.Configuration["bench_mode"] 选择模式：
//   - 未配置 / "static"（默认）：建表 + 单批大写入 + 聚合查询（保持历史行为）；
//   - "compaction"：多批小写入触发 BE Compaction，并在 Compaction 压力下测查询延迟
//     （见 compaction_bench.go，D03 §12.2）。
func (a *Adapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	cfg := parseBenchConfig(ctx)
	if cfg.Mode == benchModeCompaction {
		return a.benchmarkCompaction(ctx, cfg)
	}
	return a.benchmarkStatic(ctx)
}

// benchmarkStatic 是默认（静态）Benchmark：建表 + 单批 100 万行写入 + 聚合查询。
func (a *Adapter) benchmarkStatic(ctx *adapter.Context) (*adapter.Result, error) {
	db, err := a.connect()
	if err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	if err := ensureBenchData(db); err != nil {
		return adapter.NewFailedResult("准备基准数据失败: " + err.Error()), nil
	}
	// 聚合查询基准。
	start := time.Now()
	var sum int64
	var cnt int64
	if err := db.QueryRow("select sum(val), count(*) from rsi_bench.t").Scan(&sum, &cnt); err != nil {
		return adapter.NewFailedResult("基准查询失败: " + err.Error()), nil
	}
	elapsed := time.Since(start)
	metrics := map[string]adapter.MetricValue{
		"query_latency_ms": {Value: float64(elapsed.Milliseconds()), Unit: "ms"},
		"rows_scanned":     {Value: float64(cnt), Unit: "rows"},
	}
	// 合并 Compaction 领域指标（D03 §12.2：让任务能以 Compaction 开销为优化目标）。
	mergeCompactionMetrics(ctx, metrics)
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: metrics,
		Data:    map[string]interface{}{"checksum": sum, "bench_mode": benchModeStatic},
	}, nil
}

// ValidateCorrectness 验证查询结果正确性（sum 与解析解一致），自包含（自动准备基准数据）。
//
// 与 Benchmark 共用同一套数据准备口径：静态模式校验 100 万行解析解；
// Compaction 模式校验「基础数据 + 全部分批写入」的解析解，保证 sum 与行数一致。
func (a *Adapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	db, err := a.connect()
	if err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	cfg := parseBenchConfig(ctx)
	var expectedRows int64
	if cfg.Mode == benchModeCompaction {
		checkCtx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
		defer cancel()
		stats, perr := prepareCompactionBenchData(checkCtx, db, cfg)
		if perr != nil {
			return adapter.NewFailedResult("准备基准数据失败: " + perr.Error()), nil
		}
		expectedRows = stats.TotalRows
	} else {
		if err := ensureBenchData(db); err != nil {
			return adapter.NewFailedResult("准备基准数据失败: " + err.Error()), nil
		}
		expectedRows = staticBenchRows
	}
	var sum int64
	var cnt int64
	if err := db.QueryRow("select sum(val), count(*) from rsi_bench.t").Scan(&sum, &cnt); err != nil {
		return adapter.NewFailedResult("查询失败: " + err.Error()), nil
	}
	// val = id % 1000：每 1000 行一组 sum=499500，故 1..N 的解析解为 expectedBenchSum(N)。
	expected := expectedBenchSum(expectedRows)
	if sum == expected && cnt == expectedRows {
		return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{
			"passed":   true,
			"checksum": sum,
			// output_hash 必须是**字符串**（correctness_stage 的类型断言只认 string）。
			// 注意 checksum 在这里是数值 —— 若有人把 output_hash 也写成数值，
			// 控制面会取不到它并静默降级到 checksum 那一级。
			"output_hash": fmt.Sprintf("sum:%d:rows:%d", sum, cnt),
			"rows":        cnt,
			"bench_mode":  cfg.Mode,
		}}, nil
	}
	return adapter.NewFailedResult(fmt.Sprintf("正确性失败: sum=%d expected=%d cnt=%d expected_cnt=%d mode=%s",
		sum, expected, cnt, expectedRows, cfg.Mode)), nil
}

// ensureBenchData 准备静态基准数据（建表 + 插入 100 万行，幂等）。
func ensureBenchData(db *sql.DB) error {
	if err := ensureBenchSchema(context.Background(), db); err != nil {
		return err
	}
	if _, err := db.Exec("truncate table rsi_bench.t"); err != nil {
		return err
	}
	_, err := db.Exec("insert into rsi_bench.t select generate_series, generate_series % 1000 from table(generate_series(1, 1000000))")
	return err
}

// ---- 内部查询辅助 ----

func queryVersion(db *sql.DB) (string, error) {
	var v string
	if err := db.QueryRow("select current_version()").Scan(&v); err != nil {
		return "", fmt.Errorf("查询版本失败: %w", err)
	}
	return v, nil
}

func countRows(db *sql.DB, query string) (int, error) {
	rows, err := db.Query(query)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
	}
	return n, rows.Err()
}

type feConfig struct {
	Key       string
	Value     string
	IsMutable bool
}

func queryFrontendConfig(db *sql.DB) ([]feConfig, error) {
	rows, err := db.Query("admin show frontend config")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []feConfig
	for rows.Next() {
		vals := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		c := feConfig{}
		for i, col := range cols {
			switch col {
			case "Key":
				c.Key = stringVal(vals[i])
			case "Value":
				c.Value = stringVal(vals[i])
			case "IsMutable":
				c.IsMutable = strings.EqualFold(stringVal(vals[i]), "true")
			}
		}
		if c.Key != "" {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

type backendMetrics struct {
	cpuUsedPct        float64
	memUsedPct        float64
	numRunningQueries int64
}

func queryBackendMetrics(db *sql.DB) (backendMetrics, error) {
	var m backendMetrics
	rows, err := db.Query("show backends")
	if err != nil {
		return m, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	for rows.Next() {
		vals := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return m, err
		}
		for i, col := range cols {
			switch col {
			case "CpuUsedPct":
				m.cpuUsedPct = parsePercent(stringVal(vals[i]))
			case "MemUsedPct":
				m.memUsedPct = parsePercent(stringVal(vals[i]))
			case "NumRunningQueries":
				m.numRunningQueries, _ = strconv.ParseInt(stringVal(vals[i]), 10, 64)
			}
		}
		break // 取第一个 BE 节点
	}
	return m, rows.Err()
}

func parsePercent(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

// stringVal 将 database/sql 扫描到的值转为字符串（MySQL 驱动返回 []byte，需转 string）。
func stringVal(v interface{}) string {
	switch t := v.(type) {
	case []byte:
		return string(t)
	case string:
		return t
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// inferType 根据参数值推断类型（boolean / integer / float / string），供搜索空间建模。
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

type kv struct{ key, value string }

// queryBackendConfig 从 BE HTTP /varz 获取配置（key=value）。
//
// 复用 fetchBEConfigs（正确解析 /varz 的 HTML Configurations 区块），
// 避免旧实现把 HTML 标签误当作 key=value 配置行。
func (a *Adapter) queryBackendConfig(ctx *adapter.Context) ([]kv, error) {
	cfg, err := a.fetchBEConfigs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]kv, 0, len(cfg))
	for k, v := range cfg {
		out = append(out, kv{key: k, value: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out, nil
}

// defaultManifest 返回 StarRocks Adapter 的能力声明。
func defaultManifest() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "starrocks-adapter",
		Name:            "StarRocks Domain Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeDomain,
		Language:        "cpp",
		CapabilityLevel: adapter.CapabilityBenchmark, // L2

		CapabilityProfile: &adapter.CapabilityProfile{
			Build:          adapter.BuildModeNone,
			Lifecycle:      adapter.LifecycleModeLongRunning,
			Params:         adapter.ParamsModeDiscoverable,
			Config:         adapter.ConfigModeAPI,
			Source:         adapter.SourceModeNone,
			Workload:       adapter.WorkloadModeRequestStream,
			Correctness:    adapter.CorrectnessModeOutputCompare,
			Rollback:       adapter.RollbackModeSnapshot,
			Reconciliation: adapter.ReconciliationModeNone,
			Warmup:         adapter.WarmupModeUnspecified,
		},
		// Dependencies 声明本 Adapter 执行期自身连接的外部依赖（P1-3 期望侧）。
		//
		// ★ 两条**都必须声明**，不能只声明 FE：
		// 未声明但观测到 ⇒ 进 Unexpected ⇒ DRIFTED（剥夺资格）。
		// 「BE 配了且探成功」这种**正确配置**会因此被判漂移，
		// 比不判更糟 —— 它惩罚做对了的人。
		//
		// 与观测侧的 ID 共用常量（见 dependency.go 的 dependencyIDFE/BE）。
		Dependencies: []string{dependencyIDFE, dependencyIDBE},
		Capabilities: []string{
			adapter.CapProgramDiscovery,
			adapter.CapParameterDiscovery,
			adapter.CapRuntimeTuning,
			adapter.CapBenchmark,
			adapter.CapCorrectnessValidation,
			adapter.CapDomainCompactionMetrics,
			adapter.CapDomainQueryProfile,
			adapter.CapDomainConfigRollback,
			adapter.CapDomainDataValidation,
		},
		DomainOperations: []adapter.DomainOperation{
			{Name: "get_be_configs", Capability: adapter.CapDomainConfigRollback, Label: "BE 配置读取", Description: "读取 BE 全部配置项（key=value）"},
			{Name: "collect_compaction_metrics", Capability: adapter.CapDomainCompactionMetrics, Label: "Compaction 指标", Description: "采集 base/cumulative/update 三类 Compaction 的耗时、字节、delta、请求数与 IO"},
			{Name: "collect_query_profile", Capability: adapter.CapDomainQueryProfile, Label: "查询 Profile", Description: "统计查询延迟分布（P50/P99/max），刻画查询干扰"},
			{Name: "apply_be_config", Capability: adapter.CapDomainConfigRollback, Label: "BE 配置变更", Description: "安全变更 BE 配置（记录旧值，可回滚）"},
			{Name: "validate_data", Capability: adapter.CapDomainDataValidation, Label: "数据正确性验证", Description: "校验基准表 sum(val) 与解析解一致"},
			{Name: "rollback_config", Capability: adapter.CapDomainConfigRollback, Label: "配置回滚", Description: "回滚 BE 配置到上次变更前"},
		},
		// 负载维度声明：平台据此生成/校验负载矩阵，取值语义由本 Adapter 翻译。
		// 取值与 parseBenchConfig 读取的配置键一一对应（见 compaction_bench.go）。
		LoadDimensions: []adapter.LoadDimension{
			{Name: "bench_mode", Label: "压测模式", Values: []string{"static", "compaction"}, Default: "static", Required: true, Full: true, Description: "static=单批大写入 + 静态聚合；compaction=多批小写入制造多版本以触发 BE Compaction"},
			{Name: "compaction_batches", Label: "写入批数", Unit: "批", Values: []string{"10", "20", "40"}, Default: "20", Full: true, Description: "compaction 模式的分批写入批数（批数越多 tablet 版本越多）"},
			{Name: "compaction_batch_rows", Label: "每批行数", Unit: "行", Values: []string{"2000", "5000"}, Default: "5000", Full: true, Description: "compaction 模式每批写入的行数"},
		},
		SupportedProgramTypes: []string{"database", "olap"},
		SupportedLanguages:    []string{"cpp", "java"},
		SupportedOperations: []string{
			"discover", "validate_environment", "inspect", "discover_parameters",
			"apply_configuration", "health_check", "collect_metrics", "benchmark", "validate_correctness",
			"get_be_configs", "collect_compaction_metrics", "collect_query_profile",
			"apply_be_config", "validate_data", "rollback_config",
		},
		MetricSchemas: []adapter.MetricSchema{
			{Name: "cpu_used_pct", Type: "gauge", Unit: "percent", Description: "BE CPU 使用率", LowerIsBetter: true},
			{Name: "mem_used_pct", Type: "gauge", Unit: "percent", Description: "BE 内存使用率", LowerIsBetter: true},
			{Name: "query_latency_ms", Type: "gauge", Unit: "ms", Description: "查询延迟", LowerIsBetter: true},
			// Compaction 模式（bench_mode=compaction）指标。
			{Name: "query_latency_p95_ms", Type: "gauge", Unit: "ms", Description: "Compaction 压力下查询 P95 延迟", LowerIsBetter: true},
			{Name: "write_throughput_rows_per_sec", Type: "gauge", Unit: "rows/sec", Description: "分批写入吞吐", LowerIsBetter: false},
			{Name: "compaction_cpu_proxy_ms", Type: "gauge", Unit: "ms", Description: "Compaction CPU 时间代理（任务耗时增量）", LowerIsBetter: true},
			{Name: "compaction_bytes_per_write", Type: "gauge", Unit: "bytes/row", Description: "每写入一行引发的 Compaction 字节数", LowerIsBetter: true},
			{Name: "compaction_requests", Type: "counter", Unit: "count", Description: "Compaction 引擎请求数增量", LowerIsBetter: true},
		},
		RuntimeRequirements: adapter.RuntimeRequirements{
			SupportedOS:            []string{"linux"},
			SupportedArchitectures: []string{"amd64", "arm64"},
		},
	}
}

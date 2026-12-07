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
	var params []adapter.ParameterSchema
	scopes := make(map[string]string)
	feParams, err := queryFrontendConfig(db)
	if err == nil {
		for _, p := range feParams {
			scopes[p.Key] = "fe"
			params = append(params, adapter.ParameterSchema{
				Name:            p.Key,
				Type:            inferType(p.Value),
				Description:     "FE 配置",
				Default:         p.Value,
				Mutability:      map[bool]string{true: "dynamic", false: "static"}[p.IsMutable],
				Risk:            "medium",
				RestartRequired: !p.IsMutable,
				Scope:           "fe",
			})
		}
	}
	// BE 参数（经 HTTP /varz）。
	if beParams, err := a.queryBackendConfig(ctx); err == nil {
		for _, kv := range beParams {
			scopes[kv.key] = "be"
			params = append(params, adapter.ParameterSchema{
				Name:        kv.key,
				Type:        inferType(kv.value),
				Description: "BE 配置",
				Default:     kv.value,
				Risk:        "medium",
				Scope:       "be",
			})
		}
	}
	if len(params) == 0 {
		return adapter.NewFailedResult("未发现可调参数"), nil
	}
	// 缓存参数 scope（供 ApplyConfiguration 路由 FE/BE 变更路径）。
	a.mu.Lock()
	a.paramScopes = scopes
	a.mu.Unlock()
	return &adapter.Result{Status: adapter.StatusSuccess, Parameters: params}, nil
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
	return "fe"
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
		if failedRes := a.prepareFESnapshot(feCfg); failedRes != nil {
			return failedRes, nil
		}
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
	return adapter.NewSuccessResult(), nil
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
func (a *Adapter) prepareFESnapshot(feCfg map[string]interface{}) *adapter.Result {
	need, _ := a.keysNeedingSnapshot(adapter.SortedConfigKeys(feCfg))
	if len(need) == 0 {
		return nil
	}
	console := a.feConsoleOrDefault()
	snapshot, err := adapter.ReadConfigSnapshot(a.snapshotAttempts, a.snapshotBackoff, console.Snapshot)
	if err != nil {
		// 读不到 ⇒ 可重试（N45 原因码）；文案一字不改，只在结果上多一个码。
		return adapter.NewFailedResultWithCause(adapter.SkipCauseSnapshotUnavailable,
			adapter.ConfigSnapshotUnavailableReason(feConfigSource, a.snapshotAttempts, err))
	}
	if missing := adapter.MissingSnapshotKeys(need, snapshot); len(missing) > 0 {
		// 读成功但没这个键 ⇒ 重试无用，需要对账声明（与「读不到」处置相反）。
		return adapter.NewFailedResultWithCause(adapter.SkipCauseSnapshotKeyMissing,
			adapter.ConfigSnapshotMissingReason(feConfigSource, missing))
	}
	a.recordSnapshot(need, snapshot)
	return nil
}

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

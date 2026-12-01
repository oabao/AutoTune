package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"rsi-platform/internal/llm"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/replay"
	"rsi-platform/internal/store"
)

// promptImprovementJSON 是一份合法的 LLM 策略改进输出（prompt 类型走保守分支，不依赖回放）。
const promptImprovementJSON = `{"type":"prompt","config":{"temperature":0.2},"rationale":"收紧提示词"}`

// newGatewayResolver 构造一个指向指定 URL 的 meta_optimizer 网关。
func newGatewayResolver(url string) llm.Resolver {
	return llm.NewGateway(map[string]llm.Config{
		llm.RoleMetaOptimizer: {BaseURL: url, Model: "test-model", APIFormat: llm.FormatOpenAI},
	})
}

// newSchedulerTestService 构造一个不依赖 DB 的 MetaService（persister=nil）。
func newSchedulerTestService(t *testing.T, resolver llm.Resolver) *MetaService {
	t.Helper()
	return NewMetaService(nil, resolver, meta.NewRegistry(), newMetaTestPrograms(t),
		replay.NewRecorder(nil), replay.NewReplayExecutor(replay.ExecutorOpts{}), replay.NewShadowEvaluator())
}

// TestMetaSchedulerConfigFromEnv 覆盖默认值/合法值/非法回退等各档配置解析。
func TestMetaSchedulerConfigFromEnv(t *testing.T) {
	cases := []struct {
		name       string
		enabled    string
		interval   string
		minHistory string
		wantEnable bool
		wantIval   time.Duration
		wantMin    int
	}{
		{"all_default", "", "", "", false, 24 * time.Hour, 5},
		{"enabled_true", "true", "", "", true, 24 * time.Hour, 5},
		{"enabled_invalid", "notbool", "", "", false, 24 * time.Hour, 5},
		{"interval_30m", "", "30m", "", false, 30 * time.Minute, 5},
		{"interval_2d", "", "2d", "", false, 48 * time.Hour, 5},
		{"interval_invalid", "", "garbage", "", false, 24 * time.Hour, 5},
		{"interval_zero_fallback", "", "0", "", false, 24 * time.Hour, 5},
		{"min_history_ok", "", "", "10", false, 24 * time.Hour, 10},
		{"min_history_negative", "", "", "-3", false, 24 * time.Hour, 5},
		{"min_history_invalid", "", "", "abc", false, 24 * time.Hour, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RSI_META_ENABLED", tc.enabled)
			t.Setenv("RSI_META_INTERVAL", tc.interval)
			t.Setenv("RSI_META_MIN_HISTORY", tc.minHistory)
			cfg := MetaSchedulerConfigFromEnv()
			if cfg.Enabled != tc.wantEnable {
				t.Errorf("Enabled=%v，want %v", cfg.Enabled, tc.wantEnable)
			}
			if cfg.Interval != tc.wantIval {
				t.Errorf("Interval=%s，want %s", cfg.Interval, tc.wantIval)
			}
			if cfg.MinHistory != tc.wantMin {
				t.Errorf("MinHistory=%d，want %d", cfg.MinHistory, tc.wantMin)
			}
		})
	}
}

// TestMetaSchedulerRunOnceConcurrentGuard 验证「上一轮未结束时第二次调用快速失败」。
func TestMetaSchedulerRunOnceConcurrentGuard(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]interface{}{"content": promptImprovementJSON}},
			},
		})
	}))
	t.Cleanup(srv.Close)

	svc := newSchedulerTestService(t, newGatewayResolver(srv.URL))
	sched := NewMetaScheduler(svc, MetaSchedulerConfig{Interval: time.Hour, MinHistory: 0})

	done := make(chan struct{})
	go func() {
		_, _ = sched.RunOnce(context.Background())
		close(done)
	}()

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("第一轮未进入 LLM 调用（超时）")
	}

	// 此刻 running=true，第二次调用应立即失败而不是排队/重复跑。
	_, err := sched.RunOnce(context.Background())
	if !errors.Is(err, ErrMetaIterationRunning) {
		close(release)
		t.Fatalf("并发调用应返回 ErrMetaIterationRunning，实际 %v", err)
	}

	close(release)
	<-done
}

// TestMetaSchedulerRunOnceSkipsWhenHistoryInsufficient 验证样本不足时跳过且不算失败。
func TestMetaSchedulerRunOnceSkipsWhenHistoryInsufficient(t *testing.T) {
	// 该 resolver 永不返回：若被调用说明跳过了门禁，测试会超时。
	svc := newSchedulerTestService(t, newGatewayResolver("http://127.0.0.1:1"))
	sched := NewMetaScheduler(svc, MetaSchedulerConfig{Interval: time.Hour, MinHistory: 5})

	res, err := sched.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("样本不足不应返回错误（不算失败），实际 %v", err)
	}
	if res != nil {
		t.Fatalf("样本不足应返回 nil（跳过标记），实际 %+v", res)
	}

	st := sched.Status()
	if st.LastError != "" {
		t.Errorf("跳过不应记录错误，LastError=%q", st.LastError)
	}
	if st.TotalRuns != 1 {
		t.Errorf("跳过应计一次调度轮次，TotalRuns=%d", st.TotalRuns)
	}
	if st.LastRunAt == "" {
		t.Errorf("跳过也应更新 LastRunAt")
	}
}

// TestMetaSchedulerContinuesAfterFailure 验证单轮失败不退出、下一轮仍能成功。
func TestMetaSchedulerContinuesAfterFailure(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]interface{}{"content": promptImprovementJSON}},
			},
		})
	}))
	t.Cleanup(srv.Close)

	svc := newSchedulerTestService(t, newGatewayResolver(srv.URL))
	sched := NewMetaScheduler(svc, MetaSchedulerConfig{Interval: time.Hour, MinHistory: 0})

	// 第一轮：LLM 500 → 失败。
	if _, err := sched.RunOnce(context.Background()); err == nil {
		t.Fatal("第一轮应失败（LLM 500）")
	}
	st := sched.Status()
	if st.LastError == "" {
		t.Errorf("第一轮失败后 LastError 应非空")
	}
	if st.TotalRuns != 1 {
		t.Errorf("TotalRuns 应为 1，实际 %d", st.TotalRuns)
	}

	// 第二轮：LLM 成功 → 调度器继续并成功。
	res, err := sched.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("第二轮应成功，实际 %v", err)
	}
	if res == nil || res.StrategyType != "prompt" {
		t.Fatalf("第二轮应返回 prompt 策略结果，实际 %+v", res)
	}
	st = sched.Status()
	if st.LastError != "" {
		t.Errorf("第二轮成功后 LastError 应清空，实际 %q", st.LastError)
	}
	if st.TotalRuns != 2 {
		t.Errorf("TotalRuns 应为 2，实际 %d", st.TotalRuns)
	}
}

// TestMetaSchedulerStartStopCleanExit 验证后台循环可被 Stop 干净终止。
func TestMetaSchedulerStartStopCleanExit(t *testing.T) {
	svc := newSchedulerTestService(t,
		newGatewayResolver("http://127.0.0.1:1"))
	// MinHistory 设很大：每个 tick 都走「跳过」快路径，避免依赖 LLM。
	sched := NewMetaScheduler(svc, MetaSchedulerConfig{Enabled: true, Interval: 20 * time.Millisecond, MinHistory: 1000})

	sched.Start(context.Background())

	// 等待至少一个 tick 触发。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if sched.Status().TotalRuns >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sched.Status().TotalRuns < 1 {
		t.Fatalf("启动后应至少完成一轮调度")
	}

	stopped := make(chan struct{})
	go func() {
		sched.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop 未在超时内返回（goroutine 未干净退出）")
	}

	if st := sched.Status(); st.NextRunAt != "" {
		t.Errorf("Stop 后 NextRunAt 应清空，实际 %q", st.NextRunAt)
	}
}

// TestMetaIterationPersistAndQuery 验证每轮迭代落库与历史查询（PG 集成，未就绪 skip）。
func TestMetaIterationPersistAndQuery(t *testing.T) {
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]interface{}{"content": promptImprovementJSON}},
			},
		})
	}))
	t.Cleanup(srv.Close)

	persister := NewPersister(repo)
	svc := NewMetaService(persister, newGatewayResolver(srv.URL), meta.NewRegistry(),
		newMetaTestPrograms(t), replay.NewRecorder(nil),
		replay.NewReplayExecutor(replay.ExecutorOpts{}), replay.NewShadowEvaluator())

	// 第一段：手动触发（RunIteration 直接调用 → trigger 默认 manual）。
	res, err := svc.RunIteration(context.Background())
	if err != nil {
		t.Fatalf("RunIteration 失败: %v", err)
	}
	if res.StrategyType != "prompt" {
		t.Fatalf("应产出 prompt 策略，实际 %q", res.StrategyType)
	}

	rows, err := repo.ListMetaIterations(10)
	if err != nil {
		t.Fatalf("ListMetaIterations 失败: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("手动一轮应落库 1 条，实际 %d", len(rows))
	}
	if rows[0].Trigger != "manual" {
		t.Errorf("Trigger 应为 manual，实际 %q", rows[0].Trigger)
	}
	if rows[0].StrategyType != "prompt" {
		t.Errorf("StrategyType 应为 prompt，实际 %q", rows[0].StrategyType)
	}
	if rows[0].Failed {
		t.Errorf("成功一轮不应标记 Failed")
	}
	if rows[0].FinishedAt.Before(rows[0].StartedAt) {
		t.Errorf("FinishedAt 不应早于 StartedAt")
	}

	// 第二段：定时触发（RunOnce + schedule trigger）。
	sched := NewMetaScheduler(svc, MetaSchedulerConfig{Enabled: true, Interval: time.Hour, MinHistory: 0})
	res2, err := sched.RunOnce(WithMetaTrigger(context.Background(), "schedule"))
	if err != nil {
		t.Fatalf("调度器 RunOnce 失败: %v", err)
	}
	if res2 == nil {
		t.Fatalf("调度器 RunOnce 应返回结果")
	}

	rows, err = repo.ListMetaIterations(10)
	if err != nil {
		t.Fatalf("ListMetaIterations 失败: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("两轮应落库 2 条，实际 %d", len(rows))
	}
	var hasSchedule bool
	for i := range rows {
		if rows[i].Trigger == "schedule" {
			hasSchedule = true
		}
	}
	if !hasSchedule {
		t.Errorf("应存在 trigger=schedule 的迭代记录")
	}

	// 最新一条记录可查询。
	latest, err := repo.GetLatestMetaIteration()
	if err != nil {
		t.Fatalf("GetLatestMetaIteration 失败: %v", err)
	}
	if latest == nil {
		t.Fatalf("GetLatestMetaIteration 不应返回 nil")
	}
}

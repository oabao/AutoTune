package controlplane

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"
)

// ErrMetaIterationRunning 表示上一轮 Meta 迭代仍在执行，手动/定时触发被拒绝。
//
// 调度器对「同一时刻只允许一轮」采用快速失败（不排队、不重复跑），
// 避免 LLM 配额被并发请求打爆，也避免多轮回放同时改共享注册表快照。
var ErrMetaIterationRunning = errors.New("上一轮 Meta 迭代仍在执行")

// metaTriggerKey 是存放触发来源的 context key（"schedule"/"manual"）。
type metaTriggerKey struct{}

// WithMetaTrigger 在 ctx 上标记本轮触发来源，供 RunIteration 落库时区分定时/手动。
func WithMetaTrigger(ctx context.Context, trigger string) context.Context {
	if trigger == "" {
		trigger = "manual"
	}
	return context.WithValue(ctx, metaTriggerKey{}, trigger)
}

// metaTriggerFromContext 读取触发来源，未标记时兜底 "manual"。
func metaTriggerFromContext(ctx context.Context) string {
	if ctx == nil {
		return "manual"
	}
	if v, ok := ctx.Value(metaTriggerKey{}).(string); ok && v != "" {
		return v
	}
	return "manual"
}

// MetaSchedulerStatus 是调度器的可观测状态快照（供 API 展示）。
type MetaSchedulerStatus struct {
	Enabled         bool   `json:"enabled"`
	IntervalSeconds int    `json:"interval_seconds"`
	Running         bool   `json:"running"`
	LastRunAt       string `json:"last_run_at"`
	LastError       string `json:"last_error"`
	TotalRuns       int    `json:"total_runs"`
	NextRunAt       string `json:"next_run_at"`
}

// MetaScheduler 定期自动执行 Meta 优化迭代（把「人工点按钮」升级为「定期自己跑、自己晋级」）。
//
// 并发模型：
//   - Start 起一个后台 loop（ticker 驱动），Stop 用 cancel + WaitGroup 干净退出；
//   - RunOnce 用 running 标志做「单轮互斥」：上一轮未结束时第二次调用快速失败（不排队）；
//   - 每轮结束（成功/失败/跳过）都更新 lastRun/lastErr/runs，供 Status 观测；
//   - 单轮失败不退出调度器：记日志后继续下一轮（除非 ctx 被取消）。
type MetaScheduler struct {
	svc *MetaService
	cfg MetaSchedulerConfig

	mu      sync.Mutex
	running bool
	lastRun time.Time
	lastErr error
	runs    int
	nextRun time.Time
	started bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

// NewMetaScheduler 创建调度器，非法配置回退为默认值（Interval<=0→24h，MinHistory<0→0）。
func NewMetaScheduler(svc *MetaService, cfg MetaSchedulerConfig) *MetaScheduler {
	if cfg.Interval <= 0 {
		cfg.Interval = defaultMetaInterval
	}
	if cfg.MinHistory < 0 {
		cfg.MinHistory = 0
	}
	return &MetaScheduler{svc: svc, cfg: cfg}
}

// Start 启动后台循环（非阻塞，ctx 取消时退出）。
//
// 重复调用安全：已启动时直接返回，不会起第二个 goroutine。
// 首轮在第一个 interval 之后触发（不立即跑），避免进程刚启动 DB/LLM 尚未就绪就开跑。
func (s *MetaScheduler) Start(ctx context.Context) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.started = true
	s.cancel = cancel
	s.nextRun = time.Now().UTC().Add(s.cfg.Interval)
	s.mu.Unlock()

	s.wg.Add(1)
	go s.loop(runCtx)
}

// loop 是后台驱动循环：每个 tick 触发一轮，失败仅记日志继续下一轮。
func (s *MetaScheduler) loop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			s.nextRun = time.Now().UTC().Add(s.cfg.Interval)
			s.mu.Unlock()
			if _, err := s.RunOnce(WithMetaTrigger(ctx, "schedule")); err != nil {
				log.Printf("Meta 自动进化本轮失败（调度器继续下一轮）: %v", err)
			}
		}
	}
}

// Stop 停止后台循环并等待当前轮结束（可重复调用）。
func (s *MetaScheduler) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	cancel := s.cancel
	s.started = false
	s.cancel = nil
	s.nextRun = time.Time{}
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

// RunOnce 手动触发一次迭代（供 API 与测试用），内部有并发保护。
//
// 返回值语义：
//   - 正常完成：返回结果 + nil；
//   - 上一轮仍在执行：返回 nil + ErrMetaIterationRunning（快速失败，不排队）；
//   - 历史任务不足 MinHistory：返回 nil + nil（跳过标记，不算失败）；
//   - 执行出错：返回 nil + error（lastErr 记录该错误，调度器继续）。
func (s *MetaScheduler) RunOnce(ctx context.Context) (*MetaIterationResult, error) {
	if s == nil || s.svc == nil {
		return nil, errors.New("Meta 调度器未装配 MetaService")
	}

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil, ErrMetaIterationRunning
	}
	s.running = true
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	// 样本门禁：历史任务不足直接跳过，不消耗 LLM 配额（不算失败）。
	count, err := s.svc.HistoryCount()
	if err != nil {
		s.recordFinish(err, false)
		return nil, err
	}
	if count < s.cfg.MinHistory {
		log.Printf("Meta 自动进化跳过本轮：历史任务数 %d 少于最少要求 %d（不视为失败）", count, s.cfg.MinHistory)
		s.recordFinish(nil, true)
		return nil, nil
	}

	res, runErr := s.svc.RunIteration(ctx)
	s.recordFinish(runErr, false)
	if runErr != nil {
		return nil, runErr
	}
	return res, nil
}

// recordFinish 更新一轮结束后的可观测状态（成功/失败/跳过都调用）。
//
// skipped=true 表示样本不足跳过：仍计一次调度轮次，但不记录错误（不算失败）。
func (s *MetaScheduler) recordFinish(err error, skipped bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastRun = time.Now().UTC()
	s.runs++
	if skipped {
		s.lastErr = nil
		return
	}
	s.lastErr = err
}

// Status 返回当前状态（供 API 展示）。
func (s *MetaScheduler) Status() MetaSchedulerStatus {
	if s == nil {
		return MetaSchedulerStatus{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := MetaSchedulerStatus{
		Enabled:         s.cfg.Enabled,
		IntervalSeconds: int(s.cfg.Interval / time.Second),
		Running:         s.running,
		TotalRuns:       s.runs,
	}
	if !s.lastRun.IsZero() {
		st.LastRunAt = s.lastRun.Format(time.RFC3339)
	}
	if s.lastErr != nil {
		st.LastError = s.lastErr.Error()
	}
	if s.started && !s.nextRun.IsZero() {
		st.NextRunAt = s.nextRun.Format(time.RFC3339)
	}
	return st
}

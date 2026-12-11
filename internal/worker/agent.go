// rsi-worker 主循环：注册 -> 心跳 loop -> claim loop -> 执行 -> 回传结果。
package worker

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"time"

	"rsi-platform/internal/adapter"
)

// AgentConfig 是 worker Agent 的配置。
type AgentConfig struct {
	ServerURL         string
	WorkerID          string
	Token             string
	Resources         Resources
	Capabilities      []string
	Labels            map[string]string
	HeartbeatInterval time.Duration
	PollInterval      time.Duration
	ResolveAdapter    func(adapterID string) (adapter.Adapter, error)
}

// Agent 是 rsi-worker 进程的主循环封装。
type Agent struct {
	cfg    AgentConfig
	client *Client
	exec   *Executor
}

// NewAgent 创建 Agent，并补齐默认值（心跳 10s、轮询 2s、资源 runtime.NumCPU() 兜底）。
func NewAgent(cfg AgentConfig) *Agent {
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 10 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.Resources.CPUTotal <= 0 {
		n := runtime.NumCPU()
		cfg.Resources.CPUTotal = n
		cfg.Resources.CPUAvailable = n
	}
	if cfg.Resources.MemoryTotalMB <= 0 {
		cfg.Resources.MemoryTotalMB = 8192
		cfg.Resources.MemoryAvailableMB = 8192
	}
	return &Agent{
		cfg:    cfg,
		client: NewClient(cfg.ServerURL, cfg.Token),
		exec:   NewExecutor(cfg.ResolveAdapter),
	}
}

// Run 执行 worker 主循环，直到 ctx 取消（返回 ctx.Err()）或注册失败（返回 error）。
func (a *Agent) Run(ctx context.Context) error {
	reg, err := a.client.Register(RegisterRequest{
		WorkerID:      a.cfg.WorkerID,
		WorkerVersion: CurrentWorkerVersion,
		Resources:     a.cfg.Resources,
		Capabilities:  ExecutorCapabilities(a.cfg.Capabilities...),
		Labels:        a.cfg.Labels,
	})
	if err != nil {
		return fmt.Errorf("注册失败: %w", err)
	}
	log.Printf("[worker %s] 注册成功，lease_ttl=%ds", a.cfg.WorkerID, reg.LeaseTTLSeconds)

	// 心跳 goroutine：周期心跳，服务端顺带续租活跃 lease。
	go a.heartbeatLoop(ctx)

	// claim 主循环。
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		resp, err := a.client.Claim(a.cfg.WorkerID)
		if err != nil {
			log.Printf("[worker %s] claim 失败: %v", a.cfg.WorkerID, err)
			if !sleepCtx(ctx, a.cfg.PollInterval) {
				return ctx.Err()
			}
			continue
		}
		if !resp.Assigned || resp.Spec == nil {
			if !sleepCtx(ctx, a.cfg.PollInterval) {
				return ctx.Err()
			}
			continue
		}
		a.executeAndReport(resp.Spec, resp.Lease)
	}
}

// heartbeatLoop 周期发送心跳；ctx 取消后退出。心跳失败仅记录日志，不中断主循环。
func (a *Agent) heartbeatLoop(ctx context.Context) {
	t := time.NewTicker(a.cfg.HeartbeatInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			res := a.cfg.Resources
			if _, err := a.client.Heartbeat(a.cfg.WorkerID, &res); err != nil {
				log.Printf("[worker %s] 心跳失败: %v", a.cfg.WorkerID, err)
			}
		}
	}
}

// buildResultReport 把一次执行的结果组装成回传报告。
//
// 抽成独立函数（而不是留在 executeAndReport 里）是为了让它可测：
// executeAndReport 直接依赖 *Client 发 HTTP，测试要起服务端；
// 而「回滚事实到底有没有填进报告」这个最关键的点，不该被网络细节挡住。
//
// 必须用 Execute 的结果而不是 Run 的（backlog B5）：
// Run 明确丢弃回滚事实，而这里是**生产链路唯一的执行入口**。
// 早先用 Run 意味着回滚失败在生产上根本传不回控制面 ——
// 控制面看到的只有一份看起来正常的指标。
func buildResultReport(workerID string, spec *JobSpec, lease *Lease, result ExecuteResult) ResultReport {
	rep := ResultReport{
		WorkerID:       workerID,
		JobID:          spec.JobID,
		Attempt:        spec.Attempt,
		IdempotencyKey: spec.IdempotencyKey,
		Rollback:       result.Rollback,
		Rejection:      result.Rejection,
	}
	if lease != nil {
		rep.LeaseID = lease.LeaseID
	}
	if err := result.Err(); err != nil {
		// ★ N36 P2：人读原文与结构化事实**并行**回传。
		// 只填 Error 等于让错误链上的 adapter.SkipCauser / warmup.Coder 在进程边界上
		// 蒸发（那正是「远端 panic 判成未归因」的根因）。
		rep.Error = err.Error()
		rep.Facts = result.Failure
	} else {
		rep.Result = result.Benchmark
	}
	return rep
}

// executeAndReport 执行一个已认领的 JobSpec 并回传结果（成功/失败都回传）。
func (a *Agent) executeAndReport(spec *JobSpec, lease *Lease) {
	result := a.exec.Execute(*spec)
	rep := buildResultReport(a.cfg.WorkerID, spec, lease, result)

	ack, rerr := a.client.ReportResult(a.cfg.WorkerID, rep)
	if rerr != nil {
		log.Printf("[worker %s] 回传结果失败 job=%s: %v", a.cfg.WorkerID, spec.JobID, rerr)
		return
	}
	switch {
	case ack.StaleLease:
		log.Printf("[worker %s] 结果被拒（lease 已过期/已接管）job=%s", a.cfg.WorkerID, spec.JobID)
	case ack.Duplicate:
		log.Printf("[worker %s] 结果重复回传 job=%s", a.cfg.WorkerID, spec.JobID)
	default:
		log.Printf("[worker %s] 任务完成 job=%s", a.cfg.WorkerID, spec.JobID)
	}
}

// sleepCtx 在 ctx 可取消的前提下休眠；ctx 被取消时返回 false。
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

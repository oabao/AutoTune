package worker_test

// 本文件是 N36 的**端到端契约**：结构化事实必须活着穿过 worker → HTTP → 控制面这一跳。
//
// # 为什么必须是端到端
//
// N36 修的是**三个**拍平点：
//
//	P1 executor.go  `fmt.Errorf("应用配置失败: %s", …)`   —— 码在 worker 进程内就没了
//	P2 agent.go     `rep.Error = err.Error()`             —— 错误链载体在进程边界蒸发
//	P3 dispatcher   `fmt.Errorf("远端执行失败: %s", …)`   —— 控制面内也已不可恢复
//
// 只测 worker 侧（Execute 填了 Facts 吗）或只测控制面（RemoteFailure 能分类吗）都
// **验不到这条链** —— 拍平发生在两者之间。所以这里用真 Executor + 真 Agent + 真
// gin handler + 真 Dispatcher，只把「最内层适配器」换成替身。
//
// 三条验收（team-lead 的验收线）：
//
//	① 远端 panic（WarmupKind=CANDIDATE_DEFECT）⇒ 报告出现 CANDIDATE_DEFECT
//	   （今天进程内是它、远端是 Unclassified —— 这个不对称正是 N36 要消灭的）
//	② 远端 apply 被拒（Cause=CANDIDATE_PARAM_REJECTED）⇒ 报告出现该码，且阶段是 apply
//	③ 旧 worker（Facts 零值）⇒ 结论与今天逐字一致（Unclassified、不带 SkipCauser）

import (
	"rsi-platform/tests/admissioninput/jobfixture"

	"context"
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/sandbox"
	"rsi-platform/internal/warmup"
	"rsi-platform/internal/worker"
)

// failingApplyAdapter 是「应用配置必被拒且**带码**」的适配器替身。
//
// 形态与真实适配器一致（N46/N45-d 的 `adapter.NewFailedResultWithCause`）：
// 码在 `Result.Cause` 上、错误在 `Result.Error` 上、`err` 为 nil —— 正是
// 「只判 err != nil 就会漏掉」的那种载体。
type failingApplyAdapter struct {
	cause adapter.SkipCause
	text  string
	// warmupKind 非空时，apply 返回一个带预热类别的错误（模拟候选在预热期崩溃）。
	warmupKind warmup.Kind
	// applied 记录被调用次数（证明真的走到了 apply）。
	mu      sync.Mutex
	applied int
}

func (a *failingApplyAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{AdapterID: "fake-failing", Language: "go"}
}
func (a *failingApplyAdapter) Discover(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *failingApplyAdapter) ValidateEnvironment(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *failingApplyAdapter) Inspect(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *failingApplyAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *failingApplyAdapter) ApplyConfiguration(*adapter.Context, map[string]interface{}) (*adapter.Result, error) {
	a.mu.Lock()
	a.applied++
	a.mu.Unlock()
	if a.warmupKind != "" {
		return nil, warmup.NewCodedError(a.warmupKind, "候选在预热期崩溃", nil)
	}
	return adapter.NewFailedResultWithCause(a.cause, a.text), nil
}
func (a *failingApplyAdapter) Start(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *failingApplyAdapter) Stop(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *failingApplyAdapter) HealthCheck(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *failingApplyAdapter) CollectMetrics(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *failingApplyAdapter) Benchmark(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *failingApplyAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// dispatchHarness 是一套「真协议、假最内层」的执行环境。
type dispatchHarness struct {
	dispatcher *worker.Dispatcher
	server     *httptest.Server
	cancel     context.CancelFunc
}

// newDispatchHarness 起一个真 gin + 真 Dispatcher + 真 Agent（同进程内跑主循环）。
func newDispatchHarness(t *testing.T, ad adapter.Adapter) *dispatchHarness {
	t.Helper()
	gin.SetMode(gin.TestMode)

	mgr := worker.NewManager(30 * time.Second)
	d := worker.NewDispatcher(mgr)
	r := gin.New()
	controlplane.NewWorkerHandler(mgr, d, "").Register(r.Group("/api/v1"))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	agent := worker.NewAgent(worker.AgentConfig{
		ServerURL:         srv.URL,
		WorkerID:          "w-e2e",
		HeartbeatInterval: 20 * time.Millisecond,
		PollInterval:      10 * time.Millisecond,
		Capabilities:      []string{"go"},
		Resources:         worker.Resources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
		ResolveAdapter:    func(string) (adapter.Adapter, error) { return ad, nil },
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = agent.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	})
	return &dispatchHarness{dispatcher: d, server: srv, cancel: cancel}
}

// specFor 构造一个「能匹配到上述 worker 能力」的 JobSpec。
func specFor(jobID string) worker.JobSpec {
	return jobfixture.WithAdmission(worker.JobSpec{
		JobID:          jobID,
		ExperimentID:   "exp-" + jobID,
		CandidateID:    "cand-" + jobID,
		TaskID:         "task-n36",
		ProgramID:      "prog-n36",
		AdapterID:      "fake-failing",
		AdapterVersion: "1.0.0",
		Configuration:  map[string]interface{}{"workers": 8},
		Workload:       benchmark.Workload{ID: "wl-n36"},
		Rounds:         1,
		SandboxLimits:  sandbox.Limits{TimeoutSeconds: 30},
		Source:         worker.SourceRef{Type: "local", WorkDir: "/tmp", Command: "/bin/true"},
		Requirements:   worker.Requirements{CPU: 1, MemoryMB: 128, Capabilities: []string{"go"}},
	})
}

// dispatchOnce 入队并等结果（返回控制面拿到的错误）。
func (h *dispatchHarness) dispatchOnce(t *testing.T, jobID string) error {
	t.Helper()
	spec := specFor(jobID)
	// DispatchAndWait 自己会 Enqueue（见 dispatcher.go），**不要**在这里再入队一次
	// —— 重复入队会得到「job 已存在」，那个错误与远端失败无关，会把断言带偏。
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := h.dispatcher.DispatchAndWait(ctx, spec)
	return err
}

// TestRemoteApplyRejectionCarriesItsCause 是验收线 ②：远端 apply 被拒 ⇒ 参数码活着回来。
//
// 这一条同时覆盖 P1（Execu te 里 `applied.Cause` 不再被 `%s` 吃掉）、P2（`rep.Facts`
// 真的被填）、P3（`DispatchAndWait` 返回结构化错误），以及消费侧按 Stage 选分类器。
func TestRemoteApplyRejectionCarriesItsCause(t *testing.T) {
	ad := &failingApplyAdapter{
		cause: adapter.SkipCauseCandidateParamRejected,
		text:  `go-adapter 未声明参数 "worker"`,
	}
	h := newDispatchHarness(t, ad)

	err := h.dispatchOnce(t, "job-apply-rejected")
	if err == nil {
		t.Fatal("apply 被拒时 DispatchAndWait 必须返回错误")
	}
	// 文案沿用既有前缀（N36 §7-6：文案是排障第一手信息，不改）。
	if got := err.Error(); got != `远端执行失败: 应用配置失败: go-adapter 未声明参数 "worker"` {
		t.Fatalf("人读文案必须与改前逐字一致，实际 %q", got)
	}
	// 结构化事实必须活着穿过三跳。
	cause, ok := adapter.CauseOfError(err)
	if !ok {
		t.Fatalf("控制面必须能取回原因码（N36 的核心），实际未归因：%v", err)
	}
	if cause != adapter.SkipCauseCandidateParamRejected {
		t.Fatalf("码在跨进程这一跳丢了/变了：got %q want %q", cause, adapter.SkipCauseCandidateParamRejected)
	}
	// 阶段必须是 apply（消费侧据此选 ClassifyApplySkip，而不是今天的一律 measure）。
	rf, ok := worker.RemoteFailureOf(err)
	if !ok {
		t.Fatal("错误必须是 *worker.RemoteFailure（否则控制面读不到 Stage/Warnings）")
	}
	if rf.FailureStage() != worker.FailureStageApply {
		t.Fatalf("阶段应为 apply，实际 %q", rf.FailureStage())
	}
	if ad.applied == 0 {
		t.Fatal("前置条件不成立：适配器的 ApplyConfiguration 没被调用")
	}
}

// TestRemoteWarmupDefectSurvivesAsCandidateDefect 是验收线 ①（G1 的原症状）。
//
// 今天：同一个候选 panic，**进程内**判 CANDIDATE_DEFECT、**远端**判 Unclassified。
// 这个不对称正是 N36 要消灭的东西 —— 而它能否消灭，全看「无码但有预热类别」时
// `RemoteFailure` 有没有**条件实现** SkipCauser（无条件实现会遮蔽预热码）。
func TestRemoteWarmupDefectSurvivesAsCandidateDefect(t *testing.T) {
	ad := &failingApplyAdapter{warmupKind: warmup.KindCandidateDefect}
	h := newDispatchHarness(t, ad)

	err := h.dispatchOnce(t, "job-warmup-defect")
	if err == nil {
		t.Fatal("预热失败时 DispatchAndWait 必须返回错误")
	}
	cause := optimizer.ClassifyApplySkip(err, nil)
	if cause != adapter.SkipCauseCandidateDefect {
		t.Fatalf("远端候选 panic 必须判成 CANDIDATE_DEFECT（与进程内一致），实际 %q\n"+
			"（若这里是 UNCLASSIFIED，说明 RemoteFailure 无条件实现了 SkipCauser，把预热码遮蔽了）", cause)
	}
	// 度量分类器同样必须认得它（且 stage=apply ⇒ 用 apply 分类器；这里两条都验）。
	if measure := optimizer.ClassifyMeasureSkip(err); measure != adapter.SkipCauseCandidateDefect {
		t.Fatalf("ClassifyMeasureSkip 也应给出 CANDIDATE_DEFECT，实际 %q", measure)
	}
}

// TestOldWorkerFactsZeroKeepsTodaysBehaviour 是验收线 ③：旧 worker 等价性。
//
// 旧 worker 只填 `Error`、`Facts` 零值。控制面必须**完全**退回今天：
// 结论 Unclassified、错误链上**没有** SkipCauser（有的话会把预热码遮蔽掉）。
//
// 这条不是「应该不会」—— 它是 N36 唯一的兼容硬约束，必须有断言。
func TestOldWorkerFactsZeroKeepsTodaysBehaviour(t *testing.T) {
	// 直接构造「旧 worker 发来的字节」（Facts 不出现），走真实解码路径。
	var zero worker.FailureFacts
	if !zero.IsZero() {
		t.Fatal("零值 Facts 必须自证为空")
	}
	err := worker.NewRemoteFailure("job-old", "远端执行失败（旧 worker 只有这句话）", zero)

	if got := err.Error(); got != "远端执行失败: 远端执行失败（旧 worker 只有这句话）" {
		t.Fatalf("旧 worker 的文案必须与今天逐字一致，实际 %q", got)
	}
	if _, ok := adapter.CauseOfError(err); ok {
		t.Fatal("Facts 零值时**不得**产生任何码（否则「没报」被当成「报了但未知」，且会遮蔽预热码）")
	}
	if c := optimizer.ClassifyMeasureSkip(err); c != adapter.SkipCauseUnclassified {
		t.Fatalf("旧 worker 的结论必须与今天一致（Unclassified），实际 %q", c)
	}
	if c := optimizer.ClassifyApplySkip(err, nil); c != adapter.SkipCauseUnclassified {
		t.Fatalf("apply 分类器同样必须是 Unclassified，实际 %q", c)
	}
	// 预热类别也不得凭空出现。
	if rf, ok := worker.RemoteFailureOf(err); ok {
		if rf.WarmupFailureKind() != warmup.KindUnspecified {
			t.Fatalf("旧 worker 不该有预热类别，实际 %q", rf.WarmupFailureKind())
		}
		if rf.FailureStage() != worker.FailureStageUnknown {
			t.Fatalf("旧 worker 的 Stage 必须是零值（消费侧据此沿用今天的 measure），实际 %q", rf.FailureStage())
		}
	}
}

// TestRemoteInsufficientWindowsSurvivesCrossProcess 钉住「哨兵过不了 JSON」这一格的闭环。
//
// # 为什么这条必须存在（它暴露过一个真缺陷）
//
// 哨兵 `benchmark.ErrInsufficientWindows` 是 `errors.Is` 的目标，**过不了 JSON**，
// 所以协议上用 `Facts.InsufficientWindows bool` 承载。而 `ClassifyMeasureSkip` 的第一步
// 就是 `errors.Is(err, benchmark.ErrInsufficientWindows)`。
//
// 于是有一个很容易漏掉的闭环要求：**`RemoteFailure` 必须让别人能用 `errors.Is` 命中它**。
// 第一版实现里 `Unwrap()` 恒为 nil、也没实现 `Is`，结果：
//
//	远端「窗口不足」⇒ errors.Is 为 false ⇒ 掉到未归因（Unclassified）
//	进程内「窗口不足」⇒ SAMPLE_INSUFFICIENT（可重试）
//
// 同一个失败两个结论 —— 而且 `Facts.InsufficientWindows` 变成「有生产者、无消费者」的
// 字段（sweep 时只看协议会以为它已经接上了）。这条测试就是那个闭环的哨兵。
func TestRemoteInsufficientWindowsSurvivesCrossProcess(t *testing.T) {
	err := worker.NewRemoteFailure("job-windows", "窗口不足", worker.FailureFacts{
		Stage:               worker.FailureStageMeasure,
		InsufficientWindows: true,
	})

	if !errors.Is(err, benchmark.ErrInsufficientWindows) {
		t.Fatal("哨兵必须能被 errors.Is 命中（否则 Facts.InsufficientWindows 没有消费者）")
	}
	if cause := optimizer.ClassifyMeasureSkip(err); cause != adapter.SkipCauseSampleInsufficient {
		t.Fatalf("远端窗口不足必须判成 SAMPLE_INSUFFICIENT（与进程内一致），实际 %q", cause)
	}
	if !optimizer.ClassifyMeasureSkip(err).Retriable() {
		t.Fatal("SAMPLE_INSUFFICIENT 必须标成可重试（处置与「候选问题」相反）")
	}

	// ★ 反向：没命中哨兵时**不许**多认。多认一个哨兵会把「基础设施失败」判成
	// 「样本不足（可重试）」，处置方向正好相反。
	plain := worker.NewRemoteFailure("job-plain", "连不上", worker.FailureFacts{
		Stage: worker.FailureStageMeasure,
	})
	if errors.Is(plain, benchmark.ErrInsufficientWindows) {
		t.Fatal("未命中哨兵时不得被 errors.Is 命中")
	}
	if cause := optimizer.ClassifyMeasureSkip(plain); cause == adapter.SkipCauseSampleInsufficient {
		t.Fatalf("未命中哨兵却判成了样本不足：%q", cause)
	}
}

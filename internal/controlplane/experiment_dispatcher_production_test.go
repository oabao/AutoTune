package controlplane

import (
	"context"
	"errors"
	"testing"
	"time"

	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/experiment"
	"rsi-platform/internal/worker"
)

// fakeBackend 记录派发出去的真实 spec，并可注入结果。
type fakeBackend struct {
	got      []worker.JobSpec
	result   *benchmark.BenchmarkResult
	err      error
}

func (f *fakeBackend) DispatchAndWait(ctx context.Context, spec worker.JobSpec) (*benchmark.BenchmarkResult, error) {
	f.got = append(f.got, spec)
	return f.result, f.err
}

// fixedSpecSource 返回固定 spec（记录收到的请求）。
type fixedSpecSource struct {
	spec worker.JobSpec
	got  []ExperimentRequest
	err  error
}

func (s *fixedSpecSource) BuildJobSpec(req ExperimentRequest) (worker.JobSpec, error) {
	s.got = append(s.got, req)
	if s.err != nil {
		return worker.JobSpec{}, s.err
	}
	out := s.spec
	return out, nil
}

// TestDispatchTranslatesRequestToJobSpec 验证 ① 转换。
//
// 断言的是**真实字段**而不是「被调用过」：
// 若实现只是把 req 原样丢掉、spec 用零值派发，
// 断言 spec 的 ProgramID/AdapterID 就会红。
func TestDispatchTranslatesRequestToJobSpec(t *testing.T) {
	be := &fakeBackend{result: &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted}}
	src := &fixedSpecSource{spec: worker.JobSpec{
		ProgramID: "go-demo", AdapterID: "go-adapter", Rounds: 3,
		Source: worker.SourceRef{WorkDir: "/ws/c1", Command: "/ws/c1/bin/go-demo"},
	}}
	d := NewWorkerExperimentDispatcher(be, src)

	_, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
		WorkspaceRoot: "/ws/c1",
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(be.got) != 1 {
		t.Fatalf("应派发 1 次，实际 %d", len(be.got))
	}
	got := be.got[0]
	// 补全器给的平台配置必须保留
	if got.ProgramID != "go-demo" || got.AdapterID != "go-adapter" || got.Rounds != 3 {
		t.Fatalf("平台配置丢失: %+v", got)
	}
	if got.Source.Command != "/ws/c1/bin/go-demo" {
		t.Fatalf("可执行入口丢失: %+v", got.Source)
	}
	// 请求里的 ID 必须覆盖（权威在请求侧）
	if got.ExperimentID != "e1" || got.CandidateID != "c1" {
		t.Fatalf("实验/候选 ID 未以请求为准: exp=%q cand=%q", got.ExperimentID, got.CandidateID)
	}
}

// TestDispatchPropagatesSpecBuildError 验证补全失败时不派发。
func TestDispatchPropagatesSpecBuildError(t *testing.T) {
	be := &fakeBackend{}
	src := &fixedSpecSource{err: errors.New("找不到程序 go-demo 的适配器")}
	d := NewWorkerExperimentDispatcher(be, src)

	_, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateHash: "h", ContractHash: "k",
		EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("补全失败必须返回错误")
	}
	if len(be.got) != 0 {
		t.Fatal("补全失败却仍派发了任务")
	}
}

// TestDispatchExecutionFailureIsFactNotError 是这条链上最容易做错的一处。
//
// 执行失败（候选跑崩）是**事实**，不是派发错误。
// 若这里返回 error，③ 会把「候选跑失败」当成「派发环节出错」，
// 进而重试派发 —— 那个候选被跑第二次，预算白扣。
func TestDispatchExecutionFailureIsFactNotError(t *testing.T) {
	be := &fakeBackend{err: errors.New("目标程序退出码 1")}
	src := &fixedSpecSource{spec: worker.JobSpec{ProgramID: "p", AdapterID: "a"}}
	d := NewWorkerExperimentDispatcher(be, src)

	if _, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateHash: "h", ContractHash: "k",
		EnvFingerprint: "env", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("执行失败不应变成派发错误（会把预算扣在重派上）: %v", err)
	}
}

// TestGetResultCarriesStageAndFacts 验证 ③ 转换 —— N18 投影的输入来源。
//
// 若不填 Stage/Facts，GetResult 的投影会判 NO_METRICS，
// 「生产实现」就只是把请求转成 JobSpec 再丢掉结果。
func TestGetResultCarriesStageAndFacts(t *testing.T) {
	be := &fakeBackend{}
	d := NewWorkerExperimentDispatcher(be, &fixedSpecSource{})

	d.RecordFacts(
		experiment.ExperimentCompleted,
		SuccessFacts{HasMetrics: true, CorrectnessPassed: true,
			RollbackSucceeded: true, RollbackVerified: true},
		worker.RollbackStatus{Attempted: true, Succeeded: true},
	)

	got, err := d.GetResult(context.Background(), "e1")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if got.Stage != experiment.ExperimentCompleted {
		t.Fatalf("Stage 未透传: %q", got.Stage)
	}
	if !got.Facts.HasMetrics || !got.Facts.RollbackVerified {
		t.Fatalf("Facts 未透传: %+v", got.Facts)
	}
}

// TestFactsFromExecutionIsConservative 验证事实翻译是保守的。
//
// 「证据缺失时不做判定」：拿不到的项必须是 false，不能默认成功。
func TestFactsFromExecutionIsConservative(t *testing.T) {
	// 全部缺失
	f := FactsFromExecution(nil, false, worker.RollbackStatus{}, false)
	if f.HasMetrics || f.CorrectnessPassed || f.RollbackSucceeded || f.RollbackVerified {
		t.Fatalf("全部缺失时不应有任何一项为 true: %+v", f)
	}

	// 对照组：全部齐备
	f = FactsFromExecution(
		map[string]float64{"latency": 1}, true,
		worker.RollbackStatus{Attempted: true, Succeeded: true}, true,
	)
	if !f.HasMetrics || !f.CorrectnessPassed || !f.RollbackSucceeded || !f.RollbackVerified {
		t.Fatalf("齐备时应全 true: %+v", f)
	}

	// 回滚「尝试了但 Succeeded 为假」必须判失败 ——
	// 用**矛盾组合** {Attempted:true, Succeeded:false} 才是这一条的正例。
	//
	// （「没尝试」的语义已移到 TestFactsDistinguishNoCapabilityFromNotExecuted：
	// 那需要能力声明才能判定，不能只看 RollbackStatus。）
	f = FactsFromExecution(
		map[string]float64{"l": 1}, true,
		worker.RollbackStatus{Attempted: true, Succeeded: false}, false,
	)
	if f.RollbackSucceeded {
		t.Fatal("尝试回滚但失败，却被判为成功")
	}
}

// TestCancelReturnsExplicitError 验证不支持取消时明确报错。
//
// 返回 nil 会让 ③ 以为实验已停，而它还在烧机器。
func TestCancelReturnsExplicitError(t *testing.T) {
	d := NewWorkerExperimentDispatcher(&fakeBackend{}, &fixedSpecSource{})
	if err := d.Cancel(context.Background(), "e1"); err == nil {
		t.Fatal("不支持取消却返回成功：实验还在跑而被当成已停")
	}
}

// TestDispatchRequiresDeadlineAwareness 保证 Dispatch 不会永久阻塞。
//
// 真实后端在这里是同步等待，所以 ctx 必须生效。
func TestDispatchHonoursContextCancellation(t *testing.T) {
	// 用一个会阻塞到 ctx 取消的后端
	be := &blockingBackend{}
	d := NewWorkerExperimentDispatcher(be, &fixedSpecSource{spec: worker.JobSpec{}})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := d.Dispatch(ctx, ExperimentRequest{
		ExperimentID: "e1", CandidateHash: "h", ContractHash: "k",
		EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("ctx 超时却无错误：Dispatch 会永久阻塞")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("ctx 取消未生效：Dispatch 阻塞超过预期")
	}
}

// blockingBackend 阻塞到 ctx 取消。
type blockingBackend struct{}

func (b *blockingBackend) DispatchAndWait(ctx context.Context, spec worker.JobSpec) (*benchmark.BenchmarkResult, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// TestContextCancelVsExecutionFailure 锁定两类错误的**相反**处置。
//
// 这是同一段代码里最容易做错的一处：
//
//	ctx 取消/超时  ⇒ 必须返回 error（否则调用方以为发出了，实际没跑完）
//	执行失败       ⇒ 必须不返回 error（否则候选被重派，预算白扣）
//
// 两条测试必须成对存在：只有一条时，把整段错误处理删掉也能让那一条过。
func TestContextCancelVsExecutionFailure(t *testing.T) {
	req := ExperimentRequest{
		ExperimentID: "e1", CandidateHash: "h", ContractHash: "k",
		EnvFingerprint: "env", DatasetVersion: "d",
	}
	src := &fixedSpecSource{spec: worker.JobSpec{}}

	t.Run("ctx取消必须报错", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // 立即取消
		d := NewWorkerExperimentDispatcher(&blockingBackend{}, src)
		if _, err := d.Dispatch(ctx, req); err == nil {
			t.Fatal("ctx 已取消却返回成功：调用方会以为实验在跑")
		}
	})

	t.Run("执行失败不得报错", func(t *testing.T) {
		d := NewWorkerExperimentDispatcher(&fakeBackend{err: errors.New("退出码 1")}, src)
		if _, err := d.Dispatch(context.Background(), req); err != nil {
			t.Fatalf("执行失败被当成派发错误（会导致重派白扣预算）: %v", err)
		}
		// 且失败事实要能被 GetResult 取到
		got, _ := d.GetResult(context.Background(), "e1")
		if got.Stage != experiment.ExperimentFailed {
			t.Fatalf("执行失败后 Stage = %q，期望 FAILED", got.Stage)
		}
	})
}

// TestEndToEndRequestToProjectedState 是 N21 的**端到端**验证。
//
// 走完整条链：
//
//	ExperimentRequest
//	  → JobSpecSource.BuildJobSpec
//	  → WorkerDispatcherBackend.DispatchAndWait
//	  → RecordFacts（事实翻译）
//	  → ExperimentService.GetResult
//	  → ProjectWithFacts 投影
//
// 断言最终拿到的是 **FAILED + ROLLBACK_FAILED**，而不是
// RUNNING/UNKNOWN。这条链上任一环断开，测试都会红：
//
//	· 不转换 spec     ⇒ 后端收到的 spec 是零值，断言 ProgramID 红
//	· 不传 Stage      ⇒ 投影落到 inferStateForEmpty，得到 RUNNING
//	· 不填 Facts      ⇒ 投影判 NO_METRICS，而非 ROLLBACK_FAILED
func TestEndToEndRequestToProjectedState(t *testing.T) {
	be := &fakeBackend{result: &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted}}
	src := &fixedSpecSource{spec: worker.JobSpec{
		ProgramID: "go-demo", AdapterID: "go-adapter", Rounds: 3,
		Source: worker.SourceRef{WorkDir: "/ws/c1", Command: "/ws/c1/bin/go-demo"},
	}}
	prod := NewWorkerExperimentDispatcher(be, src)
	svc := NewExperimentService(prod)

	req := ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
		WorkspaceRoot: "/ws/c1",
	}
	if _, err := svc.Dispatch(context.Background(), req); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	// 模拟 Worker 侧事实回灌：跑完了，但回滚失败
	prod.RecordFacts(
		experiment.ExperimentCompleted,
		FactsFromExecution(
			map[string]float64{"latency": 12},
			true,
			worker.RollbackStatus{Attempted: true, Succeeded: false, Err: errors.New("磁盘只读")},
			false,
		),
		worker.RollbackStatus{Attempted: true, Succeeded: false},
	)

	got, err := svc.GetResult(context.Background(), "e1")
	if err != nil {
		// 完整性校验会拒掉「失败但无原因」——若失败，说明投影没填 FailureReason
		t.Fatalf("GetResult: %v", err)
	}
	if got.State != DispatchFailed {
		t.Fatalf("状态 = %s，期望 FAILED（投影未生效会得到 RUNNING/UNKNOWN）", got.State)
	}
	if got.FailureReason != "ROLLBACK_FAILED" {
		t.Fatalf("失败原因 = %q，期望 ROLLBACK_FAILED（③ 靠它区分失败类型）", got.FailureReason)
	}
}

// ---------- N23 / N24：装配入口与结果回灌 ----------

// recordingSpecSource 记录被填充的 spec，模拟生产补全器。
type recordingSpecSource struct {
	last worker.JobSpec
}

func (r *recordingSpecSource) BuildJobSpec(req ExperimentRequest) (worker.JobSpec, error) {
	// 生产补全器会把平台配置（程序/适配器/负载/沙箱）填进来
	spec := worker.JobSpec{
		ExperimentID:  req.ExperimentID,
		CandidateID:   req.CandidateID,
		ProgramID:     "go-demo",
		AdapterID:     "go-adapter",
		Rounds:        3,
		Configuration: map[string]interface{}{"workers": 4},
		Source:        worker.SourceRef{WorkDir: req.WorkspaceRoot, Command: req.WorkspaceRoot + "/bin/go-demo"},
	}
	r.last = spec
	return spec, nil
}

// TestConnectProductionReturnsUsableDispatcher 是 N24 的核心。
//
// codex 评审指出：`JobSpecSource` 只有接口（唯一实现是测试夹具），
// `SetStatusAdvancer` 也没有生产调用 —— 也就是说我做了机制
// 但没有**装配入口**。这是本轮第三次犯同一个错误
// （F9 有函数没人调、#107 有字段漏写、这里是接口没人实现）。
//
// ConnectProduction 就是那个装配入口：调用方只需给它一个补全器
// 和一个 worker dispatcher，就能拿到可用的 ExperimentDispatcher。
func TestConnectProductionReturnsUsableDispatcher(t *testing.T) {
	src := &recordingSpecSource{}
	be := &fakeBackend{result: &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted}}

	d := ConnectProduction(be, src)
	if d == nil {
		t.Fatal("ConnectProduction 返回 nil")
	}

	if _, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
		WorkspaceRoot: "/ws/c1",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if src.last.ProgramID != "go-demo" {
		t.Fatalf("装配后的补全器未被调用: %+v", src.last)
	}
}

// TestDispatchFeedsBackFactsAutomatically 是 N23：结果回灌必须自动。
//
// codex 指出：#109 丢弃了 DispatchAndWait 返回的 BenchmarkResult，
// 需要外部调 RecordFacts 才有 Stage/Facts，而生产上没人调。
//
// 正确做法：Dispatch 内部把结果翻译成事实并记录，
// 不依赖外部记得调。
func TestDispatchFeedsBackFactsAutomatically(t *testing.T) {
	src := &recordingSpecSource{}
	be := &fakeBackend{result: &benchmark.BenchmarkResult{
		Status:  benchmark.StatusCompleted,
		Metrics: map[string]*benchmark.MetricStats{"latency": {Mean: 12}},
	}}
	d := ConnectProduction(be, src)

	if _, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	got, err := d.GetResult(context.Background(), "e1")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	// 有指标 ⇒ HasMetrics 必须为 true（不靠外部调 RecordFacts）
	if !got.Facts.HasMetrics {
		t.Fatalf("执行有指标但 Facts.HasMetrics=false：结果没被自动回灌: %+v", got.Facts)
	}
	if got.Stage != experiment.ExperimentCompleted {
		t.Fatalf("Stage = %q，期望 COMPLETED", got.Stage)
	}
}

// TestConnectProductionWiresStatusAdvancer 补齐 N24 的另一半。
//
// codex 指出 `SetStatusAdvancer` 无生产调用。装配入口必须
// 把它一起装上 —— 否则 `StatusAdvancer` 又是一个「只有测试在用」的机制。
//
// 断言方式：装配后取一个 AttemptContext，走 BeginAttempt 拿到的
// 上下文必须自带推进器（而非 nil）。
func TestConnectProductionWiresStatusAdvancer(t *testing.T) {
	src := &recordingSpecSource{}
	d := ConnectProduction(&fakeBackend{}, src)

	ctx, err := d.BeginAttempt("e1", "c1", "C1", 0)
	if err != nil {
		t.Fatalf("BeginAttempt: %v", err)
	}
	if ctx.StatusAdvancer() == nil {
		t.Fatal("装配后的 Attempt 没有状态推进器：SetStatusAdvancer 仍无生产调用")
	}
	// 且推进器从 CREATED 开始
	if ctx.StatusAdvancer().Current() != experiment.ExperimentCreated {
		t.Fatalf("初始状态 = %s，期望 CREATED", ctx.StatusAdvancer().Current())
	}
}

// TestDispatchFeedsBackCorrectnessFailure 锁定 T2 缺口。
//
// 只测「正确性通过」时，把 `correctnessPassed = bench.Correctness.Passed`
// 改成恒 `true` 也照样通过 —— 因为那条测试里 Pas走的是 true 分支。
//
// 必须测「执行成功但正确性未通过」：这是最危险的一种结果 ——
// 指标有、实验跑完了，但程序行为已被候选改变，那份性能数字
// 根本不该被采信。若正确性事实被写成恒 true，这种结果会被判 SUCCEEDED。
func TestDispatchFeedsBackCorrectnessFailure(t *testing.T) {
	src := &recordingSpecSource{}
	be := &fakeBackend{result: &benchmark.BenchmarkResult{
		Status:  benchmark.StatusCompleted,
		Metrics: map[string]*benchmark.MetricStats{"latency": {Mean: 12}},
		// 关键：指标存在，但正确性未通过
		Correctness: benchmark.CorrectnessResult{Passed: false, Reason: "输出指纹不一致"},
	}}
	d := ConnectProduction(be, src)

	if _, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	got, _ := d.GetResult(context.Background(), "e1")
	if got.Facts.HasMetrics != true {
		t.Fatal("有指标时 HasMetrics 应为 true")
	}
	if got.Facts.CorrectnessPassed {
		t.Fatal("执行结果 Correctness.Passed=false，却被记成 true：行为已变的候选会被判 SUCCEEDED")
	}
	// 经投影必须判 FAILED + CORRECTNESS_FAILED
	state, reason := ProjectWithFacts(got.Stage, got.Facts)
	if state != DispatchFailed || reason != "CORRECTNESS_FAILED" {
		t.Fatalf("投影 = %s/%q，期望 FAILED/CORRECTNESS_FAILED", state, reason)
	}
}

// TestFactsDistinguishNoCapabilityFromNotExecuted 锁定三种回滚情形的区分。
//
// 这是 2026-12-06 真机端到端发现的缺陷：
//
//	go-adapter 不实现 RollbackConfig，RollbackStatus 是
//	{Attempted:false, Succeeded:false} —— 与「根本没调用过 Execute」
//	**完全相同的零值**。
//
// 初版从 Attempted=false 推断「无需回滚」，于是：
//   · 纯参数化程序 ✅ 正确通过
//   · 但「什么都没执行」也会被判 RollbackSucceeded=true ⇒ 假绿
//
// 正确做法：能力由调用方**显式声明**，不从状态推断。
func TestFactsDistinguishNoCapabilityFromNotExecuted(t *testing.T) {
	metrics := map[string]float64{"latency": 1}

	t.Run("无回滚能力：环境未动过，算成功", func(t *testing.T) {
		f := FactsFromExecutionWithCapability(
			metrics, true, worker.RollbackStatus{Attempted: false}, false, false)
		if !f.RollbackSucceeded || !f.RollbackVerified {
			t.Fatalf("无回滚能力应视为「无需恢复」: %+v", f)
		}
		// 且整体可判 SUCCEEDED
		if st, _ := ProjectWithFacts(experiment.ExperimentCompleted, f); st != DispatchSucceeded {
			t.Fatalf("纯参数化程序应能 SUCCEEDED，实际 %s（否则全部被拒）", st)
		}
	})

	t.Run("有回滚能力但没尝试：异常，不宣称成功", func(t *testing.T) {
		f := FactsFromExecutionWithCapability(
			metrics, true, worker.RollbackStatus{Attempted: false}, true, true)
		if f.RollbackSucceeded || f.RollbackVerified {
			t.Fatalf("能回滚却不回滚是异常，不得宣称已恢复: %+v", f)
		}
		if st, _ := ProjectWithFacts(experiment.ExperimentCompleted, f); st == DispatchSucceeded {
			t.Fatal("能回滚却不回滚被判 SUCCEEDED：环境状态未知却被当成已恢复")
		}
	})

	t.Run("尝试且失败：回滚失败", func(t *testing.T) {
		f := FactsFromExecutionWithCapability(
			metrics, true,
			worker.RollbackStatus{Attempted: true, Succeeded: false}, false, true)
		if f.RollbackSucceeded {
			t.Fatal("回滚失败被判成功")
		}
		if st, reason := ProjectWithFacts(experiment.ExperimentCompleted, f); st != DispatchFailed || reason != "ROLLBACK_FAILED" {
			t.Fatalf("投影 = %s/%q，期望 FAILED/ROLLBACK_FAILED", st, reason)
		}
	})

	t.Run("尝试且成功：通过", func(t *testing.T) {
		f := FactsFromExecutionWithCapability(
			metrics, true,
			worker.RollbackStatus{Attempted: true, Succeeded: true}, true, true)
		if !f.RollbackSucceeded || !f.RollbackVerified {
			t.Fatalf("回滚成功且核验通过应两项都为 true: %+v", f)
		}
	})
}

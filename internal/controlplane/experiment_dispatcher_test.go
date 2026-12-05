package controlplane

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

// 本文件测试 ③ 的 ExperimentDispatcher 适配层。
//
// 为什么要有这一层，而不是让 ③ 直接调 ④ 的内部实现：
//
//	③ 是控制面，④ 是执行面。控制面直接调 Worker、Adapter 内部实现时，
//	④ 的内部结构一变（换队列、换租约实现、换沙箱）就要改 ③ ——
//	而 ③ 关心的是「这次实验做完了吗、事实是什么」，不是「怎么做的」。
//
// 因此本层只定义一个端口，三条职责：
//
//	Dispatch  发起实验
//	Cancel    取消
//	GetResult 取事实结果
//
// 明确的越界禁令（本文件逐条钉住）：
//
//	Dispatcher 不得给出 VALID / REGRESSION / PARETO 之类的评价结论。
//	一旦它能给，「这次实验跑成了什么样」与「这个候选值不值得接受」
//	就混在一处，而后者需要统计检验与双收益口径 —— 那是 ③-7 的事。

// ============================================================
// 夹具
// ============================================================

// fakeDispatcher 是可编排的假 Dispatcher。
//
// 刻意做成「先返回句柄、之后才出结果」的两段式：
// 真实执行是异步的。一步返回最终结果的假实现会让
// 「异步状态推进」相关的问题全部失效（见 TestDispatcherDoesNotSkipRunningState）。
type fakeDispatcher struct {
	mu sync.Mutex

	dispatched []ExperimentRequest
	results    map[string]ExperimentResult
	// failDispatch 让 Dispatch 直接失败
	failDispatch error
	// running 是已派发但未出结果的状态
	running map[string]bool
	cancel  map[string]bool
	// cancelErr / resultErr 注入错误
	cancelErr error
	resultErr error
	// onDispatch 在 Dispatch 内回调（用于测试重入与并发）
	onDispatch func(req ExperimentRequest)
}

func newFakeDispatcher() *fakeDispatcher {
	return &fakeDispatcher{
		results: map[string]ExperimentResult{},
		running: map[string]bool{},
		cancel:  map[string]bool{},
	}
}

func (f *fakeDispatcher) Dispatch(_ context.Context, req ExperimentRequest) (ExperimentHandle, error) {
	if f.failDispatch != nil {
		return ExperimentHandle{}, f.failDispatch
	}
	f.mu.Lock()
	f.dispatched = append(f.dispatched, req)
	f.running[req.ExperimentID] = true
	f.mu.Unlock()

	if f.onDispatch != nil {
		f.onDispatch(req)
	}
	return ExperimentHandle{ExperimentID: req.ExperimentID, State: DispatchRunning}, nil
}

func (f *fakeDispatcher) Cancel(_ context.Context, id string) error {
	if f.cancelErr != nil {
		return f.cancelErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancel[id] = true
	delete(f.running, id)
	return nil
}

func (f *fakeDispatcher) GetResult(_ context.Context, id string) (ExperimentResult, error) {
	if f.resultErr != nil {
		return ExperimentResult{}, f.resultErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running[id] {
		// 仍在跑：如实返回「还没结果」，不用空结果冒充完成
		return ExperimentResult{ExperimentID: id, State: DispatchRunning}, nil
	}
	r, ok := f.results[id]
	if !ok {
		return ExperimentResult{ExperimentID: id, State: DispatchUnknown}, nil
	}
	return r, nil
}

// finish 让某次实验出结果。
func (f *fakeDispatcher) finish(id string, r ExperimentResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r.ExperimentID = id
	f.results[id] = r
	delete(f.running, id)
}

// dispatchCount 返回派发次数。
func (f *fakeDispatcher) dispatchCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.dispatched)
}

// ============================================================
// 1. 请求契约：必须携带四元组与预算，缺一律拒绝
// ============================================================

// TestDispatchRequestRequiresQuadHash 验证请求缺四元组任一项时拒绝。
//
// 缺项意味着「无法证明这次实验的条件」。放行的话，结果回写缓存时
// 无可比对的键 —— 要么污染缓存，要么这次实验结果无法复用。两者都不对。
func TestDispatchRequestRequiresQuadHash(t *testing.T) {
	cases := []struct {
		name string
		req  ExperimentRequest
	}{
		{"缺候选哈希", ExperimentRequest{ExperimentID: "e1", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d"}},
		{"缺契约哈希", ExperimentRequest{ExperimentID: "e1", CandidateHash: "h", EnvFingerprint: "e", DatasetVersion: "d"}},
		{"缺环境指纹", ExperimentRequest{ExperimentID: "e1", CandidateHash: "h", ContractHash: "c", DatasetVersion: "d"}},
		{"缺数据版本", ExperimentRequest{ExperimentID: "e1", CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.req.Validate(); err == nil {
				t.Fatalf("%s 未被拒绝", tc.name)
			}
		})
	}
}

// TestDispatchRequestRejectsEmptyExperimentID 验证缺实验 ID 时拒绝。
//
// 没有 ID 就无法取消、无法取结果 —— 一次失控的实验会一直占着 worker。
func TestDispatchRequestRejectsEmptyExperimentID(t *testing.T) {
	req := ExperimentRequest{CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d"}
	if err := req.Validate(); err == nil {
		t.Fatal("缺实验 ID 未被拒绝")
	}
}

// TestDispatchRequestValidPasses 是对照组：完整请求必须通过。
func TestDispatchRequestValidPasses(t *testing.T) {
	req := ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
		WorkspaceRoot: "/tmp/ws",
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("完整请求被拒: %v", err)
	}
}

// ============================================================
// 2. 句柄只暴露执行事实，不含评价结论
// ============================================================

// TestHandleHasNoVerdict 验证句柄结构里没有评价结论字段。
//
// 这不是文本断言，而是用编译期结构说明：句柄只有 ExperimentID 与 State。
// 若有人想加 Verdict，本测试的名字会提醒他 —— 评价属于 ③-7。
func TestHandleHasNoVerdict(t *testing.T) {
	h := ExperimentHandle{ExperimentID: "e1", State: DispatchRunning}
	if h.ExperimentID == "" || h.State == "" {
		t.Fatal("句柄缺基本字段")
	}
	// 状态集合必须只有执行态，不含评价态
	for _, s := range []DispatchState{
		DispatchPending, DispatchRunning, DispatchSucceeded,
		DispatchFailed, DispatchCancelled, DispatchUnknown,
	} {
		if isVerdictLike(string(s)) {
			t.Fatalf("执行状态 %q 看起来是评价结论", s)
		}
	}
}

// isVerdictLike 判断一个字符串是否像评价结论。
func isVerdictLike(s string) bool {
	for _, bad := range []string{"VALID", "REGRESSION", "PARETO", "PROMISING", "ACCEPTED"} {
		if strings.Contains(strings.ToUpper(s), bad) {
			return true
		}
	}
	return false
}

// ============================================================
// 3. 异步：不能跳过 RUNNING 直接给结果
// ============================================================

// TestDispatcherDoesNotSkipRunningState 验证派发后立刻取结果时，
// 得到的是 RUNNING 而不是「完成」。
//
// 一步返回完成的假实现会让以下问题全部失效：
// 超时检测、租约过期、worker 崩溃。而这三样是 ④ 的核心风险。
func TestDispatcherDoesNotSkipRunningState(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)

	h, err := svc.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if h.State != DispatchRunning {
		t.Fatalf("派发后状态应为 RUNNING，实际 %s", h.State)
	}

	r, err := svc.GetResult(context.Background(), "e1")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if r.State != DispatchRunning {
		t.Fatalf("结果未产生时状态应为 RUNNING，实际 %s（空结果冒充完成）", r.State)
	}
	if r.HasMetrics() {
		t.Fatal("结果未产生却带了指标：下游会把零值当真实数据")
	}
}

// TestDispatchThenResultFlows 验证出结果后能正确取出。
func TestDispatchThenResultFlows(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)

	if _, err := svc.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	f.finish("e1", ExperimentResult{
		State:   DispatchSucceeded,
		Metrics: map[string]float64{"latency_p99": 88},
		Samples: map[string][]float64{"latency_p99": {86, 88, 90}},
	})

	r, err := svc.GetResult(context.Background(), "e1")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if r.State != DispatchSucceeded {
		t.Fatalf("状态应为 SUCCEEDED，实际 %s", r.State)
	}
	if !r.HasMetrics() || r.Metrics["latency_p99"] != 88 {
		t.Fatalf("指标丢失: %v", r.Metrics)
	}
	if len(r.Samples["latency_p99"]) != 3 {
		t.Fatalf("原始样本丢失: %v", r.Samples)
	}
}

// ============================================================
// 4. 失败原因必须可分类（决定能否重试）
// ============================================================

// TestFailedResultCarriesReason 验证失败结果必须带原因。
//
// 没有原因的失败无法判断该重试还是该换候选：
// 网络瞬断可以重试，候选把程序跑崩了不该重试。
func TestFailedResultCarriesReason(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)
	if _, err := svc.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	// 失败但没给原因
	f.finish("e1", ExperimentResult{State: DispatchFailed})
	if _, err := svc.GetResult(context.Background(), "e1"); err == nil {
		t.Fatal("失败结果缺原因却未报错：无法判断该重试还是换候选")
	}
}

// TestSucceededResultMustHaveMetrics 验证「成功但没有指标」被拒绝。
//
// 「实验成功、指标为空」是最危险的组合：下游统计层拿到空样本会判
// INCONCLUSIVE（看似保守），而真实原因是实验根本没产出数据。
func TestSucceededResultMustHaveMetrics(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)
	if _, err := svc.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	f.finish("e1", ExperimentResult{State: DispatchSucceeded})

	if _, err := svc.GetResult(context.Background(), "e1"); err == nil {
		t.Fatal("成功但无指标未被拒绝")
	}
}

// ============================================================
// 5. 幂等：同一实验 ID 重复派发不得重复执行
// ============================================================

// TestDispatchIsIdempotent 验证同一实验 ID 重复派发只执行一次。
//
// 不幂等的后果：一次网络重试就把同一实验跑两遍，
// 两遍结果互相覆盖，而预算只扣了一次 —— 账目与事实都对不上。
func TestDispatchIsIdempotent(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)
	req := ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}
	for i := 0; i < 3; i++ {
		if _, err := svc.Dispatch(context.Background(), req); err != nil {
			t.Fatalf("第 %d 次 Dispatch: %v", i, err)
		}
	}
	if got := f.dispatchCount(); got != 1 {
		t.Fatalf("重复派发执行了 %d 次（应 1 次）", got)
	}
}

// TestDispatchRejectsConflictingReuse 验证同一实验 ID 换了内容时拒绝。
//
// 与「重复派发」区别：那个是同一请求重放，这个是同一 ID 两个不同实验。
// 后者若放行，缓存里 experiment_id 与四元组会对不上。
func TestDispatchRejectsConflictingReuse(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)
	base := ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}
	if _, err := svc.Dispatch(context.Background(), base); err != nil {
		t.Fatalf("首次: %v", err)
	}
	base.CandidateHash = "other"
	if _, err := svc.Dispatch(context.Background(), base); err == nil {
		t.Fatal("同一实验 ID 换了候选哈希仍被接受")
	}
}

// ============================================================
// 6. 取消：取消后不得再出成功结果
// ============================================================

// TestCancelThenGetResultIsCancelled 验证取消后结果状态是 CANCELLED。
//
// 允许「取消后仍返回成功」的话，一个已被放弃的实验会带着数据
// 进入评价 —— 而它可能是在资源被回收、性能严重劣化的状态下跑出来的。
func TestCancelThenGetResultIsCancelled(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)
	if _, err := svc.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if err := svc.Cancel(context.Background(), "e1"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	r, err := svc.GetResult(context.Background(), "e1")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if r.State != DispatchCancelled {
		t.Fatalf("取消后状态应为 CANCELLED，实际 %s", r.State)
	}
}

// TestCancelAfterResultIsNoop 验证已出结果后再取消不改变事实。
//
// 已经产生的事实不能被「取消」抹掉 —— 抹掉的话，一次真实的
// 性能退化实验会因为随手取消而消失，报告里看不到它。
func TestCancelAfterResultIsNoop(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)
	if _, err := svc.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	f.finish("e1", ExperimentResult{State: DispatchSucceeded, Metrics: map[string]float64{"m": 1}})

	_ = svc.Cancel(context.Background(), "e1")
	r, err := svc.GetResult(context.Background(), "e1")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if r.State != DispatchSucceeded {
		t.Fatalf("已出结果被取消改写了状态: %s", r.State)
	}
}

// ============================================================
// 7. 底层错误必须原样上传（不得被吞成「失败」）
// ============================================================

// TestDispatchErrorIsPropagated 验证底层 Dispatch 报错时，
// 上层能拿到可修复原因，而不是被压成泛泛的「失败」。
//
// 压成「失败」的话，③-5 的重试判定拿不到原因，
// 一次基础设施瞬断会被当成候选的问题直接换掉。
func TestDispatchErrorIsPropagated(t *testing.T) {
	f := newFakeDispatcher()
	f.failDispatch = errors.New("worker 租约获取失败")
	svc := NewExperimentService(f)

	_, err := svc.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("底层失败被吞掉了")
	}
	if !strings.Contains(err.Error(), "租约") {
		t.Fatalf("错误原因丢失: %v", err)
	}
}

// ============================================================
// 8. 并发：同 id 并发派发只执行一次
// ============================================================

// TestConcurrentDispatchSameIDOnce 验证并发派发同一 ID 只执行一次。
//
// 必须配 -race。单线程的幂等测试无法覆盖「两个 goroutine 同时通过
// 幂等检查再都执行」的超卖路径。
func TestConcurrentDispatchSameIDOnce(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)
	req := ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = svc.Dispatch(context.Background(), req)
		}()
	}
	wg.Wait()

	if got := f.dispatchCount(); got != 1 {
		t.Fatalf("并发派发执行了 %d 次（应 1 次）", got)
	}
}

// ============================================================
// 9. 未派发的 ID 取结果 ⇒ UNKNOWN，不是「失败」
// ============================================================

// TestUnknownExperimentIsNotFailed 验证查不到的实验判 UNKNOWN。
//
// 判成 FAILED 会让上层把它记成「这个候选实验失败」，
// 而真实原因是「这个 ID 从来没派发过」（多半是流程写错了）。
// 把流程错误记账到候选头上，候选会被错误地淘汰。
func TestUnknownExperimentIsNotFailed(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)

	r, err := svc.GetResult(context.Background(), "never-dispatched")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if r.State != DispatchUnknown {
		t.Fatalf("未派发的实验应判 UNKNOWN，实际 %s", r.State)
	}
	if r.State == DispatchFailed {
		t.Fatal("未知实验被判成 FAILED（候选会被错误淘汰）")
	}
}

// ============================================================
// 10. 未知实验与派发失败重试（补 M8/M9 变异漏洞）
// ============================================================

// TestUnknownResultExplicitlyNotFailed 验证「未派发」与「失败」在结果里
// 是两个不同取值，且取结果时**不报错**。
//
// 首次变异（把 UNKNOWN 改成 FAILED）没被检出，因为原有测试只断言
// 「不是 FAILED」，而假 Dispatcher 在测试里走的是另一条分支。
// 这里改为断言具体取值，并用未登记 ID 走真实分支。
func TestUnknownResultExplicitlyNotFailed(t *testing.T) {
	f := newFakeDispatcher()
	svc := NewExperimentService(f)

	// ① 完全没派发过的 ID（本层不认识）
	r, err := svc.GetResult(context.Background(), "ghost")
	if err != nil {
		t.Fatalf("GetResult 不该报错: %v", err)
	}
	if r.State != DispatchUnknown {
		t.Fatalf("未派发实验的结果状态必须是 UNKNOWN，实际 %q（判成 FAILED 会把流程错误记账到候选头上）",
			r.State)
	}

	// ② 本层已登记、但执行面不认识（如 ④ 侧重启丢了队列）。
	// 这条必须单独走：假 Dispatcher 对本层登记过的 ID 会返回 RUNNING，
	// 只有它明确回 UNKNOWN 时才会落到 State 的空值分支 ——
	// 而那条分支正是原测试没覆盖、导致 M8 变异三次不被检出的地方。
	svc2 := NewExperimentService(&unknownStateDispatcher{})
	if _, err := svc2.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e-lost", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	r2, err := svc2.GetResult(context.Background(), "e-lost")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if r2.State == DispatchFailed {
		t.Fatalf("执行面不认识该实验时被判成 FAILED（候选会因此被错误淘汰）")
	}
	if r2.State != DispatchUnknown && r2.State != DispatchRunning {
		t.Fatalf("应判 UNKNOWN 或 RUNNING，实际 %q", r2.State)
	}
}

// unknownStateDispatcher 是「派发成功但取结果时状态为空」的执行面，
// 模拟 ④ 侧重启丢队列。
type unknownStateDispatcher struct{}

func (unknownStateDispatcher) Dispatch(context.Context, ExperimentRequest) (ExperimentHandle, error) {
	return ExperimentHandle{State: DispatchRunning}, nil
}
func (unknownStateDispatcher) Cancel(context.Context, string) error { return nil }
func (unknownStateDispatcher) GetResult(context.Context, string) (ExperimentResult, error) {
	return ExperimentResult{}, nil // State 为空
}

// TestDispatchFailureAllowsRetrySameID 验证派发失败后可以用同一 ID 重试。
//
// 首次变异（不撤回登记）没被检出，因为原测试只测了「错误原因是否上传」，
// 没测「失败之后这个 ID 还能不能再用」。
// 不撤回的后果：一次基础设施抖动让该实验 ID 永久不可用，
// 而外层会以为是「这个候选无法实验」。
func TestDispatchFailureAllowsRetrySameID(t *testing.T) {
	f := newFakeDispatcher()
	f.failDispatch = errors.New("worker 租约获取失败")
	svc := NewExperimentService(f)
	req := ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", LogicalCandidateID: "c1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
	}

	if _, err := svc.Dispatch(context.Background(), req); err == nil {
		t.Fatal("首次应失败")
	}

	// 故障恢复后同一 ID 必须能再派发
	f.mu.Lock()
	f.failDispatch = nil
	f.mu.Unlock()
	if _, err := svc.Dispatch(context.Background(), req); err != nil {
		t.Fatalf("派发失败后同一 ID 无法重试（登记未撤回）: %v", err)
	}
	if got := f.dispatchCount(); got != 1 {
		t.Fatalf("重试后应派发 1 次，实际 %d", got)
	}
}

// TestInferStateForEmptyNeverReturnsFailed 直接断言「状态缺失时的默认推断」。
//
// 为什么必须单独立测：inferStateForEmpty 的两个分支在 GetResult 里
// 由 known 互斥，改坏任一支都会被另一支遮住（纵深防御假绿）。
// 把 UNKNOWN 改成 FAILED 时，只有直接对这个函数断言才能检出。
func TestInferStateForEmptyNeverReturnsFailed(t *testing.T) {
	if got := inferStateForEmpty(false); got != DispatchUnknown {
		t.Fatalf("未登记的实验应推断为 UNKNOWN，实际 %q（判 FAILED 会让候选被错误淘汰）", got)
	}
	if got := inferStateForEmpty(true); got != DispatchRunning {
		t.Fatalf("已登记的实验应推断为 RUNNING，实际 %q", got)
	}
	// 明确不变量：缺失状态绝不能被推断成终态失败
	for _, known := range []bool{true, false} {
		if got := inferStateForEmpty(known); got == DispatchFailed {
			t.Fatalf("known=%v 时把缺失状态推断成 FAILED", known)
		}
	}
}

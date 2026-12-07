package controlplane

import (
	"fmt"
	"os"
	"path/filepath"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件测试 ④-3：Worker/Sandbox 执行边界。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §6.1（④-3）
//
// 这一层的职责不是「再实现一遍队列」，而是把底层执行面的**三种失败**
// 翻译成 ④ 的语义：
//
//	超时      ⇒ TIMEOUT
//	取消      ⇒ CANCELLED
//	租约丢失  ⇒ INFRASTRUCTURE_INVALID（不是候选的问题）
//
// 为什么必须翻译，不能都当「失败」：
//
//	三者对 ③ 的处置完全不同。超时可以放宽超时重试；取消是人的决定，
//	不该重试；租约丢失说明 Worker 挂了，候选本身没被测过 ——
//	把它记成「候选失败」，一个好候选会被永久淘汰。

// ============================================================
// 夹具
// ============================================================

// boundaryDispatcher 是可编排的底层执行面。
type boundaryDispatcher struct {
	mu sync.Mutex

	// dispatchErr 让 Dispatch 直接报错
	dispatchErr error
	// claimErr 模拟租约获取失败
	claimErr error
	// results 是预置结果
	results map[string]ExperimentResult
	// block 为 true 时 Dispatch 会阻塞到 ctx 结束（模拟长时间运行）
	block map[string]bool
	// cancelCalled 记录 Cancel 被调用过
	cancelCalled map[string]bool
	// onCancel 在 Cancel 时回调
	onCancel func(id string)
}

func newBoundaryDispatcher() *boundaryDispatcher {
	return &boundaryDispatcher{
		results:      map[string]ExperimentResult{},
		block:        map[string]bool{},
		cancelCalled: map[string]bool{},
	}
}

func (b *boundaryDispatcher) Dispatch(ctx context.Context, req ExperimentRequest) (ExperimentHandle, error) {
	if b.dispatchErr != nil {
		return ExperimentHandle{}, b.dispatchErr
	}
	b.mu.Lock()
	shouldBlock := b.block[req.ExperimentID]
	b.mu.Unlock()

	if shouldBlock {
		<-ctx.Done()
		return ExperimentHandle{}, ctx.Err()
	}
	return ExperimentHandle{ExperimentID: req.ExperimentID, State: DispatchRunning}, nil
}

func (b *boundaryDispatcher) Cancel(_ context.Context, id string) error {
	b.mu.Lock()
	b.cancelCalled[id] = true
	cb := b.onCancel
	b.mu.Unlock()
	if cb != nil {
		cb(id)
	}
	return nil
}

func (b *boundaryDispatcher) GetResult(_ context.Context, id string) (ExperimentResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if r, ok := b.results[id]; ok {
		return r, nil
	}
	return ExperimentResult{ExperimentID: id, State: DispatchRunning}, nil
}

func (b *boundaryDispatcher) finish(id string, r ExperimentResult) {
	b.mu.Lock()
	defer b.mu.Unlock()
	r.ExperimentID = id
	b.results[id] = r
}

func (b *boundaryDispatcher) wasCancelled(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cancelCalled[id]
}

// boundaryRequest 造一个完整请求。
func boundaryRequest(id string) ExperimentRequest {
	return ExperimentRequest{
		ExperimentID: id, CandidateID: "cand-1", LogicalCandidateID: "cand-1",
		CandidateHash: "h", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d",
		WorkspaceRoot: "/tmp/ws",
	}
}

// ============================================================
// 1. 底层失败必须被分类，不能压成「失败」
// ============================================================

// TestClassifyLeaseLostIsInfraNotCandidate 验证租约丢失判为基础设施故障。
//
// 这是本文件最重要的一条：租约丢失说明 Worker 挂了，
// 候选**根本没被测过**。记成「候选失败」会让一个好候选被永久淘汰，
// 而 ② 会以为「这个方向不行」。
func TestClassifyLeaseLostIsInfraNotCandidate(t *testing.T) {
	cases := []string{
		"lease expired",
		"lease not found",
		"ERR_LEASE_LOST",
		"worker offline",
		"worker not found",
	}
	for _, msg := range cases {
		got := ClassifyDispatchFailure(errors.New(msg))
		if got.Status != experiment.ExperimentInfrastructureInvalid {
			t.Fatalf("%q 应判 INFRASTRUCTURE_INVALID，实际 %s（候选会被错误淘汰）", msg, got.Status)
		}
		if got.CandidateProblem {
			t.Fatalf("%q 被标为候选问题", msg)
		}
	}
}

// TestClassifyTimeout 验证超时判 TIMEOUT。
func TestClassifyTimeout(t *testing.T) {
	got := ClassifyDispatchFailure(context.DeadlineExceeded)
	if got.Status != experiment.ExperimentTimeout {
		t.Fatalf("超时应判 TIMEOUT，实际 %s", got.Status)
	}
	if got.CandidateProblem {
		t.Fatal("超时被标为候选问题")
	}
}

// TestClassifyContextCancelled 验证取消判 CANCELLED。
//
// 取消是人的决定，不是失败 —— 判成 FAILED 会让 ② 的
// 失败计数虚增，进而误判「这个方向连续失败」。
func TestClassifyContextCancelled(t *testing.T) {
	got := ClassifyDispatchFailure(context.Canceled)
	if got.Status != experiment.ExperimentCancelled {
		t.Fatalf("取消应判 CANCELLED，实际 %s", got.Status)
	}
}

// TestClassifyBuildErrorIsCandidateProblem 验证**构建期的确定性编译错误**
// 判为候选问题。
//
// 与租约丢失相反：源码写错了是候选自己的问题，重试同一个候选
// 只会得到同样的编译错误，白白消耗预算。
func TestClassifyBuildErrorIsCandidateProblem(t *testing.T) {
	got := ClassifyDispatchFailure(errors.New("build failed: undefined: foo at main.go:12"))
	if !got.CandidateProblem {
		t.Fatalf("编译错误未标为候选问题（会浪费重试预算重跑同一个错）: %+v", got)
	}
	if got.Status != experiment.ExperimentFailed {
		t.Fatalf("编译错误应判 FAILED（候选问题），实际 %s", got.Status)
	}
}

// TestClassifyDependencyUnavailable 验证依赖不可达判基础设施故障，
// 且带 DEPENDENCY_SATURATED 标记供 ③ 分流。
func TestClassifyDependencyUnavailable(t *testing.T) {
	got := ClassifyDispatchFailure(errors.New("dependency unavailable: redis connection refused"))
	if got.Status != experiment.ExperimentInfrastructureInvalid {
		t.Fatalf("依赖不可达应判 INFRASTRUCTURE_INVALID，实际 %s", got.Status)
	}
	if got.InvalidKind != InvalidDependency {
		t.Fatalf("依赖不可达应带 InvalidDependency，实际 %q（③ 无法分流成 DEPENDENCY_SATURATED）",
			got.InvalidKind)
	}
}

// TestClassifyResourceExceeded 验证 OOM 判资源超限。
func TestClassifyResourceExceeded(t *testing.T) {
	for _, msg := range []string{"out of memory", "OOM killed", "resource exceeded"} {
		got := ClassifyDispatchFailure(errors.New(msg))
		if got.Status != experiment.ExperimentResourceExceeded {
			t.Fatalf("%q 应判 RESOURCE_EXCEEDED，实际 %s", msg, got.Status)
		}
	}
}

// TestClassifyUnknownIsInfraNotCandidate 验证**认不出的失败**判基础设施故障。
//
// 这一条是方向性选择：未知失败判「候选问题」会让一个好候选被淘汰，
// 判「基础设施故障」最多是多试一次。宁可多试一次。
func TestClassifyUnknownIsInfraNotCandidate(t *testing.T) {
	got := ClassifyDispatchFailure(errors.New("something weird happened"))
	if got.CandidateProblem {
		t.Fatal("未知失败被判为候选问题：宁可多试一次，不要把好候选淘汰")
	}
	if got.Status != experiment.ExperimentInfrastructureInvalid {
		t.Fatalf("未知失败应判 INFRASTRUCTURE_INVALID，实际 %s", got.Status)
	}
}

// ============================================================
// 2. 超时控制：Dispatch 不得无限阻塞
// ============================================================

// TestDispatchRespectsContextDeadline 验证 Dispatch 受 ctx 超时约束。
//
// 不受约束的话，一次卡死的实验会永久占用调用方 goroutine ——
// 而 ③ 的调度循环会因此停住，整个任务看起来「没进展也没报错」。
func TestDispatchRespectsContextDeadline(t *testing.T) {
	b := newBoundaryDispatcher()
	b.block["e1"] = true
	svc := NewExperimentService(b)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := svc.Dispatch(ctx, boundaryRequest("e1"))
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("超时后 Dispatch 仍返回成功")
		}
		if !strings.Contains(err.Error(), "超时") && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("错误信息应体现超时: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Dispatch 在 ctx 超时后仍未返回（会永久占用调用方）")
	}
}

// TestDispatchFailureAllowsRetryAfterTimeout 验证超时后同一 ID 可重试。
//
// 超时被登记为「已派发」却不撤回的话，这个实验 ID 永久不可用 ——
// 而超时恰恰是最需要重试的一类失败。
func TestDispatchFailureAllowsRetryAfterTimeout(t *testing.T) {
	b := newBoundaryDispatcher()
	b.block["e1"] = true
	svc := NewExperimentService(b)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	_, err := svc.Dispatch(ctx, boundaryRequest("e1"))
	cancel()
	if err == nil {
		t.Fatal("首次应超时失败")
	}

	// 故障恢复：不再阻塞
	b.mu.Lock()
	b.block["e1"] = false
	b.mu.Unlock()

	if _, err := svc.Dispatch(context.Background(), boundaryRequest("e1")); err != nil {
		t.Fatalf("超时后同一 ID 无法重试（登记未撤回）: %v", err)
	}
}

// ============================================================
// 3. 取消必须真正传到执行面
// ============================================================

// TestCancelPropagatesToDispatcher 验证 Cancel 真的调到了底层。
//
// 只改本地状态不调底层的话，「已取消」只是控制面的说法 ——
// 而 Worker 那边还在跑，占着资源。用户看到「已取消」但机器还在满载。
func TestCancelPropagatesToDispatcher(t *testing.T) {
	b := newBoundaryDispatcher()
	svc := NewExperimentService(b)

	if _, err := svc.Dispatch(context.Background(), boundaryRequest("e1")); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if err := svc.Cancel(context.Background(), "e1"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if !b.wasCancelled("e1") {
		t.Fatal("取消没有传到执行面：控制面说已取消，Worker 还在跑")
	}
}

// TestCancelUnknownExperimentIsError 验证取消未派发的实验报错。
//
// 静默成功的话，一次拼错 ID 的取消操作会「看起来生效了」，
// 而真正要取消的那个还在跑。
func TestCancelUnknownExperimentIsError(t *testing.T) {
	b := newBoundaryDispatcher()
	svc := NewExperimentService(b)
	if err := svc.Cancel(context.Background(), "never-dispatched"); err == nil {
		t.Fatal("取消未派发的实验未报错")
	}
}

// ============================================================
// 4. 失败分类结果必须能喂给 ④ 状态机
// ============================================================

// TestClassifiedFailureFeedsFailureFlags 验证分类结果能直接转成
// ④-1 的 FailureFlags。
//
// 两套分类若各写各的，「租约丢失」在一处是 infra、在另一处是候选问题 ——
// 而最终落库的只有一个值，谁覆盖谁取决于调用顺序。
func TestClassifiedFailureFeedsFailureFlags(t *testing.T) {
	cases := []struct {
		err      error
		wantStat experiment.ExperimentStatus
	}{
		{context.DeadlineExceeded, experiment.ExperimentTimeout},
		{context.Canceled, experiment.ExperimentCancelled},
		{errors.New("lease expired"), experiment.ExperimentInfrastructureInvalid},
		{errors.New("out of memory"), experiment.ExperimentResourceExceeded},
	}
	for _, tc := range cases {
		cls := ClassifyDispatchFailure(tc.err)
		flags := cls.ToFailureFlags()
		got := experiment.ResolveFailureStatus(flags)
		if got != tc.wantStat {
			t.Fatalf("%v 经 FailureFlags 判定为 %s，期望 %s（两套分类对不上）",
				tc.err, got, tc.wantStat)
		}
	}
}

// ============================================================
// 5. 并发：同 ID 并发取消与派发不得互相踩
// ============================================================

// TestConcurrentDispatchAndCancel 验证并发派发/取消不 panic、状态自洽。
//
// 必须配 -race。单线程测不出「检查与设置分开」的窗口。
func TestConcurrentDispatchAndCancel(t *testing.T) {
	b := newBoundaryDispatcher()
	svc := NewExperimentService(b)

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = svc.Dispatch(context.Background(), boundaryRequest("e1"))
		}()
		go func() {
			defer wg.Done()
			_ = svc.Cancel(context.Background(), "e1")
		}()
	}
	wg.Wait()

	// 无论顺序如何，最终状态必须能取出且不为空（不 panic、不死锁）
	r, err := svc.GetResult(context.Background(), "e1")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if r.State == "" {
		t.Fatal("最终状态为空")
	}
}

// ============================================================
// 6. 关键词优先级：依赖不可达必须早于构建失败
// ============================================================

// TestDependencyFailureOutranksBuildFailure 验证「构建阶段因依赖下载失败」
// 被判为依赖问题而非候选问题。
//
// 首次变异（把依赖判断挪到构建判断之后）没被检出 —— 因为原测试里
// 依赖用例的文案不含 "build failed"，两条分支根本没重叠。
//
// 真实场景里它**一定重叠**：依赖下载失败的报错通常长这样
//
//	build failed: cannot download dependency redis-client: connection refused
//
// 若构建判断在前，这句话会被判成「候选把构建写错了」——
// 于是 ③ 换掉一个完全正常的候选，而真正的原因是仓库连不上。
func TestDependencyFailureOutranksBuildFailure(t *testing.T) {
	mixed := errors.New(
		"build failed: cannot download dependency redis-client: connection refused")
	got := ClassifyDispatchFailure(mixed)
	if got.CandidateProblem {
		t.Fatalf("依赖下载失败被判为候选问题（会换掉一个正常的候选）: %+v", got)
	}
	if got.InvalidKind != InvalidDependency {
		t.Fatalf("应带 InvalidDependency，实际 %q", got.InvalidKind)
	}
}

// TestPureBuildFailureIsCandidateProblem 是对照组：不含依赖线索的
// 纯编译错误必须判候选问题。
//
// 没有它，一个「把所有 build failed 都判依赖问题」的实现
// 也能让上面那条通过 —— 而那些候选会被无限重试。
func TestPureBuildFailureIsCandidateProblem(t *testing.T) {
	got := ClassifyDispatchFailure(errors.New("build failed: undefined: fooRetry"))
	if !got.CandidateProblem {
		t.Fatalf("纯编译错误未判候选问题（会无限重试同一个错）: %+v", got)
	}
}

// ============================================================
// 7. 结构化失败码（codex 评审要求：关键词表降为兜底）
// ============================================================
//
// 关键词表的根本问题是**分类结果随文案漂移** ——
// 同一类故障今天判 infra、明天判候选问题，只因为措辞变了。
// 结构化错误码让分类不依赖措辞。

// codedErr 是测试用的带码错误。
type codedErr struct {
	code FailureCode
	msg  string
}

func (c *codedErr) Error() string             { return c.msg }
func (c *codedErr) FailureCode() FailureCode   { return c.code }

// TestStructuredCodeIgnoresWording 是本节的核心里程碑：
// 同一个 Code，无论文案怎么写，分类结果必须相同。
//
// 取一组**关键词表必然认不出**的文案（TLS 证书、registry 限流、
// DNS SERVFAIL、中文措辞），验证结构化路径不受影响。
func TestStructuredCodeIgnoresWording(t *testing.T) {
	writings := []string{
		"x509: certificate signed by unknown authority",
		"registry rate limit exceeded (HTTP 429)",
		"lookup registry.internal: server misbehaving",
		"依赖服务的证书校验不通过",
		"some completely unrelated wording",
	}
	for _, msg := range writings {
		err := &codedErr{code: CodeDependencyUnavailable, msg: msg}
		f, ok := ClassifyDispatchFailureCoded(err)
		if !ok {
			t.Fatalf("带码错误未走结构化路径: %q", msg)
		}
		if f.Status != experiment.ExperimentInfrastructureInvalid {
			t.Fatalf("%q 应判 INFRASTRUCTURE_INVALID，实际 %s", msg, f.Status)
		}
		if f.InvalidKind != InvalidDependency {
			t.Fatalf("%q 应带 InvalidDependency，实际 %q", msg, f.InvalidKind)
		}
	}
}

// TestStructuredCodeBeatsKeyword 验证结构化码优先于关键词。
//
// 构造一个「文案看起来像构建错误、但 Code 是依赖不可用」的错误：
// 正确结果是依赖，因为哪个 Code 由出错组件决定，不由文案决定。
func TestStructuredCodeBeatsKeyword(t *testing.T) {
	err := &codedErr{
		code: CodeDependencyUnavailable,
		msg:  "build failed: cannot fetch module (connection refused)",
	}
	got := ClassifyFailure(err)
	if got.CandidateProblem {
		t.Fatal("有 Code 时仍按文案判成候选问题（结构化路径没生效）")
	}
	if got.InvalidKind != InvalidDependency {
		t.Fatalf("应带 InvalidDependency，实际 %q", got.InvalidKind)
	}

	// 反向：Code 说构建失败，文案像依赖
	err2 := &codedErr{
		code: CodeCompileError,
		msg:  "dependency unavailable: no such host",
	}
	got2 := ClassifyFailure(err2)
	if !got2.CandidateProblem {
		t.Fatal("Code=COMPILE_ERROR 却按文案判成依赖问题")
	}
}

// TestAllFailureCodesMapped 验证每个 Code 都有明确映射。
//
// 漏映射的 Code 会落到 default（infra）。对 infra 类 Code 无害，
// 但对「候选问题」类 Code 会让候选被无限重试 —— 所以逐个断言。
func TestAllFailureCodesMapped(t *testing.T) {
	cases := []struct {
		code     FailureCode
		wantStat experiment.ExperimentStatus
		wantCand bool
	}{
		{CodeCancelled, experiment.ExperimentCancelled, false},
		{CodeTimeout, experiment.ExperimentTimeout, false},
		{CodeResourceExceeded, experiment.ExperimentResourceExceeded, false},
		{CodeEnvironmentInvalid, experiment.ExperimentEnvironmentInvalid, false},
		{CodeDependencyUnavailable, experiment.ExperimentInfrastructureInvalid, false},
		{CodeDependencySaturated, experiment.ExperimentInfrastructureInvalid, false},
		{CodeBuildFailed, experiment.ExperimentFailed, true},
		{CodeCompileError, experiment.ExperimentFailed, true},
		{CodeCorrectnessFailed, experiment.ExperimentFailed, true},
		{CodeLeaseLost, experiment.ExperimentInfrastructureInvalid, false},
		{CodeWorkerUnavailable, experiment.ExperimentInfrastructureInvalid, false},
	}
	for _, tc := range cases {
		got := dispatchFailureOfCode(tc.code, errors.New("detail"))
		if got.Status != tc.wantStat {
			t.Fatalf("%s 应判 %s，实际 %s", tc.code, tc.wantStat, got.Status)
		}
		if got.CandidateProblem != tc.wantCand {
			t.Fatalf("%s 的 CandidateProblem 应为 %v，实际 %v",
				tc.code, tc.wantCand, got.CandidateProblem)
		}
	}
}

// TestClassifyFailureFallsBackToKeywords 验证无 Code 时退回关键词表。
//
// 旧 Adapter 不会给 Code。退回时兜底方向必须是 infra（可重试），
// 不能因为"认不出"就判候选问题。
func TestClassifyFailureFallsBackToKeywords(t *testing.T) {
	// 关键词能认出的
	got := ClassifyFailure(errors.New("lease expired"))
	if got.Status != experiment.ExperimentInfrastructureInvalid {
		t.Fatalf("关键词路径失效: %s", got.Status)
	}
	// 认不出的 ⇒ infra 兜底
	unknown := ClassifyFailure(errors.New("x509: certificate signed by unknown authority"))
	if unknown.CandidateProblem {
		t.Fatal("认不出的失败被判候选问题（会淘汰好候选）")
	}
	if unknown.Status != experiment.ExperimentInfrastructureInvalid {
		t.Fatalf("认不出的失败应兜底 infra，实际 %s", unknown.Status)
	}
}

// ============================================================
// 8. 各阶段不得丢弃结构化 Code（codex 评审）
// ============================================================
//
// 上一版的风险：上游返回 CodedError，但构建/部署/预热阶段
// 仍调用旧的 ClassifyDispatchFailure，于是 Code 丢失、
// 重新落回关键词分类 —— 同一类故障在不同阶段得到不同结论。

// TestBuildStageKeepsStructuredCode 验证构建阶段不丢 Code。
func TestBuildStageKeepsStructuredCode(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "snapshot"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	fb := newFakeBuilder()
	// 文案不在任何关键词表里，但 Code 明确说是依赖问题
	fb.mu.err = &codedErr{
		code: CodeDependencyUnavailable,
		msg:  "x509: certificate signed by unknown authority",
	}
	_, err := ExecuteBuild(context.Background(), buildRequest(dir), fb)
	if err == nil {
		t.Fatal("应报错")
	}
	var be *BuildError
	if !errors.As(err, &be) {
		t.Fatalf("错误类型应为 *BuildError: %v", err)
	}
	if be.Failure.CandidateProblem {
		t.Fatal("构建阶段丢了 Code，把依赖证书错误判成候选问题")
	}
	if be.Failure.InvalidKind != InvalidDependency {
		t.Fatalf("构建阶段丢了 InvalidDependency（Code 被关键词覆盖）: %q", be.Failure.InvalidKind)
	}
}

// TestDeployStageKeepsStructuredCode 验证部署阶段不丢 Code。
func TestDeployStageKeepsStructuredCode(t *testing.T) {
	a := &fakeDeployAdapter{
		startErr: &codedErr{
			code: CodeDependencyUnavailable,
			msg:  "registry rate limit exceeded (HTTP 429)",
		},
	}
	_, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeLongRunning))
	if err == nil {
		t.Fatal("应报错")
	}
	var de *DeployError
	if !errors.As(err, &de) {
		t.Fatalf("错误类型应为 *DeployError: %v", err)
	}
	if de.Failure.InvalidKind != InvalidDependency {
		t.Fatalf("部署阶段丢了 InvalidDependency: %q", de.Failure.InvalidKind)
	}
}

// TestWarmupStageKeepsStructuredCode 验证预热阶段不丢 Code。
func TestWarmupStageKeepsStructuredCode(t *testing.T) {
	a := &warmupAdapter{
		supported: true,
		err: &codedErr{
			code: CodeDependencyUnavailable,
			msg:  "lookup registry.internal: server misbehaving",
		},
	}
	// 用依赖不可达关键词触发阻断路径，但 Code 才是真正的判定依据
	a.err = fmt.Errorf("dependency unavailable: %w", a.err)

	_, err := RunWarmup(context.Background(), a, warmupInput())
	if err == nil {
		t.Fatal("应阻断")
	}
	var we *WarmupError
	if !errors.As(err, &we) {
		t.Fatalf("错误类型应为 *WarmupError: %v", err)
	}
	if we.Failure.CandidateProblem {
		t.Fatal("预热阶段把依赖错误判成候选问题")
	}
}

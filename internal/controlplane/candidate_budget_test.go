package controlplane

import (
	"strings"
	"sync"
	"testing"
)

// 本文件测试 ③ 的「候选—实验—重试」预算门面。
//
// 为什么不直接让 ④ 的实验层操作 BudgetPool：
//
//	五级池（task → group → candidate → attempt → retry）本身是对的，
//	但「哪一级该扣什么」是业务规则，不是账本职责。把规则放在实验层，
//	每加一个实验入口就要重写一遍，且很容易写成「重试又拿一笔新的候选预算」——
//	而那会让一个反复失败的想法吃掉本该分给其它候选的额度。
//
// 三条核心规则（本文件逐条钉住）：
//
//	① 每个逻辑候选最多允许 N 次实验尝试（不是每个实验实例）
//	② 可修复失败只消耗 Retries，不重新获得候选预算
//	③ retry 沿用父的 LogicalID，不产生新的逻辑候选
//
// 第 ③ 条不是形式要求：若 retry 生成新 LogicalID，
// ② 会以为这是三个不同想法 —— 候选计数虚增、预算被稀释，
// 而「3 个候选全退步」实际是「1 个候选试了 3 次」。

// ============================================================
// 夹具
// ============================================================

// newCandidateBudgetFixture 建一棵三层池：task → group → candidate。
func newCandidateBudgetFixture(t *testing.T, candBudget BudgetVector) (*BudgetPool, *BudgetPool, *BudgetPool) {
	t.Helper()
	task := NewBudgetPool("task", "任务", BudgetVector{Experiments: 100, Retries: 50})
	group, err := task.AllocateChild("group-g1", BudgetVector{Experiments: 40, Retries: 20})
	if err != nil {
		t.Fatalf("AllocateChild group: %v", err)
	}
	cand, err := group.AllocateChild("cand-c1", candBudget)
	if err != nil {
		t.Fatalf("AllocateChild cand: %v", err)
	}
	return task, group, cand
}

func logicalCandidate(t *testing.T, id string) CandidateRecord {
	t.Helper()
	rec, err := NewCandidateRecord(CandidateRecordInput{
		Identity:     NewCandidateIdentity("round-1", 1),
		Change:       CandidateChange{Type: ChangeParameter, Parameter: "workers", NewValue: 8},
		ManifestHash: "m-" + id,
	})
	if err != nil {
		t.Fatalf("NewCandidateRecord: %v", err)
	}
	rec.Identity.CandidateID = id
	rec.Identity.LogicalID = id
	rec.Identity.RootID = id
	return rec
}

// ============================================================
// 1. 候选预算分配
// ============================================================

func TestAllocateCandidateBudgetHappyPath(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 3, Retries: 2})
	rec := logicalCandidate(t, "cand-c1")

	h, err := AllocateCandidateBudget(cand, rec)
	if err != nil {
		t.Fatalf("AllocateCandidateBudget: %v", err)
	}
	if h.LogicalID() != "cand-c1" {
		t.Fatalf("LogicalID 不对: %s", h.LogicalID())
	}
	if got := h.Available(); got.Experiments != 3 || got.Retries != 2 {
		t.Fatalf("可用量不对: %+v", got)
	}
}

// TestAllocateCandidateBudgetRejectsRetry 验证 retry 不能自己开一个新预算。
//
// 这是规则 ③ 的执行点：retry 沿用父候选的预算句柄，
// 若允许它独立分配，「1 个候选试 3 次」会变成「3 个候选各试 1 次」。
func TestAllocateCandidateBudgetRejectsRetry(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 3, Retries: 2})
	parent := logicalCandidate(t, "cand-c1")

	retry, err := NewRetryIdentity(parent.Identity, 1)
	if err != nil {
		t.Fatalf("NewRetryIdentity: %v", err)
	}
	rec := parent
	rec.Identity = retry

	if _, err := AllocateCandidateBudget(cand, rec); err == nil {
		t.Fatal("retry 候选被允许独立分配预算：会让一个想法吃掉多份额度")
	}
}

// ============================================================
// 2. 实验预占与提交
// ============================================================

func TestReserveExperimentConsumesOneExperiment(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 2, Retries: 2})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	res, err := h.ReserveExperiment("exp-1")
	if err != nil {
		t.Fatalf("ReserveExperiment: %v", err)
	}
	if got := h.Available(); got.Experiments != 1 {
		t.Fatalf("预占后应剩 1 次实验，实际 %d", got.Experiments)
	}

	if err := h.CommitExperiment(res); err != nil {
		t.Fatalf("CommitExperiment: %v", err)
	}
	// 提交后：已消耗 1，可用仍为 1（预占转消耗，不归还）
	if got := h.Consumed(); got.Experiments != 1 {
		t.Fatalf("已消耗应为 1，实际 %d", got.Experiments)
	}
	if got := h.Available(); got.Experiments != 1 {
		t.Fatalf("提交后可用应为 1，实际 %d", got.Experiments)
	}
}

// TestReserveExperimentReleasesOnAbort 验证预占被放弃时额度归还。
func TestReserveExperimentReleasesOnAbort(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 2, Retries: 2})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	res, err := h.ReserveExperiment("exp-1")
	if err != nil {
		t.Fatalf("ReserveExperiment: %v", err)
	}
	if err := h.ReleaseExperiment(res); err != nil {
		t.Fatalf("ReleaseExperiment: %v", err)
	}
	if got := h.Available(); got.Experiments != 2 {
		t.Fatalf("放弃预占后应回到 2，实际 %d", got.Experiments)
	}
	if got := h.Consumed(); got.Experiments != 0 {
		t.Fatalf("放弃预占不该计入消耗，实际 %d", got.Experiments)
	}
}

// TestReserveExperimentFailsWhenExhausted 验证候选预算用完时拒绝。
func TestReserveExperimentFailsWhenExhausted(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 1, Retries: 2})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	res, err := h.ReserveExperiment("exp-1")
	if err != nil {
		t.Fatalf("第一次预占应成功: %v", err)
	}
	if err := h.CommitExperiment(res); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if _, err := h.ReserveExperiment("exp-2"); err == nil {
		t.Fatal("预算已用完仍允许预占")
	}
}

// TestReserveExperimentRejectsDuplicateID 验证同一实验 ID 不能重复预占。
//
// 不拦的话，重试同一实验会在账本上留下两条预占，
// 而提交时只提交一条 —— 另一条永远挂着，额度永久泄漏。
func TestReserveExperimentRejectsDuplicateID(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 5, Retries: 5})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	if _, err := h.ReserveExperiment("exp-1"); err != nil {
		t.Fatalf("首次: %v", err)
	}
	if _, err := h.ReserveExperiment("exp-1"); err == nil {
		t.Fatal("同一实验 ID 被允许重复预占：会永久泄漏额度")
	}
}

// ============================================================
// 3. 重试只消耗 Retries，不重新获得候选预算
// ============================================================

// TestReserveRetryOnlyConsumesRetries 是本特性的核心规则。
//
// 「可修复失败」不该重新给一笔实验预算 —— 否则一个反复失败的候选
// 会无限试下去，而它消耗的是本该分给其它候选的额度。
func TestReserveRetryOnlyConsumesRetries(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 1, Retries: 2})
	parent := logicalCandidate(t, "cand-c1")
	h, _ := AllocateCandidateBudget(cand, parent)

	// 第一次实验用掉唯一的实验额度并失败
	res, err := h.ReserveExperiment("exp-1")
	if err != nil {
		t.Fatalf("ReserveExperiment: %v", err)
	}
	if err := h.CommitExperiment(res); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	// 申请 retry：只消耗 retries
	retryRes, retryHandle, err := h.ReserveRetry(RetryReason("INFRA_TIMEOUT"))
	if err != nil {
		t.Fatalf("ReserveRetry 应成功（还有 retry 额度）: %v", err)
	}
	if got := h.Available(); got.Retries != 1 {
		t.Fatalf("重试后 retries 应剩 1，实际 %d", got.Retries)
	}
	if got := h.Available(); got.Experiments != 0 {
		t.Fatalf("重试不该归还实验额度，实际可用 %d", got.Experiments)
	}

	// retry 沿用父 LogicalID
	if retryHandle.Identity.LogicalID != "cand-c1" {
		t.Fatalf("retry 产生了新的 LogicalID %q（② 会以为是新想法）", retryHandle.Identity.LogicalID)
	}
	if retryHandle.Identity.Kind != RetryCandidate {
		t.Fatalf("retry 的 Kind 不对: %s", retryHandle.Identity.Kind)
	}
	if retryHandle.Identity.RetryNo != 1 {
		t.Fatalf("retry 序号应为 1，实际 %d", retryHandle.Identity.RetryNo)
	}

	if err := h.CommitRetry(retryRes); err != nil {
		t.Fatalf("CommitRetry: %v", err)
	}
	if got := h.Consumed(); got.Retries != 1 {
		t.Fatalf("已消耗 retries 应为 1，实际 %d", got.Retries)
	}
}

// TestReserveRetryFailsWhenExhausted 验证 retry 额度用完时拒绝。
func TestReserveRetryFailsWhenExhausted(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 5, Retries: 0})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	if _, _, err := h.ReserveRetry(RetryReason("INFRA_TIMEOUT")); err == nil {
		t.Fatal("retry 额度为 0 仍允许重试")
	}
}

// TestRetrySequenceIncrements 验证多次 retry 的序号递增（C1 → C1-R1 → C1-R2）。
func TestRetrySequenceIncrements(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 5, Retries: 3})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	for want := 1; want <= 3; want++ {
		res, rh, err := h.ReserveRetry(RetryReason("INFRA_TIMEOUT"))
		if err != nil {
			t.Fatalf("第 %d 次 ReserveRetry: %v", want, err)
		}
		if rh.Identity.RetryNo != want {
			t.Fatalf("第 %d 次重试的 RetryNo 是 %d", want, rh.Identity.RetryNo)
		}
		if rh.Identity.LogicalID != "cand-c1" {
			t.Fatalf("第 %d 次重试改变了 LogicalID: %s", want, rh.Identity.LogicalID)
		}
		if err := h.CommitRetry(res); err != nil {
			t.Fatalf("CommitRetry: %v", err)
		}
	}
}

// ============================================================
// 4. 预算向上传播（父池必须看得到子池花了多少）
// ============================================================

// TestBudgetPropagatesUpToTask 验证候选层的消耗传到了组池和任务池。
//
// 不传播的话，任务级总账本永远显示「没花」，
// 直到某一刻突然发现超额 —— 而那时预算已经被超支了。
// 只断言候选池是本文件最容易写出的假绿。
func TestBudgetPropagatesUpToTask(t *testing.T) {
	task, group, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 3, Retries: 2})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	res, err := h.ReserveExperiment("exp-1")
	if err != nil {
		t.Fatalf("ReserveExperiment: %v", err)
	}
	if err := h.CommitExperiment(res); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	for name, p := range map[string]*BudgetPool{"候选池": cand, "组池": group, "任务池": task} {
		if got := p.Usage().ExperimentsConsumed; got != 1 {
			t.Fatalf("%s 的已消耗实验数应为 1，实际 %d（消耗没有向上传播）", name, got)
		}
	}
	// 组池可用 = 40 - 划给候选池的 3 = 37。
	// 候选池内用了 1，只减少候选池自己的可用，不再回减组池 ——
	// 因为 AllocateChild 已经把 3 整体划走了，再减就是重复扣减。
	//
	// 这条断言刻意写成 37 而不是 39：39 会让「组池可用随子池消耗二次减少」
	// 这个 bug 通过（组池被扣两次）。数字本身是契约。
	if got := group.Usage().ExperimentsAvailable; got != 37 {
		t.Fatalf("组池可用应为 37（40 - 划给候选的 3），实际 %d", got)
	}
	if got := task.Usage().ExperimentsAvailable; got != 60 {
		t.Fatalf("任务池可用应为 60（100 - 划给组的 40），实际 %d", got)
	}
}

// ============================================================
// 5. 并发安全（多组并行跑实验）
// ============================================================

// TestCandidateBudgetConcurrentReserve 验证并发预占不超卖。
//
// 必须配 -race。只测单线程的预占是本文件最容易写出的假绿：
// 检查余量与扣减分开写在单线程下永远正确，并发下必然超卖。
func TestCandidateBudgetConcurrentReserve(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 10, Retries: 10})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, err := h.ReserveExperiment("exp-" + string(rune('a'+i%26)) + string(rune('0'+i/26)))
			if err != nil {
				return
			}
			mu.Lock()
			ok++
			mu.Unlock()
			_ = h.CommitExperiment(res)
		}(i)
	}
	wg.Wait()

	if ok > 10 {
		t.Fatalf("并发预占超卖：成功 %d 次，但额度只有 10", ok)
	}
	if got := h.Consumed(); got.Experiments != ok {
		t.Fatalf("已消耗 %d 与成功预占 %d 不一致（账本对不上）", got.Experiments, ok)
	}
}

// ============================================================
// 6. 释放幂等（误调用不能把额度刷回来）
// ============================================================

// TestReleaseExperimentIdempotent 验证重复释放只生效一次。
//
// 一次误调用就能把额度「刷」回来，账本完全失去约束力。
func TestReleaseExperimentIdempotent(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 2, Retries: 2})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	res, err := h.ReserveExperiment("exp-1")
	if err != nil {
		t.Fatalf("ReserveExperiment: %v", err)
	}
	if err := h.ReleaseExperiment(res); err != nil {
		t.Fatalf("首次释放: %v", err)
	}
	if err := h.ReleaseExperiment(res); err != nil {
		t.Fatalf("重复释放应幂等而非报错: %v", err)
	}
	if got := h.Available(); got.Experiments != 2 {
		t.Fatalf("重复释放把额度刷回来了：可用 %d（应 2）", got.Experiments)
	}
}

// TestCommitAfterReleaseFails 验证释放后再提交必须报错。
//
// 静默成功的话，账本里会出现「已归还且已消耗」的矛盾状态，
// 总额度凭空多出一份。
func TestCommitAfterReleaseFails(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 2, Retries: 2})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	res, _ := h.ReserveExperiment("exp-1")
	if err := h.ReleaseExperiment(res); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if err := h.CommitExperiment(res); err == nil {
		t.Fatal("释放后仍能提交：额度会凭空多出一份")
	}
}

// ============================================================
// 7. 错误信息要能指导动作
// ============================================================

func TestBudgetExhaustedReasonMentionsWhichPool(t *testing.T) {
	_, _, cand := newCandidateBudgetFixture(t, BudgetVector{Experiments: 0, Retries: 0})
	h, _ := AllocateCandidateBudget(cand, logicalCandidate(t, "cand-c1"))

	_, err := h.ReserveExperiment("exp-1")
	if err == nil {
		t.Fatal("额度为 0 仍允许预占")
	}
	msg := err.Error()
	if !strings.Contains(msg, "cand-c1") && !strings.Contains(msg, "实验") {
		t.Fatalf("错误信息说不清是哪一级预算不够: %q", msg)
	}
}

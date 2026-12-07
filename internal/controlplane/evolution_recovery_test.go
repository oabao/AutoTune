package controlplane

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
	"rsi-platform/internal/statemachine"
)

// ============================================================
// PR-4.4：预算与组决策恢复
//
// 前三个 PR 把状态机、事件、暂停都做完了，但都只活在内存里。
// 进程重启后：
//   - 预算池归零 → 已花的钱「消失」，账面显示预算还很充足
//   - groupLog 丢失 → 同一份组决策被重复应用，最优候选可能被退步组覆盖
//   - 进行中的组不知道去哪了 → 要么重复派发，要么永远卡住
//
// 这一节补的是「重启后还能继续」的完整性。
// ============================================================

// TestBudgetSnapshot_RoundTrip 验证预算快照可完整恢复。
//
// 恢复后 Available/Limit/Reserved/Consumed 必须全部相等：
// 只恢复 Limit 的话，重启后账面显示「一分钱没花」，
// 后续组会按满额预算继续跑 —— 实际早已超额。
func TestBudgetSnapshot_RoundTrip(t *testing.T) {
	root := NewBudgetPool("task", "task", BudgetVector{Experiments: 100, Retries: 20})
	g1, err := root.AllocateChild("g1", BudgetVector{Experiments: 40, Retries: 8})
	if err != nil {
		t.Fatalf("分配子池失败：%v", err)
	}
	// 预占并消耗一部分
	res, err := g1.Reserve(BudgetVector{Experiments: 10, Retries: 2})
	if err != nil {
		t.Fatalf("预占失败：%v", err)
	}
	g1.Release(res.ID, BudgetVector{Experiments: 4, Retries: 1}) // 用掉 4，归还 6

	// 记录快照前的状态
	wantRootAvail := root.Available()
	wantRootUsage := root.Usage()
	wantG1Avail := g1.Available()
	wantG1Usage := g1.Usage()

	// 快照 → 恢复
	snap := root.Snapshot()
	restored, err := RestoreBudgetPool(snap)
	if err != nil {
		t.Fatalf("恢复失败：%v", err)
	}

	if got := restored.Available(); got != wantRootAvail {
		t.Errorf("根池 Available 应相等（期望 %+v，实际 %+v）", wantRootAvail, got)
	}
	if got := restored.Usage(); got != wantRootUsage {
		t.Errorf("根池 Usage 应相等（期望 %+v，实际 %+v）", wantRootUsage, got)
	}
	if got := restored.Limit(); got.Experiments != 100 || got.Retries != 20 {
		t.Errorf("根池 Limit 应相等，实际 %+v", got)
	}

	// 子池也要恢复
	children := restored.Children()
	if len(children) != 1 {
		t.Fatalf("子池数量应为 1，实际 %d", len(children))
	}
	g1r := children["g1"]
	if g1r == nil {
		t.Fatal("子池 g1 应恢复")
	}
	if got := g1r.Available(); got != wantG1Avail {
		t.Errorf("子池 Available 应相等（期望 %+v，实际 %+v）", wantG1Avail, got)
	}
	if got := g1r.Usage(); got != wantG1Usage {
		t.Errorf("子池 Usage 应相等（期望 %+v，实际 %+v）", wantG1Usage, got)
	}
	// 父指针必须重新挂上，否则消耗不会向上传播
	if g1r.Parent() != restored {
		t.Error("恢复后子池的父指针应指向恢复出的根池")
	}
}

// TestBudgetSnapshot_ActiveReservations 验证活跃预占被恢复。
//
// 不恢复活跃预占的话，重启后这些预占永远无法释放 ——
// 「预占量」还在账上，但没有任何 ID 可以引用它。
// 结果是预算永久悬空，且账面查不出原因。
func TestBudgetSnapshot_ActiveReservations(t *testing.T) {
	root := NewBudgetPool("task", "task", BudgetVector{Experiments: 50})
	res, err := root.Reserve(BudgetVector{Experiments: 10})
	if err != nil {
		t.Fatalf("预占失败：%v", err)
	}

	snap := root.Snapshot()
	restored, err := RestoreBudgetPool(snap)
	if err != nil {
		t.Fatalf("恢复失败：%v", err)
	}

	// 恢复后必须能用原 ID 释放。
	// Release 不返回错误：它设计成「尽力归还」，
	// 查不到记录（重复释放）就静默跳过。
	restored.Release(res.ID, BudgetVector{Experiments: 3})
	if got := restored.Usage().ExperimentsConsumed; got != 3 {
		t.Errorf("释放后消耗应为 3，实际 %d", got)
	}
	// 归还 7（10-3）
	if got := restored.Available().Experiments; got != 47 {
		t.Errorf("释放后可用应为 47，实际 %d", got)
	}
}

// TestBudgetSnapshot_PreservesFrozen 验证冻结状态被恢复。
//
// 不恢复的话，暂停中的任务重启后预算自动解冻 ——
// 暂停期间预算又开始被花，而用户以为它停着。
func TestBudgetSnapshot_PreservesFrozen(t *testing.T) {
	root := NewBudgetPool("task", "task", BudgetVector{Experiments: 50})
	if err := root.Freeze(); err != nil {
		t.Fatalf("冻结失败：%v", err)
	}

	snap := root.Snapshot()
	if !snap.Frozen {
		t.Fatal("快照应记录冻结状态")
	}

	restored, err := RestoreBudgetPool(snap)
	if err != nil {
		t.Fatalf("恢复失败：%v", err)
	}
	if !restored.IsFrozen() {
		t.Error("恢复后应保持冻结状态")
	}
	if _, err := restored.Reserve(BudgetVector{Experiments: 1}); err == nil {
		t.Error("恢复后的冻结池仍应拒绝预占")
	}
}

// TestBudgetSnapshot_RejectsCorrupt 验证损坏快照被拒绝。
//
// 静默接受不一致的快照，等于让账本失去约束力：
// Consumed > Limit 这种明显矛盾的状态被接受后，
// 后续所有可用量计算都是负数。
func TestBudgetSnapshot_RejectsCorrupt(t *testing.T) {
	cases := []struct {
		name string
		snap BudgetSnapshot
	}{
		{
			name: "已消耗超过上限",
			snap: BudgetSnapshot{
				PoolID: "p", Limit: BudgetVector{Experiments: 10},
				Consumed: BudgetVector{Experiments: 20},
			},
		},
		{
			name: "预占超过上限",
			snap: BudgetSnapshot{
				PoolID: "p", Limit: BudgetVector{Experiments: 10},
				Reserved: BudgetVector{Experiments: 20},
			},
		},
		{
			name: "子池额度之和超过父池",
			snap: BudgetSnapshot{
				PoolID: "p", Limit: BudgetVector{Experiments: 10},
				Children: []BudgetSnapshot{
					{PoolID: "c1", Limit: BudgetVector{Experiments: 8}},
					{PoolID: "c2", Limit: BudgetVector{Experiments: 8}},
				},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := RestoreBudgetPool(c.snap); err == nil {
				t.Error("损坏快照应被拒绝")
			}
		})
	}
}

// TestGroupApplication_Persisted 验证组决策落库。
//
// 不落库的话：重启后 groupLog 为空，同一份组决策被重新处理时
// 幂等失效 —— 连续无改进计数 +2，最优候选可能被退步组覆盖。
func TestGroupApplication_Persisted(t *testing.T) {
	db := openEvolutionTestDB(t)

	repo := NewGroupApplicationRepo(db)
	app := GroupApplication{
		RunID:           "evo_1",
		GroupID:         "grp_1",
		GroupNo:         1,
		Decision:        GroupConfirmed,
		BestCandidateID: "cand_1",
		AppliedAt:       time.Now(),
		IdempotencyKey:  "evolution_run|evo_1|1",
	}
	if err := repo.Save(app); err != nil {
		t.Fatalf("落库失败：%v", err)
	}

	// 读回 —— 必须从库里读，不能只看传进去的那个对象。
	//
	// 第一版用的是 `got[0]`，但它来自 repo.Load（已是从库里读的），
	// 所以这条其实是有效的。真正的问题是变异测试里替换的位置
	// 在 ApplyGroupDecision 而不是 repo.Save —— 两处都写 BestCandidateID，
	// 改一处另一处仍在兜着。
	//
	// 这里额外直接查原始行，绕过 Load 的字段映射，
	// 确保「落库的那一刻就写对了」而不只是「映射层看起来对」。
	var raw struct {
		BestCandidateID string
		Decision        string
	}
	if err := db.Raw("SELECT best_candidate_id, decision FROM evolution_group_applications WHERE run_id = ?", "evo_1").Scan(&raw).Error; err != nil {
		t.Fatalf("原始查询失败：%v", err)
	}
	if raw.BestCandidateID != "cand_1" {
		t.Errorf("库里 best_candidate_id 应为 cand_1，实际 %q", raw.BestCandidateID)
	}
	if raw.Decision != string(GroupConfirmed) {
		t.Errorf("库里 decision 应为 CONFIRMED，实际 %q", raw.Decision)
	}

	got, err := repo.Load("evo_1")
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if len(got) != 1 {
		t.Fatalf("应读回 1 条，实际 %d", len(got))
	}
	if got[0].GroupID != "grp_1" || got[0].Decision != GroupConfirmed {
		t.Errorf("内容不符：%+v", got[0])
	}
	if got[0].BestCandidateID != "cand_1" {
		t.Errorf("最优候选应保留，实际 %q", got[0].BestCandidateID)
	}
}

// TestGroupApplication_DuplicateRejected 验证同一幂等键只能落一条。
//
// 消息重投、重试、并发消费都可能让同一份决策被处理两次。
// 数据库层唯一约束是最后一道防线 —— 应用层幂等写错了能兜住。
func TestGroupApplication_DuplicateRejected(t *testing.T) {
	db := openEvolutionTestDB(t)
	repo := NewGroupApplicationRepo(db)

	app := GroupApplication{
		RunID: "evo_1", GroupID: "grp_1", GroupNo: 1,
		Decision: GroupConfirmed, AppliedAt: time.Now(),
		IdempotencyKey: "evolution_run|evo_1|1",
	}
	if err := repo.Save(app); err != nil {
		t.Fatalf("首次落库失败：%v", err)
	}

	// 同幂等键再落一次
	app2 := app
	app2.GroupNo = 99 // 内容改了一点，但幂等键相同
	err := repo.Save(app2)
	if err == nil {
		t.Error("同幂等键的重复落库应被拒绝")
	}

	// 库里仍只有一条
	got, _ := repo.Load("evo_1")
	if len(got) != 1 {
		t.Errorf("库里应仍只有 1 条，实际 %d", len(got))
	}
}

// TestGroupLog_RestoredFromDB 验证重启后 groupLog 从库里恢复。
//
// 这是幂等的前提：进程重启后若不恢复已应用记录，
// 重投的组决策会被当成「第一次」再应用一遍。
func TestGroupLog_RestoredFromDB(t *testing.T) {
	db := openEvolutionTestDB(t)
	repo := NewGroupApplicationRepo(db)

	// 模拟重启前应用了一组
	run1 := &EvolutionRun{ID: "evo_r1", State: EvolutionStateRunning}
	run1.attachGroupLog(NewGroupApplicationRepo(db))

	// 必须显式填 Decision：它没有构造函数，零值是 ""。
	// 第一版漏了这行，落库的 decision 是空串，
	// 重放时 applyGroupDecision 落不到任何 case，最优候选自然重建不出来 ——
	// 是测试缺陷，不是实现问题。
	res1 := HypothesisGroupResult{
		GroupID: "grp_1", Decision: GroupConfirmed,
		CandidateCount: 3, CompletedCount: 3,
		AcceptedCount: 1, BestCandidateID: "cand_1",
		ContinuationRequest: RequestNextGroup,
	}
	run1.ApplyGroupDecision(res1)

	// 模拟重启：新对象 + 从库恢复
	run2 := &EvolutionRun{ID: "evo_r1", State: EvolutionStateRunning}
	run2.attachGroupLog(repo)
	if err := run2.RestoreGroupLog(); err != nil {
		t.Fatalf("恢复组日志失败：%v", err)
	}

	// 恢复后重投同一组：必须幂等
	run2.ApplyGroupDecision(res1)

	// 连续无改进计数不能被 +2
	if run2.ConsecutiveNoImprovement != 0 {
		t.Errorf("CONFIRMED 组不应计入无改进，实际 %d", run2.ConsecutiveNoImprovement)
	}
	// 全局最优必须由 Evaluator 单独推进（§4.1），重放不推进它。
	//
	// 这里曾断言 `BestCandidateID == "cand_1"`，而那是旧语义：
	// applyGroupDecision 直接赋值。现在重放只恢复「哪些组已应用」
	// 与「本组证据」，全局最优留在库里由 Evaluator 凭据恢复 ——
	// 两者分开，才能回答「这个最优是谁判的」。
	if run2.BestCandidateID != "" {
		t.Errorf("重放不应推进全局最优（需 Evaluator 凭据），实际 %q", run2.BestCandidateID)
	}
	// 但本组证据必须重建
	if got := run2.Evidence.GroupBest["grp_1"].CandidateID; got != "cand_1" {
		t.Errorf("重放应重建本组最佳 cand_1，实际 %q", got)
	}
	// 库里仍只有一条
	apps, _ := repo.Load("evo_r1")
	if len(apps) != 1 {
		t.Errorf("库里应只有 1 条应用记录，实际 %d", len(apps))
	}
}

// TestRecoverInFlightGroup 验证进行中组的恢复动作。
//
// 三种情况必须分清：
//
//	DISPATCHED 无决策  → 重投同一 GroupID（不能新建组号）
//	已决策未应用       → 重新应用（靠幂等兜住）
//	无法确认完整性     → 作废为 INCONCLUSIVE（**不是** REJECTED）
func TestRecoverInFlightGroup(t *testing.T) {
	m := statemachine.New()

	// 情况一：已派发但无决策
	run := &EvolutionRun{
		ID: "evo_1", State: EvolutionStateRunning,
		CurrentGroupNo: 3, CurrentGroupID: "grp_3",
		InFlightGroup: &InFlightGroup{
			GroupID: "grp_3", GroupNo: 3, Status: GroupDispatched,
		},
	}
	act := run.RecoverInFlightGroup()
	if act.Kind != RecoveryRedispatch {
		t.Errorf("DISPATCHED 无决策应重投，实际 %s", act.Kind)
	}
	if act.GroupID != "grp_3" {
		t.Errorf("重投必须用同一 GroupID，实际 %q", act.GroupID)
	}
	if act.GroupNo != 3 {
		t.Errorf("重投必须用同一组号，实际 %d", act.GroupNo)
	}

	// 情况二：已决策未应用
	run.InFlightGroup.Status = GroupConsuming
	run.InFlightGroup.PendingResult = &HypothesisGroupResult{
		GroupID: "grp_3", CandidateCount: 2, CompletedCount: 2,
		AcceptedCount: 1, BestCandidateID: "cand_x",
	}
	act = run.RecoverInFlightGroup()
	if act.Kind != RecoveryReapply {
		t.Errorf("已决策未应用应重新应用，实际 %s", act.Kind)
	}
	if act.PendingResult == nil || act.PendingResult.BestCandidateID != "cand_x" {
		t.Error("重新应用必须带上原决策内容")
	}

	// 情况三：无法确认完整性
	run.InFlightGroup.Status = GroupConsuming
	run.InFlightGroup.PendingResult = nil
	act = run.RecoverInFlightGroup()
	if act.Kind != RecoveryVoid {
		t.Errorf("无法确认时应作废，实际 %s", act.Kind)
	}
	// 作废必须归为 INCONCLUSIVE 而不是 REJECTED
	if act.Decision != GroupInconclusive {
		t.Errorf("作废应归为 INCONCLUSIVE（不计入无改进），实际 %s", act.Decision)
	}

	// 情况四：没有进行中的组
	run.InFlightGroup = nil
	act = run.RecoverInFlightGroup()
	if act.Kind != RecoveryNone {
		t.Errorf("无进行中组时应为 NONE，实际 %s", act.Kind)
	}
	_ = m
}

// openEvolutionTestDB 打开测试库并只迁移 ①-B 相关表。
//
// 只迁移本包关心的表：与其他包的 persist 测试并行时，
// 全量 Migrate + TRUNCATE 会互相清数据。
func openEvolutionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := store.Open(store.TestDSNDomain)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过：%v", err)
	}
	// N29：同 openEventTestDB —— 只开不关会累积连接池。
	closeTestDB(t, db)
	if err := db.AutoMigrate(&model.EvolutionGroupApplication{}); err != nil {
		t.Fatalf("Migrate 失败：%v", err)
	}
	if err := db.Exec("TRUNCATE TABLE evolution_group_applications").Error; err != nil {
		t.Fatalf("TRUNCATE 失败：%v", err)
	}
	return db
}

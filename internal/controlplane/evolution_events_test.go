package controlplane

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"rsi-platform/internal/model"
	"rsi-platform/internal/statemachine"
	"rsi-platform/internal/store"
)

// ============================================================
// PR-4.5：持久化事件与审计
//
// 前四个 PR 把状态机、裁决、暂停、恢复都做完了，
// 但「事件如何按序落库、如何防重复、如何防并发」还没定。
//
// 这一节定三件事：
//
//	① event_seq 在同一 run 内严格单调递增
//	② 幂等键由存储层按真实 seq 生成（判定层留空）
//	③ 并发推进同一 run 只有一个事务成功
//
// 三条任一缺失，审计链就不成立 —— 而审计链是「事后能不能
// 说清发生了什么」的唯一依据。
// ============================================================

// TestEvolutionEvent_PersistedWithSeq 验证事件按序落库。
//
// seq 必须由存储层分配：判定层不知道「这是第几次迁移」。
// 让它填 0 的话，同一实体反复暂停/恢复会得到相同键，
// 第二次暂停被静默丢弃 —— 界面显示成功，任务还在跑。
func TestEvolutionEvent_PersistedWithSeq(t *testing.T) {
	db := openEventTestDB(t)
	repo := NewEvolutionEventRepo(db)

	// 模拟三次迁移
	for i := 0; i < 3; i++ {
		ev := statemachine.TransitionRecord{
			EntityType: statemachine.EntityEvolutionRun,
			EntityID:   "evo_1",
			From:       "INIT", To: "RUNNING",
			Actor:     statemachine.Actor{Kind: statemachine.ActorSystem, ID: "ctrl"},
			EventKind: statemachine.EventNormal,
		}
		if _, err := repo.Append(ev); err != nil {
			t.Fatalf("第 %d 次落库失败：%v", i+1, err)
		}
	}

	events, err := repo.Load("evolution_run", "evo_1")
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if len(events) != 3 {
		t.Fatalf("应有 3 条事件，实际 %d", len(events))
	}

	// seq 必须从 1 开始。
	//
	// 单独断言起始值而不只看「递增」：
	// 0,1,2 也是严格递增的，但 0 在业务上无意义 ——
	// 「第 0 次迁移」不存在，且 seq=0 会被误认为「还没迁移过」。
	if events[0].Seq != 1 {
		t.Errorf("首条事件的 seq 应为 1，实际 %d", events[0].Seq)
	}

	// seq 必须严格递增（步长恰为 1）
	for i := 1; i < len(events); i++ {
		if events[i].Seq != events[i-1].Seq+1 {
			t.Errorf("seq 必须严格递增且步长为 1（第 %d 条 %d，前一条 %d）",
				i+1, events[i].Seq, events[i-1].Seq)
		}
	}

	// 幂等键必须由存储层补齐
	for _, e := range events {
		if e.IdempotencyKey == "" {
			t.Errorf("seq=%d 的事件缺幂等键", e.Seq)
		}
		want := statemachine.IdempotencyKey(e.EntityType, e.EntityID, e.Seq)
		if e.IdempotencyKey != want {
			t.Errorf("幂等键应为 %q，实际 %q", want, e.IdempotencyKey)
		}
	}
}

// TestEvolutionEvent_SeqScopedPerEntity 验证 seq 在实体内独立编号。
//
// 两个不同实体各自从 1 开始，互不影响 ——
// 全局自增的话，两条不同任务的事件 seq 会交错，
// 「这个任务的第 2 次迁移」就无法定位。
func TestEvolutionEvent_SeqScopedPerEntity(t *testing.T) {
	db := openEventTestDB(t)
	repo := NewEvolutionEventRepo(db)

	mk := func(id string) statemachine.TransitionRecord {
		return statemachine.TransitionRecord{
			EntityType: statemachine.EntityEvolutionRun, EntityID: id,
			From: "INIT", To: "RUNNING",
			Actor: statemachine.Actor{Kind: statemachine.ActorSystem},
		}
	}
	// evo_1 两次，evo_2 一次（交错写入）
	if _, err := repo.Append(mk("evo_1")); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Append(mk("evo_2")); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Append(mk("evo_1")); err != nil {
		t.Fatal(err)
	}

	ev1, _ := repo.Load(statemachine.EntityEvolutionRun, "evo_1")
	ev2, _ := repo.Load(statemachine.EntityEvolutionRun, "evo_2")

	if len(ev1) != 2 {
		t.Fatalf("evo_1 应有 2 条，实际 %d", len(ev1))
	}
	if len(ev2) != 1 {
		t.Fatalf("evo_2 应有 1 条，实际 %d", len(ev2))
	}
	// evo_1 的 seq 应为 1、2
	if ev1[0].Seq != 1 || ev1[1].Seq != 2 {
		t.Errorf("evo_1 的 seq 应为 1,2，实际 %d,%d", ev1[0].Seq, ev1[1].Seq)
	}
	// evo_2 的 seq 应为 1（不受 evo_1 影响）
	if ev2[0].Seq != 1 {
		t.Errorf("evo_2 的 seq 应为 1，实际 %d", ev2[0].Seq)
	}
}

// TestEvolutionEvent_ConcurrentOnlyOneWins 验证并发推进只有一个成功。
//
// 两个调度器同时推进同一 run（双 master、重试与定时任务撞车）：
// 不做保护会写出两条同 seq 的事件，审计链出现分叉 ——
// 之后无论怎么回放都对不上真实状态。
func TestEvolutionEvent_ConcurrentOnlyOneWins(t *testing.T) {
	db := openEventTestDB(t)
	repo := NewEvolutionEventRepo(db)

	mk := func() statemachine.TransitionRecord {
		return statemachine.TransitionRecord{
			EntityType: statemachine.EntityEvolutionRun, EntityID: "evo_race",
			From: "RUNNING", To: "PAUSED",
			Actor:     statemachine.Actor{Kind: statemachine.ActorUser, ID: "u1"},
			EventKind: statemachine.EventPause,
		}
	}

	// 8 个 goroutine 同时追加同一条迁移（同一个 expectedSeq）
	const workers = 8
	type result struct {
		seq int64
		err error
	}
	ch := make(chan result, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		go func() {
			<-start
			seq, err := repo.AppendOptimistic(mk(), 0) // 期望当前 seq=0
			ch <- result{seq, err}
		}()
	}
	close(start)

	okCount := 0
	for i := 0; i < workers; i++ {
		r := <-ch
		if r.err == nil {
			okCount++
		}
	}

	if okCount != 1 {
		t.Errorf("并发推进应只有 1 个成功，实际 %d 个", okCount)
	}

	// 库里只有一条
	events, _ := repo.Load(statemachine.EntityEvolutionRun, "evo_race")
	if len(events) != 1 {
		t.Errorf("库里应只有 1 条事件，实际 %d", len(events))
	}
}

// TestEvolutionEvent_OptimisticSeqRejectsStale 验证过期 seq 被拒。
//
// 拿旧 seq 来写（说明本地状态已落后）必须失败，
// 否则一个卡住的调度器恢复后会用它手里的旧 seq 覆盖新状态。
func TestEvolutionEvent_OptimisticSeqRejectsStale(t *testing.T) {
	db := openEventTestDB(t)
	repo := NewEvolutionEventRepo(db)

	mk := func() statemachine.TransitionRecord {
		return statemachine.TransitionRecord{
			EntityType: statemachine.EntityEvolutionRun, EntityID: "evo_stale",
			From: "RUNNING", To: "PAUSED",
			Actor: statemachine.Actor{Kind: statemachine.ActorUser},
		}
	}

	// 先写一条（seq 变成 1）
	if _, err := repo.AppendOptimistic(mk(), 0); err != nil {
		t.Fatalf("首次写入失败：%v", err)
	}

	// 再用 expectedSeq=0 写 —— 已过期
	if _, err := repo.AppendOptimistic(mk(), 0); err == nil {
		t.Error("过期 seq 应被拒绝")
	}

	// 用 expectedSeq=1 写 —— 正确
	if _, err := repo.AppendOptimistic(mk(), 1); err != nil {
		t.Errorf("正确 seq 应被接受：%v", err)
	}
}

// TestEvolutionEvent_TerminalNoMoreTransitions 验证终态后不再产生事件。
//
// 终态后若还能写迁移事件，审计链会显示「任务已完成之后又迁移了」——
// 而那次迁移没有对应任何真实动作，让人误以为有 Bug 或有人篡改。
func TestEvolutionEvent_TerminalNoMoreTransitions(t *testing.T) {
	db := openEventTestDB(t)
	repo := NewEvolutionEventRepo(db)
	m := statemachine.New()

	// 先走到 COMPLETED（INIT → RUNNING → COMPLETED）
	run := &EvolutionRun{ID: "evo_term", State: EvolutionStateInit}
	if _, err := run.TransitionTo(m, EvolutionStateRunning,
		statemachine.Actor{Kind: statemachine.ActorSystem}, statemachine.EventNormal); err != nil {
		t.Fatal(err)
	}
	if _, err := run.TransitionTo(m, EvolutionStateCompleted,
		statemachine.Actor{Kind: statemachine.ActorSystem}, statemachine.EventNormal); err != nil {
		t.Fatal(err)
	}

	// 落库这两次
	for _, rec := range []struct{ from, to string }{
		{"INIT", "RUNNING"}, {"RUNNING", "COMPLETED"},
	} {
		if _, err := repo.Append(statemachine.TransitionRecord{
			EntityType: statemachine.EntityEvolutionRun, EntityID: "evo_term",
			From: rec.from, To: rec.to,
			Actor: statemachine.Actor{Kind: statemachine.ActorSystem},
		}); err != nil {
			t.Fatalf("落库 %s→%s 失败：%v", rec.from, rec.to, err)
		}
	}

	// 终态后尝试迁移 —— 判定层就应拒绝
	if _, err := run.TransitionTo(m, EvolutionStateRunning,
		statemachine.Actor{Kind: statemachine.ActorSystem}, statemachine.EventNormal); err == nil {
		t.Fatal("终态后不应允许迁移")
	}

	// 库里仍是 2 条
	events, _ := repo.Load(statemachine.EntityEvolutionRun, "evo_term")
	if len(events) != 2 {
		t.Errorf("终态后不应产生新事件，实际 %d 条", len(events))
	}
}

// TestEvolutionEvent_CarriesAuditFields 验证审计字段完整。
//
// 需求文档第 12 条要求所有判断可审计。一条记录必须能独立回答：
// 谁（Actor）、因为什么（EventKind）、从哪到哪（From/To）、
// 第几次（Seq）、如何去重（IdempotencyKey）。
func TestEvolutionEvent_CarriesAuditFields(t *testing.T) {
	db := openEventTestDB(t)
	repo := NewEvolutionEventRepo(db)

	before := time.Now()
	if _, err := repo.Append(statemachine.TransitionRecord{
		EntityType: statemachine.EntityEvolutionRun, EntityID: "evo_audit",
		From: "RUNNING", To: "PAUSED",
		Actor:     statemachine.Actor{Kind: statemachine.ActorUser, ID: "alice", Note: "发现问题要介入"},
		EventKind: statemachine.EventPause,
	}); err != nil {
		t.Fatalf("落库失败：%v", err)
	}

	events, _ := repo.LoadWithTime(statemachine.EntityEvolutionRun, "evo_audit")
	if len(events) != 1 {
		t.Fatalf("应有 1 条，实际 %d", len(events))
	}
	e := events[0]

	if e.Actor.Kind != statemachine.ActorUser || e.Actor.ID != "alice" {
		t.Errorf("发起方应完整保留，实际 %+v", e.Actor)
	}
	if e.Actor.Note != "发现问题要介入" {
		t.Errorf("人工操作的原因必须保留（审计要还原意图），实际 %q", e.Actor.Note)
	}
	if e.EventKind != statemachine.EventPause {
		t.Errorf("事件类型应为 PAUSE，实际 %s", e.EventKind)
	}
	if e.From != "RUNNING" || e.To != "PAUSED" {
		t.Errorf("迁移应为 RUNNING→PAUSED，实际 %s→%s", e.From, e.To)
	}
	if e.CreatedAt.Before(before.Add(-time.Second)) {
		t.Error("必须记录创建时间")
	}
}

// openEventTestDB 打开测试库并只迁移事件表。
func openEventTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := store.Open(store.TestDSNDomain)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过：%v", err)
	}
	// N29：连接池必须归还。此前只开不关，每跑一次本包就多一个池连 rsi_test_domain；
	// 与别的包并行时这些池一起压库，让 `TestEvolutionEvent_PersistedWithSeq` 随机 flake。
	// 跨进程互斥（testmain 的咨询锁）只保护 rsi_test_cp，对 rsi_test_domain 无效。
	closeTestDB(t, db)
	if err := db.AutoMigrate(&model.EvolutionEvent{}); err != nil {
		t.Fatalf("Migrate 失败：%v", err)
	}
	if err := db.Exec("TRUNCATE TABLE evolution_events").Error; err != nil {
		t.Fatalf("TRUNCATE 失败：%v", err)
	}
	return db
}

// TestEvolutionEvent_AppendConcurrentNoDuplicateSeq 验证纯 Append 并发下 seq 不重复。
//
// 为什么要单独测 Append（而不是只测 AppendOptimistic）：
//
//	AppendOptimistic 的 expectedSeq 检查本身就能挡住并发 ——
//	即使去掉行锁，也只有第一个事务的检查会通过。
//	所以那个测试证明的是「乐观检查有效」，不是「行锁有效」。
//
//	Append 没有任何应用层检查，完全依赖存储层的
//	「读最大 seq + 插入」在同一临界区。去掉行锁后，
//	多个事务会读到相同的 max，各自 +1 后插入 ——
//	唯一约束会在第二个上报错，但那时已经能看出是并发冲突了。
//
//	这条测试直接断言「全部成功且 seq 全不重复」：
//	有行锁时必然成立；没有行锁时必然出现重复或失败。
func TestEvolutionEvent_AppendConcurrentNoDuplicateSeq(t *testing.T) {
	db := openEventTestDB(t)
	repo := NewEvolutionEventRepo(db)

	const workers = 8
	errs := make(chan error, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		go func() {
			<-start
			_, err := repo.Append(statemachine.TransitionRecord{
				EntityType: statemachine.EntityEvolutionRun, EntityID: "evo_append_race",
				From: "INIT", To: "RUNNING",
				Actor: statemachine.Actor{Kind: statemachine.ActorSystem},
			})
			errs <- err
		}()
	}
	close(start)

	failCount := 0
	for i := 0; i < workers; i++ {
		if err := <-errs; err != nil {
			failCount++
		}
	}
	if failCount > 0 {
		t.Errorf("%d 个并发 Append 全部应成功（存储层应保证 seq 分配原子），实际失败 %d 个", workers, failCount)
	}

	events, _ := repo.Load(statemachine.EntityEvolutionRun, "evo_append_race")
	if len(events) != workers {
		t.Fatalf("应有 %d 条事件，实际 %d", workers, len(events))
	}
	// seq 必须唯一
	seen := map[int64]bool{}
	for _, e := range events {
		if seen[e.Seq] {
			t.Errorf("seq %d 重复 —— 行锁未生效", e.Seq)
		}
		seen[e.Seq] = true
	}
}

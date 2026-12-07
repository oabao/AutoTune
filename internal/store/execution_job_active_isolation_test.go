package store

// 本文件覆盖 P4 F10 T04：隔离查询层（ListActiveIsolation / ListIsolationRecordsByWorker）。
//
// # 两个查询为什么要分开
//
// 它们的消费者与语义完全不同，合并成一个「带开关的查询」会让两边都不敢改：
//
//	ListActiveIsolation         → 调度门禁。只要「当前生效」的：
//	                              未解除 **且** 未过期。多一条会让干净 worker 被拦，
//	                              少一条会让脏实例继续接活 —— 方向相反的两种错误。
//	ListIsolationRecordsByWorker → 展示与追溯。要**含已解除**的：
//	                              否则「这条为什么被解除过」永远无法证明。
//
// # 时间下界为什么由调用方传入
//
// 「生效超时」（24h）是部署配置。store 层如果自己读它，就等于把配置知识写进 SQL，
// 改超时值要改查询。所以下界算好传进来，传 0 表示不设下界（纯人工解除）。
//
// ★ 单位是 Unix 毫秒，与 isolation_since 一致。传秒会让比较恒成立 ⇒ 自动解除静默失效。

import (
	"fmt"
	"testing"
	"time"

	"rsi-platform/internal/model"
)

// setSince 直接把 isolation_since 改成指定值。
//
// 走原始 UPDATE 而不是 SaveExecutionJob：后者会把起算时刻钉在「现在」，
// 而本文件要测的正是「起算时刻与下界的相对关系」，必须能任意摆布它。
func setSince(t *testing.T, repo *Repository, jobID string, since int64) {
	t.Helper()
	if err := repo.db.Model(&model.ExecutionJob{}).
		Where("job_id = ?", jobID).
		UpdateColumn("isolation_since", since).Error; err != nil {
		t.Fatalf("设置 %s 的 isolation_since: %v", jobID, err)
	}
}

// releaseJob 把一条记录标记为已解除。
func releaseJob(t *testing.T, repo *Repository, jobID string, at int64, by, reason string) {
	t.Helper()
	if err := repo.db.Model(&model.ExecutionJob{}).
		Where("job_id = ?", jobID).
		UpdateColumns(map[string]interface{}{
			"isolation_released_at":    at,
			"isolation_released_by":    by,
			"isolation_release_reason": reason,
		}).Error; err != nil {
		t.Fatalf("解除 %s: %v", jobID, err)
	}
}

// jobIDs 取记录集合的 JobID 列表（保持返回顺序）。
func jobIDs(rows []model.ExecutionJob) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.JobID)
	}
	return out
}

// TestListActiveIsolationExcludesReleased 覆盖 T04 验收断言 1。
//
// 同一 worker 三条隔离记录、其中一条已解除 ⇒ 生效集合必须是 2 条。
//
// 多返回那一条已解除的，会让一个已经人工确认恢复的 worker 被永久拦在门外 ——
// 而这正是 F10 要修的「解除无效」。
func TestListActiveIsolationExcludesReleased(t *testing.T) {
	repo := newTestRepo(t)

	for _, id := range []string{"iso-a", "iso-b", "iso-c"} {
		rec := dirtyJob(id)
		rec.WorkerID = "w-1"
		saveJob(t, repo, rec)
	}
	releaseJob(t, repo, "iso-c", 1790000000000, "alice", "人工确认环境已恢复")

	got, err := repo.ListActiveIsolation(0, 100)
	if err != nil {
		t.Fatalf("ListActiveIsolation: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("生效隔离应为 2 条，实际 %d 条：%v", len(got), jobIDs(got))
	}
	for _, r := range got {
		if r.JobID == "iso-c" {
			t.Fatal("已解除的记录不能出现在生效集合里（解除被无视，worker 永久被拦）")
		}
	}
}

// TestListIsolationRecordsByWorkerIncludesReleasedAndOrdersBySince 覆盖 T04 验收断言 2。
//
// 同一 worker 三条记录（含一条已解除）⇒ 返回 3 条，按 isolation_since 倒序。
//
// 倒序不是审美问题：UI 上说「最近一次污染」取的就是第一条。
// 顺序不对会让页面显示一个更早的起算时刻，隔离时长看起来比实际更长。
func TestListIsolationRecordsByWorkerIncludesReleasedAndOrdersBySince(t *testing.T) {
	repo := newTestRepo(t)

	for _, id := range []string{"hist-a", "hist-b", "hist-c"} {
		rec := dirtyJob(id)
		rec.WorkerID = "w-2"
		saveJob(t, repo, rec)
	}
	// 造出可判定的先后：b 最晚、c 居中、a 最早。
	setSince(t, repo, "hist-a", 1000)
	setSince(t, repo, "hist-b", 3000)
	setSince(t, repo, "hist-c", 2000)
	releaseJob(t, repo, "hist-c", 1790000000000, "bob", "历史记录：已解除")

	got, err := repo.ListIsolationRecordsByWorker("w-2")
	if err != nil {
		t.Fatalf("ListIsolationRecordsByWorker: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("历史记录应含已解除的共 3 条，实际 %d 条：%v", len(got), jobIDs(got))
	}

	want := []string{"hist-b", "hist-c", "hist-a"} // isolation_since 3000 > 2000 > 1000
	for i, id := range want {
		if got[i].JobID != id {
			t.Fatalf("第 %d 条应为 %s，实际 %s（应按 isolation_since 倒序）", i, id, got[i].JobID)
		}
	}

	// 另一个 worker 的记录不得混进来。
	other := dirtyJob("hist-other")
	other.WorkerID = "w-9"
	saveJob(t, repo, other)
	again, err := repo.ListIsolationRecordsByWorker("w-2")
	if err != nil {
		t.Fatalf("ListIsolationRecordsByWorker: %v", err)
	}
	if len(again) != 3 {
		t.Fatalf("按 worker 过滤失效：期望 3 条，实际 %d 条", len(again))
	}
}

// TestListActiveIsolationRespectsTimeLowerBound 覆盖 T05 依赖的时间下界语义。
//
// 这是「超时自己生效、不等人开页面」的底层能力：
//
//	since = now-25h、下界 = now-24h ⇒ 已过期 ⇒ 不进生效集合（门禁放行）
//	since = now-1h 、下界 = now-24h ⇒ 未过期 ⇒ 进生效集合（门禁拦住）
//
// 若单位写错（秒 vs 毫秒），下界会小 1000 倍，于是**所有**记录都判未过期 ——
// 自动解除静默失效且没有任何报错。这条测试就是防这个的。
func TestListActiveIsolationRespectsTimeLowerBound(t *testing.T) {
	repo := newTestRepo(t)

	const hourMs = int64(time.Hour / time.Millisecond)
	now := nowMillis()

	for _, id := range []string{"ttl-expired", "ttl-active"} {
		rec := dirtyJob(id)
		rec.WorkerID = "w-3"
		saveJob(t, repo, rec)
	}
	setSince(t, repo, "ttl-expired", now-25*hourMs)
	setSince(t, repo, "ttl-active", now-1*hourMs)

	sinceAfter := now - 24*hourMs // = time.Now().Add(-24h).UnixMilli()
	got, err := repo.ListActiveIsolation(sinceAfter, 100)
	if err != nil {
		t.Fatalf("ListActiveIsolation: %v", err)
	}

	listed := map[string]bool{}
	for _, r := range got {
		listed[r.JobID] = true
	}
	if listed["ttl-expired"] {
		t.Fatal("25h 前开始隔离、超时 24h ⇒ 应判已过期（否则自动解除永不生效）")
	}
	if !listed["ttl-active"] {
		t.Fatal("1h 前开始隔离、超时 24h ⇒ 应仍在生效集合内（否则门禁漏放脏实例）")
	}

	// 关闭自动解除（下界 0）⇒ 已过期那条也必须回来，隔离只能人工解除。
	all, err := repo.ListActiveIsolation(0, 100)
	if err != nil {
		t.Fatalf("ListActiveIsolation(0): %v", err)
	}
	allListed := map[string]bool{}
	for _, r := range all {
		allListed[r.JobID] = true
	}
	if !allListed["ttl-expired"] {
		t.Fatal("下界为 0（关闭自动解除）时，过期记录仍算隔离中，实际被排除了")
	}
}

// TestListActiveIsolationKeepsUnknownStartIsolated 锁定一个刻意的安全取向。
//
// isolation_since = 0 表示**不知道**何时开始脏（T03 之前落库的历史行，迁移后就是 0）。
//
// 「不知道起算时刻」≠「已经过期」。把它当过期处理会直接放行一个可能仍脏的实例，
// 属于不安全方向；正确做法是让它留在生效集合里，等人工解除。
//
// 这条测试是那个取值的守门人：将来若有人把判据简化成 `isolation_since > sinceAfter`
// （漏掉 `= 0` 分支），历史脏实例会被静默放行，而这里会立刻红。
func TestListActiveIsolationKeepsUnknownStartIsolated(t *testing.T) {
	repo := newTestRepo(t)

	rec := dirtyJob("legacy-unknown-start")
	rec.WorkerID = "w-4"
	saveJob(t, repo, rec)
	// 模拟 T03 迁移后的历史行：起算时刻未知。
	setSince(t, repo, "legacy-unknown-start", 0)

	const hourMs = int64(time.Hour / time.Millisecond)
	sinceAfter := nowMillis() - 24*hourMs

	got, err := repo.ListActiveIsolation(sinceAfter, 100)
	if err != nil {
		t.Fatalf("ListActiveIsolation: %v", err)
	}
	for _, r := range got {
		if r.JobID == "legacy-unknown-start" {
			return
		}
	}
	t.Fatal("起算时刻未知（0）的历史隔离记录被当成已过期放行了：" +
		"这会把可能仍脏的实例重新投入调度（不安全方向）")
}

// TestListActiveIsolationMatchesModelPredicate 覆盖 T04 验收断言 4。
//
// 16 组合表驱动：逐行比对「ListActiveIsolation 是否返回」==
// 「RollbackRequiresIsolation() && released_at == 0」。
//
// 分两轮：第一轮全部未解除（期望 == 判据），第二轮把一半标记为已解除
// （期望 == 判据 && 未解除）。第二轮才有意义 —— 只测第一轮无法发现
// 「released 过滤不存在」这种缺陷。
func TestListActiveIsolationMatchesModelPredicate(t *testing.T) {
	repo := newTestRepo(t)

	bools := []bool{false, true}
	type row struct {
		jobID                                 string
		attempted, succeeded, verified, dirty bool
		released                              bool
	}
	rows := make([]row, 0, 16)

	for _, attempted := range bools {
		for _, succeeded := range bools {
			for _, verified := range bools {
				for _, dirty := range bools {
					jobID := fmt.Sprintf("active16-%t-%t-%t-%t", attempted, succeeded, verified, dirty)
					rec := isolationJob(jobID, attempted, succeeded, verified, dirty)
					rec.WorkerID = "w-16"
					saveJob(t, repo, rec)
					rows = append(rows, row{
						jobID: jobID, attempted: attempted, succeeded: succeeded,
						verified: verified, dirty: dirty,
					})
				}
			}
		}
	}
	if len(rows) != 16 {
		t.Fatalf("组合数应为 16，实际 %d", len(rows))
	}

	check := func(phase string) {
		got, err := repo.ListActiveIsolation(0, 1000)
		if err != nil {
			t.Fatalf("%s ListActiveIsolation: %v", phase, err)
		}
		listed := map[string]bool{}
		for _, r := range got {
			listed[r.JobID] = true
		}

		for i, r := range rows {
			// 期望值只取自领域层判据 + 库内解除标记，不照 SQL 再抄一遍。
			probe := isolationJob(r.jobID, r.attempted, r.succeeded, r.verified, r.dirty)
			want := probe.RollbackRequiresIsolation() && !r.released
			if listed[r.jobID] != want {
				t.Errorf("%s 第 %d 行不一致：attempted=%t succeeded=%t verified=%t dirty=%t released=%t\n"+
					"  ListActiveIsolation 返回=%t，期望 %t",
					phase, i, r.attempted, r.succeeded, r.verified, r.dirty, r.released,
					listed[r.jobID], want)
			}
		}
	}

	check("未解除阶段")

	// 第二轮：把一半标记为已解除（挑 dirty=true 的那些）。
	for i := range rows {
		if rows[i].dirty {
			releaseJob(t, repo, rows[i].jobID, 1790000000000, "tester", "批量解除用于断言")
			rows[i].released = true
		}
	}
	check("部分已解除阶段")
}

// TestIsolationQueriesAgreeOnPredicate 防「同一个判据抄了多份、只改了其中一份」。
//
// ListJobsRequiringIsolation 里是内联字符串，两个新查询共用 isolationPredicate 常量。
// 两条路径当前必须等价：在**未解除**的数据上，ListJobsRequiringIsolation 的集合
// 应当与 ListActiveIsolation(0, ...) 完全一致。
//
// 没有这条，将来有人只改内联那份（或只改常量），两个出口就会给出不同的隔离名单，
// 而分别看各自的测试都是绿的。
func TestIsolationQueriesAgreeOnPredicate(t *testing.T) {
	repo := newTestRepo(t)

	for _, attempted := range []bool{false, true} {
		for _, succeeded := range []bool{false, true} {
			for _, verified := range []bool{false, true} {
				for _, dirty := range []bool{false, true} {
					jobID := fmt.Sprintf("agree-%t-%t-%t-%t", attempted, succeeded, verified, dirty)
					saveJob(t, repo, isolationJob(jobID, attempted, succeeded, verified, dirty))
				}
			}
		}
	}

	requiring, err := repo.ListJobsRequiringIsolation(1000)
	if err != nil {
		t.Fatalf("ListJobsRequiringIsolation: %v", err)
	}
	active, err := repo.ListActiveIsolation(0, 1000)
	if err != nil {
		t.Fatalf("ListActiveIsolation: %v", err)
	}

	left := map[string]bool{}
	for _, r := range requiring {
		left[r.JobID] = true
	}
	right := map[string]bool{}
	for _, r := range active {
		right[r.JobID] = true
	}

	if len(left) != len(right) {
		t.Fatalf("两个查询条数不一致：ListJobsRequiringIsolation=%d，ListActiveIsolation=%d"+
			"（判据副本已漂移）", len(left), len(right))
	}
	for id := range left {
		if !right[id] {
			t.Fatalf("记录 %s 只出现在 ListJobsRequiringIsolation，不在 ListActiveIsolation"+
				"（两处判据副本不一致）", id)
		}
	}
}

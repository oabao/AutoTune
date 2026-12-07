package store

// 本文件覆盖 P4 F10 T03：ExecutionJob 新增 4 个隔离生命周期列 + isolation_since 置位规则。
//
// # 一句话说清这四列在防什么
//
// 隔离的自动解除需要一个**起算基准**（IsolationSince），人工解除需要**留痕落点**
// （IsolationReleased*）。这两类事实都属于控制面，不属于 worker 的补报。
// 所以它们：
//
//	① 绝不进 SaveExecutionJob 的 DoUpdates（补报会冲掉起算时刻 / 清空解除标记）
//	② IsolationSince 只在「由非隔离转为隔离」时写一次，之后不可变
//
// 第 ② 条是自动解除的正确性前提：若每次补报都刷新起算时刻，
// 一个持续失败的实例会把基准不断推后 —— 隔离时长永远从头算，
// 自动解除永远等不到，池子照样被抽空（F10 要修的就是这个病）。
//
// 时间单位：IsolationSince 是 Unix **毫秒**；注意 CreatedAt/UpdatedAt 是 GORM
// autoCreateTime 的 Unix **秒**，两者不可相减（详见 model 字段注释）。

import (
	"testing"
	"time"

	"rsi-platform/internal/model"
)

// dirtyJob 造一条「尝试回滚但失败」的记录（满足 RollbackRequiresIsolation）。
func dirtyJob(jobID string) *model.ExecutionJob {
	return &model.ExecutionJob{
		JobID: jobID, Status: "FAILED",
		RollbackAttempted: true, RollbackSucceeded: false,
	}
}

// cleanJob 造一条「没有回滚能力」的记录（不满足 RollbackRequiresIsolation）。
func cleanJob(jobID string) *model.ExecutionJob {
	return &model.ExecutionJob{
		JobID: jobID, Status: "SUCCEEDED",
		RollbackAttempted: false, RollbackSucceeded: false,
	}
}

// settle 让两次保存落在不同的毫秒上。
//
// 没有这一步，「起算时刻不被刷新」的断言会退化成恒真：
// 两次保存若落在同一毫秒，值与不值都一样，测试什么也没证明。
func settle() { time.Sleep(3 * time.Millisecond) }

// TestSaveExecutionJobStampsIsolationSince 覆盖 T03 验收断言 1。
//
// 保存一条满足 RollbackRequiresIsolation() 的记录后，起算时刻必须被置上 ——
// 否则自动解除没有基准，隔离只能靠人工，池子会被永久占住。
func TestSaveExecutionJobStampsIsolationSince(t *testing.T) {
	repo := newTestRepo(t)

	before := nowMillis()
	saveJob(t, repo, dirtyJob("job-t03-stamp"))
	after := nowMillis()

	got := loadJob(t, repo, "job-t03-stamp")
	if got.IsolationSince == 0 {
		t.Fatal("T03 未实现：满足隔离条件的记录 isolation_since 仍为 0（自动解除没有起算基准）")
	}
	if got.IsolationSince < before || got.IsolationSince > after {
		t.Fatalf("isolation_since=%d 不在本次保存的时间窗 [%d,%d] 内", got.IsolationSince, before, after)
	}
}

// TestSaveExecutionJobLeavesIsolationSinceZeroWhenClean 覆盖 T03 验收断言 2。
//
// 干净记录不该有起算时刻：给它置位等于凭空制造一条隔离，
// T05 门禁会把所有纯参数化程序的 worker 全部拦下。
func TestSaveExecutionJobLeavesIsolationSinceZeroWhenClean(t *testing.T) {
	repo := newTestRepo(t)

	saveJob(t, repo, cleanJob("job-t03-clean"))

	got := loadJob(t, repo, "job-t03-clean")
	if got.IsolationSince != 0 {
		t.Fatalf("不满足隔离条件的记录 isolation_since 应为 0，实际 %d", got.IsolationSince)
	}
}

// TestSaveExecutionJobKeepsIsolationSinceOnRepeatSave 覆盖 T03 验收断言 3。
//
// 同一 JobID 二次保存（仍隔离）⇒ 起算时刻**等值**，不被刷新。
//
// 这是全组最重要的一条：它守的是「隔离时长」这个量的语义。
// 若每次都刷新，25h 前变脏的实例每次补报都会把基准推到当下，
// 于是永远「未过期」，自动解除形同不存在。
func TestSaveExecutionJobKeepsIsolationSinceOnRepeatSave(t *testing.T) {
	repo := newTestRepo(t)

	saveJob(t, repo, dirtyJob("job-t03-repeat"))
	first := loadJob(t, repo, "job-t03-repeat").IsolationSince
	if first == 0 {
		t.Fatal("前置条件不成立：首次保存未置位 isolation_since")
	}

	settle() // 保证两次保存落在不同毫秒，否则断言恒真

	saveJob(t, repo, dirtyJob("job-t03-repeat"))
	second := loadJob(t, repo, "job-t03-repeat").IsolationSince

	if second != first {
		t.Fatalf("起算时刻被刷新：首次 %d，补报后 %d（隔离时长被人为重算 ⇒ 自动解除永远等不到）", first, second)
	}
}

// TestSaveExecutionJobStampsIsolationSinceOnCleanToDirtyTransition 覆盖 T03 验收断言 4。
//
// 真实序列：首次回传 SUCCEEDED（未隔离）→ 之后补报回滚失败（变隔离）。
// 这正是 PRD 说的「不能复用 created_at 起算」的场景：created_at 早于污染时刻，
// 按它起算会偏早解除（不安全方向）。所以必须在**转为隔离的那一刻**置 since。
func TestSaveExecutionJobStampsIsolationSinceOnCleanToDirtyTransition(t *testing.T) {
	repo := newTestRepo(t)

	saveJob(t, repo, cleanJob("job-t03-transit"))
	if since := loadJob(t, repo, "job-t03-transit").IsolationSince; since != 0 {
		t.Fatalf("前置条件不成立：干净记录不该有起算时刻，实际 %d", since)
	}

	settle()
	saveJob(t, repo, dirtyJob("job-t03-transit"))

	got := loadJob(t, repo, "job-t03-transit")
	if got.IsolationSince == 0 {
		t.Fatal("由非隔离转为隔离时必须置位 isolation_since，实际仍为 0")
	}
	if !got.RollbackRequiresIsolation() {
		t.Fatal("前置条件不成立：该记录应当满足隔离条件")
	}
}

// TestSaveExecutionJobDoesNotOverwriteReleaseMarkers 覆盖 T03 验收断言 5。
//
// 已解除（released_at != 0）的记录再被补报一次，三列解除留痕**一律不变**。
//
// # 为什么这条最容易漏且后果最坏
//
// 「解除」是控制面上的一次人工决策（有人确认过环境已恢复）。
// worker 的补报只是重复投递同一次观测，它对「有没有被解除」一无所知 ——
// 它的 rec 里这三列是零值。若这三列进了 DoUpdates，一次重复投递就会
// 把人工解除悄悄抹掉，实例被重新隔离，而操作人看不到任何异常。
func TestSaveExecutionJobDoesNotOverwriteReleaseMarkers(t *testing.T) {
	repo := newTestRepo(t)

	const (
		releasedAt     = int64(1790000000000)
		releasedBy     = "alice"
		releaseReason  = "人工核验：磁盘已恢复，样本重跑通过"
	)

	released := dirtyJob("job-t03-released")
	released.IsolationReleasedAt = releasedAt
	released.IsolationReleasedBy = releasedBy
	released.IsolationReleaseReason = releaseReason
	saveJob(t, repo, released)

	sinceBefore := loadJob(t, repo, "job-t03-released").IsolationSince
	if sinceBefore == 0 {
		t.Fatal("前置条件不成立：该记录应先被置上起算时刻")
	}

	settle()
	// 模拟 worker 重复投递：同样的隔离事实，三个解除列是零值（它不知道被解除过）
	saveJob(t, repo, dirtyJob("job-t03-released"))

	got := loadJob(t, repo, "job-t03-released")
	if got.IsolationReleasedAt != releasedAt {
		t.Fatalf("解除时刻被覆盖：期望 %d，实际 %d", releasedAt, got.IsolationReleasedAt)
	}
	if got.IsolationReleasedBy != releasedBy {
		t.Fatalf("解除操作人被覆盖：期望 %q，实际 %q", releasedBy, got.IsolationReleasedBy)
	}
	if got.IsolationReleaseReason != releaseReason {
		t.Fatalf("解除原因被覆盖：期望 %q，实际 %q", releaseReason, got.IsolationReleaseReason)
	}
	// 顺带锁住起算时刻：解除不得改写它（改早会提前放行，改晚则无限延长）
	if got.IsolationSince != sinceBefore {
		t.Fatalf("解除相关的补报改写了起算时刻：期望 %d，实际 %d", sinceBefore, got.IsolationSince)
	}
}

// TestExecutionJobMigratesLegacyRowsWithoutNewColumns 覆盖 T03 验收断言 6。
//
// 真做一次迁移，而不是假装：先把 4 列从表上删掉，用**只含旧列**的数据造行，
// 再跑 Migrate，最后验证两件事 ——
//
//	① 旧行能正常读出，4 个新字段为 0/0/''/''
//	② RollbackRequiresIsolation() 对旧行的结论与迁移前一致（判据只看 rollback_*，
//	   新列不得改变它）
//
// # 为什么必须真的 DROP 再迁移
//
// 「在已经有新列的表上插一条没填新列的行」算不上迁移测试：列的 DEFAULT 会把
// 值补齐，无论 AutoMigrate 写成什么都能过。只有先让列**不存在**，
// 才能证明 AutoMigrate 真的加得上、且旧数据读得回来。
func TestExecutionJobMigratesLegacyRowsWithoutNewColumns(t *testing.T) {
	repo := newTestRepo(t)
	db := repo.db

	// 迁移前先确保列真的没了（模拟 T03 之前的表结构）。
	for _, col := range []string{
		"isolation_since", "isolation_released_at",
		"isolation_released_by", "isolation_release_reason",
	} {
		if err := db.Exec("ALTER TABLE execution_jobs DROP COLUMN IF EXISTS " + col).Error; err != nil {
			t.Fatalf("DROP COLUMN %s: %v", col, err)
		}
	}
	// 无论本用例怎么结束，都保证表结构回到含新列的状态，
	// 否则后续用例会在缺列的表上跑（失败原因会变得难以归因）。
	t.Cleanup(func() {
		if err := Migrate(db); err != nil {
			t.Logf("恢复表结构失败: %v", err)
		}
	})

	// 只含旧列的 INSERT：新列此刻在表上根本不存在。
	const legacyInsert = `INSERT INTO execution_jobs
		(id, job_id, status, rollback_attempted, rollback_succeeded,
		 rollback_verified, rollback_dirty, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	// 两条旧行：一条干净、一条需要隔离，用来验证判据未被新列影响。
	for _, row := range []struct {
		jobID                                  string
		attempted, succeeded, verified, dirty  bool
	}{
		{"legacy-clean", false, false, false, false},
		{"legacy-dirty", true, false, false, false},
	} {
		if err := db.Exec(legacyInsert,
			model.ExecutionJobID(row.jobID), row.jobID, "FAILED",
			row.attempted, row.succeeded, row.verified, row.dirty,
			time.Now().Unix(), time.Now().Unix(),
		).Error; err != nil {
			t.Fatalf("插入旧行 %s: %v", row.jobID, err)
		}
	}

	// 真正的迁移动作。
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate 失败（AutoMigrate 未能补上新列）: %v", err)
	}

	clean := loadJob(t, repo, "legacy-clean")
	dirty := loadJob(t, repo, "legacy-dirty")

	for _, c := range []struct {
		name string
		job  *model.ExecutionJob
	}{{"legacy-clean", clean}, {"legacy-dirty", dirty}} {
		if c.job.IsolationSince != 0 || c.job.IsolationReleasedAt != 0 ||
			c.job.IsolationReleasedBy != "" || c.job.IsolationReleaseReason != "" {
			t.Fatalf("%s 迁移后新字段应为 0/0/''/''，实际 %d/%d/%q/%q",
				c.name, c.job.IsolationSince, c.job.IsolationReleasedAt,
				c.job.IsolationReleasedBy, c.job.IsolationReleaseReason)
		}
	}

	// 判据与迁移前一致：新列不参与 RollbackRequiresIsolation。
	if clean.RollbackRequiresIsolation() {
		t.Fatal("迁移改变了判据：干净的旧行不该要求隔离")
	}
	if !dirty.RollbackRequiresIsolation() {
		t.Fatal("迁移改变了判据：回滚失败的旧行必须要求隔离")
	}

	// 既有查询在旧数据上不报错（这是 PRD 存量兼容要求的直接体现）。
	rows, err := repo.ListJobsRequiringIsolation(100)
	if err != nil {
		t.Fatalf("ListJobsRequiringIsolation 在旧数据上报错: %v", err)
	}
	if len(rows) != 1 || rows[0].JobID != "legacy-dirty" {
		t.Fatalf("旧数据上的隔离清单异常：期望仅 legacy-dirty，实际 %d 条", len(rows))
	}
}

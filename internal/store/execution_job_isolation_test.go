package store

// 本文件覆盖 P4 F10 Stage 0 的两条前置缺陷：T01、T02。
//
// # 为什么这两条必须先进
//
// F10 要做的是「隔离解除」—— 给隔离门禁装一个出口。但今天的门禁本身在**漏判**：
//
//	T01：SaveExecutionJob 的 DoUpdates 漏了 rollback_verified / rollback_dirty，
//	     补报写不进这两列 ⇒ 「适配器报成功、核验发现有证据仍是脏的」永远存不下来。
//	T02：ListJobsRequiringIsolation 的判据只有「尝试了且没成功」，
//	     与 model.RollbackRequiresIsolation() 不一致 ⇒ 漏掉最危险的一格。
//
// 在漏判的清单上做解除，等于给失效的门禁装出口：解除一条本就不该在清单里的记录
// 看起来毫无问题，而真正该隔离的实例从未进过清单。
//
// 所以 T01 先于 T02：写入侧修好，读取侧的 `OR rollback_dirty` 才不是一条
// 永远为假、无法被任何数据触达的分支（AGENTS.md：不许定义没有生产者的分支）。

import (
	"fmt"
	"testing"

	"rsi-platform/internal/model"
)

// saveJob 保存一条执行事实（测试用最小字段集）。
func saveJob(t *testing.T, repo *Repository, rec *model.ExecutionJob) {
	t.Helper()
	if err := repo.SaveExecutionJob(rec); err != nil {
		t.Fatalf("SaveExecutionJob(%s): %v", rec.JobID, err)
	}
}

// loadJob 读回执行事实，读不到直接失败。
func loadJob(t *testing.T, repo *Repository, jobID string) *model.ExecutionJob {
	t.Helper()
	got, err := repo.LoadExecutionJob(jobID)
	if err != nil {
		t.Fatalf("LoadExecutionJob(%s): %v", jobID, err)
	}
	return got
}

// ---------------------------------------------------------------------------
// T01：SaveExecutionJob 必须能更新 rollback_verified / rollback_dirty
// ---------------------------------------------------------------------------

// TestSaveExecutionJobUpdatesRollbackVerifiedAndDirty 覆盖 T01 验收断言 1 + 2。
//
// 场景是真实的两阶段回传：首次回传只有「尝试过、函数报失败」，核验还没做；
// 补报带回核验结论。两次是**同一个 JobID**（at-least-once 投递下的重复回传）。
//
// 断言从库读回来的字段，而不是只看 Save 不报错 —— 后者无法区分
// 「真更新了」和「更新语句里根本没有这一列」。
func TestSaveExecutionJobUpdatesRollbackVerifiedAndDirty(t *testing.T) {
	repo := newTestRepo(t)

	const jobID = "job-t01-flip"
	saveJob(t, repo, &model.ExecutionJob{
		JobID: jobID, Status: "FAILED",
		RollbackAttempted: true, RollbackSucceeded: false,
		RollbackVerified: false, RollbackDirty: false,
	})

	// 补报：同一 JobID，两列都由 false 翻成 true。
	saveJob(t, repo, &model.ExecutionJob{
		JobID: jobID, Status: "FAILED",
		RollbackAttempted: true, RollbackSucceeded: false,
		RollbackVerified: true, RollbackDirty: true,
	})

	got := loadJob(t, repo, jobID)

	// 断言 1
	if !got.RollbackDirty {
		t.Fatal("T01 未修：rollback_dirty 无法由 false 更新为 true（补报的核验证据被丢掉）")
	}
	// 断言 2：证明**两列**都真在 DoUpdates 里，而不是只补了一列
	if !got.RollbackVerified {
		t.Fatal("T01 未修：rollback_verified 无法由 false 更新为 true")
	}
}

// TestSaveExecutionJobCanClearRollbackDirty 覆盖 T01 验收断言 3（反向断言）。
//
// # 为什么这条最重要
//
// 只测「false → true」时，一个**只在 INSERT 分支生效**的实现也能通过：
// 首次插入就把 dirty=true 写进去了，第二次 upsert 不更新该列也无所谓，
// 读回来仍是 true。
//
// 反向写一次「true → false」，才是唯一能证明该列真的出现在
// ON CONFLICT DO UPDATE 的 SET 子句里的断言 —— 因为 false 这个值
// 只能由 UPDATE 分支写入（INSERT 分支写的是 true）。
func TestSaveExecutionJobCanClearRollbackDirty(t *testing.T) {
	repo := newTestRepo(t)

	const jobID = "job-t01-clear"
	saveJob(t, repo, &model.ExecutionJob{
		JobID: jobID, Status: "FAILED",
		RollbackAttempted: true, RollbackSucceeded: false,
		RollbackDirty: true,
	})

	// 补报：核验后来证明环境其实是干净的，dirty 必须能被清回 false。
	saveJob(t, repo, &model.ExecutionJob{
		JobID: jobID, Status: "FAILED",
		RollbackAttempted: true, RollbackSucceeded: false,
		RollbackDirty: false,
	})

	got := loadJob(t, repo, jobID)
	if got.RollbackDirty {
		t.Fatal("T01 假修：rollback_dirty 只能写成 true 不能清回 false" +
			"（说明它只在 INSERT 生效，不在 DoUpdates 的 SET 子句里）")
	}
}

// ---------------------------------------------------------------------------
// T02：ListJobsRequiringIsolation 的判据必须与 RollbackRequiresIsolation() 一致
// ---------------------------------------------------------------------------

// isolationJob 按四个 bool 造一条执行记录（表驱动用）。
func isolationJob(jobID string, attempted, succeeded, verified, dirty bool) *model.ExecutionJob {
	return &model.ExecutionJob{
		JobID: jobID, Status: "FAILED",
		RollbackAttempted: attempted,
		RollbackSucceeded: succeeded,
		RollbackVerified:  verified,
		RollbackDirty:     dirty,
	}
}

// listedJobIDs 取隔离清单里的 JobID 集合。
func listedJobIDs(t *testing.T, repo *Repository) map[string]bool {
	t.Helper()
	rows, err := repo.ListJobsRequiringIsolation(1000)
	if err != nil {
		t.Fatalf("ListJobsRequiringIsolation: %v", err)
	}
	out := make(map[string]bool, len(rows))
	for _, row := range rows {
		out[row.JobID] = true
	}
	return out
}

// TestListJobsRequiringIsolationCatchesDirtyDespiteSuccess 覆盖 T02 验收断言 1。
//
// 这是今天漏掉的**最危险一格**：适配器自述回滚成功（Succeeded=true），
// Err 为空，任何日志里都看不到异常，只有核验发现环境仍是脏的（Dirty=true）。
//
// 旧判据 `attempted AND NOT succeeded` 把它排除在隔离清单外，
// 于是脏实例会被继续派发任务，而它产出的指标看起来完全正常 ——
// 没有任何异常信号的一类污染。
func TestListJobsRequiringIsolationCatchesDirtyDespiteSuccess(t *testing.T) {
	repo := newTestRepo(t)

	saveJob(t, repo, isolationJob("job-t02-dirty-success", true, true, true, true))

	if !listedJobIDs(t, repo)["job-t02-dirty-success"] {
		t.Fatal("T02 未修：attempted=true/succeeded=true/dirty=true 未进隔离清单" +
			"（报成功但核验发现脏，无 error 可看，最危险的一格）")
	}
}

// TestListJobsRequiringIsolationExcludesCleanJob 覆盖 T02 验收断言 2。
//
// attempted=false 表示适配器压根没有回滚能力（纯参数化程序），
// 从未改动环境 ⇒ 不该隔离。若这条进清单，所有纯参数化程序的实例
// 都会被误锁进隔离池，真正脏的那一次会被噪音淹没。
func TestListJobsRequiringIsolationExcludesCleanJob(t *testing.T) {
	repo := newTestRepo(t)

	saveJob(t, repo, isolationJob("job-t02-clean", false, false, false, false))

	if listedJobIDs(t, repo)["job-t02-clean"] {
		t.Fatal("attempted=false AND dirty=false 不应要求隔离（纯参数化程序会被误锁）")
	}
}

// TestListJobsRequiringIsolationKeepsFailureCase 覆盖 T02 验收断言 3（原行为不回归）。
//
// 「尝试了回滚但没成功」是这条查询最初存在的理由（backlog N17）。
// 补 OR dirty 不能把这一格弄丢。
func TestListJobsRequiringIsolationKeepsFailureCase(t *testing.T) {
	repo := newTestRepo(t)

	saveJob(t, repo, isolationJob("job-t02-failed", true, false, false, false))

	if !listedJobIDs(t, repo)["job-t02-failed"] {
		t.Fatal("回归：attempted=true/succeeded=false 原本就该进隔离清单，现在漏了")
	}
}

// TestListJobsRequiringIsolationMatchesModelPredicate 覆盖 T02 验收断言 4。
//
// # 为什么这条是全组最关键的一条
//
// 前三条只钉住三个具体格子；这条把「存储层判据 == 领域层判据」变成机械校验：
// 4 个 bool 字段的全部 16 种组合逐行比对
//
//	「ListJobsRequiringIsolation 是否返回该行」 == 「RollbackRequiresIsolation() 是否为真」
//
// 于是今后**任何一侧**被单独改动（SQL 里少一个条件、model 里改判据），
// 这条都会立刻变红，而不是等到线上出现一个「清单里没有、但应该隔离」的实例。
//
// 注意这里断言的相等方向是**双向**的：既抓漏判（该隔离没进清单），
// 也抓误判（不该隔离却进了清单，会把隔离池耗光）。
func TestListJobsRequiringIsolationMatchesModelPredicate(t *testing.T) {
	repo := newTestRepo(t)

	bools := []bool{false, true}

	// 先落库全部 16 种组合，每行一个独立 JobID。
	type row struct {
		jobID                                    string
		attempted, succeeded, verified, dirty    bool
		want                                     bool
	}
	rows := make([]row, 0, 16)
	for _, attempted := range bools {
		for _, succeeded := range bools {
			for _, verified := range bools {
				for _, dirty := range bools {
					jobID := fmt.Sprintf("job-16-%t-%t-%t-%t", attempted, succeeded, verified, dirty)
					rec := isolationJob(jobID, attempted, succeeded, verified, dirty)
					saveJob(t, repo, rec)
					rows = append(rows, row{
						jobID:     jobID,
						attempted: attempted,
						succeeded: succeeded,
						verified:  verified,
						dirty:     dirty,
						// 期望值只能取自**领域层判据**，不能照着 SQL 再抄一遍：
						// 抄一遍等于用同一个错误假设验证自己。
						want: rec.RollbackRequiresIsolation(),
					})
				}
			}
		}
	}

	if len(rows) != 16 {
		t.Fatalf("组合数应为 16，实际 %d", len(rows))
	}

	listed := listedJobIDs(t, repo)

	for _, r := range rows {
		got := listed[r.jobID]
		if got != r.want {
			t.Errorf(
				"16 组合不一致：attempted=%t succeeded=%t verified=%t dirty=%t\n"+
					"  ListJobsRequiringIsolation 返回=%t\n"+
					"  RollbackRequiresIsolation()=%t\n"+
					"  ⇒ 存储层判据与领域层判据已漂移",
				r.attempted, r.succeeded, r.verified, r.dirty, got, r.want,
			)
		}
	}

	// 反向核对条数：16 组合里应恰好有几条入清单，
	// 防止「两个判据一起错了所以逐行比对通过」的共谋失效。
	wantCount := 0
	for _, r := range rows {
		if r.want {
			wantCount++
		}
	}
	if len(listed) != wantCount {
		t.Errorf("清单条数 = %d，期望 %d（多出或少掉的记录说明判据仍不一致）", len(listed), wantCount)
	}
}

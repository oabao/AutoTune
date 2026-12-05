package store

import (
	"testing"

	"rsi-platform/internal/model"
)

// 本文件覆盖 backlog N17：回滚事实必须落库。
//
// codex 评审指出（2026-12-06）：job.Rollback 只写 Dispatcher 内存对象，
// 而 Job 明确是「控制面内存态」—— 进程重启后回滚失败事实全部丢失。
//
// 为什么这比「少存一条日志」严重得多：
//
//	回滚失败意味着环境可能仍是候选状态。这个事实一旦丢失，
//	后续实验会在脏环境上继续跑，而那些数字**看起来完全正常**。
//	更糟的是：隔离 Worker/Adapter 实例的决定依据也在这里 ——
//	事实丢了，隔离就不会发生，同一个脏实例会被反复使用。

// TestJobRollbackPersistedAndReloadable 验证回滚事实写得进、读得回。
//
// 断言方式是**从库读回来比对字段**，而不是只看 Save 不报错：
// 后者无法区分「真写进去了」与「写了个空对象」。
func TestJobRollbackPersistedAndReloadable(t *testing.T) {
	repo := newTestRepo(t)

	rec := &model.ExecutionJob{
		JobID:        "job-1",
		ExperimentID: "exp-1",
		Status:       "FAILED",
		Err:          "回滚失败，环境可能仍是候选状态",

		RollbackAttempted: true,
		RollbackSucceeded: false,
		RollbackError:     "磁盘只读",
	}
	if err := repo.SaveExecutionJob(rec); err != nil {
		t.Fatalf("SaveExecutionJob: %v", err)
	}

	got, err := repo.LoadExecutionJob("job-1")
	if err != nil {
		t.Fatalf("LoadExecutionJob: %v", err)
	}
	if !got.RollbackAttempted {
		t.Fatal("回滚事实丢失：Attempted 为 false")
	}
	if got.RollbackSucceeded {
		t.Fatal("回滚事实被写反：Succeeded 为 true")
	}
	if !got.RollbackRequiresIsolation() {
		t.Fatal("必须隔离的标记丢失：隔离决定就没了依据")
	}
	if got.RollbackError != "磁盘只读" {
		t.Fatalf("回滚错误 = %q", got.RollbackError)
	}
}

// TestSaveExecutionJobIsIdempotentUpsert 验证重复保存是覆盖而非插入失败。
//
// at-least-once 投递下同一个 Job 会被回传多次（worker 重试、
// lease 过期后接管）。如果第二次插入报唯一键冲突，那么
// 「第一次是回滚失败、第二次是补报的成功」就会丢掉前一条事实。
func TestSaveExecutionJobIsIdempotentUpsert(t *testing.T) {
	repo := newTestRepo(t)

	first := &model.ExecutionJob{
		JobID: "job-2", ExperimentID: "exp-2", Status: "FAILED",
		RollbackAttempted: true, RollbackSucceeded: false,
	}
	if err := repo.SaveExecutionJob(first); err != nil {
		t.Fatalf("首次保存: %v", err)
	}

	// 同 JobID 再来一次（模拟重复投递），状态更新
	second := &model.ExecutionJob{
		JobID: "job-2", ExperimentID: "exp-2", Status: "SUCCEEDED",
		RollbackAttempted: true, RollbackSucceeded: true,
	}
	if err := repo.SaveExecutionJob(second); err != nil {
		t.Fatalf("重复保存应幂等，实际报错: %v", err)
	}

	got, err := repo.LoadExecutionJob("job-2")
	if err != nil {
		t.Fatalf("LoadExecutionJob: %v", err)
	}
	if got.Status != "SUCCEEDED" || !got.RollbackSucceeded {
		t.Fatalf("覆盖后应为最新状态，实际 %+v", got)
	}
}

// TestLoadExecutionJobNotFound 验证读不到时给明确错误而不是零值。
//
// 返回零值 + nil 错误会让调用方把「没有记录」当成
// 「记录存在但回滚没发生」—— 后者意味着可以放心继续，
// 而前者意味着「不知道」，两者的后续动作完全相反。
func TestLoadExecutionJobNotFound(t *testing.T) {
	repo := newTestRepo(t)
	if _, err := repo.LoadExecutionJob("nope"); err == nil {
		t.Fatal("不存在的 Job 必须返回错误，不能返回零值 + nil")
	}
}

// TestNoRollbackCapabilityDoesNotRequireIsolation 锁定 P3 缺口。
//
// 「未尝试回滚」必须与「尝试了但失败」严格区分：
//
//	Attempted=false, Succeeded=false ⇒ 适配器无回滚能力，
//	    从未改动环境 ⇒ **无需隔离**（纯参数化程序就是这个情形）
//	Attempted=true,  Succeeded=false ⇒ 环境可能仍是候选状态 ⇒ **必须隔离**
//
// 若判据写成只看 `!Succeeded`，两者同义，所有纯参数化程序
// 都会被要求隔离 —— 隔离池会被无意义地耗尽。
//
// 结构上这属于「两个字段必须一起看」：单看任何一个都会漏一种情形。
func TestNoRollbackCapabilityDoesNotRequireIsolation(t *testing.T) {
	noCapability := &model.ExecutionJob{
		JobID: "j1", Status: "SUCCEEDED",
		RollbackAttempted: false, RollbackSucceeded: false,
	}
	if noCapability.RollbackRequiresIsolation() {
		t.Fatal("未尝试回滚（无能力）不应要求隔离：纯参数化程序会被误锁进隔离池")
	}

	failed := &model.ExecutionJob{
		JobID: "j2", Status: "FAILED",
		RollbackAttempted: true, RollbackSucceeded: false,
	}
	if !failed.RollbackRequiresIsolation() {
		t.Fatal("尝试了但失败必须要求隔离：脏环境会继续被使用")
	}
}

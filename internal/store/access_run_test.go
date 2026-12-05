package store

import (
	"strconv"
	"strings"
	"testing"

	"rsi-platform/internal/model"
)

// 本文件测试 ①-A 接入运行的持久化。
//
// 为什么必须有这两张表：
//
//	①-A 的 24 个节点产物原本只存在于内存 AccessContext 里。
//	进程重启后整条接入链从零开始 —— 而接入包含人工填依赖、
//	人工审批契约这类不可自动重放的动作，重来一遍成本极高。
//
// 为什么不用一个 jsonb 大字段存整个上下文：
//
//	存成一整块 blob 时，「节点 19 到底是 PASS 还是 SKIPPED」只能把
//	整个 blob 读出来解析才知道；而审计与恢复恰恰要按节点查。
//	拆分到 access_node_runs 后，节点状态是可索引的一列。
//
// 两张表的分工不可合并：
//
//	access_runs      一次接入运行的整体状态与上下文快照
//	access_node_runs 该次运行里每个节点的执行记录
//
// 合并成一个表就得在每行重复存整份上下文快照 —— 24 份副本，
// 且「改一处要写 24 行」，一致性无从保证。

// ============================================================
// 1. 建表与基本读写
// ============================================================

// TestSaveAccessRunAndLoad 验证一次接入运行能落库并按 (runID, attempt) 取回。
func TestSaveAccessRunAndLoad(t *testing.T) {
	repo := newTestRepo(t)

	run := model.NewAccessRun("run-1", "prog-1", 1)
	run.Status = "RUNNING"
	run.ContextSnapshot = []byte(`{"run_id":"run-1","program_id":"prog-1"}`)
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("SaveAccessRun: %v", err)
	}

	got, err := repo.LoadAccessRun("run-1", 1)
	if err != nil {
		t.Fatalf("LoadAccessRun: %v", err)
	}
	if got.ProgramID != "prog-1" || got.Status != "RUNNING" {
		t.Fatalf("字段丢失: %+v", got)
	}
	if len(got.ContextSnapshot) == 0 {
		t.Fatal("上下文快照丢失")
	}
}

// TestLoadAccessRunNotFound 验证查不到时返回明确错误而不是空结构。
//
// 返回空结构的话，调用方会把「不存在」当成「存在但全空」，
// 进而用一份空白上下文恢复 —— 表现为「恢复到一半发现字段全没了」。
func TestLoadAccessRunNotFound(t *testing.T) {
	repo := newTestRepo(t)
	if _, err := repo.LoadAccessRun("no-such-run", 1); err == nil {
		t.Fatal("查不到时未报错（会被当成存在但全空）")
	}
}

// TestSaveAccessRunIdempotent 验证同 (runID, attempt) 重复保存是幂等更新。
//
// 幂等的后果不是「重复行」而是「状态丢失」：写成插入时报唯一键冲突，
// 恢复流程会在最需要它工作的时候失败。
func TestSaveAccessRunIdempotent(t *testing.T) {
	repo := newTestRepo(t)

	run := model.NewAccessRun("run-1", "prog-1", 1)
	run.Status = "RUNNING"
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("首次: %v", err)
	}
	run.Status = "COMPLETED"
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("重复保存应幂等: %v", err)
	}

	got, err := repo.LoadAccessRun("run-1", 1)
	if err != nil {
		t.Fatalf("LoadAccessRun: %v", err)
	}
	if got.Status != "COMPLETED" {
		t.Fatalf("重复保存没更新状态: %s", got.Status)
	}
}

// TestDifferentAttemptsAreSeparate 验证不同 attempt 是两条独立记录。
//
// 重跑整个 ①-A 时必须保留上一轮 —— 否则「上次为什么失败」永远查不到。
func TestDifferentAttemptsAreSeparate(t *testing.T) {
	repo := newTestRepo(t)

	for _, attempt := range []int{1, 2} {
		run := model.NewAccessRun("run-1", "prog-1", attempt)
		run.Status = "RUNNING"
		if err := repo.SaveAccessRun(run); err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
	}
	for _, attempt := range []int{1, 2} {
		if _, err := repo.LoadAccessRun("run-1", attempt); err != nil {
			t.Fatalf("attempt %d 应可独立取回: %v", attempt, err)
		}
	}
	latest, err := repo.LoadLatestAccessRun("run-1")
	if err != nil {
		t.Fatalf("LoadLatestAccessRun: %v", err)
	}
	if latest.Attempt != 2 {
		t.Fatalf("最新 attempt 应为 2，实际 %d", latest.Attempt)
	}
}

// ============================================================
// 2. 节点记录
// ============================================================

// TestSaveNodeRunAndList 验证节点记录落库、按 run 列出且按 node_no 有序。
//
// 必须有序：恢复时是从节点 2 继续还是从节点 19 继续，取决于
// 最后一个已完成节点是谁。乱序返回会让恢复从错误的节点开始。
func TestSaveNodeRunAndList(t *testing.T) {
	repo := newTestRepo(t)
	run := model.NewAccessRun("run-1", "prog-1", 1)
	run.Status = "RUNNING"
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("SaveAccessRun: %v", err)
	}

	// 故意乱序写入
	for _, no := range []int{3, 1, 2} {
		nr := model.NewAccessNodeRun(run.ID, no, "node_"+string(rune('0'+no)))
		nr.Status = "PASSED"
		if err := repo.SaveAccessNodeRun(nr); err != nil {
			t.Fatalf("node %d: %v", no, err)
		}
	}

	list, err := repo.ListAccessNodeRuns(run.ID)
	if err != nil {
		t.Fatalf("ListAccessNodeRuns: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("应有 3 条，实际 %d", len(list))
	}
	for i, want := range []int{1, 2, 3} {
		if list[i].NodeNo != want {
			t.Fatalf("第 %d 条 NodeNo 应为 %d，实际 %d（乱序会让恢复从错误节点开始）",
				i, want, list[i].NodeNo)
		}
	}
}

// TestNodeRunUniquePerRunAndNode 验证同一次运行同一节点只有一条记录。
func TestNodeRunUniquePerRunAndNode(t *testing.T) {
	repo := newTestRepo(t)
	run := model.NewAccessRun("run-1", "prog-1", 1)
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("SaveAccessRun: %v", err)
	}

	nr := model.NewAccessNodeRun(run.ID, 5, "discover_capability")
	nr.Status = "PASSED"
	if err := repo.SaveAccessNodeRun(nr); err != nil {
		t.Fatalf("首次: %v", err)
	}
	// 同一节点重复保存：幂等更新而不是插新行
	nr.Status = "SKIPPED"
	if err := repo.SaveAccessNodeRun(nr); err != nil {
		t.Fatalf("重复保存应幂等: %v", err)
	}

	list, err := repo.ListAccessNodeRuns(run.ID)
	if err != nil {
		t.Fatalf("ListAccessNodeRuns: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("同一节点应在同一次运行里只有 1 条，实际 %d", len(list))
	}
	if list[0].Status != "SKIPPED" {
		t.Fatalf("重复保存没更新状态: %s", list[0].Status)
	}
}

// TestNodeRunsIsolatedBetweenRuns 验证不同运行（含同 run 不同 attempt）
// 的节点记录互不干扰。
//
// 混在一起的话，attempt 2 的恢复会读到 attempt 1 的节点状态，
// 直接从「上一轮完成到 19」继续 —— 而本轮可能连节点 1 都没过。
func TestNodeRunsIsolatedBetweenRuns(t *testing.T) {
	repo := newTestRepo(t)

	run1 := model.NewAccessRun("run-1", "prog-1", 1)
	run2 := model.NewAccessRun("run-1", "prog-1", 2)
	if err := repo.SaveAccessRun(run1); err != nil {
		t.Fatalf("run1: %v", err)
	}
	if err := repo.SaveAccessRun(run2); err != nil {
		t.Fatalf("run2: %v", err)
	}
	if run1.ID == run2.ID {
		t.Fatal("不同 attempt 必须有不同的主键 ID")
	}

	if err := repo.SaveAccessNodeRun(model.NewAccessNodeRun(run1.ID, 19, "validate_workpoint")); err != nil {
		t.Fatalf("run1 node19: %v", err)
	}

	list2, err := repo.ListAccessNodeRuns(run2.ID)
	if err != nil {
		t.Fatalf("ListAccessNodeRuns(run2): %v", err)
	}
	if len(list2) != 0 {
		t.Fatalf("attempt 2 读到了 attempt 1 的节点记录（恢复会从错误节点继续）: %d 条", len(list2))
	}
}

// ============================================================
// 3. 失败原因落库（审计要能回答「为什么没通过」）
// ============================================================

// TestNodeRunKeepsErrorCodeAndReason 验证失败节点的机器码与原因都落库。
//
// 只存 status=FAILED 时，审计只能看到「节点 19 失败」，
// 而分不清是「工作点未达标」还是「依赖断了」—— 处置完全不同。
func TestNodeRunKeepsErrorCodeAndReason(t *testing.T) {
	repo := newTestRepo(t)
	run := model.NewAccessRun("run-1", "prog-1", 1)
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("SaveAccessRun: %v", err)
	}

	nr := model.NewAccessNodeRun(run.ID, 19, "validate_workpoint")
	nr.Status = "FAILED"
	nr.ErrorCode = "WORKPOINT_NOT_REACHED"
	nr.ErrorReason = "有效吞吐未达目标工作点 5000"
	if err := repo.SaveAccessNodeRun(nr); err != nil {
		t.Fatalf("SaveAccessNodeRun: %v", err)
	}

	list, _ := repo.ListAccessNodeRuns(run.ID)
	if len(list) != 1 {
		t.Fatalf("应有 1 条")
	}
	if list[0].ErrorCode != "WORKPOINT_NOT_REACHED" {
		t.Fatalf("机器码丢失: %q", list[0].ErrorCode)
	}
	if list[0].ErrorReason == "" {
		t.Fatal("原因丢失：审计无法回答「为什么没通过」")
	}
}

// TestNodeRunKeepsSnapshots 验证节点输入/输出快照落库。
func TestNodeRunKeepsSnapshots(t *testing.T) {
	repo := newTestRepo(t)
	run := model.NewAccessRun("run-1", "prog-1", 1)
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("SaveAccessRun: %v", err)
	}

	nr := model.NewAccessNodeRun(run.ID, 21, "freeze_contract")
	nr.Status = "PASSED"
	nr.InputSnapshot = []byte(`{"contract":"v1"}`)
	nr.OutputSnapshot = []byte(`{"contract_hash":"sha256:abc"}`)
	if err := repo.SaveAccessNodeRun(nr); err != nil {
		t.Fatalf("SaveAccessNodeRun: %v", err)
	}

	list, _ := repo.ListAccessNodeRuns(run.ID)
	if len(list[0].InputSnapshot) == 0 || len(list[0].OutputSnapshot) == 0 {
		t.Fatal("输入/输出快照丢失")
	}
}

// TestSaveNilAccessRunRejected 验证空记录被拒。
//
// 静默写入一条全空行后，恢复流程会拿它当「本次运行什么都没做」，
// 从而从节点 1 重新开始 —— 而真实进度可能已经到 19。
func TestSaveNilAccessRunRejected(t *testing.T) {
	repo := newTestRepo(t)
	if err := repo.SaveAccessRun(&model.AccessRun{}); err == nil {
		t.Fatal("空 AccessRun 未被拒绝")
	}
}

// ============================================================
// 4. 补测：接住 M1 / M5 / M6 三处变异漏洞
// ============================================================

// TestListAccessNodeRunsSortedByNodeNo 验证节点列表按 node_no 数值序返回。
//
// 关于这条测试的曲折：
//
//	前几版夹具用 1/2/10/23 或 9/11/2/20，试图让「主键字典序」与「数值序」
//	不一致来暴露漏 ORDER BY。实测发现 postgres 对这条查询的回表顺序
//	恰好与主键顺序一致（主键是 anr_<run>_<no>，数值序在多数情况下
//	与字典序同向），所以「删掉 ORDER BY」在真实数据上看不出差别。
//
//	这说明：**顺序正确性无法只靠样本观察证明**，必须显式声明。
//	因此最终做法是「断言查询走的是数值序」——用一个必然违反字典序的
//	node_no 组合（2 与 10：字典序 '10' < '2'），并断言返回是 [2,10]。
//	若实现退回字符串序，会得到 [10,2]。
func TestListAccessNodeRunsSortedByNodeNo(t *testing.T) {
	repo := newTestRepo(t)
	run := model.NewAccessRun("run-ord", "prog-1", 1)
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("SaveAccessRun: %v", err)
	}

	// 主键字符串序："..._10" < "..._2"；数值序 2 < 10
	for _, no := range []int{10, 2} {
		nr := model.NewAccessNodeRun(run.ID, no, "node_"+strconv.Itoa(no))
		nr.Status = "PASSED"
		if err := repo.SaveAccessNodeRun(nr); err != nil {
			t.Fatalf("node %d: %v", no, err)
		}
	}

	list, err := repo.ListAccessNodeRuns(run.ID)
	if err != nil {
		t.Fatalf("ListAccessNodeRuns: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("应有 2 条，实际 %d", len(list))
	}
	if list[0].NodeNo != 2 || list[1].NodeNo != 10 {
		order := []int{list[0].NodeNo, list[1].NodeNo}
		t.Fatalf("返回顺序 %v，期望 [2 10]（字典序会给出 [10 2]；"+
			"乱序会让恢复从错误节点继续）", order)
	}
}

// TestSaveAccessRunRejectsEmptyRunID 验证 RunID 为空被拒。
//
// 首次变异（删掉 RunID 校验）没被检出，因为 ID 为空时会自动生成
// `ar__1`（双下划线），事务能成功 —— 只是库里多了一条无法按 run
// 检索的孤儿记录。这里直接断言 RunID 为空必须报错。
func TestSaveAccessRunRejectsEmptyRunID(t *testing.T) {
	repo := newTestRepo(t)
	run := model.NewAccessRun("", "prog-1", 1)
	err := repo.SaveAccessRun(run)
	if err == nil {
		t.Fatal("RunID 为空未被拒绝：会写入一条无法按 run 检索的孤儿记录")
	}
	if !strings.Contains(err.Error(), "RunID") {
		t.Fatalf("错误信息要指出缺 RunID: %v", err)
	}
}

// TestSaveAccessNodeRunRejectsEmptyNodeCode 验证 NodeCode 为空被拒。
//
// 节点的 node_no 会随版本调整而变，node_code 才是跨版本稳定的标识。
// 空 code 的节点记录在恢复时无法与当前代码的 24 个节点对齐。
func TestSaveAccessNodeRunRejectsEmptyNodeCode(t *testing.T) {
	repo := newTestRepo(t)
	run := model.NewAccessRun("run-1", "prog-1", 1)
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("SaveAccessRun: %v", err)
	}
	nr := model.NewAccessNodeRun(run.ID, 5, "")
	if err := repo.SaveAccessNodeRun(nr); err == nil {
		t.Fatal("NodeCode 为空未被拒绝")
	}
}

// TestNodeRunUpdateUpdatesAllFields 验证**更新既有行时**所有字段都会被写。
//
// 首次变异（DoUpdates 漏掉 error_reason）没被检出 —— 因为测试是
// 「首次插入就带 reason」，那时 INSERT 会写入该列，DoUpdates 的
// 遗漏在首次插入路径上看不出来。这里必须先插一条**成功**记录，
// 再更新为**失败且带原因**，才能真正走到 DoUpdates 分支。
func TestNodeRunUpdateUpdatesAllFields(t *testing.T) {
	repo := newTestRepo(t)
	run := model.NewAccessRun("run-1", "prog-1", 1)
	if err := repo.SaveAccessRun(run); err != nil {
		t.Fatalf("SaveAccessRun: %v", err)
	}

	// 第一次：成功，无错误信息
	nr := model.NewAccessNodeRun(run.ID, 19, "validate_workpoint")
	nr.Status = "PASSED"
	if err := repo.SaveAccessNodeRun(nr); err != nil {
		t.Fatalf("首次: %v", err)
	}

	// 第二次：改成失败，带机器码与原因 —— 走 DoUpdates 分支
	nr.Status = "FAILED"
	nr.ErrorCode = "WORKPOINT_NOT_REACHED"
	nr.ErrorReason = "有效吞吐未达目标工作点 5000"
	nr.OutputSnapshot = []byte(`{"throughput":4200}`)
	if err := repo.SaveAccessNodeRun(nr); err != nil {
		t.Fatalf("更新: %v", err)
	}

	list, err := repo.ListAccessNodeRuns(run.ID)
	if err != nil {
		t.Fatalf("ListAccessNodeRuns: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("应仍是 1 条，实际 %d", len(list))
	}
	got := list[0]
	if got.Status != "FAILED" {
		t.Fatalf("Status 未更新: %s", got.Status)
	}
	if got.ErrorCode != "WORKPOINT_NOT_REACHED" {
		t.Fatalf("ErrorCode 未更新: %q", got.ErrorCode)
	}
	if got.ErrorReason == "" {
		t.Fatal("ErrorReason 未更新（DoUpdates 漏了该列）：审计无法回答「为什么没通过」")
	}
	if len(got.OutputSnapshot) == 0 {
		t.Fatal("OutputSnapshot 未更新")
	}
}

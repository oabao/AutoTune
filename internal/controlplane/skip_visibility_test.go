package controlplane

// 本文件是 T05（可见性与下游读法）的验收。
//
// # 修的是什么
//
// 引擎侧有了 SkipRecord，但控制面逐字段拷贝时最容易漏掉它（T05 的资格可见性就是
// 这么漏的）：报告/API/前端都看不到，等于没修。因此本文件盯三件事：
//
//	TestReportDTOCarriesSkips             —— 实时路径：三字段 + 三个派生布尔
//	TestHistoricalReportSaysNotPersisted   —— 历史旧任务：**不知道**，不是「没跳过」
//	TestHistoricalReportMatchesLiveSkips   —— 两条路径同一事实、同一形状（JSON 比较）
//	TestSaveOutcomePersistsSkipRecords     —— 落库 → 读回（真 PostgreSQL；无库则跳过）
//
// # 为什么「nil 与 []」要被单独守
//
// 多数客户端把 JSON `null` 与 `[]` 都读成空数组，而两者结论相反：
//
//	not_persisted ⇒ 不知道（这份报告没记录过跳过）
//	recorded + 空 ⇒ 核对过、一个都没跳过
//
// 把前者读成后者，用户会得出「报告里不少候选」的错误结论 —— 而真因是他那份
// 报告根本没记录过这件事。

import (
	"encoding/json"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// reportWithSkips 构造一份带两类跳过记录的引擎报告（live 路径的输入）。
func reportWithSkips() *optimizer.Report {
	r := &optimizer.Report{
		Goal:       &optimizer.Goal{ID: "g-skip", Minimize: []string{"cost"}, MaxExperiments: 4},
		Baseline:   map[string]float64{"cost": 100},
		Candidates: []*optimizer.EvaluatedCandidate{},
	}
	optimizer.AttachSkips(r, []optimizer.SkipRecord{
		{
			CandidateID: "cand-key-1",
			Config:      map[string]interface{}{"cache_size": "20"},
			Stage:       optimizer.SkipStageApply,
			Cause:       adapter.SkipCauseSnapshotKeyMissing,
			Reason:      "以下参数读不到当前值：cache_size；没有可信的回滚目标，故未应用任何变更",
		},
		{
			CandidateID: "cand-dep-1",
			Config:      map[string]interface{}{"workers": 4},
			Stage:       optimizer.SkipStagePrecheck,
			Cause:       adapter.SkipCauseDependencyBlocked,
			Reason:      "依赖不可用：探活失败（可重试）",
		},
	})
	return r
}

// TestReportDTOCarriesSkips 断言实时路径三个字段与三个派生布尔都对。
func TestReportDTOCarriesSkips(t *testing.T) {
	dto := reportFromOptimizer(reportWithSkips())
	if dto == nil {
		t.Fatal("reportFromOptimizer 返回 nil")
	}
	if dto.SkipsStatus != SkipsRecorded {
		t.Fatalf("实时路径的跳过数据一定来自引擎 ⇒ 状态应为 recorded，实际 %q", dto.SkipsStatus)
	}
	if dto.SkipsTotal != 2 || len(dto.Skips) != 2 {
		t.Fatalf("应带 2 条跳过记录，实际 total=%d len=%d", dto.SkipsTotal, len(dto.Skips))
	}
	if dto.SkipCounts[string(adapter.SkipCauseSnapshotKeyMissing)] != 1 ||
		dto.SkipCounts[string(adapter.SkipCauseDependencyBlocked)] != 1 {
		t.Fatalf("按码计数不对：%v", dto.SkipCounts)
	}
	// 派生布尔：服务端算（前端自己维护码表一定会漂移）。
	key := dto.Skips[0]
	if key.Cause != string(adapter.SkipCauseSnapshotKeyMissing) {
		t.Fatalf("原因码丢失：%q", key.Cause)
	}
	if key.Retriable {
		t.Fatal("SNAPSHOT_KEY_MISSING 不得标可重试（重试一万次都是同一个结果）")
	}
	if key.BlamesCandidate {
		t.Fatal("SNAPSHOT_KEY_MISSING 不得怪候选（谁是错的在对账之前不可知）")
	}
	if !key.NeedsDeclarationAudit {
		t.Fatal("SNAPSHOT_KEY_MISSING 必须标「需对账声明」")
	}
	dep := dto.Skips[1]
	if !dep.Retriable || dep.BlamesCandidate || dep.NeedsDeclarationAudit {
		t.Fatalf("DEPENDENCY_BLOCKED 应「可重试、不怪候选、不需对账」，实际 %+v", dep)
	}
	// 原文与阶段一字不丢（排障第一手信息 + 位置轴）。
	if key.Stage != string(optimizer.SkipStageApply) || dep.Stage != string(optimizer.SkipStagePrecheck) {
		t.Fatalf("阶段丢失：%+v", dto.Skips)
	}
	if key.Reason == "" || dep.Reason == "" {
		t.Fatal("跳过原文不得为空")
	}
	if len(key.Config) == 0 {
		t.Fatal("必须带出「没测的那组参数」")
	}
}

// TestSkipCountsOmitsZeroCodedKeys 断言契约层也不铺零值底（与收口事件刻意不对称）。
//
// 与 optimizer 侧的 TestUnclassifiedZeroIsEventOnlyNotReport 是同一个不变量的两个面：
// 报告/DTO 可复算 ⇒ 只列出现过的码（`Σ skip_counts == skips_total`，且「存在过的码」
// 这个集合可信）；收口事件一次性 ⇒ 「未归因 0 个」必须写。
//
// 这条断言挡的是最常见的「顺手统一」：把全部已知码按 0 铺进 map，
// 让前端表格里每一行都出现。那样 `Σ` 仍然成立，所以**没有任何其他断言会红** ——
// 只有这一条能挡住。
func TestSkipCountsOmitsZeroCodedKeys(t *testing.T) {
	r := &optimizer.Report{Goal: &optimizer.Goal{MaxExperiments: 2}}
	optimizer.AttachSkips(r, []optimizer.SkipRecord{
		{CandidateID: "c1", Stage: optimizer.SkipStageApply, Cause: adapter.SkipCauseSnapshotKeyMissing},
	})
	dto := reportFromOptimizer(r)
	if len(dto.SkipCounts) != 1 {
		t.Fatalf("只出现过 1 个码时计数表只该有 1 项，实际 %v（铺零值底会让「存在过的码」不可信）",
			dto.SkipCounts)
	}
	if _, ok := dto.SkipCounts[string(adapter.SkipCauseUnclassified)]; ok {
		t.Fatalf("未归因计数为 0 时不得出现空串键（事件侧才需要它恒在），实际 %v", dto.SkipCounts)
	}
	sum := 0
	for _, n := range dto.SkipCounts {
		sum += n
	}
	if sum != dto.SkipsTotal {
		t.Fatalf("Σ skip_counts(%d) != skips_total(%d)：%v", sum, dto.SkipsTotal, dto.SkipCounts)
	}
}

// TestNoSkipsIsRecordedNotUnknown 断言「0 个跳过」在实时路径上是 recorded。
func TestNoSkipsIsRecordedNotUnknown(t *testing.T) {
	engineReport := &optimizer.Report{
		Goal:       &optimizer.Goal{MaxExperiments: 1},
		Candidates: []*optimizer.EvaluatedCandidate{},
	}
	optimizer.AttachSkips(engineReport, nil)
	dto := reportFromOptimizer(engineReport)
	if dto.SkipsStatus != SkipsRecorded {
		t.Fatalf("AttachSkips 写过 ⇒ recorded，实际 %q", dto.SkipsStatus)
	}
	if dto.SkipsTotal != 0 {
		t.Fatalf("没有跳过时总数应为 0，实际 %d", dto.SkipsTotal)
	}
	if dto.Skips == nil {
		t.Fatal("recorded + 空 必须是非 nil 空切片（Go 侧也要读得出「记录过」）")
	}
}

// TestHistoricalReportSaysNotPersisted 断言旧任务读成「不知道」。
func TestHistoricalReportSaysNotPersisted(t *testing.T) {
	task := Task{Goal: Goal{MaxExperiments: 2}, Candidates: []Candidate{}}
	rep := buildReportFromTask(task, nil, nil)
	if rep.SkipsStatus != SkipsNotPersisted {
		t.Fatalf("没有跳过列（nil）的旧任务必须读成 not_persisted，实际 %q", rep.SkipsStatus)
	}
	if rep.SkipsTotal != 0 || len(rep.Skips) != 0 || len(rep.SkipCounts) != 0 {
		t.Fatalf("未记录时明细/计数/总数都应留零，实际 %+v", rep)
	}
	// 「记录过、0 个」是另一种结论，必须可区分。
	recorded := buildReportFromTask(task, nil, []model.SkipRecordRecord{})
	if recorded.SkipsStatus != SkipsRecorded {
		t.Fatalf("空数组（记录过、没跳过）必须读成 recorded，实际 %q", recorded.SkipsStatus)
	}
	if recorded.SkipsTotal != 0 {
		t.Fatalf("记录过但没跳过 ⇒ 总数为 0，实际 %d", recorded.SkipsTotal)
	}
}

// TestHistoricalReportMatchesLiveSkips 断言两条路径逐字段一致（含派生布尔）。
//
// 用 JSON 比较而不是 reflect.DeepEqual：数值类型在两条路径不同（int vs float64），
// 而它们序列化成 JSON 完全相同 —— 见 Candidate.Config 的注释。逼出一种「为了绿
// 把 int 转 float64」的假一致，比不做断言更糟。
func TestHistoricalReportMatchesLiveSkips(t *testing.T) {
	live := reportFromOptimizer(reportWithSkips())

	// 把引擎报告按「落库 → 读回」的形状走一遍（不经 DB，只走转换函数）。
	engine := reportWithSkips()
	stored := skipRecordsToModel(engine.Skips)
	historical := buildReportFromTask(Task{Goal: live.Goal, Candidates: []Candidate{}}, nil, stored)

	if historical.SkipsStatus != live.SkipsStatus {
		t.Fatalf("状态不一致：live=%q historical=%q", live.SkipsStatus, historical.SkipsStatus)
	}
	liveJSON, err := json.Marshal(live.Skips)
	if err != nil {
		t.Fatalf("序列化 live 失败: %v", err)
	}
	histJSON, err := json.Marshal(historical.Skips)
	if err != nil {
		t.Fatalf("序列化 historical 失败: %v", err)
	}
	if string(liveJSON) != string(histJSON) {
		t.Fatalf("两条路径的跳过记录形状不一致：\nlive=%s\nhistory=%s", liveJSON, histJSON)
	}
	if historical.SkipsTotal != live.SkipsTotal {
		t.Fatalf("总数不一致：%d != %d", historical.SkipsTotal, live.SkipsTotal)
	}
	if len(historical.SkipCounts) != len(live.SkipCounts) {
		t.Fatalf("计数不一致：%v != %v", historical.SkipCounts, live.SkipCounts)
	}
}

// TestSkipRecordRecordDoesNotStoreDerivedFlags 断言派生布尔不落库（避免两份事实）。
func TestSkipRecordRecordDoesNotStoreDerivedFlags(t *testing.T) {
	rec := skipRecordsToModel(reportWithSkips().Skips)
	if len(rec) != 2 {
		t.Fatalf("应转换 2 条，实际 %d", len(rec))
	}
	// 落库形态只有 5 个字段；派生布尔由码计算。这条断言的方式是「结构体里没有它们」，
	// 用反射查一遍，防止有人日后觉得「顺手存一份更快」。
	raw, err := json.Marshal(rec[0])
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	for _, forbidden := range []string{"retriable", "blames_candidate", "needs_declaration_audit"} {
		if _, ok := m[forbidden]; ok {
			t.Fatalf("落库形态不得包含派生布尔 %q（同一事实存两份必然漂移）", forbidden)
		}
	}
	for _, want := range []string{"stage", "cause", "reason"} {
		if _, ok := m[want]; !ok {
			t.Fatalf("落库形态缺少字段 %q", want)
		}
	}
}

// TestSaveOutcomePersistsSkipRecords 走真 PostgreSQL：SaveOutcome → DB → GetHistoricalTask。
//
// 无库时跳过（与既有 controlplane 用例同一口径）：本文件其余用例覆盖两条路径的
// **形状一致性**，这一条覆盖「真的落库了没有」。
func TestSaveOutcomePersistsSkipRecords(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)

	task := model.NewTask("org_skip", "prj_skip", "prg_skip", "pvr_skip",
		"goal_skip", "wl_skip", "cc_skip", "跳过落库任务")
	task.ID = "task-skip-persist"
	if err := repo.Create(task); err != nil {
		t.Fatalf("任务落库失败: %v", err)
	}

	report := reportWithSkips()
	if err := NewPersister(repo).SaveOutcome(task.ID, report); err != nil {
		t.Fatalf("SaveOutcome 失败: %v", err)
	}

	// ① DB 层：skip_records 必须落成数组（不是 NULL）。
	row, err := repo.GetTask(task.ID)
	if err != nil {
		t.Fatalf("读取任务失败: %v", err)
	}
	if row.SkipRecords == nil {
		t.Fatal("skip_records 落成了 NULL：这会让历史路径读成「不知道」，而引擎其实记录过")
	}
	if len(row.SkipRecords) != 2 {
		t.Fatalf("应落 2 条跳过记录，实际 %d", len(row.SkipRecords))
	}

	// ② API 层：历史路径读回同样的三字段。
	got, err := NewPersister(repo).GetHistoricalTask(task.ID)
	if err != nil {
		t.Fatalf("GetHistoricalTask 失败: %v", err)
	}
	if got.Report == nil || got.Report.SkipsStatus != SkipsRecorded {
		t.Fatalf("历史路径应读成 recorded，实际 %+v", got.Report)
	}
	if got.Report.SkipsTotal != 2 {
		t.Fatalf("历史路径总数不对：%d", got.Report.SkipsTotal)
	}
	if got.Report.Skips[0].Cause == "" || got.Report.Skips[0].Stage == "" {
		t.Fatalf("历史路径丢了码或阶段：%+v", got.Report.Skips[0])
	}
}

// TestSaveOutcomeWithNoSkipsWritesEmptyArray 断言「记录过、没跳过」落成 [] 而不是 NULL。
//
// 这条是「nil 与 [] 结论相反」的落库侧验收：写错了，历史路径会把
// 「核对过、没跳过」读成「不知道」，而两者对用户的意义完全不同。
func TestSaveOutcomeWithNoSkipsWritesEmptyArray(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)

	task := model.NewTask("org_skip2", "prj_skip2", "prg_skip2", "pvr_skip2",
		"goal_skip2", "wl_skip2", "cc_skip2", "无跳过落库任务")
	task.ID = "task-skip-empty"
	if err := repo.Create(task); err != nil {
		t.Fatalf("任务落库失败: %v", err)
	}

	report := &optimizer.Report{Goal: &optimizer.Goal{MaxExperiments: 1}}
	optimizer.AttachSkips(report, nil) // 记录过、0 个
	if err := NewPersister(repo).SaveOutcome(task.ID, report); err != nil {
		t.Fatalf("SaveOutcome 失败: %v", err)
	}
	row, err := repo.GetTask(task.ID)
	if err != nil {
		t.Fatalf("读取任务失败: %v", err)
	}
	if row.SkipRecords == nil {
		t.Fatal("「记录过、没跳过」必须落成 []，落成 NULL 会让历史路径读成「不知道」")
	}
	got, err := NewPersister(repo).GetHistoricalTask(task.ID)
	if err != nil {
		t.Fatalf("GetHistoricalTask 失败: %v", err)
	}
	if got.Report.SkipsStatus != SkipsRecorded || got.Report.SkipsTotal != 0 {
		t.Fatalf("应读成 recorded + 0 个，实际 %+v", got.Report)
	}
}

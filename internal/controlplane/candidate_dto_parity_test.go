package controlplane

// 本文件是 T05 的验收：候选 DTO 的**规范形状**，且两条读取路径一致。
//
// # 修的是什么
//
// 同一个任务，两条路径产出的 Candidate 形状不同：
//
//	live（candidateFromOptimizer）   : Qualifications ✅   Reason ❌（不拷）
//	历史（loadCandidates）            : Qualifications ❌   Reason ✅
//
// 于是「同一事实在两条路径上说不同的话」。用户在任务刚跑完和重启后再看，
// 看到的是两套结论。
//
// # 三条测试分别守什么（缺一条就有一个方向漏掉）
//
//	TestCandidateDTOShapeFullyPopulated          —— 转换函数对 DTO 的**覆盖面**
//	                                                （round-trip 只能抓"两侧不一致"，
//	                                                 抓不到"两侧都漏"）
//	TestCandidateDTOHistoryMatchesLiveAfterReload —— 两条路径**逐字段一致**（含资格）
//	TestOldEvaluationWithoutQualificationsIsExplicitlyUnknown —— 旧数据不得被读成"无问题"

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// fullyPopulatedReport 构造一个**每个字段都非零**的候选（形状守卫的输入）。
//
// 刻意把 ParentID、Reason、Qualifications 都填上：只要某一个字段在转换函数里
// 被漏掉，断言就会红。若某个字段确实允许为空，必须进 assertDTOFullyPopulated
// 的豁免清单并写理由 —— 不允许用"跳过零值字段"之类隐式豁免（那会让守卫永远绿）。
func fullyPopulatedReport() *optimizer.Report {
	return &optimizer.Report{
		Candidates: []*optimizer.EvaluatedCandidate{
			{
				Candidate: &optimizer.Candidate{
					ID:       "cand-shape-1",
					ParentID: "cand-shape-parent",
					Config:   map[string]interface{}{"workers": 4},
				},
				Evaluation: &optimizer.Evaluation{
					Classification: optimizer.ClassValid,
					Correctness:    true,
					Metrics:        map[string]float64{"cost": 1.5},
					// 前后各留一个空格：live 路径若不 TrimSpace，就会与历史路径不等。
					Reason: "  统计显著退化 0.5%，未达最小实际效应 5%，不判退化  ",
				},
				Qualifications: []optimizer.Qualification{
					{
						Code:   optimizer.QualDependencyPartiallyUnprobed,
						Reason: "已核对的 1 条声明依赖均健康；另有 1 条**未做探测**（svc-be）",
					},
				},
			},
		},
	}
}

// dtoShapeExemptions 是**允许为空**的字段清单及其理由。
//
// 当前为空：这个 DTO 的每个字段都应该由转换函数填满。
// 将来若真出现"天然可空"的字段（例如只在源码候选上才有的字段），在这里登记理由，
// 而不是在断言里加 if 跳过 —— 白名单要写理由，是本仓库既有做法
// （见 optimizer/no_domain_words_test.go 的说明）。
var dtoShapeExemptions = map[string]string{}

// assertDTOFullyPopulated 断言 DTO 每个字段都被填上了。
//
// # 为什么用反射而不是逐个字段写断言
//
// 逐个写只能守住"今天已知的字段"。T05 的原始缺陷正是"两侧都漏了一个字段"——
// 那种缺陷不报错、不 panic，只会在某天有人问"为什么这个字段是空的"。
// 反射保证**将来新增字段时，若转换函数没填，这条立刻红**。
func assertDTOFullyPopulated(t *testing.T, label string, c Candidate) {
	t.Helper()
	// 豁免清单本身的自检：每条都必须有非空理由。
	for name, reason := range dtoShapeExemptions {
		if strings.TrimSpace(reason) == "" {
			t.Fatalf("豁免 %s 没写理由：白名单是最后手段，且每条都要写理由", name)
		}
	}

	v := reflect.ValueOf(c)
	typ := v.Type()
	zeroFields := make([]string, 0, 2)
	for i := 0; i < v.NumField(); i++ {
		name := typ.Field(i).Name
		if _, ok := dtoShapeExemptions[name]; ok {
			continue
		}
		if v.Field(i).IsZero() {
			zeroFields = append(zeroFields, name)
		}
	}
	if len(zeroFields) > 0 {
		sort.Strings(zeroFields)
		t.Fatalf("%s：转换函数漏填字段 %v —— 这类遗漏不会报错，只会在某天有人问「为什么它是空的」。"+
			"若该字段确实允许为空，请在 dtoShapeExemptions 登记并写明理由", label, zeroFields)
	}
}

// TestCandidateDTOShapeFullyPopulated 是架构师要求的形状守卫：两条路径都要填满。
func TestCandidateDTOShapeFullyPopulated(t *testing.T) {
	report := fullyPopulatedReport()

	// ① live 路径。
	live := candidateFromOptimizer(report.Candidates[0])
	assertDTOFullyPopulated(t, "live(candidateFromOptimizer)", live)

	// ② 历史路径（落库 → 读回）。
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	taskID := createTaskForDTO(t, repo)
	if err := NewPersister(repo).SaveOutcome(taskID, report); err != nil {
		t.Fatalf("SaveOutcome 失败: %v", err)
	}
	history := NewPersister(repo).loadCandidates(taskID)
	if len(history) != 1 {
		t.Fatalf("应读回 1 个候选，实际 %d", len(history))
	}
	assertDTOFullyPopulated(t, "history(loadCandidates)", history[0])
}

// TestCandidateDTOHistoryMatchesLiveAfterReload 验证两条路径**逐字段一致**（含资格）。
//
// # 「重启」是模拟的（说清没覆盖什么）
//
// 本用例用**同一条 PostgreSQL DSN 新建一个连接与 Repository/Persister**，
// 不复用任何内存态 —— 覆盖的是：DB 往返、jsonb 序列化、迁移幂等。
//
// **没覆盖**：进程重启会丢掉的进程内状态（adapter `Registry`、`CandidateManager`、
// package 级缓存）。真重启后出问题时，请先看这几处，而不是怀疑本用例。
func TestCandidateDTOHistoryMatchesLiveAfterReload(t *testing.T) {
	report := fullyPopulatedReport()
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	taskID := createTaskForDTO(t, repo)
	if err := NewPersister(repo).SaveOutcome(taskID, report); err != nil {
		t.Fatalf("SaveOutcome 失败: %v", err)
	}

	// 模拟重启：新的连接 + 新的 Repository/Persister（同一 DSN，不复用内存态）。
	freshDB, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Fatalf("重新连接失败: %v", err)
	}
	freshRepo := store.NewRepository(freshDB)

	live := candidateFromOptimizer(report.Candidates[0])
	history := NewPersister(freshRepo).loadCandidates(taskID)
	if len(history) != 1 {
		t.Fatalf("应读回 1 个候选，实际 %d", len(history))
	}
	h := history[0]

	// 逐字段对照。**只用一处允许差异**（下面单独断言），其余必须逐字相等。
	if h.CandidateID != live.CandidateID {
		t.Fatalf("CandidateID 不一致: live=%q history=%q", live.CandidateID, h.CandidateID)
	}
	if h.ParentID != live.ParentID {
		t.Fatalf("ParentID 不一致: live=%q history=%q", live.ParentID, h.ParentID)
	}
	if h.Classification != live.Classification {
		t.Fatalf("Classification 不一致: live=%q history=%q", live.Classification, h.Classification)
	}
	if h.Correctness != live.Correctness {
		t.Fatalf("Correctness 不一致: live=%v history=%v", live.Correctness, h.Correctness)
	}
	if h.Reason != live.Reason {
		t.Fatalf("Reason 不一致（T05 的原始缺口之一）: live=%q history=%q —— "+
			"若差在空白，检查 live 路径是否漏了 TrimSpace（写库时 Trim 过）",
			live.Reason, h.Reason)
	}
	// Config 按 **JSON 契约**比较，不按 Go 级 DeepEqual。
	//
	// 原因（实测发现，值得记一笔）：jsonb 往返会把整数读成 float64 ——
	// live 的 {"workers": 4} 里 4 是 int，历史读回是 float64(4)。
	// 两者**序列化后的 JSON 完全相同**，前端/CLI 看不出差别，但 reflect.DeepEqual 会不等。
	// DTO 是 JSON 契约，判据就该用 JSON；用 DeepEqual 会逼出一种"为了过测试而
	// 把 int 转成 float64"的假一致。
	if !sameJSON(t, live.Config, h.Config) {
		t.Fatalf("Config 的 JSON 形状不一致（DTO 是 JSON 契约，这里必须按 JSON 比）: live=%s history=%s",
			mustJSON(t, live.Config), mustJSON(t, h.Config))
	}
	if !sameJSON(t, live.Metrics, h.Metrics) {
		t.Fatalf("Metrics 的 JSON 形状不一致: live=%s history=%s",
			mustJSON(t, live.Metrics), mustJSON(t, h.Metrics))
	}

	// 资格（T05 的核心）：两条路径都要有，且逐条相等。
	if h.QualificationsStatus != QualificationsRecorded {
		t.Fatalf("历史路径的资格状态应为 %q，实际 %q（落库后不该是「未记录」）",
			QualificationsRecorded, h.QualificationsStatus)
	}
	if live.QualificationsStatus != QualificationsRecorded {
		t.Fatalf("实时路径的资格状态应为 %q，实际 %q", QualificationsRecorded, live.QualificationsStatus)
	}
	if len(h.Qualifications) != len(live.Qualifications) {
		t.Fatalf("资格条数不一致: live=%d history=%d（live=%+v history=%+v）",
			len(live.Qualifications), len(h.Qualifications), live.Qualifications, h.Qualifications)
	}
	for i := range live.Qualifications {
		if h.Qualifications[i] != live.Qualifications[i] {
			t.Fatalf("第 %d 条资格不一致: live=%+v history=%+v",
				i, live.Qualifications[i], h.Qualifications[i])
		}
	}
}

// TestOldEvaluationWithoutQualificationsIsExplicitlyUnknown 守旧数据那一格。
//
// T05 之前的评价行没有资格列（NULL）。这条断言两件事：
//
//	① 状态必须是 not_persisted（"不知道"），不是 recorded（"无问题"）
//	② 资格数组为空，但**消费方不允许据此判断"无问题"** —— 所以状态必须显式
//
// 这正是架构师那条「两套表示一定会漂移，契约层真源只有 status」的可执行形式。
func TestOldEvaluationWithoutQualificationsIsExplicitlyUnknown(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	taskID := createTaskForDTO(t, repo)

	// 直接造一条「T05 之前形态」的评价行：Qualifications 为 nil（DB 里 NULL）。
	cand := model.NewCandidate(taskID, "parameter", map[string]interface{}{"workers": 2})
	cand.ID = "cand-legacy"
	cand.Status = optimizer.ClassValid
	if err := repo.UpsertCandidate(cand); err != nil {
		t.Fatalf("候选落库失败: %v", err)
	}
	ev := model.NewEvaluation(taskID, cand.ID)
	ev.EvaluationStatus = optimizer.ClassValid
	ev.CorrectnessResult = map[string]interface{}{"passed": true, "reason": "旧评价"}
	ev.PerformanceResult = map[string]interface{}{"cost": 1.0}
	ev.Qualifications = nil // ← 关键：旧行没有资格列
	if err := repo.Create(ev); err != nil {
		t.Fatalf("评价落库失败: %v", err)
	}

	dtos := NewPersister(repo).loadCandidates(taskID)
	if len(dtos) != 1 {
		t.Fatalf("应读回 1 个候选，实际 %d", len(dtos))
	}
	d := dtos[0]
	if d.QualificationsStatus != QualificationsNotPersisted {
		t.Fatalf("旧行（资格未记录）的状态应为 %q，实际 %q —— "+
			"若为 %q 就是把「不知道」读成了「核对过、无问题」",
			QualificationsNotPersisted, d.QualificationsStatus, QualificationsRecorded)
	}
	if len(d.Qualifications) != 0 {
		t.Fatalf("旧行不该凭空有资格码: %+v", d.Qualifications)
	}
	// Reason 仍要读出来（旧行的 reason 一直是有的，T05 不改这一半）。
	if d.Reason != "旧评价" {
		t.Fatalf("旧行的 Reason 应读回，实际 %q", d.Reason)
	}
}

// TestRecordedWithNoQualificationsIsNotEmptyState 守另一侧：
// 「记录过、确实没有资格问题」必须是 recorded + 空数组，而不是 not_persisted。
//
// 两个方向都要守：只守"旧行是未知"会让新行也被读成未知（等于把资格功能关掉）。
func TestRecordedWithNoQualificationsIsNotEmptyState(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	taskID := createTaskForDTO(t, repo)

	report := &optimizer.Report{Candidates: []*optimizer.EvaluatedCandidate{{
		Candidate:  &optimizer.Candidate{ID: "cand-clean", Config: map[string]interface{}{"workers": 2}},
		Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassValid, Correctness: true, Metrics: map[string]float64{"cost": 1}},
		// 没有资格（纯计算程序）—— 但这是**记录过**的结论。
	}}}
	if err := NewPersister(repo).SaveOutcome(taskID, report); err != nil {
		t.Fatalf("SaveOutcome 失败: %v", err)
	}

	dtos := NewPersister(repo).loadCandidates(taskID)
	if len(dtos) != 1 {
		t.Fatalf("应读回 1 个候选，实际 %d", len(dtos))
	}
	if dtos[0].QualificationsStatus != QualificationsRecorded {
		t.Fatalf("写库时已显式写空数组 ⇒ 状态应为 %q，实际 %q",
			QualificationsRecorded, dtos[0].QualificationsStatus)
	}
	if len(dtos[0].Qualifications) != 0 {
		t.Fatalf("不该有资格码: %+v", dtos[0].Qualifications)
	}
}

// createTaskForDTO 建一条任务行（候选/评价有外键指向它），返回 taskID。
func createTaskForDTO(t *testing.T, repo *store.Repository) string {
	t.Helper()
	task := model.NewTask("org-dto", "prj-dto", "prg-dto", "pvr-dto",
		"goal-dto", "wl-dto", "cc-dto", fmt.Sprintf("DTO 形状任务 %s", t.Name()))
	if err := repo.Create(task); err != nil {
		t.Fatalf("任务落库失败: %v", err)
	}
	return task.ID
}

// mustJSON 把值序列化为稳定的 JSON 字符串（encoding/json 对 map 键排序）。
func mustJSON(t *testing.T, v interface{}) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	return string(b)
}

// sameJSON 按 JSON 序列化结果比较两个值。
func sameJSON(t *testing.T, a, b interface{}) bool {
	t.Helper()
	return mustJSON(t, a) == mustJSON(t, b)
}

// TestCandidateWithoutEvaluationRowIsUnknown 守「连评价行都没有」这一格。
//
// 一个候选可能因为任务中断/落库失败而没有评价行。此时资格同样**未记录** ——
// 不能因为在循环外就落成"无问题"（那会把"没跑到评价"读成"核对过、干净"）。
func TestCandidateWithoutEvaluationRowIsUnknown(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	taskID := createTaskForDTO(t, repo)

	cand := model.NewCandidate(taskID, "parameter", map[string]interface{}{"workers": 2})
	cand.ID = "cand-no-eval"
	cand.Status = "GENERATED"
	if err := repo.UpsertCandidate(cand); err != nil {
		t.Fatalf("候选落库失败: %v", err)
	}

	dtos := NewPersister(repo).loadCandidates(taskID)
	if len(dtos) != 1 {
		t.Fatalf("应读回 1 个候选，实际 %d", len(dtos))
	}
	if dtos[0].QualificationsStatus != QualificationsNotPersisted {
		t.Fatalf("没有评价行 ⇒ 资格未记录，状态应为 %q，实际 %q",
			QualificationsNotPersisted, dtos[0].QualificationsStatus)
	}
}

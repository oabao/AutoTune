package controlplane

import (
	"strings"
	"testing"

	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// 本文件守住「失败原因落库且能被 API 读回」。
//
// 只把它写进事件流是不够的：事件流是瞬时展示，任务详情/最终报告都要从 DB 读。
// 真实事故里 evaluations.correctness_result 只有 {"passed": false}，用户重开页面后
// 连「当时是什么错」都看不到，只能重新跑实验复现。
//
// 因此本用例走真 PostgreSQL：SaveOutcome → DB → loadCandidates（API 数据源）。

// TestSaveOutcomePersistsCorrectnessReason 验证 reason 一路落到 DB 与 API DTO。
func TestSaveOutcomePersistsCorrectnessReason(t *testing.T) {
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)

	task := model.NewTask("org_reason", "prj_reason", "prg_reason", "pvr_reason",
		"goal_reason", "wl_reason", "cc_reason", "原因落库任务")
	task.ID = "task-reason-1"
	if err := repo.Create(task); err != nil {
		t.Fatalf("任务落库失败: %v", err)
	}

	const reason = "运行目标程序失败: exit status 9\nnode: --gc-interval= is not allowed in NODE_OPTIONS"
	report := &optimizer.Report{
		Candidates: []*optimizer.EvaluatedCandidate{
			{
				Candidate: &optimizer.Candidate{ID: "cand-bad", Config: map[string]interface{}{"gc_interval": 1000}},
				Evaluation: &optimizer.Evaluation{
					Classification: optimizer.ClassInvalid,
					Correctness:    false,
					Metrics:        map[string]float64{},
					Reason:         reason,
				},
			},
			{
				Candidate: &optimizer.Candidate{ID: "cand-ok", Config: map[string]interface{}{"workers": 2}},
				Evaluation: &optimizer.Evaluation{
					Classification: optimizer.ClassValid,
					Correctness:    true,
					Metrics:        map[string]float64{"cpu_seconds": 0.1},
				},
			},
		},
	}
	if serr := NewPersister(repo).SaveOutcome(task.ID, report); serr != nil {
		t.Fatalf("SaveOutcome 失败: %v", serr)
	}

	// 1. DB 层：correctness_result 必须带 reason（换行原样保留，DB 是原文的事实源）。
	rows, lerr := repo.ListEvaluations("cand-bad")
	if lerr != nil || len(rows) == 0 {
		t.Fatalf("读取评价失败: err=%v rows=%d", lerr, len(rows))
	}
	got, _ := rows[0].CorrectnessResult["reason"].(string)
	if got != reason {
		t.Fatalf("DB 应保存完整原因（含换行），实际 %q", got)
	}

	// 2. API 层：候选 DTO 必须能把 reason 读回来（否则前端仍然只能显示「候选无效」）。
	dtos := NewPersister(repo).loadCandidates(task.ID)
	var found bool
	for _, d := range dtos {
		if d.CandidateID != "cand-bad" {
			continue
		}
		found = true
		if !strings.Contains(d.Reason, "not allowed in NODE_OPTIONS") {
			t.Fatalf("候选 DTO 应带失败原因，实际 %q", d.Reason)
		}
	}
	if !found {
		t.Fatalf("未从 DB 读回 cand-bad，实际 %d 个候选", len(dtos))
	}

	// 3. 成功的候选不该出现空 reason 键（避免前端把空串渲染成「原因：」）。
	for _, d := range dtos {
		if d.CandidateID == "cand-ok" && d.Reason != "" {
			t.Fatalf("VALID 候选不应带 reason，实际 %q", d.Reason)
		}
	}
}

package controlplane

import (
	"encoding/json"
	"strings"
	"testing"

	"rsi-platform/internal/optimizer"
)

// 本文件守「资格限定在 API 里可见」（P1-3 T02，P0-2 的残留缺口）。
//
// # 缺口是什么
//
// `optimizer.EvaluatedCandidate.Qualifications` 早就存在，P0-2 也修好了
// 「产生资格」与「按资格筛 Pareto 前沿」。但 `candidateFromOptimizer`
// （dto.go）是**逐字段拷贝**，没有拷它 —— 于是：
//
//	Pareto 前沿里少了一个候选（筛选生效了）
//	但 API/前端看不到任何理由（字段根本不在 DTO 里）
//
// 用户看到的现象是「我的候选凭空消失了」。这类缺口的害处不在于数据错，
// 而在于**正确性无法被人看到**：平台做对了判断，却让判断变成黑箱。

// TestCandidateFromOptimizerCopiesQualifications 钉住逐条拷贝与「是否剥夺」。
func TestCandidateFromOptimizerCopiesQualifications(t *testing.T) {
	ec := &optimizer.EvaluatedCandidate{
		Candidate:  &optimizer.Candidate{ID: "cand-1", Config: map[string]interface{}{}},
		Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassValid},
		Qualifications: []optimizer.Qualification{
			{Code: optimizer.QualDependencyPartiallyUnprobed, Reason: "已核对的 1 条均健康；另有 1 条未做探测"},
			{Code: optimizer.QualRollbackUnverified, Reason: "回滚已执行但未核验"},
		},
	}
	c := candidateFromOptimizer(ec)

	if len(c.Qualifications) != 2 {
		t.Fatalf("资格限定没有拷进 DTO（用户看不到为什么被排除）: %+v", c.Qualifications)
	}
	if c.Qualifications[0].Code != optimizer.QualDependencyPartiallyUnprobed {
		t.Fatalf("码不对: %+v", c.Qualifications[0])
	}
	if c.Qualifications[0].Reason == "" {
		t.Fatal("Reason 必须带上：那句中文是给用户看的唯一解释")
	}
	// 服务端算好「是否剥夺」：前端自己维护码表必然漂移成「提示/排除」不分。
	if c.Qualifications[0].Disqualifying {
		t.Fatal("部分未探测不得标成剥夺（它会静默把可用数据标成不可用）")
	}
	if !c.Qualifications[1].Disqualifying {
		t.Fatal("回滚未核验必须标成剥夺（它默认就在剥夺集合里）")
	}
}

// TestCandidateQualificationsJSONShape 钉住对外 JSON 形状。
//
// 前端/CLI 直接读这些键，改名等于悄悄改 API。
func TestCandidateQualificationsJSONShape(t *testing.T) {
	c := Candidate{
		CandidateID: "cand-1",
		Qualifications: []CandidateQualification{
			{
				Code:          optimizer.QualDependencyPartiallyUnprobed,
				Reason:        "已核对的 1 条声明依赖均健康；另有 1 条未做探测（starrocks-be）",
				Disqualifying: false,
			},
		},
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	got := string(raw)
	for _, want := range []string{
		`"qualifications"`,
		`"code":"DEPENDENCY_PARTIALLY_UNPROBED"`,
		`"disqualifying":false`,
		`"reason":"已核对的 1 条声明依赖均健康`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("JSON 里缺少 %s：%s", want, got)
		}
	}
}

// TestCandidateWithoutQualificationsOmitsField 验证空资格不出现。
//
// 「有限定」这个信号必须靠字段存在与否来表达：每条候选都带一个空数组，
// 前端就得自己判断「空 = 没问题」，而它分不清「没问题」与「没填」。
func TestCandidateWithoutQualificationsOmitsField(t *testing.T) {
	c := candidateFromOptimizer(&optimizer.EvaluatedCandidate{
		Candidate:  &optimizer.Candidate{ID: "cand-2", Config: map[string]interface{}{}},
		Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassValid},
	})
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	// 断言要**精确到带引号+冒号的键名**：T05 新增了兄弟字段 qualifications_status，
	// 用裸 "qualifications" 匹配会误命中它（本断言的本意是"数组字段不出现"）。
	if strings.Contains(string(raw), `"qualifications":`) {
		t.Fatalf("无资格时不该出现 qualifications 数组字段: %s", raw)
	}
}

// TestReportFromOptimizerCarriesQualificationsToFront 验证报告两条路径都带。
//
// Candidates 与 ParetoFront 走同一个转换函数；漏一边会让「进了前沿的候选」
// 与「没进前沿的候选」里有一半没有资格说明。
func TestReportFromOptimizerCarriesQualificationsToFront(t *testing.T) {
	ec := &optimizer.EvaluatedCandidate{
		Candidate:      &optimizer.Candidate{ID: "cand-3", Config: map[string]interface{}{}},
		Evaluation:     &optimizer.Evaluation{Classification: optimizer.ClassValid},
		Qualifications: []optimizer.Qualification{{Code: optimizer.QualDependencyUnhealthy, Reason: "建议性"}},
	}
	r := reportFromOptimizer(&optimizer.Report{
		Goal:        &optimizer.Goal{ID: "goal-1"},
		Candidates:  []*optimizer.EvaluatedCandidate{ec},
		ParetoFront: []*optimizer.EvaluatedCandidate{ec},
	})
	if len(r.Candidates) != 1 || len(r.Candidates[0].Qualifications) != 1 {
		t.Fatalf("Candidates 里没有资格限定: %+v", r.Candidates)
	}
	if len(r.ParetoFront) != 1 || len(r.ParetoFront[0].Qualifications) != 1 {
		t.Fatalf("ParetoFront 里没有资格限定: %+v", r.ParetoFront)
	}
}

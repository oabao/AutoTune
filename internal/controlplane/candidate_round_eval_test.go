package controlplane

import (
	"strings"
	"testing"

	"rsi-platform/internal/optimizer"
)

// 本文件测试 ③ 的「候选轮评价」：双收益、分类、Pareto。
//
// 为什么是「包一层」而不是重写统计：
//
//	单候选的统计判定（BCa Bootstrap + Welch 交叉验证 + alpha spending + BH）
//	已经在 optimizer.Evaluate / EvaluateWithBaselineStats 里做完了，
//	且有 DEC-013 客户拍板的语义（不显著 ⇒ PROMISING，交叉验证不一致取保守）。
//	在 controlplane 重写一遍必然出现两套阈值、两种口径 ——
//	而报告上分不出哪条数据用的哪套。
//
// 本层真正要加的是**双收益**：
//
//	VersusCurrentAccepted  相对当前已接受版本
//	VersusOriginalBaseline 相对原始基线
//
// 只保存一个 Improvement 就无法回答「相对当前版本有收益，但相对原始基线
// 已经退化」—— 而这正是连续演进里最常见、也最容易被误判的情形：
// 每一步都小赚，累计下来比起点还差。

// ============================================================
// 夹具
// ============================================================

func minGoal(metric string) optimizer.Goal {
	return optimizer.Goal{
		ID:             "g1",
		Minimize:       []string{metric},
		MaxExperiments: 10,
	}
}

// ============================================================
// 1. 双收益必须两套都给，不能压成一个数字
// ============================================================

// TestDoubleBenefitReportsBothDirections 是本特性的核心断言。
//
// 构造一个「相对当前版本更好、但相对原始基线更差」的候选：
// 只保存单个 Improvement 的实现会把它判成「有收益」，
// 而真相是它把整体拉回了比起点更差的位置。
func TestDoubleBenefitReportsBothDirections(t *testing.T) {
	goal := minGoal("latency_p99")

	got := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID: "cand-1",
		Candidate:   recWithHash(t, "cand-1", "m1"),
		Samples:     map[string][]float64{"latency_p99": {120, 121, 122, 119, 120}},
		// 当前已接受版本：130（比候选差）
		CurrentAccepted: map[string][]float64{"latency_p99": {130, 131, 129, 132, 130}},
		// 原始基线：100（比候选好）
		OriginalBaseline: map[string][]float64{"latency_p99": {100, 101, 99, 100, 100}},
		Goal:             goal,
	})

	if got.Benefit.VersusCurrentAccepted["latency_p99"] == 0 {
		t.Fatal("没有给出「相对当前已接受版本」的收益")
	}
	if got.Benefit.VersusOriginalBaseline["latency_p99"] == 0 {
		t.Fatal("没有给出「相对原始基线」的收益")
	}

	// 相对当前版本：130 → 120，改善约 +7.7%（minimize 指标，变小是改善）
	vc := got.Benefit.VersusCurrentAccepted["latency_p99"]
	if vc <= 0 {
		t.Fatalf("相对当前版本应体现改善（正数），实际 %v", vc)
	}
	// 相对原始基线：100 → 120，退化 −20%
	vo := got.Benefit.VersusOriginalBaseline["latency_p99"]
	if vo >= 0 {
		t.Fatalf("相对原始基线应体现退化（负数），实际 %v —— "+
			"只存一个 Improvement 的实现在这里会给出「有收益」", vo)
	}
}

// TestDoubleBenefitRegressionAgainstOriginalIsFlagged 验证
// 「相对当前版本改善但相对原始基线退化」被显式标出。
//
// 这种候选不能简单判 VALID：它在持续演进里会一路把小改善攒成
// 整体大幅退步。
func TestDoubleBenefitRegressionAgainstOriginalIsFlagged(t *testing.T) {
	goal := minGoal("latency_p99")
	got := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID:      "cand-1",
		Candidate:        recWithHash(t, "cand-1", "m1"),
		Samples:          map[string][]float64{"latency_p99": {120, 121, 122, 119, 120}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {130, 131, 129, 132, 130}},
		OriginalBaseline: map[string][]float64{"latency_p99": {100, 101, 99, 100, 100}},
		Goal:             goal,
	})

	if !got.RegressedVsOriginal {
		t.Fatal("相对原始基线退化未被标出：连续演进会把这点累积成整体退步")
	}
	if got.Classification == optimizer.ClassValid || got.Classification == optimizer.ClassParetoOptimal {
		t.Fatalf("相对原始基线退化却判成 %s", got.Classification)
	}
	if !strings.Contains(got.Reason, "原始基线") && !strings.Contains(got.Reason, "original") {
		t.Fatalf("原因没提到原始基线退化: %q", got.Reason)
	}
}

// TestBothDirectionsImproveIsValid 是对照组：两个方向都改善才判 VALID。
//
// 没有它，一个「永远标 RegressedVsOriginal」的实现也能让上面两条测试通过。
func TestBothDirectionsImproveIsValid(t *testing.T) {
	goal := minGoal("latency_p99")
	got := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID:      "cand-1",
		Candidate:        recWithHash(t, "cand-1", "m1"),
		// 注意：两组样本方差不能同时为 0，否则统计检验无法执行
		// （DEC-013 第 7 条：零方差下的「显著」全是假的）。夹具必须带真实抖动。
		Samples:          map[string][]float64{"latency_p99": {78, 83, 79, 81, 80, 77, 82}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {128, 133, 129, 132, 130, 127, 131}},
		OriginalBaseline: map[string][]float64{"latency_p99": {98, 103, 99, 102, 100, 97, 101}},
		Goal:             goal,
	})
	if got.RegressedVsOriginal {
		t.Fatal("两个方向都改善却标了相对原始基线退化")
	}
	if got.Classification != optimizer.ClassValid {
		t.Fatalf("两个方向都改善应判 VALID，实际 %s（%s）", got.Classification, got.Reason)
	}
}

// ============================================================
// 2. 不显著 ⇒ PROMISING，且不进 Pareto
// ============================================================

// TestNoSignificantDifferenceIsPromising 验证噪声大的候选判 PROMISING。
//
// DEC-013 拍板：不显著时宁可多跑一轮也不下错结论。
// 关键断言：PROMISING 不能进 Pareto 前沿 ——
// 否则「样本不足」会和「已验证最优」混在同一个前沿里。
func TestNoSignificantDifferenceIsPromising(t *testing.T) {
	goal := minGoal("latency_p99")
	got := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID:      "cand-1",
		Candidate:        recWithHash(t, "cand-1", "m1"),
		Samples:          map[string][]float64{"latency_p99": {100, 140, 80, 160, 100, 130, 90, 150}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {100, 140, 80, 160, 100, 130, 90, 150}},
		OriginalBaseline: map[string][]float64{"latency_p99": {100, 140, 80, 160, 100, 130, 90, 150}},
		Goal:             goal,
	})
	if got.Classification != optimizer.ClassPromising {
		t.Fatalf("高方差且无差异应判 PROMISING，实际 %s（%s）", got.Classification, got.Reason)
	}
	if got.ParetoEligible {
		t.Fatal("PROMISING 候选被标记为可进 Pareto 前沿：「样本不足」会和「已验证最优」混在一起")
	}
}

// TestInsufficientSamplesIsPromising 验证样本不足判 PROMISING（DEC-013 第 7 条）。
func TestInsufficientSamplesIsPromising(t *testing.T) {
	goal := minGoal("latency_p99")
	got := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID:      "cand-1",
		Candidate:        recWithHash(t, "cand-1", "m1"),
		Samples:          map[string][]float64{"latency_p99": {90}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {130}},
		OriginalBaseline: map[string][]float64{"latency_p99": {100}},
		Goal:             goal,
	})
	if got.Classification != optimizer.ClassPromising {
		t.Fatalf("样本不足应判 PROMISING（不猜），实际 %s（%s）", got.Classification, got.Reason)
	}
	if got.ParetoEligible {
		t.Fatal("样本不足的候选进了 Pareto 前沿")
	}
}

// ============================================================
// 3. Pareto 输入过滤
// ============================================================

// TestParetoExcludesIneligible 验证 INVALID / PROMISING / 退化候选都进不了前沿。
//
// 只测「两个候选里挑一个」是本文件最容易写出的假绿：
// 前沿里混进一个 PROMISING 候选在两候选场景下看不出来。
func TestParetoExcludesIneligible(t *testing.T) {
	goal := minGoal("latency_p99")

	// 一个明确好的候选（两个方向都改善、样本充分、方差小）
	good := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID:      "good",
		Candidate:        recWithHash(t, "good", "mg"),
		Samples:          map[string][]float64{"latency_p99": {78, 83, 79, 81, 80, 77}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {128, 133, 129, 132, 130, 127}},
		OriginalBaseline: map[string][]float64{"latency_p99": {98, 103, 99, 102, 100, 97}},
		Goal:             goal,
	})
	// 一个 PROMISING（样本不足）
	promising := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID:      "promising",
		Candidate:        recWithHash(t, "promising", "mp"),
		Samples:          map[string][]float64{"latency_p99": {70}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {130}},
		OriginalBaseline: map[string][]float64{"latency_p99": {100}},
		Goal:             goal,
	})
	// 一个相对原始基线退化
	regressed := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID:      "regressed",
		Candidate:        recWithHash(t, "regressed", "mr"),
		Samples:          map[string][]float64{"latency_p99": {118, 123, 119, 121, 120, 117}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {128, 133, 129, 132, 130, 127}},
		OriginalBaseline: map[string][]float64{"latency_p99": {98, 103, 99, 102, 100, 97}},
		Goal:             goal,
	})

	if good.Classification != optimizer.ClassValid {
		t.Fatalf("夹具问题：good 应 VALID，实际 %s（%s）", good.Classification, good.Reason)
	}

	front := BuildParetoFront([]CandidateRoundEvaluation{good, promising, regressed}, goal.Minimize)
	if len(front) != 1 {
		t.Fatalf("前沿应只含 1 个候选，实际 %d: %v", len(front), front)
	}
	if front[0] != "good" {
		t.Fatalf("前沿成员不对: %v", front)
	}
}

// TestParetoThreeObjectives 验证三目标场景下的支配关系。
//
// 只测两目标是最容易漏的：三目标时「A 在两个目标上更好、
// 在第三个上更差」是不支配关系，容易被误判成支配。
func TestParetoThreeObjectives(t *testing.T) {
	// a 在 m1/m2 更好、m3 更差；b 相反 ⇒ 互不支配
	a := CandidateRoundEvaluation{
		CandidateID:    "a", ParetoEligible: true,
		Samples: map[string][]float64{"m1": {1, 1, 1}, "m2": {1, 1, 1}, "m3": {9, 9, 9}},
	}
	b := CandidateRoundEvaluation{
		CandidateID:    "b", ParetoEligible: true,
		Samples: map[string][]float64{"m1": {5, 5, 5}, "m2": {5, 5, 5}, "m3": {1, 1, 1}},
	}
	front := BuildParetoFront([]CandidateRoundEvaluation{a, b}, []string{"m1", "m2", "m3"})
	if len(front) != 2 {
		t.Fatalf("a 与 b 互不支配，前沿应含 2 个，实际 %v", front)
	}
}

// TestParetoDominatedExcluded 验证被支配者被剔除。
func TestParetoDominatedExcluded(t *testing.T) {
	better := CandidateRoundEvaluation{
		CandidateID: "better", ParetoEligible: true,
		Samples: map[string][]float64{"m1": {1, 1, 1}, "m2": {1, 1, 1}},
	}
	worse := CandidateRoundEvaluation{
		CandidateID: "worse", ParetoEligible: true,
		Samples: map[string][]float64{"m1": {2, 2, 2}, "m2": {2, 2, 2}},
	}
	front := BuildParetoFront([]CandidateRoundEvaluation{better, worse}, []string{"m1", "m2"})
	if len(front) != 1 || front[0] != "better" {
		t.Fatalf("被支配者未被剔除: %v", front)
	}
}

// TestParetoStableUnderInputOrder 验证输入顺序不影响结果。
//
// 若实现依赖 map 遍历顺序或 slice 顺序，同一批候选两次运行会
// 给出不同前沿 —— 而「哪个候选被记为最优」会随运行漂移。
func TestParetoStableUnderInputOrder(t *testing.T) {
	a := CandidateRoundEvaluation{
		CandidateID: "a", ParetoEligible: true,
		Samples: map[string][]float64{"m1": {1, 1, 1}, "m2": {9, 9, 9}},
	}
	b := CandidateRoundEvaluation{
		CandidateID: "b", ParetoEligible: true,
		Samples: map[string][]float64{"m1": {5, 5, 5}, "m2": {1, 1, 1}},
	}
	f1 := BuildParetoFront([]CandidateRoundEvaluation{a, b}, []string{"m1", "m2"})
	f2 := BuildParetoFront([]CandidateRoundEvaluation{b, a}, []string{"m1", "m2"})
	if strings.Join(f1, ",") != strings.Join(f2, ",") {
		t.Fatalf("输入顺序改变了前沿: %v vs %v", f1, f2)
	}
}

// ============================================================
// 4. 正确性失败 / 实验无效 ⇒ 不参与评价
// ============================================================

// TestCorrectnessFailureIsInvalid 验证正确性失败判 INVALID 且不进前沿。
//
// 性能再好也不能接受一个算错的候选 —— 这是硬约束。
func TestCorrectnessFailureIsInvalid(t *testing.T) {
	goal := minGoal("latency_p99")
	got := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID:      "cand-1",
		Candidate:        recWithHash(t, "cand-1", "m1"),
		Samples:          map[string][]float64{"latency_p99": {10, 10, 10, 10}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {130, 131, 129, 132}},
		OriginalBaseline: map[string][]float64{"latency_p99": {100, 101, 99, 100}},
		CorrectnessFailed: true,
		Goal:              goal,
	})
	if got.Classification != optimizer.ClassInvalid {
		t.Fatalf("正确性失败应判 INVALID，实际 %s", got.Classification)
	}
	if got.ParetoEligible {
		t.Fatal("正确性失败的候选进了 Pareto 前沿")
	}
}

// TestInvalidExperimentIsNotEvaluated 验证实验本身无效时不做统计判断。
//
// 对「没跑成的实验」做统计检验，会拿半截数据得出结论 ——
// 而这类数据往往是因为资源被抢、进程被 OOM 杀掉才不完整。
func TestInvalidExperimentIsNotEvaluated(t *testing.T) {
	goal := minGoal("latency_p99")
	got := EvaluateCandidateRound(CandidateRoundInput{
		CandidateID:      "cand-1",
		Candidate:        recWithHash(t, "cand-1", "m1"),
		Samples:          map[string][]float64{"latency_p99": {10, 10}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {130, 131}},
		OriginalBaseline: map[string][]float64{"latency_p99": {100, 101}},
		ExperimentInvalid: true,
		Goal:              goal,
	})
	if got.Classification != optimizer.ClassInvalid {
		t.Fatalf("实验无效应判 INVALID，实际 %s", got.Classification)
	}
	// 无效实验不能给出「有利收益」的数字
	for m, v := range got.Benefit.VersusCurrentAccepted {
		if v > 0 {
			t.Fatalf("无效实验给出了正收益 %s=%v（会被当成真实改善）", m, v)
		}
	}
}

// ============================================================
// 5. 原因可复现
// ============================================================

// TestRoundReasonIsDeterministic 验证同输入多次评价给出同一原因。
//
// 原因要落库供对账；含时间/随机/map 顺序时无法对账。
func TestRoundReasonIsDeterministic(t *testing.T) {
	goal := minGoal("latency_p99")
	in := CandidateRoundInput{
		CandidateID:      "cand-1",
		Candidate:        recWithHash(t, "cand-1", "m1"),
		Samples:          map[string][]float64{"latency_p99": {120, 121, 122, 119, 120}},
		CurrentAccepted:  map[string][]float64{"latency_p99": {130, 131, 129, 132, 130}},
		OriginalBaseline: map[string][]float64{"latency_p99": {100, 101, 99, 100, 100}},
		Goal:             goal,
	}
	first := EvaluateCandidateRound(in)
	for i := 0; i < 10; i++ {
		got := EvaluateCandidateRound(in)
		if got.Classification != first.Classification || got.Reason != first.Reason {
			t.Fatalf("第 %d 次评价与首次不一致:\n A: %s / %q\n B: %s / %q",
				i, first.Classification, first.Reason, got.Classification, got.Reason)
		}
	}
}

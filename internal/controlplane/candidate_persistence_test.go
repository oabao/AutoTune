package controlplane

import (
	"strings"
	"testing"

	"rsi-platform/internal/optimizer"
)

// 本文件测试 ③ 的「不可变持久化」与「回传 ②」。
//
// 两个必须分开看的事情：
//
//	持久化：候选 / 物化 / 实验 / 评价都是**事实**，只能追加，不能覆盖
//	回传：把本轮结论变成 ② 认识的六类状态
//
// 为什么「不能覆盖」是硬要求：
//
//	候选被覆盖后，「这个候选到底试的是什么」永远答不上来 ——
//	而衡量一个候选是否值得接受，全部依赖这个问题的答案。
//	实验被覆盖后，一次真实的性能退化会消失，报告里看不到它。
//
// 为什么回传必须保留六类而不是压成「好/不好」：
//
//	DEPENDENCY_SATURATED 丢失后，ReceiveCandidateRound 的
//	DependencySaturated 永远为 false，组级决策会误判成
//	「这个方向不行」—— 而真相是「依赖没起来，这轮白跑了」。
//	同理 INFRASTRUCTURE_INVALID、INCONCLUSIVE 也各有独立语义。

// ============================================================
// 1. 评价 → ② 六类状态映射，一类都不能丢
// ============================================================

// TestMapToRoundStatusCoversAllSix 逐一验证六类状态都能被映射出来。
//
// 只测「VALID 映射成 ACCEPTED」是最容易的假绿：
// 一个把所有非 VALID 都映射成 INVALID 的实现也能通过单例测试，
// 而它会让依赖饱和被记成「候选有问题」。
func TestMapToRoundStatusCoversAllSix(t *testing.T) {
	cases := []struct {
		name string
		eval CandidateRoundEvaluation
		want CandidateRoundStatus
	}{
		{
			name: "两方向都改善 ⇒ ACCEPTED",
			eval: CandidateRoundEvaluation{CandidateID: "c", Classification: optimizer.ClassValid},
			want: CandidateAccepted,
		},
		{
			name: "显著退化 ⇒ REGRESSION",
			eval: CandidateRoundEvaluation{CandidateID: "c", Classification: optimizer.ClassRegression},
			want: CandidateRegression,
		},
		{
			name: "相对原始基线退化 ⇒ REGRESSION",
			eval: CandidateRoundEvaluation{
				CandidateID: "c", Classification: optimizer.ClassValid,
				RegressedVsOriginal: true,
			},
			want: CandidateRegression,
		},
		{
			name: "不显著 ⇒ INCONCLUSIVE",
			eval: CandidateRoundEvaluation{CandidateID: "c", Classification: optimizer.ClassPromising},
			want: CandidateInconclusive,
		},
		{
			name: "正确性失败 ⇒ INVALID",
			eval: CandidateRoundEvaluation{CandidateID: "c", Classification: optimizer.ClassInvalid},
			want: CandidateInvalid,
		},
		{
			name: "基础设施故障 ⇒ INFRASTRUCTURE_INVALID",
			eval: CandidateRoundEvaluation{
				CandidateID: "c", Classification: optimizer.ClassInvalid,
				// 结构化分类是主判定；Reason 的措辞可以任意
				InvalidKind: InvalidInfra,
				Reason:      "实验无效（worker 崩溃），不做统计判断",
			},
			want: CandidateInfraInvalid,
		},
		{
			name: "依赖饱和 ⇒ DEPENDENCY_SATURATED",
			eval: CandidateRoundEvaluation{
				CandidateID: "c", Classification: optimizer.ClassInvalid,
				InvalidKind: InvalidDependency,
				Reason:      "实验无效（redis 不可达），不做统计判断",
			},
			want: CandidateDependencySaturated,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MapToRoundStatus(tc.eval)
			if got != tc.want {
				t.Fatalf("映射成 %q，期望 %q —— 状态被压平会让组级决策误判", got, tc.want)
			}
		})
	}
}

// TestDependencySaturatedNotCollapsedIntoInvalid 单独钉住依赖饱和。
//
// 这是六类里最容易丢的一个：它在语义上是「候选没问题、环境没准备好」，
// 与「候选有问题」的处置完全不同（前者重试，后者换候选）。
// 压成 INVALID 时，ReceiveCandidateRound 的 DependencySaturated 永远为 false。
func TestDependencySaturatedNotCollapsedIntoInvalid(t *testing.T) {
	eval := CandidateRoundEvaluation{
		CandidateID:    "c",
		Classification: optimizer.ClassInvalid,
		InvalidKind:    InvalidDependency,
		Reason:         "实验无效（cache 不可达），不做统计判断",
	}
	got := MapToRoundStatus(eval)
	if got == CandidateInvalid {
		t.Fatal("依赖饱和被压成 INVALID：组级决策会误判成「这个方向不行」，真相是「环境没准备好」")
	}
	if got != CandidateDependencySaturated {
		t.Fatalf("应映射为 DEPENDENCY_SATURATED，实际 %q", got)
	}

	// 端到端：必须让 ReceiveCandidateRound 的 DependencySaturated 为 true
	agg := ReceiveCandidateRound(CandidateRoundResult{
		RoundID:    "r1",
		GroupID:    "g1",
		Candidates: []CandidateRoundItem{{CandidateID: "c", Status: got}},
	})
	if !agg.DependencySaturated {
		t.Fatal("回传后 ReceiveCandidateRound 的 DependencySaturated 为 false")
	}
	// 依赖饱和不是「这个方向不行」的证据，不该计入失败数
	if agg.FailureCount != 0 {
		t.Fatalf("依赖饱和被计入失败数: %d", agg.FailureCount)
	}
}

// TestInfraInvalidSetsFaultFlag 验证基础设施无效会被 ② 识别为故障。
func TestInfraInvalidSetsFaultFlag(t *testing.T) {
	eval := CandidateRoundEvaluation{
		CandidateID: "c", Classification: optimizer.ClassInvalid,
		InvalidKind: InvalidInfra,
		Reason:      "实验无效（worker 崩溃），不做统计判断",
	}
	agg := ReceiveCandidateRound(CandidateRoundResult{
		RoundID:    "r1",
		GroupID:    "g1",
		Candidates: []CandidateRoundItem{{CandidateID: "c", Status: MapToRoundStatus(eval)}},
	})
	if !agg.InfrastructureFault {
		t.Fatal("基础设施无效未被识别为故障")
	}
	if agg.FailureCount != 0 {
		t.Fatalf("基础设施故障被计入失败数: %d", agg.FailureCount)
	}
}

// ============================================================
// 2. 只有 REGRESSION 计入失败
// ============================================================

// TestOnlyRegressionCountsAsFailure 验证各类状态对失败计数的贡献。
//
// 把 INCONCLUSIVE 计入失败的后果：噪声大的任务会被判成
// 「这个方向连续失败」而提前放弃 —— 而真相只是样本不够。
func TestOnlyRegressionCountsAsFailure(t *testing.T) {
	statuses := []CandidateRoundStatus{
		CandidateAccepted, CandidateInconclusive,
		CandidateInvalid, CandidateInfraInvalid, CandidateDependencySaturated,
	}
	for _, s := range statuses {
		agg := ReceiveCandidateRound(CandidateRoundResult{
			RoundID: "r1", GroupID: "g1",
			Candidates: []CandidateRoundItem{{CandidateID: "c", Status: s}},
		})
		if agg.FailureCount != 0 {
			t.Fatalf("%s 被计入失败数（只有 REGRESSION 应计入）", s)
		}
	}
	agg := ReceiveCandidateRound(CandidateRoundResult{
		RoundID: "r1", GroupID: "g1",
		Candidates: []CandidateRoundItem{{CandidateID: "c", Status: CandidateRegression}},
	})
	if agg.FailureCount != 1 {
		t.Fatalf("REGRESSION 未计入失败数: %d", agg.FailureCount)
	}
}

// ============================================================
// 3. 不可变存储：只能追加，不能覆盖
// ============================================================

// TestCandidateStoreRejectsOverwrite 验证同 ID 同内容幂等、
// 同 ID 不同内容报冲突。
//
// 允许覆盖的后果：「这个候选到底试的是什么」永远答不上来，
// 而衡量候选是否值得接受全部依赖这个答案。
func TestCandidateStoreRejectsOverwrite(t *testing.T) {
	store := NewCandidateImmutableStore()

	a := recWithHash(t, "cand-1", "m1")
	if err := store.Append(a); err != nil {
		t.Fatalf("首次写入: %v", err)
	}
	// 同内容重复写入：幂等
	if err := store.Append(a); err != nil {
		t.Fatalf("同内容重复写入应幂等: %v", err)
	}
	// 同 ID 不同内容：冲突
	b := a
	b.CandidateHash = "m2"
	if err := store.Append(b); err == nil {
		t.Fatal("同 ID 不同内容被允许覆盖：候选历史无法追溯")
	}
}

// TestEvaluationStoreRejectsOverwrite 验证评价不能覆盖。
func TestEvaluationStoreRejectsOverwrite(t *testing.T) {
	store := NewEvaluationImmutableStore()

	e := CandidateRoundEvaluation{
		CandidateID: "cand-1", Classification: optimizer.ClassValid,
		Reason: "two directions improved", ParetoEligible: true,
	}
	if err := store.Append(e); err != nil {
		t.Fatalf("首次写入: %v", err)
	}
	if err := store.Append(e); err != nil {
		t.Fatalf("同内容重复写入应幂等: %v", err)
	}

	e.Classification = optimizer.ClassInvalid
	if err := store.Append(e); err == nil {
		t.Fatal("评价被覆盖：一次真实的结论可以静默消失")
	}
}

// TestExperimentStoreRejectsOverwrite 验证实验事实不能覆盖。
//
// 覆盖的话，一次真实的性能退化实验可以因为「后来又跑了一次」
// 而从记录里消失 —— 而那次退化是真实发生过的。
func TestExperimentStoreRejectsOverwrite(t *testing.T) {
	store := NewExperimentImmutableStore()

	r := ExperimentRecord{
		ExperimentID: "e1", CandidateID: "cand-1",
		CandidateHash: "h", ResultState: DispatchSucceeded,
		Metrics: map[string]float64{"latency_p99": 100},
	}
	if err := store.Append(r); err != nil {
		t.Fatalf("首次写入: %v", err)
	}
	if err := store.Append(r); err != nil {
		t.Fatalf("同内容重复写入应幂等: %v", err)
	}

	r.Metrics = map[string]float64{"latency_p99": 50}
	if err := store.Append(r); err == nil {
		t.Fatal("实验事实被覆盖：真实发生过的退化会从记录里消失")
	}
}

// TestAppendOnlyKeepsHistory 验证多次追加保留全部历史（不覆盖前一条）。
func TestAppendOnlyKeepsHistory(t *testing.T) {
	store := NewCandidateImmutableStore()
	for i, h := range []string{"m1", "m2", "m3"} {
		rec := recWithHash(t, "cand-"+string(rune('1'+i)), h)
		if err := store.Append(rec); err != nil {
			t.Fatalf("Append %s: %v", h, err)
		}
	}
	if got := len(store.All()); got != 3 {
		t.Fatalf("应保留 3 条，实际 %d", got)
	}
}

// TestStoreGetReturnsCopy 验证读出来的是副本。
//
// 返回内部引用时，调用方随手改一下就把已持久化的事实改了，
// 而它看起来「已经存好了」。
func TestStoreGetReturnsCopy(t *testing.T) {
	store := NewExperimentImmutableStore()
	if err := store.Append(ExperimentRecord{
		ExperimentID: "e1",
		Metrics:      map[string]float64{"m": 1},
		Samples:      map[string][]float64{"m": {1, 2, 3}},
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	got, ok := store.Get("e1")
	if !ok {
		t.Fatal("查不到")
	}
	got.Metrics["m"] = 999
	got.Samples["m"][0] = 999

	again, _ := store.Get("e1")
	if again.Metrics["m"] != 1 || again.Samples["m"][0] != 1 {
		t.Fatalf("读出的副本被改后污染了存储: %v / %v", again.Metrics["m"], again.Samples["m"][0])
	}
}

// ============================================================
// 4. 同一轮可重复提交（重放时不得报错）
// ============================================================

// TestRoundSubmissionIsIdempotent 验证同一轮结果重复提交幂等。
//
// 重放/恢复时同一轮会被提交两次。报错的话恢复流程直接失败，
// 而恢复本身是故障处理路径 —— 在最需要它工作的时候失败。
func TestRoundSubmissionIsIdempotent(t *testing.T) {
	store := NewRoundSubmissionStore()

	sub := RoundSubmission{
		RoundID: "r1", GroupID: "g1",
		Candidates: []CandidateRoundItem{
			{CandidateID: "c1", Status: CandidateAccepted},
			{CandidateID: "c2", Status: CandidateRegression},
		},
	}
	if err := store.Submit(sub); err != nil {
		t.Fatalf("首次提交: %v", err)
	}
	if err := store.Submit(sub); err != nil {
		t.Fatalf("重复提交应幂等: %v", err)
	}
	agg, ok := store.Aggregate("r1")
	if !ok {
		t.Fatal("查不到汇总")
	}
	if agg.AcceptedCount != 1 || agg.RegressionCount != 1 {
		t.Fatalf("汇总被重复提交累加了: %+v", agg)
	}
}

// TestRoundSubmissionRejectsConflict 验证同轮换内容报冲突。
func TestRoundSubmissionRejectsConflict(t *testing.T) {
	store := NewRoundSubmissionStore()
	sub := RoundSubmission{
		RoundID: "r1", GroupID: "g1",
		Candidates: []CandidateRoundItem{{CandidateID: "c1", Status: CandidateAccepted}},
	}
	if err := store.Submit(sub); err != nil {
		t.Fatalf("首次: %v", err)
	}
	sub.Candidates[0].Status = CandidateRegression
	if err := store.Submit(sub); err == nil {
		t.Fatal("同一轮的结论被改写：历史轮次不可变")
	}
}

// ============================================================
// 5. 原因与分类必须落库（否则无法对账）
// ============================================================

// TestStoredEvaluationKeepsReason 验证持久化的评价保留原因。
//
// 只存分类不存原因时，用户看到「INVALID」完全无法判断是
// 被测程序问题、候选问题还是平台问题 —— 真实事故就是这样被误读的。
func TestStoredEvaluationKeepsReason(t *testing.T) {
	store := NewEvaluationImmutableStore()
	e := CandidateRoundEvaluation{
		CandidateID: "cand-1", Classification: optimizer.ClassRegression,
		Reason: "指标 latency_p99 显著退化（相对当前版本 -20.00%）",
	}
	if err := store.Append(e); err != nil {
		t.Fatalf("Append: %v", err)
	}
	got, _ := store.Get("cand-1")
	if got.Reason == "" {
		t.Fatal("原因没落库")
	}
	if !strings.Contains(got.Reason, "退化") {
		t.Fatalf("原因内容丢失: %q", got.Reason)
	}
}

// TestEvaluationFingerprintIncludesReason 验证「分类相同但原因变了」被判冲突。
//
// 首次变异（指纹去掉 Reason）没被检出，因为原测试同时改了 Classification。
// 但真实场景里更隐蔽：同一个 VALID，原因从「改善 20%」改成「改善 2%」——
// 结论强度已经根本不同，覆盖后原始证据就没了。
func TestEvaluationFingerprintIncludesReason(t *testing.T) {
	store := NewEvaluationImmutableStore()
	e := CandidateRoundEvaluation{
		CandidateID: "cand-1", Classification: optimizer.ClassValid,
		Reason: "指标 latency_p99 显著改善 +20.00%（相对当前版本）",
	}
	if err := store.Append(e); err != nil {
		t.Fatalf("首次写入: %v", err)
	}

	// 分类不变，只改原因
	e.Reason = "指标 latency_p99 显著改善 +2.00%（相对当前版本）"
	if err := store.Append(e); err == nil {
		t.Fatal("分类相同但原因变了却被允许覆盖：原始证据强度被改写且不可追溯")
	}
}

// TestEvaluationFingerprintIncludesBenefit 验证收益数字变化也被判冲突。
//
// 只比 Classification 和 Reason 时，收益数字被改小仍会通过 ——
// 而收益正是决定候选排位的依据。
func TestEvaluationFingerprintIncludesBenefit(t *testing.T) {
	store := NewEvaluationImmutableStore()
	e := CandidateRoundEvaluation{
		CandidateID: "cand-2", Classification: optimizer.ClassValid,
		Reason: "same reason",
		Benefit: CandidateBenefit{
			VersusOriginalBaseline: map[string]float64{"latency_p99": 0.30},
		},
	}
	if err := store.Append(e); err != nil {
		t.Fatalf("首次写入: %v", err)
	}
	e.Benefit.VersusOriginalBaseline["latency_p99"] = 0.10
	if err := store.Append(e); err == nil {
		t.Fatal("收益数字被改写却未判冲突：候选排位依据不可追溯")
	}
}

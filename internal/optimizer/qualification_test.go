package optimizer

import (
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 N32 P0-2 第 4 步：**资格**在规则引擎里的载体（Code + Reason）。
//
// 语义对齐 experiment.Qualification，但不带 Node —— 规则引擎里没有流水线节点，
// 伪造一个 NodeCode 等于把死路径的语义偷渡回生产路径（见 qualification.go）。

// TestRollbackQualifications_Mapping 锁定「回滚结论 → 资格限定」的翻译表。
func TestRollbackQualifications_Mapping(t *testing.T) {
	cases := []struct {
		verdict adapter.RollbackVerdict
		want    string // 期望的码，空表示不应产生限定
	}{
		{adapter.RollbackNotAttempted, ""},
		{adapter.RollbackVerified, ""},
		{adapter.RollbackVerifiedNoop, ""},
		{adapter.RollbackFailedNoState, ""},
		{adapter.RollbackUnverified, QualRollbackUnverified},
		{adapter.RollbackFailedUnknown, QualRollbackFailed},
		{adapter.RollbackFailedDirty, QualRollbackEnvDirty},
	}
	for _, c := range cases {
		got := RollbackQualifications(adapter.RollbackAssessment{Verdict: c.verdict, Reason: "r"})
		switch {
		case c.want == "" && len(got) != 0:
			t.Errorf("%s 不应产生资格限定，实际 %+v", c.verdict, got)
		case c.want != "" && len(got) != 1:
			t.Errorf("%s 应产生 1 条资格限定，实际 %+v", c.verdict, got)
		case c.want != "" && got[0].Code != c.want:
			t.Errorf("%s 的码应为 %q，实际 %q", c.verdict, c.want, got[0].Code)
		case c.want != "" && got[0].Reason == "":
			t.Errorf("%s 的限定必须带原因（否则报告里只剩一个码）", c.verdict)
		}
	}
}

// TestRollbackQualifications_MatchesEligibility 是两条独立实现的**不变量测试**：
//
//	产生资格限定  ⇔  adapter 层判定「不具备资格」
//
// 这条断言存在的意义：翻译表（本包）与资格表（adapter 包）是两份独立的 switch，
// 任何一份改了而另一份没跟着改，就会出现「adapter 说没资格、optimizer 不剥夺」
// 或者「adapter 说有资格、optimizer 却把候选踢出前沿」。两者必须同生同死。
func TestRollbackQualifications_MatchesEligibility(t *testing.T) {
	verdicts := []adapter.RollbackVerdict{
		adapter.RollbackNotAttempted,
		adapter.RollbackVerified,
		adapter.RollbackVerifiedNoop,
		adapter.RollbackFailedNoState,
		adapter.RollbackUnverified,
		adapter.RollbackFailedUnknown,
		adapter.RollbackFailedDirty,
	}
	for _, v := range verdicts {
		as := adapter.RollbackAssessment{Verdict: v}
		disqualified := len(RollbackQualifications(as)) > 0
		if disqualified == as.Eligible() {
			t.Errorf("%s：adapter.Eligible()=%v 但产出限定=%v —— 两张表已漂移",
				v, as.Eligible(), disqualified)
		}
	}
}

// TestSelectFrontInputs_ExcludesUnqualified 是「剥夺资格」的核心断言。
//
// 关键点不只是「被剔除」，还有**分类不被改写**：
// 资格受限不是候选质量问题，把它标成 DOMINATED 会伪装成「被别的候选比下去了」。
func TestSelectFrontInputs_ExcludesUnqualified(t *testing.T) {
	qualified := &EvaluatedCandidate{
		Candidate:  &Candidate{ID: "c1"},
		Evaluation: &Evaluation{Classification: ClassValid, Metrics: map[string]float64{"m": 1}},
	}
	unqualified := &EvaluatedCandidate{
		Candidate:  &Candidate{ID: "c2"},
		Evaluation: &Evaluation{Classification: ClassValid, Metrics: map[string]float64{"m": 0.5}},
	}
	unqualified.AddQualification(Qualification{Code: QualRollbackUnverified, Reason: "未核验"})
	invalid := &EvaluatedCandidate{
		Candidate:  &Candidate{ID: "c3"},
		Evaluation: &Evaluation{Classification: ClassInvalid},
	}

	got := SelectFrontInputs([]*EvaluatedCandidate{qualified, unqualified, invalid})

	if len(got) != 1 || got[0].Candidate.ID != "c1" {
		t.Fatalf("只有 c1 应进入前沿输入，实际 %d 个", len(got))
	}
	if qualified.Evaluation.Classification != ClassDominated {
		t.Fatalf("进入前沿输入的候选应默认标 DOMINATED，实际 %s", qualified.Evaluation.Classification)
	}
	if unqualified.Evaluation.Classification != ClassValid {
		t.Fatalf("资格受限的候选**不得**被改写分类（它不是候选质量问题），实际 %s",
			unqualified.Evaluation.Classification)
	}
	// 指标必须保留 —— 「保留事实」的那一半。
	if unqualified.Evaluation.Metrics["m"] != 0.5 {
		t.Fatal("资格受限的候选指标仍必须保留在报告里")
	}
}

// TestIsDisqualifying_UnknownCodeIsConservative 未登记的码按「剥夺资格」处理。
//
// 方向不能反：新增一个码却忘了登记，后果应该是「多判」，而不是
// 「把未核验的数据放进结论」。
func TestIsDisqualifying_UnknownCodeIsConservative(t *testing.T) {
	if !IsDisqualifying("SOME_FUTURE_CODE") {
		t.Fatal("未登记的资格码必须按剥夺资格处理（保守方向）")
	}
	if IsDisqualifying("") {
		t.Fatal("空码不是限定，不该剥夺资格")
	}
}

// TestAddQualification_Idempotent 同码只记一次（回跳/多次收尾会重复触发）。
func TestAddQualification_Idempotent(t *testing.T) {
	ev := &EvaluatedCandidate{Candidate: &Candidate{ID: "c1"}, Evaluation: &Evaluation{Classification: ClassValid}}
	ev.AddQualification(Qualification{Code: QualRollbackUnverified, Reason: "第一次"})
	ev.AddQualification(Qualification{Code: QualRollbackUnverified, Reason: "第二次"})
	ev.AddQualification(Qualification{Code: ""}) // 空码忽略

	if len(ev.Qualifications) != 1 {
		t.Fatalf("同码应只记一次，实际 %d 条: %+v", len(ev.Qualifications), ev.Qualifications)
	}
	if ev.Qualifications[0].Reason != "第一次" {
		t.Fatalf("重复记录不应覆盖首次原因，实际 %q", ev.Qualifications[0].Reason)
	}
	if ev.Qualified() {
		t.Fatal("带剥夺资格码的候选不可能合格")
	}
}

// TestQualified_NilSafe nil 候选视为不具备资格（没有事实就没有资格）。
func TestQualified_NilSafe(t *testing.T) {
	var ev *EvaluatedCandidate
	if ev.Qualified() {
		t.Fatal("nil 候选不该被判为合格")
	}
	var none EvaluatedCandidate
	if !none.Qualified() {
		t.Fatal("没有任何限定的候选应具备资格")
	}
}

// TestQualificationNotice 事件文案必须说清「保留了什么、剥夺了什么、为什么不是候选的问题」。
func TestQualificationNotice(t *testing.T) {
	msg := QualificationNotice("abc123", []Qualification{
		{Code: QualRollbackUnverified, Reason: "回滚已执行但未经状态核对"},
	})
	for _, want := range []string{"abc123", QualRollbackUnverified, "未经状态核对", "保留", "不是候选的问题"} {
		if !strings.Contains(msg, want) {
			t.Errorf("文案应包含 %q，实际 %q", want, msg)
		}
	}
	if QualificationNotice("x", nil) != "" {
		t.Fatal("没有限定时不应产生文案")
	}
}

// TestKnowledgeSinkSkipsUnqualifiedCandidate 是知识沉淀处的**静态**断言。
//
// 为什么用静态断言而不是端到端：`knowledge.ExtractKnowledge` 只对
// VALID / PARETO_OPTIMAL / INVALID / INFEASIBLE / REGRESSION 产出知识，
// 而这几个分类由统计判定决定（样本量、显著性、噪声带），
// 用夹具「恰好」把它推到 VALID 是脆的 —— 统计参数一调，测试就会变成
// 「跑到了但什么都没断言」的假绿。本文件的分母（会不会被判 VALID）不稳定时，
// 唯一可靠的做法是钉住**分支存在**，与本仓库 candidate_events.go 的做法一致
// （那里也是用一条静态测试盯着两条执行体的调用点）。
//
// 被钉住的事实：知识沉淀块里必须有 `ev.Qualified()` 检查。
// 理由见 engine.go 该处注释：AGENTS.md 禁止把未验证的结论写入已验证知识库，
// 而「回滚未核验」的候选正属于「结论算出来了、环境没人核对」。
func TestKnowledgeSinkSkipsUnqualifiedCandidate(t *testing.T) {
	src, err := os.ReadFile("engine.go")
	if err != nil {
		t.Fatalf("读取 engine.go 失败: %v", err)
	}
	text := string(src)
	anchor := "if e.store != nil {"
	idx := strings.Index(text, anchor)
	if idx < 0 {
		t.Fatalf("engine.go 里找不到知识沉淀入口 %q（结构变了，请同步本测试）", anchor)
	}
	// 取该块之后的一段（知识沉淀循环就在紧跟的几十行内）。
	end := idx + 800
	if end > len(text) {
		end = len(text)
	}
	block := text[idx:end]
	if !strings.Contains(block, "ev.Qualified()") {
		t.Fatal("知识沉淀没有检查候选资格：资格受限（如回滚未核验）的结论会被写入已验证知识库，" +
			"违反 AGENTS.md「不允许将未验证的优化结论写入已验证知识库」")
	}
}

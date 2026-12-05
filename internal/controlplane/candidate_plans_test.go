package controlplane

import (
	"encoding/json"
	"strings"
	"testing"
)

// 本文件测试 ③ 的 7 个只读出口。
//
// 为什么这些出口值得测：
//
//	它们把「平台现在按哪套规则在跑」暴露给界面与运维。
//	如果某个出口的字段是空的、或者规则条目漏了一条关键禁令，
//	界面上看起来「有这个东西」，但核对不了 —— 比没有更糟。
//
//	因此每个出口至少断言三件事：非空、关键条目在、能被序列化。

// assertPlanSound 检查一个出口的规则列表是否「有内容且可序列化」。
func assertPlanSound(t *testing.T, name string, rules []CandidateRule) {
	t.Helper()
	if len(rules) == 0 {
		t.Fatalf("%s：规则列表为空（界面上会显示一个空壳）", name)
	}
	for i, r := range rules {
		if r.Subject == "" || r.Rule == "" || r.Why == "" {
			t.Fatalf("%s 第 %d 条规则字段不全（subject/rule/why 任一为空）: %+v", name, i, r)
		}
	}
}

// TestAllCandidatePlansSerializable 验证 7 个出口都能序列化成 JSON 且非空。
func TestAllCandidatePlansSerializable(t *testing.T) {
	plans := map[string]any{
		"materialization": BuildCandidateMaterializationPlan(),
		"prefilter":       BuildCandidatePrefilterPlan(),
		"dedup_cache":     BuildCandidateDedupCachePlan(),
		"budget":          BuildCandidateBudgetPlan(),
		"dispatcher":      BuildCandidateDispatcherPlan(),
		"evaluation":      BuildCandidateEvaluationPlan(),
		"persistence":     BuildCandidatePersistencePlan(),
	}
	for name, p := range plans {
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatalf("%s 序列化失败: %v", name, err)
		}
		if len(raw) < 50 {
			t.Fatalf("%s 序列化后过短（%d 字节），可能是个空壳", name, len(raw))
		}
	}
}

func TestMaterializationPlanContainsKeyRules(t *testing.T) {
	p := BuildCandidateMaterializationPlan()
	assertPlanSound(t, "materialization", p.Rules)
	assertPlanSound(t, "materialization.rollback", p.Rollback)
	if len(p.EscapeChecks) < 4 {
		t.Fatalf("逃逸检查条目应至少 4 条，实际 %d", len(p.EscapeChecks))
	}
	// 关键点：必须写明「只写 source/」与「不带符号链接检查不足」
	joined := strings.Join(p.WriteScope, " ") + strings.Join(p.EscapeChecks, " ")
	if !strings.Contains(joined, "source") {
		t.Fatal("没有说明唯一写入目录是 source/")
	}
	if !strings.Contains(joined, "符号链接") {
		t.Fatal("没有说明符号链接检查（只做字符串前缀挡不住）")
	}
}

func TestPrefilterPlanListsAllFourVerdicts(t *testing.T) {
	p := BuildCandidatePrefilterPlan()
	assertPlanSound(t, "prefilter", p.Rules)
	assertPlanSound(t, "prefilter.verdicts", p.Verdicts)
	if len(p.Verdicts) != 4 {
		t.Fatalf("预筛是四态，出口里应恰好 4 条，实际 %d（压成两态会让 BLOCKED 被误处理）", len(p.Verdicts))
	}
	want := []string{
		string(PrefilterPass), string(PrefilterRejectedHardConstraint),
		string(PrefilterBlocked), string(PrefilterInvalidInput),
	}
	for i, w := range want {
		if p.Verdicts[i].Subject != w {
			t.Fatalf("第 %d 个判定应是 %s，实际 %s", i, w, p.Verdicts[i].Subject)
		}
	}
}

func TestDedupCachePlanSeparatesTwoLayers(t *testing.T) {
	p := BuildCandidateDedupCachePlan()
	assertPlanSound(t, "dedup_cache", p.Rules)
	if len(p.Layers) != 2 {
		t.Fatalf("去重必须分两层，出口里实际 %d 层", len(p.Layers))
	}
	if p.Layers[0].Rule == p.Layers[1].Rule {
		t.Fatal("两层的键被写成同一个（候选层与实验层混用是本模块最危险的错）")
	}
}

func TestBudgetPlanListsFiveLevels(t *testing.T) {
	p := BuildCandidateBudgetPlan()
	assertPlanSound(t, "budget", p.Rules)
	if len(p.Levels) != 5 {
		t.Fatalf("预算层级应为 5 级，实际 %d", len(p.Levels))
	}
}

func TestDispatcherPlanStatesAreNotVerdicts(t *testing.T) {
	p := BuildCandidateDispatcherPlan()
	assertPlanSound(t, "dispatcher", p.Rules)
	if len(p.Operations) != 3 {
		t.Fatalf("执行面端口应恰好 3 个操作，实际 %d", len(p.Operations))
	}
	// 关键：状态里不能混进任何评价结论
	for _, s := range p.States {
		if isVerdictLike(s) {
			t.Fatalf("执行状态 %q 是评价结论（评价属于 ③-7，混入会让两层耦合）", s)
		}
	}
}

func TestEvaluationPlanHasBothBenefitAxes(t *testing.T) {
	p := BuildCandidateEvaluationPlan()
	assertPlanSound(t, "evaluation", p.Rules)
	if len(p.BenefitAxes) != 2 {
		t.Fatalf("双收益必须有两条轴，实际 %d", len(p.BenefitAxes))
	}
	joined := strings.Join(p.BenefitAxes, ",")
	if !strings.Contains(joined, "original_baseline") || !strings.Contains(joined, "current_accepted") {
		t.Fatalf("双收益轴不全: %v", p.BenefitAxes)
	}
	if len(p.Order) < 8 {
		t.Fatalf("评价顺序条目应至少 8 步，实际 %d", len(p.Order))
	}
}

func TestPersistencePlanListsSixStatuses(t *testing.T) {
	p := BuildCandidatePersistencePlan()
	assertPlanSound(t, "persistence", p.Rules)
	if len(p.RoundStatuses) != 6 {
		t.Fatalf("回传 ② 必须是六类状态，实际 %d（少一类就会让组级决策误判）", len(p.RoundStatuses))
	}
	joined := strings.Join(p.RoundStatuses, ",")
	for _, s := range []string{
		string(CandidateAccepted), string(CandidateRegression),
		string(CandidateInconclusive), string(CandidateInvalid),
		string(CandidateInfraInvalid), string(CandidateDependencySaturated),
	} {
		if !strings.Contains(joined, s) {
			t.Fatalf("缺少回传状态 %s", s)
		}
	}
}

// TestCandidatePlansAreDeterministic 验证出口内容稳定。
//
// 出口用于对账：两次访问给出不同规则集时，
// 「平台现在按哪套规则在跑」这个问题就没有答案了。
func TestCandidatePlansAreDeterministic(t *testing.T) {
	for i := 0; i < 5; i++ {
		a, _ := json.Marshal(BuildCandidatePrefilterPlan())
		b, _ := json.Marshal(BuildCandidatePrefilterPlan())
		if string(a) != string(b) {
			t.Fatal("预筛出口两次输出不一致")
		}
	}
}

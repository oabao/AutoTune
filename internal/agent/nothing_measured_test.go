package agent

// 本文件是 N45-c 在 **LLM 执行体** 上的验收。
//
// 为什么两条执行体各要一份：这不是重复测试，是**同一条规则的两处实现**。
// 历史事故（N45 的立项原因）就是「同一个失败在有模型/无模型两种部署下得到不同结论」，
// 而两处各写一遍必然漂移 —— 所以判据与文案都来自 `optimizer.NothingMeasuredReason`
// 这一份实现，两边只负责「在什么时机调用它」。

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
)

// TestNothingMeasuredAbortsInAgentPath 断言 agent 路径同样中止、且用同一句文案。
func TestNothingMeasuredAbortsInAgentPath(t *testing.T) {
	// 每个候选的测量都失败（无结构化码 ⇒ 未归因），且 agent 对测量失败**不做 Untest**
	// ⇒ 只有一个候选、全部跳过 ⇒ 必须中止。
	ad := &measureFailAdapter{flakyAdapter: &flakyAdapter{}}
	report, err, events := runWithAdapter(t, ad)
	if err == nil {
		t.Fatalf("什么都没测成时必须中止（不许产出成功状的空报告），实际拿到报告：%+v", report)
	}
	if report != nil {
		t.Fatal("中止时报告必须为 nil")
	}
	msg := err.Error()
	if !strings.Contains(msg, "未产出任何测量结果，不生成报告") {
		t.Fatalf("文案必须说清「什么都没测成」，实际 %q", msg)
	}
	// 计数必须是「实际进入过测量的候选数」，不是预算。
	if strings.Contains(msg, "全部 2 个候选") {
		t.Fatalf("不得用 MaxExperiments 当候选数（实际只试了 1 个）：%q", msg)
	}
	if !strings.Contains(msg, "全部 1 个候选") {
		t.Fatalf("应报实际候选数 1，实际 %q", msg)
	}
	// 唯一必须守的旧约束：不得声称是依赖问题。
	if strings.Contains(msg, "依赖") {
		t.Fatalf("中止文案不得出现「依赖」字样，实际 %q", msg)
	}
	if len(*events) == 0 {
		t.Fatal("中止前仍必须把跳过事件发出去（事件是归因的唯一载体）")
	}
}

// TestNothingMeasuredSharedWordingWithEngine 断言两条执行体用的是**同一份**文案实现。
//
// 判据是「文案前缀逐字相同」：任何一侧自己拼句子，都会在某个词上漂移，
// 而漂移后的两份报告看起来同样权威。
func TestNothingMeasuredSharedWordingWithEngine(t *testing.T) {
	ad := &measureFailAdapter{flakyAdapter: &flakyAdapter{}}
	_, err, _ := runWithAdapter(t, ad)
	if err == nil {
		t.Fatal("应中止")
	}
	// optimizer.NothingMeasuredReason 是唯一实现：agent 侧只允许「加后缀」，
	// 不允许改写前缀。用「同一台机器上生成的期望前缀」比对。
	want := optimizer.NoMeasurementError(1, []optimizer.SkipRecord{{
		Stage:  optimizer.SkipStageMeasure,
		Cause:  adapter.SkipCauseUnclassified,
		Reason: "x",
	}})
	if !strings.HasPrefix(want.Error(), "全部 1 个候选未产出任何测量结果，不生成报告") {
		t.Fatalf("共享实现自身的前缀变了：%q", want.Error())
	}
	if !strings.Contains(err.Error(), "全部 1 个候选未产出任何测量结果，不生成报告") {
		t.Fatalf("agent 侧必须复用同一前缀，实际 %q", err.Error())
	}
}

// TestNoMeasurementBranchB_AllProposalsAlreadyTested 钉住**支 B**（agent 专用）。
//
// # 为什么支 B 不能并进「有跳过记录」那一支
//
// `memo.IsTested(cfg) { continue }`（去重命中）**不写 skip 记录** —— 于是会出现
// 「有候选、一条跳过都没有」的形态。它的真实含义是：**这批提案都测过了**，
// 属于**合法的不测**，不是失败原因。
//
// 若并进「有跳过记录」那一支，文案会让用户去查环境（「环境问题：修好环境后重试」），
// 而真实原因是「模型反复提同一批候选」—— 排查方向完全错。
func TestNoMeasurementBranchB_AllProposalsAlreadyTested(t *testing.T) {
	err := optimizer.NoMeasurementError(3, nil)
	if err == nil {
		t.Fatal("支 B 也必须给出错误（否则会出空报告）")
	}
	msg := err.Error()
	for _, want := range []string{"全部 3 个候选都与此前已测的配置重复", "合法的不测", "不必排查环境"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("支 B 文案缺少 %q：%s", want, msg)
		}
	}
	// 支 B 不得借用「原因码 / 处置短语」那套话术：那些只在有跳过记录时才有意义。
	if strings.Contains(msg, "×") || strings.Contains(msg, "重试无效") {
		t.Fatalf("支 B 不该出现原因码清单或处置短语（它没有跳过记录）：%s", msg)
	}
}

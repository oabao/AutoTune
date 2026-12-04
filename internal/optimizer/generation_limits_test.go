package optimizer

import (
	"strings"
	"testing"
)

// TestNormalizeGenerationLimitsFillsDefaults 钉住「0 = 未配置 → 默认值」的语义。
//
// 这个语义是落库安全的前提：迁移后老任务行的 4 个新列都是 0，若把 0 当成真实配置，
// 老任务重跑/续跑就会变成「每轮至少 0 个候选、0 条假设」—— 下限直接失效。
func TestNormalizeGenerationLimitsFillsDefaults(t *testing.T) {
	got, err := NormalizeGenerationLimits(GenerationLimits{})
	if err != nil {
		t.Fatalf("全零配置应被接受（表示未配置）：%v", err)
	}
	if got != DefaultGenerationLimits() {
		t.Fatalf("全零应归一化为默认值 %+v，实际 %+v", DefaultGenerationLimits(), got)
	}

	// 部分配置：只补 0 的字段，显式给的值原样保留。
	// 注意 HypothesesMax 的处理：只写了下限 5（上限留空）时，上限从默认 4 抬到 5，
	// 归一成「5~5」而不是报「下限大于上限」—— 用户根本没写过 4。
	got, err = NormalizeGenerationLimits(GenerationLimits{CandidatesPerRoundMax: 12, HypothesesMin: 5})
	if err != nil {
		t.Fatalf("部分配置应被接受：%v", err)
	}
	want := GenerationLimits{CandidatesPerRoundMin: DefaultCandidatesPerRoundMin, CandidatesPerRoundMax: 12,
		HypothesesMin: 5, HypothesesMax: 5}
	if got != want {
		t.Fatalf("只应补缺省字段（并把留空的上限抬到下限），期望 %+v，实际 %+v", want, got)
	}
}

// TestNormalizeGenerationLimitsRejectsInvalid 钉住「非法配置报错而不是静默纠正」。
//
// 为什么不自动交换 min/max：用户写反了就是写反了。悄悄交换会让他以为「我配的 8~2
// 生效了」，实际跑的是 2~8 —— 与「用户选了 grid 却跑了 random」属于同一类缺陷。
func TestNormalizeGenerationLimitsRejectsInvalid(t *testing.T) {
	cases := []struct {
		name  string
		raw   GenerationLimits
		words string
	}{
		{"候选下限大于上限", GenerationLimits{CandidatesPerRoundMin: 8, CandidatesPerRoundMax: 2}, "下限"},
		{"假设下限大于上限", GenerationLimits{HypothesesMin: 6, HypothesesMax: 4}, "下限"},
		{"候选负数", GenerationLimits{CandidatesPerRoundMin: -2}, "不能为负数"},
		{"假设负数", GenerationLimits{HypothesesMax: -1}, "不能为负数"},
		{"候选超硬上限", GenerationLimits{CandidatesPerRoundMax: MaxCandidatesPerRoundCeiling + 1}, "超过允许的最大值"},
		{"假设超硬上限", GenerationLimits{HypothesesMax: MaxHypothesesCeiling + 1}, "超过允许的最大值"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := NormalizeGenerationLimits(c.raw)
			if err == nil {
				t.Fatalf("非法配置必须返回错误，实际接受：%+v", c.raw)
			}
			if !strings.Contains(err.Error(), c.words) {
				t.Fatalf("错误信息应包含 %q，实际: %v", c.words, err)
			}
		})
	}
}

// TestCapCandidatesOnlyCapsAbove 钉住「每轮目标数只被上限收窄，不被下限抬高」。
//
// 为什么下限不抬高目标数（重要）：每轮目标数是「预算 ÷ 轮数」的除法结果。
// 预算 2、轮数 3 时它是 1，若抬到下限 2，第一轮就把整个预算用掉，用户设的 3 轮迭代
// 直接消失且看不出原因。下限的本义是「模型不许比我们要的少」，只体现在 CandidateFloor。
func TestCapCandidatesOnlyCapsAbove(t *testing.T) {
	lim := DefaultGenerationLimits() // 下限 2、上限 8

	if got := lim.CapCandidates(30); got != lim.CandidatesPerRoundMax {
		t.Fatalf("超出上限应被收窄到 %d，实际 %d", lim.CandidatesPerRoundMax, got)
	}
	if got := lim.CapCandidates(1); got != 1 {
		t.Fatalf("低于下限的目标数必须原样保留（不能被抬到 %d），实际 %d", lim.CandidatesPerRoundMin, got)
	}
	if got := lim.CapCandidates(0); got != 1 {
		t.Fatalf("0 应兜底为 1（一轮都不跑等于任务没做），实际 %d", got)
	}
	if got := lim.CapCandidates(5); got != 5 {
		t.Fatalf("区间内的目标数不应被改动，实际 %d", got)
	}
}

// TestCandidateFloorIsCappedByWant 钉住「下限不能超过本轮能测的数量」。
//
// 剩余预算只剩 1 个时要求模型给 2 个候选毫无意义：第 2 个不会被执行，却会被判成
// 「模型偷懒」（假告警），或者补足后顶着预算上限多跑一次实验。
func TestCandidateFloorIsCappedByWant(t *testing.T) {
	lim := GenerationLimits{CandidatesPerRoundMin: 3, CandidatesPerRoundMax: 8}

	if got := lim.CandidateFloor(5); got != 3 {
		t.Fatalf("本轮可测 5 个时应以下限 3 为准，实际 %d", got)
	}
	if got := lim.CandidateFloor(2); got != 2 {
		t.Fatalf("本轮只剩 2 个预算时下限必须被夹到 2，实际 %d", got)
	}
	if got := lim.CandidateFloor(0); got != 1 {
		t.Fatalf("want 为 0 时应兜底为 1，实际 %d", got)
	}
}

// TestDemandExceedsBudgetOnlyForExplicitFloor 钉住「下限被预算限制」的提示条件。
//
// 默认下限 2 撞上「剩余预算 1 个」是预算耗尽的正常收尾，每轮报一条会把事件流刷成噪声；
// 而用户显式把下限配成 5、本轮只能测 2 个时，他必须被告知 —— 否则会以为配置没生效。
func TestDemandExceedsBudgetOnlyForExplicitFloor(t *testing.T) {
	if (GenerationLimits{}).Normalized().DemandExceedsBudget(1) {
		t.Fatal("默认下限撞上剩余预算 1 个时不应提示（属于正常收尾，提示会成为噪声）")
	}
	explicit := GenerationLimits{CandidatesPerRoundMin: 5}
	if !explicit.Normalized().DemandExceedsBudget(2) {
		t.Fatal("显式把下限配成 5 而本轮只能测 2 个时必须提示")
	}
	if explicit.Normalized().DemandExceedsBudget(5) {
		t.Fatal("本轮能测满下限时不应提示")
	}
}

// TestGenerationLimitsIsDefault 守住「用户没改配置就不要刷事件」的判断依据。
func TestGenerationLimitsIsDefault(t *testing.T) {
	if !(GenerationLimits{}).IsDefault() {
		t.Fatal("全零配置应等价于默认配置")
	}
	if !DefaultGenerationLimits().IsDefault() {
		t.Fatal("默认值本身应判定为默认")
	}
	if (GenerationLimits{CandidatesPerRoundMin: 3}).IsDefault() {
		t.Fatal("改了下限就不该判定为默认（否则改过的配置不会被告知）")
	}
}

// TestGenerationLimitsDescribe 守住事件文案里的数字与真实配置一致。
func TestGenerationLimitsDescribe(t *testing.T) {
	got := GenerationLimits{CandidatesPerRoundMin: 3, CandidatesPerRoundMax: 6, HypothesesMin: 2, HypothesesMax: 5}.Describe()
	want := "每轮候选 3~6 个、假设 2~5 条"
	if got != want {
		t.Fatalf("配置摘要应为 %q，实际 %q", want, got)
	}
}

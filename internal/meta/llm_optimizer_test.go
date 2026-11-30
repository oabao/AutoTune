package meta

import "testing"

func TestFormatOutcomes(t *testing.T) {
	empty := formatOutcomes(nil)
	if empty != "(无历史)" {
		t.Fatalf("空历史应返回占位，got %q", empty)
	}

	h := []TaskOutcome{
		{TaskID: "t1", Improved: true, Improvement: 0.35},
		{TaskID: "t2", Improved: false},
	}
	got := formatOutcomes(h)
	if !contains(got, "t1") || !contains(got, "改善 35.0%") || !contains(got, "失败") {
		t.Fatalf("formatOutcomes 输出不符: %q", got)
	}
}

func TestNormalizeType(t *testing.T) {
	if normalizeType("prompt") != StrategyPrompt {
		t.Fatal("prompt 应保留")
	}
	if normalizeType("budget_allocation") != StrategyBudgetAllocation {
		t.Fatal("budget_allocation 应保留")
	}
	if normalizeType("bogus") != StrategyPrompt {
		t.Fatal("非法类型应兜底 prompt")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

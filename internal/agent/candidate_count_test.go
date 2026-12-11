package agent

import (
	"testing"

	"rsi-platform/internal/optimizer"
)

func TestCandidateCountLowerBoundBackfill(t *testing.T) {
	t.Run("lower_bound_0_candidates", func(t *testing.T) {
		model := &modelStub{hypotheses: 1, candidates: 0}
		limits := optimizer.GenerationLimits{CandidatesPerRoundMin: 2, CandidatesPerRoundMax: 4, HypothesesMin: 1}
		report, _, ad, err := runLimitCase(t, model, 4, 1, &limits)
		if err != nil || report == nil || len(report.Candidates) != 4 || ad.applyCalls != 4 {
			t.Fatalf("zero model proposals, floor=2 budget=4: applied=%d report=%+v err=%v", ad.applyCalls, report, err)
		}
		seen := make(map[string]bool)
		for _, c := range report.Candidates {
			key := configKey(c.Candidate.Config)
			if seen[key] {
				t.Fatalf("backfill duplicated a configuration: %s", key)
			}
			seen[key] = true
		}
	})
}

func TestCandidateCountUpperBoundTruncation(t *testing.T) {
	t.Run("over_budget_truncated", func(t *testing.T) {
		model := &modelStub{hypotheses: 1, candidates: 4}
		limits := optimizer.GenerationLimits{CandidatesPerRoundMin: 1, CandidatesPerRoundMax: 4, HypothesesMin: 1}
		report, _, ad, err := runLimitCase(t, model, 2, 1, &limits)
		if err != nil || report == nil || len(report.Candidates) != 2 || ad.applyCalls != 2 {
			t.Fatalf("four proposals, budget=2: applied=%d report=%+v err=%v", ad.applyCalls, report, err)
		}
		for i, candidate := range report.Candidates {
			if got := candidate.Candidate.Config["workers"]; got != 8-i {
				t.Fatalf("proposal %d: workers=%v, want %d", i+1, got, 8-i)
			}
		}
	})
}

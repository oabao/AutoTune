package agent_test

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
	fixture "rsi-platform/tests/admissionfixture"
)

func TestConfigBranchRejectedBeforeModelCall(t *testing.T) {
	c := fixture.Contract()
	c.AllowedChangeTypes = []string{"SOURCE"}
	r := fixture.Run(t, "F2", c, &adapter.AdmissionMonitor{})
	r.RequireEvent(t, "G1-config-branch", "F2", adapter.CodeKindNotAllowed)
	if r.ModelCalls != 0 || r.Target.Applies != 0 {
		t.Fatalf("model HTTP=%d, applies=%d", r.ModelCalls, r.Target.Applies)
	}
}

func TestSourceBranchRejectedBeforeWorktree(t *testing.T) {
	c := fixture.Contract()
	c.MaxLevel = adapter.LevelL1
	r := fixture.Run(t, "F5", c, &adapter.AdmissionMonitor{})
	r.RequireEvent(t, "G1-source-branch", "F5", adapter.CodeLevelAboveCeiling)
	if r.Err != nil || len(r.Report.Candidates) == 0 || r.Counters.Worktree.Load() != 0 || r.Target.Copy != "" {
		t.Fatalf("configuration evaluation=%+v, source copy=%q, err=%v", r.Report, r.Target.Copy, r.Err)
	}
}

func TestCandidateRejectedBeforeBudgetReserved(t *testing.T) {
	c := fixture.Contract()
	c.Scopes = []string{"build"}
	r := fixture.Run(t, "F2", c, &adapter.AdmissionMonitor{})
	r.RequireEvent(t, "G2-candidate-loop", "F2", adapter.CodeScopeNotAllowed)
	if r.ModelCalls == 0 || r.Counters.Attempt.Load() != 0 || r.Target.Applies != 0 {
		t.Fatalf("model=%d attempts=%d applies=%d", r.ModelCalls, r.Counters.Attempt.Load(), r.Target.Applies)
	}
}

func TestG2BetweenIsTestedAndMarkTested(t *testing.T) {
	c := fixture.Contract()
	c.Scopes = []string{"runtime"}
	t.Run("rejected_candidate_not_memoized", func(t *testing.T) {
		r := fixture.Run(t, "F4", c, &adapter.AdmissionMonitor{}, "depth", "depth")
		r.RequireEvent(t, "G2-candidate-loop", "F4", adapter.CodeScopeNotAllowed)
		if len(r.Events) != 2 || r.Counters.Attempt.Load() != 0 || r.Target.Applies != 0 {
			t.Fatalf("two rejected proposals: events=%+v, attempts=%d", r.Events, r.Counters.Attempt.Load())
		}
		first, second := r.Events[0], r.Events[1]
		if second.RoleID != first.RoleID || second.Code != first.Code || second.CandidateID == "" || first.CandidateID == second.CandidateID {
			t.Fatalf("re-proposing the same config must produce a fresh G2 denial: %+v", r.Events)
		}
	})
	t.Run("budget_n_all_rejected_next_legal_candidate_runs", func(t *testing.T) {
		r := fixture.Run(t, "F4", c, &adapter.AdmissionMonitor{}, "depth", "width")
		denied := r.RequireEvent(t, "G2-candidate-loop", "F4", adapter.CodeScopeNotAllowed)
		if r.Err != nil || r.Report == nil || r.Target.Applies != 1 || len(r.Report.Candidates) != 1 || r.Counters.Attempt.Load() != 1 {
			t.Fatalf("one-unit budget: report=%+v, attempts=%d, err=%v", r.Report, r.Counters.Attempt.Load(), r.Err)
		}
		if len(r.Report.Skips) != 1 || r.Report.Skips[0].Stage != optimizer.SkipStageAdmission ||
			r.Report.Skips[0].CandidateID != denied.CandidateID || r.Report.Candidates[0].Candidate.Config["width"] != 2 {
			t.Fatalf("expected the depth proposal to be refused and the width proposal to run: %+v", r.Report)
		}
	})
}

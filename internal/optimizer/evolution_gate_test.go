package optimizer_test

import (
	"testing"

	"rsi-platform/internal/adapter"
	fixture "rsi-platform/tests/admissionfixture"
)

func TestRulePathRejectedBeforeCandidateCreated(t *testing.T) {
	c := fixture.Contract()
	c.AllowedChangeTypes = []string{"SOURCE"}
	r := fixture.Run(t, "F1", c, &adapter.AdmissionMonitor{})
	r.RequireEvent(t, "G1-engine-pregen", "F1", adapter.CodeKindNotAllowed)
	if r.Counters.Propose.Load() != 0 || r.Target.Applies != 0 {
		t.Fatalf("rejected rule proposal produced effects: %+v", r.Target)
	}
}

func TestRulePathRejectedBeforeBudget(t *testing.T) {
	c := fixture.Contract()
	c.ForbiddenTargets = []adapter.ForbiddenTarget{{Kind: adapter.TargetParam, Value: "width"}}
	r := fixture.Run(t, "F1", c, &adapter.AdmissionMonitor{})
	r.RequireEvent(t, "G2-engine-loop", "F1", adapter.CodeForbiddenTarget)
	if r.Counters.Propose.Load() != 1 || r.Counters.Register.Load() != 0 || r.Target.Applies != 0 {
		t.Fatalf("proposed=%d registered=%d applied=%d", r.Counters.Propose.Load(), r.Counters.Register.Load(), r.Target.Applies)
	}
}

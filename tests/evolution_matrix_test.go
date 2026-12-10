package e2e

import (
	"fmt"
	"testing"

	"rsi-platform/internal/adapter"
	fixture "rsi-platform/tests/admissionfixture"
)

var admissionForms = []string{"F1", "F2", "F3", "F4", "F5"}

func TestOverCeilingRejectedInAllFiveExecutionForms(t *testing.T) {
	for _, form := range admissionForms {
		t.Run(form, func(t *testing.T) {
			checkFormEvidence(t, form)
		})
	}
}

func checkFormEvidence(t *testing.T, form string) map[string]string {
	t.Helper()
	evidence := make(map[string]string)
	if form == "F3" || form == "F4" {
		evidence["real_branch_rejection"] = "N/A: G1 inherited from the producer"
	}
	for _, g := range admissionCases {
		if g.form != form {
			continue
		}
		r := g.run(t, &adapter.AdmissionMonitor{})
		ev := r.RequireEvent(t, g.role, form, g.code)
		path := "complete_four_checks"
		if ev.Stage == "G1" {
			path = "real_branch_rejection"
		}
		evidence[path] = fmt.Sprintf("%s %s %s", ev.RoleID, ev.Verdict, ev.Code)
	}
	if form == "F3" || form == "F5" {
		c := fixture.Contract()
		c.MaxLevel = adapter.LevelL1
		key, role := "high-fact", "G3-worker-boundary"
		if form == "F5" {
			key, role = "terminal-ceiling", "G3-source-final"
		}
		r := fixture.Run(t, form, c, &adapter.AdmissionMonitor{}, key)
		ev := r.RequireEvent(t, role, form, adapter.CodeLevelAboveCeiling)
		if r.Counters.Resolve.Load() != 0 || r.Target.Builds+r.Target.Tests+r.Target.Evaluations != 0 {
			t.Fatalf("execution after defensive ceiling rejection: %+v", r.Target)
		}
		evidence["high_level_defense"] = "isolated execution boundary: " + ev.Reason
	} else {
		// The producer emits L1 parameter facts. This higher-level fact is
		// constructed at prescreen specifically to exercise the ceiling.
		c := adapter.FreezeContract(adapter.ConservativeDefaultContract())
		input := adapter.ParameterInputs("defense", "", nil, map[string]interface{}{"x": 1})
		p := adapter.FreezeParameters(adapter.AdmissionCandidateID("defense"), c, map[string]string{"x": "runtime"}, input)
		p.Request.Facts.Level = adapter.LevelL2
		p.Request.Binding = adapter.BindPayload(c, p.Request.Facts, p.Execution)
		a := adapter.AdmitCandidate(p.Request)
		if a.Code != adapter.CodeLevelAboveCeiling || a.Verdict != adapter.VerdictRejected {
			t.Fatalf("defensive L2 fact at L1 ceiling: %+v", a)
		}
		evidence["high_level_defense"] = "isolated prescreen fact: " + a.Reason
	}
	for _, path := range []string{"real_branch_rejection", "complete_four_checks", "high_level_defense"} {
		if evidence[path] == "" {
			t.Fatalf("%s missing %s", form, path)
		}
		t.Logf("%s %s: %s", form, path, evidence[path])
	}
	return evidence
}

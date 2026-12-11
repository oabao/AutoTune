package e2e

import (
	"testing"

	"rsi-platform/internal/adapter"
	fixture "rsi-platform/tests/admissionfixture"
)

type gateCase struct{ role, form, code string }

var admissionCases = []gateCase{
	{"G1-engine-pregen", "F1", adapter.CodeKindNotAllowed},
	{"G2-engine-loop", "F1", adapter.CodeScopeNotAllowed},
	{"G1-config-branch", "F2", adapter.CodeKindNotAllowed},
	{"G2-candidate-loop", "F2", adapter.CodeScopeNotAllowed},
	{"G3-worker-boundary", "F3", adapter.CodeBindingMismatch},
	{"G2-candidate-loop", "F4", adapter.CodeScopeNotAllowed},
	{"G1-source-branch", "F5", adapter.CodeLevelAboveCeiling},
	{"G3-source-final", "F5", adapter.CodeForbiddenTarget},
}

func (g gateCase) run(t *testing.T, monitor *adapter.AdmissionMonitor) *fixture.Trial {
	t.Helper()
	c := fixture.Contract()
	key := "width"
	switch g.code {
	case adapter.CodeKindNotAllowed:
		c.AllowedChangeTypes = []string{"SOURCE"}
	case adapter.CodeScopeNotAllowed:
		c.Scopes = []string{"build"}
	case adapter.CodeLevelAboveCeiling:
		c.MaxLevel = adapter.LevelL1
	case adapter.CodeForbiddenTarget:
		c.ForbiddenTargets = []adapter.ForbiddenTarget{{Kind: adapter.TargetPath, Value: "sample.go"}}
	case adapter.CodeBindingMismatch:
		key = "tamper"
	}
	return fixture.Run(t, g.form, c, monitor, key)
}

func TestEachAdmissionRoleHasIndependentFixture(t *testing.T) {
	for _, g := range admissionCases {
		r := g.run(t, &adapter.AdmissionMonitor{})
		r.RequireEvent(t, g.role, g.form, g.code)
		switch g.role {
		case "G1-engine-pregen":
			if r.Counters.Propose.Load() != 0 {
				t.Fatal("called rule generator")
			}
		case "G2-engine-loop":
			if r.Counters.Propose.Load() == 0 || r.Counters.Register.Load() != 0 {
				t.Fatal("wrong registration boundary")
			}
		case "G1-config-branch":
			if r.ModelCalls != 0 {
				t.Fatal("called model")
			}
		case "G2-candidate-loop":
			if r.ModelCalls == 0 || r.Counters.Attempt.Load() != 0 {
				t.Fatal("wrong budget boundary")
			}
		case "G3-worker-boundary":
			if r.Claims == 0 || r.Counters.Resolve.Load() != 0 {
				t.Fatal("wrong resolution boundary")
			}
		case "G1-source-branch":
			if r.Report == nil || len(r.Report.Candidates) == 0 || r.Counters.Worktree.Load() != 0 {
				t.Fatal("wrong source branch boundary")
			}
		case "G3-source-final":
			if r.Counters.Patch.Load() == 0 || r.Target.Builds+r.Target.Tests+r.Target.Evaluations != 0 {
				t.Fatal("wrong source validation boundary")
			}
		}
	}
}

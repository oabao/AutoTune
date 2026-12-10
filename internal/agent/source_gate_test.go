package agent_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/agent"
	fixture "rsi-platform/tests/admissionfixture"
)

func TestSourcePatchRejectedBeforeWrite(t *testing.T) {
	c := fixture.Contract()
	c.ForbiddenTargets = []adapter.ForbiddenTarget{{Kind: adapter.TargetPath, Value: "sample.go"}}
	r := fixture.Run(t, "F5", c, &adapter.AdmissionMonitor{})
	a := r.Target
	if a.Copy == "" || r.Counters.Patch.Load() != 1 || a.Builds != 0 || a.Tests != 0 || a.Evaluations != 0 || a.ProtectedWrites != 0 {
		t.Fatalf("source effects: %+v, patch calls=%d", a, r.Counters.Patch.Load())
	}
	r.RequireEvent(t, "G3-source-final", "F5", adapter.CodeForbiddenTarget)
	if _, err := os.Stat(a.Copy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected copy %q: %v", a.Copy, err)
	}
	original, err := os.ReadFile(filepath.Join(a.Root, "sample.go"))
	if err != nil || string(original) != "package sample\nfunc value() int { return 1 }\n" {
		t.Fatalf("protected source=%q, err=%v", original, err)
	}
	c.MaxLevel = adapter.LevelL1
	blocked := fixture.Run(t, "F5", c, &adapter.AdmissionMonitor{})
	blocked.RequireEvent(t, "G1-source-branch", "F5", adapter.CodeLevelAboveCeiling)
	if blocked.Counters.Worktree.Load() != 0 {
		t.Fatal("created worktree after branch rejection")
	}
	t.Run("coding_agent", agent.CheckCodingAgentSourceAdmission)
}

package adapter

import (
	"slices"
	"testing"

	"rsi-platform/internal/model"
)

func TestCandidateTargetObjectProjection(t *testing.T) {
	p := candidateForProtocol(t)
	c := p.Execution.Change
	want := model.ProgramObject(p.Execution.ProgramID)
	if got := c.TargetObjects(); !slices.Equal(got, model.ObjectRefs{want}) {
		t.Fatalf("signed target %v != execution %v", got, want)
	}
	// A read of the typed projection must not mutate the signed envelope.
	c.TargetObjects()[0].ID = "other"
	if err := c.Validate(p.Request.Contract, p.Request.Facts, want.ID); err != nil {
		t.Fatal(err)
	}
}

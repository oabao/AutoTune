package controlplane

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/agent"
	"rsi-platform/tests/admissioninput"
)

func TestCheckpointPreservesTaskContract(t *testing.T) {
	program := admissioninput.SourceContract().Body
	frozen := adapter.FreezeContract(program)
	row, err := checkpointToRow(&agent.Checkpoint{TaskID: "task", Round: 1, FrozenContract: &frozen})
	if err != nil {
		t.Fatal(err)
	}
	program.Scopes[0] = "dynamic"
	program.MaxLevel = adapter.LevelL1
	restored, err := checkpointFromRow(row)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := restored.ContractSnapshot()
	if snapshot.Hash != frozen.Hash || snapshot.Body.MaxLevel != adapter.LevelL2 || snapshot.Body.Scopes[0] != "build" {
		t.Fatalf("lost task-time contract: %+v", snapshot)
	}
	snapshot.Body.Scopes[0] = "env"
	if restored.FrozenContract.Body.Scopes[0] != "build" {
		t.Fatal("restored runner aliases stored contract")
	}
	legacy := (&agent.Checkpoint{}).ContractSnapshot()
	if legacy.Body.Declared || legacy.Body.MaxLevel != adapter.LevelL1 {
		t.Fatalf("legacy checkpoint: %+v", legacy)
	}
}

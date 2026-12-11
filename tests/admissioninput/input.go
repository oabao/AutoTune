// Package admissioninput provides the declared schema used by executor fixtures.
package admissioninput

import "rsi-platform/internal/adapter"

func Parameters(id, program, adapterID, version, dir, command string, writes map[string]interface{}) adapter.CandidatePayload {
	if id == "" {
		id = adapter.AdmissionCandidateID(program)
	}
	if len(writes) == 0 {
		writes = map[string]interface{}{"workers": 1}
	}
	schema := []adapter.ParameterSchema{
		{Name: "workers", Scope: "runtime"}, {Name: "size", Scope: "runtime"},
	}
	execution := adapter.ParameterInputs(program, dir, map[string]interface{}{"command": command}, writes)
	execution.AdapterID, execution.AdapterVersion = adapterID, version
	return adapter.FreezeParameters(id, adapter.TaskContract(nil), adapter.ParameterScopes(schema), execution)
}

func SourceContract() adapter.FrozenContract {
	return adapter.FreezeContract(adapter.EvolutionContract{
		Declared: true, MaxLevel: adapter.LevelL2, AllowedChangeTypes: []string{"PARAMETER", "SOURCE"},
		Scopes: []string{"build", "runtime", "env"}, ApprovalLevel: "approve",
		VerificationByLevel: map[string]string{"L1": "verification.l1.default", "L2": "verification.l2.source"},
	})
}

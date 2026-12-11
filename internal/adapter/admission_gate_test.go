package adapter

import "testing"

func TestPrescreenFreezesActualWritesAndScopes(t *testing.T) {
	schema := []ParameterSchema{{Name: "width", Scope: "runtime"}, {Name: "depth", Scope: "build"}}
	scopes := ParameterScopes(schema)
	schema[0].Scope = "env"
	c := TaskContract(nil)
	baseline := map[string]interface{}{"width": 2}
	writes := map[string]interface{}{"width": 2, "depth": 4}
	payload := FreezeParameters("candidate", c, scopes, ParameterInputs("program", "", baseline, writes))
	baseline["width"], writes["depth"] = 9, 9
	req := payload.Request
	if len(req.Binding.Writes) != 2 || len(req.Facts.TouchedScopes) != 2 ||
		req.Facts.TouchedScopes[0] != "build" || req.Facts.TouchedScopes[1] != "runtime" {
		t.Fatalf("expected all submitted keys and their frozen scopes: %+v", req)
	}
	actual := VerifyPayload(req, ConfigWrites(payload.Execution.Configuration), payload.Execution)
	if a := AdmitCandidate(actual); a.Verdict != VerdictPass {
		t.Fatalf("external mutation changed the frozen payload: %+v", a)
	}
	if payload.Execution.Baseline["width"] != 2 || payload.Execution.Configuration["depth"] != 4 {
		t.Fatalf("mutable execution inputs: %+v", payload.Execution)
	}
}

func TestPrescreenRejectsUnresolvedParameterScope(t *testing.T) {
	for _, schema := range [][]ParameterSchema{
		nil,
		{{Name: "width"}},
		{{Name: "width", Scope: "runtime"}, {Name: "WIDTH", Scope: "build"}},
	} {
		p := FreezeParameters("id", TaskContract(nil), ParameterScopes(schema),
			ParameterInputs("program", "", nil, map[string]interface{}{"width": 2}))
		if got := AdmitCandidate(p.Request); got.Code != CodeFactsIncomplete {
			t.Fatalf("schema %+v produced %+v", schema, got)
		}
	}
}

package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

func TestProposalRejectsVerificationOverrides(t *testing.T) {
	for _, field := range []string{"level", "verification_id", "verification_hash", "metric_effects", "method", "min_rounds", "candidate_change"} {
		t.Run(field, func(t *testing.T) {
			for _, sample := range []struct {
				data string
				out  interface{}
			}{
				{fmt.Sprintf(`{"candidates":[{"config":{"width":2},"%s":null}]}`, field), &proposalsResult{}},
				{fmt.Sprintf(`{"candidates":[],"%s":null}`, field), &proposalsResult{}},
				{fmt.Sprintf(`{"function":"f","code":"...","%s":null}`, field), &sourcePatchProposal{}},
			} {
				if err := json.Unmarshal([]byte(sample.data), sample.out); err == nil || !strings.Contains(err.Error(), field) {
					t.Fatalf("override %s: %v", field, err)
				}
			}
		})
	}
	var accepted proposalsResult
	if err := json.Unmarshal([]byte(`{"candidates":[{"config":{"width":2},"verification":"compare measured cost"}]}`), &accepted); err != nil || len(accepted.Candidates) != 1 {
		t.Fatalf("legal proposal: %v", err)
	}
}

func TestProposalCanOnlyReferenceAssignedContract(t *testing.T) {
	f, err := adapter.FreezeVerification(adapter.ConservativeDefaultContract(), strings.Repeat("a", 64), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.VerificationFor(adapter.LevelL1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(contractReferencePrompt(v), v.ID) {
		t.Fatal("model did not receive its assigned contract")
	}
	for _, tc := range []struct {
		id    string
		valid bool
	}{{"", true}, {v.ID, true}, {"verification.l2.source", false}} {
		data, err := json.Marshal(map[string]interface{}{"candidates": []map[string]string{{"target_contract_id": tc.id}}})
		if err != nil {
			t.Fatal(err)
		}
		var draft proposalsResult
		if err := json.Unmarshal(data, &draft); err != nil {
			t.Fatal(err)
		}
		if err := checkProposalReference(v, draft.Candidates[0].TargetContractID); (err == nil) != tc.valid {
			t.Errorf("echo %q: %v", tc.id, err)
		}
	}
}

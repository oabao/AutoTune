package agent

import (
	"bytes"
	"encoding/json"
	"fmt"

	"rsi-platform/internal/adapter"
)

// Apply the declared proposal schema before the candidate count and fallback
// logic. The verification string is a suggestion recorded by the model.
func (r *proposalsResult) UnmarshalJSON(data []byte) error {
	type wire proposalsResult
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode((*wire)(r))
}

func (p *sourcePatchProposal) UnmarshalJSON(data []byte) error {
	type wire sourcePatchProposal
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode((*wire)(p))
}

func contractReferencePrompt(target *adapter.VerificationContract) string {
	if target == nil {
		return ""
	}
	return fmt.Sprintf("\n本次候选的冻结契约 ID 为 %q，可以在 target_contract_id 中原样引用。", target.ID)
}

func checkProposalReference(target *adapter.VerificationContract, echoed string) error {
	if echoed != "" && (target == nil || echoed != target.ID) {
		return fmt.Errorf("target_contract_id %q differs from the frozen verification contract", echoed)
	}
	return nil
}

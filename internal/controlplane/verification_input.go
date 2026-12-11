package controlplane

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"

	"rsi-platform/internal/adapter"
)

func (r *CreateTaskRequest) UnmarshalJSON(data []byte) error {
	type wire CreateTaskRequest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode((*wire)(r))
}

func (r *taskReq) UnmarshalJSON(data []byte) error {
	type wire taskReq
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode((*wire)(r))
}

// A P2 preview may echo its program declaration. Selection still belongs to
// the server. Reject attempts to supply a different verification definition.
func decodeAdmissionPreview(src io.Reader, input *candidateAdmissionInput, authority adapter.EvolutionContract) error {
	wire := struct {
		*candidateAdmissionInput
		Contract *adapter.EvolutionContract `json:"contract"`
	}{candidateAdmissionInput: input}
	dec := json.NewDecoder(src)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&wire); err != nil {
		return err
	}
	if c := wire.Contract; c != nil {
		if c.ApprovedVerification != nil || (c.VerificationByLevel != nil && !maps.Equal(c.VerificationByLevel, authority.VerificationByLevel)) {
			return fmt.Errorf("candidate preview cannot override verification_by_level or approved_verification")
		}
	}
	return nil
}

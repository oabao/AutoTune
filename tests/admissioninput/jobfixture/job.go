package jobfixture

import (
	"rsi-platform/internal/worker"
	"rsi-platform/tests/admissioninput"
)

func WithAdmission(spec worker.JobSpec) worker.JobSpec {
	payload := admissioninput.Parameters(spec.CandidateID, spec.ProgramID, spec.AdapterID, spec.AdapterVersion, spec.Source.WorkDir, spec.Source.Command, spec.Configuration)
	spec.BindCandidate(&payload)
	return spec
}

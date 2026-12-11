package worker

import "rsi-platform/tests/admissioninput"

func admittedJob(spec JobSpec) JobSpec {
	p := admissioninput.Parameters(spec.CandidateID, spec.ProgramID, spec.AdapterID, spec.AdapterVersion, spec.Source.WorkDir, spec.Source.Command, spec.Configuration)
	spec.BindCandidate(&p)
	return spec
}

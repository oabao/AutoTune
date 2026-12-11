package optimizer

import "rsi-platform/internal/adapter"

func AdmissionSkip(denied *adapter.AdmissionRejection, cfg map[string]interface{}) SkipRecord {
	return SkipRecord{Stage: SkipStageAdmission, CandidateID: denied.CandidateID,
		Cause: denied.SkipCause(), Reason: denied.Error(), Config: adapter.CloneConfiguration(cfg)}
}

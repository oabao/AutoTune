package model

// AdmissionEvent is append-only. counter_value is the observation attached to
// the seven event fields. Multiple denials of one candidate remain observable.
type AdmissionEvent struct {
	Stage        string `json:"stage" gorm:"not null"`
	CandidateID  string `json:"candidate_id" gorm:"not null;index"`
	RoleID       string `json:"role_id" gorm:"not null"`
	FormID       string `json:"form_id" gorm:"not null"`
	Verdict      string `json:"verdict" gorm:"not null"`
	Code         string `json:"code" gorm:"not null"`
	Reason       string `json:"reason" gorm:"not null"`
	CounterValue int64  `json:"counter_value" gorm:"not null"`
}

func (AdmissionEvent) TableName() string { return "admission_events" }

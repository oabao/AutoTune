package model

import (
	"encoding/json"
	"time"
)

type ContractFreezeState string

type ContractApprovalStatus string

type ContractValidationArtifact struct {
	Section     string    `json:"section"`
	ArtifactID  string    `json:"artifact_id"`
	ContractID  string    `json:"contract_id"`
	Version     string    `json:"version"`
	InputHash   string    `json:"input_hash"`
	Producer    string    `json:"producer"`
	HumanRole   string    `json:"human_role,omitempty"`
	SessionID   string    `json:"session_id,omitempty"`
	ObservedAt  time.Time `json:"observed_at"`
	Status      string    `json:"status"`
	FailureCode string    `json:"failure_code,omitempty"`
	EvidenceURI string    `json:"evidence_uri"`
	ReportURI   string    `json:"report_uri,omitempty"`
}

type ContractUnfreezeReason struct {
	Category string `json:"category"`
	Text     string `json:"text"`
}

// ContractValidationReceipt binds a producer UUID to one original report,
// including after its first validated draft is revised.
type ContractValidationReceipt struct {
	ContractID string `gorm:"type:text;primaryKey"`
	ArtifactID string `gorm:"type:uuid;primaryKey"`
	ReportHash string `gorm:"not null"`
}

// ContractDraft is the writable input. Raw section values preserve JSONB
// numeric precision even for nested measurements larger than 2^53.
type ContractDraft struct {
	ProgramID    string                     `gorm:"not null;index" json:"program_id"`
	ContractHash string                     `gorm:"not null" json:"contract_hash"`
	Hashes       map[string]string          `gorm:"type:jsonb;serializer:json;not null" json:"hashes"`
	Content      map[string]json.RawMessage `gorm:"type:jsonb;serializer:json;not null" json:"content"`
	SourceCommit string                     `gorm:"not null" json:"source_commit"`
	Agent        string                     `json:"agent,omitempty"`
	Model        string                     `json:"model,omitempty"`
}

type LifecycleApproval struct {
	Status       ContractApprovalStatus `json:"status"`
	ContractHash string                 `json:"contract_hash"`
	ApprovedBy   string                 `json:"approved_by,omitempty"`
	ApprovedAt   *time.Time             `json:"approved_at,omitempty"`
	Reason       string                 `json:"reason,omitempty"`
}

type ContractUnfreeze struct {
	ContractUnfreezeReason
	PreviousVersion string    `json:"previous_version"`
	Actor           string    `json:"actor"`
	At              time.Time `json:"at"`
}

type ContractRecord struct {
	ContractID     string `gorm:"primaryKey;index:idx_contract_revision,priority:1" json:"contract_id"`
	Version        string `gorm:"primaryKey" json:"version"`
	OrganizationID string `gorm:"not null;index" json:"organization_id"`
	ContractDraft  `gorm:"embedded"`

	FreezeState         ContractFreezeState          `gorm:"not null" json:"freeze_state"`
	ValidationArtifacts []ContractValidationArtifact `gorm:"type:jsonb;serializer:json;not null" json:"validation_artifacts"`
	Approval            *LifecycleApproval           `gorm:"type:jsonb;serializer:json" json:"approval"`
	Unfreeze            *ContractUnfreeze            `gorm:"type:jsonb;serializer:json" json:"unfreeze"`
	RowVersion          int64                        `gorm:"not null;index:idx_contract_revision,priority:2,sort:desc" json:"row_version"`
	SchemaVersion       string                       `gorm:"not null" json:"schema_version"`
	CreatedAt           time.Time                    `json:"created_at"`
	UpdatedAt           time.Time                    `json:"updated_at"`
}

func (ContractRecord) TableName() string { return "contract_records" }

func NewLifecycleContractID() string { return newID("ctr_") }

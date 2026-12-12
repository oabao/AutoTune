package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"rsi-platform/internal/contract"
	"rsi-platform/internal/model"
)

// Both conflicts support errors.Is(ErrVersionConflict). Allocation against a
// historical frozen row additionally identifies a replay of an existing fork.
var ErrContractVersionExists = fmt.Errorf("contract version already allocated: %w", ErrVersionConflict)

type ContractChange struct {
	ValidationArtifacts []string
	ReviewedHash        string
	ApprovedBy          string
	Reason              string
	Draft               *model.ContractDraft
}

type UnfreezeCommand struct {
	contract.UnfreezeReason
	ContractHash string `json:"contract_hash"`
	Confirmed    bool   `json:"confirmed"`
}

type ContractFork struct {
	OldVersion *model.ContractRecord `json:"old_version"`
	NewVersion *model.ContractRecord `json:"new_version"`
}

type ContractAuditDetail struct {
	ActorType       contract.ActorKind   `json:"actor_type"`
	Role            string               `json:"role"`
	ContractID      string               `json:"contract_id"`
	Version         string               `json:"version"`
	From            contract.FreezeState `json:"from"`
	To              contract.FreezeState `json:"to"`
	Hash            string               `json:"hash"`
	Reason          string               `json:"reason"`
	Category        string               `json:"category,omitempty"`
	PreviousVersion string               `json:"previous_version,omitempty"`
}

func (r *Repository) appendContractAudit(actor contract.Actor, op contract.Action, from contract.FreezeState, row *model.ContractRecord, reason string) error {
	detail := ContractAuditDetail{
		ActorType: actor.Kind, Role: actor.Role, ContractID: row.ContractID, Version: row.Version,
		From: from, To: row.FreezeState, Hash: row.ContractHash, Reason: reason,
	}
	if op == contract.Unfreeze {
		detail.Category, detail.PreviousVersion = row.Unfreeze.Category, row.Unfreeze.PreviousVersion
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	event := model.NewAuditLog(actor.ID, "contract."+string(op), row.ContractID, "SUCCESS")
	event.Detail = string(raw)
	return r.Create(event)
}

// Normalize using the same JSONB representation that a reference will read
// back. Neither Go float64 nor the order/whitespace in a request participates.
func (r *Repository) draftHash(d model.ContractDraft, schema string) (string, error) {
	if strings.TrimSpace(d.ProgramID) == "" || strings.TrimSpace(d.SourceCommit) == "" || d.Hashes == nil || d.Content == nil {
		return "", fmt.Errorf("%w: program_id, source_commit, hashes and content are required", contract.InvalidRequest)
	}
	if schema != contract.SchemaVersion {
		return "", fmt.Errorf("%w: unknown schema_version %q", contract.InvalidRequest, schema)
	}
	data, err := json.Marshal(map[string]any{
		"program_id": d.ProgramID, "source_commit": d.SourceCommit, "hashes": d.Hashes, "content": d.Content,
	})
	if err != nil {
		return "", fmt.Errorf("%w: invalid draft JSON: %v", contract.InvalidRequest, err)
	}
	var hash string
	err = r.db.Raw(`SELECT 'sha256:' || encode(sha256(convert_to(
		CAST(? AS text) || CAST(CAST(? AS jsonb) AS text), 'UTF8')), 'hex')`, schema+":", string(data)).Scan(&hash).Error
	var pg *pgconn.PgError
	if errors.As(err, &pg) && strings.HasPrefix(pg.Code, "22") {
		return "", fmt.Errorf("%w: content cannot be represented in JSONB", contract.InvalidRequest)
	}
	return hash, err
}

func (r *Repository) bindDraft(row *model.ContractRecord, draft model.ContractDraft) error {
	if draft.ProgramID != row.ProgramID {
		return fmt.Errorf("%w: program_id differs from original version", contract.InvalidRequest)
	}
	hash, err := r.draftHash(draft, row.SchemaVersion)
	if err != nil {
		return err
	}
	if draft.ContractHash != "" && draft.ContractHash != hash {
		return contract.HashMismatch
	}
	draft.ContractHash = hash
	row.ContractDraft = draft
	return nil
}

func (r *Repository) checkContractHash(row *model.ContractRecord, expected string, mismatch contract.Code) error {
	if expected == "" || expected != row.ContractHash {
		return mismatch
	}
	hash, err := r.draftHash(row.ContractDraft, row.SchemaVersion)
	if err != nil {
		return err
	}
	if hash != expected {
		return mismatch
	}
	return nil
}

func (r *Repository) insertContract(row *model.ContractRecord) error {
	at := time.Now().UTC().Truncate(time.Microsecond)
	row.CreatedAt, row.UpdatedAt = at, at
	res := r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "contract_id"}, {Name: "version"}}, DoNothing: true,
	}).Create(row)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrContractVersionExists
	}
	return nil
}

func (r *Repository) CreateDraft(actor contract.Actor, draft model.ContractDraft) (*model.ContractRecord, error) {
	state, err := contract.NextState("", contract.Create, actor)
	if err != nil {
		return nil, err
	}
	row := &model.ContractRecord{
		ContractID: model.NewLifecycleContractID(), OrganizationID: actor.Org, ContractDraft: draft,
		FreezeState: state, Version: contract.FirstVersion, SchemaVersion: contract.SchemaVersion,
		RowVersion: 1, ValidationArtifacts: []contract.ValidationArtifact{},
	}
	err = r.Transaction(func(tx *Repository) error {
		if err := tx.bindDraft(row, draft); err != nil {
			return err
		}
		if err := tx.insertContract(row); err != nil {
			return err
		}
		return tx.appendContractAudit(actor, contract.Create, "", row, "")
	})
	if err != nil {
		return nil, err
	}
	return row, nil
}

func (r *Repository) contractRows(org, id string) *gorm.DB {
	return r.db.Model(&model.ContractRecord{}).Where("organization_id = ? AND contract_id = ?", org, id)
}

func readContractRow(q *gorm.DB) (*model.ContractRecord, error) {
	var row model.ContractRecord
	if err := q.Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, contract.NotFound
		}
		return nil, err
	}
	return &row, nil
}

// GetContractRecord's empty version selects the head by its monotone revision,
// including after patch 9. Explicit versions always address historical rows.
func (r *Repository) GetContractRecord(actor contract.Actor, id, version string) (*model.ContractRecord, error) {
	if err := actor.Authorize(contract.Read); err != nil {
		return nil, err
	}
	q := r.contractRows(actor.Org, id)
	if version != "" {
		q = q.Where("version = ?", version)
	}
	return readContractRow(q.Order("row_version DESC"))
}

func (r *Repository) ListContractVersions(actor contract.Actor, id string) ([]model.ContractRecord, error) {
	if err := actor.Authorize(contract.Read); err != nil {
		return nil, err
	}
	var rows []model.ContractRecord
	if err := r.contractRows(actor.Org, id).Order("row_version DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, contract.NotFound
	}
	return rows, nil
}

func (r *Repository) ListContractAudit(actor contract.Actor, id string) ([]model.AuditLog, error) {
	if _, err := r.GetContractRecord(actor, id, ""); err != nil {
		return nil, err
	}
	var events []model.AuditLog
	err := r.db.Where("resource = ? AND action LIKE 'contract.%'", id).Order("created_at ASC, id ASC").Find(&events).Error
	return events, err
}

func (r *Repository) ReferenceFrozenContract(actor contract.Actor, ref contract.ContractReference) (*contract.ContractReference, error) {
	if err := actor.Authorize(contract.Reference); err != nil {
		return nil, err
	}
	row, err := readContractRow(r.contractRows(actor.Org, ref.ContractID).Where("version = ?", ref.Version))
	if err != nil {
		return nil, err
	}
	if err := ref.Check(row.ContractID, row.Version, row.ContractHash, row.FreezeState); err != nil {
		return nil, err
	}
	if err := r.checkContractHash(row, ref.Hash, contract.HashMismatch); err != nil {
		return nil, err
	}
	return &ref, nil
}

// UpdateStateCAS cannot fork or create a version. A reviewed state, its
// evidence, the database predicate and the audit insertion share one transaction.
func (r *Repository) UpdateStateCAS(actor contract.Actor, id string, expected int64, op contract.Action, change ContractChange) (*model.ContractRecord, error) {
	if err := actor.Authorize(op); err != nil {
		return nil, err
	}
	if op == contract.Create || op == contract.Unfreeze || op == contract.Read || op == contract.Reference {
		return nil, contract.InvalidTransition
	}
	var row *model.ContractRecord
	err := r.Transaction(func(tx *Repository) error {
		var err error
		row, err = tx.GetContractRecord(actor, id, "")
		if err != nil {
			return err
		}
		if row.RowVersion != expected || expected == math.MaxInt64 {
			return ErrVersionConflict
		}
		from := row.FreezeState
		to, err := contract.NextState(from, op, actor)
		if err != nil {
			return err
		}
		if err := tx.applyContractChange(row, actor, op, change); err != nil {
			return err
		}
		row.FreezeState, row.RowVersion = to, expected+1
		row.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
		res := tx.contractRows(actor.Org, id).Where("version = ? AND row_version = ?", row.Version, expected).
			Select("freeze_state", "row_version", "contract_hash", "hashes", "content", "source_commit",
				"agent", "model", "validation_artifacts", "approval", "updated_at").UpdateColumns(row)
		if res.Error != nil {
			var pg *pgconn.PgError
			if errors.As(res.Error, &pg) && pg.Code == "PCA01" {
				return contract.Immutable
			}
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrVersionConflict
		}
		if op == contract.Validate {
			if err := tx.bindContractReceipts(row.ContractID, row.ValidationArtifacts); err != nil {
				return err
			}
		}
		return tx.appendContractAudit(actor, op, from, row, strings.TrimSpace(change.Reason))
	})
	if err != nil {
		return nil, err
	}
	return row, nil
}

func (r *Repository) applyContractChange(row *model.ContractRecord, actor contract.Actor, op contract.Action, c ContractChange) error {
	switch op {
	case contract.Validate:
		if err := r.checkContractHash(row, row.ContractHash, contract.StaleHash); err != nil {
			return err
		}
		reports, err := r.contractEvidence(row, c.ValidationArtifacts)
		if err != nil {
			return err
		}
		row.ValidationArtifacts = reports
	case contract.SubmitApproval:
		if err := r.checkContractHash(row, row.ContractHash, contract.StaleHash); err != nil {
			return err
		}
		if err := r.recheckContractEvidence(row); err != nil {
			return err
		}
		row.Approval = &model.LifecycleApproval{Status: contract.ApprovalPending, ContractHash: row.ContractHash}
	case contract.Approve, contract.Reject:
		if row.Approval == nil || row.Approval.Status != contract.ApprovalPending || row.Approval.ContractHash != row.ContractHash {
			return contract.StaleHash
		}
		reason := strings.TrimSpace(c.Reason)
		if reason == "" {
			return fmt.Errorf("%w: review reason is required", contract.InvalidRequest)
		}
		status := contract.ApprovalRejected
		if op == contract.Approve {
			if strings.TrimSpace(c.ApprovedBy) == "" {
				return fmt.Errorf("%w: approved_by required", contract.InvalidRequest)
			}
			if c.ApprovedBy != actor.ID {
				return fmt.Errorf("%w: approved_by must match authenticated subject", contract.Forbidden)
			}
			if err := r.checkContractHash(row, c.ReviewedHash, contract.StaleHash); err != nil {
				return err
			}
			if err := r.recheckContractEvidence(row); err != nil {
				return err
			}
			status = contract.ApprovalApproved
		}
		at := time.Now().UTC()
		row.Approval = &model.LifecycleApproval{
			Status: status, ContractHash: row.ContractHash, ApprovedBy: actor.ID, ApprovedAt: &at, Reason: reason,
		}
	case contract.EditDraft, contract.Regenerated:
		if c.Draft == nil {
			return fmt.Errorf("%w: draft required", contract.InvalidRequest)
		}
		if err := r.bindDraft(row, *c.Draft); err != nil {
			return err
		}
		row.ValidationArtifacts, row.Approval = []contract.ValidationArtifact{}, nil
	case contract.Regenerate:
		// Only the state and revision change when the platform starts regeneration.
	default:
		return contract.InvalidTransition
	}
	return nil
}

func (r *Repository) UnfreezeContract(actor contract.Actor, id string, expected int64, cmd UnfreezeCommand) (*ContractFork, error) {
	if err := actor.Authorize(contract.Unfreeze); err != nil {
		return nil, err
	}
	var result ContractFork
	err := r.Transaction(func(tx *Repository) error {
		q := tx.contractRows(actor.Org, id).Where("row_version = ?", expected).Clauses(clause.Locking{Strength: "UPDATE"})
		old, err := readContractRow(q)
		if errors.Is(err, contract.NotFound) {
			// An unknown resource is 404. A known one with an obsolete tag is 412.
			if _, err := tx.GetContractRecord(actor, id, ""); err != nil {
				return err
			}
			return ErrVersionConflict
		}
		if err != nil {
			return err
		}
		state, err := contract.NextState(old.FreezeState, contract.Unfreeze, actor)
		if err != nil {
			return err
		}
		if !cmd.Confirmed {
			return fmt.Errorf("%w: explicit unfreeze confirmation required", contract.InvalidRequest)
		}
		cmd.Text = strings.TrimSpace(cmd.Text)
		if err := cmd.UnfreezeReason.Check(); err != nil {
			return err
		}
		if err := tx.checkContractHash(old, cmd.ContractHash, contract.StaleHash); err != nil {
			return err
		}
		version, err := contract.NextPatch(old.Version)
		if err != nil {
			return err
		}
		if expected == math.MaxInt64 {
			return ErrVersionConflict
		}
		at := time.Now().UTC()
		draft := old.ContractDraft
		draft.Hashes = maps.Clone(draft.Hashes)
		draft.Content = maps.Clone(draft.Content)
		for key, raw := range draft.Content {
			draft.Content[key] = bytes.Clone(raw)
		}
		next := &model.ContractRecord{
			ContractID: old.ContractID, Version: version, OrganizationID: old.OrganizationID,
			ContractDraft: draft, SchemaVersion: old.SchemaVersion,
			FreezeState: state, RowVersion: expected + 1, ValidationArtifacts: []contract.ValidationArtifact{},
			Unfreeze: &model.ContractUnfreeze{ContractUnfreezeReason: model.ContractUnfreezeReason(cmd.UnfreezeReason),
				PreviousVersion: old.Version, Actor: actor.ID, At: at},
		}
		if err := tx.insertContract(next); err != nil {
			return err
		}
		if err := tx.appendContractAudit(actor, contract.Unfreeze, old.FreezeState, next, cmd.Text); err != nil {
			return err
		}
		result = ContractFork{OldVersion: old, NewVersion: next}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

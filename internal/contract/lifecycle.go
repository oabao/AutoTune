// Package contract defines the versioned lifecycle independently of HTTP and storage.
package contract

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
)

type FreezeState = model.ContractFreezeState

const (
	Draft           FreezeState = "DRAFT"
	Validated       FreezeState = "VALIDATED"
	PendingApproval FreezeState = "PENDING_APPROVAL"
	Frozen          FreezeState = "FROZEN"
	Unfrozen        FreezeState = "UNFROZEN"
	Regenerating    FreezeState = "REGENERATING"
)

const (
	ApprovalPending  model.ContractApprovalStatus = "PENDING"
	ApprovalApproved model.ContractApprovalStatus = "APPROVED"
	ApprovalRejected model.ContractApprovalStatus = "REJECTED"
)

type Action string

const (
	Read           Action = "read"
	Reference      Action = "reference"
	Create         Action = "create"
	EditDraft      Action = "edit-draft"
	Validate       Action = "validate"
	SubmitApproval Action = "submit-approval"
	Approve        Action = "approve"
	Reject         Action = "reject"
	Unfreeze       Action = "unfreeze"
	Regenerate     Action = "regenerate"
	Regenerated    Action = "regenerated"
)

type Code string

func (c Code) Error() string { return string(c) }

const (
	NotFound              Code = "CONTRACT_NOT_FOUND"
	InvalidTransition     Code = "INVALID_TRANSITION"
	Immutable             Code = "CONTRACT_IMMUTABLE"
	Forbidden             Code = "CONTRACT_FORBIDDEN"
	UnfreezeForbidden     Code = "UNFREEZE_FORBIDDEN"
	UnfreezeReasonInvalid Code = "UNFREEZE_REASON_INVALID"
	InvalidRequest        Code = "INVALID_REQUEST"
	ValidationFailed      Code = "VALIDATION_FAILED"
	HashMismatch          Code = "HASH_MISMATCH"
	StaleHash             Code = "STALE_CONTRACT_HASH"
	PreconditionRequired  Code = "PRECONDITION_REQUIRED"
)

type ActorKind string

const (
	Human    ActorKind = "HUMAN"
	Platform ActorKind = "PLATFORM"
	Agent    ActorKind = "AGENT"
	Model    ActorKind = "MODEL"
	Task     ActorKind = "TASK"
)

// Actor comes from a verified principal, never from a command's JSON.
type Actor struct {
	Kind ActorKind
	ID   string
	Role string
	Org  string
}

func (a Actor) Authorize(op Action) error {
	denied := Forbidden
	if op == Unfreeze {
		denied = UnfreezeForbidden
	}
	if strings.TrimSpace(a.ID) == "" || strings.TrimSpace(a.Org) == "" {
		return denied
	}
	if a.Kind == Human {
		var permission string
		switch op {
		case Read, Reference:
			permission = rbac.ActionContractRead
		case Create, EditDraft, Validate:
			permission = rbac.ActionContractWrite
		case Approve:
			if !rbac.HasPermission(a.Role, rbac.ActionContractFreeze) {
				return denied
			}
			permission = rbac.ActionContractReview
		case Reject:
			permission = rbac.ActionContractReview
		case Unfreeze:
			// 授权由 contract_unfreeze 权限点单一决定：当前仅 project_owner/
			// organization_admin 持有；委派角色可显式授予该权限点。
			permission = rbac.ActionContractUnfreeze
		default:
			return denied
		}
		if rbac.HasPermission(a.Role, permission) {
			return nil
		}
		return denied
	}
	if a.Role != string(a.Kind) {
		return denied
	}
	switch a.Kind {
	case Platform:
		switch op {
		case Read, Reference, Create, EditDraft, Validate, SubmitApproval, Regenerate, Regenerated:
			return nil
		}
	case Agent, Model:
		switch op {
		case Read, Reference, Create, EditDraft, Regenerated:
			return nil
		}
	case Task:
		if op == Reference {
			return nil
		}
	}
	return denied
}

// NextState includes the initial transition. Frozen -> Unfrozen is an INSERT
// of a successor, all other non-initial transitions change one mutable row.
func NextState(from FreezeState, op Action, actor Actor) (FreezeState, error) {
	if err := actor.Authorize(op); err != nil {
		return "", err
	}
	switch from {
	case "":
		if op == Create {
			return Draft, nil
		}
	case Draft, Regenerating:
		if from == Draft && op == EditDraft {
			return Draft, nil
		}
		if op == Validate {
			return Validated, nil
		}
		if from == Regenerating && op == Regenerated {
			return Draft, nil
		}
	case Validated:
		if op == SubmitApproval {
			return PendingApproval, nil
		}
	case PendingApproval:
		switch op {
		case Approve:
			return Frozen, nil
		case Reject:
			return Draft, nil
		}
	case Frozen:
		if op == Unfreeze {
			return Unfrozen, nil
		}
		return "", Immutable
	case Unfrozen:
		if op == Regenerate {
			return Regenerating, nil
		}
	}
	return "", fmt.Errorf("%w: %s from %s", InvalidTransition, op, from)
}

const (
	FirstVersion  = "1.0.0"
	SchemaVersion = "rsi-contract-lifecycle-v1"
)

func parseVersion(version string) ([3]uint64, error) {
	var values [3]uint64
	parts := strings.Split(version, ".")
	if len(parts) != len(values) {
		return values, fmt.Errorf("%w: invalid version %q", InvalidRequest, version)
	}
	for i, s := range parts {
		v, err := strconv.ParseUint(s, 10, 63)
		if err != nil || strconv.FormatUint(v, 10) != s {
			return values, fmt.Errorf("%w: invalid version %q", InvalidRequest, version)
		}
		values[i] = v
	}
	return values, nil
}

func NextPatch(version string) (string, error) {
	v, err := parseVersion(version)
	if err != nil {
		return "", err
	}
	if v[2] == math.MaxInt64 {
		return "", fmt.Errorf("%w: patch exhausted", InvalidRequest)
	}
	return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]+1), nil
}

type UnfreezeReason model.ContractUnfreezeReason

func (r UnfreezeReason) Check() error {
	minimum := 10
	switch r.Category {
	case "SOURCE_CHANGED", "DEPENDENCY_CHANGED", "VALIDATION_DEFECT", "ROLLBACK_REQUIRED":
	case "OTHER":
		minimum = 30
	default:
		return fmt.Errorf("%w: unknown category %q", UnfreezeReasonInvalid, r.Category)
	}
	text := strings.TrimSpace(r.Text)
	n := utf8.RuneCountInString(text)
	hasText := strings.IndexFunc(text, func(c rune) bool {
		// Mn/Me are combining/enclosing marks; Cf includes zero-width
		// joiners. A reason made only of those renders empty.
		return unicode.IsGraphic(c) && !unicode.IsSpace(c) && !unicode.IsPunct(c) &&
			!unicode.Is(unicode.Mn, c) && !unicode.Is(unicode.Me, c) && !unicode.Is(unicode.Cf, c)
	}) >= 0
	if n < minimum || n > 500 || !utf8.ValidString(text) || !hasText {
		return fmt.Errorf("%w: %s reason has %d characters, requires %d–500 including non-punctuation text", UnfreezeReasonInvalid, r.Category, n, minimum)
	}
	return nil
}

type ContractReference struct {
	ContractID string `json:"contract_id"`
	Version    string `json:"version"`
	Hash       string `json:"hash"`
}

func (ref ContractReference) Check(id, version, hash string, state FreezeState) error {
	if ref.ContractID == "" || ref.ContractID != id || ref.Version != version {
		return NotFound
	}
	if _, err := parseVersion(ref.Version); err != nil {
		return err
	}
	if state != Frozen {
		return fmt.Errorf("%w: reference requires FROZEN, got %s", InvalidTransition, state)
	}
	if ref.Hash == "" || ref.Hash != hash {
		return HashMismatch
	}
	return nil
}

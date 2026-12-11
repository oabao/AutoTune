package controlplane

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// approveVerification appends and selects the reviewed definition atomically.
// The handler supplies identity from the authenticated session.
func approveVerification(current adapter.EvolutionContract, v adapter.VerificationContract, reviewedHash, actor, role string) (adapter.EvolutionContract, error) {
	if !rbac.HasPermission(role, rbac.ActionApprove) || strings.TrimSpace(actor) == "" {
		return current, errApprovalRequired
	}
	if err := v.Validate(); err != nil {
		return current, newValidationError(err.Error())
	}
	if reviewedHash == "" || reviewedHash != v.Digest() {
		return current, errStaleVerificationApproval
	}
	if !current.Declared || current.VerificationByLevel[string(v.Level)] == "" {
		return current, newValidationError("verification approval requires an existing declared level")
	}
	next := adapter.CloneEvolutionContract(current)
	if err := next.RegisterApprovedVerification(adapter.ApprovedVerification{
		Definition: v, ApprovedHash: reviewedHash, ApprovedBy: actor,
	}); err != nil {
		return current, newValidationError(err.Error())
	}
	if next.Version == math.MaxInt {
		return current, newValidationError("演进契约版本已达上限")
	}
	next.Version++
	next.Hash = adapter.ContractHash(next)
	return next, nil
}

func (h *ProgramHandler) ApproveVerification(c *gin.Context) {
	var req struct {
		Definition   adapter.VerificationContract `json:"definition"`
		ReviewedHash string                       `json:"reviewed_hash"`
	}
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeProgramError(c, newValidationError(fmt.Sprintf("invalid verification approval: %v", err)))
		return
	}
	edit := func(def programDef, spec *adapter.BuildSpec) (programDef, *adapter.BuildSpec, error) {
		contract, err := approveVerification(def.Evolution, req.Definition, req.ReviewedHash, c.GetString(ctxUserID), c.GetString(ctxUserRole))
		def.Evolution = contract
		return def, spec, err
	}
	info, err := h.updateProgram(c.Param("id"), c.GetHeader("If-Match"), true, edit)
	if err != nil {
		writeProgramError(c, err)
		return
	}
	c.Header("ETag", fmt.Sprintf(`"%d"`, info.rowVersion))
	c.Status(http.StatusNoContent)
}

var ErrInvalidDeclaration = errors.New(adapter.CodeDeclarationInvalid)
var errStaleVerificationApproval = errors.New(CodeStaleApproval)

// All three inputs must come from the same published program revision.
func (runner *Runner) freezeTaskVerification(program string, goal *optimizer.Goal) (adapter.FrozenContract, error) {
	r := runner.reg
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	var effects map[string]float64
	if primary := r.Adapter(program); primary != nil {
		effects = primary.Describe().PracticalEffects()
	}
	configID, err := goal.WithPracticalEffects(effects).EvaluatorConfigID()
	if err != nil {
		return adapter.FrozenContract{}, err
	}
	def := r.find(program)
	if def == nil {
		return adapter.FrozenContract{}, fmt.Errorf("未知程序: %s", program)
	}
	body, build := def.Evolution, r.GetBuildSpec(program)
	if runner.persister != nil {
		body, build, err = storedVerificationProgram(runner.persister.repo, program, body, build, def.EvolutionVersion == 0)
		if err != nil {
			return adapter.FrozenContract{}, err
		}
	}
	frozen, err := adapter.FreezeVerification(body, configID, effects, build)
	if err != nil {
		return adapter.FrozenContract{}, fmt.Errorf("%w: %v", ErrInvalidDeclaration, err)
	}
	return frozen, nil
}

// Read the policy and checks from the same published program row. Resource-only
// programs and in-memory seeds may precede registration in the executor catalog.
func storedVerificationProgram(repo *store.Repository, program string, body adapter.EvolutionContract, build *adapter.BuildSpec, allowMissing bool) (adapter.EvolutionContract, *adapter.BuildSpec, error) {
	row, err := repo.GetRegistryProgram(program)
	if allowMissing && errors.Is(err, store.ErrNotFound) {
		return body, build, nil
	}
	if err != nil {
		return body, nil, err
	}
	def, spec, err := programDefFromRecord(row)
	if err != nil {
		return body, nil, fmt.Errorf("%w: %v", ErrInvalidDeclaration, err)
	}
	return def.Evolution, spec, nil
}

func freezeStoredCriteria(repo *store.Repository, program string, goal Goal) (adapter.FrozenContract, error) {
	body, build, err := storedVerificationProgram(repo, program, adapter.ConservativeDefaultContract(), nil, true)
	if err != nil {
		return adapter.FrozenContract{}, err
	}
	id, err := goalToOptimizer(goal).StoredCriteriaID()
	if err != nil {
		return adapter.FrozenContract{}, err
	}
	frozen, err := adapter.FreezeVerification(body, id, nil, build)
	if err != nil {
		return adapter.FrozenContract{}, fmt.Errorf("%w: %v", ErrInvalidDeclaration, err)
	}
	return frozen, nil
}

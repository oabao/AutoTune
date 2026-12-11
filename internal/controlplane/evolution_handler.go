package controlplane

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

var (
	errApprovalRequired    = errors.New("APPROVAL_REQUIRED")
	errWithdrawDeclaration = errors.New("已声明的演进契约不能撤销为未声明")
)

// RegisterEvolutionRoutes mounts the contract and admission API on the authenticated group.
func (h *ProgramHandler) RegisterEvolutionRoutes(r gin.IRoutes) {
	r.GET("/programs/:id/evolution-contract", h.GetEvolutionContract)
	r.GET("/programs/:id/admission-events", h.AdmissionEvents)
	r.PUT("/programs/:id/evolution-contract", RequirePermission(rbac.ActionCreateProgram), h.PutEvolutionContract)
	r.POST("/programs/:id/verification-approvals", RequirePermission(rbac.ActionApprove), h.ApproveVerification)
	r.POST("/programs/:id/candidate-admission", h.CandidateAdmission)
}

// Read the body and version from the same snapshot. Another instance (or a build
// spec update) may already have advanced the database row beyond the local cache.
func (h *ProgramHandler) readEvolutionContract(id string) (adapter.EvolutionContract, *int64, error) {
	if h.repo == nil {
		contract, ok := h.reg.GetEvolutionContract(id)
		if !ok {
			return contract, nil, fmt.Errorf("%w: %s", ErrProgramNotFound, id)
		}
		return contract, nil, nil
	}
	row, err := h.repo.GetRegistryProgram(id)
	if err != nil {
		return adapter.EvolutionContract{}, nil, err
	}
	contract, err := adapter.EvolutionContractFromMap(row.EvolutionContract)
	return contract, &row.EvolutionVersion, err
}

func effectiveEvolutionContract(contract adapter.EvolutionContract) adapter.EvolutionContract {
	if !contract.Declared {
		defaults := adapter.ConservativeDefaultContract()
		defaults.Version = contract.Version
		return defaults
	}
	return contract
}

func writeEvolutionContract(c *gin.Context, contract adapter.EvolutionContract, rowVersion int64, feasibility *adapter.CapabilityFeasibility) {
	c.Header("ETag", strconv.Quote(strconv.FormatInt(rowVersion, 10)))
	body := gin.H{
		"contract": effectiveEvolutionContract(contract), "declared": contract.Declared, "evolution_version": rowVersion,
	}
	levels := contract.VerificationByLevel
	if !contract.Declared {
		levels = map[string]string{"L1": ""}
	}
	definitions := make(map[string]adapter.VerificationContract, len(levels))
	digests := make(map[string]string, len(levels))
	for level := range levels {
		def, err := contract.ResolveVerification(adapter.EvolutionLevel(level))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": adapter.CodeDeclarationInvalid, "error": err.Error()})
			return
		}
		definitions[level], digests[level] = def, def.Digest()
	}
	body["verification_contracts"], body["verification_hashes"] = definitions, digests
	if feasibility != nil {
		body["feasibility"] = feasibility
	}
	c.JSON(http.StatusOK, body)
}

func (h *ProgramHandler) GetEvolutionContract(c *gin.Context) {
	contract, version, err := h.readEvolutionContract(c.Param("id"))
	if err != nil {
		writeProgramError(c, err)
		return
	}
	if version == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用，无法读取契约行版本"})
		return
	}
	feasibility := h.reg.CapabilityFeasibility(c.Param("id"))
	writeEvolutionContract(c, contract, *version, &feasibility)
}

func requireProgramWriteTag(tag string, required bool) error {
	if required && tag == "" {
		return errIfMatchRequired
	}
	return nil
}

func matchesProgramVersion(tag string, rowVersion int64) bool {
	version := strconv.FormatInt(rowVersion, 10)
	return tag == "" || tag == version || tag == strconv.Quote(version)
}

func (h *ProgramHandler) PutEvolutionContract(c *gin.Context) {
	tag := c.GetHeader("If-Match")
	// Reject a missing precondition before reading the request body.
	if err := requireProgramWriteTag(tag, true); err != nil {
		writeProgramError(c, err)
		return
	}
	var patch json.RawMessage
	if err := c.ShouldBindJSON(&patch); err != nil {
		writeProgramError(c, newValidationError("请求体解析失败: "+err.Error()))
		return
	}
	edit := func(def programDef, spec *adapter.BuildSpec) (programDef, *adapter.BuildSpec, error) {
		contract, err := mergeEvolutionContract(def.Evolution, patch, c.GetString(ctxUserRole))
		def.Evolution = contract
		return def, spec, err
	}
	info, err := h.updateProgram(c.Param("id"), tag, true, edit)
	if err != nil {
		writeProgramError(c, err)
		return
	}
	writeEvolutionContract(c, info.EvolutionContract, info.rowVersion, nil)
}

// Contract updates accept partial objects. Row versions belong to the database,
// and the contract's version and hash are derived from the accepted content.
func mergeEvolutionContract(current adapter.EvolutionContract, patch json.RawMessage, role string) (adapter.EvolutionContract, error) {
	if !rbac.HasPermission(role, rbac.ActionCreateProgram) {
		return current, errCreatePermission
	}
	var fields map[string]interface{}
	dec := json.NewDecoder(bytes.NewReader(patch))
	dec.UseNumber()
	if err := dec.Decode(&fields); err != nil || fields == nil {
		return current, newValidationError("evolution_contract 必须是 JSON 对象")
	}
	body, err := adapter.EvolutionContractToMap(current)
	if err != nil {
		return current, err
	}
	body["declared"] = true
	for k, v := range fields {
		if k == "approved_verification" {
			return current, errApprovalRequired
		}
		if _, ok := body[k]; !ok {
			return current, newValidationError("未知契约字段: " + k)
		}
		if k != "version" && k != "hash" {
			body[k] = v
		}
	}
	next, err := adapter.EvolutionContractFromMap(body)
	if err != nil {
		return current, newValidationError(err.Error())
	}
	if current.Declared && fields["declared"] == false {
		return current, errWithdrawDeclaration
	}
	if !next.Declared {
		return current, newValidationError("写入的演进契约必须显式声明")
	}
	if level, ok := adapter.ParseEvolutionLevel(string(next.MaxLevel)); ok {
		next.MaxLevel = level
	}
	if err := adapter.ValidateDeclaration(next); err != nil {
		return current, fmt.Errorf("%w: %v", ErrInvalidDeclaration, err)
	}
	changedStandard := false
	for level, id := range next.VerificationByLevel {
		if current.Declared && current.VerificationByLevel[level] != id {
			changedStandard = true
		}
	}
	if (changedStandard || adapter.WidensEvolutionContract(current, next)) && !rbac.HasPermission(role, rbac.ActionApprove) {
		return current, errApprovalRequired
	}
	if adapter.ContractHash(next) != adapter.ContractHash(current) {
		if current.Version == math.MaxInt {
			return current, newValidationError("演进契约版本已达上限")
		}
		next.Version++
		next.Hash = adapter.ContractHash(next)
	}
	return next, nil
}

// Keep the HTTP names at the transport boundary. The core types also have a
// canonical JSON representation used in existing fingerprints.
type candidateAdmissionInput struct {
	Stage adapter.AdmissionStage `json:"stage"`
	Facts struct {
		Kind          adapter.ChangeKind        `json:"kind"`
		Level         adapter.EvolutionLevel    `json:"level"`
		TouchedScopes []string                  `json:"touched_scopes"`
		Targets       []adapter.ForbiddenTarget `json:"targets"`
	} `json:"facts"`
	Binding struct {
		ContractHash string                    `json:"contract_hash"`
		FactsHash    string                    `json:"facts_hash"`
		PayloadHash  string                    `json:"payload_hash"`
		Writes       []adapter.ForbiddenTarget `json:"writes"`
	} `json:"binding"`
}

func (h *ProgramHandler) CandidateAdmission(c *gin.Context) {
	contract, _, err := h.readEvolutionContract(c.Param("id"))
	if err != nil {
		writeProgramError(c, err)
		return
	}
	contract = effectiveEvolutionContract(contract)
	var input candidateAdmissionInput
	var result adapter.Admission
	// P2 preview accepts historical clients echoing contract. Only the URL selects it.
	if err := decodeAdmissionPreview(c.Request.Body, &input, contract); err != nil {
		result = adapter.Admission{Verdict: adapter.VerdictInvalid, Code: "INVALID_REQUEST", Reason: err.Error(), Declared: contract.Declared}
	} else {
		hash := contract.Hash
		if hash == "" {
			hash = adapter.ContractHash(contract)
		}
		result = adapter.AdmitCandidate(adapter.AdmissionRequest{
			Stage:    input.Stage,
			Contract: adapter.FrozenContract{Version: contract.Version, Hash: hash, Body: contract},
			Facts:    adapter.AdmissionFacts(input.Facts),
			Binding:  adapter.PayloadBinding{ContractHash: input.Binding.ContractHash, FactsHash: input.Binding.FactsHash, PayloadHash: input.Binding.PayloadHash, Writes: input.Binding.Writes},
		})
		if result.Verdict == adapter.VerdictPass && input.Stage != adapter.StageBranch {
			v, err := contract.ResolveVerification(result.EffectiveLevel)
			if err == nil {
				err = v.CheckFacts(adapter.AdmissionFacts(input.Facts))
			}
			if err != nil {
				result.Verdict, result.Code, result.Reason = adapter.VerdictRejected, adapter.CodeBindingMismatch, err.Error()
			}
		}
	}
	status := http.StatusBadRequest
	switch result.Verdict {
	case adapter.VerdictPass:
		status = http.StatusOK
	case "REJECTED":
		status = http.StatusOK
	}
	c.JSON(status, gin.H{
		"verdict": result.Verdict, "code": result.Code, "reason": result.Reason,
		"effective_level": result.EffectiveLevel, "declared": result.Declared, "contract": contract,
	})
}

func writeEvolutionError(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, errStaleVerificationApproval):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": CodeStaleApproval})
	case errors.Is(err, ErrInvalidDeclaration):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": adapter.CodeDeclarationInvalid})
	case errors.Is(err, errIfMatchRequired):
		c.JSON(http.StatusPreconditionRequired, gin.H{"error": err.Error(), "code": "PRECONDITION_REQUIRED"})
	case errors.Is(err, store.ErrVersionConflict):
		c.JSON(http.StatusPreconditionFailed, gin.H{"error": err.Error(), "code": "VERSION_CONFLICT"})
	case errors.Is(err, errWithdrawDeclaration):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "BUSINESS_CONFLICT"})
	default:
		return false
	}
	return true
}

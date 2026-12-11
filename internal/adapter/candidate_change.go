package adapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"rsi-platform/internal/model"
)

// CandidateChange is the outer candidate binding. The concrete writes remain
// in the execution payload covered by PayloadBinding.PayloadHash.
//
// VerificationHash → 消费点：Validate 对照实际层级冻结正文的摘要。
// ContractVersion → 消费点：Validate 对照冻结头与正文，保留显式版本零。
// ContractHash → 消费点：Validate 对照冻结头及正文摘要。
// EvaluatorConfigID → 消费点：参数评价前 EvaluateBoundCandidate 对照实际配置。
// RollbackProtocolVersion → 消费点：worker 在执行前核对 AssessRollback 协议。
// Level → 消费点：Validate 对照 G2 的实际层级。
// Scopes → 消费点：Validate 对照 G2 的实际作用域。
// TargetProgramIDs → 消费点：TargetObjects 将冻结字段投影为对象集合，Validate 对照本次执行身份。
// DependencyPrerequisites → 消费点：CheckDependencies 对照执行端适配器的声明。
type CandidateChange struct {
	VerificationHash        string         `json:"verification_hash,omitempty"`
	ContractVersion         *int           `json:"contract_version"`
	ContractHash            string         `json:"contract_hash"`
	EvaluatorConfigID       string         `json:"evaluator_config_id"`
	RollbackProtocolVersion int            `json:"rollback_protocol_version"`
	Level                   EvolutionLevel `json:"level"`
	Scopes                  []string       `json:"scopes"`
	TargetProgramIDs        []string       `json:"target_program_ids"`
	DependencyPrerequisites []string       `json:"dependency_prerequisites"`
}

func NewCandidateChange(c FrozenContract, facts AdmissionFacts, program, evaluatorConfigID string, m *Manifest) (*CandidateChange, error) {
	if m == nil {
		return nil, fmt.Errorf("dependency_prerequisites: adapter manifest missing")
	}
	version := c.Version
	change := &CandidateChange{
		ContractVersion:         &version,
		ContractHash:            c.Hash,
		EvaluatorConfigID:       evaluatorConfigID,
		RollbackProtocolVersion: RollbackProtocolVersion,
		Level:                   facts.Level,
		Scopes:                  normalizeStringSet(facts.TouchedScopes),
		TargetProgramIDs:        []string{program},
		DependencyPrerequisites: normalizeStringSet(m.Dependencies),
	}
	policy, err := c.VerificationFor(facts.Level)
	if err != nil {
		return nil, err
	}
	if policy != nil {
		change.VerificationHash = policy.Digest()
	}
	if err := change.Validate(c, facts, program); err != nil {
		return nil, err
	}
	return change, nil
}

// TargetObjects decodes the existing signed program-only wire projection.
func (c CandidateChange) TargetObjects() model.ObjectRefs {
	ids := normalizeStringSet(c.TargetProgramIDs)
	refs := make(model.ObjectRefs, len(ids))
	for i, id := range ids {
		refs[i] = model.ProgramObject(id)
	}
	return refs
}

// Validate compares a received header with its independent execution context.
// P2 owns admission policy and the digest of the complete execution payload.
func (c *CandidateChange) Validate(frozen FrozenContract, facts AdmissionFacts, program string) error {
	if c == nil {
		return fmt.Errorf("candidate_change missing")
	}
	if c.ContractVersion == nil || *c.ContractVersion < 0 || *c.ContractVersion != frozen.Version || *c.ContractVersion != frozen.Body.Version {
		return fmt.Errorf("contract_version missing, negative, or inconsistent with frozen contract")
	}
	if c.ContractHash == "" || c.ContractHash != frozen.Hash || c.ContractHash != ContractHash(frozen.Body) ||
		(frozen.Body.Hash != "" && c.ContractHash != frozen.Body.Hash) {
		return fmt.Errorf("contract_hash differs from frozen contract")
	}
	id, err := hex.DecodeString(c.EvaluatorConfigID)
	if err != nil || len(id) != sha256.Size || c.EvaluatorConfigID != hex.EncodeToString(id) {
		return fmt.Errorf("evaluator_config_id must be a lowercase SHA-256 digest")
	}
	if c.RollbackProtocolVersion != RollbackProtocolVersion {
		return fmt.Errorf("rollback_protocol_version %d unsupported (supported %d)", c.RollbackProtocolVersion, RollbackProtocolVersion)
	}
	if c.Level.Rank() == 0 || c.Level != facts.Level {
		return fmt.Errorf("level %q invalid or differs from frozen level %q", c.Level, facts.Level)
	}
	policy, err := frozen.VerificationFor(facts.Level)
	if err != nil {
		return err
	}
	if (policy == nil && c.VerificationHash != "") || (policy != nil && c.VerificationHash != policy.Digest()) {
		return fmt.Errorf("candidate verification_hash differs from frozen %s standard", facts.Level)
	}
	scopes := normalizeStringSet(c.Scopes)
	if len(scopes) == 0 || !slices.Equal(scopes, normalizeStringSet(facts.TouchedScopes)) {
		return fmt.Errorf("scopes missing or differ from frozen facts")
	}
	for _, scope := range scopes {
		if !scopeVocabulary[scope] {
			return fmt.Errorf("scopes contains unknown scope %q", scope)
		}
	}
	targets := c.TargetObjects()
	if _, err := targets.ExecutionProgram(program); err != nil || program == "" {
		return fmt.Errorf("target_program_ids must identify the execution program %q (got %d distinct targets)", program, len(targets))
	}
	if c.DependencyPrerequisites == nil {
		return fmt.Errorf("dependency_prerequisites missing (use [] for zero declarations)")
	}
	for _, dep := range c.DependencyPrerequisites {
		if dep == "" || !utf8.ValidString(dep) || strings.ContainsAny(dep, "@?:") || strings.IndexFunc(dep, unicode.IsSpace) >= 0 {
			return fmt.Errorf("dependency_prerequisites contains invalid dependency ID %q", dep)
		}
	}
	return nil
}

// CheckDependencies checks the declared prerequisites on the resolved worker
// adapter. Availability observations belong to GateDependencies.
func (c *CandidateChange) CheckDependencies(m *Manifest) error {
	if m == nil || c == nil || c.DependencyPrerequisites == nil {
		return fmt.Errorf("dependency_prerequisites: missing manifest or frozen declaration")
	}
	got, want := normalizeStringSet(m.Dependencies), normalizeStringSet(c.DependencyPrerequisites)
	if !slices.Equal(got, want) {
		return fmt.Errorf("dependency_prerequisites mismatch: worker %q, candidate %q", got, want)
	}
	return nil
}

func (c *CandidateChange) Clone() *CandidateChange {
	if c == nil {
		return nil
	}
	out := *c
	if c.ContractVersion != nil {
		version := *c.ContractVersion
		out.ContractVersion = &version
	}
	out.Scopes = slices.Clone(c.Scopes)
	out.TargetProgramIDs = slices.Clone(c.TargetProgramIDs)
	out.DependencyPrerequisites = slices.Clone(c.DependencyPrerequisites)
	return &out
}

// UnmarshalJSON rejects fields outside the executable envelope at the wire boundary.
func (c *CandidateChange) UnmarshalJSON(data []byte) error {
	type wire CandidateChange
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode((*wire)(c))
}

// MarshalJSON also gives the enclosing P2 payload digest canonical set order.
func (c CandidateChange) MarshalJSON() ([]byte, error) {
	type wire CandidateChange
	out := wire(c)
	out.Scopes = normalizeStringSet(c.Scopes)
	out.TargetProgramIDs = normalizeStringSet(c.TargetProgramIDs)
	if c.DependencyPrerequisites != nil {
		out.DependencyPrerequisites = normalizeStringSet(c.DependencyPrerequisites)
	}
	return CanonicalJSON(out)
}

// Fingerprint identifies a binding combination. PayloadHash additionally
// covers the concrete candidate ID, writes, baseline and execution inputs.
func (c CandidateChange) Fingerprint() string {
	return payloadDigest(c)
}

// BindCandidateChange seals the header into the parameter execution digest.
// Verify the original digest before extending it, and publish both together.
func (p *CandidatePayload) BindCandidateChange(configID string, m *Manifest) error {
	if p.Execution.Change != nil {
		return fmt.Errorf("candidate_change already bound")
	}
	verified := VerifyPayload(p.Request, ConfigWrites(p.Execution.Configuration), p.Execution)
	if err := bindingAligned(verified); err != nil {
		return fmt.Errorf("candidate_change: existing parameter binding: %w", err)
	}
	change, err := NewCandidateChange(p.Request.Contract, p.Request.Facts, p.Execution.ProgramID, configID, m)
	if err != nil {
		return err
	}
	execution := p.Execution
	execution.Change = change
	digest := payloadDigest(execution)
	if digest == "" {
		return fmt.Errorf("candidate_change: cannot encode parameter payload")
	}
	p.Execution, p.Request.Binding.PayloadHash = execution, digest
	return nil
}

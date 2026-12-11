package adapter

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync/atomic"
)

// FreezeContract resolves an undeclared program once, at task creation.
func FreezeContract(body EvolutionContract) FrozenContract {
	if !body.Declared {
		version := body.Version
		body = ConservativeDefaultContract()
		body.Version = version
	}
	body = CloneEvolutionContract(body)
	hash := body.Hash
	if hash == "" {
		hash = ContractHash(body)
	}
	return FrozenContract{Version: body.Version, Hash: hash, Body: body}
}

func (c FrozenContract) Clone() FrozenContract {
	c.Verification = c.Verification.clone()
	c.Body = CloneEvolutionContract(c.Body)
	return c
}

// Direct callers without a registry get the undeclared ceiling. A supplied
// snapshot is never rehashed: a damaged snapshot must fail step 1.
func TaskContract(snapshot []FrozenContract) FrozenContract {
	if len(snapshot) == 0 {
		return FreezeContract(ConservativeDefaultContract())
	}
	return snapshot[0].Clone()
}

func payloadDigest(v interface{}) string {
	b, err := CanonicalJSON(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func BindPayload(c FrozenContract, facts AdmissionFacts, payload interface{}) PayloadBinding {
	return PayloadBinding{
		VerificationHash: c.VerificationHash,
		ContractHash:     c.Hash,
		FactsHash:        FactsHash(facts),
		Writes:           normalizeTargets(facts.Targets),
		PayloadHash:      payloadDigest(payload),
	}
}

// VerifyPayload retains the original writes and facts. Mark only the digest
// invalid so that AdmitCandidate still applies checks 1 through 9 in order.
func VerifyPayload(req AdmissionRequest, writes []ForbiddenTarget, actual interface{}) AdmissionRequest {
	if !sameTargetSet(req.Binding.Writes, writes) || req.Binding.PayloadHash != payloadDigest(actual) {
		req.Binding.PayloadHash = ""
	}
	req.Stage = StageExecution
	return req
}

func (f AdmissionFacts) Clone() AdmissionFacts {
	f.Targets = append([]ForbiddenTarget(nil), f.Targets...)
	f.TouchedScopes = append([]string(nil), f.TouchedScopes...)
	return f
}

func (b PayloadBinding) Clone() PayloadBinding {
	b.Writes = append([]ForbiddenTarget(nil), b.Writes...)
	return b
}

func ConfigWrites(cfg map[string]interface{}) []ForbiddenTarget {
	var targets []ForbiddenTarget
	for name := range cfg {
		targets = append(targets, ForbiddenTarget{Kind: TargetParam, Value: name})
	}
	return normalizeTargets(targets)
}

// ParameterScopes freezes the discovered schema before handing the search
// space to a generator. Ambiguous or absent mappings fail step 4.
func ParameterScopes(schema []ParameterSchema) map[string]string {
	scopes := make(map[string]string, len(schema))
	seen := make(map[string]string, len(schema))
	for _, p := range schema {
		key, err := normalizeTargetValue(TargetParam, p.Name)
		if err != nil {
			continue
		}
		if other, duplicate := seen[key]; duplicate {
			scopes[other], scopes[p.Name] = "", ""
			continue
		}
		seen[key] = p.Name
		scopes[p.Name] = p.Scope
	}
	return scopes
}

// CandidatePayload is private execution context carried from G2 to dispatch.
// Configuration is exactly the ApplyConfiguration argument, excluding runtime
// bookkeeping that adapters may subsequently add to Context.Configuration.
type CandidatePayload struct {
	ID        string
	Execution ParameterExecution
	Request   AdmissionRequest
}

// ParameterExecution binds the context read by the program separately from
// the keys the adapter is authorized to write. Command is runtime input.
type ParameterExecution struct {
	// Change is sealed by the parameter runner and verified in the worker execution digest.
	Change         *CandidateChange `json:"candidate_change,omitempty"`
	CandidateID    string
	ProgramID      string
	AdapterID      string
	AdapterVersion string
	WorkDir        string
	Command        string
	Baseline       map[string]interface{}
	Configuration  map[string]interface{}
}

// ExecutionIdentity resolves the metadata for the actual adapter instance.
// It is shared by the prescreen digest and the existing worker job wrappers.
func (m *Manifest) ExecutionIdentity(id, version string) (string, string) {
	if m != nil {
		if m.AdapterID != "" {
			id = m.AdapterID
		}
		if m.Version != "" {
			version = m.Version
		}
	}
	return id, version
}

func ParameterInputs(program, dir string, baseline, writes map[string]interface{}) ParameterExecution {
	base := CloneConfiguration(baseline)
	command, _ := base["command"].(string)
	delete(base, "command")
	return ParameterExecution{ProgramID: program, WorkDir: dir, Command: command,
		Baseline: base, Configuration: CloneConfiguration(writes)}
}

func FreezeParameters(id string, c FrozenContract, scopes map[string]string, execution ParameterExecution) CandidatePayload {
	execution.CandidateID = id
	execution.Change = execution.Change.Clone()
	execution.Configuration = CloneConfiguration(execution.Configuration)
	execution.Baseline = CloneConfiguration(execution.Baseline)
	facts := AdmissionFacts{Kind: ChangeParameter, Level: LevelL1, Targets: ConfigWrites(execution.Configuration)}
	for _, target := range facts.Targets {
		facts.TouchedScopes = append(facts.TouchedScopes, scopes[target.Value])
	}
	facts.TouchedScopes = normalizeStringSet(facts.TouchedScopes)
	return CandidatePayload{ID: id, Execution: execution, Request: AdmissionRequest{
		Contract: c.Clone(), Facts: facts, Binding: BindPayload(c, facts, execution), Stage: StagePrescreen,
	}}
}

// Candidate IDs include an unambiguous program namespace even for a rejected
// branch, which never acquires a candidate row.
func CandidateSuffix(program string) string {
	digest := sha256.Sum256([]byte(program))
	return "-" + hex.EncodeToString(digest[:16])
}

func AdmissionCandidateID(program string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return "cand-" + hex.EncodeToString(b[:]) + CandidateSuffix(program)
}

type GateRequest struct {
	AdmissionRequest
	FormID      string
	CandidateID string
}

func BranchRequest(c FrozenContract, kind ChangeKind, form, id string) GateRequest {
	return GateRequest{AdmissionRequest: AdmissionRequest{
		Stage: StageBranch, Contract: c, Facts: AdmissionFacts{Kind: kind, Level: kind.MinLevel()},
	}, FormID: form, CandidateID: id}
}

type AdmissionRejection struct {
	Stage        string           `json:"stage"`
	CandidateID  string           `json:"candidate_id"`
	RoleID       string           `json:"role_id"`
	FormID       string           `json:"form_id"`
	Verdict      AdmissionVerdict `json:"verdict"`
	Code         string           `json:"code"`
	Reason       string           `json:"reason"`
	CounterValue int64            `json:"counter_value"`
}

func (r *AdmissionRejection) Error() string { return fmt.Sprintf("%s: %s", r.Code, r.Reason) }

func (r *AdmissionRejection) SkipCause() SkipCause { return SkipCauseAdmissionDenied }

type AdmissionSink func(AdmissionRejection) error

// AdmissionMonitor belongs to one execution or paired observation. Counters
// count actual candidate operations; baseline measurements never touch them.
type AdmissionMonitor struct {
	Propose, Register, Apply, Model, Resolve, Attempt, Worktree, Patch atomic.Int64
	Sink                                                               AdmissionSink
}

func (m *AdmissionMonitor) Count(form string) int64 {
	switch form {
	case "F1":
		return m.Propose.Load() + m.Register.Load() + m.Apply.Load()
	case "F2":
		return m.Model.Load()
	case "F3":
		return m.Resolve.Load()
	case "F4":
		return m.Attempt.Load()
	case "F5":
		return m.Worktree.Load() + m.Patch.Load()
	}
	return 0
}

func (m *AdmissionMonitor) Check(role string, req GateRequest) *AdmissionRejection {
	a := AdmitCandidate(req.AdmissionRequest)
	if a.Verdict == VerdictPass {
		return nil
	}
	return m.reject(role, req, a.Verdict, a.Code, a.Reason)
}

// RejectBinding records a wire-policy violation in the same event stream as
// the terminal admission gate so remote callers retain the refusal.
func (m *AdmissionMonitor) RejectBinding(role string, req GateRequest, reason string) *AdmissionRejection {
	return m.reject(role, req, VerdictRejected, CodeBindingMismatch, reason)
}

func (m *AdmissionMonitor) reject(role string, req GateRequest, verdict AdmissionVerdict, code, reason string) *AdmissionRejection {
	stages := map[AdmissionStage]string{StageBranch: "G1", StagePrescreen: "G2", StageExecution: "G3"}
	rej := &AdmissionRejection{Stage: stages[req.Stage], CandidateID: req.CandidateID,
		RoleID: role, FormID: req.FormID, Verdict: verdict, Code: code, Reason: reason,
		CounterValue: m.Count(req.FormID)}
	if m.Sink != nil {
		if err := m.Sink(*rej); err != nil {
			rej.Reason += fmt.Sprintf(" (admission event persistence failed: %v)", err)
		}
	}
	return rej
}

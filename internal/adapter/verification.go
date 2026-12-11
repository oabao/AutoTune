package adapter

import (
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// VerificationContract describes one immutable revision. Method v1 includes
// its alpha, resampling count and zero-variance rule in its protocol identity.
type VerificationContract struct {
	ID            string             `json:"id"`
	Version       int                `json:"version"`
	Level         EvolutionLevel     `json:"level"`
	Changes       []ChangeKind       `json:"changes"`
	Targets       []TargetKind       `json:"targets"`
	Evidence      string             `json:"evidence"`
	Correctness   string             `json:"correctness"`
	Method        string             `json:"method"`
	MinRounds     int                `json:"min_rounds"`
	MetricEffects map[string]float64 `json:"metric_effects,omitempty"`
}

const (
	VerificationMethodV1        = "bootstrap-welch.v1"
	VerificationAlphaV1         = 0.05
	VerificationResamplesV1     = 10000
	VerificationMinRoundsV1     = 3
	VerificationDefaultEffectV1 = 0.05
)

// The release catalogue produces the five layer definitions. There is no
// candidate-side registry. Higher-level definitions can be frozen before a
// matching executor exists.
func builtinVerification(level EvolutionLevel) VerificationContract {
	v := VerificationContract{Version: 1, Level: level, Method: VerificationMethodV1,
		MinRounds: VerificationMinRoundsV1, Correctness: "benchmark"}
	switch level {
	case LevelL1:
		v.ID, v.Evidence = "verification.l1.default", "parameter-benchmark"
		v.Changes, v.Targets = []ChangeKind{ChangeParameter, ChangeConfig, ChangeRuntime}, []TargetKind{TargetParam}
	case LevelL2:
		v.ID, v.Evidence, v.Correctness = "verification.l2.source", "local-source-benchmark", "source-tests+benchmark"
		v.Changes, v.Targets = []ChangeKind{ChangeSource}, []TargetKind{TargetPath}
	case LevelL3:
		v.ID, v.Evidence, v.Correctness = "verification.l3.method", "method-experiment", "method-equivalence+benchmark"
		v.Changes, v.Targets = []ChangeKind{ChangeSource, ChangeArtifact}, []TargetKind{TargetPath}
	case LevelL4:
		v.ID, v.Evidence, v.Correctness = "verification.l4.topology", "multi-component-experiment", "topology-e2e+benchmark"
		v.Changes, v.Targets = []ChangeKind{ChangeConfig, ChangeSource}, []TargetKind{TargetTopology}
	case LevelL5:
		v.ID, v.Evidence, v.Correctness = "verification.l5.modules", "cross-module-experiment", "cross-module-invariants+benchmark"
		v.Changes, v.Targets = []ChangeKind{ChangeSource}, []TargetKind{TargetModule}
	}
	return v
}

func (v VerificationContract) Digest() string { return payloadDigest(v) }

func (v VerificationContract) clone() VerificationContract {
	v.Changes = slices.Clone(v.Changes)
	v.Targets = slices.Clone(v.Targets)
	v.MetricEffects = maps.Clone(v.MetricEffects)
	return v
}

func validateEffects(effects map[string]float64) error {
	for name, n := range effects {
		if strings.TrimSpace(name) == "" || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return fmt.Errorf("invalid metric_effects[%q]=%g", name, n)
		}
	}
	return nil
}

func (v VerificationContract) Validate() error {
	base := builtinVerification(v.Level)
	if base.ID == "" || strings.TrimSpace(v.ID) == "" || v.ID != strings.TrimSpace(v.ID) || v.Version < 1 {
		return fmt.Errorf("invalid verification identity %q v%d level %q", v.ID, v.Version, v.Level)
	}
	if v.Evidence != base.Evidence || v.Correctness != base.Correctness || v.Method != VerificationMethodV1 || v.MinRounds < VerificationMinRoundsV1 {
		return fmt.Errorf("unsupported verification policy for %s: evidence=%q correctness=%q method=%q min_rounds=%d",
			v.Level, v.Evidence, v.Correctness, v.Method, v.MinRounds)
	}
	if len(v.Changes) == 0 || len(v.Targets) == 0 {
		return fmt.Errorf("empty verification change or target set")
	}
	for _, kind := range v.Changes {
		if !slices.Contains(base.Changes, kind) {
			return fmt.Errorf("%s does not support change %s", v.Level, kind)
		}
	}
	for _, target := range v.Targets {
		if !slices.Contains(base.Targets, target) {
			return fmt.Errorf("%s does not support target %s", v.Level, target)
		}
	}
	return validateEffects(v.MetricEffects)
}

// ApprovedVerification is written through the approval endpoint in the same
// registry CAS as the level binding. ApprovedHash is the digest seen by the human.
type ApprovedVerification struct {
	Definition   VerificationContract `json:"definition"`
	ApprovedBy   string               `json:"approved_by"`
	ApprovedHash string               `json:"approved_hash"`
}

func reservedVerificationID(id string) bool {
	for _, level := range []EvolutionLevel{LevelL1, LevelL2, LevelL3, LevelL4, LevelL5} {
		if id == builtinVerification(level).ID {
			return true
		}
	}
	return false
}

func (c EvolutionContract) ResolveVerification(level EvolutionLevel) (VerificationContract, error) {
	id := c.VerificationByLevel[string(level)]
	base := builtinVerification(level)
	if !c.Declared && level == LevelL1 {
		id = base.ID
	}
	if id != "" && id == base.ID {
		return base, nil
	}
	if rec, ok := c.ApprovedVerification[id]; ok && !reservedVerificationID(id) {
		v := rec.Definition
		if v.ID != id || v.Level != level || strings.TrimSpace(rec.ApprovedBy) == "" || rec.ApprovedHash == "" || rec.ApprovedHash != v.Digest() {
			return VerificationContract{}, fmt.Errorf("invalid approval or level for verification %q at %s", id, level)
		}
		if err := v.Validate(); err != nil {
			return VerificationContract{}, err
		}
		return v.clone(), nil
	}
	return VerificationContract{}, fmt.Errorf("VerificationByLevel[%q]: unknown or mismatched verification contract %q", level, id)
}

// FrozenVerification is task data, also shipped in JobSpec and checkpoint.
// EvaluatorID binds the ordered goal and original metric declarations.
type FrozenVerification struct {
	Build         *BuildSpec                      `json:"build,omitempty"`
	Layers        map[string]VerificationContract `json:"layers"`
	EvaluatorID   string                          `json:"evaluator_id"`
	MetricEffects map[string]float64              `json:"metric_effects,omitempty"`
}

func (s *FrozenVerification) clone() *FrozenVerification {
	if s == nil {
		return nil
	}
	out := *s
	out.Build = CloneBuildSpec(s.Build)
	out.MetricEffects = maps.Clone(s.MetricEffects)
	out.Layers = maps.Clone(s.Layers)
	for level, v := range out.Layers {
		out.Layers[level] = v.clone()
	}
	return &out
}

func FreezeVerification(body EvolutionContract, evaluatorID string, effects map[string]float64, build *BuildSpec) (FrozenContract, error) {
	f := FreezeContract(body)
	if err := ValidateDeclaration(f.Body); err != nil {
		return FrozenContract{}, err
	}
	s := &FrozenVerification{Build: CloneBuildSpec(build), Layers: make(map[string]VerificationContract), EvaluatorID: evaluatorID, MetricEffects: maps.Clone(effects)}
	levels := f.Body.VerificationByLevel
	if !f.Declared() {
		levels = map[string]string{"L1": builtinVerification(LevelL1).ID}
	}
	for level := range levels {
		v, err := f.Body.ResolveVerification(EvolutionLevel(level))
		if err != nil {
			return FrozenContract{}, err
		}
		s.Layers[level] = v
	}
	f.Verification = s
	f.VerificationHash = f.verificationDigest()
	if err := f.CheckVerification(); err != nil {
		return FrozenContract{}, err
	}
	return f, nil
}

func (f FrozenContract) verificationDigest() string {
	return payloadDigest(struct {
		ProgramHash string
		Policy      *FrozenVerification
	}{f.Hash, f.Verification})
}

func (f FrozenContract) CheckVerification() error {
	if f.Verification == nil && f.VerificationHash == "" {
		return nil // P2/P3 task or historical JobSpec
	}
	s := f.Verification
	if s == nil || f.VerificationHash == "" || f.verificationDigest() != f.VerificationHash ||
		f.Hash != ContractHash(f.Body) || f.Version != f.Body.Version || (f.Body.Hash != "" && f.Body.Hash != f.Hash) {
		return fmt.Errorf("verification snapshot differs from frozen hash")
	}
	if b, err := hex.DecodeString(s.EvaluatorID); err != nil || len(b) != 32 || s.EvaluatorID != hex.EncodeToString(b) {
		return fmt.Errorf("invalid frozen evaluator_id")
	}
	if err := validateEffects(s.MetricEffects); err != nil {
		return err
	}
	levels := f.Body.VerificationByLevel
	if !f.Declared() {
		levels = map[string]string{"L1": builtinVerification(LevelL1).ID}
	}
	if len(s.Layers) != len(levels) || len(levels) == 0 {
		return fmt.Errorf("verification snapshot covers %d of %d levels", len(s.Layers), len(levels))
	}
	for level, id := range levels {
		v := s.Layers[level]
		if v.ID != id || string(v.Level) != level {
			return fmt.Errorf("verification snapshot missing %s at %s", id, level)
		}
		reviewed, err := f.Body.ResolveVerification(v.Level)
		if err != nil {
			return err
		}
		if reviewed.Digest() != v.Digest() {
			return fmt.Errorf("verification %s differs from approved definition", id)
		}
	}
	return nil
}

// VerificationFor takes the actual classified level. Nil is confined to
// historical snapshots and cannot be selected through a candidate field.
func (f FrozenContract) VerificationFor(level EvolutionLevel) (*VerificationContract, error) {
	if err := f.CheckVerification(); err != nil || f.Verification == nil {
		return nil, err
	}
	v, ok := f.Verification.Layers[string(level)]
	if !ok {
		return nil, fmt.Errorf("no frozen verification for %s", level)
	}
	out := v.clone()
	return &out, nil
}

func (v VerificationContract) CheckFacts(facts AdmissionFacts) error {
	if facts.Level != v.Level {
		return fmt.Errorf("verification %s level %s differs from candidate %s", v.ID, v.Level, facts.Level)
	}
	if !slices.Contains(v.Changes, facts.Kind) {
		return fmt.Errorf("verification %s rejects change %s", v.ID, facts.Kind)
	}
	for _, t := range facts.Targets {
		if !slices.Contains(v.Targets, t.Kind) {
			return fmt.Errorf("verification %s rejects target %s", v.ID, t.Kind)
		}
	}
	switch v.Evidence {
	case "parameter-benchmark", "local-source-benchmark":
		return nil
	default:
		return fmt.Errorf("verification %s requires %s evidence; no execution producer", v.ID, v.Evidence)
	}
}

// RegisterApprovedVerification installs a record on a private program copy.
// The control plane authorizes the actor before passing the approval here.
func (c *EvolutionContract) RegisterApprovedVerification(rec ApprovedVerification) error {
	v := rec.Definition
	if reservedVerificationID(v.ID) {
		return fmt.Errorf("verification ID %q is reserved by the platform", v.ID)
	}
	if _, exists := c.ApprovedVerification[v.ID]; exists {
		return fmt.Errorf("verification ID %q is already registered", v.ID)
	}
	if err := v.Validate(); err != nil {
		return err
	}
	if rec.ApprovedHash == "" || rec.ApprovedHash != v.Digest() || strings.TrimSpace(rec.ApprovedBy) == "" {
		return fmt.Errorf("verification %q lacks matching approval", v.ID)
	}
	if !c.Declared || c.VerificationByLevel[string(v.Level)] == "" {
		return fmt.Errorf("program has no declared %s verification", v.Level)
	}
	if c.ApprovedVerification == nil {
		c.ApprovedVerification = make(map[string]ApprovedVerification)
	}
	rec.Definition = v.clone()
	c.ApprovedVerification[v.ID] = rec
	c.VerificationByLevel[string(v.Level)] = v.ID
	c.Hash = ContractHash(*c)
	return nil
}

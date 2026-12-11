package adapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func candidateForProtocol(t *testing.T) CandidatePayload {
	t.Helper()
	frozen := FreezeContract(ConservativeDefaultContract())
	scopes := ParameterScopes([]ParameterSchema{{Name: "width", Scope: "runtime"}, {Name: "depth", Scope: "env"}})
	input := ParameterInputs("program", "", nil, map[string]interface{}{"width": 2, "depth": 1})
	p := FreezeParameters("candidate", frozen, scopes, input)
	if got := AdmitCandidate(p.Request); got.Verdict != VerdictPass {
		t.Fatal(got)
	}
	if err := p.BindCandidateChange(strings.Repeat("a", 64), &Manifest{Dependencies: []string{"second", "first"}}); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCandidateChangeBindings(t *testing.T) {
	p := candidateForProtocol(t)
	for _, tc := range []struct {
		field   string
		missing func(*CandidateChange)
		invalid func(*CandidateChange)
	}{
		{"contract_version", func(c *CandidateChange) { c.ContractVersion = nil }, func(c *CandidateChange) { (*c.ContractVersion)++ }},
		{"contract_hash", func(c *CandidateChange) { c.ContractHash = "" }, func(c *CandidateChange) { c.ContractHash = strings.Repeat("b", 64) }},
		{"evaluator_config_id", func(c *CandidateChange) { c.EvaluatorConfigID = "" }, func(c *CandidateChange) { c.EvaluatorConfigID = strings.Repeat("z", 64) }},
		{"rollback_protocol_version", func(c *CandidateChange) { c.RollbackProtocolVersion = 0 }, func(c *CandidateChange) { c.RollbackProtocolVersion++ }},
		{"level", func(c *CandidateChange) { c.Level = "" }, func(c *CandidateChange) { c.Level = LevelL2 }},
		{"scopes", func(c *CandidateChange) { c.Scopes = nil }, func(c *CandidateChange) { c.Scopes = []string{"env"} }},
		{"target_program_ids", func(c *CandidateChange) { c.TargetProgramIDs = nil }, func(c *CandidateChange) { c.TargetProgramIDs = []string{"other"} }},
		{"dependency_prerequisites", func(c *CandidateChange) { c.DependencyPrerequisites = nil }, func(c *CandidateChange) { c.DependencyPrerequisites = []string{" "} }},
	} {
		t.Run(tc.field, func(t *testing.T) {
			for name, mutate := range map[string]func(*CandidateChange){"missing": tc.missing, "invalid": tc.invalid} {
				t.Run(name, func(t *testing.T) {
					change := p.Execution.Change.Clone()
					mutate(change)
					err := change.Validate(p.Request.Contract, p.Request.Facts, p.Execution.ProgramID)
					if err == nil || !strings.Contains(err.Error(), tc.field) {
						t.Fatalf("want %s error, got %v", tc.field, err)
					}
				})
			}
		})
	}
}

func TestCandidateChangeFingerprint(t *testing.T) {
	p := candidateForProtocol(t)
	base := p.Execution.Change
	data, err := CanonicalJSON(base)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:])
	if got := base.Fingerprint(); got != want {
		t.Fatalf("fingerprint %q, want SHA-256 of %s", got, data)
	}
	shuffled := base.Clone()
	shuffled.Scopes = []string{"runtime", "env", "runtime"}
	shuffled.DependencyPrerequisites = []string{"second", "second", "first"}
	shuffled.TargetProgramIDs = []string{"program", "program"}
	if got := shuffled.Fingerprint(); got != want {
		t.Fatalf("set order or multiplicity changed fingerprint: %s", got)
	}
	for name, mutate := range map[string]func(*CandidateChange){
		"contract_version":          func(c *CandidateChange) { (*c.ContractVersion)++ },
		"contract_hash":             func(c *CandidateChange) { c.ContractHash = strings.Repeat("b", 64) },
		"evaluator_config_id":       func(c *CandidateChange) { c.EvaluatorConfigID = strings.Repeat("c", 64) },
		"rollback_protocol_version": func(c *CandidateChange) { c.RollbackProtocolVersion++ },
		"level":                     func(c *CandidateChange) { c.Level = LevelL2 },
		"scopes":                    func(c *CandidateChange) { c.Scopes = []string{"env"} },
		"target_program_ids":        func(c *CandidateChange) { c.TargetProgramIDs[0] = "next" },
		"dependency_prerequisites":  func(c *CandidateChange) { c.DependencyPrerequisites = []string{} },
	} {
		t.Run(name, func(t *testing.T) {
			other := base.Clone()
			mutate(other)
			if got := other.Fingerprint(); got == "" || got == want {
				t.Fatalf("%s changed, fingerprint %q", name, got)
			}
		})
	}
}

func TestCandidateChangeSnapshots(t *testing.T) {
	p := candidateForProtocol(t)
	manifest := &Manifest{Dependencies: []string{"db"}}
	c, err := NewCandidateChange(p.Request.Contract, p.Request.Facts, p.Execution.ProgramID, p.Execution.Change.EvaluatorConfigID, manifest)
	if err != nil {
		t.Fatal(err)
	}
	data, err := CanonicalJSON(c)
	if err != nil {
		t.Fatal(err)
	}
	var decoded CandidateChange
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := decoded.Validate(p.Request.Contract, p.Request.Facts, p.Execution.ProgramID); err != nil {
		t.Fatal(err)
	}
	again, err := CanonicalJSON(decoded)
	if err != nil || !bytes.Equal(data, again) {
		t.Fatalf("round trip %s -> %s: %v", data, again, err)
	}
	clone := c.Clone()
	*clone.ContractVersion = 9
	clone.Scopes[0], clone.TargetProgramIDs[0], clone.DependencyPrerequisites[0] = "build", "other", "queue"
	manifest.Dependencies[0], p.Request.Facts.TouchedScopes[0] = "storage", "dynamic"
	if after, err := CanonicalJSON(c); err != nil || !bytes.Equal(data, after) {
		t.Fatalf("input/clone aliased original: %s -> %s: %v", data, after, err)
	}
	if err := c.CheckDependencies(manifest); err == nil {
		t.Fatal("changed dependency declaration accepted")
	}
}

func TestCandidateChangeExplicitEmptyDependencies(t *testing.T) {
	p := candidateForProtocol(t)
	makeChange := func(m *Manifest) (*CandidateChange, error) {
		return NewCandidateChange(p.Request.Contract, p.Request.Facts, p.Execution.ProgramID, p.Execution.Change.EvaluatorConfigID, m)
	}
	if _, err := makeChange(nil); err == nil {
		t.Fatal("missing manifest accepted")
	}
	c, err := makeChange(&Manifest{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := CanonicalJSON(c)
	if err != nil || !bytes.Contains(data, []byte(`"dependency_prerequisites":[]`)) || !bytes.Contains(data, []byte(`"contract_version":0`)) {
		t.Fatalf("explicit empty declaration and version zero lost: %s, %v", data, err)
	}
}

func TestCandidateChangeFieldConsumers(t *testing.T) {
	names := []string{"VerificationHash", "ContractVersion", "ContractHash", "EvaluatorConfigID", "RollbackProtocolVersion", "Level", "Scopes", "TargetProgramIDs", "DependencyPrerequisites"}
	typ := reflect.TypeOf(CandidateChange{})
	b, err := os.ReadFile("candidate_change.go")
	if err != nil {
		t.Fatal(err)
	}
	if typ.NumField() != len(names) {
		t.Fatalf("review producers and consumers for %d fields; expected %d", typ.NumField(), len(names))
	}
	lines := strings.Split(string(b), "\n")
	for _, name := range names {
		field, ok := typ.FieldByName(name)
		if !ok || field.Tag.Get("json") == "" || !slices.ContainsFunc(lines, func(line string) bool {
			return strings.HasPrefix(line, "// "+name+" → 消费点：") && strings.TrimSpace(strings.TrimPrefix(line, "// "+name+" → 消费点：")) != ""
		}) {
			t.Errorf("%s missing field, JSON tag, or consumer", name)
		}
	}
}

func TestCandidateChangeValidatesSources(t *testing.T) {
	p := candidateForProtocol(t)
	for _, tc := range []struct {
		name  string
		field string
		edit  func(*CandidateChange, *FrozenContract, *AdmissionFacts, *string)
	}{
		{"negative_version", "contract_version", func(c *CandidateChange, f *FrozenContract, _ *AdmissionFacts, _ *string) {
			*c.ContractVersion, f.Version, f.Body.Version = -1, -1, -1
		}},
		{"body_version", "contract_version", func(_ *CandidateChange, f *FrozenContract, _ *AdmissionFacts, _ *string) {
			f.Body.Version++
		}},
		{"stale_hash", "contract_hash", func(_ *CandidateChange, f *FrozenContract, _ *AdmissionFacts, _ *string) {
			f.Body.MaxLevel = LevelL2
		}},
		{"explicit_body_hash", "contract_hash", func(_ *CandidateChange, f *FrozenContract, _ *AdmissionFacts, _ *string) {
			f.Body.Hash = "wrong"
		}},
		{"level_vocabulary", "level", func(c *CandidateChange, _ *FrozenContract, f *AdmissionFacts, _ *string) {
			c.Level, f.Level = "L6", "L6"
		}},
		{"scope_vocabulary", "scopes", func(c *CandidateChange, _ *FrozenContract, f *AdmissionFacts, _ *string) {
			c.Scopes, f.TouchedScopes = []string{"unknown"}, []string{"unknown"}
		}},
		{"two_targets", "target_program_ids", func(c *CandidateChange, _ *FrozenContract, _ *AdmissionFacts, _ *string) {
			c.TargetProgramIDs = append(c.TargetProgramIDs, "another")
		}},
		{"empty_target", "target_program_ids", func(c *CandidateChange, _ *FrozenContract, _ *AdmissionFacts, program *string) {
			*program, c.TargetProgramIDs[0] = "", ""
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, frozen, facts := p.Execution.Change.Clone(), p.Request.Contract.Clone(), p.Request.Facts.Clone()
			program := p.Execution.ProgramID
			tc.edit(c, &frozen, &facts, &program)
			if err := c.Validate(frozen, facts, program); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("want %s error, got %v", tc.field, err)
			}
		})
	}
}

func TestCandidateChangeDoesNotResealDamagedPayload(t *testing.T) {
	p := FreezeParameters("candidate", TaskContract(nil), map[string]string{"width": "env"},
		ParameterInputs("program", "", nil, map[string]interface{}{"width": 2}))
	oldHash := p.Request.Binding.PayloadHash
	p.Execution.Configuration["width"] = 3
	if err := p.BindCandidateChange(strings.Repeat("a", 64), &Manifest{}); err == nil || p.Execution.Change != nil || p.Request.Binding.PayloadHash != oldHash {
		t.Fatalf("changed execution was rebound: %+v err=%v", p, err)
	}
}

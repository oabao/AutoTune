package adapter

import (
	"strings"
	"testing"
)

func TestVerificationLayers(t *testing.T) {
	for _, level := range []EvolutionLevel{LevelL1, LevelL2, LevelL3, LevelL4, LevelL5} {
		t.Run(string(level), func(t *testing.T) {
			def := builtinVerification(level)
			c := testContract()
			c.MaxLevel = level
			c.VerificationByLevel[string(level)] = def.ID
			got, err := c.ResolveVerification(level)
			if err != nil || got.Level != level || got.Digest() != def.Digest() {
				t.Fatalf("resolve %s: %+v, %v", level, got, err)
			}
		})
	}
	for name, change := range map[string]func(*EvolutionContract){
		"unknown":     func(c *EvolutionContract) { c.VerificationByLevel["L1"] = "unknown" },
		"empty":       func(c *EvolutionContract) { c.VerificationByLevel["L1"] = "" },
		"missing_max": func(c *EvolutionContract) { delete(c.VerificationByLevel, "L2") },
		"wrong_level": func(c *EvolutionContract) { c.VerificationByLevel["L1"] = c.VerificationByLevel["L2"] },
	} {
		t.Run(name, func(t *testing.T) {
			c := testContract()
			change(&c)
			if err := ValidateDeclaration(c); err == nil {
				t.Fatal("invalid declaration accepted")
			}
			if got := AdmitCandidate(BranchRequest(frozen(c), ChangeParameter, "F1", "id").AdmissionRequest); got.Code != CodeDeclarationInvalid {
				t.Fatalf("admission: %+v", got)
			}
		})
	}
}

func TestVerificationSnapshotIsolation(t *testing.T) {
	c := testContract()
	effects := map[string]float64{"cost": .12}
	f, err := FreezeVerification(c, strings.Repeat("a", 64), effects, &BuildSpec{TestCommand: "check"})
	if err != nil {
		t.Fatal(err)
	}
	effects["cost"] = .9
	delete(c.VerificationByLevel, "L1")
	for name, corrupt := range map[string]func(*FrozenContract){
		"correctness_command": func(s *FrozenContract) { s.Verification.Build.TestCommand = "" },
		"definition": func(s *FrozenContract) {
			v := s.Verification.Layers["L1"]
			v.MinRounds++
			s.Verification.Layers["L1"] = v
		},
		"metric_threshold": func(s *FrozenContract) { s.Verification.MetricEffects["cost"]++ },
		"goal":             func(s *FrozenContract) { s.Verification.EvaluatorID = strings.Repeat("b", 64) },
		"delete_snapshot":  func(s *FrozenContract) { s.Verification = nil },
		"delete_anchor":    func(s *FrozenContract) { s.VerificationHash = "" },
	} {
		t.Run(name, func(t *testing.T) {
			copy := f.Clone()
			corrupt(&copy)
			if err := copy.CheckVerification(); err == nil {
				t.Fatal("modified snapshot accepted")
			}
			if err := f.CheckVerification(); err != nil || f.Verification.MetricEffects["cost"] != .12 {
				t.Fatalf("original changed: %v", err)
			}
		})
	}
	t.Run("extra_layer", func(t *testing.T) {
		copy := f.Clone()
		copy.Verification.Layers["L3"] = builtinVerification(LevelL3)
		copy.VerificationHash = copy.verificationDigest()
		if err := copy.CheckVerification(); err == nil {
			t.Fatal("extra frozen layer accepted")
		}
	})

}

func TestVerificationScopeAndHigherLayerEvidence(t *testing.T) {
	for _, level := range []EvolutionLevel{LevelL1, LevelL2, LevelL3, LevelL4, LevelL5} {
		v := builtinVerification(level)
		facts := AdmissionFacts{Level: level, Kind: v.Changes[0], Targets: []ForbiddenTarget{{Kind: v.Targets[0], Value: "object"}}}
		t.Run(string(level), func(t *testing.T) {
			err := v.CheckFacts(facts)
			if level.Rank() > LevelL2.Rank() {
				if err == nil || !strings.Contains(err.Error(), v.Evidence) {
					t.Fatalf("missing dedicated evidence accepted: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
	v := builtinVerification(LevelL1)
	for name, facts := range map[string]AdmissionFacts{
		"wrong_kind":   {Level: LevelL1, Kind: ChangeSource, Targets: []ForbiddenTarget{{Kind: TargetParam, Value: "width"}}},
		"extra_target": {Level: LevelL1, Kind: ChangeParameter, Targets: []ForbiddenTarget{{Kind: TargetParam, Value: "width"}, {Kind: TargetPath, Value: "test"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := v.CheckFacts(facts); err == nil {
				t.Fatal("out-of-scope change accepted")
			}
		})
	}
}

func TestApprovedVerificationValidation(t *testing.T) {
	for name, edit := range map[string]func(*VerificationContract){
		"unsupported_method": func(v *VerificationContract) { v.Method = "candidate-statistics" },
		"no_correctness":     func(v *VerificationContract) { v.Correctness = "" },
		"no_evidence":        func(v *VerificationContract) { v.Evidence = "" },
		"zero_rounds":        func(v *VerificationContract) { v.MinRounds = 0 },
		"negative_effect":    func(v *VerificationContract) { v.MetricEffects = map[string]float64{"size": -1} },
		"reserved_id":        func(v *VerificationContract) { v.ID = builtinVerification(LevelL2).ID },
	} {
		t.Run(name, func(t *testing.T) {
			c := testContract()
			v := builtinVerification(LevelL1)
			v.ID = "reviewed"
			edit(&v)
			if err := c.RegisterApprovedVerification(ApprovedVerification{v, "reviewer", v.Digest()}); err == nil {
				t.Fatal("registered invalid policy")
			}
		})
	}
}

func TestVerificationBuildRulesDetached(t *testing.T) {
	build := &BuildSpec{Checks: []CorrectnessCheck{{Rules: []InvariantRule{{Operator: "=="}}}}}
	task, err := FreezeVerification(testContract(), strings.Repeat("a", 64), nil, build)
	if err != nil {
		t.Fatal(err)
	}
	build.Checks[0].Rules[0].Operator = "<"
	claim := task.Clone()
	claim.Verification.Build.Checks[0].Rules[0].Operator = ">"
	if err := task.CheckVerification(); err != nil || task.Verification.Build.Checks[0].Rules[0].Operator != "==" {
		t.Fatalf("aliased correctness standard: %v", err)
	}
}

func TestVerificationApprovalRecordIntegrity(t *testing.T) {
	for _, name := range []string{"missing_approver", "missing_hash", "different_hash"} {
		t.Run(name, func(t *testing.T) {
			c := testContract()
			v := builtinVerification(LevelL1)
			v.ID = "reviewed.v1"
			rec := ApprovedVerification{Definition: v, ApprovedBy: "reviewer", ApprovedHash: v.Digest()}
			switch name {
			case "missing_approver":
				rec.ApprovedBy = ""
			case "missing_hash":
				rec.ApprovedHash = ""
			case "different_hash":
				rec.Definition.MinRounds++
			}
			if err := c.RegisterApprovedVerification(rec); err == nil {
				t.Fatal("accepted incomplete or stale review")
			}
			// A damaged persisted record must also be rejected on the read path.
			c.ApprovedVerification = map[string]ApprovedVerification{v.ID: rec}
			c.VerificationByLevel["L1"] = v.ID
			if _, err := c.ResolveVerification(LevelL1); err == nil {
				t.Fatal("resolved unreviewed definition")
			}
		})
	}
}

func TestFrozenDefinitionFieldsAreReviewed(t *testing.T) {
	task, err := FreezeVerification(testContract(), strings.Repeat("a", 64), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	edits := map[string]func(*VerificationContract){
		"id":             func(v *VerificationContract) { v.ID += ".changed" },
		"version":        func(v *VerificationContract) { v.Version++ },
		"level":          func(v *VerificationContract) { v.Level = LevelL2 },
		"changes":        func(v *VerificationContract) { v.Changes = []ChangeKind{ChangeConfig} },
		"targets":        func(v *VerificationContract) { v.Targets = nil },
		"evidence":       func(v *VerificationContract) { v.Evidence = "" },
		"correctness":    func(v *VerificationContract) { v.Correctness = "" },
		"method":         func(v *VerificationContract) { v.Method = "other" },
		"min_rounds":     func(v *VerificationContract) { v.MinRounds++ },
		"metric_effects": func(v *VerificationContract) { v.MetricEffects = map[string]float64{"size": .20} },
	}
	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			changed := task.Clone()
			v := changed.Verification.Layers["L1"]
			edit(&v)
			changed.Verification.Layers["L1"] = v
			if changed.verificationDigest() == task.VerificationHash {
				t.Fatal("changed field omitted from task digest")
			}
			// Isolate the comparison against the reviewed definition, even if
			// the snapshot itself has been given a consistent outer digest.
			changed.VerificationHash = changed.verificationDigest()
			if err := changed.CheckVerification(); err == nil {
				t.Fatal("unreviewed layer body accepted")
			}
		})
	}
}

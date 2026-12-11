package knowledge

import (
	"math"
	"testing"
)

func measuredOutcome() ExperimentOutcome {
	ctx := PriorContext{ProgramID: "target", Language: "lang", Domain: "batch", Runtime: "local", Version: "1.20", Parameters: []string{"limit"}}
	return ExperimentOutcome{
		TaskID: "task", ExperimentID: "experiment", CandidateID: "candidate", Classification: "PARETO_OPTIMAL",
		Context: ctx, ArtifactIDs: []string{"measurement"}, Correctness: true,
		Config: map[string]interface{}{"limit": 2}, Metrics: map[string]float64{"cost": 7},
		Baseline: map[string]float64{"cost": 10},
	}
}

func measuredPrior() (*Knowledge, PriorContext) {
	outcome := measuredOutcome()
	return ExtractKnowledge(outcome)[0], outcome.Context
}

func TestPriorQuery(t *testing.T) {
	// The starting record always comes from extraction. Each subtest damages
	// only one input (including combinations that require corrupt/old storage).
	check := func(t *testing.T, change func(*Knowledge, *PriorContext), want bool) {
		t.Helper()
		k, ctx := measuredPrior()
		change(k, &ctx)
		s := NewStore()
		if k.Validate() == nil && k.Status != "" {
			if err := s.Create(k); err != nil {
				t.Fatal(err)
			}
		} else {
			// The writer rejects corrupt rows. Model the snapshot Hydrate would load.
			s.items[k.ID] = knowledgeFromModel(*knowledgeToModel(k))
		}
		if got := s.VerifiedPriors(ctx); (len(got) == 1) != want {
			t.Fatalf("returned %d records for %+v, record %+v", len(got), ctx, k)
		}
	}
	t.Run("complete", func(t *testing.T) {
		k, ctx := measuredPrior()
		s := NewStore()
		if err := s.Create(k); err != nil {
			t.Fatal(err)
		}
		got := s.VerifiedPriors(ctx)
		if len(got) != 1 || got[0].ExpectedDelta["cost"] != -3 {
			t.Fatalf("priors %v", got)
		}
		if err := s.Deprecate(k.ID); err != nil {
			t.Fatal(err)
		}
		if len(s.VerifiedPriors(ctx)) != 0 || s.Count() != 1 {
			t.Fatal("deprecation must preserve only history")
		}
	})
	// Named leaves independently exercise each predicate. Remove just that
	// comparison and the corresponding rejected record becomes visible.
	cases := map[string]func(*Knowledge, *PriorContext){
		"blank_claim":                   func(k *Knowledge, _ *PriorContext) { k.Description = " " },
		"missing_scope":                 func(k *Knowledge, _ *PriorContext) { k.Scope = Scope{} },
		"blank_hypothesis":              func(k *Knowledge, _ *PriorContext) { k.Hypothesis = " " },
		"missing_effect":                func(k *Knowledge, _ *PriorContext) { k.ExpectedDelta = nil },
		"invalid_metric":                func(k *Knowledge, _ *PriorContext) { k.ExpectedDelta = map[string]float64{" ": 1} },
		"nonfinite_effect":              func(k *Knowledge, _ *PriorContext) { k.ExpectedDelta["cost"] = math.Inf(1) },
		"missing_experiment":            func(k *Knowledge, _ *PriorContext) { k.Evidence.SourceExperimentIDs = nil },
		"blank_artifact":                func(k *Knowledge, _ *PriorContext) { k.Evidence.ArtifactIDs = []string{" "} },
		"missing_validity":              func(k *Knowledge, _ *PriorContext) { k.Validity = nil },
		"missing_invalidation":          func(k *Knowledge, _ *PriorContext) { k.Validity.InvalidIfMissingParameters = nil },
		"parameter_removed":             func(_ *Knowledge, c *PriorContext) { c.Parameters = []string{"other"} },
		"unverified_overrides_verified": func(k *Knowledge, c *PriorContext) { k.Validity.UnverifiedVersions = []string{c.Version} },
		"unknown_origin":                func(k *Knowledge, _ *PriorContext) { k.Source = "" },
		"model_cannot_promote":          func(k *Knowledge, _ *PriorContext) { k.Source = SourceModelHypothesis },
		"import_cannot_promote":         func(k *Knowledge, _ *PriorContext) { k.Source = SourceAdapterImport },
		"wrong_type":                    func(k *Knowledge, _ *PriorContext) { k.Type = TypeHypothesis },
		"experimented_only":             func(k *Knowledge, _ *PriorContext) { k.Confidence.Level = K3Experimented },
		"superseded":                    func(k *Knowledge, _ *PriorContext) { k.Status = StatusSuperseded },
		"other_program":                 func(_ *Knowledge, c *PriorContext) { c.ProgramID = "another" },
		"other_language":                func(_ *Knowledge, c *PriorContext) { c.Language = "another" },
		"other_domain":                  func(_ *Knowledge, c *PriorContext) { c.Domain = "another" },
		"other_runtime":                 func(_ *Knowledge, c *PriorContext) { c.Runtime = "another" },
		"wildcard_version":              func(k *Knowledge, c *PriorContext) { k.Validity.VerifiedVersions, c.Version = []string{"*"}, "*" },
		"unknown_marker": func(k *Knowledge, c *PriorContext) {
			k.Validity.VerifiedVersions, c.Version = []string{"UNKNOWN"}, "UNKNOWN"
		},
		"version_prefix":          func(_ *Knowledge, c *PriorContext) { c.Version = "1.2" },
		"missing_status":          func(k *Knowledge, _ *PriorContext) { k.Status = "" },
		"missing_program":         func(k *Knowledge, c *PriorContext) { k.Scope.ProgramID, c.ProgramID = "", "" },
		"malformed_language_list": func(k *Knowledge, _ *PriorContext) { k.Scope.Language = append(k.Scope.Language, "") },
		"missing_parameter_among_many": func(k *Knowledge, _ *PriorContext) {
			k.Validity.InvalidIfMissingParameters = append(k.Validity.InvalidIfMissingParameters, "removed")
		},
		"unknown_version": func(_ *Knowledge, c *PriorContext) { c.Version = "" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) { check(t, change, false) })
	}
}

func TestPriorSourceCeilings(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source Source
		typ    KnowledgeType
		level  ConfidenceLevel
		ok     bool
	}{
		{"experiment", SourceExperiment, TypeValidatedPattern, K4Validated, true},
		{"single_experiment_not_generalized", SourceExperiment, TypeGeneralized, K5Generalized, false},
		{"imported_fact", SourceAdapterImport, TypeStructuredFact, K1Observed, true},
		{"imported_hypothesis", SourceAdapterImport, TypeHypothesis, K2Hypothesis, true},
		{"import_k4", SourceAdapterImport, TypeValidatedPattern, K4Validated, false},
		{"model_hypothesis", SourceModelHypothesis, TypeHypothesis, K2Hypothesis, true},
		{"model_k4", SourceModelHypothesis, TypeValidatedPattern, K4Validated, false},
		{"unknown_source", Source("unexpected"), TypeValidatedPattern, K4Validated, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, _ := measuredPrior()
			k.Source, k.Type, k.Confidence.Level = tc.source, tc.typ, tc.level
			if err := NewStore().Create(k); (err == nil) != tc.ok {
				t.Fatalf("Create = %v", err)
			}
		})
	}
}

func TestExperimentPriorRequiresMeasuredInputs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*ExperimentOutcome)
	}{
		{"correctness_failed", func(out *ExperimentOutcome) { out.Correctness = false }},
		{"no_candidate", func(out *ExperimentOutcome) { out.CandidateID = "" }},
		{"no_artifact", func(out *ExperimentOutcome) { out.ArtifactIDs = nil }},
		{"no_baseline", func(out *ExperimentOutcome) { out.Baseline = nil }},
		{"no_recorded_configuration", func(out *ExperimentOutcome) { out.Config = nil }},
		{"unknown_parameter_at_measurement", func(out *ExperimentOutcome) { out.Context.Parameters = []string{"other"} }},
		{"unknown_version_at_measurement", func(out *ExperimentOutcome) { out.Context.Version = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := measuredOutcome()
			tc.change(&out)
			k := ExtractKnowledge(out)[0]
			store := NewStore()
			if err := store.Create(k); err != nil {
				t.Fatal(err)
			}
			// Even when the missing context becomes known in a later run,
			// it cannot fill in evidence for the earlier measurement.
			if k.Validity != nil && len(k.Validity.VerifiedVersions) > 0 || len(store.VerifiedPriors(measuredOutcome().Context)) != 0 {
				t.Fatalf("incomplete experiment was published: %+v", k)
			}
		})
	}
}

func TestVerifiedPriorSnapshots(t *testing.T) {
	k, ctx := measuredPrior()
	s := NewStore()
	if err := s.Create(k); err != nil {
		t.Fatal(err)
	}
	k.Validity.UnverifiedVersions = []string{ctx.Version}
	read, err := s.Get(k.ID)
	if err != nil {
		t.Fatal(err)
	}
	read.Evidence.ArtifactIDs[0] = ""
	s.List()[0].Scope.Language[0] = "changed"
	got := s.VerifiedPriors(ctx)
	if len(got) != 1 {
		t.Fatal("writer or history reader altered the store")
	}
	got[0].ExpectedDelta["cost"] = 10
	got[0].Validity.VerifiedVersions[0] = ""
	got = s.VerifiedPriors(ctx)
	if len(got) != 1 || got[0].ExpectedDelta["cost"] != -3 {
		t.Fatal("candidate generation modified a persisted prior through an alias")
	}
}

func TestPriorExactLists(t *testing.T) {
	k, ctx := measuredPrior()
	k.Scope.Domain = nil
	ctx.Domain = ""
	k.Scope.Language = []string{"other", ctx.Language}
	k.Validity.VerifiedVersions = []string{"1.0", ctx.Version}
	k.Validity.UnverifiedVersions = []string{"1.1"}
	k.ExpectedDelta["cost"] = 0
	s := NewStore()
	if err := s.Create(k); err != nil {
		t.Fatal(err)
	}
	if len(s.VerifiedPriors(ctx)) != 1 {
		t.Fatal("exact list membership or a measured zero delta was lost")
	}
	ctx.Domain = "new"
	if len(s.VerifiedPriors(ctx)) != 0 {
		t.Fatal("an absent domain became a cross-domain wildcard")
	}
}

package knowledge

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
)

// ExperimentOutcome contains measurements from a single evaluated candidate.
// Language remains available to older callers that have no discovery snapshot.
type ExperimentOutcome struct {
	TaskID         string
	ExperimentID   string
	CandidateID    string
	Classification string
	Config         map[string]interface{}
	Metrics        map[string]float64
	Language       string
	Context        PriorContext
	Baseline       map[string]float64
	ArtifactIDs    []string
	Correctness    bool
}

func ExtractKnowledge(out ExperimentOutcome) []*Knowledge {
	ctx := out.Context
	if ctx.ProgramID == "" && ctx.Language == "" {
		ctx.Language = out.Language
	}
	owner := out.ExperimentID
	if owner == "" {
		owner = out.TaskID
	}
	k := &Knowledge{
		ID:       fmt.Sprintf("k-%s-%s", owner, out.CandidateID),
		Source:   SourceExperiment,
		Scope:    ctx.Scope(),
		Evidence: Evidence{SourceTaskID: out.TaskID, SourceExperimentIDs: singleton(out.ExperimentID), ArtifactIDs: slices.Clone(out.ArtifactIDs)},
		Status:   StatusActive,
	}
	cfg, err := json.Marshal(out.Config)
	switch out.Classification {
	case "PARETO_OPTIMAL", "VALID":
		k.Type = TypeValidatedPattern
		k.Title = "有效参数组合: " + string(cfg)
		k.Description = "该参数组合的实验评价为 " + out.Classification
		k.Confidence = Confidence{Level: K4Validated, Score: 0.8}
		if len(k.Evidence.SourceExperimentIDs) == 0 {
			k.Confidence = Confidence{Level: K3Experimented}
			k.Status = StatusNeedsRevalidation
		}
		if err == nil && len(out.Config) > 0 {
			k.Hypothesis = "在相同条件下复测配置 " + string(cfg) + "，检查相对基线的指标变化能否复现"
		}
	case "INVALID", "INFEASIBLE", "REGRESSION":
		k.Type = TypeStructuredFact
		k.Title = "失败参数组合: " + string(cfg)
		k.Description = fmt.Sprintf("分类 %s：该参数组合不可用", out.Classification)
		k.Confidence = Confidence{Level: K1Observed, Score: 1}
	default:
		return nil
	}

	// title is a varchar(512) summary; the reproducible hypothesis keeps
	// the entire configuration even for large parameter spaces.
	if title := []rune(k.Title); len(title) > 512 {
		k.Title = string(title[:511]) + "…"
	}
	for metric, measured := range out.Metrics {
		reference, ok := out.Baseline[metric]
		if !ok {
			continue
		}
		delta := measured - reference
		if math.IsNaN(delta) || math.IsInf(delta, 0) {
			continue
		}
		if k.ExpectedDelta == nil {
			k.ExpectedDelta = make(map[string]float64)
		}
		k.ExpectedDelta[metric] = delta
	}
	if knownVersion(ctx.Version) {
		versions := []string{ctx.Version}
		v := &Validity{VerifiedVersions: versions}
		// Every key must have existed in the discovery that preceded this
		// experiment. An unknown surface cannot establish an invalidation rule.
		var required []string
		for name := range out.Config {
			if !slices.Contains(ctx.Parameters, name) {
				required = nil
				break
			}
			required = append(required, name)
		}
		sort.Strings(required)
		v.InvalidIfMissingParameters = required
		k.Validity = v
		if out.CandidateID == "" || !out.Correctness || !k.verified(ctx) {
			v.UnverifiedVersions, v.VerifiedVersions = versions, nil
		}
	}
	return []*Knowledge{k}
}

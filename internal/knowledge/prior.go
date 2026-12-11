package knowledge

import (
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
)

type Source string

const (
	SourceExperiment      Source = "EXPERIMENT"
	SourceAdapterImport   Source = "ADAPTER_IMPORT"
	SourceModelHypothesis Source = "MODEL_HYPOTHESIS"
)

// PriorContext is the target observed at discovery, before applying a candidate.
type PriorContext struct {
	ProgramID  string
	Language   string
	Domain     string
	Runtime    string
	Version    string
	Parameters []string
}

func (c PriorContext) Scope() Scope {
	return Scope{ProgramID: c.ProgramID, Language: singleton(c.Language), Domain: singleton(c.Domain), Runtime: singleton(c.Runtime)}
}

func singleton(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return []string{s}
}

func (k *Knowledge) sourceAllowsLevel() bool {
	switch k.Source {
	case SourceExperiment:
		return k.Type == TypeRawEvidence && k.Confidence.Level == K0Raw ||
			k.Type == TypeStructuredFact && k.Confidence.Level == K1Observed ||
			k.Type == TypeValidatedPattern && (k.Confidence.Level == K3Experimented || k.Confidence.Level == K4Validated)
	case SourceAdapterImport:
		return k.Type == TypeStructuredFact && k.Confidence.Level == K1Observed ||
			k.Type == TypeHypothesis && k.Confidence.Level == K2Hypothesis
	case SourceModelHypothesis:
		return k.Type == TypeHypothesis && k.Confidence.Level == K2Hypothesis
	}
	return false
}

func validNames(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return len(values) > 0
}

func matchesNames(names []string, actual string) bool {
	return validNames(names) && slices.Contains(names, actual)
}

// Versions are opaque exact identifiers. A wildcard or explicit unknown
// marker cannot establish which program was measured.
func knownVersion(version string) bool {
	return version != "" && strings.TrimSpace(version) == version && !strings.EqualFold(version, "unknown") && !strings.Contains(version, "*")
}

func validDeltas(deltas map[string]float64) bool {
	for metric, value := range deltas {
		if strings.TrimSpace(metric) == "" || math.IsNaN(value) || math.IsInf(value, 0) {
			return false
		}
	}
	return len(deltas) > 0
}

func (k *Knowledge) verified(c PriorContext) bool {
	// Only the experimental pipeline produces validated patterns. The source
	// ceiling also prevents an imported or unknown historical K4 from leaking.
	if k.Status != StatusActive || k.Source != SourceExperiment || k.Type != TypeValidatedPattern || k.Confidence.Level != K4Validated {
		return false
	}
	if strings.TrimSpace(k.ID) == "" || strings.TrimSpace(k.Title) == "" ||
		strings.TrimSpace(k.Description) == "" || strings.TrimSpace(k.Hypothesis) == "" || !validDeltas(k.ExpectedDelta) {
		return false
	}
	if !validNames(k.Evidence.SourceExperimentIDs) || !validNames(k.Evidence.ArtifactIDs) {
		return false
	}

	s := k.Scope
	if strings.TrimSpace(s.ProgramID) == "" || s.ProgramID != c.ProgramID || !matchesNames(s.Language, c.Language) || !matchesNames(s.Runtime, c.Runtime) {
		return false
	}
	if len(s.Domain) > 0 || c.Domain != "" {
		if !matchesNames(s.Domain, c.Domain) {
			return false
		}
	}
	v := k.Validity
	if v == nil || !knownVersion(c.Version) || !matchesNames(v.VerifiedVersions, c.Version) || slices.Contains(v.UnverifiedVersions, c.Version) ||
		(len(v.UnverifiedVersions) > 0 && !validNames(v.UnverifiedVersions)) || !validNames(v.InvalidIfMissingParameters) {
		return false
	}
	for _, parameter := range v.InvalidIfMissingParameters {
		if !slices.Contains(c.Parameters, parameter) {
			return false
		}
	}
	return true
}

// VerifiedPriors returns independent snapshots. History Query has no eligibility semantics.
func (s *Store) VerifiedPriors(c PriorContext) []*Knowledge {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result []*Knowledge
	for _, k := range s.items {
		if k.verified(c) {
			result = append(result, k.clone())
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func (k *Knowledge) clone() *Knowledge {
	cp := *k
	cp.Scope.Language = slices.Clone(k.Scope.Language)
	cp.Scope.Domain = slices.Clone(k.Scope.Domain)
	cp.Scope.Runtime = slices.Clone(k.Scope.Runtime)
	cp.Evidence.SourceExperimentIDs = slices.Clone(k.Evidence.SourceExperimentIDs)
	cp.Evidence.ArtifactIDs = slices.Clone(k.Evidence.ArtifactIDs)
	cp.ExpectedDelta = maps.Clone(k.ExpectedDelta)
	if k.Validity != nil {
		v := *k.Validity
		v.VerifiedVersions = slices.Clone(v.VerifiedVersions)
		v.UnverifiedVersions = slices.Clone(v.UnverifiedVersions)
		v.InvalidIfMissingParameters = slices.Clone(v.InvalidIfMissingParameters)
		cp.Validity = &v
	}
	return &cp
}

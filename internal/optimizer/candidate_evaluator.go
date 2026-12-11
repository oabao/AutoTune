package optimizer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// EvaluatorConfigID names the inputs the parameter evaluator will actually
// read. Metric and constraint order affect the reported decision/reason.
func (g *Goal) EvaluatorConfigID() (string, error) {
	if g == nil {
		return "", fmt.Errorf("evaluator_config_id: goal missing")
	}
	if err := g.Validate(); err != nil {
		return "", fmt.Errorf("evaluator_config_id: %w", err)
	}
	return g.criteriaDigest()
}

// StoredCriteriaID freezes a resource goal before an execution budget is
// supplied. Only objectives, constraints and effects participate in this digest.
func (g *Goal) StoredCriteriaID() (string, error) {
	if g == nil {
		return "", fmt.Errorf("evaluation criteria missing")
	}
	if err := g.validateCriteria(); err != nil {
		return "", err
	}
	return g.criteriaDigest()
}

func (g *Goal) criteriaDigest() (string, error) {
	effects := make(map[string]practicalEffect, len(g.Minimize))
	for _, metric := range g.Minimize {
		effects[metric] = g.practicalEffectFor(metric)
	}
	config := struct {
		Metrics     []string                   `json:"metrics"`
		Constraints []Constraint               `json:"constraints"`
		Effects     map[string]practicalEffect `json:"effects"`
	}{g.Minimize, append([]Constraint{}, g.Constraints...), effects}
	data, err := adapter.CanonicalJSON(config)
	if err != nil {
		return "", fmt.Errorf("evaluator_config_id: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// EvaluateBoundCandidate checks the identity again at the point of scoring.
func EvaluateBoundCandidate(expected string, result *benchmark.BenchmarkResult, baseline map[string]float64, stats map[string]benchmark.MetricStats, goal *Goal) (*Evaluation, error) {
	id, err := goal.EvaluatorConfigID()
	if err != nil {
		return nil, err
	}
	if expected != id {
		return nil, fmt.Errorf("evaluator_config_id mismatch: candidate %q, evaluator %q", expected, id)
	}
	return EvaluateWithBaselineStats(result, baseline, stats, goal), nil
}

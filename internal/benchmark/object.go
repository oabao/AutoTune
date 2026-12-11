package benchmark

import (
	"encoding/json"
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
)

// BindExecution resolves legacy input once and checks independently supplied
// owners before invoking a target. An anonymous legacy benchmark stays anonymous.
func (s RunSpec) BindExecution(ctx *adapter.Context, workload Workload, goal *model.ObjectRef) (RunSpec, error) {
	id, err := s.Objects.ExecutionProgram(s.ProgramID)
	if err != nil {
		return s, err
	}
	if ctx != nil && ctx.ProgramID != "" {
		// Legacy RunSpec.ProgramID was a result label. The adapter context
		// owned execution; typed inputs must agree with that owner.
		if (s.Objects != nil || workload.Object != nil || goal != nil) && id != "" && ctx.ProgramID != id {
			return s, fmt.Errorf("execution program %q differs from context %q", id, ctx.ProgramID)
		}
		id = ctx.ProgramID
	}
	if workload.Object != nil {
		if err := workload.Object.MatchProgram(id); err != nil {
			return s, fmt.Errorf("workload: %w", err)
		}
		id = workload.Object.ID
	}
	if goal != nil {
		if err := goal.MatchProgram(id); err != nil {
			return s, fmt.Errorf("goal: %w", err)
		}
		id = goal.ID
	}
	s.ProgramID = id
	if id != "" {
		s.Objects = model.ObjectRefs{model.ProgramObject(id)}
	}
	return s, nil
}

// ExecutionContext passes the resolved subject to adapters, including callers
// that supplied only a typed RunSpec and no legacy adapter context.
func (s RunSpec) ExecutionContext(ctx *adapter.Context) *adapter.Context {
	if s.ProgramID == "" || (ctx != nil && ctx.ProgramID == s.ProgramID) {
		return ctx
	}
	var bound adapter.Context
	if ctx != nil {
		bound = *ctx
	}
	bound.ProgramID = s.ProgramID
	return &bound
}

func (s RunSpec) resultObject() *model.ObjectRef {
	if len(s.Objects) == 0 {
		return nil
	}
	ref := s.Objects[0]
	return &ref
}

type runSpecWire RunSpec

// project keeps collections intact for storage and transport, independently
// of whether the scheduler can execute them.
func (s *RunSpec) project() error {
	if s.Objects == nil && s.ProgramID != "" {
		s.Objects = model.ObjectRefs{model.ProgramObject(s.ProgramID)}
	}
	seen := make(map[model.ObjectRef]bool, len(s.Objects))
	for _, ref := range s.Objects {
		if err := ref.Validate(); err != nil {
			return err
		}
		if seen[ref] {
			return fmt.Errorf("duplicate object %v", ref)
		}
		seen[ref] = true
	}
	if len(s.Objects) == 1 && s.Objects[0].Kind == model.ProgramKind {
		id, err := s.Objects.ExecutionProgram(s.ProgramID)
		if err != nil {
			return err
		}
		s.ProgramID = id
	} else if s.ProgramID != "" {
		return fmt.Errorf("program_id %q cannot represent %d objects", s.ProgramID, len(s.Objects))
	}
	return nil
}

func (s RunSpec) MarshalJSON() ([]byte, error) {
	if err := s.project(); err != nil {
		return nil, err
	}
	return json.Marshal(runSpecWire(s))
}

func (s *RunSpec) UnmarshalJSON(data []byte) error {
	var value runSpecWire
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	next := RunSpec(value)
	if err := next.project(); err != nil {
		return err
	}
	*s = next
	return nil
}

// ServeRunSpec has the same flat JSON as its original embedded RunSpec.
// A named Go field keeps the run codec from swallowing the serve options.
type serveOptions ServeRunSpec

func (s ServeRunSpec) MarshalJSON() ([]byte, error) {
	if err := s.RunSpec.project(); err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		runSpecWire
		serveOptions
	}{runSpecWire(s.RunSpec), serveOptions(s)})
}

func (s *ServeRunSpec) UnmarshalJSON(data []byte) error {
	var options serveOptions
	if err := json.Unmarshal(data, &options); err != nil {
		return err
	}
	if err := json.Unmarshal(data, &options.RunSpec); err != nil {
		return err
	}
	*s = ServeRunSpec(options)
	return nil
}

func (r *BenchmarkResult) project() error {
	if r.Object == nil && r.ProgramID != "" {
		ref := model.ProgramObject(r.ProgramID)
		r.Object = &ref
	}
	if r.Object == nil {
		return nil
	}
	if err := r.Object.Validate(); err != nil {
		return err
	}
	if r.ProgramID != "" && *r.Object != model.ProgramObject(r.ProgramID) {
		return fmt.Errorf("result object conflicts with program_id %q", r.ProgramID)
	}
	if r.Object.Kind == model.ProgramKind {
		r.ProgramID = r.Object.ID
	}
	return nil
}

type resultWire BenchmarkResult

func (r BenchmarkResult) MarshalJSON() ([]byte, error) {
	if err := r.project(); err != nil {
		return nil, err
	}
	return json.Marshal(resultWire(r))
}

func (r *BenchmarkResult) UnmarshalJSON(data []byte) error {
	var value resultWire
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	next := BenchmarkResult(value)
	if err := next.project(); err != nil {
		return err
	}
	*r = next
	return nil
}

// ForProgram binds an unlabeled reply from a legacy worker to its leased job.
// Explicit observations must belong to the independently recorded owner.
func (r BenchmarkResult) ForProgram(id string) (*BenchmarkResult, error) {
	if err := r.project(); err != nil {
		return nil, err
	}
	if id != "" {
		ref := model.ProgramObject(id)
		if r.Object != nil && *r.Object != ref {
			return nil, fmt.Errorf("result object %v differs from job object %v", *r.Object, ref)
		}
		r.Object, r.ProgramID = &ref, id
	}
	return &r, nil
}

// MetricSamples keeps raw rounds separate for every (kind, ID, metric).
type MetricSamples map[model.ObjectRef]map[string][]float64

func (s MetricSamples) Add(ref model.ObjectRef, metric string, value float64) {
	if s[ref] == nil {
		s[ref] = make(map[string][]float64)
	}
	s[ref][metric] = append(s[ref][metric], value)
}

func (s MetricSamples) Stats() map[model.ObjectRef]map[string]*MetricStats {
	groups := make(map[model.ObjectRef]map[string]*MetricStats, len(s))
	for ref, metrics := range s {
		stats := make(map[string]*MetricStats, len(metrics))
		for name, samples := range metrics {
			stats[name] = computeStats(samples)
		}
		groups[ref] = stats
	}
	return groups
}

// ObjectResults keeps individual experiments and their correctness and sampling
// contracts intact. Results from different candidates are never averaged.
type ObjectResults struct {
	Object  model.ObjectRef    `json:"object"`
	Results []*BenchmarkResult `json:"results"`
}

// GroupResults preserves first-seen object and observation order. Anonymous
// legacy observations have no attribution and remain in the original job list.
func GroupResults(results []*BenchmarkResult) ([]ObjectResults, error) {
	groups := []ObjectResults{}
	index := make(map[model.ObjectRef]int)
	for _, result := range results {
		if result == nil {
			continue
		}
		observation := *result
		if err := observation.project(); err != nil {
			return nil, err
		}
		if observation.Object == nil {
			continue
		}
		ref := *observation.Object
		i, ok := index[ref]
		if !ok {
			i = len(groups)
			index[ref] = i
			groups = append(groups, ObjectResults{Object: ref})
		}
		groups[i].Results = append(groups[i].Results, result)
	}
	return groups, nil
}

package benchmark

import (
	"encoding/json"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
)

func TestObjectRunSpec(t *testing.T) {
	a, b := model.ProgramObject("a"), model.ProgramObject("b")
	t.Run("multi_object_wire_round_trip", func(t *testing.T) {
		data, err := json.Marshal(RunSpec{Objects: model.ObjectRefs{b, a}})
		if err != nil {
			t.Fatal(err)
		}
		var spec RunSpec
		if err := json.Unmarshal(data, &spec); err != nil || len(spec.Objects) != 2 || spec.Objects[0] != b || spec.Objects[1] != a || spec.ProgramID != "" {
			t.Fatalf("%s: %+v %v", data, spec, err)
		}
	})
	t.Run("once_refuses_before_adapter", func(t *testing.T) {
		_, err := NewEngine().RunBenchmark(nil, nil, Workload{}, RunSpec{Objects: model.ObjectRefs{a, b}})
		if err == nil || !strings.Contains(err.Error(), "2 objects") {
			t.Fatalf("multi-object once: %v", err)
		}
	})
	t.Run("serve_refuses_before_handle", func(t *testing.T) {
		_, err := NewServeEngine().RunServe(nil, nil, nil, nil, ServeRunSpec{RunSpec: RunSpec{Objects: model.ObjectRefs{a, b}}})
		if err == nil || !strings.Contains(err.Error(), "2 objects") {
			t.Fatalf("multi-object serve: %v", err)
		}
	})
	t.Run("legacy_program_conflict", func(t *testing.T) {
		_, err := NewEngine().RunBenchmark(nil, nil, Workload{}, RunSpec{Objects: model.ObjectRefs{a}, ProgramID: "b"})
		if err == nil || !strings.Contains(err.Error(), "program_id") {
			t.Fatalf("conflicting projection: %v", err)
		}
	})
	t.Run("workload_belongs_to_other_object", func(t *testing.T) {
		_, err := NewEngine().RunBenchmark(nil, nil, Workload{Object: &b}, RunSpec{Objects: model.ObjectRefs{a}})
		if err == nil || !strings.Contains(err.Error(), "workload") {
			t.Fatalf("foreign workload: %v", err)
		}
	})
	t.Run("typed_object_conflicts_with_context", func(t *testing.T) {
		_, err := NewEngine().RunBenchmark(nil, &adapter.Context{ProgramID: "b"}, Workload{}, RunSpec{Objects: model.ObjectRefs{a}})
		if err == nil || !strings.Contains(err.Error(), "context") {
			t.Fatalf("context conflict: %v", err)
		}
	})
	t.Run("legacy_result", func(t *testing.T) {
		var result BenchmarkResult
		if err := json.Unmarshal([]byte(`{"program_id":"a","metrics":{}}`), &result); err != nil || result.Object == nil || *result.Object != a {
			t.Fatalf("legacy result: %+v, %v", result, err)
		}
	})
	t.Run("single_object_measured_result", func(t *testing.T) {
		f := &fakeAdapter{correctnessPass: true, metricValues: []map[string]adapter.MetricValue{
			{"duration": {Value: 2}}, {"duration": {Value: 4}},
		}}
		result, err := NewEngineWithRounds(2).RunBenchmark(f, &adapter.Context{ProgramID: "a"}, Workload{Object: &a}, RunSpec{Objects: model.ObjectRefs{a}})
		if err != nil || result.Object == nil || *result.Object != a || result.ProgramID != "a" {
			t.Fatalf("result identity: %+v %v", result, err)
		}
		s := result.Metrics["duration"]
		if s == nil || s.Mean != 3 || s.Median != 3 || s.StdDev != 1 || len(s.Values) != 2 {
			t.Fatalf("single-object statistics: %+v", s)
		}
	})
}

func TestMetricSamplesByObject(t *testing.T) {
	a, b := model.ProgramObject("a"), model.ProgramObject("b")
	samples := MetricSamples{}
	samples.Add(a, "duration", 2)
	samples.Add(b, "duration", 100)
	samples.Add(a, "duration", 6)
	stats := samples.Stats()
	if len(stats) != 2 || stats[a]["duration"].Mean != 4 || stats[b]["duration"].Mean != 100 || stats[a]["duration"].StdDev != 2 {
		t.Fatalf("mixed samples: %+v", stats)
	}
}

func TestRunSpecWireProjection(t *testing.T) {
	t.Run("old_wire_hydrates_set", func(t *testing.T) {
		var spec RunSpec
		if err := json.Unmarshal([]byte(`{"program_id":"a"}`), &spec); err != nil || len(spec.Objects) != 1 || spec.Objects[0] != model.ProgramObject("a") {
			t.Fatalf("legacy spec %+v: %v", spec, err)
		}
	})
	t.Run("object_only_reaches_legacy_reader", func(t *testing.T) {
		spec := RunSpec{Objects: model.ObjectRefs{model.ProgramObject("a")}}
		b, err := json.Marshal(spec)
		if err != nil || !strings.Contains(string(b), `"program_id":"a"`) {
			t.Fatalf("projection %s: %v", b, err)
		}
	})
	t.Run("serve_options_stay_on_wire", func(t *testing.T) {
		b, err := json.Marshal(ServeRunSpec{Rounds: 7, NetworkName: "sample", RunSpec: RunSpec{ProgramID: "a"}})
		if err != nil {
			t.Fatal(err)
		}
		var got ServeRunSpec
		if err := json.Unmarshal(b, &got); err != nil || got.Rounds != 7 || got.NetworkName != "sample" || got.RunSpec.ProgramID != "a" || len(got.RunSpec.Objects) != 1 {
			t.Fatalf("%s: %+v %v", b, got, err)
		}
	})
	t.Run("multi_cannot_project_a_scalar", func(t *testing.T) {
		var spec RunSpec
		err := json.Unmarshal([]byte(`{"program_id":"a","objects":[{"kind":"program","id":"a"},{"kind":"program","id":"b"}]}`), &spec)
		if err == nil || !strings.Contains(err.Error(), "cannot represent 2") {
			t.Fatalf("ambiguous scalar: %v", err)
		}
	})
	t.Run("duplicate_reference_in_data", func(t *testing.T) {
		a := model.ProgramObject("a")
		if _, err := json.Marshal(RunSpec{Objects: model.ObjectRefs{a, a}}); err == nil || !strings.Contains(err.Error(), "duplicate object") {
			t.Fatalf("duplicate: %v", err)
		}
	})
	t.Run("empty_explicit_set_does_not_fall_back", func(t *testing.T) {
		_, err := (RunSpec{Objects: model.ObjectRefs{}, ProgramID: "a"}).BindExecution(nil, Workload{}, nil)
		if err == nil || !strings.Contains(err.Error(), "got 0 objects") {
			t.Fatalf("empty set: %v", err)
		}
	})
	t.Run("typed_result_projects_scalar_and_round_trips", func(t *testing.T) {
		owner := model.ProgramObject("a")
		data, err := json.Marshal(BenchmarkResult{Object: &owner})
		if err != nil || !strings.Contains(string(data), `"program_id":"a"`) {
			t.Fatalf("result projection: %s %v", data, err)
		}
		var restored BenchmarkResult
		if err := json.Unmarshal(data, &restored); err != nil || restored.Object == nil || *restored.Object != owner || restored.ProgramID != owner.ID {
			t.Fatalf("restored: %+v %v", restored, err)
		}
	})
	t.Run("result_with_conflicting_projections", func(t *testing.T) {
		var result BenchmarkResult
		err := json.Unmarshal([]byte(`{"program_id":"b","object":{"kind":"program","id":"a"}}`), &result)
		if err == nil || !strings.Contains(err.Error(), "conflicts") {
			t.Fatalf("conflicting result: %v", err)
		}
	})
	t.Run("result_for_a_different_lease", func(t *testing.T) {
		r := BenchmarkResult{ProgramID: "a"}
		if _, err := r.ForProgram("b"); err == nil {
			t.Fatal("accepted another program's measurement")
		}
	})
}

func TestMetricGroupsIncludeObjectKind(t *testing.T) {
	// Opaque imported observations can share an ID across kinds. They have
	// no executable adapter and enter the aggregation API directly.
	a := model.ProgramObject("same")
	b := model.ObjectRef{Kind: "external", ID: a.ID}
	samples := MetricSamples{}
	samples.Add(a, "latency", 3)
	samples.Add(b, "latency", 9)
	stats := samples.Stats()
	if len(stats) != 2 || stats[a]["latency"].Mean != 3 || stats[b]["latency"].Mean != 9 {
		t.Fatalf("kind lost in metric groups: %+v", stats)
	}
}

func TestGroupMeasuredResults(t *testing.T) {
	measure := func(id string, value float64) *BenchmarkResult {
		t.Helper()
		target := &fakeAdapter{correctnessPass: true, metricValues: []map[string]adapter.MetricValue{{"latency": {Value: value}}}}
		res, err := NewEngineWithRounds(1).RunBenchmark(target, &adapter.Context{ProgramID: id}, Workload{}, RunSpec{ProgramID: id})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	first, other, next := measure("a", 3), measure("b", 100), measure("a", 7)
	groups, err := GroupResults([]*BenchmarkResult{first, other, next})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || len(groups[0].Results) != 2 || groups[0].Results[0] != first || groups[0].Results[1] != next ||
		len(groups[1].Results) != 1 || groups[1].Results[0] != other {
		t.Fatalf("measured observations mixed: %+v", groups)
	}
	t.Run("anonymous_legacy_result_stays_ungrouped", func(t *testing.T) {
		anonymous := &BenchmarkResult{ID: "anonymous"}
		groups, err := GroupResults([]*BenchmarkResult{anonymous, first})
		if err != nil || len(groups) != 1 || len(groups[0].Results) != 1 || groups[0].Results[0] != first {
			t.Fatalf("anonymous observation entered a group: %+v, %v", groups, err)
		}
	})
}

func TestBenchmarkWorkloadObjectJSON(t *testing.T) {
	ref := model.ProgramObject("a")
	wl := Workload{ID: "w", Object: &ref, WarmupSeconds: 2}
	b, err := json.Marshal(wl)
	if err != nil {
		t.Fatal(err)
	}
	var got Workload
	if err := json.Unmarshal(b, &got); err != nil || got.Object == nil || *got.Object != ref || got.WarmupSeconds != 2 {
		t.Fatalf("workload %s: %+v %v", b, got, err)
	}
}

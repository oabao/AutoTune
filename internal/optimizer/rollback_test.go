package optimizer

import (
	"reflect"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

type rollbackBaseProbe struct {
	*injectionAdapter
	configs []map[string]interface{}
}

func (a *rollbackBaseProbe) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	res, err := a.injectionAdapter.ApplyConfiguration(ctx, cfg)
	a.configs = append(a.configs, adapter.CloneConfiguration(ctx.Configuration))
	return res, err
}

func TestRollbackKeepsBasePerCandidate(t *testing.T) {
	a := &rollbackBaseProbe{injectionAdapter: &injectionAdapter{fakeAdapter: &fakeAdapter{}}}
	engine := NewEngine(a, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 8}, {"gc_threads": 4}}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "rollback-base"})
	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "base-probe", WorkDir: t.TempDir(),
			Configuration: map[string]interface{}{"workers": 2}})
	if err != nil || report == nil || len(report.Candidates) != 2 {
		t.Fatalf("expected two evaluated candidates: report=%+v err=%v", report, err)
	}
	want := []map[string]interface{}{{"workers": 8}, {"workers": 2, "gc_threads": 4}}
	if !reflect.DeepEqual(a.configs, want) {
		t.Fatalf("effective configurations: got %v, want %v", a.configs, want)
	}
}

package agent

import (
	"context"
	"strings"
	"testing"

	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
)

func TestAgentObjectAdmission(t *testing.T) {
	spec := benchmark.RunSpec{Objects: model.ObjectRefs{model.ProgramObject("a"), model.ProgramObject("b")}}
	r := New(nil, nil, nil, benchmark.Workload{}, spec)
	goal := &optimizer.Goal{Minimize: []string{"time"}, MaxExperiments: 1}
	t.Run("model_runner", func(t *testing.T) {
		if _, err := r.Run(goal, nil); err == nil || !strings.Contains(err.Error(), "2 objects") {
			t.Fatalf("agent: %v", err)
		}
	})
	t.Run("source_runner", func(t *testing.T) {
		err := r.RunSourceOptimization(context.Background(), goal, nil, nil, nil, nil, nil, nil, benchmark.EvalModeOnce)
		if err == nil || !strings.Contains(err.Error(), "2 objects") {
			t.Fatalf("source agent: %v", err)
		}
	})
}

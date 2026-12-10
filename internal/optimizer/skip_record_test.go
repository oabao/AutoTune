package optimizer_test

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/agent"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
	fixture "rsi-platform/tests/admissionfixture"
)

// Observe actual candidate measurements at the target independently of the report.
type skipTarget struct {
	*fixture.Target
	measured []string
}

func (a *skipTarget) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if cfg["width"] == 3 {
		return adapter.NewFailedResultWithCause(adapter.SkipCauseCandidateParamRejected, "width 3 unavailable"), nil
	}
	return a.Target.ApplyConfiguration(ctx, cfg)
}

func (a *skipTarget) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx.Candidate != nil {
		a.measured = append(a.measured, ctx.Candidate.ID)
	}
	return a.Target.Benchmark(ctx)
}

type skipTrial struct {
	rejected []string
	target   *skipTarget
	report   *optimizer.Report
	err      error
}

func runSkipTrial(t *testing.T, program string, sink adapter.AdmissionSink, allDenied bool) *skipTrial {
	t.Helper()
	batch := []map[string]interface{}{{"depth": 2}, {"depth": 4}}
	if !allDenied {
		batch = append(batch, map[string]interface{}{"width": 3}, map[string]interface{}{"width": 4})
	}
	c := fixture.Contract()
	c.Scopes = []string{"runtime"}
	run := &skipTrial{target: &skipTarget{Target: &fixture.Target{Root: t.TempDir()}}}
	resolver := fixture.ModelEndpoint(t, [][]map[string]interface{}{batch}, new(atomic.Int64))
	r := agent.New(resolver, run.target, benchmark.NewEngineWithRounds(1), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "skip-record", ProgramID: program}, adapter.FreezeContract(c))
	r.SetRounds(1)
	r.SetGenerationLimits(optimizer.GenerationLimits{CandidatesPerRoundMin: 1, HypothesesMin: 1})
	r.Admission.Sink = func(ev adapter.AdmissionRejection) error {
		if ev.Stage != "G2" || ev.RoleID != "G2-candidate-loop" || ev.Code != adapter.CodeScopeNotAllowed ||
			ev.CandidateID == "" || ev.Verdict != adapter.VerdictRejected {
			t.Fatalf("unexpected admission observation: %+v", ev)
		}
		run.rejected = append(run.rejected, ev.CandidateID)
		if sink != nil {
			if err := sink(ev); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}
	run.report, run.err = r.Run(&optimizer.Goal{MaxExperiments: len(batch), Minimize: []string{"latency_ms"}},
		&adapter.Context{ProgramID: program, TaskID: "skip-record", WorkDir: run.target.Root})
	if len(run.rejected) != 2 || run.rejected[0] == run.rejected[1] {
		t.Fatalf("expected two distinct G2 denials, got %v (err=%v)", run.rejected, run.err)
	}
	if !allDenied && (run.err != nil || run.report == nil) {
		t.Fatalf("mixed batch: report=%+v err=%v", run.report, run.err)
	}
	return run
}

func admissionSkipIDs(report *optimizer.Report) []string {
	var ids []string
	for _, rec := range report.Skips {
		if rec.Stage == optimizer.SkipStageAdmission {
			ids = append(ids, rec.CandidateID)
		}
	}
	sort.Strings(ids)
	return ids
}

func TestSkipRecordIdentity(t *testing.T) {
	t.Run("independent_rejection_observation_matches_skip_record", func(t *testing.T) {
		run := runSkipTrial(t, fixture.Program, nil, false)
		sort.Strings(run.rejected)
		if got := admissionSkipIDs(run.report); !reflect.DeepEqual(got, run.rejected) {
			t.Fatalf("ADMISSION skip IDs=%v, G2 denials=%v", got, run.rejected)
		}
	})
	t.Run("budget_identity", func(t *testing.T) {
		run := runSkipTrial(t, fixture.Program, nil, false)
		r := run.report
		var other, sum int
		for _, rec := range r.Skips {
			switch rec.Stage {
			case optimizer.SkipStageApply, optimizer.SkipStagePrecheck, optimizer.SkipStageMeasure:
				other++
			}
		}
		for _, count := range r.SkipCounts {
			sum += count
		}
		if len(run.target.measured) != 1 || len(r.Candidates) != 1 || r.Candidates[0].Candidate.ID != run.target.measured[0] {
			t.Fatalf("measured=%v, evaluations=%+v", run.target.measured, r.Candidates)
		}
		denied := len(run.rejected)
		if other != 1 || r.SkipCounts[string(adapter.SkipCauseCandidateParamRejected)] != 1 ||
			r.SkipCounts[string(adapter.SkipCauseAdmissionDenied)] != denied ||
			sum != r.SkipsTotal || denied+other != r.SkipsTotal || len(run.target.measured)+denied+other != r.Goal.MaxExperiments {
			t.Fatalf("measured=%d G2=%d other=%d skips_total=%d counts=%v budget=%d",
				len(run.target.measured), denied, other, r.SkipsTotal, r.SkipCounts, r.Goal.MaxExperiments)
		}
	})
	t.Run("all_rejected_no_measurement_message", func(t *testing.T) {
		run := runSkipTrial(t, fixture.Program, nil, true)
		if run.report != nil || run.err == nil || len(run.target.measured) != 0 {
			t.Fatalf("all denied: report=%+v measurements=%v err=%v", run.report, run.target.measured, run.err)
		}
		msg := run.err.Error()
		if !strings.Contains(msg, "全部 2 个候选未产出任何测量结果") ||
			!strings.Contains(msg, string(adapter.SkipCauseAdmissionDenied)+"×2") || strings.Contains(msg, "测过") {
			t.Fatalf("all denied: %s", msg)
		}
	})
	t.Run("rejection_events_candidate_ids", func(t *testing.T) {
		dsn := os.Getenv("RSI_DB_DSN")
		if dsn == "" {
			dsn = store.TestDSNControlPlane
		}
		db, err := store.Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Close() })
		if err := db.AutoMigrate(&model.AdmissionEvent{}); err != nil {
			t.Fatal(err)
		}
		tx := db.Begin()
		if tx.Error != nil {
			t.Fatal(tx.Error)
		}
		t.Cleanup(func() { tx.Rollback() })
		// A fresh program namespace lets the query detect unexpected rows as well as missing ones.
		program := adapter.AdmissionCandidateID("skip-record")
		run := runSkipTrial(t, program, controlplane.AdmissionEventSink(store.NewRepository(tx)), false)
		var stored []string
		if err := tx.Model(&model.AdmissionEvent{}).Where("candidate_id LIKE ?", "%"+adapter.CandidateSuffix(program)).
			Order("candidate_id").Pluck("candidate_id", &stored).Error; err != nil {
			t.Fatal(err)
		}
		sort.Strings(run.rejected)
		skips := admissionSkipIDs(run.report)
		if !reflect.DeepEqual(stored, run.rejected) || !reflect.DeepEqual(stored, skips) {
			t.Fatalf("admission_events IDs=%v, G2 denials=%v, ADMISSION skips=%v", stored, run.rejected, skips)
		}
	})
}

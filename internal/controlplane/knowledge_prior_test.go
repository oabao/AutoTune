package controlplane

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/artifact"
	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
)

type versionedPriorAdapter struct {
	metaTestAdapter
	version string
	domain  string
}

func (a *versionedPriorAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	discovery, err := a.metaTestAdapter.Discover(ctx)
	discovery.Data["version"] = a.version
	discovery.Data["domain"] = a.domain
	return discovery, err
}

// The only model choice depends on the retrieved record: without evidence
// propose 6 workers; with evidence of the 6-worker measurement explore 7.
func priorModel(t *testing.T) llm.Resolver {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		var system, user string
		for _, m := range request.Messages {
			switch m.Role {
			case "system":
				system = m.Content
			case "user":
				user = m.Content
			}
		}
		var content string
		switch {
		case strings.Contains(system, "Analyst Agent"):
			content = `{"findings":[{"type":"cost","observation":"measure worker count","evidence":"baseline","confidence":0.8}]}`
		case strings.Contains(system, "Hypothesis Agent"):
			content = `{"hypotheses":[{"hypothesis":"change worker count","reasoning":"measure cost","expected":"lower cost","verification":"benchmark"}]}`
		default:
			workers := 6
			_, data, ok := strings.Cut(user, "适用于当前程序的历史实验证据（用于提出待验证候选）：\n")
			if ok {
				var records []knowledge.Knowledge
				if err := json.Unmarshal([]byte(data), &records); err != nil || len(records) != 1 {
					t.Errorf("expected one complete record: %v %s", err, data)
				} else {
					k := records[0]
					if k.Source != knowledge.SourceExperiment || k.ExpectedDelta["cost"] != -5 ||
						!strings.Contains(k.Hypothesis, `"workers":6`) || len(k.Evidence.ArtifactIDs) != 1 {
						t.Errorf("candidate generator received wrong experiment: %+v", k)
					}
					workers = 7
				}
			}
			content = fmt.Sprintf(`{"candidates":[{"config":{"workers":%d},"rationale":"test adjacent setting","expected_impact":"lower cost","risk":"bounded","verification":"benchmark"}]}`, workers)
		}
		w.Header().Set("Content-Type", "application/json")
		err := json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": content}}}})
		if err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	return llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: srv.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})
}

func TestKnowledgePriorChangesEvaluatedCandidate(t *testing.T) {
	for _, tc := range []struct {
		name            string
		version, domain string
		deprecate       bool
		want            int
	}{
		{"applicable", "1.2", "compute", false, 7},
		{"different_version", "1.20", "compute", false, 6},
		{"different_domain", "1.2", "stream", false, 6},
		{"deprecated", "1.2", "compute", true, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ad := &versionedPriorAdapter{version: "1.2", domain: "compute"}
			adapters := adapter.NewRegistry()
			if err := adapters.Register(ad); err != nil {
				t.Fatal(err)
			}
			decl := adapter.ProgramDecl{ID: "measured-target", Name: "Fixture", Language: "go",
				AdapterID: ad.Describe().AdapterID, Evolution: demoEvolutionContract()}
			reg := NewRegistryWithAdapters(t.TempDir(), "", adapters, decl)
			r := NewRunner(reg, priorModel(t), nil, nil)
			mgr := worker.NewManager(time.Minute)
			req := worker.DefaultRunRequirements()
			if err := mgr.Register(&worker.Worker{
				ID: "prior-worker", WorkerVersion: worker.CurrentWorkerVersion,
				Capabilities: worker.ExecutorCapabilities(worker.CapRemoteExec),
				Resources:    worker.Resources{CPUTotal: req.CPU, CPUAvailable: req.CPU, MemoryTotalMB: req.MemoryMB, MemoryAvailableMB: req.MemoryMB},
			}); err != nil {
				t.Fatal(err)
			}
			r.SetWorkerScheduler(mgr, "prior-worker")
			svc := NewKnowledgeService()
			r.SetKnowledgeService(svc)
			artifacts := artifact.NewManager(t.TempDir())
			r.SetArtifactManager(artifacts)

			// Enter the synchronous body scheduled by Create, including publication
			// and all cleanup, before changing the fixture for the next task.
			run := func(id string) Candidate {
				t.Helper()
				body, ok := reg.GetEvolutionContract(decl.ID)
				if !ok {
					t.Fatal("missing program contract")
				}
				task := &Task{TaskID: id, ProgramID: decl.ID}
				r.tasks[id] = task
				r.run(task, CreateTaskRequest{ProgramID: decl.ID, Rounds: 3,
					frozenContract:   adapter.FreezeContract(body),
					GenerationLimits: optimizer.GenerationLimits{HypothesesMin: 1},
					Goal:             Goal{Minimize: []string{"cost"}, MaxExperiments: 1},
				})
				if task.Status != "COMPLETED" || len(task.Candidates) != 1 {
					t.Fatalf("run %s: status=%s error=%q events=%v", id, task.Status, task.Error, task.Events)
				}
				return task.Candidates[0]
			}
			first := run("prior-first")
			patterns := svc.ListByType(knowledge.TypeValidatedPattern)
			if first.Config["workers"] != 6 || !first.Correctness || len(patterns) != 1 {
				t.Fatalf("first measured candidate %+v, patterns %v", first, patterns)
			}
			k := patterns[0]
			if len(k.Evidence.ArtifactIDs) != 1 || len(k.Evidence.SourceExperimentIDs) != 1 {
				t.Fatalf("incomplete evidence %+v", k.Evidence)
			}
			a, err := artifacts.Get(k.Evidence.ArtifactIDs[0])
			if err != nil || a.CandidateID != first.CandidateID || a.ExperimentID != k.Evidence.SourceExperimentIDs[0] {
				t.Fatalf("unbound candidate artifact %v %v", a, err)
			}
			raw, err := artifacts.Read(a.ID)
			var metrics map[string]float64
			if err != nil || json.Unmarshal(raw, &metrics) != nil || metrics["cost"] != 2 {
				t.Fatalf("wrong measured artifact %s %v", raw, err)
			}
			hyps := svc.ListByType(knowledge.TypeHypothesis)
			if len(hyps) != 1 || hyps[0].Source != knowledge.SourceModelHypothesis || hyps[0].Confidence.Level != knowledge.K2Hypothesis {
				t.Fatalf("model hypothesis not isolated: %v", hyps)
			}
			ad.version, ad.domain = tc.version, tc.domain
			if tc.deprecate {
				if err := svc.store.Deprecate(k.ID); err != nil {
					t.Fatal(err)
				}
			}
			second := run("prior-second")
			if !second.Correctness || second.Config["workers"] != tc.want {
				t.Fatalf("second measured candidate %+v, want workers=%d", second, tc.want)
			}
		})
	}
}

func TestPriorDoesNotPublishDisqualifiedMeasurement(t *testing.T) {
	svc := NewKnowledgeService()
	r := NewRunner(NewRegistry(t.TempDir(), ""), nil, nil, nil)
	r.SetKnowledgeService(svc)
	r.SetArtifactManager(artifact.NewManager(t.TempDir()))
	c := &optimizer.EvaluatedCandidate{
		Candidate:      &optimizer.Candidate{ID: "c", Config: map[string]interface{}{"p": 1}},
		Evaluation:     &optimizer.Evaluation{Correctness: true, Classification: optimizer.ClassValid, Metrics: map[string]float64{"cost": 2}},
		Qualifications: optimizer.RollbackQualifications(adapter.RollbackAssessment{Verdict: adapter.RollbackUnverified}),
	}
	inputs := optimizer.SelectFrontInputs([]*optimizer.EvaluatedCandidate{c})
	goal := &optimizer.Goal{Minimize: []string{"cost"}}
	report := optimizer.BuildReport(goal, map[string]float64{"cost": 5}, []*optimizer.EvaluatedCandidate{c}, optimizer.ParetoFront(inputs, goal.Minimize))
	report.PriorContext = knowledge.PriorContext{ProgramID: "target", Language: "go", Runtime: "local", Version: "v1", Parameters: []string{"p"}}
	report.ExperimentID = "exp"
	r.persistKnowledgeAndArtifacts("task", "target", report)
	if len(r.artifacts.List()) != 1 || len(svc.ListAll()) != 0 {
		t.Fatal("disqualified measurements may retain artifacts but cannot publish conclusions")
	}
}

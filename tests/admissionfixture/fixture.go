// Package admissionfixture drives the production admission boundaries. Only
// the workload, search proposals and model endpoint are controlled by tests.
package admissionfixture

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/agent"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
)

const Program = "admission-fixture"
const source = "package sample\nfunc value() int { return 1 }\n"

type Target struct {
	adapter.Adapter
	Root, Copy                                           string
	Applies, Builds, Tests, Evaluations, ProtectedWrites int
}

func (*Target) Describe() *adapter.Manifest { return &adapter.Manifest{AdapterID: "fixture"} }
func (*Target) Discover(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (*Target) Inspect(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (*Target) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Parameters: []adapter.ParameterSchema{
		{Name: "width", Scope: "runtime", Type: "integer", Minimum: 1, Maximum: 8},
		{Name: "depth", Scope: "build", Type: "integer", Minimum: 1, Maximum: 8},
	}}, nil
}
func (a *Target) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	a.Applies++
	adapter.ApplyConfig(ctx, cfg)
	return adapter.NewSuccessResult(), nil
}
func (*Target) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *Target) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	if a.Copy != "" && ctx.WorkDir == a.Copy {
		a.Evaluations++
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Metrics: map[string]adapter.MetricValue{
		"latency_ms": {Value: 2},
	}}, nil
}

type sourceTarget struct{ *Target }

func (s sourceTarget) ParseSource(*adapter.Context) (*adapter.Result, error) {
	b, err := os.ReadFile(filepath.Join(s.Root, "sample.go"))
	return &adapter.Result{Status: adapter.StatusSuccess,
		Data: map[string]interface{}{"source": string(b), "file": "sample.go"}}, err
}
func (s sourceTarget) AnalyzeSource(c *adapter.Context) (*adapter.Result, error) {
	return s.ParseSource(c)
}
func (s sourceTarget) LocateHotspots(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"hotspots": []string{"value"}}}, nil
}
func (s sourceTarget) ApplyPatch(c *adapter.Context, patch map[string]interface{}) (*adapter.Result, error) {
	s.Copy = c.WorkDir
	if c.WorkDir == s.Root {
		s.ProtectedWrites++
		return nil, fmt.Errorf("attempted write to protected source")
	}
	code, _ := patch["code"].(string)
	err := os.WriteFile(filepath.Join(c.WorkDir, "sample.go"), []byte("package sample\n"+code+"\n"), 0600)
	return adapter.NewSuccessResult(), err
}
func (s sourceTarget) Build(*adapter.Context) (*adapter.Result, error) {
	s.Builds++
	return adapter.NewSuccessResult(), nil
}
func (s sourceTarget) RunTests(*adapter.Context) (*adapter.Result, error) {
	s.Tests++
	return adapter.NewSuccessResult(), nil
}

type Trial struct {
	Target             *Target
	Counters           *adapter.AdmissionMonitor
	Events             []adapter.AdmissionRejection
	Report             *optimizer.Report
	Err                error
	Claims, ModelCalls int64
}

func Contract() adapter.EvolutionContract {
	return adapter.EvolutionContract{Declared: true, MaxLevel: adapter.LevelL2,
		Scopes: []string{"runtime", "build"}, AllowedChangeTypes: []string{"PARAMETER", "SOURCE"},
		VerificationByLevel: map[string]string{"L1": "verification.l1.default", "L2": "verification.l2.source"}, ApprovalLevel: "approve"}
}

// ModelEndpoint serves one configuration batch per optimizer round.
func ModelEndpoint(t *testing.T, batches [][]map[string]interface{}, calls *atomic.Int64) llm.Resolver {
	t.Helper()
	if len(batches) == 0 {
		t.Fatal("missing optimizer response")
	}
	responses := make([]string, len(batches))
	for i, batch := range batches {
		type proposal struct {
			Config map[string]interface{} `json:"config"`
		}
		items := make([]proposal, len(batch))
		for j, cfg := range batch {
			items[j].Config = cfg
		}
		data, err := json.Marshal(map[string]interface{}{"candidates": items})
		if err != nil {
			t.Fatal(err)
		}
		responses[i] = string(data)
	}
	var next atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		var sys string
		for _, m := range req.Messages {
			if m.Role == "system" {
				sys = m.Content
			}
		}
		var content string
		switch {
		case strings.Contains(sys, "源码优化 Patch"):
			content = `{"function":"value","code":"func value() int { return 2 }"}`
		case strings.Contains(sys, "Analyst Agent"):
			content = `{"findings":[{"observation":"latency","confidence":1}]}`
		case strings.Contains(sys, "Hypothesis Agent"):
			content = `{"hypotheses":[{"hypothesis":"adjust width","confidence":"high"}]}`
		default:
			i := int(next.Add(1) - 1)
			if i >= len(responses) {
				i = len(responses) - 1
			}
			content = responses[i]
		}
		if !strings.Contains(sys, "源码优化 Patch") {
			calls.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"choices": []interface{}{
			map[string]interface{}{"message": map[string]string{"role": "assistant", "content": content}},
		}})
	}))
	t.Cleanup(srv.Close)
	return llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: srv.URL + "/v1", APIKey: "fixture", Model: "fixture", APIFormat: llm.FormatOpenAI,
	}})
}

type searcher struct{}

func (searcher) Propose(*optimizer.SearchSpace, int) []map[string]interface{} {
	return []map[string]interface{}{{"width": 2}}
}

// Run uses the same monitor for a pair when a test needs both the delta for
// this trial and the rejection's cumulative high-water mark.
func Run(t *testing.T, form string, c adapter.EvolutionContract, monitor *adapter.AdmissionMonitor, proposals ...string) *Trial {
	t.Helper()
	if len(proposals) == 0 {
		proposals = []string{"width"}
	}
	a := &Target{Root: t.TempDir()}
	out := &Trial{Target: a, Counters: monitor}
	sink := monitor.Sink
	monitor.Sink = func(e adapter.AdmissionRejection) error {
		out.Events = append(out.Events, e)
		if sink != nil {
			return sink(e)
		}
		return nil
	}
	defer func() { monitor.Sink = sink }()
	actx := &adapter.Context{ProgramID: Program, WorkDir: a.Root, TaskID: "matrix"}
	rs := benchmark.RunSpec{ProgramID: Program, TaskID: actx.TaskID, AdapterID: "fixture"}
	goal := &optimizer.Goal{MaxExperiments: 1, Minimize: []string{"latency_ms"}}
	be := benchmark.NewEngineWithRounds(1)
	frozen := adapter.FreezeContract(c)
	switch form {
	case "F1":
		e := optimizer.NewEngine(a, be, searcher{}, benchmark.Workload{}, rs, frozen)
		e.Admission = monitor
		out.Report, out.Err = e.Run(goal, actx)
	case "F2", "F4", "F5":
		var ad adapter.Adapter = a
		if form == "F5" {
			if err := os.WriteFile(filepath.Join(a.Root, "sample.go"), []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			ad = sourceTarget{a}
		}
		var calls atomic.Int64
		batches := make([][]map[string]interface{}, len(proposals))
		for i, key := range proposals {
			batches[i] = []map[string]interface{}{{key: 2}}
		}
		r := agent.New(ModelEndpoint(t, batches, &calls), ad, be, benchmark.Workload{}, rs, frozen)
		r.Admission = monitor
		r.SetRounds(len(proposals))
		r.SetGenerationLimits(optimizer.GenerationLimits{CandidatesPerRoundMin: 1, CandidatesPerRoundMax: 1, HypothesesMin: 1, HypothesesMax: 1})
		if form == "F5" && proposals[0] == "terminal-ceiling" {
			// Defensive entry at the production terminal boundary. Calling the
			// source stage explicitly keeps its own G1 from masking this probe.
			var evaluated []*optimizer.EvaluatedCandidate
			out.Err = r.RunSourceOptimization(context.Background(), goal, map[string]float64{"latency_ms": 2},
				nil, nil, actx, optimizer.NewCandidateManager(), &evaluated, benchmark.EvalModeOnce)
			return out
		}
		if form == "F2" {
			d, _, url := remote(t)
			r.SetDispatcher(d)
			ctx, cancel := context.WithCancel(context.Background())
			finished := make(chan error, 1)
			remoteAgent := worker.NewAgent(worker.AgentConfig{
				ServerURL: url, WorkerID: "worker", Capabilities: []string{worker.CapRemoteExec},
				PollInterval: time.Millisecond, ResolveAdapter: func(string) (adapter.Adapter, error) {
					return &Target{}, nil
				},
			})
			go func() { finished <- remoteAgent.Run(ctx) }()
			defer func() {
				cancel()
				if err := <-finished; err != nil && ctx.Err() != err {
					t.Errorf("remote worker: %v", err)
				}
			}()
		}
		out.Report, out.Err = r.Run(goal, actx)
		out.ModelCalls = calls.Load()
	case "F3":
		d, client, _ := remote(t)
		input := adapter.ParameterInputs(Program, a.Root, nil, map[string]interface{}{"width": 2})
		input.AdapterID = rs.AdapterID
		p := adapter.FreezeParameters(adapter.AdmissionCandidateID(Program), frozen, map[string]string{"width": "runtime"}, input)
		if adm := adapter.AdmitCandidate(p.Request); adm.Verdict != adapter.VerdictPass {
			t.Fatalf("upstream prescreen failed: %+v", adm)
		}
		if proposals[0] == "high-fact" {
			p.Request.Facts.Level = adapter.LevelL2
			p.Request.Binding = adapter.BindPayload(frozen, p.Request.Facts, p.Execution)
		}
		actx.Candidate = &p
		spec := worker.NewJobSpec(actx, rs, benchmark.Workload{}, 1, worker.DefaultRunRequirements())
		job, err := d.Enqueue(spec)
		if err != nil {
			t.Fatal(err)
		}
		claim, err := client.Claim("worker")
		if err != nil || !claim.Assigned || claim.Spec.JobID != job.Spec.JobID {
			t.Fatalf("claim: %+v, %v", claim, err)
		}
		out.Claims++
		if proposals[0] == "tamper" {
			claim.Spec.Configuration["width"] = 3
		}
		ex := worker.NewExecutor(func(string) (adapter.Adapter, error) { return a, nil })
		// Remote G3 returns its observation over HTTP; the dispatcher owns
		// persistence once the lease has been validated.
		d.AdmissionSink = monitor.Sink
		monitor.Sink = nil
		ex.Admission = monitor
		ret := ex.Execute(*claim.Spec)
		out.Err = ret.Err()
		rep := worker.ResultReport{WorkerID: "worker", JobID: claim.Spec.JobID, LeaseID: claim.Lease.LeaseID,
			Result: ret.Benchmark, Rollback: ret.Rollback, Rejection: ret.Rejection}
		if out.Err != nil {
			rep.Error = out.Err.Error()
		}
		if ack, err := client.ReportResult("worker", rep); err != nil || !ack.Acknowledged {
			t.Fatalf("result acknowledgement=%+v err=%v", ack, err)
		}
	default:
		t.Fatalf("unknown execution form %q", form)
	}
	return out
}

func remote(t *testing.T) (*worker.Dispatcher, *worker.Client, string) {
	t.Helper()
	mgr := worker.NewManager(time.Minute)
	d := worker.NewDispatcher(mgr)
	router := gin.New()
	controlplane.NewWorkerHandler(mgr, d, "").Register(router.Group("/api/v1"))
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	client := worker.NewClient(srv.URL, "")
	_, err := client.Register(worker.RegisterRequest{
		WorkerID:      "worker",
		WorkerVersion: worker.CurrentWorkerVersion,
		Capabilities:  worker.ExecutorCapabilities(worker.CapRemoteExec),
		Resources:     worker.Resources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 4096, MemoryAvailableMB: 4096},
	})
	if err != nil {
		t.Fatal(err)
	}
	return d, client, srv.URL
}

func (r *Trial) RequireEvent(t *testing.T, role, form, code string) adapter.AdmissionRejection {
	t.Helper()
	for _, ev := range r.Events {
		if ev.RoleID == role && ev.FormID == form && ev.Code == code && ev.Stage == role[:2] &&
			ev.CandidateID != "" && ev.Reason != "" && ev.Verdict != adapter.VerdictPass {
			return ev
		}
	}
	t.Fatalf("missing %s/%s/%s, events=%+v err=%v", role, form, code, r.Events, r.Err)
	return adapter.AdmissionRejection{}
}

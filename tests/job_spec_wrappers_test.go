package e2e

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
	fixture "rsi-platform/tests/admissionfixture"
)

func TestJobSpecFourWrappers(t *testing.T) {
	body := fixture.Contract()
	body.Version = 7
	rs := benchmark.RunSpec{ExperimentID: "experiment", TaskID: "task", ProgramID: fixture.Program, AdapterID: "fixture", AdapterVersion: "1"}
	wl := benchmark.Workload{ID: "workload"}
	baseline := map[string]interface{}{"command": "demo", "preset": "stable"}
	execution := adapter.ParameterInputs(rs.ProgramID, t.TempDir(), baseline, map[string]interface{}{"width": 2.0})
	execution.AdapterID, execution.AdapterVersion = rs.AdapterID, rs.AdapterVersion
	frozen, err := adapter.FreezeVerification(body, strings.Repeat("a", 64), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := adapter.FreezeParameters(adapter.AdmissionCandidateID(rs.ProgramID), frozen,
		map[string]string{"width": "runtime"}, execution)
	if verdict := adapter.AdmitCandidate(p.Request); verdict.Verdict != adapter.VerdictPass {
		t.Fatalf("prescreen rejected wrapper fixture: %+v", verdict)
	}
	actx := &adapter.Context{Candidate: &p}

	t.Run("agent_candidateJobSpec", func(t *testing.T) {
		calls := new(atomic.Int64)
		resolver := fixture.ModelEndpoint(t, [][]map[string]interface{}{{{"width": 2}}}, calls)
		checkDispatchedJob(t, resolver, body)
		if calls.Load() == 0 {
			t.Fatal("no model response consumed")
		}
	})
	t.Run("worker_NewJobSpecWithAdapter", func(t *testing.T) {
		spec := worker.NewJobSpecWithAdapter(actx, rs, wl, 1, worker.DefaultRunRequirements(), &fixture.Target{})
		requireJobAdmission(t, spec, p)

		// A different resolved version must remain visible to the G3 digest check.
		changed := rs
		changed.AdapterVersion = "2"
		spec = worker.NewJobSpecWithAdapter(actx, changed, wl, 1, worker.DefaultRunRequirements(), nil)
		requireJobAdmission(t, spec, p)
		if spec.AdapterVersion != changed.AdapterVersion {
			t.Errorf("JobSpec adapter version = %q, resolved %q", spec.AdapterVersion, changed.AdapterVersion)
		}
	})
	t.Run("RegistryJobSpecSource_BuildJobSpecForRun", func(t *testing.T) {
		src := &controlplane.RegistryJobSpecSource{}
		spec, err := src.BuildJobSpecForRun(actx, rs, wl, 1, worker.DefaultRunRequirements(), nil)
		if err != nil {
			t.Fatal(err)
		}
		requireJobAdmission(t, spec, p)
	})
	t.Run("controlplane_remoteJobSpec", func(t *testing.T) {
		checkDispatchedJob(t, nil, body)
	})
	t.Run("json_roundtrip", func(t *testing.T) {
		spec := worker.NewJobSpec(actx, rs, wl, 1, worker.DefaultRunRequirements())
		spec.JobID, spec.IdempotencyKey, spec.Attempt = "job", "job-attempt-1", 1
		data, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{
			"job_id", "idempotency_key", "attempt", "experiment_id", "candidate_id", "task_id", "program_id",
			"adapter_id", "adapter_version", "configuration", "workload", "rounds", "sandbox_limits", "source", "requirements",
			"frozen_contract", "admission_facts", "payload_binding",
		} {
			if _, ok := fields[key]; !ok {
				t.Errorf("JobSpec JSON missing %q", key)
			}
		}
		var decoded worker.JobSpec
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		requireJobAdmission(t, decoded, p)
		if !reflect.DeepEqual(decoded, spec) {
			t.Fatalf("JobSpec JSON round trip changed the job:\n got %+v\nwant %+v", decoded, spec)
		}
	})
}

func requireJobAdmission(t *testing.T, spec worker.JobSpec, p adapter.CandidatePayload) {
	t.Helper()
	value := reflect.ValueOf(spec)
	for _, name := range []string{
		"JobID", "IdempotencyKey", "Attempt", "ExperimentID", "CandidateID", "TaskID", "ProgramID",
		"AdapterID", "AdapterVersion", "Configuration", "Workload", "Rounds", "SandboxLimits", "Source", "Requirements",
	} {
		if !value.FieldByName(name).IsValid() {
			t.Errorf("JobSpec missing original field %q", name)
		}
	}
	if spec.CandidateID != p.ID {
		t.Errorf("JobSpec CandidateID = %q, prescreened %q", spec.CandidateID, p.ID)
	}
	for _, group := range []struct {
		name  string
		want  interface{}
		names []string
	}{
		{"FrozenContract", p.Request.Contract, []string{"Body", "Hash", "Verification", "VerificationHash", "Version"}},
		{"AdmissionFacts", p.Request.Facts, []string{"Kind", "Level", "Targets", "TouchedScopes"}},
		{"PayloadBinding", p.Request.Binding, []string{"ContractHash", "FactsHash", "PayloadHash", "VerificationHash", "Writes"}},
	} {
		field := value.FieldByName(group.name)
		if !field.IsValid() || field.Kind() != reflect.Struct {
			t.Fatalf("JobSpec missing group %s", group.name)
		}
		var names []string
		for i := 0; i < field.NumField(); i++ {
			name := field.Type().Field(i).Name
			names = append(names, name)
			member := field.Field(i)
			if member.IsZero() || (member.Kind() == reflect.Slice && member.Len() == 0) {
				t.Errorf("JobSpec %s.%s is empty", group.name, name)
			}
		}
		slices.Sort(names)
		if !slices.Equal(names, group.names) || !reflect.DeepEqual(field.Interface(), group.want) {
			t.Errorf("JobSpec %s fields %v, want %v\n got %+v\nwant %+v", group.name, names, group.names, field.Interface(), group.want)
		}
	}
}

// Capture G2's own input to ApplyConfiguration before the private wrapper runs.
type wrapperTarget struct {
	*fixture.Target
	prescreened adapter.CandidatePayload
}

func (*wrapperTarget) Describe() *adapter.Manifest {
	return &adapter.Manifest{AdapterID: "fixture", Type: adapter.AdapterTypeLanguage, Language: "go",
		Version: "1", SDKVersion: "1", Capabilities: []string{adapter.CapBenchmark}}
}

func (a *wrapperTarget) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if p := ctx.Candidate; p != nil {
		a.prescreened = *p
		a.prescreened.Execution.Change = p.Execution.Change.Clone()
		a.prescreened.Request.Contract = p.Request.Contract.Clone()
		a.prescreened.Request.Facts = p.Request.Facts.Clone()
		a.prescreened.Request.Binding = p.Request.Binding.Clone()
	}
	return a.Target.ApplyConfiguration(ctx, cfg)
}

// The model runner and the rule runner reach different private wrappers.
// Observe their actual queued jobs without exporting either wrapper for tests.
func checkDispatchedJob(t *testing.T, resolver llm.Resolver, body adapter.EvolutionContract) {
	t.Helper()
	root := t.TempDir()
	target := &wrapperTarget{Target: &fixture.Target{Root: root}}
	adapters := adapter.NewRegistry()
	if err := adapters.Register(target); err != nil {
		t.Fatal(err)
	}
	reg := controlplane.NewRegistryWithAdapters(root, "", adapters, adapter.ProgramDecl{
		ID: fixture.Program, Name: fixture.Program, Language: "go", AdapterID: "fixture", Evolution: body,
	})
	runner := controlplane.NewRunner(reg, resolver, nil, nil)
	mgr := worker.NewManager(time.Minute)
	const id = "wrapper-worker"
	if err := mgr.Register(&worker.Worker{
		ID:            id,
		WorkerVersion: worker.CurrentWorkerVersion,
		Capabilities:  worker.ExecutorCapabilities(worker.CapRemoteExec),
		Resources:     worker.Resources{CPUTotal: 1, CPUAvailable: 1, MemoryTotalMB: 512, MemoryAvailableMB: 512},
	}); err != nil {
		t.Fatal(err)
	}
	d := worker.NewDispatcher(mgr)
	runner.SetDispatcher(d)
	task, err := runner.Create(controlplane.CreateTaskRequest{
		ProgramID: fixture.Program, Rounds: 1, SearchStrategy: "random",
		Goal:             controlplane.Goal{MaxExperiments: 1, Minimize: []string{"latency_ms"}},
		GenerationLimits: optimizer.GenerationLimits{CandidatesPerRoundMin: 1, CandidatesPerRoundMax: 1, HypothesesMin: 1, HypothesesMax: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		spec, lease, claimed, err := d.Claim(id)
		if err != nil {
			t.Fatal(err)
		}
		if claimed {
			prescreened := target.prescreened
			if resolver != nil {
				wire, err := json.Marshal(spec)
				if err != nil {
					t.Fatal(err)
				}
				var received worker.JobSpec
				if err := json.Unmarshal(wire, &received); err != nil {
					t.Fatal(err)
				}
				spec = &received
				requireModelCandidateChange(t, *spec, prescreened)
			}
			out := worker.NewExecutor(func(string) (adapter.Adapter, error) { return &fixture.Target{}, nil }).Execute(*spec)
			rep := worker.ResultReport{WorkerID: id, LeaseID: lease.LeaseID, JobID: spec.JobID,
				Result: out.Benchmark, Rollback: out.Rollback, Rejection: out.Rejection, Facts: out.Failure}
			if err := out.Err(); err != nil {
				rep.Error = err.Error()
			}
			if ack, err := d.Complete(rep); err != nil || !ack.Acknowledged {
				t.Fatalf("job acknowledgement %+v: %v", ack, err)
			}
			requireJobAdmission(t, *spec, prescreened)
		}
		events, _ := runner.EventHistory(task.TaskID)
		for _, event := range events {
			if resolver != nil && (strings.Contains(event.Message, "轮候选生成失败") || strings.Contains(event.Message, "已用规则采样")) {
				t.Fatalf("expected the model proposal to reach dispatch: %s", event.Message)
			}
			switch event.Stage {
			case "FAILED":
				t.Fatalf("task failed: %s", event.Message)
			case "COMPLETED":
				jobs := d.ListJobs(id, "")
				if len(jobs) != 1 {
					t.Fatalf("expected one dispatched candidate, got %d jobs", len(jobs))
				}
				if jobs[0].Status != worker.JobSucceeded {
					t.Fatalf("worker rejected JobSpec: %s", jobs[0].Err)
				}
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timed out waiting for dispatched candidate")
}

func requireModelCandidateChange(t *testing.T, spec worker.JobSpec, candidate adapter.CandidatePayload) {
	t.Helper()
	change := spec.CandidateChange
	frozen := candidate.Execution.Change
	if change == nil || frozen == nil || change.Fingerprint() != frozen.Fingerprint() {
		t.Fatalf("model candidate header lost between G2 and claim: G2=%+v worker=%+v", frozen, change)
	}
	if err := change.Validate(spec.FrozenContract, candidate.Request.Facts, spec.ProgramID); err != nil {
		t.Fatal(err)
	}
	wantEvaluator, err := (&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 1}).EvaluatorConfigID()
	if err != nil {
		t.Fatal(err)
	}
	if change.EvaluatorConfigID != wantEvaluator || !slices.Equal(change.TargetProgramIDs, []string{fixture.Program}) ||
		!slices.Equal(change.Scopes, []string{"runtime"}) || change.DependencyPrerequisites == nil || len(change.DependencyPrerequisites) != 0 {
		t.Fatalf("bindings differ from task, model writes, or adapter declaration: %+v", change)
	}
	cfg, err := json.Marshal(spec.Configuration)
	if err != nil || string(cfg) != `{"width":2}` {
		t.Fatalf("expected the proposed parameter in the worker job: got %s, %v", cfg, err)
	}
}

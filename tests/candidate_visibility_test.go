package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/optimizer"
	fixture "rsi-platform/tests/admissionfixture"
)

type visibilityTarget struct{ *fixture.Target }

func (*visibilityTarget) Describe() *adapter.Manifest {
	return &adapter.Manifest{AdapterID: "visibility", Type: adapter.AdapterTypeLanguage,
		Language: "go", Version: "1", SDKVersion: "1", Capabilities: []string{adapter.CapBenchmark}}
}

// Submit actual model output and query the task timeline via its replay endpoint.
func queryVisibility(t *testing.T, batch []map[string]interface{}) []controlplane.AgentEvent {
	t.Helper()
	root := t.TempDir()
	target := &visibilityTarget{&fixture.Target{Root: root}}
	adapters := adapter.NewRegistry()
	if err := adapters.Register(target); err != nil {
		t.Fatal(err)
	}
	reg := controlplane.NewRegistryWithAdapters(root, "", adapters, adapter.ProgramDecl{
		ID: fixture.Program, Name: fixture.Program, Language: "go", AdapterID: "visibility", Evolution: fixture.Contract(),
	})
	resolver := fixture.ModelEndpoint(t, [][]map[string]interface{}{batch}, new(atomic.Int64))
	runner := controlplane.NewRunner(reg, resolver, nil, nil)
	task, err := runner.Create(controlplane.CreateTaskRequest{
		ProgramID: fixture.Program, Rounds: 1, Goal: controlplane.Goal{MaxExperiments: 1, Minimize: []string{"latency_ms"}},
		GenerationLimits: optimizer.GenerationLimits{CandidatesPerRoundMin: 1, HypothesesMin: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	controlplane.NewTaskEventHandler(nil, runner.EventHistory).Register(router.Group("/api/v1"))
	path := "/api/v1/tasks/" + task.TaskID + "/events"
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var timeline struct{ Events []controlplane.AgentEvent }
		if err := json.Unmarshal(w.Body.Bytes(), &timeline); err != nil || w.Code != http.StatusOK {
			t.Fatalf("task events: HTTP %d, err=%v, body=%s", w.Code, err, w.Body)
		}
		for _, e := range timeline.Events {
			switch e.Stage {
			case "FAILED":
				t.Fatalf("task failed: %s", e.Message)
			case "COMPLETED":
				if task.Report == nil || len(task.Candidates) != 1 || task.Candidates[0].Config["width"] != 2 || target.Applies != 1 {
					t.Fatalf("expected only the first nonempty proposal to run: %+v (applied=%d)", task.Report, target.Applies)
				}
				return timeline.Events
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("task did not produce a terminal event")
	return nil
}

func requireVisibility(t *testing.T, events []controlplane.AgentEvent, stage string, want []string) {
	t.Helper()
	var batchID string
	var got []string
	for _, e := range events {
		v := e.Visibility
		if v == nil || v.Stage != stage {
			continue
		}
		prefix, position, ok := strings.Cut(v.CandidateID, "/model/")
		if !ok || prefix == "" || e.Round != 1 || v.Count != 1 {
			t.Fatalf("invalid proposal identity, round or count: %+v, round=%d", v, e.Round)
		}
		if batchID != "" && prefix != batchID {
			t.Fatalf("one response has multiple batch IDs: %q and %q", batchID, prefix)
		}
		batchID = prefix
		got = append(got, position)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stage %s: recorded model response positions %v, want %v", stage, got, want)
	}
}

func TestFilteredCandidateVisibilityRecord(t *testing.T) {
	t.Run("filtered_ids_and_stage_and_count", func(t *testing.T) {
		events := queryVisibility(t, []map[string]interface{}{nil, {"width": 2}, {}})
		requireVisibility(t, events, "FILTERED", []string{"1", "3"})
	})
}

func TestTruncatedCandidateVisibilityRecord(t *testing.T) {
	t.Run("truncated_ids_and_stage_and_count", func(t *testing.T) {
		events := queryVisibility(t, []map[string]interface{}{{"width": 2}, {}, {"width": 4}, {"width": 4}})
		requireVisibility(t, events, "TRUNCATED", []string{"3", "4"})
	})
}

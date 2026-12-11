package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// agentTestServer 是 Agent 单测的 httptest 服务端（实现 worker 协议四端点）。
type agentTestServer struct {
	mu           sync.Mutex
	registration RegisterRequest
	heartbeats   int
	claims       int
	result       *ResultReport
}

func (s *agentTestServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/workers/register", func(w http.ResponseWriter, r *http.Request) {
		var registration RegisterRequest
		if err := json.NewDecoder(r.Body).Decode(&registration); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.registration = registration
		s.mu.Unlock()
		writeJSON(w, RegisterResponse{Status: "OK", WorkerID: "w-1", LeaseTTLSeconds: 60})
	})
	mux.HandleFunc("/api/v1/workers/w-1/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.heartbeats++
		s.mu.Unlock()
		writeJSON(w, HeartbeatResponse{Status: "OK", WorkerID: "w-1", RenewedLeaseIDs: []string{}})
	})
	mux.HandleFunc("/api/v1/workers/w-1/claim", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.claims++
		n := s.claims
		s.mu.Unlock()
		if n == 1 {
			spec := JobSpec{
				JobID: "job-1", IdempotencyKey: "job-1-attempt-1", Attempt: 1,
				ExperimentID: "exp-1", CandidateID: "cand-1", TaskID: "task-1",
				ProgramID: "go-demo", AdapterID: "go-adapter",
				Configuration: map[string]interface{}{"workers": 1},
				Workload:      benchmark.Workload{ID: "wl-1"},
				Rounds:        1,
				Source:        SourceRef{Type: "local", WorkDir: "/tmp", Command: "/bin/true"},
				Requirements:  Requirements{CPU: 1, MemoryMB: 512, Capabilities: []string{"go"}},
			}
			spec = admittedJob(spec)
			writeJSON(w, ClaimResponse{Assigned: true, Spec: &spec, Lease: &Lease{LeaseID: "lease-1", JobID: "job-1", WorkerID: "w-1"}})
			return
		}
		writeJSON(w, ClaimResponse{Assigned: false})
	})
	mux.HandleFunc("/api/v1/workers/w-1/jobs/job-1/result", func(w http.ResponseWriter, r *http.Request) {
		var rep ResultReport
		_ = json.NewDecoder(r.Body).Decode(&rep)
		s.mu.Lock()
		s.result = &rep
		s.mu.Unlock()
		writeJSON(w, ResultAck{Acknowledged: true})
	})
	return mux
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func TestAgentRunFullLoop(t *testing.T) {
	fa := newFakeAdapter()
	srv := &agentTestServer{}
	ts := httptest.NewServer(srv.handler())
	defer ts.Close()

	cfg := AgentConfig{
		ServerURL:         ts.URL,
		WorkerID:          "w-1",
		Resources:         Resources{CPUTotal: 2, CPUAvailable: 2, MemoryTotalMB: 512, MemoryAvailableMB: 512},
		Capabilities:      []string{"go", CapRemoteExec},
		HeartbeatInterval: 40 * time.Millisecond,
		PollInterval:      20 * time.Millisecond,
		ResolveAdapter:    func(id string) (adapter.Adapter, error) { return fa, nil },
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- NewAgent(cfg).Run(ctx) }()

	// 等待结果回传 + 至少一次心跳。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		gotResult := srv.result != nil
		gotHeartbeat := srv.heartbeats > 0
		srv.mu.Unlock()
		if gotResult && gotHeartbeat {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()

	select {
	case err := <-done:
		if err != nil && err != context.Canceled {
			t.Fatalf("Run 返回错误: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Run 未在取消后退出")
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.registration.WorkerVersion != CurrentWorkerVersion ||
		!hasCapability(srv.registration.Capabilities, prerecheckCapability) ||
		!hasCapability(srv.registration.Capabilities, CapRemoteExec) {
		t.Fatalf("注册协议与执行器能力不符: %+v", srv.registration)
	}
	if srv.heartbeats == 0 {
		t.Fatalf("未心跳")
	}
	if srv.result == nil {
		t.Fatalf("未回传结果")
	}
	if srv.result.JobID != "job-1" || srv.result.LeaseID != "lease-1" {
		t.Fatalf("回传结果错误: %+v", srv.result)
	}
	if srv.result.Result == nil || srv.result.Result.Status != benchmark.StatusCompleted {
		t.Fatalf("回传结果缺少 BenchmarkResult: %+v", srv.result)
	}
}

func TestAgentRegisterFailureReturnsError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer ts.Close()

	cfg := AgentConfig{
		ServerURL:      ts.URL,
		WorkerID:       "w-1",
		ResolveAdapter: func(id string) (adapter.Adapter, error) { return newFakeAdapter(), nil },
	}
	err := NewAgent(cfg).Run(context.Background())
	if err == nil {
		t.Fatalf("注册失败应返回错误")
	}
}

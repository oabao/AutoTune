package controlplane

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/worker"
)

func newWorkerTestHandler(ttl time.Duration, token string) (*worker.Manager, *worker.Dispatcher, http.Handler) {
	mgr := worker.NewManager(ttl)
	d := worker.NewDispatcher(mgr)
	h := NewWorkerHandler(mgr, d, token)
	return mgr, d, h.Handler()
}

func postJSON(t *testing.T, ts *httptest.Server, path, token string, body interface{}) (*http.Response, map[string]interface{}) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode: %v", err)
		}
	}
	req, err := http.NewRequest(http.MethodPost, ts.URL+path, &buf)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("X-Worker-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	var m map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return resp, m
}

func registerRemote(t *testing.T, ts *httptest.Server, id string) {
	t.Helper()
	resp, m := postJSON(t, ts, "/api/v1/workers/register", "", worker.RegisterRequest{
		WorkerID:      id,
		WorkerVersion: worker.CurrentWorkerVersion,
		Resources:     worker.Resources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
		Capabilities:  worker.ExecutorCapabilities("go", worker.CapRemoteExec),
		Labels:        map[string]string{"host": "m1"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("register status = %d body=%v", resp.StatusCode, m)
	}
	if m["lease_ttl_seconds"].(float64) != 60 {
		t.Fatalf("lease_ttl_seconds = %v", m["lease_ttl_seconds"])
	}
}

func TestWorkerHandlerEndToEnd(t *testing.T) {
	mgr, d, h := newWorkerTestHandler(time.Minute, "")
	ts := httptest.NewServer(h)
	defer ts.Close()

	// 1. register（幂等两次）。
	registerRemote(t, ts, "w-1")
	registerRemote(t, ts, "w-1")
	if got, _ := mgr.Get("w-1"); got == nil || got.Status != worker.StatusReady {
		t.Fatalf("register 未生效: %+v", got)
	}

	// 2. heartbeat。
	resp, m := postJSON(t, ts, "/api/v1/workers/w-1/heartbeat", "", worker.HeartbeatRequest{
		Resources: &worker.Resources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
	})
	if resp.StatusCode != http.StatusOK || m["status"] != "OK" {
		t.Fatalf("heartbeat 失败: %d %v", resp.StatusCode, m)
	}

	// 3. claim（无任务 → assigned:false，不扣资源）。
	resp, m = postJSON(t, ts, "/api/v1/workers/w-1/claim", "", nil)
	if resp.StatusCode != http.StatusOK || m["assigned"] != false {
		t.Fatalf("空 claim 应 assigned:false: %d %v", resp.StatusCode, m)
	}
	if w, _ := mgr.Get("w-1"); w.Resources.CPUAvailable != 4 {
		t.Fatalf("空 claim 不应扣资源: %+v", w.Resources)
	}

	// 4. 入队 → claim 领取 → result 回传。
	spec := worker.JobSpec{
		ExperimentID:  "exp-1",
		CandidateID:   "cand-1",
		TaskID:        "task-1",
		ProgramID:     "go-demo",
		AdapterID:     "go-adapter",
		Configuration: map[string]interface{}{"workers": 4},
		Workload:      benchmark.Workload{ID: "wl-1"},
		Rounds:        1,
		Source:        worker.SourceRef{Type: "local", WorkDir: "/tmp", Command: "/bin/true"},
		Requirements:  worker.Requirements{CPU: 1, MemoryMB: 512, Capabilities: []string{"go"}},
	}
	job, err := d.Enqueue(spec)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	resp, m = postJSON(t, ts, "/api/v1/workers/w-1/claim", "", nil)
	if resp.StatusCode != http.StatusOK || m["assigned"] != true {
		t.Fatalf("claim 应 assigned:true: %d %v", resp.StatusCode, m)
	}
	specM := m["spec"].(map[string]interface{})
	leaseM := m["lease"].(map[string]interface{})
	if specM["job_id"] != job.Spec.JobID || specM["adapter_id"] != "go-adapter" {
		t.Fatalf("spec 错误: %v", specM)
	}
	leaseID := leaseM["lease_id"].(string)
	if leaseID == "" {
		t.Fatalf("lease_id 为空")
	}

	// 5. result 回传。
	resultBody := worker.ResultReport{
		WorkerID: "w-1",
		JobID:    job.Spec.JobID,
		LeaseID:  leaseID,
		Attempt:  1,
		Result:   &benchmark.BenchmarkResult{ID: "bench-1", Status: benchmark.StatusCompleted},
	}
	resp, m = postJSON(t, ts, fmt.Sprintf("/api/v1/workers/w-1/jobs/%s/result", job.Spec.JobID), "", resultBody)
	if resp.StatusCode != http.StatusOK || m["acknowledged"] != true || m["duplicate"] != false {
		t.Fatalf("result 回传失败: %d %v", resp.StatusCode, m)
	}
	// 幂等重复回传。
	resp, m = postJSON(t, ts, fmt.Sprintf("/api/v1/workers/w-1/jobs/%s/result", job.Spec.JobID), "", resultBody)
	if resp.StatusCode != http.StatusOK || m["duplicate"] != true {
		t.Fatalf("重复回传应 duplicate: %d %v", resp.StatusCode, m)
	}
	if mgr.ActiveLeaseCount("w-1") != 0 {
		t.Fatalf("lease 应已释放")
	}

	// 6. jobs 只读视图。
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/workers/w-1/jobs", nil)
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET jobs: %v", err)
	}
	defer r2.Body.Close()
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("GET jobs status = %d", r2.StatusCode)
	}
}

func TestWorkerHandlerTokenAuth(t *testing.T) {
	_, _, h := newWorkerTestHandler(time.Minute, "secret")
	ts := httptest.NewServer(h)
	defer ts.Close()

	resp, _ := postJSON(t, ts, "/api/v1/workers/register", "", worker.RegisterRequest{WorkerID: "w-1"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("无 token 应 401，实际 %d", resp.StatusCode)
	}
	resp, _ = postJSON(t, ts, "/api/v1/workers/register", "secret", worker.RegisterRequest{WorkerID: "w-1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("正确 token 应 200，实际 %d", resp.StatusCode)
	}
}

func TestWorkerHandlerUnknownWorkerHeartbeat(t *testing.T) {
	_, _, h := newWorkerTestHandler(time.Minute, "")
	ts := httptest.NewServer(h)
	defer ts.Close()

	resp, m := postJSON(t, ts, "/api/v1/workers/nope/heartbeat", "", worker.HeartbeatRequest{})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("未知 worker heartbeat 应 404，实际 %d %v", resp.StatusCode, m)
	}
}

// P1-3 回归：请求体超过上限应返回 413，而非无界读入内存。
func TestWorkerHandlerBodyTooLarge(t *testing.T) {
	mgr := worker.NewManager(time.Minute)
	d := worker.NewDispatcher(mgr)
	h := NewWorkerHandler(mgr, d, "")
	h.maxBodyBytes = 64 // 测试用极小上限
	ts := httptest.NewServer(h.Handler())
	defer ts.Close()

	body := []byte(fmt.Sprintf(`{"worker_id":%q}`, strings.Repeat("a", 200)))
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/workers/register", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("期望 413，实际 %d", resp.StatusCode)
	}
}

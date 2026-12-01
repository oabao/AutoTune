package worker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rsi-platform/internal/benchmark"
)

func TestClientRegister(t *testing.T) {
	var gotPath, gotToken string
	var gotReq RegisterRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Worker-Token")
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"OK","worker_id":"w-1","lease_ttl_seconds":60}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "secret")
	resp, err := c.Register(RegisterRequest{
		WorkerID:     "w-1",
		Capabilities: []string{"go", CapRemoteExec},
		Labels:       map[string]string{"host": "m1"},
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if gotPath != "/api/v1/workers/register" {
		t.Errorf("path = %q", gotPath)
	}
	if gotToken != "secret" {
		t.Errorf("token = %q", gotToken)
	}
	if gotReq.WorkerID != "w-1" || !hasCapability(gotReq.Capabilities, CapRemoteExec) {
		t.Errorf("req = %+v", gotReq)
	}
	if resp.Status != "OK" || resp.WorkerID != "w-1" || resp.LeaseTTLSeconds != 60 {
		t.Errorf("resp = %+v", resp)
	}
}

func TestClientHeartbeat(t *testing.T) {
	var gotPath string
	var gotRes Resources
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		var req HeartbeatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Resources != nil {
			gotRes = *req.Resources
		}
		_, _ = w.Write([]byte(`{"status":"OK","worker_id":"w-1","renewed_lease_ids":["lease-1"]}`))
	}))
	defer srv.Close()

	res := Resources{CPUTotal: 4, CPUAvailable: 3, MemoryTotalMB: 8192, MemoryAvailableMB: 7000}
	resp, err := NewClient(srv.URL, "").Heartbeat("w-1", &res)
	if err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	if gotPath != "/api/v1/workers/w-1/heartbeat" {
		t.Errorf("path = %q", gotPath)
	}
	if gotRes.CPUAvailable != 3 {
		t.Errorf("resources = %+v", gotRes)
	}
	if len(resp.RenewedLeaseIDs) != 1 || resp.RenewedLeaseIDs[0] != "lease-1" {
		t.Errorf("resp = %+v", resp)
	}
}

func TestClientClaim(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/workers/w-1/claim" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"assigned":false}`))
	}))
	defer srv.Close()

	resp, err := NewClient(srv.URL, "").Claim("w-1")
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if resp.Assigned || resp.Spec != nil || resp.Lease != nil {
		t.Errorf("resp = %+v", resp)
	}
}

func TestClientReportResult(t *testing.T) {
	var gotPath string
	var gotRep ResultReport
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotRep)
		_, _ = w.Write([]byte(`{"acknowledged":true,"duplicate":false}`))
	}))
	defer srv.Close()

	rep := ResultReport{
		WorkerID: "w-1",
		JobID:    "job-1",
		LeaseID:  "lease-1",
		Attempt:  1,
		Result:   &benchmark.BenchmarkResult{ID: "bench-1", Status: benchmark.StatusCompleted},
	}
	ack, err := NewClient(srv.URL, "").ReportResult("w-1", rep)
	if err != nil {
		t.Fatalf("ReportResult: %v", err)
	}
	if gotPath != "/api/v1/workers/w-1/jobs/job-1/result" {
		t.Errorf("path = %q", gotPath)
	}
	if gotRep.LeaseID != "lease-1" || gotRep.Result == nil || gotRep.Result.ID != "bench-1" {
		t.Errorf("rep = %+v", gotRep)
	}
	if !ack.Acknowledged || ack.Duplicate {
		t.Errorf("ack = %+v", ack)
	}
}

func TestClientNon2xxError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"未认证"}`))
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL, "").Claim("w-1")
	if err == nil {
		t.Fatalf("期望非 2xx 返回错误")
	}
	if !strings.Contains(err.Error(), "未认证") {
		t.Errorf("错误信息应包含服务端 error，实际: %v", err)
	}
}

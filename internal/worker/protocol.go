// Worker 控制协议 HTTP JSON 契约（版本化 /api/v1，设计 §3.2）。
//
// register / heartbeat 的请求响应在此定义；claim / result 的领域类型
// （ClaimResponse / ResultReport / ResultAck）定义于 job.go，因为它们是
// Dispatcher 的直接输入输出。
package worker

import "rsi-platform/internal/adapter"

const (
	verificationCapability    = "frozen_verification.v1"
	CurrentWorkerVersion      = 2 // Protocol revision implemented by this executor.
	MinWorkerVersion          = 2 // First worker protocol revision with the G3 precheck.
	prerecheckCapability      = "execution_prerecheck.v1"
	candidateChangeCapability = "candidate_change.v1" // advertised by executors and required by jobs carrying an envelope
)

// ExecutorCapabilities advertises the built-in execution precheck alongside
// configured capabilities. Only the executor adds it, never the registrar.
func ExecutorCapabilities(configured ...string) []string {
	caps := append([]string(nil), configured...)
	if !hasCapability(caps, prerecheckCapability) {
		caps = append(caps, prerecheckCapability)
	}
	if !hasCapability(caps, candidateChangeCapability) {
		caps = append(caps, candidateChangeCapability)
	}
	if !hasCapability(caps, verificationCapability) {
		caps = append(caps, verificationCapability)
	}
	return caps
}

// ForCandidateChange also applies when previewing dispatch before G2 has
// constructed the candidate. Copy before appending to caller-owned requirements.
func (r Requirements) ForCandidateChange() Requirements {
	if !hasCapability(r.Capabilities, candidateChangeCapability) {
		r.Capabilities = append(append([]string(nil), r.Capabilities...), candidateChangeCapability)
	}
	return r
}

// ForVerification keeps older workers eligible for historical jobs.
func (r Requirements) ForVerification(f adapter.FrozenContract) Requirements {
	if f.Verification != nil && !hasCapability(r.Capabilities, verificationCapability) {
		r.Capabilities = append(append([]string(nil), r.Capabilities...), verificationCapability)
	}
	return r
}

// RegisterRequest 是 POST /api/v1/workers/register 的请求体。
type RegisterRequest struct {
	WorkerID      string            `json:"worker_id"`
	WorkerVersion int               `json:"worker_version,omitempty"`
	Resources     Resources         `json:"resources"`
	Capabilities  []string          `json:"capabilities"`
	Labels        map[string]string `json:"labels"`
}

// RegisterResponse 是 register 端点的响应。
type RegisterResponse struct {
	Status           string `json:"status"`
	WorkerID         string `json:"worker_id"`
	LeaseTTLSeconds  int    `json:"lease_ttl_seconds"`
	MinWorkerVersion int    `json:"min_worker_version"`
}

// HeartbeatRequest 是 POST /api/v1/workers/{worker_id}/heartbeat 的请求体。
// resources 可选，用于刷新 worker 资源占用。
type HeartbeatRequest struct {
	Resources *Resources `json:"resources,omitempty"`
}

// HeartbeatResponse 是 heartbeat 端点的响应。
type HeartbeatResponse struct {
	Status          string   `json:"status"`
	WorkerID        string   `json:"worker_id"`
	RenewedLeaseIDs []string `json:"renewed_lease_ids"`
}

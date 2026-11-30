// 分布式执行 Job 模型（Worker 真正分布式执行设计 §3）。
//
// JobSpec 是「一个候选 benchmark 评价」的最小分发单元，两侧（控制面 / worker）
// 共享同一份类型；Result 复用 benchmark.BenchmarkResult，避免镜像 struct 失真。
package worker

import (
	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/sandbox"
)

// JobStatus 是分布式执行 Job 的控制面内存态。
type JobStatus string

const (
	JobPending   JobStatus = "PENDING"
	JobClaimed   JobStatus = "CLAIMED"
	JobSucceeded JobStatus = "SUCCEEDED"
	JobFailed    JobStatus = "FAILED"
)

// SourceRef 描述目标程序如何到达 worker。P0 恒为 "local"（本机共享文件系统），
// P1 增 "bundle"（制品跨机传输）。
type SourceRef struct {
	Type    string `json:"type"`
	WorkDir string `json:"work_dir"`
	Command string `json:"command"`
}

// JobSpec 是分发单元：包含执行一个候选 benchmark 所需的全部上下文。
type JobSpec struct {
	JobID          string                 `json:"job_id,omitempty"`
	IdempotencyKey string                 `json:"idempotency_key,omitempty"`
	Attempt        int                    `json:"attempt,omitempty"`
	ExperimentID   string                 `json:"experiment_id"`
	CandidateID    string                 `json:"candidate_id,omitempty"`
	TaskID         string                 `json:"task_id"`
	ProgramID      string                 `json:"program_id"`
	AdapterID      string                 `json:"adapter_id"` // 真实 manifest AdapterID（如 "go-adapter"）
	AdapterVersion string                 `json:"adapter_version,omitempty"`
	Configuration  map[string]interface{} `json:"configuration,omitempty"` // 已应用的候选配置（不含 command）
	Workload       benchmark.Workload     `json:"workload"`
	Rounds         int                    `json:"rounds"`
	SandboxLimits  sandbox.Limits         `json:"sandbox_limits,omitempty"`
	Source         SourceRef              `json:"source"`
	Requirements   Requirements           `json:"requirements"`
}

// Job 是控制面内存态 Job（队列元素）。done 通道用于等待终端态，不序列化。
type Job struct {
	Spec           JobSpec                    `json:"spec"`
	Status         JobStatus                  `json:"status"`
	WorkerID       string                     `json:"worker_id,omitempty"`
	LeaseID        string                     `json:"lease_id,omitempty"`
	Attempt        int                        `json:"attempt"`
	IdempotencyKey string                     `json:"idempotency_key"`
	Result         *benchmark.BenchmarkResult `json:"result,omitempty"`
	Err            string                     `json:"error,omitempty"`
	done           chan struct{}
}

// ClaimResponse 是 claim 端点的响应。
type ClaimResponse struct {
	Assigned bool     `json:"assigned"`
	Spec     *JobSpec `json:"spec,omitempty"`
	Lease    *Lease   `json:"lease,omitempty"`
}

// ResultReport 是 worker 回传的执行结果。
type ResultReport struct {
	WorkerID       string                     `json:"worker_id"`
	JobID          string                     `json:"job_id"`
	LeaseID        string                     `json:"lease_id"`
	Attempt        int                        `json:"attempt"`
	IdempotencyKey string                     `json:"idempotency_key,omitempty"`
	Result         *benchmark.BenchmarkResult `json:"result,omitempty"`
	Error          string                     `json:"error,omitempty"` // 执行基础设施失败
}

// ResultAck 是 result 端点的幂等应答。
type ResultAck struct {
	Acknowledged bool `json:"acknowledged"`
	Duplicate    bool `json:"duplicate"`
	StaleLease   bool `json:"stale_lease,omitempty"`
}

// NewJobSpec 由执行上下文 + RunSpec 组装分发单元；JobID 留空由 Enqueue 生成。
//
// command 从 actx.Configuration["command"] 提取并写入 Source.Command（目标程序
// 可执行绝对路径），其余配置克隆进 JobSpec.Configuration（幂等快照，不含 command）。
func NewJobSpec(actx *adapter.Context, rs benchmark.RunSpec, wl benchmark.Workload, rounds int, req Requirements) JobSpec {
	spec := JobSpec{
		ExperimentID:   rs.ExperimentID,
		CandidateID:    rs.CandidateID,
		TaskID:         rs.TaskID,
		ProgramID:      rs.ProgramID,
		AdapterID:      rs.AdapterID,
		AdapterVersion: rs.AdapterVersion,
		Workload:       wl,
		Rounds:         rounds,
		SandboxLimits:  sandbox.Limits{TimeoutSeconds: 30},
		Source:         SourceRef{Type: "local"},
		Requirements:   req,
	}
	if actx != nil {
		spec.Source.WorkDir = actx.WorkDir
		if actx.Configuration != nil {
			if cmd, ok := actx.Configuration["command"].(string); ok {
				spec.Source.Command = cmd
			}
			cfg := make(map[string]interface{}, len(actx.Configuration))
			for k, v := range actx.Configuration {
				if k == "command" {
					continue
				}
				cfg[k] = v
			}
			spec.Configuration = cfg
		}
	}
	return spec
}

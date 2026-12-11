// 分布式执行 Job 模型（Worker 真正分布式执行设计 §3）。
//
// JobSpec 是「一个候选 benchmark 评价」的最小分发单元，两侧（控制面 / worker）
// 共享同一份类型；Result 复用 benchmark.BenchmarkResult，避免镜像 struct 失真。
package worker

import (
	"fmt"
	"slices"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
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
	Baseline map[string]interface{} `json:"baseline,omitempty"`
	Type     string                 `json:"type"`
	WorkDir  string                 `json:"work_dir"`
	Command  string                 `json:"command"`
}

// JobSpec 是分发单元：包含执行一个候选 benchmark 所需的全部上下文。
type JobSpec struct {
	Objects model.ObjectRefs `json:"objects"`
	// CandidateChange is bound by the producer and rechecked before worker apply.
	CandidateChange *adapter.CandidateChange `json:"candidate_change,omitempty"`
	FrozenContract  adapter.FrozenContract   `json:"frozen_contract"`
	AdmissionFacts  adapter.AdmissionFacts   `json:"admission_facts"`
	PayloadBinding  adapter.PayloadBinding   `json:"payload_binding"`
	JobID           string                   `json:"job_id,omitempty"`
	IdempotencyKey  string                   `json:"idempotency_key,omitempty"`
	Attempt         int                      `json:"attempt,omitempty"`
	ExperimentID    string                   `json:"experiment_id"`
	CandidateID     string                   `json:"candidate_id,omitempty"`
	TaskID          string                   `json:"task_id"`
	ProgramID       string                   `json:"program_id"`
	AdapterID       string                   `json:"adapter_id"` // 真实 manifest AdapterID（如 "go-adapter"）
	AdapterVersion  string                   `json:"adapter_version,omitempty"`
	Configuration   map[string]interface{}   `json:"configuration,omitempty"` // 已应用的候选配置（不含 command）
	Workload        benchmark.Workload       `json:"workload"`
	Rounds          int                      `json:"rounds"`
	SandboxLimits   sandbox.Limits           `json:"sandbox_limits,omitempty"`
	Source          SourceRef                `json:"source"`
	Requirements    Requirements             `json:"requirements"`
}

// JobAdmission names the prescreened evidence forwarded at a JobSpec boundary.
type JobAdmission struct {
	FrozenContract adapter.FrozenContract
	AdmissionFacts adapter.AdmissionFacts
	PayloadBinding adapter.PayloadBinding
}

// SplitJobCandidate separates the G2 payload from the context used to assemble
// the base job. The outermost wrapper binds the payload once, after resolving
// the adapter that will execute it.
func SplitJobCandidate(ctx *adapter.Context) (*adapter.Context, *adapter.CandidatePayload) {
	if ctx == nil || ctx.Candidate == nil {
		return ctx, nil
	}
	jobCtx := *ctx
	jobCtx.Candidate = nil
	return &jobCtx, ctx.Candidate
}

// Job 是控制面内存态 Job（队列元素）。done 通道用于等待终端态，不序列化。
type Job struct {
	Rejection      *adapter.AdmissionRejection `json:"admission_rejection,omitempty"`
	Spec           JobSpec                     `json:"spec"`
	Status         JobStatus                   `json:"status"`
	WorkerID       string                      `json:"worker_id,omitempty"`
	LeaseID        string                      `json:"lease_id,omitempty"`
	Attempt        int                         `json:"attempt"`
	IdempotencyKey string                      `json:"idempotency_key"`
	Result         *benchmark.BenchmarkResult  `json:"result,omitempty"`
	Err            string                      `json:"error,omitempty"`
	// Facts 是失败的结构化事实（N36）。零值 = 旧 worker。
	//
	// 只活在内存态与 `DispatchAndWait` 之间：**不落库**（N36 §7-4，那要迁移，
	// 而码只在本次任务内用于分类与报告；落库的 Err 文本已保留人读信息）。
	Facts FailureFacts `json:"facts,omitempty"`
	// Rollback 是本次执行带出的回滚事实（见 ResultReport.Rollback）。
	// 与环境状态相关的判定（能否进入评价、是否隔离实例）都以它为依据。
	Rollback RollbackStatus `json:"rollback"`
	done     chan struct{}
}

// ClaimResponse 是 claim 端点的响应。
type ClaimResponse struct {
	Assigned bool     `json:"assigned"`
	Spec     *JobSpec `json:"spec,omitempty"`
	Lease    *Lease   `json:"lease,omitempty"`
}

// ResultReport 是 worker 回传的执行结果。
type ResultReport struct {
	Rejection      *adapter.AdmissionRejection `json:"admission_rejection,omitempty"`
	WorkerID       string                      `json:"worker_id"`
	JobID          string                      `json:"job_id"`
	LeaseID        string                      `json:"lease_id"`
	Attempt        int                         `json:"attempt"`
	IdempotencyKey string                      `json:"idempotency_key,omitempty"`
	Result         *benchmark.BenchmarkResult  `json:"result,omitempty"`
	Error          string                      `json:"error,omitempty"` // 执行基础设施失败（**人读原文，保留**）

	// Facts 是 Error 的**结构化对应物**（N36）。
	//
	// 零值 = 旧 worker：控制面必须退回今天的行为（只看 Error 原文），**不许**产生判定。
	// 这是本协议唯一的兼容规则，也是「零值等价」测试钉住的那一条。
	//
	// 为什么必须与 Error 并行而不是替换：Error 是人读原文（参数名、逐键明细、目标返回的
	// 错误包），N45 §1.3 已把「码（机器读）与原因（人读）不是替代关系」写成硬规则；
	// 而且旧 worker 只填 Error，删它就是直接破兼容。
	Facts FailureFacts `json:"facts,omitempty"`

	// Rollback 是回滚事实，**任何路径都填充**（backlog B5）。
	//
	// 为什么必须放在协议里（而不是只写 worker 日志）：
	//
	//	控制面判定「这份指标能否进入评价」唯一的依据就是本报告。
	//	回滚失败时环境可能仍是候选状态，在脏环境上跑的后续实验
	//	会得到看起来完全正常的性能数字 —— 那是最危险的静默污染。
	//	没有这个字段，worker 侧再小心也无法把事实传出来，
	//	这是**结构上无法传递**，不是「调用方忘了看」。
	Rollback RollbackStatus `json:"rollback"`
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
	objects := slices.Clone(rs.Objects)
	if objects == nil && rs.ProgramID != "" {
		objects = model.ObjectRefs{model.ProgramObject(rs.ProgramID)}
	}
	programID := rs.ProgramID
	if programID == "" && len(objects) == 1 && objects[0].Kind == model.ProgramKind {
		programID = objects[0].ID
	}
	spec := JobSpec{
		Objects:        objects,
		ExperimentID:   rs.ExperimentID,
		CandidateID:    rs.CandidateID,
		TaskID:         rs.TaskID,
		ProgramID:      programID,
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
	if actx != nil && actx.Candidate != nil {
		spec.BindCandidate(actx.Candidate)
	}
	return spec
}

// snapshot detaches the queued evidence from both the producer and the claimer.
func (s JobSpec) snapshot() JobSpec {
	s.Objects = slices.Clone(s.Objects)
	s.Workload.Object = s.Workload.Object.Clone()
	if s.Source.Baseline != nil {
		s.Source.Baseline = adapter.CloneConfiguration(s.Source.Baseline)
	}
	if s.Configuration != nil {
		s.Configuration = adapter.CloneConfiguration(s.Configuration)
	}
	s.Requirements.Capabilities = append([]string(nil), s.Requirements.Capabilities...)
	s.CandidateChange = s.CandidateChange.Clone()
	s.FrozenContract = s.FrozenContract.Clone()
	s.AdmissionFacts = s.AdmissionFacts.Clone()
	s.PayloadBinding = s.PayloadBinding.Clone()
	return s
}

// BindCandidate transfers the prescreened writes and their frozen evidence as one unit.
func (spec *JobSpec) BindCandidate(p *adapter.CandidatePayload) {
	spec.AdapterID = p.Execution.AdapterID
	spec.AdapterVersion = p.Execution.AdapterVersion
	spec.BindCandidateExecution(p, JobAdmission{
		FrozenContract: p.Request.Contract,
		AdmissionFacts: p.Request.Facts,
		PayloadBinding: p.Request.Binding,
	})
}

// BindCandidateExecution snapshots the candidate's execution inputs and the
// evidence supplied by the wrapper. AdapterID and AdapterVersion already name
// the resolved adapter; G3 compares them with the original payload digest.
func (spec *JobSpec) BindCandidateExecution(p *adapter.CandidatePayload, admission JobAdmission) {
	spec.CandidateChange = p.Execution.Change.Clone()
	if spec.CandidateChange != nil {
		spec.Requirements = spec.Requirements.ForCandidateChange()
	}
	spec.CandidateID = p.ID
	// Keep an independently supplied job target for the G3 digest check.
	// An older caller may supply the program only inside the frozen payload.
	if spec.ProgramID == "" && spec.Objects == nil {
		spec.ProgramID = p.Execution.ProgramID
	}
	spec.Configuration = adapter.CloneConfiguration(p.Execution.Configuration)
	spec.Source.WorkDir = p.Execution.WorkDir
	spec.Source.Command = p.Execution.Command
	spec.Source.Baseline = adapter.CloneConfiguration(p.Execution.Baseline)
	spec.FrozenContract = admission.FrozenContract.Clone()
	spec.Requirements = spec.Requirements.ForVerification(spec.FrozenContract)
	spec.AdmissionFacts = admission.AdmissionFacts.Clone()
	spec.PayloadBinding = admission.PayloadBinding.Clone()
}

// bindObjects checks the independent job and workload bindings before scheduling.
func (s *JobSpec) bindObjects() error {
	if s.PayloadBinding.PayloadHash != "" && s.ProgramID == "" && (len(s.Objects) > 0 || s.Workload.Object != nil) {
		return fmt.Errorf("signed job is missing program_id")
	}
	spec := benchmark.RunSpec{Objects: s.Objects, ProgramID: s.ProgramID}
	bound, err := spec.BindExecution(nil, s.Workload, nil)
	if err != nil {
		return err
	}
	s.ProgramID, s.Objects = bound.ProgramID, bound.Objects
	return nil
}

package controlplane

import (
	"fmt"
	"time"
)

// 本文件是 ①-A 节点 12-20（能力验证阶段）的公共契约。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 12-20
//
// 两条铁律：
//
//	1. 验证节点必须产生**可复核的真实执行证据** —— 静态发现已由 6-11 完成。
//	2. 控制面禁止直接 exec.Command / 调 Adapter / 启 Sandbox，
//	   所有真实执行经 Worker 队列（ValidationJobSpec）。
//
// 第 2 条是架构边界，不是风格偏好：
//
//	控制面进程通常跑在无沙箱、有网络、权限较高的机器上。
//	让它直接拉起用户程序，等于把「程序可以做什么」的边界交给了
//	一个没有隔离的执行环境 —— 一次失控的构建就能拿到控制面全部权限。

// 验证节点 id 的固定顺序。
//
// 顺序不是随便排的：
//
//	12 构建 → 13 激活 → 14 启动 → 15 就绪
//	  没有构建产物就无法激活，没有激活就无法启动，没有启动谈不上就绪
//	16 参数生效、17 测试、18 正确性 都要求「程序能跑起来」之后
//	19 依赖摸底需要有可执行的负载入口
//	20 回滚验证必须最后：它要验证整条链路都能回退
var validationNodeOrder = []AccessNodeID{
	AccessNodeVerifyBuild,
	AccessNodeVerifyActivate,
	AccessNodeVerifyStart,
	AccessNodeVerifyReady,
	AccessNodeVerifyParams,
	AccessNodeVerifyTests,
	AccessNodeVerifyCorrectness,
	AccessNodeCheckDepCapacity,
	AccessNodeVerifyRollback,
}

// ValidationNodeOrder 返回验证节点的固定顺序（副本）。
func ValidationNodeOrder() []AccessNodeID {
	out := make([]AccessNodeID, len(validationNodeOrder))
	copy(out, validationNodeOrder)
	return out
}

// 验证操作类型。
const (
	ValidationOpBuild       = "BUILD"
	ValidationOpActivate    = "ACTIVATE"
	ValidationOpStart       = "START"
	ValidationOpReady       = "READY"
	ValidationOpParams      = "PARAMS"
	ValidationOpTests       = "TESTS"
	ValidationOpCorrectness = "CORRECTNESS"
	ValidationOpDependency  = "DEPENDENCY"
	ValidationOpRollback    = "ROLLBACK"
)

// ValidationJobSpec 是发给 Worker 的验证任务描述。
//
// 为什么单独定义而不复用 worker.JobSpec：
//
//	worker.JobSpec 面向「跑一次优化实验」，
//	验证任务只做「在受控条件下跑一次程序并采集证据」，
//	两者字段差异大（验证不需要候选、需要 Operation 与 AccessRun 关联）。
//	强行复用会让 JobSpec 变成两种语义的并集，读代码的人分不清哪个字段为谁服务。
type ValidationJobSpec struct {
	JobID string `json:"job_id"`
	// AccessRunID 关联到接入运行，供幂等与审计。
	AccessRunID string `json:"access_run_id"`
	// Node 是节点序号（12-20），用于结果映射与排障。
	Node int `json:"node"`
	// Operation 是验证操作类型（见 ValidationOp* 常量）。
	Operation string `json:"operation"`
	// WorkDir 是工作区路径（必须在节点 5 建立的 root 内）。
	WorkDir string `json:"work_dir"`
	// WorkerID / LeaseID 是执行边界，由节点 3 的绑定提供。
	WorkerID string `json:"worker_id"`
	LeaseID  string `json:"lease_id"`
	// Input 是操作相关的输入（JSON 序列化后的参数）。
	Input map[string]any `json:"input,omitempty"`
	// TimeoutSeconds 是本次执行的上限。
	TimeoutSeconds int `json:"timeout_seconds"`
}

// Validate 检查请求完整性。
//
// 在控制面就拦掉缺字段的请求：发给 Worker 后才发现缺字段，
// Worker 侧的错误信息通常只有一行「invalid input」，
// 排查要跨进程翻日志。
func (s ValidationJobSpec) Validate() error {
	if s.JobID == "" {
		return fmt.Errorf("缺少 JobID")
	}
	if s.AccessRunID == "" {
		return fmt.Errorf("缺少 AccessRunID：无法关联到接入运行，幂等与审计都会失效")
	}
	if s.Operation == "" {
		return fmt.Errorf("缺少 Operation")
	}
	if s.Node < 12 || s.Node > 20 {
		return fmt.Errorf("Node 应在 12-20 之间，实际 %d", s.Node)
	}
	if s.WorkDir == "" {
		return fmt.Errorf("缺少 WorkDir")
	}
	if s.WorkerID == "" || s.LeaseID == "" {
		return fmt.Errorf("缺少 WorkerID 或 LeaseID：验证必须在已绑定的执行边界内进行")
	}
	return nil
}

// ValidationResult 是单个验证节点的结果。
//
// 比 NodeResult 多带执行环境信息（WorkerID / LeaseID / EnvFingerprint）：
// 节点 21 要做 Hash 校验、节点 22 要冻结契约，
// 它们得能回答「这次验证在哪台机器、哪个沙箱、什么资源限制下跑的」。
// 缺了这些，冻结出来的契约无法追溯执行环境。
type ValidationResult struct {
	Node   int        `json:"node"`
	Status NodeStatus `json:"status"`
	// Code 是机器可读的阻断/失败码。BLOCKED 时必填。
	Code   string `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`

	// WorkerID / LeaseID / EnvFingerprint 是执行边界证据。
	WorkerID       string `json:"worker_id,omitempty"`
	LeaseID        string `json:"lease_id,omitempty"`
	EnvFingerprint string `json:"env_fingerprint,omitempty"`

	// Evidence 是本次验证采集的证据（日志、探活记录、指标、hash）。
	Evidence []EvidenceRef `json:"evidence,omitempty"`

	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
}

// ValidationOutput 是验证节点执行器的产出包装。
type ValidationOutput struct {
	Result ValidationResult `json:"result"`
	// Payload 是节点特有的结构化产物（如 BuildVerification）。
	Payload any `json:"payload,omitempty"`
}

// ValidationState 是验证阶段累积的状态。
type ValidationState struct {
	// Results 按节点序号索引的结果。
	//
	// 用 map 而非切片：节点可能乱序完成（未来并行时），
	// 且按序号查找是主要访问模式。
	Results map[int]ValidationResult `json:"results"`

	// ParameterResults 是节点 16 的参数验证结果（按参数名索引）。
	//
	// 单独存而非塞进 Results：节点 16 的产物是「多个参数的判定」，
	// 不是一个整体结论。混在一起会让 ValidatedParameters 无法查询。
	ParameterResults map[string]ParameterVerification `json:"parameter_results,omitempty"`

	// Correctness 是节点 18 的稳定性结论。
	Correctness CorrectnessVerification `json:"correctness,omitempty"`

	// WorkPoint 是节点 19 确认的稳定工作点。
	//
	// 节点 23 采集基线必须复用它，不得重新摸底 ——
	// 两次摸底得到不同工作点，基线与后续实验就不可比。
	WorkPoint *WorkPoint `json:"work_point,omitempty"`
}

// Get 取某节点的结果。
func (s *ValidationState) Get(node int) (ValidationResult, bool) {
	if s == nil || s.Results == nil {
		return ValidationResult{}, false
	}
	r, ok := s.Results[node]
	return r, ok
}

// applyValidationOutputLocked 把验证结果写入上下文（调用方须持锁）。
//
// 只记录 DONE / SKIPPED / BLOCKED：
//
//	FAILED 的性质是「执行中断」，此时采集到的证据是半截的
//	（比如构建跑到一半挂了，产物 hash 是没有意义的）。
//	把它当可用产物会让节点 13 拿到一个不完整的制品继续往下走。
func (r *accessRun) applyValidationOutputLocked(v ValidationOutput) {
	if r.ctx.Validation == nil {
		r.ctx.Validation = &ValidationState{Results: map[int]ValidationResult{}}
	}
	if r.ctx.Validation.Results == nil {
		r.ctx.Validation.Results = map[int]ValidationResult{}
	}
	switch v.Result.Status {
	case NodeStatusDone, NodeStatusSkipped, NodeStatusBlocked:
		r.ctx.Validation.Results[v.Result.Node] = v.Result
	}

	// 各节点的结构化产物分别落位。
	//
	// 与 Results 分开存：Results 是「这个节点成没成」，
	// Payload 是「它算出了什么」。合并会让查询方
	// 每次都要断言 Payload 的类型，且类型断言失败时静默丢数据。
	switch pl := v.Payload.(type) {
	case VerifyParamsOutput:
		if r.ctx.Validation.ParameterResults == nil {
			r.ctx.Validation.ParameterResults = map[string]ParameterVerification{}
		}
		for _, p := range pl.Verified {
			r.ctx.Validation.ParameterResults[p.ParameterID] = p
		}
	case CorrectnessVerification:
		r.ctx.Validation.Correctness = pl
	case BaselineOutput:
		r.ctx.Baseline = &pl.Baseline
	case EnterEvolutionOutput:
		e := pl.Entry
		r.ctx.EvolutionEntry = &e
	case FreezeContractOutput:
		r.ctx.FrozenContract = &pl.Frozen
		// 审批记录必须一并落位：节点 24 的 CanEnterEvolution 会检查它。
		// 只在 FrozenContract 里存审批人是不够的 ——
		// 「有没有被批准」是独立事实，不该从「有冻结契约」推断。
		r.ctx.ContractApproval = &ContractApproval{
			Status:       ContractApprovalApproved,
			ContractHash: pl.Frozen.ContractHash,
			ApprovedBy:   pl.Frozen.ApprovedBy,
			ApprovedAt:   pl.Frozen.ApprovedAt,
		}
	case VerifyHashOutput:
		r.ctx.ContractHashes = pl.Hashes
	case WorkPoint:
		// 只保存稳定工作点：不稳定的一堆数字对节点 23 没有意义
		if pl.Stable {
			wp := pl
			r.ctx.Validation.WorkPoint = &wp
		}
	}
}

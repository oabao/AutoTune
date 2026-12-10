package controlplane

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"rsi-platform/internal/worker"
)

// 本文件实现 ①-A 节点 3：绑定 Agent/Worker/Sandbox。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 3「执行边界」
//
// 最重要的约束（不做第二套租约）——
//
// worker.Manager 已有 Assign/RenewLease/ReleaseLease，负责 CPU/内存扣减与过期回收。
// 若节点 3 自己再记一份资源量，取消时必然出现两种错误之一：
//
//	释放两遍 → 可用资源虚增 → 后续任务被派给实际已满的 Worker → 抢占、超时
//	一遍都没释放 → Worker 永久被占满 → 整个平台可用容量慢慢耗尽
//
// 所以节点 3 只做两件事：
//  1. 选一个满足条件的 Worker（这是 controlplane 的调度职责）
//  2. 通过 worker.Manager.Assign 创建真实租约；BindingRecord 只持引用

// CodeCapabilityMissing 表示没有任何 Worker 具备所需能力。
//
// 与「资源不足」区分：能力缺失重试无用，必须加 Worker 或改需求。
const CodeCapabilityMissing = "CAPABILITY_MISSING"

// CodeNoWorkerAvailable 表示暂时没有可用 Worker（忙/离线/资源不够）。
//
// 可重试：等 Worker 释放资源后再试能成。
const CodeNoWorkerAvailable = "NO_WORKER_AVAILABLE"

// CodeEnvironmentMissing 表示未登记环境直接绑定。
const CodeEnvironmentMissing = "ENVIRONMENT_MISSING"

// BindAgentInput 是「绑定 Agent/Worker/Sandbox」节点的输入。
type BindAgentInput struct {
	// Manager 是 Worker 注册表与租约管理器。
	//
	// 通过入参注入而非包级单例：测试能建独立 manager，
	// 生产由 bootstrap 组装后传入，也避免 controlplane 持有全局可变状态。
	Manager *worker.Manager

	Requirements worker.Requirements

	// AccessRunID 用作租约的 JobID。
	//
	// 用接入运行 ID 而非随机 job：租约与接入运行一一对应，
	// 清理时能按 AccessRunID 精确找回「这次接入占用过哪些租约」。
	AccessRunID string

	// Affinity 是必需的 Worker 标签（如 zone / rack / arch）。
	//
	// 不是「加分项」而是硬条件：
	// 实验结论可比的前提是环境同构，把候选跑到不同架构的机器上，
	// 数字差异可能来自硬件而不是变更本身。
	Affinity map[string]string

	// SandboxID 若已预先创建，直接绑定。
	SandboxID string
}

// BindAgentOutput 是节点 3 的产出。
type BindAgentOutput struct {
	Binding BindingRecord `json:"binding"`
}

// selectWorker 按条件挑选 Worker。
//
// 返回 (选中的 Worker, 是否仅因资源/状态不足而失败)。
// 后者用于区分 FAILED（可重试）与 BLOCKED（重试无用）。
//
// 选择策略：满足条件的 Worker 中，选**剩余资源最贴合需求**的那个
// （best-fit，按剩余 CPU 升序）。
//
// 为什么不用 first-fit 或随机：
//
//	大机器被小任务占满后，后面真正需要大机器的任务无机器可用。
//	best-fit 让「刚好够用」的机器承担小任务，把大机器留出来。
//	这是调度里的经典结论，不是偏好问题。
func selectWorker(mgr *worker.Manager, req worker.Requirements, affinity map[string]string) (*worker.Worker, bool) {
	all := mgr.List()

	// 一个 Worker 都没有时，不能断言「能力缺失」——
	// 集群空着和集群有能力不足是两件事：
	//   集群空 → 等 Worker 上线就能跑（FAILED，可重试）
	//   有能力但不够 → 加机器也没用，要换能力声明（BLOCKED）
	// 若这里返回 false，空集群会被判成 BLOCKED，
	// 运维看到「阻断」会去翻能力配置，而实际只是没启动 Worker。
	if len(all) == 0 {
		return nil, true
	}

	var candidates []*worker.Worker
	capabilityExistsSomewhere := len(req.Capabilities) == 0

	for _, w := range all {
		// 状态过滤：OFFLINE / UNHEALTHY 一律不选。
		//
		// 只看资源不看状态，会把任务派给死节点然后等超时才失败 ——
		// 那段时间整个实验空转，统计上表现为「环境无效」，很难归因。
		if w.Status != worker.StatusReady && w.Status != worker.StatusBusy {
			continue
		}

		// 能力过滤
		if w.CheckClaimProtocol() != nil {
			continue
		}
		capOK := true
		for _, want := range req.Capabilities {
			if !hasCap(w.Capabilities, want) {
				capOK = false
				break
			}
		}
		if !capOK {
			continue
		}
		// 只要有一个 Worker 具备全部所需能力，就不算「能力缺失」
		if len(req.Capabilities) > 0 {
			capabilityExistsSomewhere = true
		}

		// 亲和性过滤
		if !matchesAffinity(w.Labels, affinity) {
			continue
		}

		// 资源过滤
		if w.Resources.CPUAvailable < req.CPU || w.Resources.MemoryAvailableMB < req.MemoryMB {
			continue
		}

		candidates = append(candidates, w)
	}

	if len(candidates) == 0 {
		return nil, capabilityExistsSomewhere
	}

	// best-fit：剩余 CPU 最少的优先（最贴合），相同则内存少的优先，最后按 ID 保证确定性。
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Resources.CPUAvailable != candidates[j].Resources.CPUAvailable {
			return candidates[i].Resources.CPUAvailable < candidates[j].Resources.CPUAvailable
		}
		if candidates[i].Resources.MemoryAvailableMB != candidates[j].Resources.MemoryAvailableMB {
			return candidates[i].Resources.MemoryAvailableMB < candidates[j].Resources.MemoryAvailableMB
		}
		// 按 ID 兜底：没有这条，两个资源完全相同的 Worker 选中结果不稳定，
		// 而实验要求可复现 —— 同一输入应选同一个 Worker。
		return candidates[i].ID < candidates[j].ID
	})

	return candidates[0], true
}

// hasCap 判断 Worker 是否声明某能力（大小写不敏感）。
func hasCap(caps []string, want string) bool {
	w := strings.ToLower(strings.TrimSpace(want))
	for _, c := range caps {
		if strings.ToLower(strings.TrimSpace(c)) == w {
			return true
		}
	}
	return false
}

// matchesAffinity 判断 Worker 标签是否满足全部亲和性要求。
func matchesAffinity(labels, affinity map[string]string) bool {
	for k, want := range affinity {
		if labels[k] != want {
			return false
		}
	}
	return true
}

// runBindAgentNode 是节点 3 的执行器。
func runBindAgentNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "BIND_INPUT_MISSING",
			Reason: "绑定节点缺少输入",
		}, fmt.Errorf("绑定节点缺少输入")
	}

	in, ok := input.Payload.(*BindAgentInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "BIND_INPUT_TYPE",
			Reason: "绑定节点输入类型错误：期望 *BindAgentInput",
		}, fmt.Errorf("绑定节点输入类型错误：期望 *BindAgentInput")
	}
	if in.Manager == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "BIND_NO_MANAGER",
			Reason: "绑定节点缺少 Worker 管理器",
		}, fmt.Errorf("绑定节点缺少 Worker 管理器")
	}

	// 前序约束：必须先登记环境。
	//
	// 不知道目标环境就选 Worker，可能选到 OS/架构不匹配的机器。
	// 实验结论可比的前提是环境同构 —— 把候选跑到不同架构上，
	// 数字差异可能来自硬件而不是变更本身。
	if input.Context == nil || input.Context.Environment.Fingerprint == "" {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeEnvironmentMissing,
			Reason: "未登记环境（或环境指纹为空）：绑定 Worker 前必须先确认目标环境",
		}, fmt.Errorf("未登记环境：绑定 Worker 前必须先确认目标环境")
	}

	if in.Requirements.CPU <= 0 {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "BIND_REQ_CPU_INVALID",
			Reason: fmt.Sprintf("所需 CPU 必须为正，实际 %d", in.Requirements.CPU),
		}, fmt.Errorf("所需 CPU 必须为正，实际 %d", in.Requirements.CPU)
	}

	w, capabilityOk := selectWorker(in.Manager, in.Requirements, in.Affinity)
	if w == nil {
		if !capabilityOk {
			// 能力缺失：重试无用。运维需要加 Worker 或改需求，
			// 报「失败」会让人反复重试而不去补能力。
			return NodeResult{
				Status: NodeStatusBlocked,
				Code:   CodeCapabilityMissing,
				Reason: fmt.Sprintf("没有任何 Worker 具备所需能力 %v", in.Requirements.Capabilities),
			}, fmt.Errorf("没有任何 Worker 具备所需能力 %v", in.Requirements.Capabilities)
		}
		// 资源/状态不足：等 Worker 释放后重试能成
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   CodeNoWorkerAvailable,
			Reason: fmt.Sprintf("暂无满足条件（CPU=%d 内存=%dMB 亲和=%v）的可用 Worker，可重试",
				in.Requirements.CPU, in.Requirements.MemoryMB, in.Affinity),
		}, fmt.Errorf("暂无满足条件的可用 Worker")
	}

	// 通过 worker.Manager 创建真实租约。
	//
	// 这是唯一的资源扣减点。节点 3 自己不记 CPU/内存，
	// 避免出现「接入层记一份、执行层记一份」的双重扣减。
	lease, err := in.Manager.Assign(w.ID, in.AccessRunID, in.Requirements)
	if err != nil {
		// Assign 内部会再做一次能力/资源校验（并发下状态可能已变），
		// 这里把它的错误原样映射为可重试失败。
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   CodeNoWorkerAvailable,
			Reason: fmt.Sprintf("向 Worker %s 申请租约失败：%v", w.ID, err),
		}, err
	}

	binding := BindingRecord{
		WorkerID:     w.ID,
		SandboxID:    in.SandboxID,
		LeaseID:      lease.LeaseID,
		LeaseKind:    "worker_assign",
		ExpiresAt:    lease.ExpiresAt,
		Generation:   1,
		Capabilities: append([]string(nil), w.Capabilities...),
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: BindAgentOutput{Binding: binding},
	}, nil
}

// BindingLeaseValid 判断绑定指向的租约是否仍然有效。
//
// 用途：崩溃恢复后从库里读回 BindingRecord，
// 必须核对租约是否还存在 —— 带着一个已被回收的租约继续执行，
// 会以为资源还在，实际早被别的任务占用。
func BindingLeaseValid(mgr *worker.Manager, b BindingRecord) bool {
	if mgr == nil || b.LeaseID == "" || b.WorkerID == "" {
		return false
	}
	for _, l := range mgr.LeasesForWorker(b.WorkerID) {
		if l.LeaseID == b.LeaseID {
			// 顺带核对是否过期：manager 的回收是周期性的，
			// 两次回收之间可能还留着已过期但未清理的租约。
			return time.Now().Before(l.ExpiresAt)
		}
	}
	return false
}

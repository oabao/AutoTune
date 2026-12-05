package controlplane

import (
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ①-A 节点 6-7：能力发现（构建、生命周期）。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 6-7
//
// 核心模型（codex 定案）：
//
//	CapabilityProfile = Adapter 的**声明**（输入契约）
//	DiscoveryResult   = 本次 AccessRun 的**发现事实 + 证据 + 仲裁**
//
// 两者不可互相覆盖。为什么这条铁律重要：
//
//	若允许「发现」直接改写「声明」，Adapter 声称 build=NONE 却实际有源码时，
//	系统会静默按 SOURCE 走 —— 声明错误被隐藏，直到某天构建失败才发现。
//
// 仲裁公式：
//
//	Effective = 声明 ∩ 已观测且可证明
//
// 但「声明 NONE 而观测到能力」必须记 CONFLICT 并阻断，
// 不能因为交集是 NONE 就静默继续 —— 交集正确不代表过程正确。

// DiscoveryStatus 是单个能力的发现状态。
type DiscoveryStatus string

const (
	// DiscoveryConfirmed 表示声明与观测一致。
	DiscoveryConfirmed DiscoveryStatus = "CONFIRMED"
	// DiscoveryLimited 表示声明强于观测：允许继续，但 Effective 不得超过观测。
	DiscoveryLimited DiscoveryStatus = "LIMITED_OBSERVATION"
	// DiscoveryConflict 表示声明与观测矛盾：必须人工介入，不可静默覆盖。
	DiscoveryConflict DiscoveryStatus = "CONFLICT"
	// DiscoveryUnavailable 表示能力声明了但实际不可用。
	DiscoveryUnavailable DiscoveryStatus = "UNAVAILABLE"
	// DiscoverySkipped 表示按设计跳过（如无外部依赖时的依赖发现）。
	DiscoverySkipped DiscoveryStatus = "SKIPPED"
)

// 发现阶段的错误码。
const (
	// CodeDiscoveryConflict 表示声明与观测冲突。
	CodeDiscoveryConflict = "DISCOVERY_CAPABILITY_CONFLICT"
	// CodeDiscoveryInsufficient 表示证据不足且当前路径必需该能力。
	CodeDiscoveryInsufficient = "DISCOVERY_INSUFFICIENT_EVIDENCE"
	// CodeMissingReadyCriteria 表示常驻服务缺就绪判据。
	CodeMissingReadyCriteria = "MISSING_READY_CRITERIA"
	// CodeWorkspaceMissing 表示未建工作区就发现。
	CodeWorkspaceMissing = "WORKSPACE_MISSING"
)

// EvidenceRef 是一条发现证据。
//
// 为什么每条证据要带 Hash：
// 节点 21 要做到「证明当时用的环境和依赖是什么」。
// 只有 URI 没有 Hash，无法证明证据内容没被换过。
type EvidenceRef struct {
	// Kind 是证据类型：manifest / source / config / runtime / test / benchmark。
	Kind string `json:"kind"`
	URI  string `json:"uri"`
	// SHA256 是证据内容摘要（可空，表示尚未计算）。
	SHA256 string `json:"sha256,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// DiscoveryFact 是单个能力的发现结论。
type DiscoveryFact struct {
	// Capability 是能力名（如 "build" / "lifecycle"）。
	Capability string `json:"capability"`
	// Declared 是 Adapter 声明的值。
	//
	// 必须保留：审计要回答「当时 Adapter 怎么声明的」。
	// 只留 Effective 的话，CONFLICT 记录失去对照基准。
	Declared string `json:"declared"`
	// Observed 是实际观测到的值。
	Observed string `json:"observed"`
	// Effective 是最终生效值（= 声明 ∩ 观测）。
	//
	// 后续节点 12-20 只用它，不再看 Declared/Observed。
	Effective string `json:"effective"`
	// Status 是仲裁结果。
	Status DiscoveryStatus `json:"status"`
	// Evidence 是支撑该结论的证据。
	Evidence []EvidenceRef `json:"evidence,omitempty"`
	// Reason 是给人看的说明（冲突时必须说清双方取值）。
	Reason string `json:"reason,omitempty"`
}

// BuildEntry 是一个构建或制品获取入口。
type BuildEntry struct {
	// Kind 如 makefile / go-mod / cargo / dockerfile / oci-image / tarball。
	Kind string `json:"kind"`
	// Path 是入口路径或制品引用。
	Path string `json:"path"`
	// Target 是具体目标（如 make 的 target 名）。
	Target string `json:"target,omitempty"`
}

// BuildDiscovery 是节点 6 的产出。
type BuildDiscovery struct {
	Fact        DiscoveryFact `json:"fact"`
	EntryPoints []BuildEntry  `json:"entry_points,omitempty"`
}

// ExecutionEntry 是一个执行入口（启动/停止）。
type ExecutionEntry struct {
	// Kind 如 http-server / cli / worker / signal。
	Kind string `json:"kind"`
	// Command 是启动/停止命令。
	Command string `json:"command"`
	// Args 是附加参数。
	Args []string `json:"args,omitempty"`
}

// ReadyCriteria 是就绪判据。
//
// 常驻服务没有就绪判据，节点 15 只能靠 sleep 猜，
// 实验数据会被启动时间污染（同一候选两次跑出不同数字）。
type ReadyCriteria struct {
	// Kind 如 http / tcp / exec / log。
	Kind string `json:"kind"`
	// Path 是 HTTP 探活路径（Kind=http 时用）。
	Path string `json:"path,omitempty"`
	// Port 是探活端口。
	Port int `json:"port,omitempty"`
	// TimeoutSeconds 是等待上限。
	TimeoutSeconds int `json:"timeout_seconds"`
}

// LifecycleDiscovery 是节点 7 的产出。
type LifecycleDiscovery struct {
	Fact   DiscoveryFact `json:"fact"`
	Start  *ExecutionEntry `json:"start,omitempty"`
	Stop   *ExecutionEntry `json:"stop,omitempty"`
	Ready  *ReadyCriteria  `json:"ready,omitempty"`
	// NeedsReadyWait 表示是否需要等待就绪才能开始测量。
	//
	// LONG_RUNNING 必须为 true；ONE_SHOT 必须为 false。
	NeedsReadyWait bool `json:"needs_ready_wait"`
	// Executable 表示是否存在可执行路径。
	//
	// lifecycle=NONE 时为 false —— 没有执行路径就没有可测量的效果，
	// 任何「优化」都无法验证，必须阻断（记录到 Blockers）。
	Executable bool `json:"executable"`
}

// DiscoveryBlocker 是一条发现阶段的阻断记录。
type DiscoveryBlocker struct {
	Code   string `json:"code"`
	Node   string `json:"node"`
	Reason string `json:"reason"`
}

// DiscoveryResult 是节点 6-11 汇聚的发现结果。
//
// 按节点拆分子结构，而不是平铺：
// 每个节点产出不同类型的证据与门禁结果，
// 平铺会让「这个字段是哪个节点产的」变得需要靠命名猜。
type DiscoveryResult struct {
	Version string `json:"version"`

	Build      BuildDiscovery      `json:"build"`
	Lifecycle  LifecycleDiscovery  `json:"lifecycle"`
	Parameters ParameterDiscovery  `json:"parameters"`
	Dependency DependencyDiscovery `json:"dependency"`
	Tests      TestDiscovery       `json:"tests"`
	Rollback   RollbackDiscovery   `json:"rollback"`

	// Blockers 是发现阶段累积的阻断原因。
	//
	// 不直接阻断流程的原因：有些能力缺失（如 lifecycle=NONE）
	// 在发现阶段是「已知事实」，要等到节点 12-20 才判定是否致命。
	// 但必须记录下来 —— 静默跳过等于把问题拖到后面更难查的地方。
	Blockers []DiscoveryBlocker `json:"blockers,omitempty"`
}

// discoveryVersion 是发现结果的结构版本，参与 Hash。
const discoveryVersion = "rsi-discovery-v1"

// ============================================================
// 仲裁
// ============================================================

// arbitrate 按固定规则仲裁「声明 vs 观测」。
//
// 规则表（codex 定案）：
//
//	声明 == 观测                → CONFIRMED，Effective = 声明
//	声明 != NONE，观测 == NONE  → LIMITED，Effective = 观测（不得超观测）
//	声明 == NONE，观测 != NONE  → CONFLICT，**阻断**
//	其他不一致                  → CONFLICT，阻断
//
// 第三条是关键：不能因为「交集是 NONE」就静默按 NONE 继续。
// 交集正确不代表过程正确 —— Adapter 声明错误会被永久隐藏。
func arbitrate(capability, declared, observed string) DiscoveryFact {
	fact := DiscoveryFact{
		Capability: capability,
		Declared:   declared,
		Observed:   observed,
	}

	switch {
	case declared == observed:
		fact.Status = DiscoveryConfirmed
		fact.Effective = declared
		fact.Reason = fmt.Sprintf("%s 声明与观测一致（%s）", capability, declared)

	case declared == "NONE" && observed != "NONE":
		// 声明无此能力，实际却有 —— 声明错误或观测误判，都需人工确认
		fact.Status = DiscoveryConflict
		fact.Effective = declared
		fact.Reason = fmt.Sprintf(
			"%s 声明为 NONE 但实际观测到 %s：Adapter 声明与实现不一致，需修正声明或确认观测",
			capability, observed)

	case declared != "NONE" && observed == "NONE":
		// 声明有能力，但未观测到证据 —— 不能按声明走，否则后续验证必失败
		fact.Status = DiscoveryLimited
		fact.Effective = observed
		fact.Reason = fmt.Sprintf(
			"%s 声明为 %s 但未观测到证据：按观测结果 %s 处理，不得超出已验证范围",
			capability, declared, observed)

	default:
		// 两者都非 NONE 但不相等（如 SOURCE vs ARTIFACT）
		fact.Status = DiscoveryConflict
		fact.Effective = declared
		fact.Reason = fmt.Sprintf(
			"%s 声明为 %s 但观测到 %s：能力口径不一致，需人工确认",
			capability, declared, observed)
	}

	return fact
}

// ============================================================
// 节点 6：发现构建或制品获取能力
// ============================================================

// DiscoverBuildInput 是节点 6 的输入。
type DiscoverBuildInput struct {
	Declared    adapter.BuildMode `json:"declared"`
	Observed    adapter.BuildMode `json:"observed"`
	EntryPoints []BuildEntry      `json:"entry_points,omitempty"`
	// Evidence 是发现过程中采集的证据（源码树、manifest、制品清单等）。
	Evidence []EvidenceRef `json:"evidence,omitempty"`
}

// DiscoverBuildOutput 是节点 6 的产出。
type DiscoverBuildOutput struct {
	Build BuildDiscovery `json:"build"`
}

// runDiscoverBuildNode 是节点 6 的执行器。
func runDiscoverBuildNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_BUILD_INPUT_MISSING",
			Reason: "发现构建能力节点缺少输入",
		}, fmt.Errorf("发现构建能力节点缺少输入")
	}

	in, ok := input.Payload.(*DiscoverBuildInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_BUILD_INPUT_TYPE",
			Reason: "发现构建能力节点输入类型错误：期望 *DiscoverBuildInput",
		}, fmt.Errorf("发现构建能力节点输入类型错误")
	}

	// 前序约束：必须已建工作区。
	//
	// 发现要读源码树、manifest、制品清单，这些都在工作区里。
	// 没有工作区就「发现」，得到的是控制面所在目录的内容，
	// 与真正要构建的代码不是一回事。
	if input.Context == nil || input.Context.Workspace.RootPath == "" {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeWorkspaceMissing,
			Reason: "未建立工作区：发现需读取工作区内的源码与制品，否则读的是控制面目录",
		}, fmt.Errorf("未建立工作区，不可发现构建能力")
	}

	declared := normalizeMode(string(in.Declared))
	observed := normalizeMode(string(in.Observed))

	// 观测为 NONE 但给了入口，说明观测结论与实际证据矛盾。
	//
	// 这种情况不能「以证据为准」直接改成 SOURCE ——
	// 观测结论是上游（Adapter 探测逻辑）给的，
	// 它和证据不一致说明探测本身有 bug，必须暴露而不是绕过。
	if observed == "NONE" && len(in.EntryPoints) > 0 {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   CodeDiscoveryInsufficient,
			Reason: fmt.Sprintf("观测结论为 NONE 却提供了 %d 个构建入口：探测逻辑与证据矛盾，需修正探测", len(in.EntryPoints)),
		}, fmt.Errorf("观测结论与证据矛盾")
	}

	fact := arbitrate("build", declared, observed)
	fact.Evidence = in.Evidence

	// 补一条「入口清单」证据：让审计能看出 Effective 的依据是什么。
	for _, ep := range in.EntryPoints {
		fact.Evidence = append(fact.Evidence, EvidenceRef{
			Kind:   "source",
			URI:    ep.Path,
			Detail: fmt.Sprintf("%s 入口（target=%s）", ep.Kind, ep.Target),
		})
	}

	out := DiscoverBuildOutput{
		Build: BuildDiscovery{Fact: fact, EntryPoints: in.EntryPoints},
	}

	// CONFLICT 必须阻断：声明错误不能带着继续跑
	if fact.Status == DiscoveryConflict {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDiscoveryConflict,
			Reason: fact.Reason,
			Output: out,
		}, fmt.Errorf("%s", fact.Reason)
	}

	return NodeResult{Status: NodeStatusDone, Output: out}, nil
}

// ============================================================
// 节点 7：发现生命周期或执行入口
// ============================================================

// DiscoverLifecycleInput 是节点 7 的输入。
type DiscoverLifecycleInput struct {
	Declared adapter.LifecycleMode `json:"declared"`
	Observed adapter.LifecycleMode `json:"observed"`
	Start    *ExecutionEntry       `json:"start,omitempty"`
	Stop     *ExecutionEntry       `json:"stop,omitempty"`
	Ready    *ReadyCriteria        `json:"ready,omitempty"`
	Evidence []EvidenceRef         `json:"evidence,omitempty"`
}

// DiscoverLifecycleOutput 是节点 7 的产出。
type DiscoverLifecycleOutput struct {
	Lifecycle LifecycleDiscovery `json:"lifecycle"`
	// Blockers 是本节点新增的阻断记录（如 lifecycle=NONE）。
	Blockers []DiscoveryBlocker `json:"blockers,omitempty"`
}

// runDiscoverLifecycleNode 是节点 7 的执行器。
func runDiscoverLifecycleNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_LC_INPUT_MISSING",
			Reason: "发现生命周期节点缺少输入",
		}, fmt.Errorf("发现生命周期节点缺少输入")
	}

	in, ok := input.Payload.(*DiscoverLifecycleInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_LC_INPUT_TYPE",
			Reason: "发现生命周期节点输入类型错误：期望 *DiscoverLifecycleInput",
		}, fmt.Errorf("发现生命周期节点输入类型错误")
	}

	if input.Context == nil || input.Context.Workspace.RootPath == "" {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeWorkspaceMissing,
			Reason: "未建立工作区：发现执行入口需读取工作区内的启动脚本与配置",
		}, fmt.Errorf("未建立工作区，不可发现生命周期")
	}

	declared := normalizeMode(string(in.Declared))
	observed := normalizeMode(string(in.Observed))

	fact := arbitrate("lifecycle", declared, observed)
	fact.Evidence = in.Evidence

	if in.Start != nil {
		fact.Evidence = append(fact.Evidence, EvidenceRef{
			Kind:   "source",
			URI:    in.Start.Command,
			Detail: fmt.Sprintf("%s 启动入口", in.Start.Kind),
		})
	}

	if fact.Status == DiscoveryConflict {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDiscoveryConflict,
			Reason: fact.Reason,
			Output: DiscoverLifecycleOutput{Lifecycle: LifecycleDiscovery{Fact: fact}},
		}, fmt.Errorf("%s", fact.Reason)
	}

	lc := LifecycleDiscovery{
		Fact:  fact,
		Start: in.Start,
		Stop:  in.Stop,
		Ready: in.Ready,
	}

	var blockers []DiscoveryBlocker

	switch fact.Effective {
	case string(adapter.LifecycleModeLongRunning):
		// 常驻服务必须定义就绪判据。
		//
		// 没有判据，节点 15 只能靠 sleep 猜启动时间，
		// 同一候选两次跑出不同数字 —— 实验结论不可信。
		if in.Ready == nil {
			return NodeResult{
				Status: NodeStatusBlocked,
				Code:   CodeMissingReadyCriteria,
				Reason: "常驻运行的方案必须提供就绪判据（ReadyCriteria）：否则无法判断何时开始测量，实验数据会被启动时间污染",
				Output: DiscoverLifecycleOutput{Lifecycle: lc},
			}, fmt.Errorf("常驻运行方案缺少就绪判据")
		}
		if in.Start == nil {
			return NodeResult{
				Status: NodeStatusBlocked,
				Code:   CodeDiscoveryInsufficient,
				Reason: "常驻运行的方案必须提供启动入口",
				Output: DiscoverLifecycleOutput{Lifecycle: lc},
			}, fmt.Errorf("常驻运行方案缺少启动入口")
		}
		lc.NeedsReadyWait = true
		lc.Executable = true

	case string(adapter.LifecycleModeOneShot):
		// 批处理/CLI/编译器执行完就退出，「等待就绪」对它们没有意义。
		// 强制要求 Ready 会把所有非服务程序挡在门外 —— 违反通用性铁律。
		if in.Start == nil {
			return NodeResult{
				Status: NodeStatusBlocked,
				Code:   CodeDiscoveryInsufficient,
				Reason: "一次性执行的方案必须提供执行入口",
				Output: DiscoverLifecycleOutput{Lifecycle: lc},
			}, fmt.Errorf("一次性执行方案缺少执行入口")
		}
		lc.NeedsReadyWait = false
		lc.Executable = true

	default:
		// lifecycle=NONE：不具备可执行路径。
		//
		// codex 的结论（我认同）：Lifecycle NONE ≠ 节点 14/15 SKIPPED 后仍可优化。
		// NONE 意味着任何「优化」都无法测量效果，必须阻断。
		// 但这里不直接 BLOCKED —— 记录 blocker，由节点 12-20 判定是否致命：
		// 纯静态分析场景下 NONE 是合法的（只是不能进优化）。
		lc.NeedsReadyWait = false
		lc.Executable = false
		blockers = append(blockers, DiscoveryBlocker{
			Code:   "NO_EXECUTABLE_PATH",
			Node:   string(AccessNodeDiscoverLifecycle),
			Reason: "lifecycle=NONE：不具备可执行路径，无法测量优化效果，不可进入执行验证与优化",
		})
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: DiscoverLifecycleOutput{Lifecycle: lc, Blockers: blockers},
	}, nil
}

// normalizeMode 把模式字符串归一化为大写并去空白。
//
// Go 的零值是空字符串 ""，不是 "NONE"。
// 若不做归一化，忘记赋值的声明会被当成「未知模式」而不是「无此能力」，
// 仲裁时无法命中任何分支。
func normalizeMode(s string) string {
	v := strings.ToUpper(strings.TrimSpace(s))
	if v == "" {
		return "NONE"
	}
	return v
}

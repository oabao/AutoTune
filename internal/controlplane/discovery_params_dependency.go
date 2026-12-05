package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// 本文件实现 ①-A 节点 8-9：参数发现、外部依赖/拓扑/数据流发现。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 8-9
//
// 节点 8 的核心不是「找到参数」，而是**参数三态流转**：
//
//	DECLARED  → 有人声明了这个参数存在
//	OBSERVED  → 找到了实际绑定位置，能定位、能改
//	VALIDATED → 真实实验证明「改了它，行为确实变」
//
// 只有 VALIDATED 可进搜索空间。这是「调优效果」与「准确性」的交点：
//
//	把 DECLARED/OBSERVED 放进搜索空间 → 改了半天参数程序根本不读，
//	搜索空间白白扩大，预算浪费在无效维度上，
//	统计上表现为「所有候选都没有改进」——看起来像程序没优化空间，
//	实际是搜了一堆假参数。

// ParameterState 是参数的三态。
type ParameterState string

const (
	// ParameterDeclared 表示参数由文档/Manifest/Adapter 声明存在。
	ParameterDeclared ParameterState = "DECLARED"
	// ParameterObserved 表示找到了实际绑定位置（能定位、能改）。
	ParameterObserved ParameterState = "OBSERVED"
	// ParameterValidated 表示真实实验证明「改了它，行为确实变」。
	//
	// **只能由节点 16 产出**。节点 8 若自称 VALIDATED 会被拒绝：
	// 那等于让「静态发现」冒充「实验验证」，
	// 后续所有统计结论都建立在这个谎上。
	ParameterValidated ParameterState = "VALIDATED"
)

// CodeValidatedNotAllowed 表示非验证节点试图产出 VALIDATED。
const CodeValidatedNotAllowed = "VALIDATED_STATE_NOT_ALLOWED"

// CodeParameterBindingMissing 表示声称 OBSERVED 但没有绑定信息。
const CodeParameterBindingMissing = "PARAMETER_BINDING_MISSING"

// CodeDependencyMismatch 表示依赖声明与发现事实不一致。
const CodeDependencyMismatch = "DEPENDENCY_DECLARATION_MISMATCH"

// CodeDiscoveryPrereq 表示前序发现缺失。
const CodeDiscoveryPrereq = "DISCOVERY_PREREQ_MISSING"

// ParameterBinding 是参数的绑定位置。
//
// 为什么必须有它：OBSERVED 的定义就是「找到了绑定位置」。
// 没有绑定的 OBSERVED 是自相矛盾的 —— 允许它会让
// 「我猜这个参数可改」被当成「确认可改」。
type ParameterBinding struct {
	// Kind 如 config-file / env / cli-flag / api / runtime。
	Kind string `json:"kind"`
	// Location 是具体位置（文件:行、环境变量名、CLI flag 名、API 路径）。
	Location string `json:"location"`
}

// ParameterFact 是一条参数发现记录。
type ParameterFact struct {
	Name  string         `json:"name"`
	Type  string         `json:"type"`
	State ParameterState `json:"state"`
	// Default 是默认值（any 以支持 int/float/string/bool）。
	Default any `json:"default,omitempty"`
	// Binding 是绑定位置（OBSERVED/VALIDATED 必需）。
	Binding ParameterBinding `json:"binding"`
	// SourceLocation 是源码中读取该参数的位置。
	SourceLocation string `json:"source_location,omitempty"`
	// Dependencies 是该参数依赖的其他参数名。
	//
	// 搜索时必须尊重：改了 A 但 A 只在 B 生效时才起作用，
	// 单独搜 A 会得出「A 无影响」的错误结论。
	Dependencies []string `json:"dependencies,omitempty"`
	// VerificationRefs 是验证证据引用（仅 VALIDATED 时非空）。
	VerificationRefs []string `json:"verification_refs,omitempty"`
}

// ParameterDiscovery 是节点 8 的产出。
type ParameterDiscovery struct {
	Params []ParameterFact `json:"params"`
}

// SearchableParameter 是进入搜索空间的参数（仅 VALIDATED）。
type SearchableParameter struct {
	Name     string         `json:"name"`
	Type     string         `json:"type"`
	Default  any            `json:"default,omitempty"`
	Binding  ParameterBinding `json:"binding"`
	State    ParameterState `json:"state"`
}

// BuildSearchSpace 从参数列表中筛出可进搜索空间的参数。
//
// **只接受 VALIDATED**。这是整个优化有效性的前提：
//
//	DECLARED：只是「声称存在」，改它可能毫无作用
//	OBSERVED：能定位，但「能定位」不等于「改了有效果」
//	         （可能被配置覆盖、被硬编码兜底、读取后没影响行为）
//	VALIDATED：真实实验证明有可重复效果
//
// 放进去的假参数越多，搜索预算浪费越多，
// 且统计上会稀释真实信号 —— 表现为「看不出改进」。
func BuildSearchSpace(params []ParameterFact) []SearchableParameter {
	out := make([]SearchableParameter, 0, len(params))
	for _, p := range params {
		if p.State != ParameterValidated {
			continue
		}
		out = append(out, SearchableParameter{
			Name:    p.Name,
			Type:    p.Type,
			Default: p.Default,
			Binding: p.Binding,
			State:   p.State,
		})
	}
	return out
}

// DiscoverParametersInput 是节点 8 的输入。
type DiscoverParametersInput struct {
	Parameters []ParameterFact `json:"parameters"`
}

// DiscoverParametersOutput 是节点 8 的产出。
type DiscoverParametersOutput struct {
	Parameters ParameterDiscovery `json:"parameters"`
}

// runDiscoverParametersNode 是节点 8 的执行器。
func runDiscoverParametersNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_PARAM_INPUT_MISSING",
			Reason: "发现参数节点缺少输入",
		}, fmt.Errorf("发现参数节点缺少输入")
	}

	in, ok := input.Payload.(*DiscoverParametersInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_PARAM_INPUT_TYPE",
			Reason: "发现参数节点输入类型错误：期望 *DiscoverParametersInput",
		}, fmt.Errorf("发现参数节点输入类型错误")
	}

	// 前序约束：必须已完成构建发现。
	//
	// 参数发现要读源码与配置，而源码从哪来、制品怎么取，
	// 都由节点 6 的结论决定。跳过节点 6 直接发现参数，
	// 读的可能是错误的代码版本。
	if input.Context == nil || input.Context.Discovery == nil ||
		input.Context.Discovery.Build.Fact.Status == "" {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDiscoveryPrereq,
			Reason: "未完成构建能力发现（节点 6）：参数发现依赖源码/制品来源结论",
		}, fmt.Errorf("未完成构建能力发现，不可发现参数")
	}

	normalized := make([]ParameterFact, 0, len(in.Parameters))
	for _, p := range in.Parameters {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			return NodeResult{
				Status: NodeStatusFailed,
				Code:   "PARAM_NAME_MISSING",
				Reason: "参数缺少名称",
			}, fmt.Errorf("参数缺少名称")
		}

		state := p.State
		if state == "" {
			state = ParameterDeclared
		}

		// 节点 8 不得产出 VALIDATED。
		//
		// VALIDATED 的定义是「真实实验证明改了它有可重复的效果」，
		// 那是节点 16 的职责。节点 8 只能做静态发现。
		if state == ParameterValidated {
			return NodeResult{
				Status: NodeStatusFailed,
				Code:   CodeValidatedNotAllowed,
				Reason: fmt.Sprintf(
					"参数 %s 声称 VALIDATED：该状态只能由实验验证节点（16）产出，发现节点不得自称已验证",
					name),
			}, fmt.Errorf("参数 %s 不得自称 VALIDATED", name)
		}

		// 状态升级：声明了且找到了绑定 → 至少 OBSERVED
		if hasBinding(p.Binding) && state == ParameterDeclared {
			state = ParameterObserved
		}

		// OBSERVED 必须有绑定，否则自相矛盾
		if state == ParameterObserved && !hasBinding(p.Binding) {
			return NodeResult{
				Status: NodeStatusFailed,
				Code:   CodeParameterBindingMissing,
				Reason: fmt.Sprintf(
					"参数 %s 声称 OBSERVED 但未提供绑定位置：OBSERVED 的含义是「已定位到可修改的位置」",
					name),
			}, fmt.Errorf("参数 %s 缺绑定位置", name)
		}

		p.Name = name
		p.State = state
		normalized = append(normalized, p)
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: DiscoverParametersOutput{
			Parameters: ParameterDiscovery{Params: normalized},
		},
	}, nil
}

// hasBinding 判断绑定信息是否有效。
func hasBinding(b ParameterBinding) bool {
	return strings.TrimSpace(b.Kind) != "" && strings.TrimSpace(b.Location) != ""
}

// ============================================================
// 节点 9：外部依赖、拓扑和数据流
// ============================================================

// DependencyFact 是一条被发现的依赖事实。
type DependencyFact struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Endpoint string `json:"endpoint,omitempty"`
	// Evidence 是发现该依赖的证据位置（源码行、配置项）。
	Evidence string `json:"evidence,omitempty"`
}

// TopologyNode 是拓扑中的一个节点。
type TopologyNode struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

// DataFlow 是一条数据流。
type DataFlow struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Topic string `json:"topic,omitempty"`
}

// DependencyDiscovery 是节点 9 的产出。
type DependencyDiscovery struct {
	Observed  []DependencyFact `json:"observed,omitempty"`
	Topology  []TopologyNode   `json:"topology,omitempty"`
	DataFlows []DataFlow       `json:"data_flows,omitempty"`
	// Status 记录本次发现的结论（CONFIRMED / SKIPPED / CONFLICT）。
	Status DiscoveryStatus `json:"status"`
	// Hash 供节点 21 契约校验使用。
	Hash string `json:"hash"`
}

// DiscoverDependencyInput 是节点 9 的输入。
type DiscoverDependencyInput struct {
	Observed  []DependencyFact `json:"observed,omitempty"`
	Topology  []TopologyNode   `json:"topology,omitempty"`
	DataFlows []DataFlow       `json:"data_flows,omitempty"`
	Evidence  []EvidenceRef    `json:"evidence,omitempty"`
}

// DiscoverDependencyOutput 是节点 9 的产出。
type DiscoverDependencyOutput struct {
	Dependency DependencyDiscovery `json:"dependency"`
}

// runDiscoverDependencyNode 是节点 9 的执行器。
//
// 「可为空」的严格定义（codex 定案，我认同）：
//
//	合法的空 = 用户明确声明无依赖（AllowNone）AND 静态分析也未发现
//
// 其余情况都不是空：
//
//	用户未填依赖            → 那是漏填
//	用户填了但未确认        → 那是未完成
//	声明无依赖但发现外部调用 → 那是矛盾
//	发现依赖但当前不可达    → 那是有依赖只是暂时不通
func runDiscoverDependencyNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_DEP_INPUT_MISSING",
			Reason: "发现依赖节点缺少输入",
		}, fmt.Errorf("发现依赖节点缺少输入")
	}

	in, ok := input.Payload.(*DiscoverDependencyInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "DISCOVER_DEP_INPUT_TYPE",
			Reason: "发现依赖节点输入类型错误：期望 *DiscoverDependencyInput",
		}, fmt.Errorf("发现依赖节点输入类型错误")
	}

	if input.Context == nil {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDiscoveryPrereq,
			Reason: "缺少接入上下文",
		}, fmt.Errorf("缺少接入上下文")
	}

	declared := input.Context.Dependencies
	declaredCount := len(declared.Dependencies)
	observedCount := len(in.Observed)

	// 仲裁：声明 vs 发现
	switch {
	case declared.AllowNone && observedCount == 0:
		// 合法空依赖
		out := DiscoverDependencyOutput{Dependency: DependencyDiscovery{
			Status: DiscoverySkipped,
			Hash:   computeDependencyDiscoveryHash(nil, nil),
		}}
		return NodeResult{Status: NodeStatusSkipped, Output: out}, nil

	case declared.AllowNone && observedCount > 0:
		// 用户说无依赖，代码却在连外部服务 —— 更危险的矛盾。
		//
		// 优化时不知道有外部依赖，改动可能压垮下游服务，
		// 而平台完全没做容量摸底和保护。
		reason := fmt.Sprintf(
			"声明无外部依赖但发现 %d 处外部调用：优化可能压垮未被保护的下游服务，需人工确认",
			observedCount)
		out := DiscoverDependencyOutput{Dependency: DependencyDiscovery{
			Observed: in.Observed, Topology: in.Topology, DataFlows: in.DataFlows,
			Status: DiscoveryConflict,
			Hash:   computeDependencyDiscoveryHash(in.Observed, in.Topology),
		}}
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDependencyMismatch,
			Reason: reason,
			Output: out,
		}, fmt.Errorf("%s", reason)

	case !declared.AllowNone && declaredCount > 0 && observedCount == 0:
		// 用户说有依赖，静态分析一处调用都没找到。
		//
		// 不是「无依赖」，而是「声明与代码不一致」：
		// 可能依赖写在动态配置里（分析没覆盖），也可能用户填错了。
		// 静默当无依赖会让节点 19 跳过容量摸底，
		// 实验跑起来才发现依赖不稳，数据全废。
		reason := fmt.Sprintf(
			"声明了 %d 个外部依赖但未发现任何调用：可能依赖在动态配置中（分析未覆盖）或声明有误，需人工确认",
			declaredCount)
		out := DiscoverDependencyOutput{Dependency: DependencyDiscovery{
			Status: DiscoveryConflict,
			Hash:   computeDependencyDiscoveryHash(nil, in.Topology),
		}}
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDependencyMismatch,
			Reason: reason,
			Output: out,
		}, fmt.Errorf("%s", reason)

	case !declared.AllowNone && declaredCount == 0:
		// 既没声明无依赖，也没声明有依赖 —— 节点 4 没给出结论
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   CodeDiscoveryPrereq,
			Reason: "依赖声明缺失：节点 4 未给出「有依赖」或「无依赖」的明确结论",
		}, fmt.Errorf("依赖声明缺失")
	}

	// 声明与发现都为非空 → 一致
	out := DiscoverDependencyOutput{Dependency: DependencyDiscovery{
		Observed:  in.Observed,
		Topology:  in.Topology,
		DataFlows: in.DataFlows,
		Status:    DiscoveryConfirmed,
		Hash:      computeDependencyDiscoveryHash(in.Observed, in.Topology),
	}}
	return NodeResult{Status: NodeStatusDone, Output: out}, nil
}

// computeDependencyDiscoveryHash 计算依赖发现结果的稳定摘要。
//
// 规范化：观测依赖按 ID 排序，拓扑按 ID 排序。
// 顺序与语义无关，不排序会让同一份拓扑每次算出不同 hash，
// 节点 21 会反复判定「依赖变了」，契约冻结无法完成。
func computeDependencyDiscoveryHash(deps []DependencyFact, topology []TopologyNode) string {
	type canonicalDep struct {
		ID       string `json:"id"`
		Kind     string `json:"kind"`
		Endpoint string `json:"endpoint"`
	}
	type canonicalNode struct {
		ID   string `json:"id"`
		Role string `json:"role"`
	}

	cd := make([]canonicalDep, 0, len(deps))
	for _, d := range deps {
		cd = append(cd, canonicalDep{
			ID:       normalizeToken(d.ID),
			Kind:     normalizeToken(d.Kind),
			Endpoint: normalizeToken(d.Endpoint),
		})
	}
	sort.Slice(cd, func(i, j int) bool { return cd[i].ID < cd[j].ID })

	cn := make([]canonicalNode, 0, len(topology))
	for _, t := range topology {
		cn = append(cn, canonicalNode{
			ID:   normalizeToken(t.ID),
			Role: normalizeToken(t.Role),
		})
	}
	sort.Slice(cn, func(i, j int) bool { return cn[i].ID < cn[j].ID })

	payload := struct {
		Deps     []canonicalDep  `json:"deps"`
		Topology []canonicalNode `json:"topology"`
	}{Deps: cd, Topology: cn}

	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

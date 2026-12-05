package controlplane

import (
	"fmt"
	"sync"
)

// 本文件实现 ①-A 接入编排的骨架：24 节点的顺序、状态、依赖。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2（①-A 24 节点）
//
// 为什么先搭骨架而不是一次性实现 24 个节点——
//
// 24 个节点如果一次性全写，很可能是 24 个空壳：每个都打日志、返回 OK，
// 但没有任何真实副作用。那种「看起来完成」的代码比明确报 NOT_IMPLEMENTED 更危险 ——
// 它会让人以为流程能跑，直到真接一个程序时才发现全是假的。
//
// 骨架固定三件最难改的东西：
//  1. 节点顺序（依赖关系）
//  2. 状态契约（PENDING/RUNNING/DONE/SKIPPED/FAILED/BLOCKED/NOT_IMPLEMENTED）
//  3. BLOCKED 的传播规则（前序阻断则后续不可继续）
//
// 之后每个 PR 填实 1-3 个节点，边界清晰、可独立验收。

// AccessNodeID 是 ①-A 节点标识。
type AccessNodeID string

// 24 个节点的标识（顺序与设计文档 §2 一致）。
const (
	// ---- 接入组（5）----
	AccessNodeRegisterProgram     AccessNodeID = "register_program"     // 1 登记程序或运行制品
	AccessNodeRegisterEnvironment AccessNodeID = "register_environment" // 2 登记环境与资源策略
	AccessNodeBindAgent           AccessNodeID = "bind_agent"           // 3 绑定 Agent/Worker/Sandbox
	AccessNodeFillDependency      AccessNodeID = "fill_dependency"      // 4 填写并校验外部依赖信息
	AccessNodeCreateWorkspace     AccessNodeID = "create_workspace"     // 5 建立隔离工作区和任务上下文

	// ---- 发现组（6）----
	AccessNodeDiscoverProgram    AccessNodeID = "discover_program"    // 6 发现构建或制品获取能力
	AccessNodeDiscoverLifecycle  AccessNodeID = "discover_lifecycle"  // 7 发现生命周期或执行入口
	AccessNodeDiscoverParameters AccessNodeID = "discover_parameters" // 8 发现参数/配置/变更能力
	AccessNodeDiscoverDependency AccessNodeID = "discover_dependency" // 9 发现外部依赖、拓扑和数据流
	AccessNodeDiscoverTests      AccessNodeID = "discover_tests"      // 10 发现测试、Benchmark 和正确性能力
	AccessNodeDiscoverRollback   AccessNodeID = "discover_rollback"   // 11 发现回滚、恢复和清理能力

	// ---- 验证组（9）----
	AccessNodeVerifyBuild       AccessNodeID = "verify_build"       // 12 验证构建或制品可用性
	AccessNodeVerifyActivate    AccessNodeID = "verify_activate"    // 13 验证部署或激活能力
	AccessNodeVerifyStart       AccessNodeID = "verify_start"       // 14 验证启动或执行入口
	AccessNodeVerifyReady       AccessNodeID = "verify_ready"       // 15 验证就绪或可执行性
	AccessNodeVerifyParams      AccessNodeID = "verify_params"      // 16 验证参数或配置实际生效
	AccessNodeVerifyTests       AccessNodeID = "verify_tests"       // 17 验证测试能力
	AccessNodeVerifyCorrectness AccessNodeID = "verify_correctness" // 18 验证正确性契约
	AccessNodeCheckDepCapacity  AccessNodeID = "check_dep_capacity" // 19 依赖能力摸底和稳定工作点确认
	AccessNodeVerifyRollback    AccessNodeID = "verify_rollback"    // 20 验证回滚、恢复和清理

	// ---- 冻结组（3）----
	AccessNodeVerifyHash      AccessNodeID = "verify_hash"      // 21 校验契约/环境/依赖/数据版本 Hash
	AccessNodeFreezeContract  AccessNodeID = "freeze_contract"  // 22 人工确认并冻结契约
	AccessNodeCollectBaseline AccessNodeID = "collect_baseline" // 23 采集并确认基线

	// ---- 出口（1）----
	AccessNodeEnterEvolution AccessNodeID = "enter_evolution" // 24 进入程序进化控制入口
)

// NodeStatus 是节点状态。
type NodeStatus string

const (
	// NodeStatusPending 表示尚未执行。
	NodeStatusPending NodeStatus = "PENDING"
	// NodeStatusRunning 表示正在执行。
	NodeStatusRunning NodeStatus = "RUNNING"
	// NodeStatusDone 表示已完成（有真实副作用与证据）。
	NodeStatusDone NodeStatus = "DONE"
	// NodeStatusSkipped 表示按设计跳过（如无外部依赖时的依赖摸底）。
	//
	// 与 DONE 严格区分：审计时必须能分清「真的做了」和「不需要做」。
	NodeStatusSkipped NodeStatus = "SKIPPED"
	// NodeStatusFailed 表示执行出错（可重试）。
	NodeStatusFailed NodeStatus = "FAILED"
	// NodeStatusBlocked 表示被硬性条件阻断（如缺正确性能力），不可重试。
	//
	// 与 FAILED 区分：FAILED 是「这次没成，修了可以重试」，
	// BLOCKED 是「条件不满足，重试也没用」。
	NodeStatusBlocked NodeStatus = "BLOCKED"
	// NodeStatusNotImplemented 表示骨架已就位但节点逻辑尚未实现。
	//
	// 这个状态存在的唯一目的：**不许假装成功**。
	// 若未实现节点返回 DONE，会让人以为流程可用，直到真接程序时才发现全是假数据。
	NodeStatusNotImplemented NodeStatus = "NOT_IMPLEMENTED"
)

// AccessNode 是一个 ①-A 节点的静态定义。
type AccessNode struct {
	ID   AccessNodeID
	Name string
	// Group 是节点的分组（接入/发现/验证/冻结/出口），供前端分组展示。
	Group string
	// Optional 表示可以合法跳过（如无外部依赖时的依赖摸底）。
	Optional bool
}

// accessPlan 是 24 节点的定义（顺序即执行顺序）。
//
// 顺序依据设计文档 §2，几条关键约束：
//   - 「依赖能力摸底」(19) 必须在「人工冻结」(22) 之前：
//     没有稳定工作点就冻结契约，后面所有实验都建立在不可控的容量假设上
//   - 「验证正确性」(18) 必须在「验证测试」(17) 之后：
//     测试能力是正确性验证的基础
//   - 「采集基线」(23) 在「进入进化」(24) 之前：
//     没有基线就没有可比较的起点
var accessPlan = []AccessNode{
	// 接入（5）
	{ID: AccessNodeRegisterProgram, Name: "登记程序或运行制品", Group: "接入"},
	{ID: AccessNodeRegisterEnvironment, Name: "登记环境与资源策略", Group: "接入"},
	{ID: AccessNodeBindAgent, Name: "绑定 Agent/Worker/Sandbox", Group: "接入"},
	{ID: AccessNodeFillDependency, Name: "填写并校验外部依赖信息", Group: "接入"},
	{ID: AccessNodeCreateWorkspace, Name: "建立隔离工作区和任务上下文", Group: "接入"},

	// 发现（6）
	{ID: AccessNodeDiscoverProgram, Name: "发现构建或制品获取能力", Group: "发现"},
	{ID: AccessNodeDiscoverLifecycle, Name: "发现生命周期或执行入口", Group: "发现"},
	{ID: AccessNodeDiscoverParameters, Name: "发现参数/配置/变更能力", Group: "发现"},
	{ID: AccessNodeDiscoverDependency, Name: "发现外部依赖、拓扑和数据流", Group: "发现", Optional: true},
	{ID: AccessNodeDiscoverTests, Name: "发现测试、Benchmark 和正确性能力", Group: "发现"},
	{ID: AccessNodeDiscoverRollback, Name: "发现回滚、恢复和清理能力", Group: "发现"},

	// 验证（9）
	{ID: AccessNodeVerifyBuild, Name: "验证构建或制品可用性", Group: "验证"},
	{ID: AccessNodeVerifyActivate, Name: "验证部署或激活能力", Group: "验证"},
	{ID: AccessNodeVerifyStart, Name: "验证启动或执行入口", Group: "验证"},
	{ID: AccessNodeVerifyReady, Name: "验证就绪或可执行性", Group: "验证"},
	{ID: AccessNodeVerifyParams, Name: "验证参数或配置实际生效", Group: "验证"},
	{ID: AccessNodeVerifyTests, Name: "验证测试能力", Group: "验证"},
	{ID: AccessNodeVerifyCorrectness, Name: "验证正确性契约", Group: "验证"},
	{ID: AccessNodeCheckDepCapacity, Name: "依赖能力摸底和稳定工作点确认", Group: "验证", Optional: true},
	{ID: AccessNodeVerifyRollback, Name: "验证回滚、恢复和清理", Group: "验证"},

	// 冻结（3）
	{ID: AccessNodeVerifyHash, Name: "校验契约/环境/依赖/数据版本 Hash", Group: "冻结"},
	{ID: AccessNodeFreezeContract, Name: "人工确认并冻结契约", Group: "冻结"},
	{ID: AccessNodeCollectBaseline, Name: "采集并确认基线", Group: "冻结"},

	// 出口（1）
	{ID: AccessNodeEnterEvolution, Name: "进入程序进化控制入口", Group: "出口"},
}

// AccessPlan 返回 24 节点的定义副本（防止调用方修改内部切片）。
func AccessPlan() []AccessNode {
	out := make([]AccessNode, len(accessPlan))
	copy(out, accessPlan)
	return out
}

// accessRun 是一次 ①-A 执行的运行时状态。
type accessRun struct {
	mu     sync.RWMutex
	states map[AccessNodeID]NodeStatus
	// order 是节点顺序（用于 CanProceed 判断前序）
	order map[AccessNodeID]int
	// executors 已注册的节点执行器。未注册的节点返回 NOT_IMPLEMENTED。
	//
	// 用注册表而非在 Step 里写 switch：24 个节点会让那个函数变成
	// 500 行不可维护的巨型分支，且每加一个节点都要改 Step 本身。
	executors map[AccessNodeID]NodeExecutor
}

// newAccessRun 创建一次运行，所有节点初始 PENDING。
func newAccessRun() *accessRun {
	r := &accessRun{
		states:    make(map[AccessNodeID]NodeStatus, len(accessPlan)),
		order:     make(map[AccessNodeID]int, len(accessPlan)),
		executors: make(map[AccessNodeID]NodeExecutor),
	}
	for i, n := range accessPlan {
		r.states[n.ID] = NodeStatusPending
		r.order[n.ID] = i
	}
	return r
}

// Step 尝试执行一个节点。
//
// 骨架阶段：所有节点都返回 NOT_IMPLEMENTED。
// 后续 PR 会为每个节点注册真实实现（executor map），此处改为查表调用。
//
// 返回 (state, err)：
//   - 已实现但执行失败 → (FAILED, err)
//   - 未实现 → (NOT_IMPLEMENTED, nil)，不是错误 —— 这是「还没做」，不是「做错了」
func (r *accessRun) Step(id AccessNodeID, input interface{}) (NodeStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.states[id]; !ok {
		return NodeStatusFailed, fmt.Errorf("未知节点：%s", id)
	}

	// 前序 BLOCKED => 本节点也不可执行
	if !r.canProceedLocked(id) {
		r.states[id] = NodeStatusBlocked
		return NodeStatusBlocked, fmt.Errorf("前序节点被阻断，%s 不可执行", id)
	}

	// 查执行器。未注册 = 该节点逻辑尚未实现。
	//
	// 这里刻意不返回 DONE —— 假装成功会让流程看起来可用，
	// 直到真接程序时才发现没有任何真实副作用。
	exec, ok := r.executors[id]
	if !ok {
		r.states[id] = NodeStatusNotImplemented
		return NodeStatusNotImplemented, nil
	}

	// 执行器在持锁状态下调用会导致死锁风险（执行器可能回调 StateOf）。
	// 先释放锁，执行完再取回。
	r.states[id] = NodeStatusRunning
	r.mu.Unlock()

	status, err := exec(input)

	r.mu.Lock()
	if status == "" {
		// 执行器没给状态：按结果推断
		if err != nil {
			status = NodeStatusFailed
		} else {
			status = NodeStatusDone
		}
	}
	r.states[id] = status
	return status, err
}

// StateOf 返回某节点的当前状态。
func (r *accessRun) StateOf(id AccessNodeID) NodeStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.states[id]
}

// ForceState 直接设置节点状态（测试与恢复用）。
//
// 生产路径应通过 Step 推进状态；这个方法存在是为了：
//   - 测试能构造「某节点 BLOCKED」的场景
//   - 崩溃恢复时按持久化状态重建
func (r *accessRun) ForceState(id AccessNodeID, status NodeStatus) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states[id] = status
}

// IsOptional 判断节点是否可跳过。
func (r *accessRun) IsOptional(id AccessNodeID) bool {
	for _, n := range accessPlan {
		if n.ID == id {
			return n.Optional
		}
	}
	return false
}

// CanProceed 判断某节点是否可以执行（前序无阻断）。
func (r *accessRun) CanProceed(id AccessNodeID) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.canProceedLocked(id)
}

// canProceedLocked 是 CanProceed 的无锁版本（调用方已持锁）。
//
// 规则：该节点之前的任何一个节点处于 BLOCKED，则不可继续。
//
// 为什么 BLOCKED 而非 FAILED 才阻断：
//   - FAILED 是「这次没成，修了可重试」
//   - BLOCKED 是「条件不满足，重试无用」
//
// 若 FAILED 也阻断，一次网络抖动就会让整个流程卡死。
func (r *accessRun) canProceedLocked(id AccessNodeID) bool {
	target, ok := r.order[id]
	if !ok {
		return false
	}
	for nodeID, idx := range r.order {
		if idx < target && r.states[nodeID] == NodeStatusBlocked {
			return false
		}
	}
	return true
}

// Summary 返回可读进度摘要。
func (r *accessRun) Summary() string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var done, skipped, blocked, notImpl, pending int
	for _, s := range r.states {
		switch s {
		case NodeStatusDone:
			done++
		case NodeStatusSkipped:
			skipped++
		case NodeStatusBlocked:
			blocked++
		case NodeStatusNotImplemented:
			notImpl++
		case NodeStatusPending:
			pending++
		}
	}

	total := len(accessPlan)
	return fmt.Sprintf("①-A 接入进度：%d/%d 完成（跳过 %d，阻断 %d，未实现 %d，待执行 %d）",
		done, total, skipped, blocked, notImpl, pending)
}

// AccessPlanResponse 是 GET /api/v1/access/plan 的返回体。
//
// 把 24 节点计划暴露为只读接口，作用有三：
//  1. 前端能渲染「接入流程」的完整步骤（用户知道要走哪些步）
//  2. 运维能确认部署的版本里节点定义是否正确
//  3. 测试能断言「线上的计划」与「设计文档」一致
//
// 只读接口不涉及状态，所以不需要认证即可访问（不含敏感信息）。
type AccessPlanResponse struct {
	Total  int                `json:"total"`
	Groups []AccessGroupInfo  `json:"groups"`
	Nodes  []AccessNodeDetail `json:"nodes"`
}

// AccessGroupInfo 是一个分组的汇总。
type AccessGroupInfo struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// AccessNodeDetail 是单个节点的详情。
type AccessNodeDetail struct {
	Order    int    `json:"order"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Group    string `json:"group"`
	Optional bool   `json:"optional"`
	// Implemented 表示该节点是否已有真实执行器。
	//
	// 必须透出：如果没有这个字段，前端/运维看到的 24 个节点
	// 看起来一视同仁，实际只有 1 个能跑 —— 会误以为流程已可用。
	Implemented bool `json:"implemented"`
}

// BuildAccessPlanResponse 构造 ①-A 计划的对外表示。
func BuildAccessPlanResponse() AccessPlanResponse {
	nodes := AccessPlan()

	resp := AccessPlanResponse{Total: len(nodes)}
	groupCount := map[string]int{}
	groupOrder := []string{}

	// 用真实运行的实例查「哪些节点已实现」
	probe := NewAccessRunWithBuiltinNodes()

	for i, n := range nodes {
		resp.Nodes = append(resp.Nodes, AccessNodeDetail{
			Order:       i + 1,
			ID:          string(n.ID),
			Name:        n.Name,
			Group:       n.Group,
			Optional:    n.Optional,
			Implemented: probe.HasExecutor(n.ID),
		})
		if _, seen := groupCount[n.Group]; !seen {
			groupOrder = append(groupOrder, n.Group)
		}
		groupCount[n.Group]++
	}

	for _, g := range groupOrder {
		resp.Groups = append(resp.Groups, AccessGroupInfo{Name: g, Count: groupCount[g]})
	}

	return resp
}

// NewAccessRunWithBuiltinNodes 创建已注册内置执行器的运行实例。
//
// 与 newAccessRun 的区别：
//   - newAccessRun：纯骨架，所有节点 NOT_IMPLEMENTED（测试用）
//   - 本函数：注册已实现的节点，其余仍为 NOT_IMPLEMENTED
//
// 这样「已实现 / 未实现」在运行时是显式可查的：
// 调用方 Step 到某个节点，得到 NOT_IMPLEMENTED 就知道该节点还没做，
// 而不是被一个虚假的 DONE 骗过去。
func NewAccessRunWithBuiltinNodes() *accessRun {
	r := newAccessRun()
	registerBuiltinNodes(r)
	return r
}

// registerBuiltinNodes 注册所有已实现的节点执行器。
//
// 目前只有节点 1（登记程序）。
// 后续每填实一个节点，就在这里加一行 —— 这一行就是「该节点已可用」的声明。
func registerBuiltinNodes(r *accessRun) {
	r.Register(AccessNodeRegisterProgram, func(input interface{}) (NodeStatus, error) {
		return runRegisterProgramNode(input)
	})
}

// HasExecutor 判断某节点是否已注册执行器。
func (r *accessRun) HasExecutor(id AccessNodeID) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.executors[id]
	return ok
}

// ImplementedCount 返回已实现的节点数量（供进度展示与验收）。
func (r *accessRun) ImplementedCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.executors)
}

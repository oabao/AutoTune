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

	// ctx 是节点间共享的接入上下文（产物通道）。
	//
	// 改动它必须持锁；执行器读到的 Context 是快照副本，
	// 不能让执行器直接改内部状态（否则执行器出错会留下半截脏数据）。
	ctx *AccessContext
	// results 保存每个节点的最近一次结果（含 Code/Reason）。
	results map[AccessNodeID]NodeResult

	// running 标记正在执行的节点。
	//
	// 作用：同一节点并发推进时只允许一个执行（双 master / 调度器重叠场景）。
	// 否则两个 goroutine 会各自绑一个 Worker，
	// 后提交的覆盖先提交的，先绑的那个 Worker 永远漏掉释放。
	running map[AccessNodeID]bool
}

// newAccessRun 创建一次运行，所有节点初始 PENDING。
func newAccessRun() *accessRun {
	r := &accessRun{
		states:    make(map[AccessNodeID]NodeStatus, len(accessPlan)),
		order:     make(map[AccessNodeID]int, len(accessPlan)),
		executors: make(map[AccessNodeID]NodeExecutor),
		results:   make(map[AccessNodeID]NodeResult),
		running:   make(map[AccessNodeID]bool),
		ctx:       &AccessContext{},
	}
	for i, n := range accessPlan {
		r.states[n.ID] = NodeStatusPending
		r.order[n.ID] = i
	}
	return r
}

// SetRunID 设置本次接入运行的标识。
//
// 快照/恢复与幂等键都依赖它，必须在推进节点前设置。
func (r *accessRun) SetRunID(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ctx.RunID = id
}

// RunID 返回本次接入运行标识。
func (r *accessRun) RunID() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.ctx.RunID
}

// Context 返回上下文的**副本**。
//
// 返回副本而非指针：调用方（前端接口、审计）不应能改内部状态。
// 若直接暴露指针，一次误赋值就能让「审计看到的」和「实际用的」不一致。
func (r *accessRun) Context() AccessContext {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return *r.ctx
}

// LastResult 返回某节点的最近一次结果。
func (r *accessRun) LastResult(id AccessNodeID) (NodeResult, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res, ok := r.results[id]
	return res, ok
}

// applyOutputLocked 把执行器产物写回上下文对应字段。
//
// 为什么要按类型分发而不是统一存 map：
// 上下文是强类型的，下游节点直接读 ctx.Environment.Fingerprint，
// 不需要每次重复断言。类型对不上说明执行器写错了产物，
// 这里直接忽略（并在结果里保留 Output），而不是 panic 掉整个流程。
func (r *accessRun) applyOutputLocked(output interface{}) {
	switch v := output.(type) {
	case RegisterEnvironmentOutput:
		// 节点 2 一次产出两样东西：环境快照 + 资源策略。
		// 必须分开写回各自的上下文字段，不能合并成一个结构 ——
		// 下游（节点 3 绑定、节点 21 hash 校验）分别只需要其中一份。
		r.ctx.Environment = v.Environment
		r.ctx.ResourcePolicy = v.ResourcePolicy
	case *RegisterEnvironmentOutput:
		if v != nil {
			r.ctx.Environment = v.Environment
			r.ctx.ResourcePolicy = v.ResourcePolicy
		}
	case BindAgentOutput:
		r.ctx.Binding = v.Binding
	case *BindAgentOutput:
		if v != nil {
			r.ctx.Binding = v.Binding
		}
	case FillDependencyOutput:
		r.ctx.Dependencies = v.Manifest
	case *FillDependencyOutput:
		if v != nil {
			r.ctx.Dependencies = v.Manifest
		}
	case CreateWorkspaceOutput:
		r.ctx.Workspace = v.Workspace
	case *CreateWorkspaceOutput:
		if v != nil {
			r.ctx.Workspace = v.Workspace
		}
	case DiscoverBuildOutput:
		d := r.ensureDiscoveryLocked()
		d.Build = v.Build
	case *DiscoverBuildOutput:
		if v != nil {
			d := r.ensureDiscoveryLocked()
			d.Build = v.Build
		}
	case ValidationOutput:
		// FAILED 的结果不写回：执行中断时证据是半截的，
		// 当可用产物会让下游拿到不完整的制品继续走。
		r.applyValidationOutputLocked(v)
	case *ValidationOutput:
		if v != nil {
			r.applyValidationOutputLocked(*v)
		}
	case DiscoverTestsOutput:
		d := r.ensureDiscoveryLocked()
		d.Tests = v.Tests
		d.Blockers = append(d.Blockers, v.Blockers...)
	case *DiscoverTestsOutput:
		if v != nil {
			d := r.ensureDiscoveryLocked()
			d.Tests = v.Tests
			d.Blockers = append(d.Blockers, v.Blockers...)
		}
	case DiscoverRollbackOutput:
		d := r.ensureDiscoveryLocked()
		d.Rollback = v.Rollback
		d.Blockers = append(d.Blockers, v.Blockers...)
	case *DiscoverRollbackOutput:
		if v != nil {
			d := r.ensureDiscoveryLocked()
			d.Rollback = v.Rollback
			d.Blockers = append(d.Blockers, v.Blockers...)
		}
	case DiscoverParametersOutput:
		r.ensureDiscoveryLocked().Parameters = v.Parameters
	case *DiscoverParametersOutput:
		if v != nil {
			r.ensureDiscoveryLocked().Parameters = v.Parameters
		}
	case DiscoverDependencyOutput:
		r.ensureDiscoveryLocked().Dependency = v.Dependency
	case *DiscoverDependencyOutput:
		if v != nil {
			r.ensureDiscoveryLocked().Dependency = v.Dependency
		}
	case DiscoverLifecycleOutput:
		d := r.ensureDiscoveryLocked()
		d.Lifecycle = v.Lifecycle
		d.Blockers = append(d.Blockers, v.Blockers...)
	case *DiscoverLifecycleOutput:
		if v != nil {
			d := r.ensureDiscoveryLocked()
			d.Lifecycle = v.Lifecycle
			d.Blockers = append(d.Blockers, v.Blockers...)
		}
	case EnvironmentSnapshot:
		r.ctx.Environment = v
	case *EnvironmentSnapshot:
		if v != nil {
			r.ctx.Environment = *v
		}
	case ResourcePolicy:
		r.ctx.ResourcePolicy = v
	case *ResourcePolicy:
		if v != nil {
			r.ctx.ResourcePolicy = *v
		}
	case BindingRecord:
		r.ctx.Binding = v
	case *BindingRecord:
		if v != nil {
			r.ctx.Binding = *v
		}
	case DependencyManifest:
		r.ctx.Dependencies = v
	case *DependencyManifest:
		if v != nil {
			r.ctx.Dependencies = *v
		}
	case WorkspaceRecord:
		r.ctx.Workspace = v
	case *WorkspaceRecord:
		if v != nil {
			r.ctx.Workspace = *v
		}
	}
}

// Snapshot 生成可持久化快照。
//
// 用于崩溃恢复：进程重启后若不恢复上下文，
// 已绑定的 Worker、已建的工作区全部丢失，
// 重建会再绑一次、再建一个目录，上一轮的资源永久泄漏。
func (r *accessRun) Snapshot() NodeSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()

	states := make(map[AccessNodeID]NodeStatus, len(r.states))
	for k, v := range r.states {
		states[k] = v
	}
	results := make(map[AccessNodeID]NodeResult, len(r.results))
	for k, v := range r.results {
		results[k] = v
	}

	return NodeSnapshot{
		RunID:     r.ctx.RunID,
		ProgramID: r.ctx.ProgramID,
		Attempt:   r.ctx.Attempt,
		States:    states,
		Context:   *r.ctx,
		Results:   results,
	}
}

// Restore 从快照恢复状态与上下文。
//
// 只恢复「已落库的事实」，不重跑任何节点：
// 重跑会产生新的副作用（重复绑定、重复建目录）。
func (r *accessRun) Restore(snap NodeSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for k, v := range snap.States {
		if _, ok := r.states[k]; ok {
			r.states[k] = v
		}
	}
	for k, v := range snap.Results {
		r.results[k] = v
	}
	*r.ctx = snap.Context
	if r.ctx.RunID == "" {
		r.ctx.RunID = snap.RunID
	}
}

// Step 尝试执行一个节点。
//
// 返回 (state, err)：
//   - 已实现但执行失败 → (FAILED, err)
//   - 未实现 → (NOT_IMPLEMENTED, nil)，不是错误 —— 这是「还没做」，不是「做错了」
//   - 需要用户补输入 → (NEEDS_USER_INPUT, nil)，也不是错误 —— 流程在等人
//
// 几条状态保护规则（都有测试覆盖）：
//  1. DONE 不会被重试覆盖。否则调度器超时误判后重试，
//     审计上会留下「同一节点成功后又被改成失败」。
//  2. BLOCKED 不会被自动重试覆盖。BLOCKED 是「重试无用」，
//     允许覆盖会掩盖真实阻断原因，让运维反复重试而不修根因。
//  3. 同一节点并发只允许一个执行。双 master 同时推进会重复绑定/重复建目录。
func (r *accessRun) Step(id AccessNodeID, input interface{}) (NodeStatus, error) {
	r.mu.Lock()

	if _, ok := r.states[id]; !ok {
		r.mu.Unlock()
		return NodeStatusFailed, fmt.Errorf("未知节点：%s", id)
	}

	// 已终结的节点：直接返回现有状态，不重跑执行器。
	//
	// 这是幂等的关键：重放不应产生第二份副作用。
	//
	// NEEDS_USER_INPUT 不在此列 —— 它的含义正是「等补齐后重试」。
	// 若把它也当终态，用户补完信息后永远无法继续，
	// 只能重建整个 AccessRun，前面已完成的节点全部白做。
	if cur := r.states[id]; cur == NodeStatusDone || cur == NodeStatusBlocked {
		r.mu.Unlock()
		return cur, nil
	}

	// 同节点已有执行在跑：不并发重入。
	if r.running[id] {
		r.mu.Unlock()
		return NodeStatusRunning, nil
	}

	// 前序 BLOCKED => 本节点也不可执行
	if !r.canProceedLocked(id) {
		r.states[id] = NodeStatusBlocked
		r.mu.Unlock()
		return NodeStatusBlocked, fmt.Errorf("前序节点被阻断，%s 不可执行", id)
	}

	// 查执行器。未注册 = 该节点逻辑尚未实现。
	//
	// 这里刻意不返回 DONE —— 假装成功会让流程看起来可用，
	// 直到真接程序时才发现没有任何真实副作用。
	exec, ok := r.executors[id]
	if !ok {
		r.states[id] = NodeStatusNotImplemented
		r.mu.Unlock()
		return NodeStatusNotImplemented, nil
	}

	// 执行器在持锁状态下调用会导致死锁风险（执行器可能回调 StateOf）。
	// 先释放锁，执行完再取回。
	r.states[id] = NodeStatusRunning
	r.running[id] = true
	// 传上下文副本：执行器只读前序产物，写回走 Output 通道。
	// 直接给指针会让执行器能改内部状态，出错时留下半截脏数据。
	ctxCopy := *r.ctx
	nodeInput := &AccessNodeInput{
		RunID:   r.ctx.RunID,
		Context: &ctxCopy,
		Payload: input,
	}
	r.mu.Unlock()

	res, err := exec(nodeInput)

	r.mu.Lock()
	delete(r.running, id)

	status := res.Status
	if status == "" {
		// 执行器没给状态：按结果推断
		if err != nil {
			status = NodeStatusFailed
		} else {
			status = NodeStatusDone
		}
	}
	res.Status = status

	// 保存结果：Code/Reason 要能被前端读到，
	// 否则 NEEDS_USER_INPUT 只能显示成一句无信息量的「失败」。
	r.results[id] = res

	// 只有成功时才写回产物。
	//
	// 失败节点的产物是半截的（比如工作区目录建了一半、Worker 绑了但没落库），
	// 写进上下文会让下游节点以为拿到了可用状态。
	//
	// 例外：BLOCKED 也要写回。
	//
	//	BLOCKED 不是「做了一半」，而是「检查完了、结论是不可继续」——
	//	这个结论本身（Blockers 列表）是完整且必须保留的。
	//	若丢弃，前端只能显示「被阻断」而说不出原因，
	//	运维不知道该补什么能力；节点 21 做契约校验时也拿不到阻断记录。
	if status == NodeStatusDone || status == NodeStatusSkipped || status == NodeStatusBlocked {
		r.applyOutputLocked(res.Output)
	}

	r.states[id] = status
	r.mu.Unlock()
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
// 规则：该节点之前的任何一个节点处于 BLOCKED 或 NEEDS_USER_INPUT，则不可继续。
//
// 为什么 BLOCKED 而非 FAILED 才阻断：
//   - FAILED 是「这次没成，修了可重试」
//   - BLOCKED 是「条件不满足，重试无用」
//
// 若 FAILED 也阻断，一次网络抖动就会让整个流程卡死。
//
// 为什么 NEEDS_USER_INPUT 也要阻断：
//
//	节点 4（依赖）等人补信息时，节点 5（建工作区）若照常执行，
//	会基于一份不完整的依赖清单建出工作区；等用户补完再改，
//	工作区内的挂载/网络配置已按错误前提生效，必须推倒重来。
//	所以它必须在语义上阻断后续 —— 但**不设终态保护**：
//	用户补完信息后重试可以继续（见 Step 里对 NEEDS_USER_INPUT 的特判）。
func (r *accessRun) canProceedLocked(id AccessNodeID) bool {
	target, ok := r.order[id]
	if !ok {
		return false
	}
	for nodeID, idx := range r.order {
		if idx < target {
			if s := r.states[nodeID]; s == NodeStatusBlocked || s == NodeStatusNeedsUserInput {
				return false
			}
		}
	}
	return true
}

// Summary 返回可读进度摘要。
//
// 必须把 NEEDS_USER_INPUT 单独统计：
// 它既不算「完成」也不算「失败」，若不计入，
// 运维看这行摘要会以为流程在正常推进，
// 实际正卡在等用户补一张表单。
func (r *accessRun) Summary() string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var done, skipped, blocked, notImpl, pending, needsInput int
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
		case NodeStatusNeedsUserInput:
			needsInput++
		}
	}

	total := len(accessPlan)
	out := fmt.Sprintf("①-A 接入进度：%d/%d 完成（跳过 %d，阻断 %d，未实现 %d，待执行 %d）",
		done, total, skipped, blocked, notImpl, pending)
	if needsInput > 0 {
		// 只在非零时追加，避免正常流程的摘要被噪音淹没
		out += fmt.Sprintf("，需用户补输入 %d", needsInput)
	}
	return out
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

	// Wired 表示**整条 ①-A 流程是否被生产路径驱动**（N33）。
	//
	// # 为什么节点级的 Implemented 不够
	//
	// `Implemented` 回答的是「这个节点有没有执行器」，而 24 个节点全部为 true
	// 时读者得到的印象是「流程可用」。实际事实是：`accessRun.Step` 在非测试代码里
	// **零调用**，`NewAccessRunWithBuiltinNodes` 只被本函数用来查询能力 ——
	// 也就是说 24 个节点「全实现、无一执行」（N33，与 N32 是同一个病）。
	//
	// 节点级的 Implemented 与流程级的 Wired 是**两个独立维度**：
	//
	//	Implemented=true,  Wired=false  ⇒ 能力齐全但没有任何生产驱动（今天的事实）
	//	Implemented=false, Wired=true   ⇒ 流程在跑但有节点是空壳（更危险，会静默跳过）
	//
	// 只报前者会让第二种形态无法表达，只报后者会让「能力缺口」不可见。两个都要。
	Wired bool `json:"wired"`
	// WiredReason 说明 Wired 为什么是这个值（留给运维看的一句话，不是机器码）。
	WiredReason string `json:"wired_reason,omitempty"`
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

	// N33：①-A 的编排体在生产路径上零调用（`accessRun.Step` 非测试零引用），
	// 因此如实报 Wired=false。这个常量不是「暂时写死」，它就是**当前事实**；
	// 哪天有人真的接线，`internal/controlplane/n32_liveness_test.go` 会先红，
	// 迫使接线者在同一个 PR 里改这里 —— 而不是让这个字段悄悄变成谎话。
	resp := AccessPlanResponse{
		Total: len(nodes),
		Wired: false,
		WiredReason: "①-A 的 24 节点编排（accessRun.Step）在生产路径上无调用方：" +
			"节点执行器已全部实现，但没有任何生产代码驱动这条流程；" +
			"当前接入行为由 controlplane 的既有服务路径决定",
	}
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
// 目前节点 1（登记程序）、节点 2（登记环境与资源策略）。
// 后续每填实一个节点，就在这里加一行 —— 这一行就是「该节点已可用」的声明。
//
// 顺序按 accessPlan 的节点顺序写，便于对照「哪些还差」。
func registerBuiltinNodes(r *accessRun) {
	r.Register(AccessNodeRegisterProgram, runRegisterProgramNode)
	r.Register(AccessNodeRegisterEnvironment, runRegisterEnvironmentNode)
	r.Register(AccessNodeBindAgent, runBindAgentNode)
	r.Register(AccessNodeFillDependency, runFillDependencyNode)
	r.Register(AccessNodeCreateWorkspace, runCreateWorkspaceNode)
	r.Register(AccessNodeDiscoverProgram, runDiscoverBuildNode)
	r.Register(AccessNodeDiscoverLifecycle, runDiscoverLifecycleNode)
	r.Register(AccessNodeDiscoverParameters, runDiscoverParametersNode)
	r.Register(AccessNodeDiscoverDependency, runDiscoverDependencyNode)
	r.Register(AccessNodeDiscoverTests, runDiscoverTestsNode)
	r.Register(AccessNodeDiscoverRollback, runDiscoverRollbackNode)
	r.Register(AccessNodeVerifyBuild, runVerifyBuildNode)
	r.Register(AccessNodeVerifyActivate, runVerifyActivateNode)
	r.Register(AccessNodeVerifyStart, runVerifyStartNode)
	r.Register(AccessNodeVerifyReady, runVerifyReadyNode)
	r.Register(AccessNodeVerifyParams, runVerifyParamsNode)
	r.Register(AccessNodeVerifyTests, runVerifyTestsNode)
	r.Register(AccessNodeVerifyCorrectness, runVerifyCorrectnessNode)
	r.Register(AccessNodeCheckDepCapacity, runCheckDepCapacityNode)
	r.Register(AccessNodeVerifyRollback, runVerifyRollbackNode)
	r.Register(AccessNodeVerifyHash, runVerifyHashNode)
	r.Register(AccessNodeFreezeContract, runFreezeContractNode)
	r.Register(AccessNodeCollectBaseline, runCollectBaselineNode)
	r.Register(AccessNodeEnterEvolution, runEnterEvolutionNode)
}

// ensureDiscoveryLocked 确保 DiscoveryResult 已初始化（调用方须持锁）。
//
// 延迟初始化而非在 newAccessRun 里建：AccessContext 会被 Snapshot/Restore
// 整体复制，若提前建好，Restore 一个旧快照（无 Discovery 字段）时
// 会出现「指针为 nil 但以为非 nil」的静默问题。
func (r *accessRun) ensureDiscoveryLocked() *DiscoveryResult {
	if r.ctx.Discovery == nil {
		r.ctx.Discovery = &DiscoveryResult{Version: discoveryVersion}
	}
	return r.ctx.Discovery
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

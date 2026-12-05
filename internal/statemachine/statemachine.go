// Package statemachine 实现 Task/Candidate/Experiment 状态机（对应 docs《核心数据模型》15 节）。
//
// 提供状态转换合法性检查（CanTransition），非法转换拒绝，为幂等与并发控制打基础。
package statemachine

// 实体类型常量。
const (
	EntityTask       = "task"
	EntityCandidate  = "candidate"
	EntityExperiment = "experiment"

	// EntityEvolutionRun 是 ①-B 进化任务。
	//
	// 为什么不复用 EntityTask：Task 的状态枚举
	// （CREATED/DISCOVERING/BASELINING/.../COMPLETED）描述的是
	// 「一个程序从接入到优化完成」的完整链路；
	// 而 EvolutionRun 描述的是「契约冻结之后，进化循环跑到第几组」。
	// 两者生命周期不同（①-A 只跑一次，①-B 循环多组），
	// 混在同一个实体里会让迁移表变成 15 条边的大杂烩，
	// 且「COMPLETED」在两套语义下含义不同。
	EntityEvolutionRun = "evolution_run"
)

// Task 主链状态（docs 15.1）。
var taskMainStates = []string{
	"CREATED", "DISCOVERING", "BASELINING", "ANALYZING", "PLANNING",
	"OPTIMIZING", "EXPERIMENTING", "EVALUATING", "ITERATING", "COMPLETED",
}

// Machine 状态机，transitions[entity][from][to] 表示合法转换。
//
// terminal[entity][state] 标记终态：终态不允许任何出边迁移（见 transition_guard.go）。
// 用独立的 terminal 集合而不是「查出边是否为空」判断，理由：
//   - 出边为空可能是「忘了加边」（bug），终态是「刻意不允许」（语义）
//   - 两者的处理不同：前者要修，后者是正常业务拒绝
//   - 显式集合让「哪些状态是终态」可读、可测、可审计
type Machine struct {
	transitions map[string]map[string]map[string]bool
	terminal    map[string]map[string]bool
}

func New() *Machine {
	m := &Machine{
		transitions: map[string]map[string]map[string]bool{},
		terminal:    map[string]map[string]bool{},
	}
	m.initTask()
	m.initCandidate()
	m.initExperiment()
	m.initEvolutionRun()
	m.initTerminals()
	return m
}

// markTerminal 把一个状态登记为终态。
func (m *Machine) markTerminal(entity, state string) {
	if m.terminal[entity] == nil {
		m.terminal[entity] = map[string]bool{}
	}
	m.terminal[entity][state] = true
}

// initTerminals 登记三个实体的终态集合（设计文档 §11.1）。
//
// 与迁移表分开维护的原因：终态是「语义声明」，应当集中可见。
// 若只靠「出边为空」推断，一旦有人误加一条终态出边，终态保护就静默失效。
func (m *Machine) initTerminals() {
	// Task 终态：正常完成 / 取消 / 失败 / 预算耗尽
	for _, s := range []string{"COMPLETED", "CANCELLED", "FAILED", "BUDGET_EXCEEDED"} {
		m.markTerminal(EntityTask, s)
	}
	// Candidate 终态：采纳 / 拒绝
	for _, s := range []string{"ACCEPTED", "REJECTED"} {
		m.markTerminal(EntityCandidate, s)
	}
	// Experiment 终态：成功 / 失败 / 无效
	for _, s := range []string{"SUCCEEDED", "FAILED", "INVALID"} {
		m.markTerminal(EntityExperiment, s)
	}
	// EvolutionRun 终态：正常完成 / 阻断 / 取消。
	//
	// PAUSED 不是终态：暂停后可恢复，且暂停期间预算仍被预占。
	// 把 PAUSED 当终态会导致「暂停后无法恢复」——
	// 那等于把「暂停」变成了「取消」，只是名字不同。
	for _, s := range []string{"COMPLETED", "BLOCKED", "CANCELLED"} {
		m.markTerminal(EntityEvolutionRun, s)
	}
}

// initEvolutionRun 注册 ①-B 进化任务的迁移表。
//
// 为什么明确禁止 RUNNING → INIT / PAUSED → INIT：
// 回初始态看起来像「重置」，实际会丢掉已完成的工作与预算账 ——
// 状态回到起点但钱已经花了，账对不上。
//
// 为什么禁止 PAUSED → COMPLETED：
// 停着不动就宣布完成，等于跳过了「这一组到底有没有改进」的判定。
func (m *Machine) initEvolutionRun() {
	// 初始态：可以启动，也可以直接阻断/取消（前置校验失败时）
	m.add(EntityEvolutionRun, "INIT", "RUNNING")
	m.add(EntityEvolutionRun, "INIT", "BLOCKED")
	m.add(EntityEvolutionRun, "INIT", "CANCELLED")

	// 运行中：可暂停、可完成、可阻断、可取消
	m.add(EntityEvolutionRun, "RUNNING", "PAUSED")
	m.add(EntityEvolutionRun, "RUNNING", "COMPLETED")
	m.add(EntityEvolutionRun, "RUNNING", "BLOCKED")
	m.add(EntityEvolutionRun, "RUNNING", "CANCELLED")

	// 暂停后：只能恢复运行或取消。
	// 不能直接到 COMPLETED（跳过判定），不能到 BLOCKED
	// （阻断原因必须在运行中发现，暂停时没有「发现」这个动作）。
	m.add(EntityEvolutionRun, "PAUSED", "RUNNING")
	m.add(EntityEvolutionRun, "PAUSED", "CANCELLED")
}

func (m *Machine) add(entity, from, to string) {
	if m.transitions[entity] == nil {
		m.transitions[entity] = map[string]map[string]bool{}
	}
	if m.transitions[entity][from] == nil {
		m.transitions[entity][from] = map[string]bool{}
	}
	m.transitions[entity][from][to] = true
}

func (m *Machine) addChain(entity string, states []string) {
	for i := 0; i < len(states)-1; i++ {
		m.add(entity, states[i], states[i+1])
	}
}

func (m *Machine) initTask() {
	m.addChain(EntityTask, taskMainStates)
	// 迭代回环（评价后继续搜索，docs 15.1 ITERATING）
	m.add(EntityTask, "EVALUATING", "OPTIMIZING")
	m.add(EntityTask, "ITERATING", "OPTIMIZING")
	// 特殊状态：主链任意状态（除终态 COMPLETED）可取消/失败/预算耗尽/暂停，并可恢复
	mainExceptFinal := taskMainStates[:len(taskMainStates)-1]
	for _, s := range mainExceptFinal {
		m.add(EntityTask, s, "CANCELLED")
		m.add(EntityTask, s, "FAILED")
		m.add(EntityTask, s, "BUDGET_EXCEEDED")
		m.add(EntityTask, s, "PAUSED")
		m.add(EntityTask, "PAUSED", s)
	}
}

func (m *Machine) initCandidate() {
	m.addChain(EntityCandidate, []string{
		"GENERATED", "VALIDATING", "BUILDING", "TESTING",
		"READY_FOR_EXPERIMENT", "EXPERIMENTING", "EVALUATING",
	})
	m.add(EntityCandidate, "EVALUATING", "ACCEPTED")
	m.add(EntityCandidate, "EVALUATING", "REJECTED")
}

func (m *Machine) initExperiment() {
	m.addChain(EntityExperiment, []string{
		"CREATED", "QUEUED", "SCHEDULED", "RUNNING", "COLLECTING",
	})
	m.add(EntityExperiment, "COLLECTING", "SUCCEEDED")
	m.add(EntityExperiment, "COLLECTING", "FAILED")
	m.add(EntityExperiment, "COLLECTING", "INVALID")
	m.add(EntityExperiment, "RUNNING", "FAILED")
}

// CanTransition 判断状态转换是否合法（docs 15.4 StateMachine.CanTransition）。
func (m *Machine) CanTransition(entityType, from, to string) bool {
	entityMap, ok := m.transitions[entityType]
	if !ok {
		return false
	}
	fromMap, ok := entityMap[from]
	if !ok {
		return false
	}
	return fromMap[to]
}

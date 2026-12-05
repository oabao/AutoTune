// Package statemachine 实现 Task/Candidate/Experiment 状态机（对应 docs《核心数据模型》15 节）。
//
// 提供状态转换合法性检查（CanTransition），非法转换拒绝，为幂等与并发控制打基础。
package statemachine

// 实体类型常量。
const (
	EntityTask       = "task"
	EntityCandidate  = "candidate"
	EntityExperiment = "experiment"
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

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
type Machine struct {
	transitions map[string]map[string]map[string]bool
}

func New() *Machine {
	m := &Machine{transitions: map[string]map[string]map[string]bool{}}
	m.initTask()
	m.initCandidate()
	m.initExperiment()
	return m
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

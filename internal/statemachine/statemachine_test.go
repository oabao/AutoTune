package statemachine

import "testing"

func TestTaskLinearTransitions(t *testing.T) {
	m := New()
	path := []string{"CREATED", "DISCOVERING", "BASELINING", "ANALYZING", "PLANNING",
		"OPTIMIZING", "EXPERIMENTING", "EVALUATING", "ITERATING", "COMPLETED"}
	for i := 0; i < len(path)-1; i++ {
		if !m.CanTransition(EntityTask, path[i], path[i+1]) {
			t.Errorf("Task %s → %s 应为合法转换", path[i], path[i+1])
		}
	}
}

func TestTaskIllegalJumpRejected(t *testing.T) {
	m := New()
	if m.CanTransition(EntityTask, "CREATED", "EXPERIMENTING") {
		t.Errorf("Task CREATED → EXPERIMENTING 应为非法（跳步）")
	}
	if m.CanTransition(EntityTask, "COMPLETED", "OPTIMIZING") {
		t.Errorf("Task COMPLETED → OPTIMIZING 应为非法（终态不可逆）")
	}
}

func TestTaskSpecialStates(t *testing.T) {
	m := New()
	// 任意主链状态可取消/失败
	for _, from := range []string{"CREATED", "DISCOVERING", "OPTIMIZING", "EXPERIMENTING"} {
		if !m.CanTransition(EntityTask, from, "CANCELLED") {
			t.Errorf("Task %s → CANCELLED 应合法", from)
		}
		if !m.CanTransition(EntityTask, from, "FAILED") {
			t.Errorf("Task %s → FAILED 应合法", from)
		}
	}
}

func TestTaskIterationLoop(t *testing.T) {
	m := New()
	// 评价后可继续优化（迭代）
	if !m.CanTransition(EntityTask, "EVALUATING", "OPTIMIZING") {
		t.Errorf("Task EVALUATING → OPTIMIZING 应合法（迭代）")
	}
}

func TestCandidateTransitions(t *testing.T) {
	m := New()
	path := []string{"GENERATED", "VALIDATING", "BUILDING", "TESTING",
		"READY_FOR_EXPERIMENT", "EXPERIMENTING", "EVALUATING"}
	for i := 0; i < len(path)-1; i++ {
		if !m.CanTransition(EntityCandidate, path[i], path[i+1]) {
			t.Errorf("Candidate %s → %s 应为合法", path[i], path[i+1])
		}
	}
	if !m.CanTransition(EntityCandidate, "EVALUATING", "ACCEPTED") {
		t.Errorf("Candidate EVALUATING → ACCEPTED 应合法")
	}
	if !m.CanTransition(EntityCandidate, "EVALUATING", "REJECTED") {
		t.Errorf("Candidate EVALUATING → REJECTED 应合法")
	}
}

func TestExperimentTransitions(t *testing.T) {
	m := New()
	path := []string{"CREATED", "QUEUED", "SCHEDULED", "RUNNING", "COLLECTING", "SUCCEEDED"}
	for i := 0; i < len(path)-1; i++ {
		if !m.CanTransition(EntityExperiment, path[i], path[i+1]) {
			t.Errorf("Experiment %s → %s 应为合法", path[i], path[i+1])
		}
	}
	if !m.CanTransition(EntityExperiment, "COLLECTING", "FAILED") {
		t.Errorf("Experiment COLLECTING → FAILED 应合法")
	}
	if !m.CanTransition(EntityExperiment, "COLLECTING", "INVALID") {
		t.Errorf("Experiment COLLECTING → INVALID 应合法")
	}
}

func TestUnknownEntityOrState(t *testing.T) {
	m := New()
	if m.CanTransition("unknown_entity", "A", "B") {
		t.Errorf("未知实体类型应返回 false")
	}
	if m.CanTransition(EntityTask, "NOT_A_STATE", "CREATED") {
		t.Errorf("未知状态应返回 false")
	}
}

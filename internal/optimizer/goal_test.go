package optimizer

import "testing"

func TestGoalValidate(t *testing.T) {
	g := &Goal{
		ID:             "goal-1",
		Minimize:       []string{"cpu_seconds", "memory_bytes"},
		Constraints:    []Constraint{{Metric: "throughput", Operator: ">=", Value: 10000}},
		MaxExperiments: 100,
	}
	if err := g.Validate(); err != nil {
		t.Errorf("合法 goal 应通过校验，实际: %v", err)
	}
}

func TestGoalValidateEmptyMinimize(t *testing.T) {
	g := &Goal{ID: "g", MaxExperiments: 10}
	if err := g.Validate(); err == nil {
		t.Errorf("空 minimize 应报错")
	}
}

func TestGoalValidateInvalidOperator(t *testing.T) {
	g := &Goal{
		Minimize:       []string{"cpu_seconds"},
		Constraints:    []Constraint{{Metric: "throughput", Operator: "contains", Value: 1}},
		MaxExperiments: 10,
	}
	if err := g.Validate(); err == nil {
		t.Errorf("非法操作符应报错")
	}
}

func TestGoalValidateNonPositiveBudget(t *testing.T) {
	g := &Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 0}
	if err := g.Validate(); err == nil {
		t.Errorf("非正预算应报错")
	}
}

func TestConstraintCheck(t *testing.T) {
	cases := []struct {
		op    string
		value float64
		check float64
		want  bool
	}{
		{">=", 10000, 10000, true},
		{">=", 10000, 9999, false},
		{"<=", 100, 100, true},
		{"<=", 100, 101, false},
		{">", 0, 1, true},
		{"<", 100, 99, true},
		{"==", 5, 5, true},
		{"==", 5, 6, false},
	}
	for _, c := range cases {
		cons := Constraint{Metric: "m", Operator: c.op, Value: c.value}
		if got := cons.Check(c.check); got != c.want {
			t.Errorf("Check(%s, %v, %v) = %v, want %v", c.op, c.value, c.check, got, c.want)
		}
	}
}

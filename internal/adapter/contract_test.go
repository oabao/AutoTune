package adapter

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunCorrectnessChecks_MandatoryGate(t *testing.T) {
	checks := []CorrectnessCheck{
		{Type: "unit", Name: "单元测试", Command: "true", Mandatory: true},
		{Type: "integration", Name: "集成测试", Command: "exit 1", Mandatory: true},
		{Type: "regression", Name: "回归测试", Command: "true", Mandatory: false},
	}
	results, allPassed := RunCorrectnessChecks("", checks)
	if allPassed {
		t.Fatalf("存在强制门禁失败时应返回 false")
	}
	if len(results) != 3 {
		t.Fatalf("应有 3 项结果，got %d", len(results))
	}
	if results[1].Passed {
		t.Fatalf("集成测试 exit 1 应判定失败")
	}
	if results[2].Passed != true {
		t.Fatalf("回归测试 true 应通过")
	}
}

func TestRunCorrectnessChecks_SuccessConditions(t *testing.T) {
	cases := []struct {
		cond     string
		cmd      string
		wantPass bool
	}{
		{"exit0", "true", true},
		{"exit0", "exit 2", false},
		{"contains:hello", "echo hello world", true},
		{"contains:bye", "echo hello world", false},
		{"regex:^hello$", "echo hello", true},
		{"regex:^bye$", "echo hello", false},
		{"always", "exit 1", true},
	}
	for _, c := range cases {
		got, _ := runCheck("", CorrectnessCheck{Command: c.cmd, SuccessCondition: c.cond})
		if got != c.wantPass {
			t.Fatalf("success_condition=%q cmd=%q: got %v want %v", c.cond, c.cmd, got, c.wantPass)
		}
	}
}

func TestRunCorrectnessChecks_NonMandatoryWarnDoesNotFail(t *testing.T) {
	checks := []CorrectnessCheck{
		{Type: "protocol", Name: "协议兼容", Command: "exit 1", Mandatory: false, FailurePolicy: "warn"},
	}
	_, allPassed := RunCorrectnessChecks("", checks)
	if !allPassed {
		t.Fatalf("非强制项失败（warn）不应导致整体失败")
	}
}

func TestRunCorrectnessContract_Result(t *testing.T) {
	res := RunCorrectnessContract("", []CorrectnessCheck{
		{Type: "unit", Name: "单测", Command: "exit 1", Mandatory: true},
	})
	if res.Status != StatusFailed {
		t.Fatalf("强制项失败应返回 FAILED，got %s", res.Status)
	}
	if res.Error == "" {
		t.Fatalf("失败信息不应为空")
	}
}

func TestRunCorrectnessChecks_OutputCompare(t *testing.T) {
	dir := t.TempDir()
	ref := filepath.Join(dir, "baseline.json")
	if err := os.WriteFile(ref, []byte("{\"checksum\":\"abc\"}"), 0o644); err != nil {
		t.Fatal(err)
	}
	checks := []CorrectnessCheck{
		{Type: "output_compare", Name: "输出对比", Command: "echo '{\"checksum\":\"abc\"}'", ReferenceFile: ref, Mandatory: true},
	}
	_, allPassed := RunCorrectnessChecks(dir, checks)
	if !allPassed {
		t.Fatalf("输出一致应通过")
	}
	// 不一致应失败。
	checks[0].Command = "echo '{\"checksum\":\"xyz\"}'"
	_, allPassed = RunCorrectnessChecks(dir, checks)
	if allPassed {
		t.Fatalf("输出不一致应失败")
	}
}

func TestRunCorrectnessChecks_Invariant(t *testing.T) {
	checks := []CorrectnessCheck{
		{
			Type: "invariant", Name: "记录不丢失", Command: "echo '{\"input_count\":100,\"output_count\":100}'",
			Rules:     []InvariantRule{{Name: "no_lost", LeftField: "output_count", Operator: "==", RightField: "input_count"}},
			Mandatory: true,
		},
	}
	_, allPassed := RunCorrectnessChecks("", checks)
	if !allPassed {
		t.Fatalf("output_count==input_count 应成立")
	}
	// 不成立应失败。
	checks[0].Command = "echo '{\"input_count\":100,\"output_count\":99}'"
	_, allPassed = RunCorrectnessChecks("", checks)
	if allPassed {
		t.Fatalf("output_count(99)!=input_count(100) 应失败")
	}
}

func TestCompareValues(t *testing.T) {
	if !compareValues(float64(100), float64(100), "==") {
		t.Fatal("100==100 应为 true")
	}
	if !compareValues(float64(5), float64(3), ">") {
		t.Fatal("5>3 应为 true")
	}
	if compareValues("a", "b", "==") {
		t.Fatal("字符串 a==b 应为 false")
	}
	if !compareValues("a", "a", "==") {
		t.Fatal("字符串 a==a 应为 true")
	}
}

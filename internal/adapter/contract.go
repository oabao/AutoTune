package adapter

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// CorrectnessCheck 正确性契约中的一项检查（D06 §4.6 + D03 §11.1）。
//
// 支持八类检查：unit / integration / regression / data_consistency / protocol / custom
// / output_compare（输出结果对比）/ invariant（不变量）。
type CorrectnessCheck struct {
	// Type 是检查类型：unit / integration / regression / data_consistency / protocol / custom / output_compare / invariant。
	Type string `json:"type"`
	// Name 是检查内容描述（展示给用户）。
	Name string `json:"name"`
	// Command 是执行命令（shell）。为空表示「声明式检查」（由 Adapter 自行执行）。
	Command string `json:"command,omitempty"`
	// SuccessCondition 是成功条件：exit0（默认）/ contains:<子串> / regex:<正则> / always。
	SuccessCondition string `json:"success_condition,omitempty"`
	// Mandatory 表示是否强制门禁：失败则拒绝候选（否则仅告警）。
	Mandatory bool `json:"mandatory"`
	// FailurePolicy 是失败处理方式：reject（默认）/ warn。
	FailurePolicy string `json:"failure_policy,omitempty"`
	// ReferenceFile 是 output_compare 的 baseline 输出文件（相对 workDir 或绝对路径）。
	ReferenceFile string `json:"reference_file,omitempty"`
	// Rules 是 invariant 的不变量规则列表。
	Rules []InvariantRule `json:"rules,omitempty"`
}

// InvariantRule 是不变量规则（D03 §11.1 invariant，如 output_count == input_count）。
// 结构化表达：LeftField Operator RightField（从命令的 JSON 输出中取字段比较）。
type InvariantRule struct {
	Name       string `json:"name"`
	LeftField  string `json:"left_field"`
	Operator   string `json:"operator"` // == / != / > / < / >= / <=
	RightField string `json:"right_field"`
}

// CheckResult 单项检查的执行结果。
type CheckResult struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	Passed    bool   `json:"passed"`
	Mandatory bool   `json:"mandatory"`
	Detail    string `json:"detail,omitempty"`
}

// ContractWorkDir 返回契约命令的执行目录（SourceDir 相对 WorkDir，缺省为 WorkDir）。
func ContractWorkDir(ctx *Context) string {
	if ctx == nil {
		return ""
	}
	if ctx.Build != nil && strings.TrimSpace(ctx.Build.SourceDir) != "" {
		return filepath.Join(ctx.WorkDir, ctx.Build.SourceDir)
	}
	return ctx.WorkDir
}

// RunCorrectnessChecks 执行契约中的全部检查项，返回逐项结果与「是否全部强制项通过」。
func RunCorrectnessChecks(workDir string, checks []CorrectnessCheck) ([]CheckResult, bool) {
	results := make([]CheckResult, 0, len(checks))
	allPassed := true
	for _, c := range checks {
		passed, detail := runCheck(workDir, c)
		results = append(results, CheckResult{
			Type:      c.Type,
			Name:      c.Name,
			Passed:    passed,
			Mandatory: c.Mandatory,
			Detail:    detail,
		})
		if c.Mandatory && !passed {
			allPassed = false
		}
	}
	return results, allPassed
}

// RunCorrectnessContract 执行契约并返回结构化 Result（适配 Adapter.RunTests/ValidateCorrectness 的返回约定）。
func RunCorrectnessContract(workDir string, checks []CorrectnessCheck) *Result {
	results, allPassed := RunCorrectnessChecks(workDir, checks)
	data := map[string]interface{}{"checks": results, "passed": allPassed}
	if !allPassed {
		return &Result{Status: StatusFailed, Data: data, Error: contractFailureMessage(results)}
	}
	return &Result{Status: StatusSuccess, Data: data}
}

// contractFailureMessage 汇总未通过的强制门禁项，形成可读的失败信息。
func contractFailureMessage(results []CheckResult) string {
	var failed []string
	for _, r := range results {
		if r.Mandatory && !r.Passed {
			failed = append(failed, r.Name+"（"+r.Type+"）")
		}
	}
	if len(failed) == 0 {
		return "正确性契约检查未通过"
	}
	return "强制门禁未通过: " + strings.Join(failed, "、")
}

// runCheck 执行单项检查并返回 (是否通过, 详情)。
func runCheck(workDir string, c CorrectnessCheck) (bool, string) {
	// 结构化验证类型：output_compare（输出对比）与 invariant（不变量）。
	switch c.Type {
	case "output_compare":
		return runOutputCompare(workDir, c)
	case "invariant":
		return runInvariant(workDir, c)
	}
	if strings.TrimSpace(c.Command) == "" {
		// 无命令的检查项视为「声明式检查」，由 Adapter 自身保证，此处默认通过。
		return true, "无命令（声明式检查）"
	}
	out, err := RunShellCommand(workDir, c.Command)
	exitOK := err == nil
	output := strings.TrimSpace(string(out))
	passed := evaluateSuccess(c.SuccessCondition, exitOK, output)
	detail := output
	if !exitOK {
		code := ""
		if ee, ok := err.(*exec.ExitError); ok {
			code = " exit=" + ee.ProcessState.String()
		}
		detail = "命令执行失败" + code + ": " + detail
	}
	return passed, detail
}

// runOutputCompare 执行命令并将输出与 baseline 参考文件对比（D03 §11.2 输出结果比较）。
func runOutputCompare(workDir string, c CorrectnessCheck) (bool, string) {
	out, err := RunShellCommand(workDir, c.Command)
	output := strings.TrimSpace(string(out))
	if err != nil {
		return false, "命令执行失败: " + err.Error() + ": " + output
	}
	if strings.TrimSpace(c.ReferenceFile) == "" {
		return true, "无参考文件（跳过对比）"
	}
	refPath := c.ReferenceFile
	if !filepath.IsAbs(refPath) {
		refPath = filepath.Join(workDir, refPath)
	}
	refBytes, err := os.ReadFile(refPath)
	if err != nil {
		return false, "读取参考文件失败: " + err.Error()
	}
	ref := strings.TrimSpace(string(refBytes))
	if output == ref {
		return true, "输出与基线一致"
	}
	return false, fmt.Sprintf("输出与基线不一致\n--- 基线 ---\n%s\n--- 实际 ---\n%s", ref, output)
}

// runInvariant 执行命令、解析 JSON 输出并验证不变量规则（D03 §11.2 不变量验证）。
func runInvariant(workDir string, c CorrectnessCheck) (bool, string) {
	out, err := RunShellCommand(workDir, c.Command)
	output := strings.TrimSpace(string(out))
	if err != nil {
		return false, "命令执行失败: " + err.Error() + ": " + output
	}
	if len(c.Rules) == 0 {
		return true, "无不变量规则（跳过）"
	}
	var obj map[string]interface{}
	if err := json.Unmarshal([]byte(output), &obj); err != nil {
		return false, "输出非 JSON，无法验证不变量: " + err.Error()
	}
	var failures []string
	for _, r := range c.Rules {
		lv, lok := obj[r.LeftField]
		rv, rok := obj[r.RightField]
		if !lok || !rok {
			failures = append(failures, fmt.Sprintf("%s: 字段缺失(left=%s right=%s)", r.Name, r.LeftField, r.RightField))
			continue
		}
		if !compareValues(lv, rv, r.Operator) {
			failures = append(failures, fmt.Sprintf("%s: %v %s %v 不成立", r.Name, lv, r.Operator, rv))
		}
	}
	if len(failures) > 0 {
		return false, strings.Join(failures, "; ")
	}
	return true, fmt.Sprintf("%d 条不变量全部成立", len(c.Rules))
}

// compareValues 比较两个 JSON 值（数字优先，回退字符串比较）。
func compareValues(l, r interface{}, op string) bool {
	if lf, lok := toFloatValue(l); lok {
		if rf, rok := toFloatValue(r); rok {
			switch op {
			case "==":
				return lf == rf
			case "!=":
				return lf != rf
			case ">":
				return lf > rf
			case "<":
				return lf < rf
			case ">=":
				return lf >= rf
			case "<=":
				return lf <= rf
			}
			return false
		}
	}
	ls, rs := fmt.Sprint(l), fmt.Sprint(r)
	switch op {
	case "==":
		return ls == rs
	case "!=":
		return ls != rs
	}
	return false
}

// toFloatValue 将 JSON 数值（float64 或可转数值）转为 float64。
func toFloatValue(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// evaluateSuccess 判定成功条件（D06 §4.6「成功条件」）。
func evaluateSuccess(condition string, exitOK bool, output string) bool {
	cond := strings.TrimSpace(condition)
	switch {
	case cond == "" || cond == "exit0":
		return exitOK
	case cond == "always" || cond == "true":
		return true
	case strings.HasPrefix(cond, "contains:"):
		return strings.Contains(output, strings.TrimPrefix(cond, "contains:"))
	case strings.HasPrefix(cond, "regex:"):
		re, err := regexp.Compile(strings.TrimPrefix(cond, "regex:"))
		if err != nil {
			return false
		}
		return re.MatchString(output)
	default:
		return exitOK
	}
}

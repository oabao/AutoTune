package optimizerwiring

// 本文件是 P1-3 T04 的**核心验收**：依赖门禁接入后，正常程序不被误伤。
//
// # 验收什么
//
// 一个纯计算的真实程序（go-demo）跑完整 `Engine.Run`：
//
//	门禁结论 = NO_DEPENDENCIES（分支 ②：观测过、无声明、零事实）
//	⇒ 候选**不带任何依赖资格码**
//	⇒ `SelectFrontInputs` 保留它们
//	⇒ **Pareto 前沿非空**
//
// 这条用例存在的理由：P1-3 把门禁插进了主路径。若门禁对纯计算程序判错
// （例如判成 UNOBSERVED ⇒ 剥夺资格），结果是**所有实验的候选都不进前沿**，
// 而报告仍然"成功" —— 那正是这套设计一路在禁的形态。
//
// # 为什么用真实 Adapter + 真实程序而不是桩
//
// 桩能证明"我传进去的东西被正确处理"，证明不了"真实 Adapter 的形状
// （实现了哪些可选接口）会让门禁走哪一支"。而这一轮已经踩过三次
// 「夹具内嵌接口 ⇒ 可选能力被静默吃掉」的坑（§8）：桩的形状太容易与被测对象不同。
//
// 无 go 工具链时 skip（CI 里没有 go 就不该判失败）。

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// buildGoDemoForGate 构建 go-demo 示例程序，返回二进制路径；无工具链则 skip。
func buildGoDemoForGate(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go 工具链不可用，跳过真实 Adapter 验收")
	}
	bin := filepath.Join(t.TempDir(), "go-demo")
	cmd := exec.Command("go", "build", "-o", bin, "rsi-platform/examples/go-demo")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("构建 go-demo 失败（环境问题，不是被测行为）: %v\n%s", err, out)
	}
	return bin
}

// TestEngineRunNoDependenciesKeepsCandidatesInFront 是 T04 的核心验收。
func TestEngineRunNoDependenciesKeepsCandidatesInFront(t *testing.T) {
	bin := buildGoDemoForGate(t)

	g := goadapter.New()
	actx := &adapter.Context{
		ProgramID: "go-demo",
		TaskID:    "task-t04-e2e",
		WorkDir:   t.TempDir(),
		Configuration: map[string]interface{}{
			"command": bin, "workers": 1, "size": 2000000,
		},
	}
	engine := optimizer.NewEngine(
		g,
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 32}}},
		benchmark.Workload{ID: "t04-wl"},
		benchmark.RunSpec{ExperimentID: "exp-t04", TaskID: "task-t04-e2e", ProgramID: "go-demo", AdapterID: "go-adapter"},
	)
	var messages []string
	engine.SetObserver(func(e optimizer.Event) {
		messages = append(messages, e.Stage+"|"+e.Message)
	})

	report, err := engine.Run(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 1}, actx)
	if err != nil {
		t.Fatalf("纯计算程序不该因依赖门禁失败: %v\n事件:\n%s", err, strings.Join(messages, "\n"))
	}
	if report == nil || len(report.Candidates) == 0 {
		t.Fatalf("报告里应有候选\n事件:\n%s", strings.Join(messages, "\n"))
	}

	// ① 门禁确实走了分支 ②（而不是 ① UNOBSERVED）。
	// 这一步是「先确认输入真的走到目标分支」的实测：若 goadapter 反过来
	// 没实现观测接口，结论会是 UNOBSERVED，后面的断言就全都在验错误的东西。
	joined := strings.Join(messages, "\n")
	if !strings.Contains(joined, "结论 NO_DEPENDENCIES") {
		t.Fatalf("go-adapter 应判 NO_DEPENDENCIES（观测过、无声明、零事实），"+
			"事件里没有这个结论 ⇒ 本用例没有走到目标分支:\n%s", joined)
	}

	// ② 候选不带任何依赖资格码（不被凭空剥夺）。
	for _, ev := range report.Candidates {
		for _, q := range ev.Qualifications {
			if strings.HasPrefix(q.Code, "DEPENDENCY_") {
				t.Fatalf("纯计算程序的候选被挂了依赖资格码 %s（凭空剥夺）: %+v", q.Code, q)
			}
		}
		if !ev.Qualified() {
			t.Fatalf("纯计算程序的候选应具备评价资格，实际被剥夺: %+v", ev.Qualifications)
		}
		if len(ev.Evaluation.Metrics) == 0 {
			t.Fatalf("候选 %s 没有指标", ev.Candidate.ID)
		}
	}

	// ③ 前沿非空 —— 这才是「不被误伤」的最终证据。
	if len(report.ParetoFront) == 0 {
		t.Fatalf("Pareto 前沿为空：依赖门禁把纯计算程序的候选排除了\n"+
			"候选资格：%+v\n事件:\n%s", report.Candidates[0].Qualifications, joined)
	}
}

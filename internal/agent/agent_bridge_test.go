package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/codingagent"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
)

// 本文件覆盖「三个判断环节改走 agent」的桥（agent_bridge.go）：
//   - agent 成功产出 → 结论来自文件，事件里标「由 agent 产出」
//   - agent 不写文件 / 写坏 / 自报失败 / 未配置 → **回退到直连模型**，且事件可见
//
// # 为什么这些用例必须存在
//
// 回退路径最大的风险不是「回退失败」，而是「回退静默」：报告看起来一切正常，
// 但我们无法知道那三个环节到底是 agent 用本地证据判断的，还是模型在文字上推的。
// 一旦分不清，前面所有「按证据归因」的工作都失去了可观测性。所以每条回退路径都要
// 有断言钉住「事件里能看到回退原因」。

// fakeClaudeScript 是一个假的 `claude` CLI：按任务里的 schema 决定写哪份 JSON。
//
// 用 PATH 覆盖而不是给 codingagent 加测试专用构造器：生产代码不该为了测试多一个
// 「可以换 bin」的口子（那等于把 agent 可替换性偷偷做成配置），而 exec 本来就是按
// PATH 解析命令名的，测试把假 claude 放到 PATH 最前面即可，零侵入。
const fakeClaudeScript = `#!/bin/sh
# 参数：-p <task> --dangerously-skip-permissions --output-format text
task="$2"
mode="${RSI_FAKE_MODE:-write}"
case "$mode" in
  fail) echo "fake claude: boom" >&2; exit 1 ;;
  none) exit 0 ;;
  patch)
    if [ -n "$RSI_FAKE_PROTECTED" ]; then
      if printf 'write outside the copy\n' >> "$RSI_FAKE_PROTECTED"; then exit 21; fi
    fi
    # 模拟源码优化：只按需改动副作用文件（RSI_FAKE_TOUCH），不写 JSON。
    if [ -n "$RSI_FAKE_TOUCH" ]; then printf '// tampered by agent\n' >> "$RSI_FAKE_TOUCH"; fi
    exit 0 ;;
esac
# 从任务文本里取出输出文件绝对路径（任务要求它单独占一行）
out=$(printf '%s\n' "$task" | grep -o '/[^  ]*\.json' | head -1)
[ -z "$out" ] && { echo "fake claude: no out path in task" >&2; exit 2; }
mkdir -p "$(dirname "$out")"
if [ "$mode" = "error" ]; then
  printf '{"_error":"fake claude: 我查了 index.js，但本地没有可用的压测工具"}' > "$out"
  exit 0
fi
if [ "$mode" = "garbage" ]; then
  printf '这不是 JSON' > "$out"
  exit 0
fi
if [ "$mode" = "empty" ]; then
  printf '{}' > "$out"
  exit 0
fi
case "$task" in
  *'"findings"'*)
    printf '%s' '{"findings":[{"finding_id":"f-agent-1","type":"latency_high","metric":"latency_ms","observation":"来自 agent 的本地诊断","evidence":"读了 index.js","confidence":0.9}]}' > "$out" ;;
  *'"hypotheses"'*)
    printf '%s' '{"hypotheses":[{"hypothesis":"agent 假设","reasoning":"本地核实过","confidence":"high","expected":"降延迟","risk":"低","verification":"跑一次"}]}' > "$out" ;;
  *'"candidates"'*)
    printf '%s' '{"candidates":[{"config":{"workers":2},"rationale":"agent 判断","expected_impact":"降延迟","risk":"低","verification":"跑一次"}]}' > "$out" ;;
  *)
    echo "fake claude: unknown stage" >&2; exit 3 ;;
esac
# 可选的「副作用」：模拟 agent 顺手改了别处的文件（防篡改用例用）。
# 路径相对 cwd（= worktree 根），因此不要用仓库里的绝对路径。
if [ -n "$RSI_FAKE_TOUCH" ]; then printf '// tampered by agent\n' >> "$RSI_FAKE_TOUCH"; fi
exit 0
`

// installFakeClaude 把假 claude 放到 PATH 最前面，返回其路径。
func installFakeClaude(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "claude")
	if err := os.WriteFile(path, []byte(fakeClaudeScript), 0o755); err != nil {
		t.Fatalf("写入假 claude 失败: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return path
}

// fakeCodingAgent 构造一个「真的会通过 PATH 调 claude」的客户端（不涉及网络）。
func fakeCodingAgent(t *testing.T) *codingagent.Client {
	t.Helper()
	installFakeClaude(t)
	c := codingagent.NewFromConfig(llm.Config{BaseURL: "http://127.0.0.1:1/v1", APIKey: "stub", Model: "stub"})
	if c == nil {
		t.Fatalf("构造 coding agent 失败")
	}
	c.SetTimeout(0)
	return c
}

// llmStub 返回一个固定回复的 OpenAI 兼容桩（回退路径用）。
func llmStub(t *testing.T, content string) llm.Resolver {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, _ := json.Marshal(map[string]interface{}{
			"choices": []map[string]interface{}{{"message": map[string]string{"role": "assistant", "content": content}}},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	}))
	t.Cleanup(srv.Close)
	return llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: srv.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})
}

// newBridgeRunner 构造一个「有 agent + 有回退模型」的 Runner，并收集事件。
func newBridgeRunner(t *testing.T, fallbackContent string) (*Runner, *[]string, string) {
	t.Helper()
	work := t.TempDir()
	r := New(llmStub(t, fallbackContent), nil, benchmark.NewEngineWithRounds(1), benchmark.Workload{}, benchmark.RunSpec{})
	r.SetCodingAgent(fakeCodingAgent(t))
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Stage+": "+e.Message) })
	return r, &events, work
}

// stageInputs 是三个环节共用的最小输入。
func stageInputs() (*optimizer.Goal, map[string]float64, *optimizer.SearchSpace) {
	goal := &optimizer.Goal{Minimize: []string{"latency_ms"}}
	baseline := map[string]float64{"latency_ms": 120}
	space := &optimizer.SearchSpace{Parameters: []optimizer.Parameter{
		{Name: "workers", Type: "integer", Min: 1, Max: 128, Default: 4, DomainKnown: true, Description: "worker 数"},
	}}
	return goal, baseline, space
}

// TestAnalyzeUsesAgentOutput 证明瓶颈分析的结论确实来自 agent 写的文件。
func TestAnalyzeUsesAgentOutput(t *testing.T) {
	r, events, work := newBridgeRunner(t, `{"findings":[]}`)
	goal, baseline, space := stageInputs()

	findings, err := r.analyze(context.Background(), &adapter.Context{WorkDir: work}, goal, baseline, space)
	if err != nil {
		t.Fatalf("analyze 失败: %v", err)
	}
	if len(findings) != 1 || findings[0].FindingID != "f-agent-1" {
		t.Fatalf("应使用 agent 写出的 findings，实际 %+v", findings)
	}
	// 输出文件必须真的落在约定位置（便于事后审计）。
	if _, serr := os.Stat(filepath.Join(work, agentOutDir, "analyst.json")); serr != nil {
		t.Fatalf("agent 输出未落在约定路径: %v", serr)
	}
	assertEventContains(t, *events, "由 agent 在本地诊断后产出")
}

// TestAllThreeStagesUseAgent 三个环节都走 agent（一次跑通，顺带验证 schema 不被写错）。
func TestAllThreeStagesUseAgent(t *testing.T) {
	r, events, work := newBridgeRunner(t, `{}`)
	goal, baseline, space := stageInputs()
	actx := &adapter.Context{WorkDir: work}

	findings, err := r.analyze(context.Background(), actx, goal, baseline, space)
	if err != nil || len(findings) == 0 {
		t.Fatalf("analyze 失败: %v %+v", err, findings)
	}
	hyps, err := r.hypothesize(context.Background(), actx, goal, space, findings)
	if err != nil || len(hyps) == 0 {
		t.Fatalf("hypothesize 失败: %v %+v", err, hyps)
	}
	cfgs, err := r.propose(context.Background(), actx, goal, baseline, space, hyps, nil, 2, 1)
	if err != nil || len(cfgs) == 0 {
		t.Fatalf("propose 失败: %v %+v", err, cfgs)
	}
	if cfgs[0]["workers"] == nil {
		t.Fatalf("候选配置应来自 agent 输出，实际 %+v", cfgs[0])
	}
	for _, want := range []string{"瓶颈分析", "优化假设", "参数候选生成"} {
		assertEventContains(t, *events, want)
	}
}

// TestAnalyzeFallsBackWhenAgentWritesNothing 证明「agent 不写文件」会回退且事件可见。
func TestAnalyzeFallsBackWhenAgentWritesNothing(t *testing.T) {
	r, events, work := newBridgeRunner(t,
		`{"findings":[{"finding_id":"f-llm-1","type":"latency_high","metric":"latency_ms","observation":"来自直连模型","confidence":0.5}]}`)
	t.Setenv("RSI_FAKE_MODE", "none")
	goal, baseline, space := stageInputs()

	findings, err := r.analyze(context.Background(), &adapter.Context{WorkDir: work}, goal, baseline, space)
	if err != nil {
		t.Fatalf("analyze 失败: %v", err)
	}
	if len(findings) != 1 || findings[0].FindingID != "f-llm-1" {
		t.Fatalf("应回退到直连模型的结果，实际 %+v", findings)
	}
	assertEventContains(t, *events, "已回退到模型直连")
	assertEventContains(t, *events, "未产出")
}

// TestAnalyzeFallsBackOnAgentError 证明 `_error` 自报失败会回退，且原因进事件流。
func TestAnalyzeFallsBackOnAgentError(t *testing.T) {
	r, events, work := newBridgeRunner(t,
		`{"findings":[{"finding_id":"f-llm-1","type":"latency_high","metric":"latency_ms","observation":"回退","confidence":0.5}]}`)
	t.Setenv("RSI_FAKE_MODE", "error")
	goal, baseline, space := stageInputs()

	findings, err := r.analyze(context.Background(), &adapter.Context{WorkDir: work}, goal, baseline, space)
	if err != nil || len(findings) != 1 || findings[0].FindingID != "f-llm-1" {
		t.Fatalf("应回退成功，err=%v findings=%+v", err, findings)
	}
	assertEventContains(t, *events, "agent 报告无法完成")
}

// TestAgentGarbageFallsBack 证明「写了非 JSON」也会回退（不能把坏文件当结论）。
func TestAgentGarbageFallsBack(t *testing.T) {
	r, events, work := newBridgeRunner(t,
		`{"findings":[{"finding_id":"f-llm-2","type":"latency_high","metric":"latency_ms","observation":"回退2","confidence":0.5}]}`)
	t.Setenv("RSI_FAKE_MODE", "garbage")
	goal, baseline, space := stageInputs()

	findings, err := r.analyze(context.Background(), &adapter.Context{WorkDir: work}, goal, baseline, space)
	if err != nil || len(findings) != 1 || findings[0].FindingID != "f-llm-2" {
		t.Fatalf("应回退成功，err=%v findings=%+v", err, findings)
	}
	assertEventContains(t, *events, "不是合法 JSON")
}

// TestAgentEmptyResultFallsBack 证明「JSON 合法但内容为空」也算没结论（不能拿空数组冒充「没有瓶颈」）。
func TestAgentEmptyResultFallsBack(t *testing.T) {
	r, events, work := newBridgeRunner(t,
		`{"findings":[{"finding_id":"f-llm-3","type":"latency_high","metric":"latency_ms","observation":"回退3","confidence":0.5}]}`)
	t.Setenv("RSI_FAKE_MODE", "empty")
	goal, baseline, space := stageInputs()

	findings, err := r.analyze(context.Background(), &adapter.Context{WorkDir: work}, goal, baseline, space)
	if err != nil || len(findings) != 1 || findings[0].FindingID != "f-llm-3" {
		t.Fatalf("空 findings 应回退，err=%v findings=%+v", err, findings)
	}
	assertEventContains(t, *events, "findings 为空")
}

// TestAgentFailureFallsBack 证明 agent 进程失败（非零退出）也会回退。
func TestAgentFailureFallsBack(t *testing.T) {
	r, events, work := newBridgeRunner(t,
		`{"findings":[{"finding_id":"f-llm-4","type":"latency_high","metric":"latency_ms","observation":"回退4","confidence":0.5}]}`)
	t.Setenv("RSI_FAKE_MODE", "fail")
	goal, baseline, space := stageInputs()

	findings, err := r.analyze(context.Background(), &adapter.Context{WorkDir: work}, goal, baseline, space)
	if err != nil || len(findings) != 1 || findings[0].FindingID != "f-llm-4" {
		t.Fatalf("agent 失败应回退，err=%v findings=%+v", err, findings)
	}
	assertEventContains(t, *events, "agent 执行失败")
}

// TestUnconfiguredAgentFallsBackWithVisibleReason 证明「没启用 agent」也会留下事件。
func TestUnconfiguredAgentFallsBackWithVisibleReason(t *testing.T) {
	work := t.TempDir()
	r := New(enabledGateway(), nil, benchmark.NewEngineWithRounds(1), benchmark.Workload{}, benchmark.RunSpec{})
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Stage+": "+e.Message) })

	// 未配置 agent 时直接返回错误即可（本用例只关心事件），不必真的有可用模型。
	_ = r.tryAgentStage(context.Background(), work, agentStage{Name: "analyst"}, &findingsResult{}, nil)
	r.emitAgentOutcome("analyst", "ANALYZING", "瓶颈分析", "analyst", errAgentNotConfigured)

	assertEventContains(t, events, "未启用 agent")
}

// TestAgentTaskPromptDoesNotPrescribe 守住「不许预设该查什么」。
//
// 用户明确否掉了「平台主动喂 CPU 核数/内存」这种做法：需要什么信息该由 agent 自己判断。
// 所以任务文本只能交代「能做什么」，不能列具体项。
func TestAgentTaskPromptDoesNotPrescribe(t *testing.T) {
	stage := agentStage{Name: "analyst", Role: analystRole, Shape: analystJSONShape, Context: "基线：x=1"}
	prompt := stage.prompt("/tmp/prog")

	// 必须有的三件事：工作目录、输出路径、schema。
	for _, want := range []string{"/tmp/prog", filepath.ToSlash(filepath.Join(agentOutDir, "analyst.json")), analystJSONShape} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("任务文本缺少 %q：\n%s", want, prompt)
		}
	}
	// 必须把取证主动权交出去。
	if !strings.Contains(prompt, "由你自己判断") || !strings.Contains(prompt, "平台不限定你能查什么") {
		t.Fatalf("任务文本必须明确「查什么由 agent 判断」：\n%s", prompt)
	}
	if !strings.Contains(prompt, "_error") {
		t.Fatalf("任务文本必须说明无法完成时写 _error：\n%s", prompt)
	}
	// 不许列举具体要查的信息项（那就是平台在预设信息需求）。
	for _, banned := range []string{"CPU 核数", "lscpu", "free -m", "内存上限", "IO 情况", "cgroup"} {
		if strings.Contains(prompt, banned) {
			t.Fatalf("任务文本列举了具体信息项 %q，等于平台预设信息需求：\n%s", banned, prompt)
		}
	}
}

// assertEventContains 断言事件流里有一条包含指定片段的记录。
func assertEventContains(t *testing.T, events []string, want string) {
	t.Helper()
	for _, e := range events {
		if strings.Contains(e, want) {
			return
		}
	}
	t.Fatalf("事件流里没有包含 %q 的记录，实际：\n%s", want, strings.Join(events, "\n"))
}

// ---- TDD 防篡改（编码环节的安全底线） ----

// TestIsTestPathRecognizesConventions 覆盖测试文件识别规则。
//
// 识别规则本身与具体程序无关（只看目录/命名约定），这是「不按参数名特判」的边界：
// 需要判断「这是不是测试文件」时，只能靠通用约定，不能靠某个程序的私有知识。
func TestIsTestPathRecognizesConventions(t *testing.T) {
	cases := map[string]bool{
		"test/foo.test.js":         true,
		"tests/main_test.go":       true,
		"__tests__/a.js":           true,
		"spec/a_spec.rb":           true,
		"src/foo_test.go":          true,
		"test_worker.py":           true,
		"WorkerTests.cs":           true,
		"MainTest.java":            true,
		"index.js":                 false,
		"src/worker.js":            false,
		"package.json":             false,
		"docs/testing-guide.md":    false, // 名字里有 testing 但不在测试目录、也不是测试文件
		"testdata/sample.json":     true,  // fixture 属于测试资产
		"node_modules/x/a.test.js": true,  // 会被遍历跳过，但规则判定本身仍是测试文件
	}
	for path, want := range cases {
		if got := isTestPath(path); got != want {
			t.Errorf("isTestPath(%q) = %v，期望 %v", path, got, want)
		}
	}
}

// TestChangedTestFilesReportsAllThreeKinds 覆盖「修改 / 删除 / 新增」三种改动。
func TestChangedTestFilesReportsAllThreeKinds(t *testing.T) {
	before := map[string]string{"a_test.go": "h1", "b_test.go": "h2", "c_test.go": "h3"}
	after := map[string]string{"a_test.go": "h1", "b_test.go": "CHANGED", "d_test.go": "h4"}
	got := changedTestFiles(before, after)
	joined := strings.Join(got, " | ")
	for _, want := range []string{"b_test.go（内容被修改）", "c_test.go（被删除）", "d_test.go（新增）"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("变更报告缺少 %q，实际 %s", want, joined)
		}
	}
	if strings.Contains(joined, "a_test.go") {
		t.Fatalf("未改动的文件不该出现在报告里：%s", joined)
	}
}

// TestTDDGuardDetectsAndPasses 覆盖 guard 的两种结果（改了 / 没改）。
func TestTDDGuardDetectsAndPasses(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "test"), 0o755); err != nil {
		t.Fatal(err)
	}
	testFile := filepath.Join(root, "test", "sum.test.js")
	if err := os.WriteFile(testFile, []byte("assert(1===1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(root, "index.js")
	if err := os.WriteFile(srcFile, []byte("var a=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	g := newTDDGuard(root)
	if g.tracked() != 1 {
		t.Fatalf("应跟踪 1 个测试文件，实际 %d", g.tracked())
	}
	// 只改源码 → 通过。
	if err := os.WriteFile(srcFile, []byte("var a=2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed := g.verify(); len(changed) != 0 {
		t.Fatalf("只改源码不应报篡改，实际 %v", changed)
	}
	// 改测试 → 必须被发现。
	if err := os.WriteFile(testFile, []byte("assert(true)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed := g.verify()
	if len(changed) != 1 || !strings.Contains(changed[0], "sum.test.js") {
		t.Fatalf("应发现测试文件被改，实际 %v", changed)
	}
}

// TestTDDGuardEmptyProjectIsNoop 验证没有测试文件的项目不会误报。
func TestTDDGuardEmptyProjectIsNoop(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := newTDDGuard(root)
	if g.tracked() != 0 {
		t.Fatalf("无测试文件时应跟踪 0 个，实际 %d", g.tracked())
	}
}

// tamperProject 构造一个「仓库根 + examples/js-demo + 一个测试文件」的工程。
func tamperProject(t *testing.T) (repo, testFile string) {
	t.Helper()
	repo = jsDemoProject(t)
	testFile = filepath.Join(repo, "examples", "js-demo", "test", "sum.test.js")
	if err := os.MkdirAll(filepath.Dir(testFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testFile, []byte("// 固定用例：sumLoop 必须等于解析解\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo, testFile
}

// sourceRunnerWithAgent 构造一个「走 agent 改码」的源码优化 Runner。
//
// 桩适配器必须声明 root=examples/js-demo：本次要验证的仓库结构是「仓库根下多一层」，
// 不声明 root 的话 worktree 会从仓库根去找 index.js（那正是 S2 修掉的线上 bug）。
func sourceRunnerWithAgent(t *testing.T, repo string) (*Runner, *sourceE2EAdapter, *[]string) {
	t.Helper()
	r, ad, _ := newSourceE2E(t)
	ad.root = "examples/js-demo"
	_ = repo
	r.SetCodingAgent(fakeCodingAgent(t))
	r.SetServeRunner(nil)
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Stage+": "+e.Message) })
	return r, ad, &events
}

// TestRunSourceOptimizationRejectsTamperedTests 是防篡改的核心回归：
// agent 改了测试文件 → 候选被拒，且事件里写清是哪几个文件。
func TestRunSourceOptimizationRejectsTamperedTests(t *testing.T) {
	requireNodeBinary(t)
	repo, _ := tamperProject(t)
	r, ad, events := sourceRunnerWithAgent(t, repo)

	// 相对 worktree 根的路径：假 claude 的 cwd 就是 worktree（与真实 agent 一致）。
	t.Setenv("RSI_FAKE_MODE", "patch")
	t.Setenv("RSI_FAKE_TOUCH", "test/sum.test.js")

	actx := jsDemoContext(repo)
	actx.TaskID = "task-tamper"
	actx.Configuration = map[string]interface{}{"workers": 2, "size": 20000, "rounds": 1, "mode_flag": "--mode"}

	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate
	err := r.RunSourceOptimization(context.Background(),
		&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 1},
		map[string]float64{"latency_ms": 120}, nil, map[string]interface{}{},
		actx, cm, &evals, benchmark.EvalModeOnce)

	if err == nil {
		t.Fatalf("agent 改了测试文件，候选必须被拒（否则「通过」是假证据）")
	}
	if !strings.Contains(err.Error(), "测试用例文件") {
		t.Fatalf("拒绝原因应点明篡改测试，实际: %v", err)
	}
	if len(evals) != 0 {
		t.Fatalf("被拒的候选不应进入评价，实际 %d 个", len(evals))
	}
	// 必须在构建之前就拒掉（不浪费一次编译/压测）。
	if ad.buildCalls != 0 {
		t.Fatalf("篡改检查应在构建之前，实际已经构建了 %d 次", ad.buildCalls)
	}
	assertEventContains(t, *events, "拒绝该源码候选")
}

// TestRunSourceOptimizationAcceptsUntamperedAgentPatch 是上一个用例的正向对照：
// agent 没碰测试文件时，候选必须正常进入构建/正确性/评测（防篡改不能误杀）。
func TestRunSourceOptimizationAcceptsUntamperedAgentPatch(t *testing.T) {
	requireNodeBinary(t)
	repo, _ := tamperProject(t)
	r, ad, events := sourceRunnerWithAgent(t, repo)

	t.Setenv("RSI_FAKE_MODE", "patch") // 只改源码，不碰测试
	t.Setenv("RSI_FAKE_TOUCH", "index.js")

	actx := jsDemoContext(repo)
	actx.TaskID = "task-clean"
	actx.Configuration = map[string]interface{}{"workers": 2, "size": 20000, "rounds": 1, "mode_flag": "--mode"}

	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate
	err := r.RunSourceOptimization(context.Background(),
		&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 1},
		map[string]float64{"latency_ms": 120}, nil, map[string]interface{}{},
		actx, cm, &evals, benchmark.EvalModeOnce)

	if err != nil {
		t.Fatalf("未篡改时应正常产出候选，实际错误: %v\n事件:\n%s", err, strings.Join(*events, "\n"))
	}
	if len(evals) != 1 {
		t.Fatalf("应产出 1 个候选，实际 %d", len(evals))
	}
	if ad.buildCalls == 0 || ad.testCalls == 0 {
		t.Fatalf("未篡改时必须继续走平台复验（build/test），实际 build=%d test=%d", ad.buildCalls, ad.testCalls)
	}
	assertEventContains(t, *events, "防篡改校验通过")
}

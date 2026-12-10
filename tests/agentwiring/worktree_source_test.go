package agentwiring

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/jsadapter"
	"rsi-platform/internal/agent"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
	"rsi-platform/tests/admissioninput"
)

// 本文件是「多目录工程（BuildSpec.SourceDir 非空）」下创建 worktree 的真机回归用例。
//
// # 它复现的真实事故
//
// 任务 task_202d81d648bb2fdf98447ffa399bc432 的真实报错：
//
//	[optimizer] 源码优化跳过: 创建 worktree 失败: 源文件不存在: <repo>/index.js
//
// 成因：适配器的 ParseSource 返回的 file 是**相对它自己的工程根**表达的
// （js-demo 的工程根是 <repo>/examples/js-demo，file = "index.js"），
// 而旧实现固定用 actx.WorkDir（= <repo>）当基目录去拼。
//
// # 为什么以前所有测试都没抓到
//
// 其余 demo 的 SourceDir 为空，ContractWorkDir 恰好退回 WorkDir，两个口径重合。
// 所以这里的用例必须在**真正有 SourceDir** 的目录结构上跑 —— 这正是本文件的全部意义：
// 用 examples/js-demo 的目录形态（repo/examples/js-demo/index.js），而不是平铺的临时工程。

// jsDemoProject 在临时目录里构造与 examples/js-demo 同构的工程：
// 仓库根下多一层 examples/js-demo，BuildSpec.SourceDir 指向它。
func jsDemoProject(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	projDir := filepath.Join(repo, "examples", "js-demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("创建示例目录失败: %v", err)
	}
	files := map[string]string{
		"package.json": `{"name":"js-demo-copy","version":"1.0.0","main":"index.js"}`,
		"index.js": `'use strict';
function sumLoop(n) {
  let total = 0;
  for (let i = 0; i < n; i += 1) { total += i % 7; }
  return total;
}
console.log(JSON.stringify({
  status: 'ok', latency_ms: 1, cpu_seconds: 0, throughput: 1,
  memory_bytes: 1, checksum: 'c' + sumLoop(200000), correctness: true,
}));
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(projDir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("写入 %s 失败: %v", name, err)
		}
	}
	return repo
}

// requireNodeBinary 与 jsadapter 的 requireNode 同义：没有 node 就跳过真机用例。
func requireNodeBinary(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("未安装 Node.js，跳过 JS 真机用例")
	}
}

// jsDemoContext 返回与生产一致的上下文：WorkDir=仓库根，Build.SourceDir=examples/js-demo。
func jsDemoContext(repo string) *adapter.Context {
	return &adapter.Context{
		ProgramID: "js-demo-copy",
		WorkDir:   repo,
		Build:     &adapter.BuildSpec{SourceDir: filepath.Join("examples", "js-demo")},
	}
}

// TestCreateSourceWorktreeWithSourceDir 是核心回归用例：
// 有 SourceDir 的工程必须能把 worktree 建出来，且副本上下文指向副本根。
func TestCreateSourceWorktreeWithSourceDir(t *testing.T) {
	requireNodeBinary(t)
	repo := jsDemoProject(t)
	actx := jsDemoContext(repo)
	a := jsadapter.New()

	parse, err := a.ParseSource(actx)
	if err != nil || parse.Status != adapter.StatusSuccess {
		t.Fatalf("ParseSource 失败: %v %+v", err, parse)
	}
	file, _ := parse.Data["file"].(string)
	rootRel, _ := parse.Data["root"].(string)
	if file != "index.js" {
		t.Fatalf("file 应为 index.js（相对工程根），实际 %q", file)
	}
	if rootRel != "examples/js-demo" {
		t.Fatalf("适配器必须声明工程根 examples/js-demo，实际 %q（缺了它 agent 只能猜基目录）", rootRel)
	}

	r := &agent.Runner{}
	root, cleanup, wtCtx, werr := r.CreateSourceWorktree(actx, parse.Data, file, nil)
	if werr != nil {
		t.Fatalf("创建 worktree 失败（这就是线上事故的直接症状）: %v", werr)
	}
	defer cleanup()
	t.Logf("worktree: %s", root)

	// 1. 副本必须包含目标源码与工程清单。
	for _, name := range []string{"index.js", "package.json"} {
		if _, serr := os.Stat(filepath.Join(root, name)); serr != nil {
			t.Fatalf("worktree 缺少 %s: %v", name, serr)
		}
	}
	// 2. 副本上下文必须能被适配器正确解释：ContractWorkDir 指向副本根（不是副本根的下一层）。
	if got := adapter.ContractWorkDir(&wtCtx); got != root {
		t.Fatalf("副本上下文的工程根应为 %s，实际 %s（SourceDir 没被清空会让它多拼一层）", root, got)
	}
	// 3. 原上下文不得被污染（Build 是深拷贝，否则影子副本会改坏真实任务）。
	if actx.Build.SourceDir != filepath.Join("examples", "js-demo") {
		t.Fatalf("原上下文的 SourceDir 被改坏了: %q", actx.Build.SourceDir)
	}

	// 4. 真机跑一遍适配器的构建与正确性验证（不是只造个目录就算通过）。
	build, berr := a.Build(&wtCtx)
	if berr != nil || build == nil || build.Status != adapter.StatusSuccess {
		t.Fatalf("副本上 Build 失败: err=%v res=%+v", berr, build)
	}
	checks, cerr := a.RunTests(&wtCtx)
	if cerr != nil || checks == nil || checks.Status != adapter.StatusSuccess {
		t.Fatalf("副本上 RunTests 失败: err=%v res=%+v", cerr, checks)
	}

	// 5. 证据采集也要能在副本上跑（它同样依赖 ContractWorkDir）。
	ev, cev := a.CollectEvidence(&wtCtx)
	if cev != nil || ev == nil || ev.Status != adapter.StatusSuccess {
		t.Fatalf("副本上 CollectEvidence 失败: err=%v res=%+v", cev, ev)
	}
	if diag, _ := ev.Data["diagnostics_path"].(string); !strings.HasPrefix(diag, root) {
		t.Fatalf("诊断文件应落在副本内，实际 %s", diag)
	}

	// 6. 清理必须彻底（不留临时目录）。
	cleanup()
	if _, serr := os.Stat(root); !os.IsNotExist(serr) {
		t.Fatalf("cleanup 后 worktree 仍存在: %v", serr)
	}
}

// TestSourceProjectRootResolution 覆盖 sourceProjectRoot 的解析规则与越界防护。
func TestSourceProjectRootResolution(t *testing.T) {
	repo := jsDemoProject(t)
	actx := jsDemoContext(repo)

	cases := []struct {
		name     string
		data     map[string]interface{}
		wantRel  string // 空表示期望 base == WorkDir
		wantFlat bool
		wantErr  bool
	}{
		{name: "适配器声明工程根", data: map[string]interface{}{"root": "examples/js-demo"}, wantRel: "examples/js-demo", wantFlat: true},
		{name: "未声明工程根（历史行为）", data: map[string]interface{}{}, wantFlat: false},
		{name: "声明为点", data: map[string]interface{}{"root": "."}, wantFlat: false},
		{name: "绝对路径必须拒绝", data: map[string]interface{}{"root": "/etc"}, wantErr: true},
		{name: "向上越界必须拒绝", data: map[string]interface{}{"root": "../outside"}, wantErr: true},
		{name: "目录不存在必须报错", data: map[string]interface{}{"root": "examples/nope"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, flat, err := agent.SourceProjectRoot(actx, tc.data)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("应报错，实际 base=%s flat=%v", base, flat)
				}
				return
			}
			if err != nil {
				t.Fatalf("不应报错: %v", err)
			}
			if flat != tc.wantFlat {
				t.Fatalf("flat=%v，期望 %v", flat, tc.wantFlat)
			}
			if tc.wantRel == "" {
				if base != repo {
					t.Fatalf("base 应为 WorkDir %s，实际 %s", repo, base)
				}
				return
			}
			want := filepath.Join(repo, filepath.FromSlash(tc.wantRel))
			if base != want {
				t.Fatalf("base=%s，期望 %s", base, want)
			}
		})
	}
}

// TestSourceProjectRootRejectsEmptyWorkDir 证明 work_dir 缺失时给出可读错误，
// 而不是静默把相对路径解析到进程当前目录（那会把文件复制到工程之外）。
func TestSourceProjectRootRejectsEmptyWorkDir(t *testing.T) {
	if _, _, err := agent.SourceProjectRoot(&adapter.Context{}, nil); err == nil {
		t.Fatalf("work_dir 为空时应报错")
	}
	if _, _, err := agent.SourceProjectRoot(nil, nil); err == nil {
		t.Fatalf("actx 为 nil 时应报错")
	}
}

// TestRunSourceOptimizationOnSourceDirProject 是「有 SourceDir 的工程」上
// 源码优化整阶段的真机用例：worktree → 证据 → Patch → 构建 → 正确性 → 评价，全链路。
//
// 与 TestCreateSourceWorktreeWithSourceDir 的分工：那个用例只看「worktree 能否建出来」，
// 本用例看「建出来之后整段源码优化能否跑完」—— 前者防目录口径错位，后者防后续环节
// 在副本上跑不通（例如副本上下文仍指向原始的 SourceDir）。
func TestRunSourceOptimizationOnSourceDirProject(t *testing.T) {
	requireNodeBinary(t)
	repo := jsDemoProject(t)
	actx := jsDemoContext(repo)
	actx.TaskID = "task-sourcedir-e2e"
	actx.Configuration = map[string]interface{}{
		"workers": 2, "size": 20000, "rounds": 1, "mode_flag": "--mode",
	}

	// 模型桩：把 sumLoop 原样写回（语义等价的 no-op Patch），只验证链路通不通。
	stub := patchStubWith(t, "sumLoop", `function sumLoop(n) {
  let total = 0;
  for (let i = 0; i < n; i += 1) { total += i % 7; }
  return total;
}`)
	t.Cleanup(stub.Close)
	resolver := llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: stub.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})

	r := agent.New(resolver, jsadapter.New(), benchmark.NewEngineWithRounds(1), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-sourcedir-e2e", ProgramID: "js-demo-copy"}, admissioninput.SourceContract())
	r.SetTaskID("task-sourcedir-e2e")

	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Stage+": "+e.Message) })

	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate
	err := r.RunSourceOptimization(context.Background(),
		&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 1},
		map[string]float64{"latency_ms": 130, "cpu_seconds": 0.5}, nil, nil,
		actx, cm, &evals, benchmark.EvalModeOnce)
	if err != nil {
		t.Fatalf("源码优化失败: %v\n事件:\n%s", err, strings.Join(events, "\n"))
	}
	if len(evals) != 1 {
		t.Fatalf("应产出 1 个源码候选，实际 %d\n事件:\n%s", len(evals), strings.Join(events, "\n"))
	}
	// 事件里不应再出现线上那句「源文件不存在」。
	for _, line := range events {
		if strings.Contains(line, "源文件不存在") {
			t.Fatalf("事件里仍出现源文件定位失败: %s", line)
		}
	}
	// 证据必须落在 worktree 副本里（agent 的 cwd 就是副本根）。
	gotEvidence := false
	for _, line := range events {
		if strings.Contains(line, "运行时性能证据已落盘") && strings.Contains(line, ".rsi/evidence/diagnostics.md") {
			gotEvidence = true
		}
	}
	if !gotEvidence {
		t.Fatalf("源码优化阶段应采集运行时证据，事件：\n%s", strings.Join(events, "\n"))
	}
}

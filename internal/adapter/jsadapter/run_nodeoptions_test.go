package jsadapter

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件守住「NODE_OPTIONS 只放 Node 白名单内的 flag」这条不变量。
//
// # 为什么必须有真机用例，而不是只断言字符串
//
// 白名单是 **Node 实现**决定的，不是我们能声明的：它随版本变化，而且违反白名单的后果
// 不是「忽略该 flag」而是「进程直接 exit 9」。所以正确性只能靠在真 node 上跑一遍来证明。
// 字符串断言只能证明「我们没拼进去」，证明不了「拼进去的那些真的被接受」。
//
// 真实事故：候选配了 gc_interval / optimize_for_size，node 拒绝启动，
// Benchmark 拿不到任何指标，候选被静默判成 INVALID（无指标），每轮白扔 1/3 预算。

// allV8Settings 返回「所有 V8 参数都打开」的配置，用于覆盖整张 flag 表。
func allV8Settings() v8Settings {
	return v8Settings{
		OldSpaceMB: 64, OldSpaceSet: true,
		SemiSpaceMB: 2, SemiSpaceSet: true,
		GCInterval: 1000, GCIntervalSet: true,
		OptimizeForSize: true,
		Jitless:         true,
		ExposeGC:        true,
	}
}

// runNodeWithNodeOptions 在指定 NODE_OPTIONS 下运行 `node -e <script>`，返回合并输出与退出码。
func runNodeWithNodeOptions(t *testing.T, nodeOptions, script string) (string, int) {
	t.Helper()
	cmd := exec.Command(nodeBin(), "-e", script)
	// 覆盖而不是追加：调用方环境里可能已有 NODE_OPTIONS（例如 IDE/agent 注入的 shim），
	// 混进来会让本用例测到的不是「我们指定的那个 flag」。
	cmd.Env = append(envWithoutNodeOptions(), "NODE_OPTIONS="+nodeOptions)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("执行 node 失败: %v", err)
	}
	return string(out), code
}

// envWithoutNodeOptions 返回剔除 NODE_OPTIONS 后的环境变量。
func envWithoutNodeOptions() []string {
	origin := os.Environ()
	out := make([]string, 0, len(origin))
	for _, kv := range origin {
		if strings.HasPrefix(kv, "NODE_OPTIONS=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// TestNodeOptionsWhitelistMatchesRealNode 逐个 flag 向真 node 求证白名单。
//
// 这是本文件的核心用例：它把 `v8Flag.Inherit` 这张表钉在 Node 的真实行为上。
// 将来 Node 改动白名单（允许了 gc-interval，或禁了某个现在允许的），这条用例会红，
// 提醒我们同步改表 —— 而不是等线上候选批量变成「无指标 INVALID」。
func TestNodeOptionsWhitelistMatchesRealNode(t *testing.T) {
	requireNode(t)
	for _, f := range allV8Settings().v8Flags() {
		t.Run(f.Name, func(t *testing.T) {
			out, code := runNodeWithNodeOptions(t, f.String(), "0")
			allowed := code == 0
			if allowed != f.Inherit {
				t.Fatalf("白名单声明与 node 实际行为不一致：flag=%s 声明 Inherit=%v，实际 exit=%d，输出：%s",
					f.String(), f.Inherit, code, strings.TrimSpace(out))
			}
			if !allowed && !strings.Contains(out, "is not allowed in NODE_OPTIONS") {
				t.Fatalf("被拒的 flag 应给出 NODE_OPTIONS 相关报错，实际：%s", strings.TrimSpace(out))
			}
		})
	}
}

// TestNodeOptionsContainsOnlyInheritableFlags 断言拼给 NODE_OPTIONS 的串只含白名单项，
// 同时断言命令行 flags() 仍然**一个都不少**（漏了会让参数静默失效）。
func TestNodeOptionsContainsOnlyInheritableFlags(t *testing.T) {
	s := allV8Settings()

	opts := s.nodeOptions()
	for _, banned := range []string{"--gc-interval", "--optimize-for-size"} {
		if strings.Contains(opts, banned) {
			t.Fatalf("NODE_OPTIONS 不得包含 %s（node 会拒绝启动），实际 %q", banned, opts)
		}
	}
	for _, want := range []string{"--max-old-space-size=64", "--max-semi-space-size=2", "--jitless", "--expose-gc"} {
		if !strings.Contains(opts, want) {
			t.Fatalf("NODE_OPTIONS 应保留白名单 flag %s，实际 %q", want, opts)
		}
	}

	// 命令行必须仍是全部 6 个：少一个就等于该参数被静默丢弃。
	all := s.flags()
	if len(all) != 6 {
		t.Fatalf("flags() 应返回全部 6 个参数，实际 %d 个: %v", len(all), all)
	}
	for _, want := range []string{"--gc-interval=1000", "--optimize-for-size"} {
		if !containsStr(all, want) {
			t.Fatalf("flags() 必须包含 %s（命令行无白名单限制，丢了参数会静默失效），实际 %v", want, all)
		}
	}

	// 空配置不得产出任何 flag（否则会给所有普通工程注入无意义的环境变量）。
	if got := (v8Settings{}).nodeOptions(); got != "" {
		t.Fatalf("未配置 V8 参数时 NODE_OPTIONS 应为空，实际 %q", got)
	}
}

// TestNodeOptionsCombinationStartsNode 验证「白名单 flag 全组合」也能启动。
//
// 单个 flag 合法性不代表组合合法（例如 jitless 与某些 flag 冲突会互相禁用并打 warning）。
// 组合起来仍能 exit 0，才说明真实命令不会因为 NODE_OPTIONS 而失败。
func TestNodeOptionsCombinationStartsNode(t *testing.T) {
	requireNode(t)
	opts := allV8Settings().nodeOptions()
	out, code := runNodeWithNodeOptions(t, opts, "process.stdout.write('started')")
	if code != 0 {
		t.Fatalf("白名单 flag 组合应能启动 node，实际 exit=%d，NODE_OPTIONS=%q，输出：%s", code, opts, out)
	}
	if !strings.Contains(out, "started") {
		t.Fatalf("node 未真正执行脚本，输出：%s", out)
	}
}

// TestRunSpecNeverPutsRejectedFlagInNodeOptions 验证「组装命令」这一层不会再把被拒 flag
// 拼进 NODE_OPTIONS —— 上一层改了、这一层忘了，事故照样复发。
func TestRunSpecNeverPutsRejectedFlagInNodeOptions(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"v8-demo","version":"1.0.0"}`,
		"index.js":     `console.log('{}')`,
	})
	ctx := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			"max_old_space_size": 64, "max_semi_space_size": 2,
			"gc_interval": 1000, "optimize_for_size": true,
			"jitless": false, "expose_gc": true,
		},
	}
	spec, err := New().newRunSpec(ctx, runModeBench)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}

	var nodeOptions string
	for _, kv := range spec.Env {
		if kv[0] == "NODE_OPTIONS" {
			nodeOptions = kv[1]
		}
	}
	for _, banned := range []string{"--gc-interval", "--optimize-for-size"} {
		if strings.Contains(nodeOptions, banned) {
			t.Fatalf("NODE_OPTIONS 不得含 %s，实际 %q（这会让 node exit 9）", banned, nodeOptions)
		}
	}
	// 命令行仍要带上它们（否则参数静默失效）。
	cmd := spec.command()
	for _, want := range []string{"--gc-interval=1000", "--optimize-for-size"} {
		if !strings.Contains(cmd, want) {
			t.Fatalf("命令行必须包含 %s，实际命令：%s", want, cmd)
		}
		// 而且必须在入口文件之前（Node 只认入口前的 flag）。
		if strings.Index(cmd, want) > strings.Index(cmd, "index.js") {
			t.Fatalf("%s 位于入口文件之后，Node 会忽略它：%s", want, cmd)
		}
	}
}

// TestBenchmarkWithRejectedFlagsStillRuns 是事故的直接回归：
// 用「曾导致 exit 9」的那两组配置真跑一次 Benchmark，必须拿到指标。
func TestBenchmarkWithRejectedFlagsStillRuns(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"v8-run","version":"1.0.0"}`,
		"index.js": `let total = 0;
for (let i = 0; i < 200000; i += 1) { total += i % 7; }
console.log(JSON.stringify({
  status: 'ok', latency_ms: 1, cpu_seconds: 0.01, throughput: 1000,
  memory_bytes: 1024, checksum: 'c' + total, correctness: true,
}));
`,
	})

	// 这两组就是线上被判 INVALID 的两个候选的 V8 参数部分。
	cases := map[string]map[string]interface{}{
		"gc_interval=1000 + optimize_for_size（原 cand-6bd）": {
			"max_old_space_size": 64, "max_semi_space_size": 1,
			"gc_interval": 1000, "optimize_for_size": true, "expose_gc": true, "jitless": false,
		},
		"optimize_for_size（原 cand-3cf）": {
			"max_old_space_size": 128, "max_semi_space_size": 2,
			"gc_interval": 0, "optimize_for_size": true, "expose_gc": true, "jitless": false,
		},
	}
	a := New()
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := &adapter.Context{WorkDir: dir, Configuration: cfg}
			check, cerr := a.ValidateCorrectness(ctx)
			if cerr != nil || check.Status != adapter.StatusSuccess {
				t.Fatalf("正确性校验失败（修前这里的报错是 `--xxx is not allowed in NODE_OPTIONS`）: err=%v res=%+v",
					cerr, check)
			}
			res, berr := a.Benchmark(ctx)
			if berr != nil || res.Status != adapter.StatusSuccess {
				t.Fatalf("Benchmark 失败: err=%v res=%+v", berr, res)
			}
			if len(res.Metrics) == 0 {
				t.Fatalf("Benchmark 必须产出指标（修前是「无指标 INVALID」），实际 %v", res.Data)
			}
			t.Logf("运行成功，指标=%v", res.Metrics)
		})
	}
}

// containsStr 判断字符串切片是否包含目标元素（本包内已有同名函数则复用，重复声明会编译报错）。
func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

// TestRealJSDemoRunsWithRejectedFlags 是在**真实示例程序**上的回归验收（默认跳过）。
//
// 合成固件能证明「flag 合法」，但证明不了「真实程序在真实参数下能跑完并产出指标」。
// 线上事故的现场就是 examples/js-demo，所以必须回到它身上验一次。
//
// 用法（先复制，避免测试往仓库里写文件）：
//
//	cp -R examples/js-demo /tmp/jsdemo && RSI_JS_DEMO_DIR=/tmp/jsdemo \
//	  go test ./internal/adapter/jsadapter/ -run TestRealJSDemoRunsWithRejectedFlags -v
func TestRealJSDemoRunsWithRejectedFlags(t *testing.T) {
	requireNode(t)
	dir := os.Getenv("RSI_JS_DEMO_DIR")
	if dir == "" {
		t.Skip("未设置 RSI_JS_DEMO_DIR，跳过真实示例程序的 NODE_OPTIONS 验收")
	}
	cases := map[string]map[string]interface{}{
		"gc_interval=1000 + optimize_for_size（原 cand-6bd）": {
			"workers": 1, "size": 100000, "rounds": 1, "mode_flag": "--mode",
			"max_old_space_size": 64, "max_semi_space_size": 1,
			"gc_interval": 1000, "optimize_for_size": true, "expose_gc": true, "jitless": false,
		},
		"gc_interval=0 + optimize_for_size（原 cand-3cf）": {
			"workers": 1, "size": 100000, "rounds": 1, "mode_flag": "--mode",
			"max_old_space_size": 128, "max_semi_space_size": 2,
			"gc_interval": 0, "optimize_for_size": true, "expose_gc": true, "jitless": false,
		},
	}
	a := New()
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := &adapter.Context{WorkDir: dir, Configuration: cfg}
			check, cerr := a.ValidateCorrectness(ctx)
			if cerr != nil || check.Status != adapter.StatusSuccess {
				t.Fatalf("正确性校验失败（修前是 exit 9 / not allowed in NODE_OPTIONS）: err=%v res=%+v", cerr, check)
			}
			outcome, oerr := a.execute(ctx, runModeBench)
			if oerr != nil {
				t.Fatalf("真实程序运行失败: %v", oerr)
			}
			if !outcome.Structured || !outcome.Result.passed() {
				t.Fatalf("真实程序应输出结构化结果且 correctness=true，实际：%s", outcome.Output)
			}
			metrics := metricsOf(outcome)
			if len(metrics) == 0 {
				t.Fatalf("必须产出指标（修前是「无指标 INVALID」）")
			}
			t.Logf("运行成功：correctness=%v metrics=%v", *outcome.Result.Correctness, metrics)

			// 再用生产同一条评价链路（benchmark.Engine，含前置/后置正确性 + 多轮统计）
			// 跑一次：候选评价真正走的是它，「单次 execute 成功」不足以代表候选能进打分。
			res, berr := benchmark.NewEngineWithRounds(3).
				RunBenchmark(a, ctx, benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-nodeoptions"})
			if berr != nil {
				t.Fatalf("RunBenchmark 执行失败: %v", berr)
			}
			if !res.Correctness.Passed {
				t.Fatalf("候选正确性应通过，实际原因：%s", res.Correctness.Reason)
			}
			if res.Rounds != 3 || len(res.Metrics) == 0 {
				t.Fatalf("应采到 3 轮指标（修前这里是「无指标 INVALID」），实际 rounds=%d metrics=%v",
					res.Rounds, res.Metrics)
			}
			t.Logf("候选可进打分：rounds=%d latency_ms=%.3f cpu_seconds=%.6f",
				res.Rounds, res.Metrics["latency_ms"].Mean, res.Metrics["cpu_seconds"].Mean)
		})
	}
}

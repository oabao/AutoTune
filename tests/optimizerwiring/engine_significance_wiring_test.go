package optimizerwiring

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件守住「基线采样分布真的被线程化到候选评价里」这条**接线**。
//
// 为什么必须端到端测：统计显著判定是双样本检验，缺了基线分布就只能判「样本不足」。
// 而「engine 忘了把 baselineStats 传给 EvaluateWithBaselineStats」这种接线缺陷
// **不会让任何东西崩**：报告照常产出、候选照常有分类，只是统统变成 PROMISING。
// 只测 evaluator（它自己传参）永远发现不了。所以这里跑完整的 Engine.Run，
// 用一个输出可变的假产物，断言「显著退化」能被真的判出来。
//
// 手法：临时目录里铺 rust 工程骨架 + 假产物脚本（无需 docker / 真实工具链）。
// 脚本按调用次数在三个值之间循环（制造真实的轮间抖动），并在检测到候选配置
// （Cargo.toml 里 opt-level = "z"）时把 cpu_seconds 翻倍 —— 一次教科书式的显著退化。

// newSignificanceFixture 铺一个 rust 工程骨架 + 输出随轮次抖动的假产物。
func newSignificanceFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	toml := `[package]
name = "rust-demo"
version = "1.0.0"
edition = "2021"

[[bin]]
name = "rust-demo"
path = "src/main.rs"

[profile.release]
opt-level = 3
lto = false
codegen-units = 16
panic = "unwind"
`
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatalf("创建 src 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte(toml), 0o644); err != nil {
		t.Fatalf("写入 Cargo.toml 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.rs"), []byte("fn main() {}\n"), 0o644); err != nil {
		t.Fatalf("写入 main.rs 失败: %v", err)
	}

	// 关键点：
	//   - 调用计数让同一配置下的多次采样**有抖动**（否则方差为 0，会走确定性分支，
	//     测不到统计路径）；
	//   - 候选配置（opt-level = "z"）下 cpu_seconds 翻倍 ⇒ 100% 退化，必然显著。
	script := `#!/bin/sh
d=$(dirname "$0")
n=0
if [ -f "$d/rsi-counter" ]; then n=$(cat "$d/rsi-counter"); fi
n=$((n+1))
printf '%s' "$n" > "$d/rsi-counter"
mode=base
if grep -q 'opt-level = "z"' Cargo.toml 2>/dev/null; then mode=cand; fi
case $((n % 3)) in
  0) b=0.0100; c=0.0200;;
  1) b=0.0102; c=0.0204;;
  *) b=0.0104; c=0.0208;;
esac
if [ "$mode" = cand ]; then cpu=$c; else cpu=$b; fi
printf '{"status":"ok","throughput":100,"latency_ms":1,"cpu_seconds":%s,"memory_bytes":1024,"checksum":"ok","correctness":true}\n' "$cpu"
`
	bin := filepath.Join(dir, "target", "release", "rust-demo")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatalf("创建 target/release 失败: %v", err)
	}
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("写入假产物失败: %v", err)
	}
	return dir
}

// TestEngineThreadsBaselineDistributionIntoEvaluation 是「接线守卫」本体。
//
// 破坏方式与预期红灯（已实测）：
//   - 把 engine.go 的 `EvaluateWithBaselineStats(run.result, baseline, baselineStats, goal)`
//     改回 `Evaluate(run.result, baseline, goal)` → 基线没有分布 ⇒ 判 PROMISING
//     （reason 里写明「样本量不足」）⇒ 本用例在「应判 REGRESSION」处红。
func TestEngineThreadsBaselineDistributionIntoEvaluation(t *testing.T) {
	dir := newSignificanceFixture(t)
	actx := &adapter.Context{
		ProgramID:     "rust-demo",
		WorkDir:       dir,
		Configuration: map[string]interface{}{"size": 1000, "workers": 2},
	}
	engine := optimizer.NewEngine(
		rustadapter.New(),
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: []map[string]interface{}{{"opt_level": "z"}}},
		benchmark.Workload{ID: "significance-wl"},
		benchmark.RunSpec{
			ExperimentID: "exp-sig", TaskID: "task-sig",
			ProgramID: "rust-demo", AdapterID: "rust-adapter",
		},
	)
	goal := &optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}
	report, err := engine.Run(goal, actx)
	if err != nil {
		t.Fatalf("Engine.Run 失败: %v", err)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("应产出 1 个候选评价，实际 %d", len(report.Candidates))
	}

	ev := report.Candidates[0].Evaluation
	if ev.Classification != optimizer.ClassRegression {
		t.Fatalf("cpu_seconds 从 ~0.0102 翻到 ~0.0204（相对退化 ~100%%、轮间有抖动）时必须判 REGRESSION，"+
			"实际 %s（reason=%q）。\n若分类是 PROMISING 且 reason 提到「样本量不足」，"+
			"说明 Engine 没有把基线采样分布传给 EvaluateWithBaselineStats —— "+
			"统计判定在真实路径上根本没生效", ev.Classification, ev.Reason)
	}
	// 必须走的是**统计路径**而不是「零方差回退」：reason 里要出现两种方法的结论。
	for _, want := range []string{"Bootstrap", "Welch", "退化"} {
		if !strings.Contains(ev.Reason, want) {
			t.Errorf("REGRESSION 的 reason 应含 %q（说明判定来自统计检验）：%s", want, ev.Reason)
		}
	}
	if strings.Contains(ev.Reason, "样本方差均为 0") {
		t.Errorf("两侧都有轮间抖动，不该走零方差回退：%s", ev.Reason)
	}
}

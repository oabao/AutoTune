package agent

import (
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/meta"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
)

func TestOptimizerPrompt_UsesActiveStrategy(t *testing.T) {
	// 无策略注册表 → 默认 prompt。
	r := &Runner{}
	if r.optimizerPrompt() != optimizerSystem {
		t.Fatalf("无策略时应返回默认 optimizerSystem")
	}

	// 有 ACTIVE prompt 策略 → 回灌该 prompt。
	reg := meta.NewRegistry()
	s := &meta.Strategy{ID: string(meta.StrategyPrompt), Type: meta.StrategyPrompt,
		Config: map[string]interface{}{"prompt": "自定义 Optimizer prompt"}, Status: meta.StrategyCandidate}
	_ = reg.Register(s)
	_ = reg.Promote(string(meta.StrategyPrompt), s.Version)

	r2 := &Runner{strategies: reg}
	if got := r2.optimizerPrompt(); got != "自定义 Optimizer prompt" {
		t.Fatalf("ACTIVE 策略应回灌，got %q", got)
	}
}

func TestOptimizerPrompt_IgnoresCandidate(t *testing.T) {
	// CANDIDATE（未晋级）不应回灌。
	reg := meta.NewRegistry()
	s := &meta.Strategy{ID: string(meta.StrategyPrompt), Type: meta.StrategyPrompt,
		Config: map[string]interface{}{"prompt": "候选 prompt"}, Status: meta.StrategyCandidate}
	_ = reg.Register(s)

	r := &Runner{strategies: reg}
	if got := r.optimizerPrompt(); got != optimizerSystem {
		t.Fatalf("CANDIDATE 策略不应回灌，got %q", got)
	}
}

func TestNormalizeConfig_ClampsAndDefaults(t *testing.T) {
	space := &optimizer.SearchSpace{Parameters: []optimizer.Parameter{
		{Name: "workers", Type: "integer", Min: 1, Max: 64, Default: 4, DomainKnown: true},
		{Name: "ratio", Type: "float", Min: 0.0, Max: 1.0, Default: 0.5, DomainKnown: true},
		{Name: "verbose", Type: "boolean", Default: false},
		{Name: "mode", Type: "enum", Enum: []string{"fast", "safe"}, Default: "fast"},
	}}

	raw := map[string]interface{}{
		"workers": 999.0,   // 越界 → 钳到 64
		"ratio":   5.0,     // 越界 → 钳到 1.0
		"verbose": "true",  // 字符串布尔 → true
		"mode":    "bogus", // 非法枚举 → 回退第一个 fast
		"unknown": "x",     // 未知参数 → 丢弃
	}

	got := normalizeConfig(raw, space)
	if got["workers"] != 64 {
		t.Fatalf("workers 应钳到 64，got %v", got["workers"])
	}
	if got["ratio"] != 1.0 {
		t.Fatalf("ratio 应钳到 1.0，got %v", got["ratio"])
	}
	if got["verbose"] != true {
		t.Fatalf("verbose 应为 true，got %v", got["verbose"])
	}
	if got["mode"] != "fast" {
		t.Fatalf("mode 应回退 fast，got %v", got["mode"])
	}
	if _, exists := got["unknown"]; exists {
		t.Fatal("未知参数应被丢弃")
	}
}

func TestNormalizeConfig_MissingKeepsUnset(t *testing.T) {
	// 只保留候选明确要改的参数，未提到的参数不补默认值（保持系统当前值）。
	space := &optimizer.SearchSpace{Parameters: []optimizer.Parameter{
		{Name: "workers", Type: "integer", Min: 1, Max: 64, Default: 8, DomainKnown: true},
		{Name: "buffer", Type: "integer", Min: 0, Max: 1024, Default: 0, DomainKnown: true},
	}}
	got := normalizeConfig(map[string]interface{}{"workers": 16.0}, space)
	if len(got) != 1 {
		t.Fatalf("应只保留明确提到的参数，got %v", got)
	}
	if got["workers"] != 16 {
		t.Fatalf("workers 应为 16，got %v", got["workers"])
	}
	if _, exists := got["buffer"]; exists {
		t.Fatal("未提到的 buffer 不应被补默认值")
	}
}

func TestToBool(t *testing.T) {
	cases := []struct {
		in   interface{}
		want bool
	}{
		{true, true},
		{false, false},
		{"true", true},
		{"1", true},
		{"false", false},
		{0.0, false},
		{1.0, true},
		{"yes", false},
	}
	for _, c := range cases {
		if got := toBool(c.in); got != c.want {
			t.Fatalf("toBool(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestCoerceIntegerClamps(t *testing.T) {
	p := optimizer.Parameter{Name: "n", Type: "integer", Min: 1, Max: 10, Default: 5, DomainKnown: true}
	if got := coerceParam(100.0, p); got != 10 {
		t.Fatalf("coerce 应钳到 10，got %v", got)
	}
	if got := coerceParam(-5.0, p); got != 1 {
		t.Fatalf("coerce 应钳到 1，got %v", got)
	}
	if got := coerceParam(3.7, p); got != 3 {
		t.Fatalf("coerce 整数应截断到 3，got %v", got)
	}
}

func TestPlanStages_CoversCoreAgents(t *testing.T) {
	stages := planStages(&optimizer.Goal{Minimize: []string{"cpu_seconds"}})
	if len(stages) == 0 {
		t.Fatal("计划阶段不能为空")
	}
	agents := map[string]bool{}
	for _, s := range stages {
		agents[s.Agent] = true
	}
	// D02 §5.2 核心角色：analyst / hypothesis / optimizer / evaluator。
	for _, want := range []string{"analyst", "hypothesis", "optimizer", "evaluator"} {
		if !agents[want] {
			t.Fatalf("计划缺少角色 %s", want)
		}
	}
}

func newStrategyRegistry(typ meta.StrategyType, cfg map[string]interface{}) *meta.Registry {
	reg := meta.NewRegistry()
	s := &meta.Strategy{ID: string(typ), Type: typ, Config: cfg, Status: meta.StrategyCandidate}
	_ = reg.Register(s)
	_ = reg.Promote(string(typ), s.Version)
	return reg
}

func TestSearchAlgorithm_ActiveStrategy(t *testing.T) {
	if (&Runner{}).searchAlgorithm() != "" {
		t.Fatal("无策略应返回空")
	}
	r := &Runner{strategies: newStrategyRegistry(meta.StrategySearchAlgorithm, map[string]interface{}{"algorithm": "random"})}
	if r.searchAlgorithm() != "random" {
		t.Fatalf("ACTIVE search_algorithm 应返回 random，got %q", r.searchAlgorithm())
	}
}

func TestExploreRatio_ActiveStrategy(t *testing.T) {
	if (&Runner{}).exploreRatio() != 0 {
		t.Fatal("无策略应返回 0")
	}
	r := &Runner{strategies: newStrategyRegistry(meta.StrategyBudgetAllocation, map[string]interface{}{"explore_ratio": 0.3})}
	if r.exploreRatio() != 0.3 {
		t.Fatalf("ACTIVE budget_allocation 应返回 0.3，got %v", r.exploreRatio())
	}
}

func TestRankingMetric_ActiveStrategy(t *testing.T) {
	if (&Runner{}).rankingMetric() != "" {
		t.Fatal("无策略应返回空")
	}
	r := &Runner{strategies: newStrategyRegistry(meta.StrategyCandidateRanking, map[string]interface{}{"metric": "cpu_seconds"})}
	if r.rankingMetric() != "cpu_seconds" {
		t.Fatalf("ACTIVE candidate_ranking 应返回 cpu_seconds，got %q", r.rankingMetric())
	}
}

func TestRuleFallback_RespectsSearchAlgorithm(t *testing.T) {
	space := &optimizer.SearchSpace{Parameters: []optimizer.Parameter{
		{Name: "workers", Type: "integer", Min: 1, Max: 8, Default: 4, DomainKnown: true},
	}}

	// 默认网格采样应产生确定性的网格点（首点 = 下界）。
	grid := (&Runner{}).ruleFallback(space, 2)
	if len(grid) != 2 {
		t.Fatalf("网格采样应返回 2 个候选，got %d", len(grid))
	}
	if v, _ := grid[0]["workers"].(int); v != 1 {
		t.Fatalf("网格首点应为下界 1，got %v", grid[0]["workers"])
	}

	// ACTIVE random 策略不应 panic 且返回 n 个候选。
	random := (&Runner{strategies: newStrategyRegistry(meta.StrategySearchAlgorithm, map[string]interface{}{"algorithm": "random"})}).ruleFallback(space, 2)
	if len(random) != 2 {
		t.Fatalf("随机采样应返回 2 个候选，got %d", len(random))
	}
}

func TestRunExperiment_OfflineWorkerRejected(t *testing.T) {
	mgr := worker.NewManager(time.Millisecond) // 极短 TTL，快速判离线
	_ = mgr.Register(&worker.Worker{
		ID: "w1", Status: worker.StatusReady,
		Resources: worker.Resources{CPUTotal: 1, CPUAvailable: 1, MemoryTotalMB: 512, MemoryAvailableMB: 512},
	})
	time.Sleep(5 * time.Millisecond) // 超过 TTL，心跳超时 → 离线

	r := &Runner{workerMgr: mgr, workerID: "w1"}
	_, err := r.runExperiment(nil, "job-1")
	if err == nil || !strings.Contains(err.Error(), "离线") {
		t.Fatalf("离线 worker 应拒绝执行，got %v", err)
	}
}

func TestTruncate_RuneBoundary(t *testing.T) {
	s := "这是一个很长的中文文本，用于测试按字符边界截断不会破坏 UTF-8 编码"
	got := truncate(s, 10)
	// 结果应为合法 UTF-8（按 rune 截断，10 个字符 + 省略号）。
	if !strings.Contains(got, "…") {
		t.Fatalf("应含省略号，got %q", got)
	}
	if len([]rune(got)) != 11 {
		t.Fatalf("截断后应为 11 个 rune（10 + 省略号），got %d", len([]rune(got)))
	}
	// 不应截断短文本。
	if truncate("短", 10) != "短" {
		t.Fatalf("短文本不应截断")
	}
}

func TestDiffSource(t *testing.T) {
	old := "func sum(n int) int {\n    total := 0\n    return total\n}\n"
	new := "func sum(n int) int {\n    return n * (n - 1) / 2\n}\n"
	got := diffSource(old, new, "sum.py")
	if got == "" {
		t.Fatalf("有差异时应返回 diff")
	}
	if !strings.Contains(got, "total := 0") || !strings.Contains(got, "n * (n - 1) / 2") {
		t.Fatalf("diff 应包含新旧内容，got:\n%s", got)
	}
	if !strings.Contains(got, "sum.py") {
		t.Fatalf("diff 应含友好文件名，got:\n%s", got)
	}
	if strings.Contains(got, "rsi-old-") || strings.Contains(got, "rsi-new-") {
		t.Fatalf("diff 不应含临时文件路径，got:\n%s", got)
	}
	if d := diffSource(old, old, "sum.py"); d != "" {
		t.Fatalf("相同源码应返回空 diff，got %q", d)
	}
}

package agent

import (
	"math"
	"strings"
	"testing"

	"rsi-platform/internal/meta"
	"rsi-platform/internal/optimizer"
)

// TestUserSearchStrategyBeatsActiveStrategy 钉住本次修复的核心不变量：
// **用户在界面上选的算法必须生效**，即使策略注册表里有另一个 ACTIVE 策略。
//
// 真机背景：controlplane 只在「无模型 → 规则化 Engine」那条分支读过 SearchStrategy，
// agent 路径从头到尾没读，于是界面上选 random、实际跑 grid，且没有任何提示。
func TestUserSearchStrategyBeatsActiveStrategy(t *testing.T) {
	r := &Runner{strategies: newStrategyRegistry(meta.StrategySearchAlgorithm,
		map[string]interface{}{"algorithm": "grid"})}
	r.SetSearchStrategy("random")
	if got := r.effectiveSearchAlgorithm(); got != optimizer.SearchStrategyRandom {
		t.Fatalf("用户显式选择 random 应覆盖 ACTIVE 策略 grid，实际 %q", got)
	}

	// 反向同样要成立，否则只是把优先级写反了。
	r2 := &Runner{strategies: newStrategyRegistry(meta.StrategySearchAlgorithm,
		map[string]interface{}{"algorithm": "random"})}
	r2.SetSearchStrategy(optimizer.SearchStrategyGrid)
	if got := r2.effectiveSearchAlgorithm(); got != optimizer.SearchStrategyGrid {
		t.Fatalf("用户显式选择 grid 应覆盖 ACTIVE 策略 random，实际 %q", got)
	}
}

// TestUnspecifiedStrategyStillFollowsRegistry 守住「不削弱 Meta-Optimizer」：
// 用户没选（空 / auto）时，算法仍由策略进化的 ACTIVE 策略决定。
func TestUnspecifiedStrategyStillFollowsRegistry(t *testing.T) {
	for _, user := range []string{"", optimizer.SearchStrategyAuto, "AUTO "} {
		r := &Runner{strategies: newStrategyRegistry(meta.StrategySearchAlgorithm,
			map[string]interface{}{"algorithm": "random"})}
		r.SetSearchStrategy(user)
		if got := r.effectiveSearchAlgorithm(); got != optimizer.SearchStrategyRandom {
			t.Fatalf("用户选择 %q 时应跟随 ACTIVE 策略 random，实际 %q", user, got)
		}
	}

	// 无注册表、无用户选择 → 默认 grid（闭环不能因为缺配置就崩）。
	if got := (&Runner{}).effectiveSearchAlgorithm(); got != optimizer.SearchStrategyGrid {
		t.Fatalf("两者都没有时应默认 grid，实际 %q", got)
	}
}

// TestSearchStrategySourceTellsWhoDecided 守住「来源必须可见」：
// 只报算法名时，用户看到 random 无法判断是自己的选择生效了还是策略进化给的。
// 覆盖发生时必须点名被覆盖的 ACTIVE 值，否则策略进化被绕过这件事是隐形的。
func TestSearchStrategySourceTellsWhoDecided(t *testing.T) {
	cases := []struct {
		name    string
		user    string
		active  string
		wantSub []string
		notSub  []string
	}{
		{
			name: "用户覆盖 ACTIVE 必须点名",
			user: "random", active: "grid",
			wantSub: []string{"用户选择 random", "覆盖 ACTIVE 策略的 grid"},
		},
		{
			name: "用户选择与 ACTIVE 一致不必提覆盖",
			user: "random", active: "random",
			wantSub: []string{"用户选择 random"},
			notSub:  []string{"覆盖"},
		},
		{
			name: "未指定跟随 ACTIVE",
			user: "", active: "random",
			wantSub: []string{"未指定", "ACTIVE search_algorithm 策略 random"},
		},
		{
			name: "都未指定用默认",
			user: "", active: "",
			wantSub: []string{"未指定", "默认 grid"},
		},
	}
	for _, c := range cases {
		r := &Runner{}
		if c.active != "" {
			r.strategies = newStrategyRegistry(meta.StrategySearchAlgorithm,
				map[string]interface{}{"algorithm": c.active})
		}
		r.SetSearchStrategy(c.user)
		got := r.searchStrategySource()
		for _, want := range c.wantSub {
			if !strings.Contains(got, want) {
				t.Errorf("%s: 来源说明应包含 %q，实际 %q", c.name, want, got)
			}
		}
		for _, bad := range c.notSub {
			if strings.Contains(got, bad) {
				t.Errorf("%s: 来源说明不应包含 %q，实际 %q", c.name, bad, got)
			}
		}
	}
}

// TestRuleFallbackUsesUserStrategy 是 RuleFallback 的行为验证（不只是解析结果）：
// 用户选 random 时兜底候选必须真的不是网格点。
//
// 用连续参数（float 0~1）区分两种算法：GridSearch 的 n 个点固定在 0、1/(n-1)、…、1，
// RandomSearch 取到这些精确浮点值的概率可忽略，因此「至少一个点不是网格点」是稳定的判据。
func TestRuleFallbackUsesUserStrategy(t *testing.T) {
	space := &optimizer.SearchSpace{Parameters: []optimizer.Parameter{
		{Name: "ratio", Type: "float", Min: 0, Max: 1, Default: 0.5, DomainKnown: true},
	}}
	const n = 5
	gridPoints := make([]float64, n)
	for i := 0; i < n; i++ {
		gridPoints[i] = float64(i) / float64(n-1)
	}
	isGridPoint := func(v float64) bool {
		for _, g := range gridPoints {
			if math.Abs(v-g) < 1e-12 {
				return true
			}
		}
		return false
	}

	// 注册表 ACTIVE = grid，但用户选 random → 实际必须走随机采样。
	r := &Runner{strategies: newStrategyRegistry(meta.StrategySearchAlgorithm,
		map[string]interface{}{"algorithm": "grid"})}
	r.SetSearchStrategy("random")

	offGrid := 0
	for _, cfg := range r.ruleFallback(space, n) {
		v, ok := cfg["ratio"].(float64)
		if !ok {
			t.Fatalf("ratio 应为 float64，got %T", cfg["ratio"])
		}
		if !isGridPoint(v) {
			offGrid++
		}
	}
	if offGrid == 0 {
		t.Fatal("用户选 random 时兜底候选却全是网格点：说明 ruleFallback 仍在用 ACTIVE 策略的 grid")
	}

	// 反向：用户选 grid 时必须严格是网格点（确定性）。
	g := &Runner{strategies: newStrategyRegistry(meta.StrategySearchAlgorithm,
		map[string]interface{}{"algorithm": "random"})}
	g.SetSearchStrategy("grid")
	for i, cfg := range g.ruleFallback(space, n) {
		v, _ := cfg["ratio"].(float64)
		if math.Abs(v-gridPoints[i]) > 1e-12 {
			t.Fatalf("用户选 grid 时第 %d 个候选应为网格点 %.4f，got %.6f", i, gridPoints[i], v)
		}
	}
}

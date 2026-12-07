package optimizer

import (
	"math"
	"testing"
)

func TestNormalizeSearchStrategy(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "", want: SearchStrategyAuto},         // 未指定 = 交给策略进化
		{in: "auto", want: SearchStrategyAuto},     //
		{in: " AUTO ", want: SearchStrategyAuto},   // 空白/大小写不敏感
		{in: "grid", want: SearchStrategyGrid},     //
		{in: "Grid", want: SearchStrategyGrid},     //
		{in: "random", want: SearchStrategyRandom}, //
		{in: " Random\n", want: SearchStrategyRandom},
		{in: "tpe", wantErr: true},   // 第二批算法，当前未实现 → 必须报错
		{in: "gsrid", wantErr: true}, // 拼错 → 必须报错，不能静默 grid
	}
	for _, c := range cases {
		got, err := NormalizeSearchStrategy(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("NormalizeSearchStrategy(%q) 应返回错误（未知策略不得静默回落），got %q", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("NormalizeSearchStrategy(%q) 意外失败: %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("NormalizeSearchStrategy(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestResolveSearchStrategyPrecedence 钉住优先级：用户显式指定 > 注册表 ACTIVE > 默认 grid。
func TestResolveSearchStrategyPrecedence(t *testing.T) {
	cases := []struct {
		name      string
		requested string
		active    string
		want      string
	}{
		// 用户显式指定永远赢（这就是「界面上的选择必须生效」）。
		{name: "用户 random 覆盖 ACTIVE grid", requested: "random", active: "grid", want: SearchStrategyRandom},
		{name: "用户 grid 覆盖 ACTIVE random", requested: "grid", active: "random", want: SearchStrategyGrid},
		// 用户没选 → 策略进化说话（Meta-Optimizer 不被削弱）。
		{name: "未指定跟随 ACTIVE random", requested: "", active: "random", want: SearchStrategyRandom},
		{name: "auto 跟随 ACTIVE random", requested: "auto", active: "random", want: SearchStrategyRandom},
		// 两边都没有 → 默认 grid。
		{name: "都未指定回落 grid", requested: "", active: "", want: SearchStrategyGrid},
		{name: "ACTIVE 无法识别回落 grid", requested: "auto", active: "tpe", want: SearchStrategyGrid},
		// requested 非法时视为未指定，不让脏值把 ACTIVE 策略也一起废掉。
		{name: "requested 非法则跟随 ACTIVE", requested: "???", active: "random", want: SearchStrategyRandom},
	}
	for _, c := range cases {
		if got := ResolveSearchStrategy(c.requested, c.active); got != c.want {
			t.Errorf("%s: ResolveSearchStrategy(%q, %q) = %q, want %q",
				c.name, c.requested, c.active, got, c.want)
		}
	}
}

// TestNewSearcher 保证两个算法标识都能构造出对应实现，且随机搜索可用固定种子复现。
func TestNewSearcher(t *testing.T) {
	if _, ok := NewSearcher(SearchStrategyRandom, 42).(*RandomSearch); !ok {
		t.Fatal("random 应构造出 *RandomSearch")
	}
	if _, ok := NewSearcher(SearchStrategyGrid, 42).(*GridSearch); !ok {
		t.Fatal("grid 应构造出 *GridSearch")
	}
	if _, ok := NewSearcher("", 42).(*GridSearch); !ok {
		t.Fatal("auto/未知值应回落到 *GridSearch（构造不出 nil）")
	}

	space := &SearchSpace{Parameters: []Parameter{
		{Name: "workers", Type: "integer", Min: 1, Max: 64, Default: 8, DomainKnown: true},
		{Name: "ratio", Type: "float", Min: 0, Max: 1, Default: 0.5, DomainKnown: true},
	}}
	a := NewSearcher(SearchStrategyRandom, 7).Propose(space, 5)
	b := NewSearcher(SearchStrategyRandom, 7).Propose(space, 5)
	if len(a) != 5 || len(b) != 5 {
		t.Fatalf("应各生成 5 个候选，got %d / %d", len(a), len(b))
	}
	for i := range a {
		if a[i]["workers"] != b[i]["workers"] || a[i]["ratio"] != b[i]["ratio"] {
			t.Fatalf("固定种子的随机搜索必须可复现，第 %d 个候选不一致: %v vs %v", i, a[i], b[i])
		}
	}
}

// TestGridSearchIsDiagonalNotCartesian 钉住 GridSearch 的**真实**行为：对角采样，不是笛卡尔积。
//
// 前端「算法说明」对这个算法的全部描述都以此为准：第 i 个候选的每个参数都取同一个
// 归一化位置 i/(n-1)，因此 n 个候选永远只有 n 个点（不随参数个数爆炸），
// 但也只覆盖「参数同比例变化」这条对角线，参数之间的不同组合测不到。
// 如果哪天实现改成真网格，这个测试会失败 —— 那时必须同步改前端文案，否则界面又开始骗人。
func TestGridSearchIsDiagonalNotCartesian(t *testing.T) {
	space := &SearchSpace{Parameters: []Parameter{
		{Name: "a", Type: "integer", Min: 0, Max: 100, Default: 0, DomainKnown: true},
		{Name: "b", Type: "float", Min: 0, Max: 1, Default: 0, DomainKnown: true},
		{Name: "c", Type: "integer", Min: 10, Max: 20, Default: 10, DomainKnown: true},
	}}
	n := 5
	out := (&GridSearch{}).Propose(space, n)
	if len(out) != n {
		t.Fatalf("n 个候选应恰好生成 n 个点（不随参数个数膨胀），got %d", len(out))
	}

	for i, cfg := range out {
		tPos := float64(i) / float64(n-1)
		wantA := int(math.Round(0 + tPos*(100-0)))
		wantB := 0 + tPos*(1-0)
		wantC := int(math.Round(10 + tPos*(20-10)))
		if got, _ := cfg["a"].(int); got != wantA {
			t.Fatalf("第 %d 个候选 a 应为 %d（位置 %.2f），got %v", i, wantA, tPos, cfg["a"])
		}
		if got, _ := cfg["b"].(float64); math.Abs(got-wantB) > 1e-9 {
			t.Fatalf("第 %d 个候选 b 应为 %.4f（位置 %.2f），got %v", i, wantB, tPos, cfg["b"])
		}
		if got, _ := cfg["c"].(int); got != wantC {
			t.Fatalf("第 %d 个候选 c 应为 %d（位置 %.2f），got %v", i, wantC, tPos, cfg["c"])
		}
	}

	// 端点必须被覆盖：首点取下界、末点取上界（文案里的「首尾一定覆盖端值」）。
	if first, _ := out[0]["a"].(int); first != 0 {
		t.Fatalf("首点应取下界 0，got %v", first)
	}
	if last, _ := out[n-1]["a"].(int); last != 100 {
		t.Fatalf("末点应取上界 100，got %v", last)
	}

	// 对角线的关键反证：不存在「a 取中间、b 取端点」这类组合点 ——
	// 它正是笛卡尔积会给、而对角采样给不出的东西。
	for i, cfg := range out {
		a, _ := cfg["a"].(int)
		b, _ := cfg["b"].(float64)
		if math.Abs(float64(a)/100.0-b) > 0.02 {
			t.Fatalf("第 %d 个候选不在对角线上：a=%d b=%.4f（所有参数必须同步移动）", i, a, b)
		}
	}
}

// TestRandomSearchSamplesIndependently 钉住 RandomSearch 的真实行为：每个参数独立均匀采样。
//
// 与 GridSearch 的区别（也是前端文案里「候选互不相关」的依据）：随机搜索的候选之间没有
// 位置约束，参数各自掷骰子，因此同一批候选里会出现「a 很小、b 很大」这种对角线之外的组合。
// 这里用大范围 + 多样本从统计上验证：不同候选的同名参数不应保持固定的比例关系。
func TestRandomSearchSamplesIndependently(t *testing.T) {
	space := &SearchSpace{Parameters: []Parameter{
		{Name: "a", Type: "integer", Min: 0, Max: 100, Default: 0, DomainKnown: true},
		{Name: "b", Type: "integer", Min: 0, Max: 100, Default: 0, DomainKnown: true},
		{Name: "flag", Type: "boolean", Default: false},
		{Name: "mode", Type: "enum", Enum: []string{"x", "y", "z"}, Default: "x"},
	}}
	out := NewRandomSearch(2024).Propose(space, 40)
	offDiagonal := 0
	boolSeen := map[bool]bool{}
	enumSeen := map[string]bool{}
	for _, cfg := range out {
		a, _ := cfg["a"].(int)
		b, _ := cfg["b"].(int)
		if a < 20 && b > 80 || a > 80 && b < 20 {
			offDiagonal++
		}
		f, ok := cfg["flag"].(bool)
		if !ok {
			t.Fatalf("boolean 参数应采样出 bool，got %T", cfg["flag"])
		}
		boolSeen[f] = true
		m, ok := cfg["mode"].(string)
		if !ok {
			t.Fatalf("enum 参数应采样出 string，got %T", cfg["mode"])
		}
		enumSeen[m] = true
		if a < 0 || a > 100 || b < 0 || b > 100 {
			t.Fatalf("采样越界: a=%d b=%d", a, b)
		}
	}
	if offDiagonal == 0 {
		t.Fatal("40 个随机候选里应出现「一个参数很小、另一个很大」的组合（否则就不是独立采样了）")
	}
	if len(boolSeen) != 2 {
		t.Fatal("40 次 boolean 采样应同时取到 true 与 false")
	}
	if len(enumSeen) != 3 {
		t.Fatalf("40 次 enum 采样应覆盖全部 3 个取值，got %v", enumSeen)
	}
}

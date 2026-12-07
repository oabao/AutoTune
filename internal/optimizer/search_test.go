package optimizer

import "testing"

// testSpace 是各采样用例共用的搜索空间。
//
// 注意 DomainKnown: true：这几个参数是**手写的最小示例**，Min/Max 就是它们的真实
// 取值域。零值 false 的语义是「取值域未知」（N45-g：配置中心式目标只给参数名→当前值），
// 那种参数规则采样必须跳过 —— 手写示例若漏了这个字段，采样器会把整个空间当成不可采样，
// 用例就会以「候选数为 0」的形式红，而不是测出采样行为。
func testSpace() *SearchSpace {
	return &SearchSpace{Parameters: []Parameter{
		{Name: "workers", Type: "integer", Min: 1, Max: 16, Default: 4, DomainKnown: true},
		{Name: "buffer_size", Type: "integer", Min: 0, Max: 1024, Default: 0, DomainKnown: true},
		{Name: "mode", Type: "enum", Enum: []string{"naive", "fast"}, Default: "naive"},
	}}
}

func TestRandomSearchPropose(t *testing.T) {
	s := NewRandomSearch(42)
	cfgs := s.Propose(testSpace(), 10)
	if len(cfgs) != 10 {
		t.Fatalf("应生成 10 个候选，实际 %d", len(cfgs))
	}
	for _, cfg := range cfgs {
		if len(cfg) != 3 {
			t.Errorf("每个候选应含 3 个参数，实际 %d", len(cfg))
		}
		// integer 值在范围内。
		w := cfg["workers"].(int)
		if w < 1 || w > 16 {
			t.Errorf("workers 超出范围: %d", w)
		}
		m := cfg["mode"].(string)
		if m != "naive" && m != "fast" {
			t.Errorf("mode 非法值: %s", m)
		}
	}
}

func TestRandomSearchDeterministic(t *testing.T) {
	s1 := NewRandomSearch(7)
	s2 := NewRandomSearch(7)
	a := s1.Propose(testSpace(), 5)
	b := s2.Propose(testSpace(), 5)
	for i := range a {
		if a[i]["workers"] != b[i]["workers"] {
			t.Errorf("相同 seed 应产生相同结果")
		}
	}
}

func TestGridSearchPropose(t *testing.T) {
	s := &GridSearch{}
	cfgs := s.Propose(testSpace(), 5)
	if len(cfgs) != 5 {
		t.Fatalf("应生成 5 个候选，实际 %d", len(cfgs))
	}
	// 网格应覆盖 min 和 max 端点。
	minSeen, maxSeen := false, false
	for _, cfg := range cfgs {
		w := cfg["workers"].(int)
		if w == 1 {
			minSeen = true
		}
		if w == 16 {
			maxSeen = true
		}
	}
	if !minSeen || !maxSeen {
		t.Errorf("网格搜索应覆盖 min 和 max 端点")
	}
}

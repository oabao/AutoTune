package meta

import "testing"

func TestRegistryRegisterAndPromote(t *testing.T) {
	r := NewRegistry()
	s1 := &Strategy{ID: "search", Type: StrategySearchAlgorithm, Config: map[string]interface{}{"algo": "random"}, Status: StrategyCandidate}
	s2 := &Strategy{ID: "search", Type: StrategySearchAlgorithm, Config: map[string]interface{}{"algo": "grid"}, Status: StrategyCandidate}

	if err := r.Register(s1); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if s1.Version != 1 {
		t.Errorf("首个策略版本应为 1，实际 %d", s1.Version)
	}
	_ = r.Register(s2)
	if s2.Version != 2 {
		t.Errorf("第二个策略版本应为 2，实际 %d", s2.Version)
	}

	// 晋级 v2 为 ACTIVE。
	if err := r.Promote("search", 2); err != nil {
		t.Fatalf("晋级失败: %v", err)
	}
	active := r.GetActive("search")
	if active == nil || active.Version != 2 || active.Status != StrategyActive {
		t.Errorf("晋级后 ACTIVE 应为 v2，实际 %+v", active)
	}
}

func TestRegistryRollback(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(&Strategy{ID: "search", Type: StrategySearchAlgorithm, Config: map[string]interface{}{"algo": "random"}, Status: StrategyCandidate})
	_ = r.Register(&Strategy{ID: "search", Type: StrategySearchAlgorithm, Config: map[string]interface{}{"algo": "grid"}, Status: StrategyCandidate})
	_ = r.Promote("search", 1)
	_ = r.Promote("search", 2)

	// 回滚到 v1。
	if err := r.Rollback("search"); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	active := r.GetActive("search")
	if active == nil || active.Version != 1 {
		t.Errorf("回滚后 ACTIVE 应为 v1，实际 %+v", active)
	}
}

func TestRegistryPromoteCandidateOnly(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(&Strategy{ID: "s", Type: StrategySearchAlgorithm, Config: map[string]interface{}{}, Status: StrategyActive})
	// 直接注册 ACTIVE 再晋级应拒绝（晋级只允许 CANDIDATE → APPROVED → ACTIVE）。
	if err := r.Promote("s", 1); err == nil {
		t.Errorf("非候选策略晋级应拒绝")
	}
}

func TestRegistryCloneDeepCopy(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(&Strategy{
		ID: "search", Type: StrategySearchAlgorithm, Status: StrategyCandidate,
		Config: map[string]interface{}{"algo": "random", "nested": map[string]interface{}{"k": []interface{}{1, 2}}},
	})
	_ = r.Register(&Strategy{
		ID: "search", Type: StrategySearchAlgorithm, Status: StrategyActive,
		Config: map[string]interface{}{"algo": "grid"},
	})

	clone := r.Clone()

	// 在快照上晋级 v1 为 ACTIVE，并原地修改其 Config，不应影响共享注册表。
	if err := clone.Promote("search", 1); err != nil {
		t.Fatalf("快照晋级失败: %v", err)
	}
	cloneActive := clone.GetActive("search")
	if cloneActive == nil || cloneActive.Version != 1 {
		t.Fatalf("快照 ACTIVE 应为 v1，实际 %+v", cloneActive)
	}
	cloneActive.Config["algo"] = "tpe"
	cloneActive.Config["nested"].(map[string]interface{})["k"].([]interface{})[0] = 99

	// 共享注册表仍应 ACTIVE = v2，且 v1 配置未被修改。
	sharedActive := r.GetActive("search")
	if sharedActive == nil || sharedActive.Version != 2 {
		t.Fatalf("共享注册表 ACTIVE 应为 v2，实际 %+v", sharedActive)
	}
	sharedV1 := r.List("search")[0]
	if sharedV1.Config["algo"] != "random" {
		t.Errorf("共享注册表 v1 algo 应仍为 random，实际 %v", sharedV1.Config["algo"])
	}
	nested := sharedV1.Config["nested"].(map[string]interface{})["k"].([]interface{})
	if nested[0] != 1 {
		t.Errorf("共享注册表 v1 嵌套值应仍为 1，实际 %v", nested[0])
	}
}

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

package knowledge

import (
	"testing"
	"time"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// TestKnowledgeModelRoundTrip 验证领域 Knowledge ↔ model.Knowledge 转换无损。
func TestKnowledgeModelRoundTrip(t *testing.T) {
	k := &Knowledge{
		ID:          "k-1",
		Type:        TypeValidatedPattern,
		Title:       "有效参数组合",
		Description: "desc",
		Scope:       Scope{Language: []string{"go"}, Domain: []string{"perf"}, Runtime: []string{"linux"}},
		Evidence:    Evidence{SourceExperimentIDs: []string{"exp-1"}, ArtifactIDs: []string{"art-1"}},
		Confidence:  Confidence{Level: K4Validated, Score: 0.8},
		Status:      StatusActive,
		CreatedAt:   time.Now(),
	}
	row := knowledgeToModel(k)
	got := knowledgeFromModel(*row)

	if got.ID != k.ID || got.Type != k.Type || got.Title != k.Title || got.Description != k.Description {
		t.Errorf("标量字段往返不一致: %+v", got)
	}
	if len(got.Scope.Language) != 1 || got.Scope.Language[0] != "go" ||
		len(got.Scope.Domain) != 1 || got.Scope.Domain[0] != "perf" ||
		len(got.Scope.Runtime) != 1 || got.Scope.Runtime[0] != "linux" {
		t.Errorf("Scope 往返不一致: %+v", got.Scope)
	}
	if len(got.Evidence.SourceExperimentIDs) != 1 || got.Evidence.ArtifactIDs[0] != "art-1" {
		t.Errorf("Evidence 往返不一致: %+v", got.Evidence)
	}
	if got.Confidence.Level != K4Validated || got.Confidence.Score != 0.8 {
		t.Errorf("Confidence 往返不一致: %+v", got.Confidence)
	}
	if got.Status != StatusActive {
		t.Errorf("Status 往返不一致: %s", got.Status)
	}
}

// TestKnowledgeHydrateNilRepo 验证 repo==nil 时 Hydrate 直接返回（纯内存态）。
func TestKnowledgeHydrateNilRepo(t *testing.T) {
	s := NewStore()
	if err := s.Hydrate(); err != nil {
		t.Fatalf("nil repo Hydrate 应返回 nil，实际 %v", err)
	}
}

// TestKnowledgeWriteThroughAndHydrate 验证写穿 + 重启 Hydrate（PG 集成，未就绪 skip）。
func TestKnowledgeWriteThroughAndHydrate(t *testing.T) {
	db, err := store.Open(store.TestDSNDomain)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	// 只迁移/清空本包关心的表，避免与 artifact/worker 包并行时互相 TRUNCATE。
	if err := db.AutoMigrate(&model.Knowledge{}); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := db.Exec("TRUNCATE TABLE knowledge_items").Error; err != nil {
		t.Fatalf("TRUNCATE knowledge_items 失败: %v", err)
	}
	repo := store.NewRepository(db)

	s := NewStore(repo)
	if err := s.Create(validKnowledge("k-1")); err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	// 重复 ID 幂等（不报错覆盖）。
	dup := validKnowledge("k-1")
	dup.Title = "有效参数组合 v2"
	if err := s.Create(dup); err != nil {
		t.Fatalf("重复 Create 应幂等，实际 %v", err)
	}
	if err := s.Deprecate("k-1"); err != nil {
		t.Fatalf("Deprecate 失败: %v", err)
	}

	// 模拟重启：新建实例 Hydrate。
	s2 := NewStore(repo)
	if err := s2.Hydrate(); err != nil {
		t.Fatalf("Hydrate 失败: %v", err)
	}
	got, err := s2.Get("k-1")
	if err != nil {
		t.Fatalf("Hydrate 后 Get 失败: %v", err)
	}
	if got.Title != "有效参数组合 v2" {
		t.Errorf("Hydrate 后标题应为 v2，实际 %s", got.Title)
	}
	if got.Status != StatusDeprecated {
		t.Errorf("Hydrate 后状态应为 DEPRECATED，实际 %s", got.Status)
	}
	if len(got.Scope.Language) != 1 || got.Scope.Language[0] != "go" {
		t.Errorf("Hydrate 后 Scope 错误: %+v", got.Scope)
	}
}

// TestKnowledgeCreateRejectedWhenDBWriteFails 验证严格写穿：DB 失败不写内存。
func TestKnowledgeCreateRejectedWhenDBWriteFails(t *testing.T) {
	// 用已关闭的连接模拟 DB 写失败。
	db, err := store.Open(store.TestDSNDomain)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	repo := store.NewRepository(db)

	s := NewStore(repo)
	if err := s.Create(validKnowledge("k-1")); err == nil {
		t.Fatalf("DB 已关闭，Create 应失败")
	}
	if s.Count() != 0 {
		t.Errorf("DB 失败后内存不应新增，实际 %d 条", s.Count())
	}
}

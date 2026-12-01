package controlplane

import (
	"testing"
	"time"

	"rsi-platform/internal/artifact"
	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/store"
	"rsi-platform/internal/worker"
)

// TestPersistWiringEndToEnd 验证三包注入 repo → 写穿 → 新建实例 Hydrate → 一致性。
// 模拟 composition root 的接线语义（PG 集成，未就绪 skip）。
func TestPersistWiringEndToEnd(t *testing.T) {
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	root := t.TempDir()

	// 第一段生命周期：写穿。
	ks := NewKnowledgeService(repo)
	am := artifact.NewManager(root, repo)
	wm := worker.NewManager(time.Minute, repo)

	if err := ks.store.Create(&knowledge.Knowledge{
		ID: "k-1", Type: knowledge.TypeValidatedPattern, Title: "有效参数组合",
		Confidence: knowledge.Confidence{Level: knowledge.K4Validated, Score: 0.8},
		Evidence:   knowledge.Evidence{SourceExperimentIDs: []string{"exp-1"}},
		Scope:      knowledge.Scope{Language: []string{"go"}},
	}); err != nil {
		t.Fatalf("知识写穿失败: %v", err)
	}
	if _, err := am.Save("exp-1", "cand-1", artifact.ArtifactBenchmark, []byte("data")); err != nil {
		t.Fatalf("产物写穿失败: %v", err)
	}
	if err := wm.Register(&worker.Worker{
		ID: "w1", Status: worker.StatusReady,
		Resources:    worker.Resources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
		Capabilities: []string{"go"},
		Labels:       map[string]string{"host": "local"},
	}); err != nil {
		t.Fatalf("worker 注册失败: %v", err)
	}

	// 第二段生命周期：新建实例 + Hydrate，断言与重启前一致。
	ks2 := NewKnowledgeService(repo)
	am2 := artifact.NewManager(root, repo)
	wm2 := worker.NewManager(time.Minute, repo)

	if err := ks2.Hydrate(); err != nil {
		t.Fatalf("知识 Hydrate 失败: %v", err)
	}
	if err := am2.Hydrate(); err != nil {
		t.Fatalf("产物 Hydrate 失败: %v", err)
	}
	if err := wm2.Hydrate(); err != nil {
		t.Fatalf("worker Hydrate 失败: %v", err)
	}

	if all := ks2.ListAll(); len(all) != 1 || all[0].ID != "k-1" {
		t.Errorf("知识重建不一致: %+v", all)
	}
	if arts := am2.List(); len(arts) != 1 {
		t.Errorf("产物重建不一致: %+v", arts)
	}
	if workers := wm2.List(); len(workers) != 1 || workers[0].ID != "w1" || workers[0].Status != worker.StatusOffline {
		t.Errorf("worker 重建后应 1 条且 OFFLINE: %+v", workers)
	}
}

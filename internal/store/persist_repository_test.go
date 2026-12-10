package store

import (
	"testing"
	"time"

	"rsi-platform/internal/model"
)

// TestKnowledgeUpsertAndList 验证知识条目 upsert 幂等 + 全量 list + status 更新。
func TestKnowledgeUpsertAndList(t *testing.T) {
	repo := newTestRepo(t)
	row := &model.Knowledge{
		ID:              "k-1",
		KnowledgeType:   "VALIDATED_PATTERN",
		Title:           "有效参数组合",
		Description:     "desc",
		Scope:           model.KnowledgeScope{Language: []string{"go"}, Domain: []string{"perf"}},
		Evidence:        model.KnowledgeEvidence{SourceExperimentIDs: []string{"exp-1"}},
		ConfidenceLevel: "K4",
		ConfidenceScore: 0.8,
		Status:          "ACTIVE",
		CreatedAt:       time.Now(),
	}
	if err := repo.UpsertKnowledge(row); err != nil {
		t.Fatalf("首次 upsert 失败: %v", err)
	}
	// 二次 upsert（同 id）应覆盖元数据且不产生重复行。
	row2 := &model.Knowledge{
		ID:              "k-1",
		KnowledgeType:   "VALIDATED_PATTERN",
		Title:           "有效参数组合 v2",
		Scope:           model.KnowledgeScope{Language: []string{"go", "java"}},
		Evidence:        model.KnowledgeEvidence{SourceExperimentIDs: []string{"exp-1", "exp-2"}},
		ConfidenceLevel: "K4",
		ConfidenceScore: 0.9,
		Status:          "ACTIVE",
	}
	if err := repo.UpsertKnowledge(row2); err != nil {
		t.Fatalf("二次 upsert 失败: %v", err)
	}
	list, err := repo.ListKnowledge()
	if err != nil {
		t.Fatalf("ListKnowledge 失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("应只有 1 条知识，实际 %d", len(list))
	}
	if list[0].Title != "有效参数组合 v2" || len(list[0].Scope.Language) != 2 {
		t.Errorf("upsert 覆盖字段错误: %+v", list[0])
	}
	// 更新 status。
	if err := repo.UpdateKnowledgeStatus("k-1", "DEPRECATED"); err != nil {
		t.Fatalf("UpdateKnowledgeStatus 失败: %v", err)
	}
	list, _ = repo.ListKnowledge()
	if list[0].Status != "DEPRECATED" {
		t.Errorf("status 应为 DEPRECATED，实际 %s", list[0].Status)
	}
}

// TestArtifactRecordCreateAndList 验证产物索引行落库 + 全量 list。
func TestArtifactRecordCreateAndList(t *testing.T) {
	repo := newTestRepo(t)
	row := &model.ArtifactRecord{
		ID:           "art-1",
		ExperimentID: "exp-1",
		CandidateID:  "cand-1",
		Type:         "BENCHMARK",
		Hash:         "abc123",
		Size:         42,
		ContentType:  "application/octet-stream",
		StorageURI:   "/tmp/art-1",
		CreatedAt:    time.Now(),
	}
	if err := repo.CreateArtifactRecord(row); err != nil {
		t.Fatalf("CreateArtifactRecord 失败: %v", err)
	}
	list, err := repo.ListArtifactRecords()
	if err != nil {
		t.Fatalf("ListArtifactRecords 失败: %v", err)
	}
	if len(list) != 1 || list[0].Hash != "abc123" || list[0].Size != 42 {
		t.Errorf("产物索引读回错误: %+v", list)
	}
}

// TestWorkerUpsertAndMarkOffline 验证 Worker 快照 upsert + 重启标记 OFFLINE 幂等。
func TestWorkerUpsertAndMarkOffline(t *testing.T) {
	repo := newTestRepo(t)
	w1 := &model.WorkerRecord{
		ID:            "w1",
		WorkerVersion: 2,
		Status:        "READY",
		Resources:     model.WorkerResources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
		Capabilities:  []string{"go", "cpp"},
		Labels:        map[string]string{"host": "local"},
		LastHeartbeat: time.Now(),
	}
	w2 := &model.WorkerRecord{
		ID:            "w2",
		Status:        "OFFLINE",
		Resources:     model.WorkerResources{CPUTotal: 2, CPUAvailable: 2, MemoryTotalMB: 4096, MemoryAvailableMB: 4096},
		Capabilities:  []string{"java"},
		Labels:        map[string]string{"host": "remote"},
		LastHeartbeat: time.Now(),
	}
	if err := repo.UpsertWorker(w1); err != nil {
		t.Fatalf("UpsertWorker w1 失败: %v", err)
	}
	if err := repo.UpsertWorker(w2); err != nil {
		t.Fatalf("UpsertWorker w2 失败: %v", err)
	}
	// 更新 w1 快照（模拟心跳）。
	w1.Status = "BUSY"
	w1.WorkerVersion = 0 // A legacy process re-registered with the same ID.
	w1.Resources.CPUAvailable = 2
	w1.LastHeartbeat = time.Now()
	if err := repo.UpsertWorker(w1); err != nil {
		t.Fatalf("更新 w1 快照失败: %v", err)
	}

	// MarkWorkersOffline：仅非 OFFLINE 记录被置 OFFLINE，幂等。
	if err := repo.MarkWorkersOffline(); err != nil {
		t.Fatalf("MarkWorkersOffline 失败: %v", err)
	}
	list, err := repo.ListWorkers()
	if err != nil {
		t.Fatalf("ListWorkers 失败: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("应有 2 个 worker，实际 %d", len(list))
	}
	for _, w := range list {
		if w.ID == w1.ID && w.WorkerVersion != w1.WorkerVersion {
			t.Errorf("worker %s retained version %d after legacy registration", w.ID, w.WorkerVersion)
		}
		if w.Status != "OFFLINE" {
			t.Errorf("worker %s 应为 OFFLINE，实际 %s", w.ID, w.Status)
		}
	}
	// 再次标记应幂等（不报错、状态不变）。
	if err := repo.MarkWorkersOffline(); err != nil {
		t.Fatalf("MarkWorkersOffline 幂等失败: %v", err)
	}
}

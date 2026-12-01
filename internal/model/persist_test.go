package model

import (
	"testing"
	"time"
)

// TestPersistEntityTableNames 验证三个持久化实体的表名覆写。
func TestPersistEntityTableNames(t *testing.T) {
	if got := (Knowledge{}).TableName(); got != "knowledge_items" {
		t.Errorf("Knowledge.TableName() = %s，期望 knowledge_items", got)
	}
	if got := (ArtifactRecord{}).TableName(); got != "artifact_index" {
		t.Errorf("ArtifactRecord.TableName() = %s，期望 artifact_index", got)
	}
	if got := (WorkerRecord{}).TableName(); got != "worker_registry" {
		t.Errorf("WorkerRecord.TableName() = %s，期望 worker_registry", got)
	}
}

// TestKnowledgeEntityFields 验证 Knowledge entity 可构造且关键字段映射正确。
func TestKnowledgeEntityFields(t *testing.T) {
	now := time.Now()
	k := &Knowledge{
		ID:              "k-1",
		KnowledgeType:   "VALIDATED_PATTERN",
		Title:           "有效参数组合",
		Description:     "desc",
		Scope:           KnowledgeScope{Language: []string{"go"}, Domain: []string{"perf"}},
		Evidence:        KnowledgeEvidence{SourceExperimentIDs: []string{"exp-1"}},
		ConfidenceLevel: "K4",
		ConfidenceScore: 0.8,
		Status:          "ACTIVE",
		CreatedAt:       now,
	}
	if k.ID != "k-1" || k.ConfidenceLevel != "K4" || len(k.Scope.Language) != 1 {
		t.Errorf("Knowledge 字段映射错误: %+v", k)
	}
}

// TestArtifactRecordEntityFields 验证 ArtifactRecord entity 可构造。
func TestArtifactRecordEntityFields(t *testing.T) {
	r := &ArtifactRecord{
		ID:           "art-1",
		ExperimentID: "exp-1",
		CandidateID:  "cand-1",
		Type:         "BENCHMARK",
		Hash:         "abc",
		Size:         42,
		StorageURI:   "/tmp/art-1",
	}
	if r.Type != "BENCHMARK" || r.Size != 42 {
		t.Errorf("ArtifactRecord 字段映射错误: %+v", r)
	}
}

// TestWorkerRecordEntityFields 验证 WorkerRecord entity 可构造。
func TestWorkerRecordEntityFields(t *testing.T) {
	w := &WorkerRecord{
		ID:           "w1",
		Status:       "OFFLINE",
		Resources:    WorkerResources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
		Capabilities: []string{"go"},
		Labels:       map[string]string{"host": "local"},
	}
	if w.Resources.CPUTotal != 4 || len(w.Capabilities) != 1 || w.Labels["host"] != "local" {
		t.Errorf("WorkerRecord 字段映射错误: %+v", w)
	}
}

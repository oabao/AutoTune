package artifact

import (
	"rsi-platform/internal/model"
)

// Hydrate 从 DB 全量重建内存索引（不扫磁盘；DB 为索引权威）。
//
// repo==nil 时直接返回；重建失败返回 error，不动旧索引（保持空态/降级态）。
func (m *Manager) Hydrate() error {
	if m.repo == nil {
		return nil
	}
	rows, err := m.repo.ListArtifactRecords()
	if err != nil {
		return err
	}
	artifacts := make(map[string]*Artifact, len(rows))
	for _, row := range rows {
		artifacts[row.ID] = artifactFromModel(row)
	}
	m.mu.Lock()
	m.artifacts = artifacts
	m.mu.Unlock()
	return nil
}

// artifactToModel 将领域 Artifact 转为持久化实体。
func artifactToModel(a *Artifact) *model.ArtifactRecord {
	return &model.ArtifactRecord{
		ID:           a.ID,
		ExperimentID: a.ExperimentID,
		CandidateID:  a.CandidateID,
		Type:         string(a.Type),
		Hash:         a.Hash,
		Size:         a.Size,
		ContentType:  a.ContentType,
		StorageURI:   a.StorageURI,
		CreatedAt:    a.CreatedAt,
	}
}

// artifactFromModel 将持久化实体还原为领域 Artifact。
func artifactFromModel(row model.ArtifactRecord) *Artifact {
	return &Artifact{
		ID:           row.ID,
		ExperimentID: row.ExperimentID,
		CandidateID:  row.CandidateID,
		Type:         ArtifactType(row.Type),
		Hash:         row.Hash,
		Size:         row.Size,
		ContentType:  row.ContentType,
		StorageURI:   row.StorageURI,
		CreatedAt:    row.CreatedAt,
	}
}

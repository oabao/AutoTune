package knowledge

import (
	"rsi-platform/internal/model"
)

// Hydrate 从 DB 全量重建内存缓存（DB 为权威）。
//
// repo==nil 时直接返回（纯内存态无需重建）；重建失败返回 error，不动旧 map（保持空态/降级态）。
func (s *Store) Hydrate() error {
	if s.repo == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.repo.ListKnowledge()
	if err != nil {
		return err
	}
	items := make(map[string]*Knowledge, len(rows))
	for _, row := range rows {
		items[row.ID] = knowledgeFromModel(row)
	}
	s.items = items
	return nil
}

// knowledgeToModel 将领域 Knowledge 转为持久化实体。
func knowledgeToModel(k *Knowledge) *model.Knowledge {
	return &model.Knowledge{
		Source:          string(k.Source),
		Hypothesis:      k.Hypothesis,
		ExpectedDelta:   k.ExpectedDelta,
		Validity:        k.Validity,
		ID:              k.ID,
		KnowledgeType:   string(k.Type),
		Title:           k.Title,
		Description:     k.Description,
		Scope:           k.Scope,
		Evidence:        model.KnowledgeEvidence{SourceTaskID: k.Evidence.SourceTaskID, SourceExperimentIDs: k.Evidence.SourceExperimentIDs, ArtifactIDs: k.Evidence.ArtifactIDs},
		ConfidenceLevel: string(k.Confidence.Level),
		ConfidenceScore: k.Confidence.Score,
		Status:          string(k.Status),
		CreatedAt:       k.CreatedAt,
	}
}

// knowledgeFromModel 将持久化实体还原为领域 Knowledge。
func knowledgeFromModel(row model.Knowledge) *Knowledge {
	return &Knowledge{
		Source:        Source(row.Source),
		Hypothesis:    row.Hypothesis,
		ExpectedDelta: row.ExpectedDelta,
		Validity:      row.Validity,
		ID:            row.ID,
		Type:          KnowledgeType(row.KnowledgeType),
		Title:         row.Title,
		Description:   row.Description,
		Scope:         row.Scope,
		Evidence:      Evidence{SourceTaskID: row.Evidence.SourceTaskID, SourceExperimentIDs: row.Evidence.SourceExperimentIDs, ArtifactIDs: row.Evidence.ArtifactIDs},
		Confidence:    Confidence{Level: ConfidenceLevel(row.ConfidenceLevel), Score: row.ConfidenceScore},
		Status:        KnowledgeStatus(row.Status),
		CreatedAt:     row.CreatedAt,
	}
}

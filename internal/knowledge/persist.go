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
	rows, err := s.repo.ListKnowledge()
	if err != nil {
		return err
	}
	items := make(map[string]*Knowledge, len(rows))
	for _, row := range rows {
		items[row.ID] = knowledgeFromModel(row)
	}
	s.mu.Lock()
	s.items = items
	s.mu.Unlock()
	return nil
}

// knowledgeToModel 将领域 Knowledge 转为持久化实体。
func knowledgeToModel(k *Knowledge) *model.Knowledge {
	return &model.Knowledge{
		ID:              k.ID,
		KnowledgeType:   string(k.Type),
		Title:           k.Title,
		Description:     k.Description,
		Scope:           model.KnowledgeScope{Language: k.Scope.Language, Domain: k.Scope.Domain, Runtime: k.Scope.Runtime},
		Evidence:        model.KnowledgeEvidence{SourceExperimentIDs: k.Evidence.SourceExperimentIDs, ArtifactIDs: k.Evidence.ArtifactIDs},
		ConfidenceLevel: string(k.Confidence.Level),
		ConfidenceScore: k.Confidence.Score,
		Status:          string(k.Status),
		CreatedAt:       k.CreatedAt,
	}
}

// knowledgeFromModel 将持久化实体还原为领域 Knowledge。
func knowledgeFromModel(row model.Knowledge) *Knowledge {
	return &Knowledge{
		ID:          row.ID,
		Type:        KnowledgeType(row.KnowledgeType),
		Title:       row.Title,
		Description: row.Description,
		Scope:       Scope{Language: row.Scope.Language, Domain: row.Scope.Domain, Runtime: row.Scope.Runtime},
		Evidence:    Evidence{SourceExperimentIDs: row.Evidence.SourceExperimentIDs, ArtifactIDs: row.Evidence.ArtifactIDs},
		Confidence:  Confidence{Level: ConfidenceLevel(row.ConfidenceLevel), Score: row.ConfidenceScore},
		Status:      KnowledgeStatus(row.Status),
		CreatedAt:   row.CreatedAt,
	}
}

package controlplane

import (
	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/optimizer"
)

// KnowledgeService 将优化实验结果沉淀为知识（D05 §11 知识抽取流水线）。
//
// MVP 使用进程内 knowledge.Store（重启清空）；生产接 PostgreSQL/向量库见 D05 §9。
type KnowledgeService struct {
	store *knowledge.Store
}

// NewKnowledgeService 创建知识服务（内存存储）。
func NewKnowledgeService() *KnowledgeService {
	return &KnowledgeService{store: knowledge.NewStore()}
}

// PersistTaskKnowledge 从优化报告抽取知识并写入存储（忽略抽取/写入错误，不阻断主流程）。
func (s *KnowledgeService) PersistTaskKnowledge(taskID, language string, report *optimizer.Report) {
	if report == nil {
		return
	}
	for _, ec := range report.Candidates {
		if ec == nil || ec.Candidate == nil || ec.Evaluation == nil {
			continue
		}
		out := knowledge.ExperimentOutcome{
			ExperimentID:   taskID,
			CandidateID:    ec.Candidate.ID,
			Classification: ec.Evaluation.Classification,
			Config:         ec.Candidate.Config,
			Metrics:        ec.Evaluation.Metrics,
			Language:       language,
		}
		for _, k := range knowledge.ExtractKnowledge(out) {
			_ = s.store.Create(k)
		}
	}
}

// ListByType 按知识类型返回知识。
func (s *KnowledgeService) ListByType(t knowledge.KnowledgeType) []*knowledge.Knowledge {
	return s.store.Query(knowledge.Filter{Type: t})
}

// ListAll 返回全部知识。
func (s *KnowledgeService) ListAll() []*knowledge.Knowledge {
	return s.store.List()
}

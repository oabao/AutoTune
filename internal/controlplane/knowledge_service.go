package controlplane

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// KnowledgeService 将优化实验结果沉淀为知识（D05 §11 知识抽取流水线）。
//
// 可选注入 store.Repository 启用写穿 + 启动 Hydrate；repo 为 nil 时回归纯内存态。
type KnowledgeService struct {
	store *knowledge.Store
}

// NewKnowledgeService 创建知识服务。repo 可选（nil 时纯内存）。
func NewKnowledgeService(repo ...*store.Repository) *KnowledgeService {
	return &KnowledgeService{store: knowledge.NewStore(repo...)}
}

// Hydrate 从 DB 全量重建知识缓存（服务启动时调用；失败仅返回 error，由调用方降级）。
func (s *KnowledgeService) Hydrate() error {
	return s.store.Hydrate()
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
		s.persistCandidate(taskID, report.ExperimentID, language, report, ec, nil)
	}
}

func (s *KnowledgeService) persistCandidate(taskID, experimentID, language string, report *optimizer.Report, ec *optimizer.EvaluatedCandidate, artifacts []string) {
	if !ec.Qualified() {
		return
	}
	_, sourcePatch := ec.Candidate.Config["source_patch"]
	out := knowledge.ExperimentOutcome{
		TaskID:         taskID,
		ExperimentID:   experimentID,
		CandidateID:    ec.Candidate.ID,
		Classification: ec.Evaluation.Classification,
		Correctness:    ec.Evaluation.Correctness && !sourcePatch,
		Config:         ec.Candidate.Config,
		Metrics:        ec.Evaluation.Metrics,
		Baseline:       report.Baseline,
		Context:        report.PriorContext,
		Language:       language,
		ArtifactIDs:    artifacts,
	}
	for _, k := range knowledge.ExtractKnowledge(out) {
		if err := s.store.Create(k); err != nil && err != knowledge.ErrKnowledgeExists {
			log.Printf("知识 %s 写入失败: %v", k.ID, err)
		}
	}
}

// Import loads adapter declarations at startup. Existing rows retain their
// history and deprecation state even across concurrent starts.
func (s *KnowledgeService) Import(items []*knowledge.Knowledge) error {
	for _, item := range items {
		if err := s.store.Import(item); err != nil {
			return err
		}
	}
	return nil
}

// ListByType 按知识类型返回知识。
func (s *KnowledgeService) ListByType(t knowledge.KnowledgeType) []*knowledge.Knowledge {
	return s.store.Query(knowledge.Filter{Type: t})
}

// ListAll 返回全部知识。
func (s *KnowledgeService) ListAll() []*knowledge.Knowledge {
	return s.store.List()
}

// ListHTTP serves the historical catalog. Candidate generation uses VerifiedPriors.
func (s *KnowledgeService) ListHTTP(c *gin.Context) {
	var items []*knowledge.Knowledge
	switch c.Query("type") {
	case "pattern":
		items = s.ListByType(knowledge.TypeValidatedPattern)
	case "issue":
		items = s.ListByType(knowledge.TypeStructuredFact)
	default:
		items = s.ListAll()
	}
	if items == nil {
		items = []*knowledge.Knowledge{}
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

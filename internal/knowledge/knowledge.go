// Package knowledge 实现 Knowledge & Data Plane（D05）。
//
// 负责知识模型（五层 + 可信度 K0~K5）、知识存储、抽取、检索与 API。
package knowledge

import (
	"fmt"
	"time"
)

// KnowledgeType 是五层知识类型（D05 §3.1）。
type KnowledgeType string

const (
	TypeRawEvidence      KnowledgeType = "RAW_EVIDENCE"          // L1 原始证据
	TypeStructuredFact   KnowledgeType = "STRUCTURED_FACT"       // L2 结构化事实
	TypeHypothesis       KnowledgeType = "HYPOTHESIS"            // L3 优化假设
	TypeValidatedPattern KnowledgeType = "VALIDATED_PATTERN"     // L4 已验证模式
	TypeGeneralized      KnowledgeType = "GENERALIZED_KNOWLEDGE" // L5 通用知识
)

// ConfidenceLevel 是知识可信度（D05 §3.2，K0~K5）。
type ConfidenceLevel string

const (
	K0Raw          ConfidenceLevel = "K0" // 原始数据
	K1Observed     ConfidenceLevel = "K1" // 已观察事实
	K2Hypothesis   ConfidenceLevel = "K2" // AI 假设
	K3Experimented ConfidenceLevel = "K3" // 已执行实验
	K4Validated    ConfidenceLevel = "K4" // 正确性+性能均验证
	K5Generalized  ConfidenceLevel = "K5" // 多场景验证可迁移
)

// KnowledgeStatus 是知识状态（D05 §13.3）。
type KnowledgeStatus string

const (
	StatusActive            KnowledgeStatus = "ACTIVE"
	StatusDeprecated        KnowledgeStatus = "DEPRECATED"
	StatusSuperseded        KnowledgeStatus = "SUPERSEDED"
	StatusIncompatible      KnowledgeStatus = "INCOMPATIBLE"
	StatusNeedsRevalidation KnowledgeStatus = "NEEDS_REVALIDATION"
)

// Scope 是知识适用范围（D05 §3.3）。
type Scope struct {
	Language []string `json:"language,omitempty"`
	Domain   []string `json:"domain,omitempty"`
	Runtime  []string `json:"runtime,omitempty"`
}

// Evidence 是知识证据来源（D05 §3.3，禁止只存结论不存证据）。
type Evidence struct {
	SourceExperimentIDs []string `json:"source_experiment_ids,omitempty"`
	ArtifactIDs         []string `json:"artifact_ids,omitempty"`
}

// Confidence 是平台依据证据计算的置信度（D05 §3.3）。
type Confidence struct {
	Level ConfidenceLevel `json:"level"`
	Score float64         `json:"score"`
}

// Knowledge 是统一知识对象（D05 §3.3）。
type Knowledge struct {
	ID          string          `json:"knowledge_id"`
	Type        KnowledgeType   `json:"knowledge_type"`
	Title       string          `json:"title"`
	Description string          `json:"description,omitempty"`
	Scope       Scope           `json:"scope,omitempty"`
	Evidence    Evidence        `json:"evidence"`
	Confidence  Confidence      `json:"confidence"`
	Status      KnowledgeStatus `json:"status"`
	CreatedAt   time.Time       `json:"created_at"`
}

// allowedLevels 定义每个知识类型允许的可信度级别（D05 §3.1/§3.2：五层与可信度不可混淆）。
var allowedLevels = map[KnowledgeType]map[ConfidenceLevel]bool{
	TypeRawEvidence:      {K0Raw: true},
	TypeStructuredFact:   {K0Raw: true, K1Observed: true},
	TypeHypothesis:       {K2Hypothesis: true},
	TypeValidatedPattern: {K3Experimented: true, K4Validated: true},
	TypeGeneralized:      {K4Validated: true, K5Generalized: true},
}

// levelAllowed 判断某类型是否允许某可信度级别。
func levelAllowed(t KnowledgeType, l ConfidenceLevel) bool {
	return allowedLevels[t][l]
}

// Validate 校验知识完整性（D05 §3.1：五层不能混淆，未验证假设不能冒充已验证知识）。
func (k *Knowledge) Validate() error {
	if k.ID == "" {
		return fmt.Errorf("knowledge_id 不能为空")
	}
	if k.Title == "" {
		return fmt.Errorf("title 不能为空")
	}
	if !levelAllowed(k.Type, k.Confidence.Level) {
		return fmt.Errorf("知识类型 %s 不允许可信度 %s", k.Type, k.Confidence.Level)
	}
	// 已验证/通用知识必须有实验证据（D05 §11.3：不能把 LLM 推测当已验证知识）。
	if k.Type == TypeValidatedPattern || k.Type == TypeGeneralized {
		if len(k.Evidence.SourceExperimentIDs) == 0 {
			return fmt.Errorf("%s 必须有实验证据来源", k.Type)
		}
	}
	return nil
}

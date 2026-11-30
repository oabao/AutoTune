package knowledge

import (
	"encoding/json"
	"fmt"
)

// ExperimentOutcome 是知识抽取的输入（一次实验的结论，P5-04）。
type ExperimentOutcome struct {
	ExperimentID   string
	CandidateID    string
	Classification string // INVALID/INFEASIBLE/REGRESSION/VALID/PARETO_OPTIMAL/DOMINATED
	Config         map[string]interface{}
	Metrics        map[string]float64
	Language       string
}

// ExtractKnowledge 从实验结果抽取知识（D05 §11 知识抽取流水线 + §7.2 实验结果分类）。
//
// 有效候选 → 已验证模式（K4）；正确性失败/约束违反/退化 → 结构化事实（K1 负向知识）。
// 知识 ID 由 ExperimentID + CandidateID 组成，确保同一实验的多个候选互不覆盖。
func ExtractKnowledge(out ExperimentOutcome) []*Knowledge {
	id := fmt.Sprintf("k-%s-%s", out.ExperimentID, out.CandidateID)
	base := Knowledge{
		Evidence: Evidence{SourceExperimentIDs: []string{out.ExperimentID}},
		Scope:    Scope{Language: []string{out.Language}},
		Status:   StatusActive,
	}
	switch out.Classification {
	case "PARETO_OPTIMAL", "VALID":
		return []*Knowledge{{
			ID:          id,
			Type:        TypeValidatedPattern,
			Title:       "有效参数组合: " + configStr(out.Config),
			Description: "该参数组合通过正确性、约束与性能验证",
			Evidence:    base.Evidence,
			Scope:       base.Scope,
			Confidence:  Confidence{Level: K4Validated, Score: 0.8},
			Status:      base.Status,
		}}
	case "INVALID", "INFEASIBLE", "REGRESSION":
		return []*Knowledge{{
			ID:          id,
			Type:        TypeStructuredFact,
			Title:       "失败参数组合: " + configStr(out.Config),
			Description: fmt.Sprintf("分类 %s：该参数组合不可用", out.Classification),
			Evidence:    base.Evidence,
			Scope:       base.Scope,
			Confidence:  Confidence{Level: K1Observed, Score: 1.0},
			Status:      base.Status,
		}}
	default:
		return nil
	}
}

func configStr(cfg map[string]interface{}) string {
	b, _ := json.Marshal(cfg)
	return string(b)
}

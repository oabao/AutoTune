package agent

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"rsi-platform/internal/knowledge"
)

// Persist only hypotheses actually returned by the generation stage. The
// model's self-assessed confidence never participates in prior retrieval.
func (r *Runner) recordHypotheses(taskID string, hypotheses []hypothesis) {
	if r.knowledge == nil || taskID == "" {
		return
	}
	for _, h := range hypotheses {
		if strings.TrimSpace(h.Hypothesis) == "" {
			continue
		}
		k := &knowledge.Knowledge{
			ID:          fmt.Sprintf("hyp-%s-%x", taskID, sha256.Sum256([]byte(h.Hypothesis))),
			Source:      knowledge.SourceModelHypothesis,
			Type:        knowledge.TypeHypothesis,
			Title:       "任务 " + taskID + " 的优化假设",
			Description: h.Reasoning,
			Hypothesis:  h.Hypothesis,
			Scope:       r.priorContext.Scope(),
			Confidence:  knowledge.Confidence{Level: knowledge.K2Hypothesis},
		}
		if v := r.priorContext.Version; v != "" {
			k.Validity = &knowledge.Validity{UnverifiedVersions: []string{v}}
		}
		if err := r.knowledge.Create(k); err != nil && err != knowledge.ErrKnowledgeExists {
			r.emit("hypothesis", "error", "ANALYZING", 0, "假设写入知识库失败："+err.Error())
		}
	}
}

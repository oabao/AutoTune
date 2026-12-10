package optimizer

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"sort"
	"sync"
)

// Candidate 是优化候选（D02 §8.3）。
type Candidate struct {
	ID       string                 `json:"candidate_id"`
	Config   map[string]interface{} `json:"config"`
	ParentID string                 `json:"parent_id,omitempty"`
}

// EvaluatedCandidate 是带评价结果的候选。
type EvaluatedCandidate struct {
	Candidate  *Candidate
	Evaluation *Evaluation

	// Qualifications 是「资格受限」记录（N32 P0-2）。
	//
	// 与 Evaluation 并列而不是塞进 Evaluation：两者是**两条独立的轴**——
	// Evaluation 判「候选项本身好不好」，Qualifications 判「这份数据能不能拿来下结论」。
	// 回滚核验失败属于清理环节的问题，把候选判成 INVALID 会把一个无辜的候选项换掉
	// （设计 §1.1 的 CandidateProblem 必须为 false）。
	//
	// 语义对齐 experiment.Qualification（Code + Reason），只少了 Node：
	// 规则引擎里没有流水线节点，伪造一个 NodeCode 等于把死路径的语义偷渡回来。
	// 见 qualification.go 的详细论证。
	Qualifications []Qualification `json:"qualifications,omitempty"`
}

// CandidateManager 管理候选的生成与演进关系（D02 §8）。
type CandidateManager struct {
	mu         sync.RWMutex
	candidates map[string]*Candidate
}

// NewCandidateManager 创建候选管理器。
func NewCandidateManager() *CandidateManager {
	return &CandidateManager{candidates: make(map[string]*Candidate)}
}

// Add 创建候选并记录父子关系。
func (m *CandidateManager) Add(config map[string]interface{}, parentID string) *Candidate {
	return m.AddWithID(newID("cand-"), config, parentID)
}

// AddWithID registers a candidate under the identity assigned before prescreen.
func (m *CandidateManager) AddWithID(id string, config map[string]interface{}, parentID string) *Candidate {
	c := &Candidate{
		ID:       id,
		Config:   config,
		ParentID: parentID,
	}
	m.mu.Lock()
	m.candidates[c.ID] = c
	m.mu.Unlock()
	return c
}

// Dedup 对候选配置去重（D07 §8.1 Duplicate Candidate Rate 指标）。
func Dedup(configs []map[string]interface{}) []map[string]interface{} {
	seen := make(map[string]bool)
	out := make([]map[string]interface{}, 0, len(configs))
	for _, cfg := range configs {
		key := configKey(cfg)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cfg)
	}
	return out
}

// configKey 生成配置的确定性键（用于去重）。
func configKey(cfg map[string]interface{}) string {
	keys := make([]string, 0, len(cfg))
	for k := range cfg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ordered := make(map[string]interface{}, len(cfg))
	for _, k := range keys {
		ordered[k] = cfg[k]
	}
	b, _ := json.Marshal(ordered)
	return string(b)
}

// ParetoFront 返回非支配候选集合（D07 §5.5，minimize 目标）。
//
// 候选 A 支配 B：A 在所有目标上不差于 B，且至少一个目标严格更好。
func ParetoFront(evals []*EvaluatedCandidate, objectives []string) []*EvaluatedCandidate {
	var front []*EvaluatedCandidate
	for i, e := range evals {
		dominated := false
		for j, other := range evals {
			if i == j {
				continue
			}
			if dominates(other.Evaluation, e.Evaluation, objectives) {
				dominated = true
				break
			}
		}
		if !dominated {
			front = append(front, e)
		}
	}
	return front
}

// dominates 判断 a 是否支配 b（所有 minimize 目标 a<=b，且至少一个严格 <）。
func dominates(a, b *Evaluation, objectives []string) bool {
	better := false
	for _, obj := range objectives {
		av, aOK := a.Metrics[obj]
		bv, bOK := b.Metrics[obj]
		if !aOK || !bOK {
			return false
		}
		if av > bv {
			return false // a 在某个目标更差，不能支配 b
		}
		if av < bv {
			better = true
		}
	}
	return better
}

func newID(prefix string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

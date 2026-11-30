// Package meta 实现 Meta-Optimizer 与 RSI 自我进化（D02 §10、D07 §10）。
//
// 策略版本化 + 历史任务回放 + 影子评估 + 策略晋级/回滚，
// 使 RSI 优化自身策略，同时严格禁止修改正确性门禁/安全约束/生产审批。
package meta

import (
	"errors"
	"fmt"
	"sort"
)

// StrategyType 是策略类型（D07 §10.2 可优化对象）。
type StrategyType string

const (
	StrategySearchAlgorithm    StrategyType = "search_algorithm"
	StrategyCandidateRanking   StrategyType = "candidate_ranking"
	StrategyBudgetAllocation   StrategyType = "budget_allocation"
	StrategyKnowledgeRetrieval StrategyType = "knowledge_retrieval"
	StrategyPrompt             StrategyType = "prompt"
)

// StrategyStatus 是策略状态（D07 §10 版本化）。
type StrategyStatus string

const (
	StrategyCandidate StrategyStatus = "CANDIDATE"
	StrategyApproved  StrategyStatus = "APPROVED"
	StrategyActive    StrategyStatus = "ACTIVE"
	StrategyRetired   StrategyStatus = "RETIRED"
)

// Strategy 是优化策略（D07 §10）。
type Strategy struct {
	ID      string                 `json:"id"`
	Version int                    `json:"version"`
	Type    StrategyType           `json:"type"`
	Config  map[string]interface{} `json:"config"`
	Status  StrategyStatus         `json:"status"`
}

// ErrStrategyNotFound / ErrInvalidPromotion 是策略相关错误。
var (
	ErrStrategyNotFound = errors.New("strategy not found")
	ErrInvalidPromotion = errors.New("invalid strategy promotion")
)

// Registry 是策略注册表（D07 §10 策略版本管理）。
type Registry struct {
	strategies map[string][]*Strategy
}

// NewRegistry 创建策略注册表。
func NewRegistry() *Registry {
	return &Registry{strategies: make(map[string][]*Strategy)}
}

// Register 注册策略（同一 ID 的版本号自动递增）。
func (r *Registry) Register(s *Strategy) error {
	list := r.strategies[s.ID]
	s.Version = len(list) + 1
	r.strategies[s.ID] = append(list, s)
	return nil
}

// GetActive 返回指定策略 ID 的当前 ACTIVE 版本。
func (r *Registry) GetActive(id string) *Strategy {
	for _, s := range r.strategies[id] {
		if s.Status == StrategyActive {
			return s
		}
	}
	return nil
}

// List 返回指定策略 ID 的所有版本（按版本升序）。
func (r *Registry) List(id string) []*Strategy {
	list := append([]*Strategy(nil), r.strategies[id]...)
	sort.Slice(list, func(i, j int) bool { return list[i].Version < list[j].Version })
	return list
}

// Promote 将候选策略晋级为 ACTIVE（旧 ACTIVE 转为 RETIRED）。
func (r *Registry) Promote(id string, version int) error {
	list := r.strategies[id]
	var target *Strategy
	for _, s := range list {
		if s.Version == version {
			target = s
		}
	}
	if target == nil {
		return ErrStrategyNotFound
	}
	if target.Status != StrategyCandidate && target.Status != StrategyApproved {
		return fmt.Errorf("%w: 版本 %d 状态 %s 不可晋级", ErrInvalidPromotion, version, target.Status)
	}
	for _, s := range list {
		if s.Status == StrategyActive {
			s.Status = StrategyRetired
		}
	}
	target.Status = StrategyActive
	return nil
}

// Clone 深拷贝策略注册表：每个 Strategy 深拷贝其 Config map。
//
// 返回的独立注册表可安全地在回放作用域内 Promote/改状态，绝不污染共享注册表。
// 用于 Shadow Evaluation 的「策略隔离」：候选只在 Clone 出的快照上置 ACTIVE。
func (r *Registry) Clone() *Registry {
	c := NewRegistry()
	for id, list := range r.strategies {
		cloneList := make([]*Strategy, 0, len(list))
		for _, s := range list {
			cloneList = append(cloneList, s.clone())
		}
		c.strategies[id] = cloneList
	}
	return c
}

// clone 深拷贝单个 Strategy（ID/Version/Type/Status 为值类型，Config map 递归深拷贝）。
func (s *Strategy) clone() *Strategy {
	return &Strategy{
		ID:      s.ID,
		Version: s.Version,
		Type:    s.Type,
		Config:  cloneConfig(s.Config),
		Status:  s.Status,
	}
}

// cloneConfig 深拷贝策略配置 map（支持嵌套 map[string]interface{} 与 []interface{}）。
func cloneConfig(m map[string]interface{}) map[string]interface{} {
	if m == nil {
		return nil
	}
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = cloneConfigValue(v)
	}
	return out
}

// cloneConfigValue 递归深拷贝配置值，保留原始标量类型（int 不转 float64）。
func cloneConfigValue(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		return cloneConfig(t)
	case []interface{}:
		out := make([]interface{}, len(t))
		for i, e := range t {
			out[i] = cloneConfigValue(e)
		}
		return out
	case []string:
		out := make([]string, len(t))
		copy(out, t)
		return out
	case map[string]string:
		out := make(map[string]string, len(t))
		for k, sv := range t {
			out[k] = sv
		}
		return out
	default:
		return v
	}
}

// Rollback 回滚到上一个「曾经 ACTIVE」的版本（当前 ACTIVE 之前的最近 RETIRED 版本）。
func (r *Registry) Rollback(id string) error {
	list := r.List(id)
	activeIdx := -1
	for i, s := range list {
		if s.Status == StrategyActive {
			activeIdx = i
		}
	}
	if activeIdx <= 0 {
		return fmt.Errorf("无可回滚的旧版本")
	}
	// 找前一个曾经 ACTIVE（现 RETIRED）的版本。
	prevIdx := -1
	for i := activeIdx - 1; i >= 0; i-- {
		if list[i].Status == StrategyRetired {
			prevIdx = i
			break
		}
	}
	if prevIdx < 0 {
		return fmt.Errorf("无可回滚的旧 ACTIVE 版本")
	}
	list[activeIdx].Status = StrategyRetired
	list[prevIdx].Status = StrategyActive
	return nil
}

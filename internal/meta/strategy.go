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

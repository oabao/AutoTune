package knowledge

import (
	"errors"
	"sort"
	"sync"
	"time"

	"rsi-platform/internal/store"
)

// 存储相关错误。
var (
	ErrKnowledgeExists   = errors.New("knowledge already exists")
	ErrKnowledgeNotFound = errors.New("knowledge not found")
)

// Filter 是知识检索过滤条件（D05 §10.3 检索维度）。
type Filter struct {
	Type     KnowledgeType   // 按知识类型
	Status   KnowledgeStatus // 按状态
	Level    ConfidenceLevel // 按可信度
	Language string          // 按语言
	Domain   string          // 按领域
}

// Store 是知识存储（内存缓存 + 可选 DB 写穿；DB 为权威、内存为查询缓存）。
type Store struct {
	mu    sync.RWMutex
	items map[string]*Knowledge
	repo  *store.Repository // 可为 nil（纯内存态）
}

// NewStore 创建知识库。repo 可选：nil（或不传）时回归纯内存行为。
func NewStore(repo ...*store.Repository) *Store {
	s := &Store{items: make(map[string]*Knowledge)}
	if len(repo) > 0 {
		s.repo = repo[0]
	}
	return s
}

// Create 校验并保存知识（D05 §3.3 统一元数据 + §17.3 污染防护）。
//
// repo==nil 时保持旧语义：重复 ID 返回 ErrKnowledgeExists。
// repo!=nil 时为严格写穿：先落库（幂等 upsert，重复 ID 覆盖不报错），落库失败不写内存。
func (s *Store) Create(k *Knowledge) error {
	if k == nil {
		return errors.New("knowledge 不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := k.Validate(); err != nil {
		return err
	}
	if k.Status == "" {
		k.Status = StatusActive
	}
	if k.CreatedAt.IsZero() {
		k.CreatedAt = time.Now()
	}
	// 严格写穿：DB 先于内存，DB 失败不污染内存。
	if s.repo != nil {
		if err := s.repo.UpsertKnowledge(knowledgeToModel(k)); err != nil {
			return err
		}
	}
	if s.repo == nil {
		if _, exists := s.items[k.ID]; exists {
			return ErrKnowledgeExists
		}
	}
	// 复制避免外部修改。
	s.items[k.ID] = k.clone()
	return nil
}

// Import is insert-only. Adapter content always receives the import ceiling.
func (s *Store) Import(item *Knowledge) error {
	if item == nil {
		return errors.New("导入条目不能为空")
	}
	k := item.clone()
	k.Source = SourceAdapterImport
	if err := k.Validate(); err != nil {
		return err
	}
	if k.Status == "" {
		k.Status = StatusActive
	}
	if k.CreatedAt.IsZero() {
		k.CreatedAt = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.repo != nil {
		row, err := s.repo.ImportKnowledge(knowledgeToModel(k))
		if err != nil {
			return err
		}
		s.items[k.ID] = knowledgeFromModel(*row)
	} else if _, exists := s.items[k.ID]; !exists {
		s.items[k.ID] = k
	}
	return nil
}

// Get 返回指定知识。
func (s *Store) Get(id string) (*Knowledge, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	k, ok := s.items[id]
	if !ok {
		return nil, ErrKnowledgeNotFound
	}
	return k.clone(), nil
}

// List 返回所有知识（按 ID 排序）。
func (s *Store) List() []*Knowledge {
	return s.Query(Filter{})
}

// Query 按过滤条件检索知识（D05 §10.3）。
func (s *Store) Query(f Filter) []*Knowledge {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*Knowledge
	for _, k := range s.items {
		if f.Type != "" && k.Type != f.Type {
			continue
		}
		if f.Status != "" && k.Status != f.Status {
			continue
		}
		if f.Level != "" && k.Confidence.Level != f.Level {
			continue
		}
		if f.Language != "" && !contains(k.Scope.Language, f.Language) {
			continue
		}
		if f.Domain != "" && !contains(k.Scope.Domain, f.Domain) {
			continue
		}
		out = append(out, k.clone())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Deprecate 标记知识失效（D05 §13.3：知识失效不删除历史，保留记录）。
//
// repo!=nil 时为严格写穿：先落库 status，失败不翻内存。
func (s *Store) Deprecate(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.items[id]
	if !ok {
		return ErrKnowledgeNotFound
	}
	if s.repo != nil {
		if err := s.repo.UpdateKnowledgeStatus(id, string(StatusDeprecated)); err != nil {
			return err
		}
	}
	k.Status = StatusDeprecated
	return nil
}

// Count 返回知识总数。
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.items)
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

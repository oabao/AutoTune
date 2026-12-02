package codeindex

import (
	"sync"
	"time"
)

// 本文件提供「按 programID 缓存索引」的并发安全容器（HTTP API 与任务执行共用）。

// Store 按 programID 缓存代码索引（读写锁；Build 完成时整体替换）。
//
// 索引构建是重操作，检索是轻操作：Store 只保护 map 本身，索引内部还有自己的读锁，
// 因此「一边重建一边检索」也不会读到半成品（重建者 Put 的是完整的新 *Index）。
type Store struct {
	mu sync.RWMutex
	m  map[string]*Index
}

// NewStore 创建空的索引容器。
func NewStore() *Store {
	return &Store{m: make(map[string]*Index)}
}

// Put 写入（或整体替换）程序索引。
func (s *Store) Put(programID string, idx *Index) {
	if s == nil || programID == "" || idx == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = make(map[string]*Index)
	}
	s.m[programID] = idx
}

// Get 读取程序索引（返回的 *Index 可安全并发检索）。
func (s *Store) Get(programID string) (*Index, bool) {
	if s == nil || programID == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	idx, ok := s.m[programID]
	return idx, ok
}

// Delete 删除程序索引（幂等）。
func (s *Store) Delete(programID string) {
	if s == nil || programID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, programID)
}

// Programs 返回已建索引的程序 ID 列表（顺序不保证）。
func (s *Store) Programs() []string {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.m))
	for id := range s.m {
		out = append(out, id)
	}
	return out
}

// IndexStats 是索引统计快照（HTTP GET /code-index 的响应体）。
type IndexStats struct {
	ProgramID    string         `json:"program_id"`
	Root         string         `json:"root"`
	BuiltAt      time.Time      `json:"built_at"`
	Language     string         `json:"language,omitempty"`
	FileCount    int            `json:"file_count"`
	SymbolCount  int            `json:"symbol_count"`
	SkippedCount int            `json:"skipped_count"`
	SkipReasons  map[string]int `json:"skip_reasons,omitempty"`
	KindCounts   map[string]int `json:"kind_counts,omitempty"`
}

// Stats 返回索引统计快照。
func (idx *Index) Stats(programID string) IndexStats {
	if idx == nil {
		return IndexStats{ProgramID: programID}
	}
	idx.ensureReady()
	stats := IndexStats{
		ProgramID:    programID,
		Root:         idx.Root,
		BuiltAt:      idx.BuiltAt,
		FileCount:    idx.FileCount,
		SymbolCount:  idx.SymbolCount,
		SkippedCount: idx.SkippedCount,
		SkipReasons:  idx.SkipReasons,
		KindCounts:   idx.KindCounts(),
	}
	if langs := idx.Languages(); len(langs) > 0 {
		stats.Language = langs[0]
	}
	return stats
}

// Stats 返回缓存中某程序的索引统计。
func (s *Store) Stats(programID string) (IndexStats, bool) {
	idx, ok := s.Get(programID)
	if !ok {
		return IndexStats{ProgramID: programID}, false
	}
	return idx.Stats(programID), true
}

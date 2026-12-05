package controlplane

import (
	"fmt"
	"sort"
	"sync"

	"rsi-platform/internal/optimizer"
)

// 本文件实现 ③ 的两层去重：候选去重与实验缓存。
//
// 设计依据：docs/design/evolution-core-flow-design.md §9；codex 评审 ③-4
//
// 为什么是两层、且不可混用——
//
//	候选层（candidate_hash）
//	    回答「这是不是同一个优化想法」。同一轮里两个候选内容一样，
//	    只该试一次。跨轮也一样：② 反复提出同一个想法不该重复占用预算。
//
//	实验层（QuadHash）
//	    回答「这是不是同一次实验」，四元组 = 候选 + 契约 + 环境 + 数据。
//
// 混用的后果是最隐蔽的那类错误：
//
//	只用 candidate_hash 判实验 ⇒ 契约收紧、环境换代、数据集换版之后，
//	旧结论仍被当成新事实。报告里会出现一个「看起来很好但站不住」的
//	数字，全程不报错、不告警。
//
// 反过来，用 QuadHash 判候选去重同样是错的：同一个候选在不同环境下
// 是同一个想法，不该因为环境不同就被当两个候选重复生成。

// ============================================================
// 候选去重
// ============================================================

// CandidateDuplicate 是一条被判为重复的候选。
type CandidateDuplicate struct {
	// CandidateID 是重复项自身的 ID。
	CandidateID string `json:"candidate_id"`
	// DuplicateOf 是被保留的那个候选 ID（先出现的）。
	DuplicateOf string `json:"duplicate_of"`
	// CandidateHash 是两者共有的内容哈希。
	CandidateHash string `json:"candidate_hash"`
}

// DedupResult 是候选去重结果。
type DedupResult struct {
	// Kept 是保留的候选（保持输入顺序）。
	Kept []CandidateRecord `json:"kept"`
	// Duplicates 是被合并的候选。
	Duplicates []CandidateDuplicate `json:"duplicates"`
}

// DeduplicateCandidates 按 candidate_hash 去重，保留先出现的那个。
//
// 保留先出现而非后出现：候选顺序代表搜索的提出顺序。
// 若保留后一个，「哪个候选被记为已试过」会随输入顺序变化，
// 而输入顺序在不同批次、不同并发度下并不稳定 —— 同一轮重跑会得到不同结果。
//
// 空 hash 的候选原样保留并跳过：空 hash 意味着「还没物化」。
// 把两个空 hash 当重复会直接吞掉一个真实候选。
func DeduplicateCandidates(recs []CandidateRecord) DedupResult {
	firstByHash := make(map[string]string, len(recs))
	out := DedupResult{Kept: make([]CandidateRecord, 0, len(recs))}

	for _, r := range recs {
		h := r.CandidateHash
		if h == "" {
			out.Kept = append(out.Kept, r)
			continue
		}
		if owner, ok := firstByHash[h]; ok {
			out.Duplicates = append(out.Duplicates, CandidateDuplicate{
				CandidateID:   r.Identity.CandidateID,
				DuplicateOf:   owner,
				CandidateHash: h,
			})
			continue
		}
		firstByHash[h] = r.Identity.CandidateID
		out.Kept = append(out.Kept, r)
	}
	return out
}

// ============================================================
// 实验缓存
// ============================================================

// CachedExperiment 是一次可复用的实验事实。
//
// 刻意保留 Samples 与来源字段：
//
//	只存均值，下游就无法复算置信区间、无法重放统计结论 ——
//	而「缓存的结论能被信任」正是允许复用实验的前提。
type CachedExperiment struct {
	CandidateHash string               `json:"candidate_hash"`
	ContractHash  string               `json:"contract_hash,omitempty"`
	Metrics       map[string]float64   `json:"metrics"`
	Samples       map[string][]float64 `json:"samples,omitempty"`
	// SourceRunID / SourceTaskID 标识这条事实来自哪次历史实验。
	//
	// 跨任务复用实验事实是允许的，但当前任务的报告里必须能指出出处，
	// 否则用户会以为是本次跑的。
	SourceRunID  string `json:"source_run_id"`
	SourceTaskID string `json:"source_task_id,omitempty"`
}

// clone 返回深拷贝。
//
// Lookup 必须返回副本：调用方随手改一下「顺手用」的字段就污染了整个缓存，
// 而污染在别处才暴露 —— 最难排查的一类问题。
func (e CachedExperiment) clone() CachedExperiment {
	out := e
	if e.Metrics != nil {
		out.Metrics = make(map[string]float64, len(e.Metrics))
		for k, v := range e.Metrics {
			out.Metrics[k] = v
		}
	}
	if e.Samples != nil {
		out.Samples = make(map[string][]float64, len(e.Samples))
		for k, v := range e.Samples {
			cp := make([]float64, len(v))
			copy(cp, v)
			out.Samples[k] = cp
		}
	}
	return out
}

// ExperimentCache 是按四元组索引的实验事实缓存。
//
// 内存实现：并发安全（实验会被多个组并行调度）。
// 落库版本可在此接口后替换，调用方不必改。
type ExperimentCache struct {
	mu    sync.RWMutex
	byKey map[string]CachedExperiment

	hits       int
	misses     int
	experiments int
}

// NewExperimentCache 创建空缓存。
func NewExperimentCache() *ExperimentCache {
	return &ExperimentCache{byKey: make(map[string]CachedExperiment)}
}

// Put 写入一条实验事实。
//
// 不完整的四元组直接报错而不是静默接受：静默接受会让缓存里积累
// 永远查不到的条目 —— 表现为「明明存过却总是重跑」，排查成本极高。
//
// 同键重复写入幂等（覆盖为同内容不改变状态）：重放同一轮时不该报错。
func (c *ExperimentCache) Put(q optimizer.QuadHash, e CachedExperiment) error {
	key := q.CacheKey()
	if key == "" {
		return fmt.Errorf("四元组不完整，拒绝写入缓存：%+v", q)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.byKey[key] = e.clone()
	return nil
}

// Lookup 查缓存。
//
// 不完整的四元组一律 miss 并计入未命中：
// 缺项意味着「无法证明条件相同」，正确行为是重跑（浪费一次实验），
// 而不是错误命中（得到错误结论）。
func (c *ExperimentCache) Lookup(q optimizer.QuadHash) (CachedExperiment, bool) {
	key := q.CacheKey()
	c.mu.Lock()
	defer c.mu.Unlock()
	if key == "" {
		c.misses++
		return CachedExperiment{}, false
	}
	e, ok := c.byKey[key]
	if !ok {
		c.misses++
		return CachedExperiment{}, false
	}
	c.hits++
	return e.clone(), true
}

// HitCount 返回命中次数。
func (c *ExperimentCache) HitCount() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.hits
}

// MissCount 返回未命中次数。
func (c *ExperimentCache) MissCount() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.misses
}

// ExperimentsConsumed 返回本缓存自身消耗的实验次数。
//
// 恒为 0，且**刻意不提供增加它的方法**：
// 命中缓存不消耗实验次数是预算层的核心语义。
// 若这里能计数，「配额用完了但一个实验都没跑」就会变成可能。
// 保留这个访问器是为了让断言写得出（测试里显式验证它不会增长）。
func (c *ExperimentCache) ExperimentsConsumed() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.experiments
}

// Keys 返回全部缓存键（排序后），供审计与对账。
func (c *ExperimentCache) Keys() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]string, 0, len(c.byKey))
	for k := range c.byKey {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

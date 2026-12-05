package controlplane

import (
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/optimizer"
)

// 本文件测试 ③ 的「候选去重」与「实验缓存」。
//
// 两层去重的区别（混用会出严重错误）：
//
//	候选层：candidate_hash 相同 ⇒ 同一个优化想法，只保留一个引用
//	实验层：QuadHash 相同 ⇒ 同一次实验条件，可以复用实验结果
//
// 为什么不能只用 candidate_hash 判实验：
//
//	同一个候选在不同契约 / 环境 / 数据集下结果完全不同。
//	旧契约下的「通过」在新契约收紧后可能已不成立；
//	旧环境下的性能数字在新 CPU 上不可比。
//	只按 candidate_hash 命中，会把旧结论当新事实 ——
//	这是最隐蔽的错误：不报错，只是报告里多了一个站不住的结论。

// ============================================================
// 夹具
// ============================================================

func recWithHash(t *testing.T, id, hash string) CandidateRecord {
	t.Helper()
	rec, err := NewCandidateRecord(CandidateRecordInput{
		Identity:     NewCandidateIdentity("round-1", 1),
		Change:       CandidateChange{Type: ChangeParameter, Parameter: "workers", NewValue: 8},
		ManifestHash: hash,
	})
	if err != nil {
		t.Fatalf("NewCandidateRecord: %v", err)
	}
	rec.Identity.CandidateID = id
	rec.Identity.LogicalID = id
	rec.Identity.RootID = id
	return rec
}

func fullQuad(candidate, contract, env, dataset string) optimizer.QuadHash {
	return optimizer.QuadHash{
		CandidateHash:  candidate,
		ContractHash:   contract,
		EnvFingerprint: env,
		DatasetVersion: dataset,
	}
}

// ============================================================
// 1. 候选层去重：同内容只保留一个引用
// ============================================================

func TestDeduplicateCandidatesCollapsesSameContent(t *testing.T) {
	a := recWithHash(t, "cand-1", "manifest-a")
	b := recWithHash(t, "cand-2", "manifest-a") // 同内容
	c := recWithHash(t, "cand-3", "manifest-c") // 不同内容

	got := DeduplicateCandidates([]CandidateRecord{a, b, c})

	if len(got.Kept) != 2 {
		t.Fatalf("应保留 2 个，实际 %d: %v", len(got.Kept), ids(got.Kept))
	}
	if len(got.Duplicates) != 1 {
		t.Fatalf("应识别 1 个重复，实际 %d", len(got.Duplicates))
	}
	// 重复项必须指向被保留的那一个，而不是互相指向
	d := got.Duplicates[0]
	if d.CandidateID != "cand-2" {
		t.Fatalf("重复项应是 cand-2，实际 %s", d.CandidateID)
	}
	if d.DuplicateOf != "cand-1" {
		t.Fatalf("重复项应指向先出现的 cand-1，实际 %s", d.DuplicateOf)
	}
}

// TestDeduplicateKeepsFirstOccurrence 验证保留的是**先出现**的那个。
//
// 为什么重要：候选顺序代表搜索的提出顺序。
// 若保留后出现的，同一轮的「哪个候选被记为已试过」会随输入顺序变化，
// 而输入顺序在不同批次、不同并发度下并不稳定。
func TestDeduplicateKeepsFirstOccurrence(t *testing.T) {
	a := recWithHash(t, "cand-first", "same")
	b := recWithHash(t, "cand-second", "same")

	got := DeduplicateCandidates([]CandidateRecord{a, b})
	if got.Kept[0].Identity.CandidateID != "cand-first" {
		t.Fatalf("应保留先出现的 cand-first，实际 %s", got.Kept[0].Identity.CandidateID)
	}
}

// TestDeduplicateDoesNotMergeDifferentCandidates 是对照组：
// 内容不同的候选不能被合并，否则会丢掉真正的搜索空间。
func TestDeduplicateDoesNotMergeDifferentCandidates(t *testing.T) {
	var recs []CandidateRecord
	for i, h := range []string{"h1", "h2", "h3"} {
		recs = append(recs, recWithHash(t, "cand-"+string(rune('1'+i)), h))
	}
	got := DeduplicateCandidates(recs)
	if len(got.Kept) != 3 || len(got.Duplicates) != 0 {
		t.Fatalf("不同内容被合并了：kept=%d dup=%d", len(got.Kept), len(got.Duplicates))
	}
}

// TestDeduplicateSkipsEmptyHash 验证没有 candidate_hash 的候选既不去重也不丢。
//
// 空 hash 意味着「还没物化」。NewCandidateRecord 本身会拒绝空清单 hash，
// 所以这种记录只能来自反序列化或手工构造 —— 恰恰是最容易出错的地方。
// 把两个空 hash 的候选当成重复会直接吞掉一个真实候选。
func TestDeduplicateSkipsEmptyHash(t *testing.T) {
	a := recWithHash(t, "cand-1", "m1")
	b := recWithHash(t, "cand-2", "m2")
	a.CandidateHash = ""
	b.CandidateHash = ""

	got := DeduplicateCandidates([]CandidateRecord{a, b})
	if len(got.Kept) != 2 {
		t.Fatalf("空 hash 的候选被误判为重复：kept=%d", len(got.Kept))
	}
	if len(got.Duplicates) != 0 {
		t.Fatalf("空 hash 不应产生重复记录：%d", len(got.Duplicates))
	}
}

func ids(recs []CandidateRecord) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = r.Identity.CandidateID
	}
	return out
}

// ============================================================
// 2. 实验缓存：四元组任一变化必须 miss
// ============================================================

// TestExperimentCacheMissesWhenAnyQuadFieldChanges 逐一改变四元组每个维度，
// 每次都必须 miss。
//
// 只测「命中一次」是典型的假绿：一个只比较 candidate_hash 的实现
// 也能通过单个命中用例，却会在契约变更后返回过期结论。
func TestExperimentCacheMissesWhenAnyQuadFieldChanges(t *testing.T) {
	c := NewExperimentCache()
	base := fullQuad("cand-h", "contract-h", "env-h", "dataset-h")

	if err := c.Put(base, CachedExperiment{
		CandidateHash: "cand-h",
		Metrics:       map[string]float64{"latency_p99": 100},
		SourceRunID:   "run-orig",
	}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, ok := c.Lookup(base); !ok {
		t.Fatal("相同四元组应命中")
	}

	cases := []struct {
		name string
		q    optimizer.QuadHash
	}{
		{"候选变化", fullQuad("cand-h2", "contract-h", "env-h", "dataset-h")},
		{"契约变化", fullQuad("cand-h", "contract-h2", "env-h", "dataset-h")},
		{"环境变化", fullQuad("cand-h", "contract-h", "env-h2", "dataset-h")},
		{"数据变化", fullQuad("cand-h", "contract-h", "env-h", "dataset-h2")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := c.Lookup(tc.q); ok {
				t.Fatalf("%s 后仍然命中缓存（会把旧结论当新事实）", tc.name)
			}
		})
	}
}

// TestExperimentCacheIncompleteKeyNeverHits 验证不完整的四元组永不命中。
//
// QuadHash.Complete() 要求四项齐全。缺任一项意味着「无法证明条件相同」，
// 此时的正确行为是重跑（浪费一次实验），而不是错误命中（得到错误结论）。
func TestExperimentCacheIncompleteKeyNeverHits(t *testing.T) {
	c := NewExperimentCache()

	// 先放入一个完整键
	full := fullQuad("cand-h", "contract-h", "env-h", "dataset-h")
	if err := c.Put(full, CachedExperiment{CandidateHash: "cand-h"}); err != nil {
		t.Fatalf("Put: %v", err)
	}

	// 缺项的子集键必须 miss
	partials := []optimizer.QuadHash{
		{CandidateHash: "cand-h"},
		{CandidateHash: "cand-h", ContractHash: "contract-h"},
		{CandidateHash: "cand-h", ContractHash: "contract-h", EnvFingerprint: "env-h"},
		{},
	}
	for i, q := range partials {
		if _, ok := c.Lookup(q); ok {
			t.Fatalf("第 %d 个不完整键命中了缓存", i)
		}
	}
}

// TestExperimentCacheRejectsIncompletePut 验证写入不完整键直接报错。
//
// 静默接受的话，缓存里会积累永远查不到的条目 ——
// 表现为「明明存过却总是重跑」，排查成本极高。
func TestExperimentCacheRejectsIncompletePut(t *testing.T) {
	c := NewExperimentCache()
	if err := c.Put(optimizer.QuadHash{CandidateHash: "x"}, CachedExperiment{}); err == nil {
		t.Fatal("不完整键写入未被拒绝")
	}
}

// TestExperimentCacheNoFieldBoundaryCollision 验证长度前缀真正挡住了边界碰撞。
//
// 用简单分隔符拼接时：
//
//	CandidateHash="ab" + ContractHash="c"
//	CandidateHash="a"  + ContractHash="bc"
//
// 会拼出同一个键，导致不同实验条件错误命中同一缓存。
func TestExperimentCacheNoFieldBoundaryCollision(t *testing.T) {
	c := NewExperimentCache()
	q1 := fullQuad("ab", "c", "env", "ds")
	q2 := fullQuad("a", "bc", "env", "ds")

	if err := c.Put(q1, CachedExperiment{CandidateHash: "ab", SourceRunID: "run-1"}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, ok := c.Lookup(q2); ok {
		t.Fatal("字段边界错位导致假命中：不同实验条件命中了同一缓存")
	}
}

// ============================================================
// 3. 缓存条目必须保留原始实验证据，不能只存均值
// ============================================================

// TestExperimentCacheKeepsRawSamples 验证缓存条目带原始样本。
//
// 只存均值会让下游无法复算置信区间、无法重放统计结论 ——
// 而「缓存的结论能被信任」正是允许复用实验的前提。
func TestExperimentCacheKeepsRawSamples(t *testing.T) {
	c := NewExperimentCache()
	q := fullQuad("cand-h", "contract-h", "env-h", "dataset-h")
	entry := CachedExperiment{
		CandidateHash: "cand-h",
		Metrics:       map[string]float64{"latency_p99": 100},
		Samples:       map[string][]float64{"latency_p99": {98, 100, 102, 101}},
		SourceRunID:   "run-orig",
		ContractHash:  "contract-h",
	}
	if err := c.Put(q, entry); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, ok := c.Lookup(q)
	if !ok {
		t.Fatal("应命中")
	}
	if len(got.Samples["latency_p99"]) != 4 {
		t.Fatalf("原始样本丢失：%v", got.Samples)
	}
	if got.SourceRunID != "run-orig" {
		t.Fatalf("来源 run 丢失：%q", got.SourceRunID)
	}
	if got.ContractHash != "contract-h" {
		t.Fatalf("契约 hash 丢失：%q", got.ContractHash)
	}
}

// TestExperimentCacheLookupReturnsCopy 验证 Lookup 返回副本。
//
// 返回内部 map 的引用时，调用方随手改一下「顺手用」的字段
// 就污染了整个缓存，而污染在别处才暴露。
func TestExperimentCacheLookupReturnsCopy(t *testing.T) {
	c := NewExperimentCache()
	q := fullQuad("cand-h", "contract-h", "env-h", "dataset-h")
	if err := c.Put(q, CachedExperiment{
		CandidateHash: "cand-h",
		Metrics:       map[string]float64{"latency_p99": 100},
		Samples:       map[string][]float64{"latency_p99": {100}},
	}); err != nil {
		t.Fatalf("Put: %v", err)
	}

	first, _ := c.Lookup(q)
	first.Metrics["latency_p99"] = 999
	first.Samples["latency_p99"][0] = 999

	second, _ := c.Lookup(q)
	if second.Metrics["latency_p99"] != 100 {
		t.Fatalf("调用方修改污染了缓存（Metrics）: %v", second.Metrics["latency_p99"])
	}
	if second.Samples["latency_p99"][0] != 100 {
		t.Fatalf("调用方修改污染了缓存（Samples）: %v", second.Samples["latency_p99"][0])
	}
}

// TestExperimentCachePutIsIdempotent 验证同键重复写入不报错且不改变内容。
func TestExperimentCachePutIsIdempotent(t *testing.T) {
	c := NewExperimentCache()
	q := fullQuad("cand-h", "contract-h", "env-h", "dataset-h")
	e := CachedExperiment{CandidateHash: "cand-h", Metrics: map[string]float64{"m": 1}}
	if err := c.Put(q, e); err != nil {
		t.Fatalf("第一次 Put: %v", err)
	}
	if err := c.Put(q, e); err != nil {
		t.Fatalf("重复 Put 应幂等: %v", err)
	}
	if got, _ := c.Lookup(q); got.Metrics["m"] != 1 {
		t.Fatalf("重复写入改变了内容: %v", got.Metrics)
	}
}

// ============================================================
// 4. 缓存命中计数（供 ② 回传与预算判断）
// ============================================================

// TestExperimentCacheHitDoesNotConsumeExperiment 是本特性的核心语义：
// 命中缓存不消耗实验次数。
//
// 预算层据此把「候选已完成」与「消耗了一次实验」区分开。
// 若实现里把命中当成消耗，用户会看到「配额用完了但一个实验都没跑」。
func TestExperimentCacheHitDoesNotConsumeExperiment(t *testing.T) {
	c := NewExperimentCache()
	q := fullQuad("cand-h", "contract-h", "env-h", "dataset-h")
	if err := c.Put(q, CachedExperiment{CandidateHash: "cand-h"}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, ok := c.Lookup(q); !ok {
		t.Fatal("应命中")
	}
	if c.ExperimentsConsumed() != 0 {
		t.Fatalf("命中缓存不该消耗实验次数，实际 %d", c.ExperimentsConsumed())
	}
	if c.HitCount() != 1 {
		t.Fatalf("命中计数应为 1，实际 %d", c.HitCount())
	}
	if c.MissCount() != 0 {
		t.Fatalf("未命中计数应为 0，实际 %d", c.MissCount())
	}
}

// TestExperimentCacheCountsMisses 验证未命中被计数（含不完整键）。
func TestExperimentCacheCountsMisses(t *testing.T) {
	c := NewExperimentCache()
	if _, ok := c.Lookup(fullQuad("a", "b", "c", "d")); ok {
		t.Fatal("空缓存不应命中")
	}
	if _, ok := c.Lookup(optimizer.QuadHash{}); ok {
		t.Fatal("不完整键不应命中")
	}
	if c.MissCount() != 2 {
		t.Fatalf("未命中计数应为 2，实际 %d", c.MissCount())
	}
}

// ============================================================
// 5. 跨任务复用：来源必须可追溯
// ============================================================

// TestCachedExperimentSourceRecorded 验证缓存条目记录了来源 run。
//
// 跨任务复用实验事实是允许的（四元组完全相同即为同一实验），
// 但当前任务的报告里必须能指出「这条数据来自哪次历史实验」——
// 否则用户会以为是本次跑的。
func TestCachedExperimentSourceRecorded(t *testing.T) {
	c := NewExperimentCache()
	q := fullQuad("cand-h", "contract-h", "env-h", "dataset-h")
	if err := c.Put(q, CachedExperiment{
		CandidateHash: "cand-h",
		SourceRunID:   "run-from-2025-11",
		SourceTaskID:  "task-old",
	}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, _ := c.Lookup(q)
	if got.SourceRunID == "" || got.SourceTaskID == "" {
		t.Fatalf("来源不可追溯: run=%q task=%q", got.SourceRunID, got.SourceTaskID)
	}
	if !strings.Contains(got.SourceRunID, "2025-11") {
		t.Fatalf("来源 run 被改写: %q", got.SourceRunID)
	}
}

// ============================================================
// 6. 并发安全（缓存被多个组并行访问）
// ============================================================

// TestExperimentCacheConcurrentAccess 验证并发读写不 panic、不丢数据。
//
// 必须配 -race 跑：普通的并发测试在没有 race detector 时
// 对 map 并发写的检测几乎无效（可能几百次里才 panic 一次）。
func TestExperimentCacheConcurrentAccess(t *testing.T) {
	c := NewExperimentCache()
	const n = 32

	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			q := fullQuad("cand-"+string(rune('a'+i%8)), "contract", "env", "ds")
			if err := c.Put(q, CachedExperiment{
				CandidateHash: q.CandidateHash,
				Metrics:       map[string]float64{"m": float64(i)},
			}); err != nil {
				t.Errorf("Put: %v", err)
			}
			_, _ = c.Lookup(q)
			_ = c.HitCount()
			_ = c.MissCount()
			_ = c.Keys()
		}(i)
	}
	wg.Wait()

	// 8 个不同候选 ⇒ 恰好 8 个键
	if got := len(c.Keys()); got != 8 {
		t.Fatalf("并发写入后应有 8 个键，实际 %d", got)
	}
}

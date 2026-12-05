package agent

import (
	"testing"

	"rsi-platform/internal/benchmark"
)

// 本文件是「四元组接入实验记忆」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §9；codex 评审风险三
//
// 现状：agent 的 tested map 用 configKey（只含配置内容）判重。
//
// 漏洞：同一个配置在不同「契约 / 环境 / 数据集」下结果完全不同，
// 却因为配置内容一样而被当成「已测过」直接跳过。
//
// 真实后果：
//   - 契约收紧正确性规则后，旧候选的「通过」结论已不成立，
//     但配置没变 → 跳过 → 报告里出现一个站不住的结论
//   - 换了机器（CPU/内核不同）→ 性能数字不可比 → 仍当作已测
//   - 数据集版本变了 → 吞吐不可比 → 仍当作已测
//
// 这些都不报错，只让报告出现「看起来很好但站不住」的结论。
//
// 本 PR 把 tested 的键从「配置键」换成「四元组键」。

// TestExperimentMemoKeysByQuadHash 钉住：记忆键必须包含四元组全部四项。
func TestExperimentMemoKeysByQuadHash(t *testing.T) {
	m := newExperimentMemo("contract-v1", "env-A", "dataset-1")

	cfg := map[string]interface{}{"workers": 4}
	m.MarkTested(cfg)

	if !m.IsTested(cfg) {
		t.Fatal("同条件下应命中")
	}

	// 换契约 → 不应命中
	m2 := newExperimentMemo("contract-v2", "env-A", "dataset-1")
	if m2.IsTested(cfg) {
		t.Error("契约变化后不应命中旧记录（旧结论可能已不成立）")
	}

	// 换环境 → 不应命中
	m3 := newExperimentMemo("contract-v1", "env-B", "dataset-1")
	if m3.IsTested(cfg) {
		t.Error("环境变化后不应命中（性能数字不可比）")
	}

	// 换数据集 → 不应命中
	m4 := newExperimentMemo("contract-v1", "env-A", "dataset-2")
	if m4.IsTested(cfg) {
		t.Error("数据集变化后不应命中（吞吐不可比）")
	}
}

// TestExperimentMemoSameConfigDifferentMeta 钉住：核心场景。
//
// 这正是不做四元组的后果：契约收紧后，旧候选的通过结论已不成立，
// 但配置没变，就被当成「已测过」跳过了。
func TestExperimentMemoSameConfigDifferentMeta(t *testing.T) {
	cfg := map[string]interface{}{"pool_size": 10}

	// 契约 v1 下测过
	v1 := newExperimentMemo("contract-v1", "env-A", "ds-1")
	v1.MarkTested(cfg)

	// 契约升级到 v2（比如正确性规则收紧）
	v2 := newExperimentMemo("contract-v2", "env-A", "ds-1")

	if v2.IsTested(cfg) {
		t.Error("契约升级后同一配置必须重测 —— 旧结论不再适用")
	}
}

// TestExperimentMemoResumeKeepsSameContract 钉住：同契约续跑应命中（避免重复烧预算）。
//
// 这是相反方向：只要四元组完全一致，续跑就不该重测。
// 否则每次续跑都从头跑一遍，预算很快烧光。
func TestExperimentMemoResumeKeepsSameContract(t *testing.T) {
	cfg := map[string]interface{}{"workers": 8}

	m := newExperimentMemo("contract-v1", "env-A", "ds-1")
	m.MarkTested(cfg)

	// 模拟续跑：同条件重建
	resumed := newExperimentMemoFromKeys("contract-v1", "env-A", "ds-1", m.Keys())

	if !resumed.IsTested(cfg) {
		t.Error("同契约续跑应命中已测记录（避免重复烧预算）")
	}
}

// TestExperimentMemoEmptyMetaUsesDegradedKey 钉住：元信息缺失时用降级键。
//
// 这与 optimizer.QuadHash 的严格模式**刻意不同**：
//
//   - QuadHash.CacheKey()：缺项返回空串（禁止复用实验结果）
//   - memo.quadKey()：缺项用 "?" 占位（同 run 内仍去重）
//
// 为什么本次要区别对待：
// memo 只服务于「同一趟运行内不重复测同一配置」。若元信息缺失就完全不缓存，
// 同一配置会被反复测 —— 直接浪费预算，比「误命中」更糟。
//
// 而「实验结果跨实验复用」是另一回事（§9 独立复验），那里必须严格。
//
// 保底仍然成立：**有值的维度发生变化时，降级键也会变化**，
// 所以契约/环境/数据集只要提供了值，变化就不会误命中。
func TestExperimentMemoEmptyMetaUsesDegradedKey(t *testing.T) {
	cfg := map[string]interface{}{"workers": 4}

	// 全部缺失：仍应能去重（同 run 内不重复测）
	m := newExperimentMemo("", "", "")
	m.MarkTested(cfg)
	if !m.IsTested(cfg) {
		t.Error("元信息全缺失时应降级为可用（同 run 内去重），不应完全失效")
	}

	// 只给契约：换契约仍不命中
	a := newExperimentMemo("contract-v1", "", "")
	a.MarkTested(cfg)
	b := newExperimentMemo("contract-v2", "", "")
	if b.IsTested(cfg) {
		t.Error("契约有值且变化时不应命中")
	}
}

// TestExperimentMemoNilSafe 钉住：nil memo 不 panic。
//
// 现有大量测试不关心四元组，强制都传会让几十个测试要改。
func TestExperimentMemoNilSafe(t *testing.T) {
	var m *experimentMemo

	m.MarkTested(map[string]interface{}{"a": 1}) // 不应 panic
	if m.IsTested(map[string]interface{}{"a": 1}) {
		t.Error("nil memo 不应命中任何配置")
	}
	if len(m.Keys()) != 0 {
		t.Error("nil memo 的 Keys 应为空")
	}
}

// TestExperimentMemoMultipleConfigs 钉住：能记住多个配置。
func TestExperimentMemoMultipleConfigs(t *testing.T) {
	m := newExperimentMemo("c1", "e1", "d1")

	cfgs := []map[string]interface{}{
		{"workers": 2},
		{"workers": 4},
		{"workers": 8},
	}
	for _, cfg := range cfgs {
		m.MarkTested(cfg)
	}

	for _, cfg := range cfgs {
		if !m.IsTested(cfg) {
			t.Errorf("配置 %v 应命中", cfg)
		}
	}

	if len(m.Keys()) != 3 {
		t.Errorf("应记住 3 个键，实际 %d", len(m.Keys()))
	}
}

// TestExperimentMemoOrderInsensitive 钉住：配置字段顺序不影响判重。
//
// 同一组参数用不同顺序构造的 map，必须视为同一个配置。
// 否则去重失效，同一配置被反复测试浪费预算。
func TestExperimentMemoOrderInsensitive(t *testing.T) {
	m := newExperimentMemo("c1", "e1", "d1")

	a := map[string]interface{}{"workers": 4, "batch": 100}
	b := map[string]interface{}{"batch": 100, "workers": 4}

	m.MarkTested(a)

	if !m.IsTested(b) {
		t.Error("字段顺序不同的同一配置应视为相同")
	}
}

// TestExperimentMemoFromRunSpec 钉住：能从 RunSpec 构造四元组元信息。
//
// 为什么用 RunSpec 的现有字段而不是新增概念——
//
// 平台目前没有独立的「契约版本 / 环境指纹 / 数据集版本」概念。
// 硬造三个新字段会让所有 Runner 构造点都要改，且它们大多拿不到真实值。
//
// 用现有字段做代理：
//   - TaskID        → 契约版本代理（同一任务内契约不变，换任务即换条件）
//   - AdapterVersion→ 环境代理（Adapter 版本变了，执行语义就变了）
//   - ProgramID     → 数据集代理（不同程序输入不同）
//
// 这不是最终方案，但比「完全不做四元组」安全得多：
// 至少换任务时不会错误复用上一个任务的结论。
func TestExperimentMemoFromRunSpec(t *testing.T) {
	spec := benchmark.RunSpec{
		TaskID:         "task-1",
		AdapterVersion: "1.2.0",
		ProgramID:      "prog-1",
	}

	m := newExperimentMemoFromSpec(spec)
	if m == nil {
		t.Fatal("应从 RunSpec 构造出 memo")
	}

	cfg := map[string]interface{}{"workers": 4}
	m.MarkTested(cfg)

	if !m.IsTested(cfg) {
		t.Error("同 RunSpec 下应命中")
	}

	// 换任务 → 契约可能不同 → 不命中
	spec2 := spec
	spec2.TaskID = "task-2"
	if newExperimentMemoFromSpec(spec2).IsTested(cfg) {
		t.Error("换任务后不应命中（契约可能已变）")
	}

	// 换 Adapter 版本 → 执行语义变了 → 不命中
	spec3 := spec
	spec3.AdapterVersion = "2.0.0"
	if newExperimentMemoFromSpec(spec3).IsTested(cfg) {
		t.Error("Adapter 版本变化后不应命中")
	}
}

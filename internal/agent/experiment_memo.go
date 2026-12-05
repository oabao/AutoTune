package agent

import (
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件实现 experimentMemo：用四元组键替代配置键做实验记忆。
//
// 设计依据：docs/design/evolution-core-flow-design.md §9；codex 评审风险三
//
// 解决什么问题——
//
// agent 主循环用 tested map 记录「哪些配置已测过」，键是 configKey（只含配置内容）。
// 这个判断在单次运行内是对的，但跨契约/环境/数据集就错了：
//
//	同一个配置在「契约 v1」下通过正确性验证，
//	契约升级到 v2（规则收紧）后，旧结论已不成立。
//	但配置内容没变 → tested 命中 → 直接跳过 → 从不重测。
//
// 结果：报告里出现一个「基于已失效契约」的结论，而且不报错。
// 这是最隐蔽的一类错误 —— 结论看起来很好，但它站不住。
//
// 换机器、换数据集同理：性能/吞吐数字不可比，但被判为「已测过」。
//
// 本文件把键从「配置键」换成「四元组键」：
// candidate + contract + env + dataset，任一不同即视为新实验。

// experimentMemo 记录已测过的实验（按四元组键）。
//
// nil 安全：现有大量测试与调用点不关心四元组，强制都传会让几十个测试要改。
// nil 时 IsTested 恒为 false（不命中），MarkTested 是 no-op。
type experimentMemo struct {
	contractHash   string
	envFingerprint string
	datasetVersion string
	// keys 是已测过的四元组键集合
	keys map[string]bool
}

// newExperimentMemo 创建记忆表。
func newExperimentMemo(contractHash, envFingerprint, datasetVersion string) *experimentMemo {
	return &experimentMemo{
		contractHash:   contractHash,
		envFingerprint: envFingerprint,
		datasetVersion: datasetVersion,
		keys:           make(map[string]bool),
	}
}

// newExperimentMemoFromKeys 用已有键集合恢复（续跑用）。
//
// 续跑时必须保留已测记录：否则每次都从头跑，预算很快烧光。
func newExperimentMemoFromKeys(contractHash, envFingerprint, datasetVersion string, keys []string) *experimentMemo {
	m := newExperimentMemo(contractHash, envFingerprint, datasetVersion)
	for _, k := range keys {
		m.keys[k] = true
	}
	return m
}

// quadKey 生成某个配置在当前四元组下的键。
//
// 降级策略（与 optimizer.QuadHash 严格模式不同，原因见下）：
//
//   - 四项齐全 → 用完整四元组键（严格：跨契约/环境/数据集不命中）
//   - 元信息部分缺失 → 用**已有的项**组装降级键，缺失项标记为 "?"

// 为什么不直接用 QuadHash.CacheKey() 的「缺项返回空串」：
//
// 那是给**实验缓存复用**用的（§9 独立复验场景），缺项绝不能复用。
// 但这里的 memo 是「同一趟运行的记忆表」，作用只是避免在
// 同一 run 内重复测同一个配置。若元信息缺失就完全不缓存，
// 同一配置会被反复测——直接浪费预算，比「误命中」更糟。
//
// 折中：降级键仍包含已有的元信息项，因此
//   - 同 run 内不会重复测（保住核心功能）
//   - 契约/环境/数据集任一项**有值时**变化仍会导致不命中（保住安全）
//   - 缺失的项用 "?" 占位，明确表达「这一维未知」
func (m *experimentMemo) quadKey(cfg map[string]interface{}) string {
	if m == nil {
		return ""
	}
	contract := m.contractHash
	if contract == "" {
		contract = "?"
	}
	env := m.envFingerprint
	if env == "" {
		env = "?"
	}
	dataset := m.datasetVersion
	if dataset == "" {
		dataset = "?"
	}
	q := optimizer.NewQuadHash(cfg, contract, env, dataset)
	return q.CacheKey()
}

// MarkTested 记录某个配置已测过。
func (m *experimentMemo) MarkTested(cfg map[string]interface{}) {
	if m == nil {
		return
	}
	k := m.quadKey(cfg)
	if k == "" {
		// 四元组不完整：不记录。
		// 记录的话 IsTested 也会因空串不一致而判不中，
		// 但更干净的做法是根本不写，避免 keys 里堆积无效项。
		return
	}
	m.keys[k] = true
}

// Untest 撤回「已测」标记（应用配置失败时用）。
//
// 与 MarkTested 对称：配置从未真正被测过，标记必须撤掉，
// 否则本轮后续轮次与续跑都会跳过它。
func (m *experimentMemo) Untest(cfg map[string]interface{}) {
	if m == nil {
		return
	}
	k := m.quadKey(cfg)
	if k == "" {
		return
	}
	delete(m.keys, k)
}

// IsTested 判断某个配置在当前四元组下是否已测过。
func (m *experimentMemo) IsTested(cfg map[string]interface{}) bool {
	if m == nil {
		return false
	}
	k := m.quadKey(cfg)
	if k == "" {
		// 四元组不完整 → 无法证明条件相同 → 不命中
		return false
	}
	return m.keys[k]
}

// Keys 返回所有已测键（用于落检查点）。
func (m *experimentMemo) Keys() []string {
	if m == nil {
		return nil
	}
	out := make([]string, 0, len(m.keys))
	for k := range m.keys {
		out = append(out, k)
	}
	return out
}

// newExperimentMemoFromSpec 从 RunSpec 构造记忆表。
//
// 字段映射（平台目前没有独立的契约/环境/数据集概念，用现有标识做代理）：
//
//	TaskID         → 契约版本代理（同一任务内契约不变，换任务即换条件）
//	AdapterVersion → 环境代理（Adapter 版本变了，执行语义就变了）
//	ProgramID      → 数据集代理（不同程序输入不同）
//
// 这不是最终方案 —— 真正的契约哈希应该来自契约对象，
// 环境指纹应该来自 OS/内核/依赖版本，数据集版本应该来自数据集声明。
// 但比「完全不做四元组」安全得多：至少换任务时不会错误复用上一个任务的结论。
//
// 待契约与环境模型落地后替换此处映射（见设计文档 §7.2）。
func newExperimentMemoFromSpec(spec benchmark.RunSpec) *experimentMemo {
	return newExperimentMemo(
		spec.TaskID,         // 契约版本代理
		spec.AdapterVersion, // 环境代理
		spec.ProgramID,      // 数据集代理
	)
}

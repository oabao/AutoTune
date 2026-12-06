package adapter

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// 本文件承载「参数实验结束后恢复用户工程文件」的契约（D03 §3.3 原则二的安全阀）。
//
// 背景（真机事故）：部分适配器把候选配置直接写进用户工程的声明文件
// （Rust 改写 Cargo.toml 的 [profile.release]，还会留一份 <file>.rsi-orig 备份）。
// 适配器的 ApplyConfiguration 会存快照、RollbackConfig 能恢复，但**此前没有任何调用方**：
//   - 候选之间不回滚 → 下一个候选在被污染的工程文件上应用配置（基线不可信）；
//   - 任务结束/失败/取消后不回滚 → 用户的仓库被永久改写成某个候选的 profile，
//     用户毫不知情（事故现象：lto="fat" / codegen-units=1 / strip=true 被留在仓库里）。
//
// 因此这里提供三样东西：
//   1. ConfigRollbacker —— 适配器的可选能力接口（不改动 Adapter 必需方法集）；
//   2. RollbackTracker  —— 一次任务内的回滚累计器（供 Run 结束统一告知用户）；
//   3. 统一文案           —— 「已恢复被修改的工程文件 / 恢复失败，请检查 *.rsi-orig」。
//
// N32 P0-2 之后本文件还多了第四件事：**核验**（rollback_verify.go）。
// 前两件事回答「适配器说它回滚了没有」，第四件回答「按事实看环境恢复了没有」——
// 后者才是能拿去做评价资格判定的那一半事实。

// ConfigRollbacker 是 Adapter 的可选能力：撤销 ApplyConfiguration 对用户工程文件的改写。
//
// 只改内存/环境变量的适配器不需要实现；实现了就必须保证幂等
// （无快照时返回 rolled_back=false，可重复调用）。
type ConfigRollbacker interface {
	RollbackConfig(ctx *Context) (*Result, error)
}

// RollbackOutcome 是一次回滚的结构化结果。
type RollbackOutcome struct {
	// Supported 表示该适配器是否具备回滚能力（false 时应视为「无需回滚」）。
	Supported bool
	// RolledBack 表示是否真的撤销了改动（无快照时为 false）。
	RolledBack bool
	// RestoredFiles 是被恢复的工程文件（绝对路径），用于向用户展示。
	RestoredFiles []string
}

// RollbackConfiguration 调用适配器的回滚能力；未实现时返回 Supported=false 且不报错。
//
// 参数类型是 any 而不是 Adapter：
//
//	只用到 RollbackConfig 一个方法，套上全量 Adapter 接口会迫使
//	所有调用方（含测试夹具）实现十几个无关方法才能验一次回滚。
//	运行时用类型断言取 ConfigRollbacker，未实现时返回 Supported=false ——
//	与「不需要回滚」的语义一致。
func RollbackConfiguration(a any, ctx *Context) (RollbackOutcome, error) {
	out := RollbackOutcome{}
	rb, ok := a.(ConfigRollbacker)
	if !ok {
		return out, nil
	}
	out.Supported = true
	res, err := rb.RollbackConfig(ctx)
	if err != nil {
		return out, err
	}
	if res == nil {
		return out, nil
	}
	if res.Status != StatusSuccess {
		msg := strings.TrimSpace(res.Error)
		if msg == "" {
			msg = "适配器返回失败状态"
		}
		return out, fmt.Errorf("%s", msg)
	}
	if b, ok := res.Data["rolled_back"].(bool); ok {
		out.RolledBack = b
	}
	out.RestoredFiles = restoredFilesOf(res.Data)
	return out, nil
}

// restoredFilesOf 从回滚结果里收集被恢复的工程文件路径。
//
// 约定：适配器把「被恢复的文件列表」放在 Data 里以 restored_ 开头的键下
// （当前是 restored_cargo_toml: []string）。这里按约定取值而不写死键名，
// 后续新增语言适配器（pom.xml / go.mod …）无需改本函数。
func restoredFilesOf(data map[string]interface{}) []string {
	if data == nil {
		return nil
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		if strings.HasPrefix(k, "restored_") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		switch v := data[k].(type) {
		case []string:
			out = append(out, v...)
		case string:
			if strings.TrimSpace(v) != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

// RollbackTracker 累计「一次任务内」的回滚情况，供任务结束时统一报告。
//
// 零值可用（内部 map/slice 懒初始化）；并发安全（Rollback 可能来自实验循环与 defer 两处）。
type RollbackTracker struct {
	mu    sync.Mutex
	files map[string]struct{}
	errs  []string
	// last 是**最近一次**回滚的核验结论（N32 P0-2）。
	//
	// 为什么要有它：历史上的 RollbackTracker 只累计「恢复了哪些文件」和
	// 「哪些回滚报错」，也就是说上层能读到的全部事实都是**适配器自述**。
	// 一次「适配器报成功但什么都没恢复」的回滚，在上层看来与真回滚完全一致。
	//
	// last 让「结论」也能被上层读到（Last()），从而可以判资格 ——
	// 而 files/errs 继续承担面向用户的文案职责，两者职责不同。
	last RollbackAssessment
	// seen 标记是否真的评估过（区分「零值」与「评估结论是空的」）。
	seen bool
}

// Reset 清空累计状态（每次 Run 开始时调用，避免复用同一实例时串台）。
func (t *RollbackTracker) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.files = nil
	t.errs = nil
	t.last = RollbackAssessment{}
	t.seen = false
	t.mu.Unlock()
}

// Last 返回最近一次回滚的核验结论；从未评估过时返回零值（Verdict 为空串）。
//
// 供上层判「这份结果有没有评价资格」。零值调用方必须当作「没有事实」处理，
// 不能当成「核验通过」—— Verdict 为空串时 Eligible() 返回 false 正是为此。
func (t *RollbackTracker) Last() RollbackAssessment {
	if t == nil {
		return RollbackAssessment{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.seen {
		return RollbackAssessment{}
	}
	return t.last
}

// Rollback 执行一次回滚，累计结果，并**返回本次回滚的错误**（适配器不支持 / 未出错时为 nil）。
//
// # 为什么返回值不能省（真实数据可信度问题）
//
// 历史实现返回 void，错误只累计进 t.errs 供任务结束时汇总。这在**收尾**场景是对的
// ——回滚是收尾动作，不能让原本成功的任务变成失败。
//
// 但在**候选循环里**它是错的：适配器改写工程文件后（rust 改 Cargo.toml / csharp 写
// runtimeconfig.json / php 写 ini / js 的 bundle 产物），一旦回滚失败，工程就停留在
// 「上一个候选」的状态。此时循环继续，后续每个候选都在脏工程上测量，而基线来自原始工程
// ⇒ 所有后续指标系统性偏移，分类（VALID / PARETO_OPTIMAL）全假；而报错只在任务结束
// 才出现，那时报告已经生成 —— 典型的「有数、有结论、报错在最后」。
//
// 所以改为返回错误，**由调用方按场景决定**：
//   - 任务收尾处（defer）：忽略返回值，保持「回滚失败不判任务失败」的原语义；
//   - 候选循环中：立即中止并 emit（脏工程上的测量没有意义）。
//
// 其余约定不变：
//   - 适配器不支持回滚 → no-op，返回 nil，不记错误；
//   - 多次调用安全：适配器侧无快照时不会重复改动文件。
//
// # N32 P0-2：这里补上了「核验」
//
// 上面的历史论证都在回答「回滚失败了要不要中止」，却漏了一个更根本的缺口：
// **回滚到底有没有真的成功，本函数从未核对过**。它原来只做 `if err != nil`
// —— 一个适配器返回 `Status: success` 而实际什么都没恢复时，
// 本函数会把「已恢复被修改的工程文件：<path>」写进面向用户的文案，
// 用户于是相信自己的仓库是干净的。这是比「回滚失败被忽略」更坏的一类问题：
// 失败至少还留了一条告警，假成功什么都不留。
//
// 现在每种情形都落到 RollbackAssessment.Verdict 上（映射见 rollback_verify.go），
// 并且**返回值语义按结论细化**：
//
//	| Verdict                              | 返回值 | 理由 |
//	|--------------------------------------|-------|------|
//	| NotAttempted                         | nil   | 无能力 = 未改动环境 |
//	| Verified / VerifiedNoop              | nil   | 已恢复 |
//	| FailedNoState                        | nil   | **证明**未改动 ⇒ 环境干净，可继续下一个候选（设计表第 2 行） |
//	| Unverified                           | nil   | 没有证据表明环境脏；「没核验」不足以中止整批实验 |
//	| FailedUnknown                        | err   | 状态未知，后续测量不可信 |
//	| FailedDirty                          | err   | 有证据表明仍是候选状态，后续测量必然系统性偏移 |
//
// 「Unverified 返回 nil」这条是刻意的，也是最容易改错的一条：
// 当前绝大多数适配器都没有核验能力，若让 Unverified 也中止，
// 等于把所有适配器都拒掉（N32 风险 R3）。它剥夺的是**资格**，不是**执行**。
//
// defer 收尾处仍然忽略返回值 ⇒「回滚失败不判任务失败」的语义不变；
// 变的是「假成功」不再存在的 —— 它会以 FailedDirty 的形式被上层看到。
func (t *RollbackTracker) Rollback(a Adapter, ctx *Context) error {
	if t == nil {
		return nil
	}
	out, as, err := AssessRollback(a, ctx)
	t.mu.Lock()
	// 结论**无条件**记录，包括 NotAttempted：上层用 Last().Eligible() 判资格，
	// 「适配器没有回滚能力」是有资格的情形（未改动环境），
	// 若在这里提前 return，Last() 会退化成零值 ⇒ Eligible=false ⇒
	// 所有纯参数化适配器的结果都被判不可评价。这是最容易写错的一处。
	t.last = as
	t.seen = true
	if len(out.RestoredFiles) > 0 {
		if t.files == nil {
			t.files = make(map[string]struct{}, len(out.RestoredFiles))
		}
		for _, f := range out.RestoredFiles {
			t.files[f] = struct{}{}
		}
	}
	// 只有「回滚函数真的报错、且该错误有处置价值」时才累计进 errs。
	// FailedNoState 例外：它证明环境未改动，把它写进「请检查 *.rsi-orig
	// 备份并人工恢复」的告警里会让用户去做一次没必要的修复。
	if err != nil && as.Verdict != RollbackFailedNoState {
		t.errs = append(t.errs, err.Error())
	}
	t.mu.Unlock()

	if !out.Supported {
		return nil
	}
	switch as.Verdict {
	case RollbackFailedNoState:
		// 回滚报错但核验证明环境与实验前一致：不中止、不告警为需人工恢复。
		// 依据设计 §1.1 第 2 行「回滚失败但可证明未改动外部状态 ⇒ 保留，可进评价」。
		return nil
	case RollbackFailedDirty:
		// 假成功（或失败且确认未恢复）：必须让候选循环停下来。
		// 这里返回的错误不是回滚函数的错误（err 可能为 nil），
		// 而是核验结论 —— 上层文案会明确指向「环境仍为候选状态」。
		return fmt.Errorf("%s", as.Reason)
	}
	return err
}

// Message 返回面向用户的一段汇总文案；没有任何需要报告的内容时返回空串。
//
// 只在「真的动过工程文件」或「回滚有问题」时才返回文案：
// 纯内存配置的回滚对用户不可见，不该刷事件。
//
// N32 P0-2：文案里补了**核验结论**。这一点不能省 ——
// 「已恢复被修改的工程文件：X」是适配器的自述，加了核验之后
// 用户需要能分辨「已核对确认恢复」与「适配器说它恢复了」。
// 把两者写成同一句话，就等于用一句真话承担了两句不同强度的断言。
func (t *RollbackTracker) Message() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	files := make([]string, 0, len(t.files))
	for f := range t.files {
		files = append(files, f)
	}
	errs := append([]string(nil), t.errs...)
	as := t.last
	seen := t.seen
	t.mu.Unlock()
	if len(files) == 0 && len(errs) == 0 && !seen {
		return ""
	}
	sort.Strings(files)
	parts := make([]string, 0, 3)
	if len(files) > 0 {
		parts = append(parts, "已恢复被修改的工程文件："+strings.Join(files, ", "))
	}
	if len(errs) > 0 {
		parts = append(parts, fmt.Sprintf(
			"恢复被修改的工程文件失败：%s；请检查工程目录下的 *.rsi-orig 备份并人工恢复",
			strings.Join(errs, "; ")))
	}
	// 结论提示与上面的 errs 并存，但避免把同一个错误说两遍：
	// 回滚函数报错的那几种结论已经由上面的告警覆盖。
	switch as.Verdict {
	case RollbackUnverified, RollbackFailedDirty:
		if note := rollbackVerdictNote(as); note != "" {
			parts = append(parts, note)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "；")
}

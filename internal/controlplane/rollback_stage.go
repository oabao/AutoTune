package controlplane

import (
	"context"
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ④-4c：配置应用后的回滚与**回滚核验**。
//
// 依据：用户拍板（docs/archive/superseded/phase-4-consensus.md §1.1）
//
// 用户拍板的核心：
//
//	**保留原始指标，但禁止进入有效评价 + 隔离 Worker 实例。**
//
// 不做「失败就丢掉结果」——那会因一次清理问题废掉本来有效的数据。
// 正确做法是**保留事实、剥夺资格**。
//
// 为什么要「核验」而不只是「调用回滚」——
//
//	调用回滚成功 ≠ 环境真的恢复了。
//	适配器可能返回 success 而实际没恢复（它自己的 bug）、
//	也可能恢复了配置但留下了临时文件（残留）。
//	核验要回答的是「现在这个环境还能不能用于下一次实验」，
//	而不是「回滚函数有没有报错」。
//
//	这是回滚实现最常见的 bug 形态：每个环节都报成功，
//	只有最后按事实核对才能发现环境还是脏的。

// RollbackReport 是一次回滚的完整报告。
//
// 与 adapter.RollbackOutcome 的区别：
//
//	那个是**适配器侧**的视图（Supported / RolledBack / RestoredFiles），
//	回答「适配器做了什么」。
//	本结构是**控制面侧**的视图，回答「现在能不能继续用这个环境」——
//	多出 Verified（是否核验通过）与 RequiresIsolation（是否要隔离实例）。
//	两者不合并：合并会让「适配器说自己成功了」直接等于「环境安全了」，
//	而这两件事必须分开判断。
type RollbackReport struct {
	// Attempted 表示是否真的尝试了回滚。
	//
	// 适配器不支持回滚时为 false —— 那是能力声明，不是故障。
	Attempted bool `json:"attempted"`
	// Succeeded 表示回滚函数是否报成功。
	Succeeded bool `json:"succeeded"`
	// Verified 表示核验是否确认环境已恢复。
	//
	// 与 Succeeded 分开：回滚报成功但核验失败是最危险的情形，
	// 每个环节都「成功」，只有核验能发现问题。
	Verified bool `json:"verified"`
	// VerifiedNoop 表示适配器**显式声明**「本次回滚幂等且可证明无状态变更」。
	//
	// 这是唯一允许「Succeeded 但 Verified=false 仍可评价」的情形
	// （codex 评审：判可评价必须基于能力契约，不能由 any 类型隐式推断）。
	// 声明来源是适配器自己的能力位，不是控制面的猜测。
	VerifiedNoop bool `json:"verified_noop"`
	// RequiresIsolation 表示该 Worker/Adapter 实例必须被隔离，
	// 后续实验不得继续使用。
	RequiresIsolation bool `json:"requires_isolation"`
	// CandidateProblem 表示这是候选内容的问题。
	//
	// 回滚失败**永远**不是候选问题：它是清理环节的问题，
	// 根因可能是适配器的回滚实现有 bug。判成候选问题会让
	// ③ 换掉一个好候选。
	CandidateProblem bool `json:"candidate_problem"`
	// Reason 是给人看的中文原因。
	Reason string `json:"reason,omitempty"`
	// RestoredFiles 是被恢复的文件（供展示）。
	RestoredFiles []string `json:"restored_files,omitempty"`
}

// RollbackVerifier 是可核验回滚的适配器能力。
//
// N32 P0-2：接口定义已**下沉到 internal/adapter**（rollback_verify.go），
// 这里保留类型别名以维持源码兼容。为什么要下沉：
//
//	接口原来定义在本文件 —— 那是**消费方**。实现者（各 Language Adapter）
//	要反向 import controlplane 才能拿到接口名，依赖方向被倒过来；
//	而本文件所在链路是 23 节点死路径（N32 已确认），
//	于是「全库零实现者」成了稳定状态：没人会为一个跑不到的接口
//	去给自己的适配器加方法。与 N4 的 DependencyObserver 是同一个病，修法相同。
//
// 别名而不是新类型：用了 `=`，`controlplane.RollbackVerifier` 与
// `adapter.RollbackVerifier` 是**同一个类型**，既有实现与类型断言
// （含测试夹具）无需任何改动即可继续工作。
type RollbackVerifier = adapter.RollbackVerifier

// RollbackConfigNoopDeclarer 是「回滚无状态变更」的能力契约。
//
// 用途：某些适配器根本没有可恢复的状态（纯内存配置、纯环境变量），
// 它们的回滚天然是空操作。对这类适配器强制要求核验接口是过严的 ——
// 但**放宽必须由适配器自己声明**，不能由控制面猜。
//
// 这是 codex 评审的结论：可评价资格要基于能力契约，
// 不能由 `any` 的多重类型断言隐式推断。
//
// N32 P0-2：定义已下沉到 internal/adapter，此处保留别名（理由同上）。
type RollbackConfigNoopDeclarer = adapter.RollbackConfigNoopDeclarer

// ConfigApplier 是配置回滚的适配器能力。
//
// 只声明回滚这一个方法，不声明整个 adapter.Adapter：
//
//	依赖全量接口时，测试夹具必须实现 Adapter 的十几个方法
//	（Discover / Build / Start / Stop / Benchmark ...）才能验一个回滚，
//	而这些方法与本文件毫无关系。小接口让测试只关心它测的东西。
type ConfigApplier interface {
	RollbackConfig(ctx *adapter.Context) (*adapter.Result, error)
}

// ApplyRunRollback 执行回滚并核验。
//
// 顺序固定：
//
//	① 调回滚
//	② 回滚报成功后**必须**调核验
//	③ 回滚失败时**不**调核验
//
// 第 ③ 条的为什么：没回滚成功就没有「恢复后状态」可核验，
// 再调一次只会得到一个必然失败的结论，把真实原因
// （回滚本身失败）掩盖成「核验失败」—— 排障方向被带偏。
// 参数类型是 ConfigApplier（最小接口）而不是 any。
//
// 为什么改（F13，codex 报告 01 遗留）：
//
//	`any` + 运行时多重类型断言把「能力不满足」推迟到运行时。
//	调用一个只声明了 ConfigApplier 的函数时，若传入的对象
//	没有该方法，编译期就能发现 —— 这是编译期约束应有的作用。
//
// 「适配器没有配置回滚能力」这种合法情形由调用方显式传 nil 表达
// （`ApplyRunRollback(ctx, nil, ...)`），而不是靠任何对象都能传进去
// 再由函数内部猜。
// target 是回滚的目标程序上下文（N14）。可以为 nil ⇒ 退回旧行为（空上下文）。
//
// # 为什么必须显式传入（而不是本函数自己拼）
//
// 回滚要「对哪个程序、在哪个目录」做 —— 这个信息只有调用方知道。
// 本函数曾经构造 `&adapter.Context{}`：连 WorkDir 都没有。今天的适配器
// 回滚只读自己保存的快照，所以看不出问题；但任何按 ProgramID/WorkDir 定位
// 快照的适配器在这里都会**在空目录里回滚** —— 失败形态看起来像环境问题。
func ApplyRunRollback(ctx context.Context, applier ConfigApplier, target *adapter.Context, _ map[string]interface{}) RollbackReport {
	rep := RollbackReport{}

	if applier == nil {
		// 显式 nil ⇒ 适配器从未改动任何东西 ⇒ 无需回滚。
		//
		// 与「传了个不支持回滚的对象」的区别：那是**调用方的错误**，
		// 编译期就该被拦住；nil 是「本次确实不需要回滚」的明确声明。
		rep.Reason = "未提供配置回滚能力（本次未改动环境）"
		return rep
	}

	rep.Attempted = true
	// 适配器回滚接口收的是 `*adapter.Context`（adapter.ConfigRollbacker），
	// 而本函数收的是 `context.Context`（管取消与超时）。两者职责不同，
	// 不能相互替代：前者是「对哪个程序、在哪个目录回滚」，
	// 后者是「这次回滚还允不允许继续」。
	//
	// N14：用调用方给的目标上下文，不再构造空结构体。
	//
	// 仍然**拷贝**一份再交给适配器：回滚期间适配器可能改写 Configuration
	// （例如把快照写回），若直接传调用方的指针，那次改写会污染调用方持有的
	// 任务上下文 —— 而回滚是清理路径，不该有副作用外溢。
	actx := adapter.CloneContextForRollback(target)
	_ = ctx // 取消语义由调用方在 cleanupCtx() 层已施加；此处不做额外判定
	res, err := applier.RollbackConfig(actx)
	if err != nil {
		rep.Succeeded = false
		rep.RequiresIsolation = true
		rep.Reason = "回滚执行失败：" + err.Error()
		return rep
	}
	// err 为 nil 但 Status 非 success：只看 err 的实现会当成成功，
	// 而环境可能还是候选状态。这是必须显式判的一处。
	if res != nil && res.Status != "" && res.Status != adapter.StatusSuccess {
		msg := strings.TrimSpace(res.Error)
		if msg == "" {
			msg = "适配器返回失败状态 " + res.Status
		}
		rep.Succeeded = false
		rep.RequiresIsolation = true
		rep.Reason = "回滚未成功：" + msg
		return rep
	}
	rep.Succeeded = true
	if res != nil {
		if files, ok := res.Data["restored_files"].([]string); ok {
			rep.RestoredFiles = files
		}
	}

	// ② 核验
	//
	// codex 评审：设计 §7.1 要求「回滚成功且**状态核对通过**」，
	// 不是「只要存在核验接口即可」。所以这里三种情形严格区分：
	//
	//	有核验能力且通过        ⇒ Verified
	//	有核验能力但失败        ⇒ 回滚判失败
	//	无核验能力但显式声明无变更 ⇒ VerifiedNoop（可评价）
	//	无核验能力且无声明      ⇒ **不可评价**（不猜）
	verifier, hasVerifier := applier.(RollbackVerifier)
	if !hasVerifier {
		// 无核验能力：只有适配器**显式声明**「本次回滚幂等且可证明
		// 无状态变更」时才允许走免核验路径。声明是能力契约，
		// 不能由控制面猜测或由 any 类型隐式推断。
		if noop, ok := applier.(RollbackConfigNoopDeclarer); ok && noop.RollbackConfigIsVerifiableNoop(ctx) {
			rep.VerifiedNoop = true
			rep.Reason = "回滚已执行（适配器显式声明无状态变更，免核验）"
			return rep
		}
		rep.Verified = false
		rep.Reason = "回滚已执行但**未经状态核对**（适配器未提供核验能力，也未声明无状态变更）"
		return rep
	}
	if err := verifier.VerifyRolledBack(ctx); err != nil {
		rep.Verified = false
		rep.RequiresIsolation = true
		rep.Succeeded = false
		rep.Reason = "回滚核验失败：" + err.Error()
		return rep
	}
	rep.Verified = true
	rep.Reason = "回滚成功并核验通过"
	return rep
}

// ExperimentFinishInput 是一次实验收尾的输入。
type ExperimentFinishInput struct {
	// Metrics / Samples 是本次实验产出的原始数据。
	Metrics map[string]float64    `json:"metrics,omitempty"`
	Samples map[string][]float64 `json:"samples,omitempty"`
	// Rollback 是回滚报告。
	Rollback RollbackReport `json:"rollback"`
}

// ExperimentFinishOutput 是收尾结果。
type ExperimentFinishOutput struct {
	Metrics map[string]float64    `json:"metrics,omitempty"`
	Samples map[string][]float64 `json:"samples,omitempty"`
	Rollback RollbackReport      `json:"rollback"`
	// Evaluable 表示这份结果能否进入评价。
	//
	// **用户拍板的核心产出**：回滚失败时 Evaluable=false，
	// 但 Metrics/Samples 仍然保留。
	Evaluable bool `json:"evaluable"`
	// Qualifications 说明为什么不可评价（可评价时为空）。
	Qualifications []string `json:"qualifications,omitempty"`
}

// FinishExperiment 收尾一次实验：保留事实、判定评价资格。
//
// 判定规则（用户拍板）：
//
//	回滚未尝试（适配器无能力）      ⇒ 可评价
//	回滚 Succeeded && Verified      ⇒ 可评价
//	回滚 Succeeded 但无核验能力      ⇒ 可评价（如实标注未独立确认）
//	回滚 Succeeded 但核验失败        ⇒ **不可评价** + 隔离
//	回滚失败                         ⇒ **不可评价** + 隔离
//
// 「回滚成功了但没核验能力」判可评价是刻意的：
// 把「没有核验能力」当成「核验失败」会让所有简单适配器
// 的实验都不可评价 —— 而它们确实完成了回滚。
// 代价是这类适配器的回滚 bug 无法被本层发现，
// 但那是适配器测试的责任，不该由控制面兜。
func FinishExperiment(in ExperimentFinishInput) ExperimentFinishOutput {
	out := ExperimentFinishOutput{
		Metrics:  in.Metrics,
		Samples:  in.Samples,
		Rollback: in.Rollback,
	}

	var quals []string

	if in.Rollback.Attempted {
		switch {
		case !in.Rollback.Succeeded:
			quals = append(quals, "回滚未成功，环境可能仍是候选状态："+in.Rollback.Reason)
		case !in.Rollback.Verified && !in.Rollback.VerifiedNoop:
			// 有核验能力但核验失败时，ApplyRunRollback 会把 Succeeded 置 false，
			// 所以走到这里只有一种情况：既无核验能力、也未声明无状态变更。
			//
			// 设计 §7.1 要求「状态核对通过」——「没核对」不等于「核对通过」。
			quals = append(quals, "回滚状态未经核对："+in.Rollback.Reason)
		}
	}

	out.Evaluable = len(quals) == 0
	out.Qualifications = quals
	return out
}

// describeRollback 供日志用。
func describeRollback(rep RollbackReport) string {
	return fmt.Sprintf("attempted=%v succeeded=%v verified=%v isolation=%v reason=%s",
		rep.Attempted, rep.Succeeded, rep.Verified, rep.RequiresIsolation, rep.Reason)
}

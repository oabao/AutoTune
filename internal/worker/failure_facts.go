package worker

// 本文件定义「worker 侧知道、控制面必须知道」的结构化失败事实（N36）。
//
// # 为什么需要它
//
// 判据与分类在控制面（`optimizer.Classify*Skip`），但**产生方在 worker 进程**：
// 适配器的 `Result.Cause`（N45/N45-d/N45-g 的全部码）、`warmup.Kind`（候选 panic
// 的结构化类别）、N45-d 的静态参数告警 —— 这些都在 worker 侧。
//
// 而今天有三处把结构拍平成字符串（N36 §1）：
//
//	P1 executor.go  `fmt.Errorf("应用配置失败: %s", …)`   ⇒ 码在 worker 进程内就没了
//	P2 agent.go     `rep.Error = err.Error()`             ⇒ 错误链上的载体全丢
//	P3 dispatcher   `fmt.Errorf("远端执行失败: %s", …)`   ⇒ 控制面内也已不可恢复
//
// 后果是一个**平台级不对称**：同一个候选 panic，进程内判 `CANDIDATE_DEFECT`，
// 远端判 `Unclassified`。报告看起来像「远端就是不支持归因」，而不是「我们没接上」。
//
// # 两条硬约束
//
//  1. **零值必须与「旧 worker」完全等价** —— 任何字段为空都**不许**产生判定，
//     只许退回今天的行为（看 Error 原文）。
//  2. **本类型不参与「要不要应用 / 要不要跳过」的判定**，只参与「这是哪一类失败」。
//     所以它全是 `string` / `bool`：协议层不出现 `error`（见 RollbackStatus 的注释，
//     那里有一个实测过的「error 上协议 ⇒ 整份报告解不开」的事故）。

// FailureStage 是「失败发生在哪一阶段」。
//
// ★ 为什么必须由 worker 给出：控制面只看到「这个 Job 失败了」，而 apply 失败与
// measure 失败的处置相反（换候选 vs 可重试）。没有 stage 就只能拿一个分类器去套
// 两种失败 —— 今天正是这样（远端 apply 失败被 `ClassifyMeasureSkip` 分类）。
type FailureStage string

const (
	// FailureStageUnknown 是零值：不知道（旧 worker / 未填）。
	//
	// ★ 零值语义 = **沿用今天的行为**（控制面按 measure 分类），不是「阶段无关」，
	// 也不是「猜一个」。
	FailureStageUnknown FailureStage = ""
	// FailureStageApply 表示配置没应用到目标上（含参数被拒、对账未通过）。
	FailureStageApply FailureStage = "apply"
	// FailureStageMeasure 表示配置已应用、测量没产出可比数据。
	FailureStageMeasure FailureStage = "measure"
)

// FailureFacts 是失败的结构化事实（零值 = 旧 worker，见文件头硬约束一）。
//
// # ★ 每个字段必须在这里写出**消费点**（少了这一句就不许加字段）
//
// 这条规矩来自两次实测：`Facts.Warnings` 曾经加进来时「有生产者、无消费者」
// （告警只挂在**成功**的 Result 上，而 Facts 只在失败分支填 ⇒ 永远拿不到），
// 同一轮里 `InsufficientWindows` 也一度只有写入点没有读取点（远端「窗口不足」
// 因此退化成未归因）。两次都是「字段在协议上看得见、链路其实断着」——
// 比字段缺失更难发现。
//
//	Stage               → 消费点：agent.classifyRemoteFailure（选对分类器）
//	Cause               → 消费点：remoteFailureWithCause.SkipCause →
//	                      adapter.CauseOfError → Classify*Skip
//	WarmupKind          → 消费点：RemoteFailure.WarmupFailureKind → warmup.KindOfError
//	                      → skipCauseOfWarmup
//	InsufficientWindows → 消费点：RemoteFailure.Is → errors.Is(ErrInsufficientWindows)
//	                      → ClassifyMeasureSkip 第一段
type FailureFacts struct {
	// Stage 是失败阶段（见 FailureStage）。
	Stage FailureStage `json:"stage,omitempty"`

	// Cause 是适配器/执行侧给出的原因码（`adapter.SkipCause` 的取值；空 = 未给）。
	//
	// 用 string 而不是 adapter.SkipCause：协议层不引入表达能力的耦合，且必须能承载
	// 「比本控制面更新」的 worker 发来的未知码（未知码由消费方降级为未归因）。
	Cause string `json:"cause,omitempty"`

	// WarmupKind 是预热失败的结构化类别（`warmup.Kind` 的取值；空 = 未给）。
	//
	// 为什么必需：`*warmup.BlockedError` 是结构体、过不了 JSON，而
	// `KindCandidateDefect`（候选在预热期崩溃）正是「远端 panic 归因丢失」这句话本身。
	WarmupKind string `json:"warmup_kind,omitempty"`

	// InsufficientWindows 表示命中了 `benchmark.ErrInsufficientWindows` 哨兵。
	//
	// 为什么单列一个 bool：哨兵是 `errors.Is` 的目标，**过不了 JSON**；而它的处置
	// （样本不足、可重试）与其它失败不同，丢掉它会让「窗口不足」在远端退化成未归因。
	InsufficientWindows bool `json:"insufficient_windows,omitempty"`


}

// IsZero 报告本事实是否为空（= 旧 worker / 什么都没学到）。
//
// 只用于**自证**（测试与断言），**不参与判定**：判定一律由消费方按字段逐个判断，
// 用 IsZero 做分支会把「有 WarmupKind 但没 Cause」这种合法组合误判成「什么都没有」。
func (f FailureFacts) IsZero() bool {
	return f.Stage == FailureStageUnknown && f.Cause == "" && f.WarmupKind == "" &&
		!f.InsufficientWindows
}

package experiment

// 本文件补充 ④ 执行状态机的可查询能力：状态全集、迁移判定、语义说明、
// 以及「多种失败同时存在时判哪个状态」的唯一裁决。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §2.1
//
// 为什么这些要从 experiment.go 里抽出来单独成文件：
//
//	experiment.go 里的 experimentTransitions 是内部 map，
//	外部（③ 的投影、④ 的编排器、审计查询）需要的是
//	「给定输入，结论是什么」这一层判断，而不是直接读 map。
//	让它们直接读 map 的话，「终态不能有出边」这类不变量
//	就没有任何一处代码去保证 —— 加状态时很容易忘记补。

// AllExperimentStatuses 返回全部 18 个实验状态（固定顺序，便于断言）。
//
// 顺序：正常路径在前（CREATED → COMPLETED），异常态在后。
// 固定顺序而不是从 map 里遍历：map 遍历顺序随机会让
// 「状态列表」在界面上每次刷新都变，也让人没法对账。
func AllExperimentStatuses() []ExperimentStatus {
	return []ExperimentStatus{
		// 正常路径
		ExperimentCreated,
		ExperimentValidating,
		ExperimentQueued,
		ExperimentPreparing,
		ExperimentBuilding,
		ExperimentTesting,
		ExperimentWarmingUp,
		ExperimentBenchmarking,
		ExperimentCollecting,
		ExperimentAggregating,
		ExperimentCompleted,
		// 异常态
		ExperimentFailed,
		ExperimentCancelled,
		ExperimentTimeout,
		ExperimentResourceExceeded,
		ExperimentEnvironmentInvalid,
		ExperimentInfrastructureInvalid,
		ExperimentRollbackFailed,
	}
}

// CanTransition 判断状态迁移是否合法。
//
// 未登记的状态返回 false（不给「默认允许」的兜底）：
// 兜底允许的话，新加一个状态时会自动获得到所有状态的出边，
// 而「终态不能有出边」这个不变量会静默失效。
func CanTransition(from, to ExperimentStatus) bool {
	allowed, ok := experimentTransitions[from]
	if !ok {
		return false
	}
	for _, a := range allowed {
		if a == to {
			return true
		}
	}
	return false
}

// statusSemanticNotes 是每个状态的中文语义说明。
//
// 必须有：只存枚举值时，运维看到 ROLLBACK_FAILED 不知道该怎么处理，
// 而它与 FAILED 的处置完全不同（前者要隔离 Worker、人工确认环境，
// 后者只是「这个候选没通过」）。
var statusSemanticNotes = map[ExperimentStatus]string{
	ExperimentCreated:      "已创建，尚未开始校验",
	ExperimentValidating:   "校验契约、候选、输入一致性",
	ExperimentQueued:       "已排队，等待 Worker 领取",
	ExperimentPreparing:    "准备环境、数据集与隔离空间",
	ExperimentBuilding:     "构建或获取制品",
	ExperimentTesting:      "部署并检查就绪",
	ExperimentWarmingUp:    "预热（JIT / 缓存 / 连接池）",
	ExperimentBenchmarking: "执行固定工作负载并采集指标",
	ExperimentCollecting:   "采集依赖、端到端与资源指标",
	ExperimentAggregating:  "聚合样本、对账与正确性核验",
	// COMPLETED 必须点明「不代表评价通过」——
	// 这是全状态机里最容易被误读的一处：执行完成与「值得接受」是两件事。
	ExperimentCompleted: "执行完成（指标已产出，**不代表评价通过**）",
	// FAILED 是「候选自己的问题」，与基础设施故障严格区分。
	ExperimentFailed: "执行失败（一般可重试失败；正确性失败属于此类，是候选的问题）",
	ExperimentCancelled:          "已取消",
	ExperimentTimeout:            "执行超时",
	ExperimentResourceExceeded:   "资源超限（CPU / 内存 / 磁盘）",
	ExperimentEnvironmentInvalid: "环境无效（契约、环境、依赖或数据版本不一致）",
	ExperimentInfrastructureInvalid: "基础设施故障（程序未启动、依赖不可达、部署失败、Worker 崩溃）" +
		"—— 候选本身没问题，应重试而非淘汰",
	// 用户拍板的核心语义必须写在说明里，否则前端只会显示一个红色徽标。
	ExperimentRollbackFailed: "回滚失败：原始指标保留，但**不得进入有效评价**；" +
		"须隔离该 Worker/Adapter 实例并人工确认环境",
}

// SemanticNoteOf 返回状态的语义说明（未知状态返回空串）。
func SemanticNoteOf(s ExperimentStatus) string {
	return statusSemanticNotes[s]
}

// FailureFlags 是一次实验结束时观察到的失败标志位。
//
// 用标志位而不是「一个失败原因字符串」：
//
//	真实情况经常是多个问题同时存在（超时的同时回滚也失败了）。
//	只留一个字符串时，后来的失败会覆盖先前的 ——
//	而「回滚失败」被覆盖掉是灾难性的：那份指标会被当成可用的。
type FailureFlags struct {
	// RollbackFailed 表示回滚失败（或回滚后状态核验未通过）。
	RollbackFailed bool
	// InfrastructureInvalid 表示基础设施故障。
	InfrastructureInvalid bool
	// EnvironmentInvalid 表示环境/契约/数据版本不一致。
	EnvironmentInvalid bool
	// TimedOut 表示执行超时。
	TimedOut bool
	// ResourceExceeded 表示资源超限。
	ResourceExceeded bool
	// CorrectnessFailed 表示正确性验证失败。
	//
	// 这一项**属于候选自己的问题**，不是基础设施故障。
	CorrectnessFailed bool
	// Cancelled 表示被人为取消。
	//
	// 必须有这一位，否则「取消」与「什么都没失败」在 FailureFlags 里
	// 无法区分 —— 两者都会落到 COMPLETED 分支，
	// 于是一次被取消的实验会被记成「执行完成」，
	// ③ 会去取它的指标（空集合），判 INCONCLUSIVE。
	// 看起来是「证据不足」，实际是「根本没跑完」。
	Cancelled bool
}

// ResolveFailureStatus 是「多个失败同时存在时判哪个状态」的唯一裁决。
//
// 优先级（固定，顺序敏感）：
//
//	① 回滚失败              ⇒ ROLLBACK_FAILED
//	② 人为取消              ⇒ CANCELLED
//	③ 基础设施故障          ⇒ INFRASTRUCTURE_INVALID
//	③ 环境无效              ⇒ ENVIRONMENT_INVALID
//	④ 超时                  ⇒ TIMEOUT
//	⑤ 资源超限              ⇒ RESOURCE_EXCEEDED
//	⑥ 正确性失败            ⇒ FAILED（候选自己的问题）
//	⑦ 都没有                ⇒ COMPLETED
//
// 为什么回滚失败排第一：
//
//	它意味着环境可能仍是候选状态。这时即便指标很好、正确性也通过，
//	数据仍然不可用于决策 —— 它是「脏环境下测出来的」。
//	把回滚失败排在超时/资源超限之后，就会出现「超时且回滚失败」
//	被判成 TIMEOUT，而 ③ 会认为这是一次可重试的实验，
//	于是下一个候选在未恢复的环境上跑。
//
// 为什么基础设施故障排在正确性失败之前：
//
//	程序在 Worker 崩溃的情况下跑出的错误结果，不能算「候选把程序跑错了」。
//	反过来判的话，一个只因为机器抖动而失败的正确性检查会让好候选被淘汰。
func ResolveFailureStatus(f FailureFlags) ExperimentStatus {
	switch {
	case f.RollbackFailed:
		// 回滚失败优先于取消：取消后仍要清理，而清理失败
		// 意味着环境可能未恢复 —— 这比「谁取消了它」更重要。
		return ExperimentRollbackFailed
	case f.Cancelled:
		return ExperimentCancelled
	case f.InfrastructureInvalid:
		return ExperimentInfrastructureInvalid
	case f.EnvironmentInvalid:
		return ExperimentEnvironmentInvalid
	case f.TimedOut:
		return ExperimentTimeout
	case f.ResourceExceeded:
		return ExperimentResourceExceeded
	case f.CorrectnessFailed:
		return ExperimentFailed
	default:
		return ExperimentCompleted
	}
}

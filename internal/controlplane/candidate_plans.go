package controlplane

// 本文件为 ③ 的 7 个新特性提供只读出口（与既有 *-plan 出口风格一致）。
//
// 为什么要有这些出口：
//
//	③ 的每条规则都对应一次「不报错但结论错」的风险 ——
//	比如「缓存键只用 candidate_hash」「依赖饱和压成 INVALID」。
//	这些规则写在代码注释里只有读代码的人能看到；
//	做成只读出口后，界面和运维能直接核对「平台现在按哪套规则在跑」，
//	与报告里的数字对上账。
//
// 全部只读：构造它们只做纯计算，不读库、不改状态、不派发实验。

// ============================================================
// ③-2 物化
// ============================================================

// CandidateMaterializationPlan 是物化规则的对外说明。
type CandidateMaterializationPlan struct {
	WriteScope   []string        `json:"write_scope"`
	EscapeChecks []string        `json:"escape_checks"`
	Rollback     []CandidateRule `json:"rollback"`
	Rules        []CandidateRule `json:"rules"`
}

// BuildCandidateMaterializationPlan 返回物化规则。
func BuildCandidateMaterializationPlan() CandidateMaterializationPlan {
	return CandidateMaterializationPlan{
		WriteScope: []string{
			sourceSubdir + "/（唯一写入目录）",
			materializationMetaFile + "（审计与回滚元数据）",
		},
		EscapeChecks: []string{
			"拒绝绝对路径",
			"拒绝含空字节的路径",
			"Clean 之后必须仍在 source/ 之下（挡 ..）",
			"逐级 Lstat 拒绝符号链接（挡「字面在内、实际指向外」）",
		},
		Rollback: []CandidateRule{
			{
				Subject: "回滚只撤销本次改动",
				Rule:    "OldHash 非空 ⇒ 还原原内容；OldHash 为空 ⇒ 删除本次新建的文件",
				Why:     "「清空整个 workspace」式的回滚在单元测试里也能让原文件恢复，但会连带删掉日志与依赖缓存 —— 线上表现为「回滚之后什么都得重下」",
			},
			{
				Subject: "回滚前先校验",
				Rule:    "当前文件 hash 与记录的新 hash 不符时拒绝回滚",
				Why:     "文件已被别的操作改过时盲目覆盖，会把别人的改动一起抹掉",
			},
		},
		Rules: []CandidateRule{
			{
				Subject: "先物化再算候选哈希",
				Rule:    "ComputeCandidateHash 要求非空的 MaterializedManifestHash，由物化器真实写出的内容算出",
				Why:     "hash 必须反映实际生成的可执行物而非意图。同一参数值经不同模板版本物化出的文件可能字节不同；只对意图做 hash，两个真正不同的可执行物会得到同一个 candidate_hash，去重层随即合并它们",
			},
			{
				Subject: "幂等",
				Rule:    "磁盘已是期望内容时直接返回既有结果，OldHash 从既有元数据沿用",
				Why:     "重复物化若再替换一次，OldHash 会变成新值 —— 回滚会把新内容当成原始内容，永远还原不回去",
			},
			{
				Subject: "单键配置变更与既有文件合并",
				Rule:    "ConfigValue 未覆盖既有全部键时，只替换声明的那些键",
				Why:     "整份覆盖会把 batch、超时等无关键静默抹掉。实验跑的是一个残缺配置，报告却把它算作该候选的性能 —— 不报错、不告警，只是数字不对",
			},
			{
				Subject: "批量物化原子",
				Rule:    "任一文件失败则整批回滚，不留半成品",
				Why:     "半成品会让工作区处于「一半新一半旧」，若被误用于构建，产物既不属于原版本也不属于候选版本",
			},
		},
	}
}

// ============================================================
// ③-3 预筛
// ============================================================

// CandidatePrefilterPlan 是预筛规则的对外说明。
type CandidatePrefilterPlan struct {
	Verdicts []CandidateRule `json:"verdicts"`
	Rules    []CandidateRule `json:"rules"`
}

// BuildCandidatePrefilterPlan 返回预筛规则。
func BuildCandidatePrefilterPlan() CandidatePrefilterPlan {
	return CandidatePrefilterPlan{
		Verdicts: []CandidateRule{
			{
				Subject: string(PrefilterPass),
				Rule:    "确定合法，可以进入后续步骤",
				Why:     "只在这张表列出的四种情况里，PASS 才是「已验证」而不是「没查出问题」",
			},
			{
				Subject: string(PrefilterRejectedHardConstraint),
				Rule:    "确定不合法（参数越界、枚举外、依赖参数前置未开、硬约束违反）",
				Why:     "不该重试，直接换候选",
			},
			{
				Subject: string(PrefilterBlocked),
				Rule:    "当前无法验证（依赖组件不可达、硬约束指标无基线值）",
				Why:     "依赖不可达是临时状态：判 REJECT 会永久丢弃一个好候选，判 PASS 会让实验在无后端下跑出「快得离谱」的假结果",
			},
			{
				Subject: string(PrefilterInvalidInput),
				Rule:    "输入本身残缺（参数不在 schema 内、类型不符、候选未冻结）",
				Why:     "不该重试，说明生成端有问题",
			},
		},
		Rules: []CandidateRule{
			{
				Subject: "未知参数判 INVALID_INPUT 而非 PASS",
				Rule:    "参数名不在 Adapter schema 内时拒绝",
				Why:     "参数名拼错、契约移除、schema 版本不匹配三种情况下写下去的配置程序都不认，实验显示「无变化」，真实原因是「根本没生效」",
			},
			{
				Subject: "硬约束指标无基线值判 BLOCKED",
				Rule:    "约束指标的基线值缺失时不判 PASS",
				Why:     "「指标值未知」与「满足约束」是两件事",
			},
			{
				Subject: "参数依赖前置关闭时拒绝",
				Rule:    "改 A 但 A 的依赖 B 处于关闭状态时判 REJECTED",
				Why:     "改了 cache_size 但 cache_enabled=false，实验显示「完全无影响」—— 报告结论是「cache_size 不重要」，真相是没走到那段代码",
			},
			{
				Subject: "依赖推断只认明确接缝键",
				Rule:    "只有 backend/cache/queue/db 等键的值才被当作组件引用",
				Why:     "泛化猜测会把注释、日志路径全当依赖，预筛立刻永久 BLOCKED",
			},
			{
				Subject: "判定原因稳定可复现",
				Rule:    "依赖列表排序后遍历，原因文本不含时间/随机/map 顺序",
				Why:     "预筛结论要落库；同一候选两次入库 reason 不同就无法对账",
			},
		},
	}
}

// ============================================================
// ③-4 去重与缓存
// ============================================================

// CandidateDedupCachePlan 是去重与缓存的对外说明。
type CandidateDedupCachePlan struct {
	Layers []CandidateRule `json:"layers"`
	Rules  []CandidateRule `json:"rules"`
}

// BuildCandidateDedupCachePlan 返回去重与缓存规则。
func BuildCandidateDedupCachePlan() CandidateDedupCachePlan {
	return CandidateDedupCachePlan{
		Layers: []CandidateRule{
			{
				Subject: "候选层",
				Rule:    "键 = candidate_hash",
				Why:     "回答「这是不是同一个优化想法」",
			},
			{
				Subject: "实验层",
				Rule:    "键 = QuadHash（候选 + 契约 + 环境 + 数据）",
				Why:     "回答「这是不是同一次实验」",
			},
		},
		Rules: []CandidateRule{
			{
				Subject: "两层不可混用",
				Rule:    "不得用 candidate_hash 判实验，也不得用 QuadHash 判候选",
				Why:     "只用 candidate_hash 判实验 ⇒ 契约收紧/环境换代/数据集换版后旧结论被当新事实，报告里出现「看起来很好但站不住」的数字，全程不报错。反向则同一想法换个环境变成两个候选",
			},
			{
				Subject: "去重保留先出现者",
				Rule:    "同 hash 只保留第一个",
				Why:     "保留后者会让「哪个候选被记为已试过」随输入顺序漂移，而同轮重跑在不同批次、并发度下输入顺序并不稳定",
			},
			{
				Subject: "空 candidate_hash 不参与去重",
				Rule:    "hash 为空的候选原样保留",
				Why:     "空 hash 是「还没物化」，把两个空 hash 当重复会直接吞掉一个真实候选",
			},
			{
				Subject: "不完整四元组写入报错、查询 miss",
				Rule:    "缺任一项即不可缓存",
				Why:     "缺项意味着「无法证明条件相同」，正确方向是重跑（浪费一次实验）而非错误命中（得到错误结论）",
			},
			{
				Subject: "缓存条目保留原始样本与来源",
				Rule:    "必须存 Samples 与来源 run/task",
				Why:     "只存均值则下游无法复算置信区间、无法重放统计结论；不记来源则用户会以为是本次跑的",
			},
			{
				Subject: "命中缓存不消耗实验次数",
				Rule:    "ExperimentsConsumed 恒为 0",
				Why:     "若命中计数，「配额用完但一个实验都没跑」就会变成可能",
			},
		},
	}
}

// ============================================================
// ③-5 预算
// ============================================================

// CandidateBudgetPlan 是预算规则的对外说明。
type CandidateBudgetPlan struct {
	Levels []string        `json:"levels"`
	Rules  []CandidateRule `json:"rules"`
}

// BuildCandidateBudgetPlan 返回预算规则。
func BuildCandidateBudgetPlan() CandidateBudgetPlan {
	return CandidateBudgetPlan{
		Levels: []string{
			"①-B task",
			"② group",
			"③ candidate（本层门面）",
			"④ attempt",
			"④ retry",
		},
		Rules: []CandidateRule{
			{
				Subject: "每个逻辑候选有独立实验额度",
				Rule:    "额度按 LogicalID 分配，retry 共享父的额度",
				Why:     "按实例分配时，一次重试就多出一份额度 ——「1 个候选试 3 次」会静默变成「3 个候选各试 1 次」，② 的候选计数虚增",
			},
			{
				Subject: "可修复失败只消耗 Retries",
				Rule:    "ReserveRetry 只扣 Retries，不归还实验额度",
				Why:     "若重试重新给实验预算，一个反复失败的候选会无限试下去，而它消耗的是本该分给其它候选的额度",
			},
			{
				Subject: "retry 沿用父 LogicalID",
				Rule:    "C1 → C1-R1 → C1-R2，LogicalID 始终为 C1",
				Why:     "retry 生成新 LogicalID 时 ② 会以为这是三个不同想法 —— 候选计数虚增、预算被稀释，而「3 个候选全退步」实际是「1 个候选试了 3 次」",
			},
			{
				Subject: "同一实验 ID 不得重复预占",
				Rule:    "重复预占直接报错",
				Why:     "账本会留两条预占、只提交一条，另一条永久挂着 = 额度泄漏",
			},
			{
				Subject: "释放与提交互斥",
				Rule:    "释放后不得提交，提交后不得释放；重复释放只生效一次",
				Why:     "否则「已归还且已消耗」并存，总额度凭空多出一份",
			},
			{
				Subject: "只登记可重试原因",
				Rule:    "INFRA_TIMEOUT / INFRA_UNAVAILABLE / ARTIFACT_FETCH / TRANSIENT 之外的未知原因一律拒绝",
				Why:     "「不知道是什么错也能重试」等于把无限重试伪装成有节制的重试",
			},
		},
	}
}

// ============================================================
// ③-6 Dispatcher
// ============================================================

// CandidateDispatcherPlan 是执行面端口的对外说明。
type CandidateDispatcherPlan struct {
	Operations []string        `json:"operations"`
	States     []string        `json:"states"`
	Rules      []CandidateRule `json:"rules"`
}

// BuildCandidateDispatcherPlan 返回执行面端口规则。
func BuildCandidateDispatcherPlan() CandidateDispatcherPlan {
	return CandidateDispatcherPlan{
		Operations: []string{"Dispatch", "Cancel", "GetResult"},
		States: []string{
			string(DispatchPending), string(DispatchRunning), string(DispatchSucceeded),
			string(DispatchFailed), string(DispatchCancelled), string(DispatchUnknown),
		},
		Rules: []CandidateRule{
			{
				Subject: "本层不产出评价结论",
				Rule:    "状态集合里没有 VALID / REGRESSION / PARETO 等任何结论值",
				Why:     "一旦它能给结论，「实验跑成什么样」与「这个候选值不值得接受」就永久耦合，而后者需要统计检验与双收益口径",
			},
			{
				Subject: "请求必须带完整四元组",
				Rule:    "缺任一项拒绝派发",
				Why:     "缺项无法证明实验条件，结果既不能入缓存也不能比较",
			},
			{
				Subject: "幂等但拒绝冲突复用",
				Rule:    "同 ID 同四元组只派发一次；同 ID 不同四元组报错",
				Why:     "网络重试把同一实验跑两遍会让两遍结果互相覆盖而预算只扣一次；同 ID 换内容则 experiment_id 与四元组对不上，事后无法判断哪条数据属于哪次",
			},
			{
				Subject: "派发失败撤回登记",
				Rule:    "Dispatch 报错时删除已登记记录，允许同 ID 重试",
				Why:     "不撤回的话，一次基础设施抖动就让该实验 ID 永久不可用，外层会以为是「这个候选无法实验」",
			},
			{
				Subject: "取消不改写已出事实",
				Rule:    "取消后结果为 CANCELLED；已出结果的取消是空操作",
				Why:     "允许「取消后仍返回成功」会让已放弃的实验（可能是在资源被回收状态下跑的）进入评价；改写已出结果则会让一次真实的退化实验从报告里消失",
			},
			{
				Subject: "失败必须带原因、成功必须有指标",
				Rule:    "两种不完整都报错",
				Why:     "失败无原因则无法判断该重试还是换候选；「成功但指标为空」会让统计层判 INCONCLUSIVE（看似保守），真实原因是根本没产出数据",
			},
			{
				Subject: "未派发判 UNKNOWN 不判 FAILED",
				Rule:    "本层未登记的 ID 结果状态为 UNKNOWN",
				Why:     "判 FAILED 会把「流程写错了」记账到候选头上，候选被错误淘汰",
			},
		},
	}
}

// ============================================================
// ③-7 评价
// ============================================================

// CandidateEvaluationPlan 是评价规则的对外说明。
type CandidateEvaluationPlan struct {
	BenefitAxes []string        `json:"benefit_axes"`
	Order       []string        `json:"order"`
	Rules       []CandidateRule `json:"rules"`
}

// BuildCandidateEvaluationPlan 返回评价规则。
func BuildCandidateEvaluationPlan() CandidateEvaluationPlan {
	return CandidateEvaluationPlan{
		BenefitAxes: []string{"versus_current_accepted", "versus_original_baseline"},
		Order: []string{
			"实验有效性", "正确性", "统计显著性", "实际收益阈值",
			"相对当前版本收益", "相对原始基线收益", "分类", "Pareto 资格",
		},
		Rules: []CandidateRule{
			{
				Subject: "双收益必须两套都给",
				Rule:    "同时给出相对当前已接受版本与相对原始基线的收益",
				Why:     "只存一个 Improvement 无法回答「相对当前版本有收益、但相对原始基线已退化」—— 连续演进里每一步小赚、累计比起点还差，正是最容易被误判的情形",
			},
			{
				Subject: "统计判定只有一份实现",
				Rule:    "复用 optimizer.CompareDistributions（BCa + Welch 交叉验证）",
				Why:     "在 controlplane 重写一遍必然出现两套阈值、两种口径，而报告上分不出哪条数据用的哪套",
			},
			{
				Subject: "不显著 ⇒ PROMISING，不进 Pareto",
				Rule:    "证据不足既不判成功也不判失败",
				Why:     "PROMISING 进前沿会让「样本不足」与「已验证最优」混在同一个前沿里",
			},
			{
				Subject: "相对原始基线退化即不接受",
				Rule:    "任一目标退化则判 REGRESSION，不进 Pareto",
				Why:     "「一个指标改善一个倒退」需要人决定；算成「没退化」会让它自动进前沿",
			},
			{
				Subject: "收益以参照版本为分母",
				Rule:    "benefit = (ref - cand) / |ref|",
				Why:     "以候选为分母时同一份基线在不同候选下算出不同的「零点」，跨候选不可比",
			},
			{
				Subject: "前沿输出排序",
				Rule:    "按候选 ID 排序返回",
				Why:     "不排会随输入/map 顺序漂移，「哪个候选被记为最优」跟着变",
			},
		},
	}
}

// ============================================================
// ③-8 持久化与回传
// ============================================================

// CandidatePersistencePlan 是持久化与回传规则的对外说明。
type CandidatePersistencePlan struct {
	Stores        []string        `json:"stores"`
	RoundStatuses []string        `json:"round_statuses"`
	Rules         []CandidateRule `json:"rules"`
}

// BuildCandidatePersistencePlan 返回持久化与回传规则。
func BuildCandidatePersistencePlan() CandidatePersistencePlan {
	return CandidatePersistencePlan{
		Stores: []string{"candidates", "experiments", "evaluations", "round_submissions"},
		RoundStatuses: []string{
			string(CandidateAccepted), string(CandidateRegression),
			string(CandidateInconclusive), string(CandidateInvalid),
			string(CandidateInfraInvalid), string(CandidateDependencySaturated),
		},
		Rules: []CandidateRule{
			{
				Subject: "事实只追加不覆盖",
				Rule:    "同 ID 同内容幂等；同 ID 不同内容报冲突",
				Why:     "候选被覆盖后「这个候选到底试的是什么」永远答不上来；实验被覆盖后一次真实的性能退化会消失（因为它后来又跑了一次），而那次退化真实发生过",
			},
			{
				Subject: "六类状态不得压平",
				Rule:    "DEPENDENCY_SATURATED / INFRASTRUCTURE_INVALID / INCONCLUSIVE 各有独立语义",
				Why:     "依赖饱和压成 INVALID 后 ReceiveCandidateRound 的 DependencySaturated 永远 false，组级决策会判成「这个方向不行」，真相是「依赖没起来，这轮白跑了」。处置完全不同：前者换候选，后者重试",
			},
			{
				Subject: "无效分类用结构化字段",
				Rule:    "InvalidKind（INFRA / DEPENDENCY）作主判定，原因文本仅作兜底",
				Why:     "「worker 崩溃」「租约过期」「OOM」无法穷举措辞；靠文本匹配时一个措辞不同就把故障压成普通 INVALID，而组级决策会把它算成「这个方向不行」",
			},
			{
				Subject: "汇总走既有实现",
				Rule:    "轮次计数调用 ReceiveCandidateRound，不另写一套",
				Why:     "两套计数迟早不一致，而报告上的数字用的是另一套",
			},
			{
				Subject: "评价指纹含原因与收益数字",
				Rule:    "指纹比对包含 Reason 与收益值",
				Why:     "只比 Classification 时，「VALID 但改善从 20% 改成 2%」会被判相同而放过，而结论强度已根本不同",
			},
			{
				Subject: "读取返回深拷贝",
				Rule:    "Get/All 都返回副本",
				Why:     "返回内部引用时调用方随手改一下就把已持久化的事实改了，而它看起来「已经存好了」",
			},
		},
	}
}

package adapter

// 结构化结果状态（D03 §8.3 / §11.2：错误必须结构化，不允许自然语言作为协议结果）。
const (
	StatusSuccess = "SUCCESS"
	StatusFailed  = "FAILED"
	StatusPending = "PENDING"

	HealthHealthy   = "HEALTHY"
	HealthUnhealthy = "UNHEALTHY"
	HealthUnknown   = "UNKNOWN"
)

// MetricValue 是带单位的指标值（D03 §11.2：Metrics 必须包含单位）。
type MetricValue struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}

// Result 是 Adapter 调用的结构化返回。
type Result struct {
	// Status 是 SUCCESS / FAILED / PENDING。
	Status string `json:"status"`
	// ProcessID 是启动成功后的进程号（start 操作）。
	ProcessID int `json:"process_id,omitempty"`
	// Health 是 HEALTHY / UNHEALTHY / UNKNOWN。
	Health string `json:"health,omitempty"`
	// Metrics 是带单位的指标集合。
	Metrics map[string]MetricValue `json:"metrics,omitempty"`
	// Parameters 是发现的参数列表（discover_parameters 操作）。
	Parameters []ParameterSchema `json:"parameters,omitempty"`
	// Data 是结构化附加数据。
	Data map[string]interface{} `json:"data,omitempty"`
	// JobID 是异步操作的 Job ID（D03 §3.3 原则三：耗时操作异步）。
	JobID string `json:"job_id,omitempty"`
	// Error 是结构化错误信息。
	Error string `json:"error,omitempty"`

	// Cause 是本次失败的**结构化归因**（N45）。空 = 产生方未归因。
	//
	// # 为什么 Result 也要能带码
	//
	// 适配器把「配置不合法」表达成 (StatusFailed, nil) 是既有事实（只判 err != nil
	// 的调用方因此完全失效过）。只支持 error 载体等于让一半失败形态重新无码。
	//
	// 零值（空串）不是「没失败」，而是「这次失败没有码」：消费方必须把它当成
	// 「不知道」处理（看 Error 原文），**不许**就近归到任何已知类别。
	Cause SkipCause `json:"cause,omitempty"`

	// Warnings 是「这次成功可能不算数」的人读限定（N45-d §1.3）。
	//
	// # 与 Cause 的分工（两者不是一件事）
	//
	//	Cause     —— 这次操作**失败了**，原因是它；会影响「要不要测」
	//	Warnings  —— 这次操作**成功了**，但产出的数据有前提；不影响放行，只影响「能不能当证据」
	//
	// 今天唯一的产生方：「实验前是静态参数」的那类读数（N45-d §1.3）。
	// 它带来两个「这份数据能不能当证据」的限定，Core 只负责**把它们透出**：
	// ① 取值可能未在运行时生效 ⇒ 指标等于基线时不能判「这个参数没用」；
	// ② 这次变更可能产生**回滚恢复不了**的副作用，而回滚核验只比取值 ⇒ 核验看不见的漂移。
	//
	// ★ Core 不解释具体的产品机制（哪种参数、靠什么命令、标记怎么翻）——
	// 那是产生方的事，写在这里就会变成「Core 认识了某个产品」。
	// 精确的实测记录与复现步骤见 docs/decisions/n45d-param-reconcile-decision.md §1.3。
	//
	// 消费方必须把它们作为**事件**透出（静默丢弃等于让读者把「可能没生效」当成「已经生效」）。
	Warnings []string `json:"warnings,omitempty"`

	// Injected 报告「本次 apply 之后，本适配器在运行路径上真正会消费哪些配置键」（N45-d）。
	//
	// Reported=false（零值）表示适配器**没有自报能力**：调用方不许把它当成
	// 「一个都没注入」。这个区分是必须的——把一个 []string 直接当字段用，
	// 「没报」与「报了但是空」都会退化成 len==0，而那两种结论完全不同。
	//
	// 生产者纪律：Keys 必须由**注入路径同一份表/同一段代码**枚举出来，
	// 不许另写一份手写字面量（否则就是第四份会漂移的清单，见 param_reconcile.go 的文件注释）。
	Injected InjectionReport `json:"injected,omitempty"`
}

// NewSuccessResultWithInjection 构造「成功且自报了注入清单」的结果。
//
// 适配器在 ApplyConfiguration 成功返回时用它，把「这次实际会注入哪些键」告诉平台；
// 平台据此判定 requested ⊆ injected（差集 ⇒ PARAM_ACCEPTED_BUT_IGNORED）。
func NewSuccessResultWithInjection(keys ...string) *Result {
	return &Result{Status: StatusSuccess, Injected: ReportedInjection(keys)}
}

// NewSuccessResult 构造一个成功结果。
func NewSuccessResult() *Result {
	return &Result{Status: StatusSuccess}
}

// NewFailedResult 构造一个失败结果，携带结构化错误。
//
// 不带原因码：等价于「产生方未归因」（Cause 为空 = 未知）。
// 已经知道自己为什么失败的适配器应当用 NewFailedResultWithCause ——
// 否则下游只能从文案猜，而文案一改判定就漂移。
func NewFailedResult(err string) *Result {
	return &Result{Status: StatusFailed, Error: err}
}

// NewFailedResultWithCause 构造一个带**结构化原因码**的失败结果。
//
// 与 NewFailedResult 并存而不是替换它：没有码的地方如实留空比编一个码诚实，
// 而替换会逼着每个调用点随便挑一个码 —— 那正是「下游从文案猜」的另一种写法。
func NewFailedResultWithCause(cause SkipCause, err string) *Result {
	return &Result{Status: StatusFailed, Error: err, Cause: cause}
}

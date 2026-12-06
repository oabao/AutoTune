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

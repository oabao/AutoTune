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
}

// NewSuccessResult 构造一个成功结果。
func NewSuccessResult() *Result {
	return &Result{Status: StatusSuccess}
}

// NewFailedResult 构造一个失败结果，携带结构化错误。
func NewFailedResult(err string) *Result {
	return &Result{Status: StatusFailed, Error: err}
}

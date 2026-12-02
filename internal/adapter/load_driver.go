package adapter

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// 本文件是 serve 长驻模式的**压测驱动契约**（adapter 层，零领域词汇）。
//
// 分工（见 docs/design/serve-eval-design.md Part B2 / C2）：
//   - Adapter 声明「怎么在客户端环境发压 + 怎么判业务正确」（本文件的 LoadDriver）；
//   - 平台负责「在哪发压、发多久、采什么资源、怎么聚合成指标」（eval_network.go +
//     container_stats.go + benchmark 层的采样引擎）。
//
// 因此本文件里只出现 command / target / window / latency / throughput / error_rate
// 这类通用词；「打什么路径、带什么 body、响应的自校验字段怎么算」全部封在 Adapter 的
// 实现里（BuildLoadPlan / ProbePath / VerifyProbe）。

// 压测结果回传协议常量。
const (
	// LoadResultPrefix 是客户端回传结果行的固定前缀：平台只认以该前缀开头的行，
	// 并取**最后一行**解析 JSON（客户端可以在它之前随意打日志）。
	LoadResultPrefix = "RSI_LOAD_RESULT:"
	// LoadProtocolV1 是当前唯一支持的输出协议版本。
	LoadProtocolV1 = "rsi.load.v1"
	// LoadPlaceholderLoadgen 是命令里的压测客户端可执行文件占位符。
	//
	// 为什么需要占位符：用哪个产物由平台按 client 环境（本机 / 容器目标平台）决定，
	// BuildLoadPlan 拿不到这个信息（LoadSpec 里没有、也不该有），
	// 因此由 eval_network.go 在执行前统一替换。
	LoadPlaceholderLoadgen = "{{loadgen}}"
	// LoadPlaceholderTarget 是命令里的目标地址占位符（替换为 LoadTarget.BaseURL）。
	LoadPlaceholderTarget = "{{target}}"
	// loadResultTailBytes 是协议失败时附在错误信息里的 stdout 末尾字节数。
	loadResultTailBytes = 2048
)

// LoadTarget 的 Mode 取值（只用于排障与前端展示，平台不据它做分支决策）。
const (
	// LoadTargetModeLocalLoopback 表示客户端在宿主（或平台本机）经 127.0.0.1 打被测服务。
	LoadTargetModeLocalLoopback = "local-loopback"
	// LoadTargetModeDockerNetwork 表示客户端与 serve 容器在同一 docker 网络内，按容器名直达。
	LoadTargetModeDockerNetwork = "docker-network"
	// LoadTargetModeSharedNetns 表示客户端与 serve 共享网络命名空间（保留的逃生口）。
	LoadTargetModeSharedNetns = "shared-netns"
	// LoadTargetModeRemote 表示目标在远端主机上（本轮显式拒绝）。
	LoadTargetModeRemote = "remote"
)

// LoadTarget 是「压测客户端要打的地址」以及它是怎么解析出来的。
//
// Mode 只用于排障与前端展示，平台不据它做分支决策。
type LoadTarget struct {
	// BaseURL 形如 "http://127.0.0.1:32796"（client=local 打 docker serve）、
	// "http://rsi-serve-js-4f2a1c8e:8080"（client 与 serve 同 docker 网络）、
	// "http://127.0.0.1:8080"（runtime 与 client 都在本机）。
	BaseURL string `json:"base_url"`
	// Host / Port 拆开供非 HTTP 协议（gRPC / 私有 TCP）使用。
	Host string `json:"host"`
	Port int    `json:"port"`
	// Mode 取值：local-loopback / docker-network / shared-netns / remote。
	Mode string `json:"mode"`
}

// LoadSpec 是一次压测请求里「平台负责的部分」（不含任何业务语义）。
type LoadSpec struct {
	// DurationSeconds 本窗口采样时长。
	DurationSeconds int
	// Concurrency 并发度（来自 Workload.Concurrency，0 = 由驱动自决）。
	//
	// ★ 上限见 MaxLoadConcurrency：内置压测器硬编码 4096（防打爆宿主 fd），
	// 驱动在拼命令前必须用 ClampLoadConcurrency 收敛并留痕（增大会静默失败）。
	Concurrency int
	// RequestRate 限速（req/s，0 = 不限速，来自 Workload.RequestRate）。
	RequestRate int
	// Target 已解析好的可达地址。
	Target LoadTarget
	// WorkDir 是客户端环境可见的工程目录（docker 下由执行层挂到 Env.WorkDir）。
	WorkDir string
	// Params 是本次执行携带的参数（**不参与进程环境**）。
	//
	// 来源：负载矩阵的 LoadCase.Params（平台不解释语义，由驱动翻译成命令行参数）。
	//
	// ★ 与 Environment 的区别（不要混用）：
	//
	//	Environment 会进 exec.Cmd.Env / docker -e —— 它是**真实进程环境变量**，
	//	值只能是字符串，且会泄漏给被测进程的子进程；
	//	Params 只供驱动读取并拼进命令，平台不把它交给执行层。
	//
	// 为什么不能塞进 Environment（早期实现踩过）：矩阵用例参数会因此变成进程环境变量，
	// 既丢失类型语义，又让「一个用例的参数」污染整个进程环境；更糟的是 Adapter 的
	// 参数契约会与「环境变量」绑死，将来换传递方式就得破坏兼容。
	//
	// 消费方注意：内置 HTTP 驱动只认 HTTPLoadParamConcurrency / HTTPLoadParamRequestRate
	// 两个键（其余键忽略）；需要更多维度的 Adapter 应自己实现 LoadDriver 去翻译自己的键。
	Params map[string]string
}

// MaxLoadConcurrency 是内置压测器（cmd/rsi-loadgen）硬编码的并发上限。
//
// 为什么是硬上限：每个并发一个连接/协程，宿主 fd 打爆后现象是「连接随机超时」，
// 看起来像被测程序的问题。放在契约层是为了让所有驱动引用同一个数字，
// 而不是各自记一个 4096。
const MaxLoadConcurrency = 4096

// ClampLoadConcurrency 把并发度收敛到 [0, MaxLoadConcurrency]，并返回是否发生了收敛。
//
// 返回 adjusted=true 表示原值越界（驱动应把它记进窗口事件 / 结果备注，
// 否则用户会以为参数生效了）。负值按 0 处理（0 的语义是「由驱动自决」）。
func ClampLoadConcurrency(n int) (clamped int, adjusted bool) {
	if n < 0 {
		return 0, true
	}
	if n > MaxLoadConcurrency {
		return MaxLoadConcurrency, true
	}
	return n, false
}

// LoadPlan 是驱动交给平台的「在客户端环境执行的命令」。
type LoadPlan struct {
	// Command 以 sh -c 语义执行。docker 下命令里的路径必须由 EnvPath / MustEnvPath
	// 产出（容器内相对路径），绝不允许宿主绝对路径 —— 与 container-serve-design.md
	// Part F / Shared Knowledge 第 1 条同一条硬约束。
	Command string
	// EnvVars 追加 -e / export（形如 "K=V"）。
	EnvVars []string
	// Timeout 命令超时；0 表示由平台按 DurationSeconds 推导（Duration*3 + 30s）。
	Timeout time.Duration
	// Protocol 声明的输出协议版本，当前只支持 "rsi.load.v1"。
	Protocol string
	// Extra 是**驱动侧**产生的补充指标，窗口结束后由平台并入 LoadReport.Extra。
	//
	// 与 LoadReport.Extra 的分工：后者来自客户端上报（需要压测器支持），
	// 前者是平台/驱动侧观测到的事实（如并发被收敛，见 LoadExtraConcurrencyClampedFrom）。
	// 合并时以客户端上报为准（不覆盖同名键）。
	Extra map[string]float64
}

// LoadReport 是一个采样窗口的指标（由平台解析客户端 stdout 得到）。
//
// 字段名即协议，客户端必须按此 JSON 结构输出一行：
//
//	RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":10,...}
type LoadReport struct {
	Schema        string             `json:"schema"`
	WindowSeconds float64            `json:"window_seconds"`
	Requests      int64              `json:"requests"`
	Errors        int64              `json:"errors"`
	Throughput    float64            `json:"throughput"` // 成功请求 / 秒
	ErrorRate     float64            `json:"error_rate"` // errors / requests（0~1）
	LatencyMS     map[string]float64 `json:"latency_ms"` // p50/p90/p95/p99/max/mean
	// Extra 是驱动自定义的补充指标（key 必须与 Manifest.MetricSchemas[].Name 对齐），
	// 平台原样并入 Metrics，不解释语义。
	Extra map[string]float64 `json:"extra,omitempty"`
	// Error 非空表示本窗口在客户端侧失败（平台据此判窗口失败）。
	Error string `json:"error,omitempty"`
}

// LoadDriver 是「怎么在客户端环境发压 + 怎么判业务正确」的可选能力。
//
// 实现者：语言 / 领域 Adapter（本轮只需 js 与 http 通用驱动）。
// 不实现该接口的 Adapter 自动走 once 自测量路径（零回归）。
//
// ★ 强制契约（F3 裁决，必须有这段 godoc，不许删）：
//
//	serve 模式下平台**不会**调用 Adapter.ValidateCorrectness —— 它跑的是
//	once 语义（把程序整跑一次），测的不是长驻实例。因此 VerifyProbe 是
//	serve 模式下**唯一**的业务正确性判据，实现方必须在这里做它在
//	ValidateCorrectness 里本来会做的一切校验（只是对象从一次性进程的
//	stdout 换成长驻实例的响应体）。
//
//	平台只负责两件与领域无关的事：(a) 探针必须返回 2xx/3xx；
//	(b) 同参数连续两次请求的 body 必须字节完全相同。除此之外的语义
//	判断全部归实现方。
//
//	反例（禁止）：VerifyProbe 直接 return nil。这等于整体关掉 serve 模式的
//	正确性门禁，且平台无法察觉（零值语义就是「通过」）。Code review 必查。
type LoadDriver interface {
	// BuildLoadPlan 产出在客户端环境执行的命令。
	BuildLoadPlan(ctx *Context, spec LoadSpec) (*LoadPlan, error)

	// ProbePath 返回业务探针路径（正确性判定用；空字符串等价 "/"）。
	ProbePath(ctx *Context) string

	// VerifyProbe 校验一次探针响应；返回 nil 表示通过。
	//
	// 平台已保证「同一参数连续两次请求的 body 字节完全相同」，因此实现方
	// 只需要校验语义（例如响应里的自校验字段），确定性由平台负责。
	// 注意：这是 serve 模式**唯一**的正确性判据（见上方强制契约）。
	VerifyProbe(ctx *Context, body []byte) error
}

// LoadDriverProvider 是 Adapter 声明压测能力的可选接口。
//
// 用可选接口而不是给 Adapter 核心接口加方法：一旦加进核心接口，11 个既有适配器
// 都要写一份空实现，「不实现 → 走 once」的三态能力矩阵就退化成「全部实现但返回 nil」，
// 平台将无法区分「没有压测能力」与「有但配置错了」。
type LoadDriverProvider interface {
	// LoadDriver 返回压测驱动；返回 nil 等价于「没有压测能力」。
	LoadDriver(ctx *Context) LoadDriver
}

// LoadDriverOf 取适配器的压测驱动（未实现或返回 nil → (nil, false)）。
//
// 返回值 ok 是 serve 模式判定的第一重条件（见 benchmark.ResolveEvalMode）：
// ok == false ⇒ 该程序永远走 once 自测量，行为与 PR #17 之前逐字节一致。
func LoadDriverOf(a Adapter, ctx *Context) (LoadDriver, bool) {
	if a == nil {
		return nil, false
	}
	provider, ok := a.(LoadDriverProvider)
	if !ok {
		return nil, false
	}
	driver := provider.LoadDriver(ctx)
	if driver == nil {
		return nil, false
	}
	return driver, true
}

// normalizeLoadProtocol 归一协议版本（空 → LoadProtocolV1）。
func normalizeLoadProtocol(protocol string) string {
	trimmed := strings.TrimSpace(protocol)
	if trimmed == "" {
		return LoadProtocolV1
	}
	return trimmed
}

// normalizeProbePath 归一探针路径（空 → "/"，无前导斜杠则补上）。
//
// 与 normalizeServePath 同语义，单独命名是为了让「压测探针」与「serve 就绪探针」
// 在调用点一眼可分（两者由不同组件提供，未来可能分化）。
func normalizeProbePath(p string) string {
	return normalizeServePath(p)
}

// parseLoadReportLine 从客户端合并输出里解析**最后一行**结果 JSON。
//
// 语义（见设计 B4「客户端 → 平台的指标回传协议」）：
//   - 客户端可以任意打日志；
//   - 平台只认以 LoadResultPrefix 开头的行，并取最后一行（客户端可能重试并打出多行）；
//   - 找不到该行 / JSON 非法 / schema 缺失或不匹配 → 返回错误（调用方补成 ErrLoadProtocol）。
//
// 注意：这里不校验 WindowSeconds / Requests 等业务字段的合理性——零值窗口由调用方
// 按「窗口失败」处理，本函数只负责「这行是不是一个可用的协议载荷」。
func parseLoadReportLine(output, protocol string) (*LoadReport, error) {
	want := normalizeLoadProtocol(protocol)
	chosen := ""
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, LoadResultPrefix) {
			continue
		}
		// 只记最后一行的载荷：前面的行可能是预热/重试留下的陈旧结果。
		chosen = strings.TrimSpace(strings.TrimPrefix(trimmed, LoadResultPrefix))
	}
	if chosen == "" {
		return nil, fmt.Errorf("未找到以 %q 开头的结果行（客户端必须输出一行协议结果）", LoadResultPrefix)
	}
	var report LoadReport
	if err := json.Unmarshal([]byte(chosen), &report); err != nil {
		return nil, fmt.Errorf("结果行 JSON 解析失败: %w", err)
	}
	if strings.TrimSpace(report.Schema) == "" {
		return nil, fmt.Errorf("结果行缺少 schema 字段（应为 %q）", want)
	}
	if got := strings.TrimSpace(report.Schema); got != want {
		return nil, fmt.Errorf("结果行协议版本不匹配（期望 %q，实际 %q）", want, got)
	}
	return &report, nil
}

// tailBytes 取字符串末尾 max 字节（max<=0 或未超长时返回全部），用于错误信息排障。
//
// 为什么取尾部而不是头部：客户端通常先打配置日志、最后打结果与失败原因，
// 真正的线索在末尾（与容器日志 tailLines 的取舍一致）。
func tailBytes(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}

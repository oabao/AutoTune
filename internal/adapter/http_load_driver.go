package adapter

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 本文件是**内置通用 HTTP 压测驱动**：Adapter 里一行委托即可获得 serve 压测能力。
//
//	func (a *Adapter) LoadDriver(ctx *adapter.Context) adapter.LoadDriver {
//	    return adapter.NewHTTPLoadDriver(adapter.HTTPLoadOptions{
//	        Path: "/api/bench", DeclaredMetrics: a.Describe().MetricSchemas,
//	    })
//	}
//
// # 边界（刻意不做的事）
//
//   - 不认识任何业务语义：只有 method / path / header / body-file / expect-status；
//   - 不采集自定义指标：LoadReport.Extra 需要压测器支持（rsi-loadgen 只产出内置性能指标），
//     因此 Adapter 若在 Manifest 里声明了额外指标，本驱动**明确报错**而不是静默返回空值
//     （见 BuildLoadPlan 的白名单校验）；
//   - 不加「让压测器执行任意采集指令」的透传通道（如 ExtraFlag）：那会把压测器变成
//     通用命令执行器，破坏单一职责并引入注入面。
//
// 需要这些能力的 Adapter 应当自己实现 LoadDriver（用自己的压测脚本），而不是扩展本驱动。

// 内置驱动的默认值（与 cmd/rsi-loadgen 的 flag 默认值保持一致）。
const (
	// httpLoadDefaultMethod 是未声明 HTTP 方法时的默认值。
	httpLoadDefaultMethod = "GET"
	// httpLoadDefaultConcurrency 是未声明并发度时的默认值（与 rsi-loadgen 一致）。
	httpLoadDefaultConcurrency = 8
	// httpLoadDefaultDurationSeconds 是未声明窗口时长时的默认值（与 rsi-loadgen 一致）。
	httpLoadDefaultDurationSeconds = 10
	// httpLoadName 是内置压测器的裸命令名（产物缺失时由平台兜底使用）。
	httpLoadName = defaultLoadgenName
)

// LoadExtraConcurrencyClampedFrom 是「并发被收敛」的留痕键（进 LoadReport.Extra）。
//
// 值为**原始**并发度。之所以要留痕：并发超过 MaxLoadConcurrency 时压测器只会按 4096 跑，
// 若不留痕，用户看到的是「调大并发吞吐不涨」，而事实上参数根本没生效。
const LoadExtraConcurrencyClampedFrom = "concurrency_clamped_from"

// LoadSpec.Params 里本驱动认识的键（用例级负载参数）。
//
// 为什么由驱动定义键名：Params 是「平台不解释语义的键值包」，认识哪些键是**驱动**的事。
// 导出它们，Adapter 就能把自己的 LoadDimension 名字对齐过来（避免两边各写一份字符串）。
const (
	// HTTPLoadParamConcurrency 是「并发度」的键名（覆盖 LoadSpec.Concurrency）。
	HTTPLoadParamConcurrency = "concurrency"
	// HTTPLoadParamRequestRate 是「限速 req/s」的键名（覆盖 LoadSpec.RequestRate）。
	HTTPLoadParamRequestRate = "request_rate"
)

// ErrUnsupportedSupplementalMetric 表示 Adapter 声明了内置驱动无法产出的补充指标。
var ErrUnsupportedSupplementalMetric = errors.New("内置 HTTP 压测驱动不支持自定义补充指标")

// builtinLoadMetricNames 是内置驱动**能**产出的指标名白名单。
//
// 来源：rsi-loadgen 的协议输出（throughput / error_rate / latency_ms.*）+ 平台侧资源采样
// （cpu_seconds / cpu_cores / memory_peak_bytes / memory_mean_bytes）。
// Adapter 的 Manifest 里出现白名单之外的指标名，意味着它指望 extra 通道有值，
// 而内置驱动永远给不出来 → 必须在建 plan 时就失败（见 BuildLoadPlan）。
var builtinLoadMetricNames = map[string]bool{
	"throughput":        true,
	"error_rate":        true,
	"latency_p50_ms":    true,
	"latency_p90_ms":    true,
	"latency_p95_ms":    true,
	"latency_p99_ms":    true,
	"latency_mean_ms":   true,
	"latency_max_ms":    true,
	"cpu_seconds":       true,
	"cpu_cores":         true,
	"memory_peak_bytes": true,
	"memory_mean_bytes": true,
}

// IsBuiltinLoadMetric 报告某指标名是否由内置压测通路（rsi-loadgen + 平台资源采样）产出。
//
// 为什么导出：Adapter 要把 Manifest 里声明的指标名填进 HTTPLoadOptions.DeclaredMetrics，
// 而 Manifest 往往同时声明了 once 语义的指标（如 latency_ms / memory_bytes——由被测程序
// 自己上报）。那些指标在 serve 模式下由平台换名产出（latency_p99_ms / memory_peak_bytes），
// 若原样传给内置驱动，会被判成「声明了驱动给不出的补充指标」而拒绝执行整条 serve 链路。
// Adapter 用本函数筛一遍，只把「内置通路真能产出」的声明传下去即可。
func IsBuiltinLoadMetric(name string) bool {
	return builtinLoadMetricNames[strings.TrimSpace(name)]
}

// HTTPLoadOptions 是通用 HTTP 压测的参数（零领域词汇：只有 method/path/header/body）。
type HTTPLoadOptions struct {
	// Method 是 HTTP 方法（默认 GET）。
	Method string
	// Path 是请求路径（默认 "/"）。
	Path string
	// Headers 是附加请求头（可选）。
	Headers map[string]string
	// BodyFile 是请求体文件（相对 WorkDir），为空表示无 body。
	//
	// 需要 POST 负载的场景由 Adapter 在工程目录里准备该文件（或挂载），
	// 平台只负责把路径交给压测器；docker 环境下会被转成容器内相对路径
	// （宿主绝对路径进容器必然不存在，见 container-serve-design.md Part F 第 1 条）。
	BodyFile string
	// ExpectStatus 是期望状态码（0 = 2xx/3xx 视为成功）。
	ExpectStatus int
	// DeclaredMetrics 是 Adapter Manifest 里声明的指标名（`Describe().MetricSchemas`）。
	//
	// 为什么要由调用方传进来：BuildLoadPlan 只拿到 *Context，而「声明了哪些指标」
	// 属于 Adapter 的能力声明（Manifest），不属于单次调用输入。传 nil 表示
	// 「没有额外指标声明」，等价于全部走内置指标。
	DeclaredMetrics []string
}

// httpLoadDriver 是 LoadDriver 的通用 HTTP 实现（无状态，可并发复用）。
type httpLoadDriver struct {
	opt HTTPLoadOptions
}

// NewHTTPLoadDriver 构造通用 HTTP 驱动；Adapter 里一行委托即可获得 serve 压测能力。
func NewHTTPLoadDriver(opt HTTPLoadOptions) LoadDriver {
	return &httpLoadDriver{opt: opt}
}

// BuildLoadPlan 拼出客户端命令。
//
// 命令形态（C3）：
//
//	{{loadgen}} -url {{target}}<path> -method GET -duration 10 -concurrency 8 -rate 0 -proto rsi.load.v1
//
// loadgenBin 由平台按 client 环境（local 宿主架构 / docker 目标架构）决定，通过 LoadSpec
// 无法感知，故由窗口执行器在命令前缀里注入占位符 {{loadgen}}，本函数只负责业务参数。
//
// 参数优先级：LoadSpec.Params（用例级，负载矩阵用）> LoadSpec 的结构化字段 > 内置默认值。
// 本驱动只认识 HTTPLoadParamConcurrency / HTTPLoadParamRequestRate 两个键，其余键忽略
// ——需要更多维度的 Adapter 应当自己实现 LoadDriver，而不是让通用驱动去猜键的含义。
func (d *httpLoadDriver) BuildLoadPlan(ctx *Context, spec LoadSpec) (*LoadPlan, error) {
	if err := d.validateDeclaredMetrics(); err != nil {
		return nil, err
	}
	method := strings.ToUpper(strings.TrimSpace(d.opt.Method))
	if method == "" {
		method = httpLoadDefaultMethod
	}
	path := normalizeProbePath(d.opt.Path)

	duration := spec.DurationSeconds
	if duration <= 0 {
		duration = httpLoadDefaultDurationSeconds
	}
	// 用例参数优先：负载矩阵的每个 case 用 Params 指定自己的负载形状
	// （平台只负责把 LoadCase.Params 原样放进 LoadSpec.Params，不认识键的含义）。
	concurrency := loadParamInt(spec.Params, HTTPLoadParamConcurrency, spec.Concurrency)
	if concurrency <= 0 {
		concurrency = httpLoadDefaultConcurrency
	}
	rate := loadParamInt(spec.Params, HTTPLoadParamRequestRate, spec.RequestRate)
	if rate < 0 {
		rate = 0
	}

	args := make([]string, 0, 12)
	args = append(args,
		LoadPlaceholderLoadgen,
		"-url", LoadPlaceholderTarget+path,
		"-method", method,
		"-duration", fmt.Sprintf("%d", duration),
	)
	// 并发上限收在平台层（MaxLoadConcurrency），越界时收敛并留痕（见 LoadExtraConcurrencyClampedFrom）。
	plan := &LoadPlan{Protocol: normalizeLoadProtocol(LoadProtocolV1)}
	if clamped, adjusted := ClampLoadConcurrency(concurrency); adjusted {
		logServeWarn("压测并发度 %d 超过内置压测器上限 %d，已收敛为 %d（并发过高会打爆宿主 fd，表现为随机超时）",
			concurrency, MaxLoadConcurrency, clamped)
		plan.Extra = map[string]float64{LoadExtraConcurrencyClampedFrom: float64(concurrency)}
		concurrency = clamped
	}
	args = append(args, "-concurrency", fmt.Sprintf("%d", concurrency))
	args = append(args, "-rate", fmt.Sprintf("%d", rate))
	args = append(args, "-proto", plan.Protocol)
	args = append(args, d.headerArgs()...)
	if status := d.opt.ExpectStatus; status > 0 {
		args = append(args, "-expect-status", fmt.Sprintf("%d", status))
	}
	bodyArg, err := d.bodyFileArg(ctx)
	if err != nil {
		return nil, err
	}
	if bodyArg != "" {
		args = append(args, "-body-file", bodyArg)
	}
	plan.Command = strings.Join(args, " ")
	// 命令超时由窗口执行器按 DurationSeconds 推导（Duration*3+30s）；
	// 这里显式给出同等值，便于直接调用 BuildLoadPlan 的场景（如单测）也拿到合理超时。
	plan.Timeout = time.Duration(duration)*time.Second*3 + 30*time.Second
	return plan, nil
}

// ProbePath 返回业务探针路径（正确性判定用）。
func (d *httpLoadDriver) ProbePath(_ *Context) string {
	return normalizeProbePath(d.opt.Path)
}

// VerifyProbe 校验一次探针响应。
//
// ★ 这是 serve 模式**唯一**的业务正确性判据（见 LoadDriver 的强制契约）。
//
// 内置驱动拿不到业务语义，因此只能做「语义无关」的校验：探针必须返回**非空**响应体。
// 平台已保证两件事（不由本函数负责）：响应码 2xx/3xx、同参数两次请求 body 字节相同。
//
// 空响应体几乎总意味着「服务活着但没有真正工作」（反向代理没接上、handler 空实现、
// 204 兜底），放行它等于把正确性门禁关掉。若某个服务确实返回空体，
// 应当实现自己的 LoadDriver 表达它的真实语义，而不是用内置驱动。
func (d *httpLoadDriver) VerifyProbe(_ *Context, body []byte) error {
	if len(body) == 0 {
		return errors.New("探针响应体为空，无法判定业务正确性（若该服务确实返回空响应，请实现自己的 LoadDriver，而不是使用内置 HTTP 驱动）")
	}
	if strings.TrimSpace(string(body)) == "" {
		return errors.New("探针响应体全是空白字符，无法判定业务正确性（疑似占位实现或代理未接上）")
	}
	return nil
}

// validateDeclaredMetrics 校验 Manifest 声明的指标是否都在内置白名单里。
//
// 语义：Manifest 是「这个程序能产出哪些指标」的声明，而优化目标从里面挑。
// 内置驱动产不出 extra 指标，若此时不报错，用户会看到「最小化 checksum 之后，
// 每轮 checksum 都是 0」——分值恒定、优化在空转，且没有任何错误提示。
func (d *httpLoadDriver) validateDeclaredMetrics() error {
	unsupported := make([]string, 0, len(d.opt.DeclaredMetrics))
	for _, name := range d.opt.DeclaredMetrics {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || builtinLoadMetricNames[trimmed] {
			continue
		}
		unsupported = append(unsupported, trimmed)
	}
	if len(unsupported) == 0 {
		return nil
	}
	sort.Strings(unsupported)
	return fmt.Errorf(
		"%w（Manifest 声明了 %q，但 extra 通道仅在 Adapter 自带压测脚本时可用）；请改用 Adapter 自带脚本路径，或从 Manifest 移除该指标",
		ErrUnsupportedSupplementalMetric, strings.Join(unsupported, ", "))
}

// loadParamInt 读取用例参数里的整数键（缺失 / 非法 → 回落 fallback）。
//
// 非法值只 warn 不报错：Params 来自用户配置，一个笔误不该让整轮优化直接失败，
// 但必须留痕，否则「配了没用」会变成无痕静默。
func loadParamInt(params map[string]string, key string, fallback int) int {
	raw := strings.TrimSpace(params[key])
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		logServeWarn("用例参数 %s=%q 不是整数，已回落 %d", key, raw, fallback)
		return fallback
	}
	return value
}

// headerArgs 渲染 `-header 'Key: Value'`（按 key 字典序，保证命令稳定可断言）。
func (d *httpLoadDriver) headerArgs() []string {
	if len(d.opt.Headers) == 0 {
		return nil
	}
	keys := make([]string, 0, len(d.opt.Headers))
	for key := range d.opt.Headers {
		if strings.TrimSpace(key) == "" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	args := make([]string, 0, len(keys)*2)
	for _, key := range keys {
		args = append(args, "-header", shellQuoteArg(strings.TrimSpace(key)+": "+strings.TrimSpace(d.opt.Headers[key])))
	}
	return args
}

// bodyFileArg 把 BodyFile 转成「客户端环境内可用」的路径表达。
//
// docker 环境下宿主绝对路径必须转成相对 workDir 的表达（否则容器内不存在该文件）；
// ctx 为 nil（内置 demo 路径）时按本机语义原样返回。
func (d *httpLoadDriver) bodyFileArg(ctx *Context) (string, error) {
	bodyFile := strings.TrimSpace(d.opt.BodyFile)
	if bodyFile == "" {
		return "", nil
	}
	if ctx == nil {
		return shellQuoteArg(bodyFile), nil
	}
	expr, err := MustEnvPath(ctx.ClientEnvironment(), ctx.WorkDir, bodyFile, "请求体文件")
	if err != nil {
		return "", err
	}
	return shellQuoteArg(expr), nil
}

// shellQuoteArg 在必要时给参数加单引号（POSIX sh 语义）。
//
// 只在含 shell 元字符时加引号：命令会被拼进 `sh -c`，不加引号时路径里的空格
// 会把一个参数拆成两个；而全部加引号又会让命令难以阅读与断言。
func shellQuoteArg(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, " \t\n'\"\\$`*?[]{}()<>|&;#!~=") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

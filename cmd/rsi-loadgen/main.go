// Command rsi-loadgen 是 RSI 平台内置的独立压测器。
//
// 设计依据：docs/design/serve-eval-design.md
//   - C2：stdout 单行输出 `RSI_LOAD_RESULT:<LoadReport JSON>`，字段名即协议；
//   - C3：内置 HTTP 驱动的命令拼装形如
//     `<loadgen> -url <baseURL><path> -method GET -duration 10 -concurrency 8 -rate 0 -proto rsi.load.v1`；
//   - C4：`{{loadgen}}` 占位符由平台（internal/adapter）替换成实际可执行文件路径，
//     本程序只负责「被这样调用时正确工作」，不感知自己的安装位置；
//   - B4/F-补5：纯静态（CGO_ENABLED=0）、可复现交叉编译、单进程内预热。
//
// 三条硬约束（实现层面）：
//  1. 延迟分位数不得用「全量排序」——内存必须 O(桶数) 且与请求数无关（见 histogram）；
//  2. 窗口到点必须等所有 worker 优雅退出再统计，不能直接 os.Exit 丢数据；
//  3. HTTP client 必须复用连接（MaxIdleConnsPerHost = 并发数），否则测出来的
//     是串行化后的延迟，而不是并发能力。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/bits"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// resultPrefix 是平台唯一的扫描锚点（internal/adapter 只认以它开头的行，取最后一行）。
	resultPrefix = "RSI_LOAD_RESULT:"
	// schemaVersion 是输出协议版本；平台当前只支持这一个值（见 C2 LoadPlan.Protocol）。
	schemaVersion = "rsi.load.v1"
	// defaultUserAgent 让被测服务的访问日志能一眼认出压测流量。
	defaultUserAgent = "rsi-loadgen/1"

	defaultDuration    = 10 * time.Second
	defaultConcurrency = 8
	defaultTimeout     = 5 * time.Second
	defaultMethod      = http.MethodGet
	defaultPath        = "/"
	// maxConcurrency 只是防止明显笔误（如 -concurrency 1000000 打爆宿主 fd 上限），
	// 不是性能主张。
	maxConcurrency = 4096
)

// loadReport 与 internal/adapter.LoadReport 的 JSON 结构逐字段一致（设计文档 C2）。
//
// 字段顺序即 JSON 输出顺序，不要随意调整：虽然 JSON 对象无序，但保持与
// 设计文档示例同序能让 diff 与排障更省力。
type loadReport struct {
	Schema        string             `json:"schema"`
	WindowSeconds float64            `json:"window_seconds"`
	Requests      int64              `json:"requests"`
	Errors        int64              `json:"errors"`
	Throughput    float64            `json:"throughput"`
	ErrorRate     float64            `json:"error_rate"`
	LatencyMS     map[string]float64 `json:"latency_ms"`
	Extra         map[string]float64 `json:"extra"`
	// Error 非空表示本窗口在客户端侧失败（平台据此判窗口失败，C2）。
	Error string `json:"error,omitempty"`
}

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
}

// ---------------------------------------------------------------------------
// 命令行解析
// ---------------------------------------------------------------------------

// secondsValue 是「秒数」类型的命令行参数。
//
// 之所以不直接用 flag.Duration：平台拼装命令时写的是 `-duration 10`（纯数字，
// 语义是秒，见 C3/C7），而 flag.Duration 会把裸数字解释成纳秒（10ns），
// 这是一个静默且致命的偏差。这里同时接受两种写法：
//
//	-duration 8        → 8s
//	-duration 500ms    → 500ms
type secondsValue struct {
	name string
	dur  time.Duration
}

func newSecondsValue(name string, def time.Duration) *secondsValue {
	return &secondsValue{name: name, dur: def}
}

func (v *secondsValue) String() string {
	if v == nil {
		return "0s"
	}
	return v.dur.String()
}

// Set 实现 flag.Value。
func (v *secondsValue) Set(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fmt.Errorf("-%s 需要一个时长，例如 8（秒）或 500ms", v.name)
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("-%s 的值 %q 不是有限数字", v.name, raw)
		}
		v.dur = time.Duration(f * float64(time.Second))
		return nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("-%s 无法解析 %q：需要秒数（如 8）或时长（如 800ms）", v.name, raw)
	}
	v.dur = d
	return nil
}

// stringList 是可重复出现的字符串参数（用于 -header）。
type stringList struct {
	values []string
}

func (s *stringList) String() string { return strings.Join(s.values, ",") }

func (s *stringList) Set(v string) error {
	s.values = append(s.values, v)
	return nil
}

// config 是一次压测的完整参数（已校验、已归一化）。
type config struct {
	target      *url.URL
	method      string
	header      http.Header
	body        []byte
	expectCode  int
	duration    time.Duration
	concurrency int
	rate        int
	timeout     time.Duration
	warmup      time.Duration
	quiet       bool
	// description 用于人类可读日志（不含凭据，只含 URL）。
	description string
}

// parseConfig 解析并校验命令行参数。
//
// 返回 flag.ErrHelp 表示用户显式要了帮助信息（此时 FlagSet 已把 usage 打到 stderr）。
func parseConfig(args []string, stderr io.Writer) (*config, error) {
	fs := flag.NewFlagSet("rsi-loadgen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "rsi-loadgen —— RSI 平台内置压测器（输出协议 %s）\n\n", schemaVersion)
		fmt.Fprintf(stderr, "用法：\n  rsi-loadgen -url http://127.0.0.1:8080 -duration 8 -concurrency 8\n")
		fmt.Fprintf(stderr, "  # 成功时 stdout 输出一行：\n")
		fmt.Fprintf(stderr, "  # %s{\"schema\":\"%s\",...}\n\n", resultPrefix, schemaVersion)
		fmt.Fprintf(stderr, "参数：\n")
		fs.PrintDefaults()
	}

	var (
		urlRaw       = fs.String("url", "", "目标 BaseURL，例如 http://127.0.0.1:32796（必填）")
		methodRaw    = fs.String("method", defaultMethod, "HTTP 方法（默认 GET）")
		pathRaw      = fs.String("path", defaultPath, "请求路径（默认 /）；未显式指定时不覆盖 -url 自带的路径")
		concurrency  = fs.Int("concurrency", defaultConcurrency, "并发 worker 数（>0）")
		rate         = fs.Int("rate", 0, "限速（req/s，0 = 不限速；全局共享一个令牌桶）")
		expectCode   = fs.Int("expect-status", 0, "期望状态码（0 = 2xx/3xx 视为成功）")
		protocol     = fs.String("proto", schemaVersion, "输出协议版本，当前只支持 "+schemaVersion)
		bodyLiteral  = fs.String("body", "", "请求体字面量（与 -body-file 互斥）")
		bodyFile     = fs.String("body-file", "", "请求体文件路径（相对当前工作目录；与 -body 互斥）")
		quiet        = fs.Bool("quiet", false, "不输出人类可读的过程日志（只保留 RSI_LOAD_RESULT 行）")
		duration     = newSecondsValue("duration", defaultDuration)
		timeout      = newSecondsValue("timeout", defaultTimeout)
		warmup       = newSecondsValue("warmup", 0)
		headerValues = &stringList{}
	)
	fs.Var(duration, "duration", "采样时长（秒，默认 10；也接受 500ms 这类写法）")
	fs.Var(timeout, "timeout", "单请求超时（秒，默认 5；也接受 500ms 这类写法）")
	fs.Var(warmup, "warmup", "预热时长（秒，默认 0；预热数据全部丢弃）")
	fs.Var(headerValues, "header", "附加请求头，可重复，形如 -header 'Key: Value'")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	// 只有用户显式写了 -path 才覆盖 URL 自带路径。
	//
	// 原因：平台的内置 HTTP 驱动有两种拼装风格（C3 示例是
	// `-url {{target.BaseURL}}{{path}}`），两种都必须能工作：
	//   -url http://h:p/api/bench                → 打 /api/bench
	//   -url http://h:p -path /api/bench         → 打 /api/bench
	// 若默认值 "/" 无条件覆盖，"http://h:p/api/bench" 会被悄悄改成 "/"，测错目标。
	pathExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "path" {
			pathExplicit = true
		}
	})

	cfg := &config{
		concurrency: *concurrency,
		rate:        *rate,
		expectCode:  *expectCode,
		duration:    duration.dur,
		timeout:     timeout.dur,
		warmup:      warmup.dur,
		quiet:       *quiet,
	}

	if err := validatePositive("duration", cfg.duration); err != nil {
		return nil, err
	}
	if err := validatePositive("timeout", cfg.timeout); err != nil {
		return nil, err
	}
	if cfg.warmup < 0 {
		return nil, fmt.Errorf("-warmup 不能为负，当前 %s", cfg.warmup)
	}
	if cfg.concurrency < 1 || cfg.concurrency > maxConcurrency {
		return nil, fmt.Errorf("-concurrency 必须在 1..%d 之间，当前 %d", maxConcurrency, cfg.concurrency)
	}
	if cfg.rate < 0 {
		return nil, fmt.Errorf("-rate 不能为负（0 表示不限速），当前 %d", cfg.rate)
	}
	if want := strings.TrimSpace(*protocol); want != "" && want != schemaVersion {
		return nil, fmt.Errorf("-proto 只支持 %q，当前 %q", schemaVersion, want)
	}

	method, err := normalizeMethod(*methodRaw)
	if err != nil {
		return nil, err
	}
	cfg.method = method

	header, err := parseHeaders(headerValues.values)
	if err != nil {
		return nil, err
	}
	if header.Get("User-Agent") == "" {
		header.Set("User-Agent", defaultUserAgent)
	}
	cfg.header = header

	if *bodyLiteral != "" && *bodyFile != "" {
		return nil, errors.New("-body 与 -body-file 不能同时指定，请只保留一个")
	}
	switch {
	case *bodyLiteral != "":
		cfg.body = []byte(*bodyLiteral)
	case *bodyFile != "":
		raw, readErr := os.ReadFile(*bodyFile)
		if readErr != nil {
			return nil, fmt.Errorf("读取 -body-file %q 失败：%w", *bodyFile, readErr)
		}
		cfg.body = raw
	}

	target, err := resolveTargetURL(strings.TrimSpace(*urlRaw), *pathRaw, pathExplicit)
	if err != nil {
		return nil, err
	}
	cfg.target = target

	cfg.description = fmt.Sprintf("%s %s（并发 %d，限速 %s，采样 %s，预热 %s）",
		cfg.method, cfg.target.String(), cfg.concurrency, describeRate(cfg.rate),
		cfg.duration, cfg.warmup)
	return cfg, nil
}

func validatePositive(name string, d time.Duration) error {
	if d <= 0 {
		return fmt.Errorf("-%s 必须大于 0，当前 %s", name, d)
	}
	return nil
}

func describeRate(rate int) string {
	if rate <= 0 {
		return "不限速"
	}
	return fmt.Sprintf("%d req/s", rate)
}

// normalizeMethod 把 HTTP 方法统一成大写并做最基本的合法性校验。
func normalizeMethod(raw string) (string, error) {
	m := strings.ToUpper(strings.TrimSpace(raw))
	if m == "" {
		return "", errors.New("-method 不能为空")
	}
	for i := 0; i < len(m); i++ {
		c := m[i]
		if (c < 'A' || c > 'Z') && c != '-' {
			return "", fmt.Errorf("-method %q 含非法字符，HTTP 方法只允许字母与连字符", raw)
		}
	}
	return m, nil
}

// parseHeaders 把 `Key: Value` / `Key=Value` 形式的原始字符串解析成 http.Header。
func parseHeaders(raw []string) (http.Header, error) {
	header := http.Header{}
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		sep := strings.IndexAny(trimmed, ":=")
		if sep <= 0 {
			return nil, fmt.Errorf("-header %q 格式错误：需要 'Key: Value' 或 'Key=Value'", item)
		}
		key := strings.TrimSpace(trimmed[:sep])
		value := strings.TrimSpace(trimmed[sep+1:])
		if key == "" {
			return nil, fmt.Errorf("-header %q 缺少头名", item)
		}
		header.Add(key, value)
	}
	return header, nil
}

// resolveTargetURL 把 -url 与 -path 归一成一个绝对 URL。
//
// 规则：
//   - -url 必须是 http/https 且带 host；
//   - 显式指定 -path 时覆盖 URL 的路径（并支持 -path '/x?y=1' 带查询串）；
//   - 未显式指定时保留 URL 自带路径，仅当 URL 路径为空时补 "/"。
func resolveTargetURL(rawURL, rawPath string, pathExplicit bool) (*url.URL, error) {
	if rawURL == "" {
		return nil, errors.New("-url 必填，例如 -url http://127.0.0.1:32796")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("-url %q 无法解析：%w", rawURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("-url %q 的 scheme 必须是 http 或 https，当前 %q", rawURL, u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("-url %q 缺少主机名与端口", rawURL)
	}

	if pathExplicit {
		path, query := splitPathQuery(rawPath)
		if path == "" {
			path = defaultPath
		}
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		u.Path = path
		u.RawPath = ""
		if query != "" {
			u.RawQuery = query
		}
	} else if u.Path == "" {
		u.Path = defaultPath
	}
	return u, nil
}

// splitPathQuery 拆开 "path?query"，避免把 '?' 当成路径字符。
func splitPathQuery(raw string) (string, string) {
	if idx := strings.IndexByte(raw, '?'); idx >= 0 {
		return raw[:idx], raw[idx+1:]
	}
	return raw, ""
}

// ---------------------------------------------------------------------------
// 入口
// ---------------------------------------------------------------------------

// runCLI 执行一次命令行调用，返回进程退出码。
//
// 退出码语义：
//
//	0 = 产出合法报告（即使 error_rate 很高：那是被测服务的问题，不是压测器的问题）
//	1 = 压测器自身失败（报告里带 error 字段）
//	2 = 参数错误（同样尽力输出一行带 error 的报告，便于平台把原因带回事件流）
func runCLI(args []string, stdout, stderr io.Writer) int {
	cfg, err := parseConfig(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "rsi-loadgen: %v\n", err)
		writeReport(stdout, errorReport("参数错误：%v", err))
		return 2
	}

	// 支持 Ctrl-C：取消后 worker 优雅退出，已采集的数据仍然输出（不丢样本）。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger := io.Writer(io.Discard)
	if !cfg.quiet {
		logger = stderr
		fmt.Fprintf(logger, "rsi-loadgen: %s\n", cfg.description)
	}

	rep := runLoadgen(ctx, cfg, logger)
	writeReport(stdout, rep)
	if rep.Error != "" {
		return 1
	}
	return 0
}

// writeReport 输出协议行。这是本程序与平台之间唯一的通信通道。
func writeReport(w io.Writer, rep *loadReport) {
	if rep.LatencyMS == nil {
		rep.LatencyMS = map[string]float64{}
	}
	if rep.Extra == nil {
		rep.Extra = map[string]float64{}
	}
	payload, err := json.Marshal(rep)
	if err != nil {
		// 理论上不可达（loadReport 只含标量与 map），但协议行绝不能缺。
		fmt.Fprintf(w, "%s%s\n", resultPrefix,
			`{"schema":"`+schemaVersion+`","error":"报告序列化失败"}`)
		return
	}
	fmt.Fprintf(w, "%s%s\n", resultPrefix, payload)
}

// errorReport 构造一份「客户端侧失败」的报告。
func errorReport(format string, args ...any) *loadReport {
	return &loadReport{
		Schema:    schemaVersion,
		LatencyMS: map[string]float64{},
		Extra:     map[string]float64{},
		Error:     fmt.Sprintf(format, args...),
	}
}

// runLoadgen 执行完整压测：可选预热阶段（结果丢弃）+ 测量阶段（产出报告）。
func runLoadgen(ctx context.Context, cfg *config, logger io.Writer) *loadReport {
	tpl := &requestTemplate{
		method:       cfg.method,
		target:       cfg.target.String(),
		header:       cfg.header,
		body:         cfg.body,
		expectStatus: cfg.expectCode,
	}
	client := newHTTPClient(cfg)
	defer closeIdleConnections(client)

	// 预热：与测量阶段参数完全一致，只是不统计。目的是把 TCP 握手、TLS 协商、
	// 服务端连接池扩张、JIT 预热这些一次性成本排除在窗口统计之外（B4）。
	if cfg.warmup > 0 {
		warm := runPhase(ctx, client, tpl, cfg.timeout, phaseRequest{
			window:      cfg.warmup,
			concurrency: cfg.concurrency,
			rate:        cfg.rate,
		})
		fmt.Fprintf(logger, "rsi-loadgen: 预热结束，用时 %.2fs，完成 %d 请求（结果丢弃）\n",
			warm.elapsed.Seconds(), warm.requests)
		if err := ctx.Err(); err != nil {
			return errorReport("预热阶段被中断：%v", err)
		}
	}

	measured := runPhase(ctx, client, tpl, cfg.timeout, phaseRequest{
		window:      cfg.duration,
		concurrency: cfg.concurrency,
		rate:        cfg.rate,
	})
	if err := ctx.Err(); err != nil {
		return errorReport("采样阶段被中断：%v", err)
	}
	fmt.Fprintf(logger, "rsi-loadgen: 采样结束，用时 %.2fs，请求 %d，错误 %d\n",
		measured.elapsed.Seconds(), measured.requests, measured.errors)
	if measured.errors > 0 {
		// 失败请求的耗时只作排障参考：里面混着排队与超时，绝不能进 latency_ms。
		fmt.Fprintf(logger, "rsi-loadgen: 失败请求 %d 个，其耗时均值 %.3fms（仅诊断，不进协议）\n",
			measured.errors, measured.bad.meanNS()/float64(time.Millisecond))
		for _, msg := range measured.sampleErrors {
			fmt.Fprintf(logger, "rsi-loadgen: 失败原因样本：%s\n", msg)
		}
	}

	return reportFromPhase(measured)
}

// reportFromPhase 把一次采样阶段的统计翻译成协议报告。
func reportFromPhase(ph *phaseResult) *loadReport {
	rep := &loadReport{
		Schema:        schemaVersion,
		WindowSeconds: roundTo(ph.elapsed.Seconds(), 3),
		Requests:      ph.requests,
		Errors:        ph.errors,
		LatencyMS:     map[string]float64{},
		Extra:         map[string]float64{},
	}

	if ph.requests > 0 {
		rep.ErrorRate = roundTo(float64(ph.errors)/float64(ph.requests), 6)
	}
	if ph.elapsed > 0 {
		// throughput 的口径是「成功请求 / 秒」（C2 注释），失败请求不计入。
		rep.Throughput = roundTo(float64(ph.ok.count)/ph.elapsed.Seconds(), 3)
	}

	// 延迟只统计成功请求（失败请求的耗时里含排队/超时，混进来会污染指标）。
	for name, p := range map[string]float64{
		"p50": 0.50,
		"p90": 0.90,
		"p95": 0.95,
		"p99": 0.99,
	} {
		rep.LatencyMS[name] = roundTo(ph.ok.quantileNS(p)/float64(time.Millisecond), 3)
	}
	rep.LatencyMS["max"] = roundTo(float64(ph.ok.maxNs)/float64(time.Millisecond), 3)
	rep.LatencyMS["mean"] = roundTo(ph.ok.meanNS()/float64(time.Millisecond), 3)

	if ph.requests == 0 {
		// 一个请求都没完成，说明参数或网络彻底不通，必须显式报错，
		// 否则平台会把「0 请求、0 错误」当成一个合法的空窗口。
		rep.Error = "窗口内没有完成任何请求（请检查 duration/concurrency/rate 是否过小，或目标地址是否可达）"
	}
	return rep
}

// roundTo 保留 digits 位小数，避免 JSON 里出现 1.2000000000000002 这类噪声。
func roundTo(v float64, digits int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	scale := math.Pow(10, float64(digits))
	return math.Round(v*scale) / scale
}

// ---------------------------------------------------------------------------
// HTTP 客户端
// ---------------------------------------------------------------------------

// newHTTPClient 构造一个「为压测而生」的 client。
//
// 关键点（最容易踩的坑）：
//   - MaxIdleConnsPerHost 默认是 2。不显式调到并发数，高并发会被连接池串行化，
//     测出来的是「2 并发」的延迟，而不是 --concurrency 的并发能力；
//   - DisableKeepAlives 必须为 false（默认），否则每个请求都重连；
//   - HTTP/2 关闭：h2 会在单连接上多路复用，让「并发数」语义变模糊，
//     测 HTTP 吞吐时用 http/1.1 连接池更可解释。
func newHTTPClient(cfg *config) *http.Client {
	dialer := &net.Dialer{
		Timeout:   cfg.timeout,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          cfg.concurrency * 2,
		MaxIdleConnsPerHost:   cfg.concurrency,
		MaxConnsPerHost:       0, // 0 = 不限，由 worker 数天然封顶
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   cfg.timeout,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 0, // 交给 client.Timeout 统一管
	}
	return &http.Client{
		Transport: transport,
		Timeout:   cfg.timeout,
	}
}

func closeIdleConnections(c *http.Client) {
	if c == nil {
		return
	}
	if tr, ok := c.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

// requestTemplate 是「一个请求的不可变模板」，worker 每次据此构造新请求。
type requestTemplate struct {
	method       string
	target       string
	header       http.Header
	body         []byte
	expectStatus int
}

// newRequest 构造一次请求。请求体用 bytes.Reader，因此每个请求都需要新的 Reader。
func (t *requestTemplate) newRequest(ctx context.Context) (*http.Request, error) {
	var body io.Reader
	if len(t.body) > 0 {
		body = bytes.NewReader(t.body)
	}
	req, err := http.NewRequestWithContext(ctx, t.method, t.target, body)
	if err != nil {
		return nil, err
	}
	for key, values := range t.header {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	return req, nil
}

// requestOutcome 是一次请求的结果。
type requestOutcome struct {
	dur time.Duration
	err error
}

// send 执行一次请求并返回耗时（含读完响应体的时间）。
//
// 必须把 body 读完并关闭：HTTP/1.1 的 keep-alive 只有在响应体被完全消费后才会
// 把连接放回池子。只 Close 不读会让 Transport 直接丢弃该连接，下一次请求重新握手
// ——这会同时抬高延迟并压垮目标服务的 TIME_WAIT。
func send(parent context.Context, client *http.Client, tpl *requestTemplate, timeout time.Duration) requestOutcome {
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	req, err := tpl.newRequest(ctx)
	if err != nil {
		return requestOutcome{dur: time.Since(start), err: fmt.Errorf("构造请求失败: %w", err)}
	}

	resp, err := client.Do(req)
	if err != nil {
		return requestOutcome{dur: time.Since(start), err: fmt.Errorf("请求失败: %w", err)}
	}
	_, copyErr := io.Copy(io.Discard, resp.Body)
	closeErr := resp.Body.Close()
	dur := time.Since(start)

	if copyErr != nil {
		return requestOutcome{dur: dur, err: fmt.Errorf("读取响应体失败: %w", copyErr)}
	}
	if closeErr != nil {
		return requestOutcome{dur: dur, err: fmt.Errorf("关闭响应体失败: %w", closeErr)}
	}
	if !statusMatches(resp.StatusCode, tpl.expectStatus) {
		return requestOutcome{dur: dur, err: fmt.Errorf("状态码 %d 不是期望值", resp.StatusCode)}
	}
	return requestOutcome{dur: dur}
}

// statusMatches 判定状态码是否算成功：未指定期望值时 2xx/3xx 都算成功。
func statusMatches(code, expect int) bool {
	if expect != 0 {
		return code == expect
	}
	return code >= 200 && code < 400
}

// ---------------------------------------------------------------------------
// 并发模型
// ---------------------------------------------------------------------------

// phaseRequest 描述一个采样阶段（预热或测量）。
type phaseRequest struct {
	window      time.Duration
	concurrency int
	rate        int
}

// phaseResult 是一个阶段结束后的合并统计。
type phaseResult struct {
	elapsed  time.Duration
	requests int64
	errors   int64
	// ok 只记录成功请求的延迟（用于 latency_ms）。
	ok *histogram
	// bad 记录失败请求的延迟，只用于排障日志，不进协议（避免污染打分指标）。
	bad *histogram
	// sampleErrors 是前若干个失败的原始错误（去重），仅在日志里输出。
	//
	// 没有它的话，「error_rate = 1」这种最常见的排障场景只能靠猜：到底是
	// connection refused、证书错误，还是状态码不匹配，光看数字无法区分。
	sampleErrors []string
}

// maxSampleErrors 是每个阶段保留的失败原因条数上限。
const maxSampleErrors = 3

// runPhase 起 concurrency 个 worker 打 window 时长，等全部 worker 优雅退出后合并统计。
//
// 关于「优雅退出」：这里刻意**不用** ctx 取消来终止在途请求。用 ctx 取消会把
// 窗口边界上的正常请求变成 error，人为抬高 error_rate。正确做法是：
//   - worker 在**发起下一个请求之前**检查 deadline；
//   - 在途请求带着自己的 timeout 正常跑完并计入统计；
//   - elapsed 取「从开始到最后一个 worker 退出」的真实墙钟。
//
// 代价是窗口可能比 window 多出最多一个 timeout 的尾巴，这比丢样本划算，
// 且 window_seconds 报的是真实墙钟，throughput 的口径依然自洽。
func runPhase(parent context.Context, client *http.Client, tpl *requestTemplate,
	timeout time.Duration, ph phaseRequest) *phaseResult {

	concurrency := ph.concurrency
	if concurrency < 1 {
		concurrency = 1
	}
	window := ph.window
	if window <= 0 {
		window = time.Nanosecond
	}

	deadline := time.Now().Add(window)
	// 限速器全局共享一个：N 个 worker 各自建桶会变成 N*rate，这是最常见的限速实现错误。
	limiter := newRateLimiter(ph.rate)

	workers := make([]*worker, 0, concurrency)
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		w := &worker{
			client:  client,
			tpl:     tpl,
			timeout: timeout,
			ok:      newHistogram(),
			bad:     newHistogram(),
		}
		workers = append(workers, w)
		wg.Add(1)
		go func(w *worker) {
			defer wg.Done()
			w.run(parent, deadline, limiter)
		}(w)
	}
	wg.Wait()
	elapsed := time.Since(start)

	merged := &phaseResult{
		elapsed: elapsed,
		ok:      newHistogram(),
		bad:     newHistogram(),
	}
	// 去重聚合各 worker 的失败原因样本（保持确定性顺序：按 worker 序号）。
	seen := make(map[string]bool, maxSampleErrors)
	for _, w := range workers {
		merged.requests += w.requests
		merged.errors += w.errors
		merged.ok.merge(w.ok)
		merged.bad.merge(w.bad)
		for _, msg := range w.sampleErrs {
			if len(merged.sampleErrors) >= maxSampleErrors {
				break
			}
			if seen[msg] {
				continue
			}
			seen[msg] = true
			merged.sampleErrors = append(merged.sampleErrors, msg)
		}
	}
	return merged
}

// worker 是一个并发单元。
//
// 每个 worker 持有自己的直方图，避免所有 worker 抢同一把锁（锁竞争会串行化
// 统计路径，既影响吞吐也影响延迟测量精度）。结束时一次性合并。
type worker struct {
	client   *http.Client
	tpl      *requestTemplate
	timeout  time.Duration
	ok       *histogram
	bad      *histogram
	requests int64
	errors   int64
	// sampleErrs 是前若干个失败原因（仅本 worker 写，合并时由主 goroutine 读）。
	sampleErrs []string
}

func (w *worker) run(parent context.Context, deadline time.Time, limiter *rateLimiter) {
	for {
		if parent.Err() != nil {
			return
		}
		if !time.Now().Before(deadline) {
			return
		}

		if limiter != nil {
			slot, ok := limiter.reserve(deadline)
			if !ok {
				return // 本窗口的配额已用尽
			}
			if !sleepUntil(parent, slot) {
				return
			}
			if !time.Now().Before(deadline) {
				return
			}
		}

		outcome := send(parent, w.client, w.tpl, w.timeout)
		w.requests++
		if outcome.err != nil {
			w.errors++
			w.bad.record(int64(outcome.dur))
			if len(w.sampleErrs) < maxSampleErrors {
				w.sampleErrs = append(w.sampleErrs, outcome.err.Error())
			}
			continue
		}
		w.ok.record(int64(outcome.dur))
	}
}

// sleepUntil 睡到 t；ctx 取消时提前返回 false。
func sleepUntil(ctx context.Context, t time.Time) bool {
	d := time.Until(t)
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// rateLimiter 是全局共享的令牌桶（等间隔放行，突发上限 1 个）。
//
// 用「预约下一个时间片」而不是「桶 + 补充 goroutine」：前者不需要常驻 goroutine，
// 也不会因为补充间隔而出现突发，限速精度直接等于 interval 精度。
type rateLimiter struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

// newRateLimiter 返回 nil 表示不限速（调用方需要用 nil 判断）。
func newRateLimiter(rate int) *rateLimiter {
	if rate <= 0 {
		return nil
	}
	interval := time.Second / time.Duration(rate)
	if interval <= 0 {
		// rate > 1e9 时整除会归零，退化成「不限速」会违背用户意图，这里保留最小间隔。
		interval = time.Nanosecond
	}
	return &rateLimiter{interval: interval}
}

// reserve 预约下一个发送时间片；返回 false 表示本窗口配额已用尽。
func (l *rateLimiter) reserve(deadline time.Time) (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	if l.next.Before(now) {
		l.next = now
	}
	slot := l.next
	if slot.After(deadline) {
		return time.Time{}, false
	}
	l.next = slot.Add(l.interval)
	return slot, true
}

// ---------------------------------------------------------------------------
// 延迟直方图（分位数）
// ---------------------------------------------------------------------------

// 直方图参数：
//
//	histSubBits    = 6  → 每个 2 的幂区间分 64 个子桶，桶宽 ≤ 1/64 ≈ 1.56%，
//	                      分位数用桶中点估计，相对误差上界 ≈ 0.78%（远优于 5% 要求）；
//	histMaxExponent= 34 → 上界 2^34 ns ≈ 17.2s（超过则饱和进最后一个桶）。
//
// 内存恒定为 histBuckets * 8 字节 ≈ 15 KiB，与请求数完全无关
// （这是不能用 sort 的原因：100 万样本 × 8 字节 = 8 MB，且排序 O(n log n)）。
const (
	histSubBits     = 6
	histSubCount    = 1 << histSubBits
	histMaxExponent = 34
	histBuckets     = (histMaxExponent - histSubBits + 2) << histSubBits
)

// histogram 是固定桶的延迟直方图（单位：纳秒）。
//
// 桶编号规则（自研的紧凑编码，等价于 HDR 的分段线性桶）：
//
//	v < 64            → 桶号 = v（1ns 精度）
//	v >= 64, e=floor(log2(v))
//	                  → 桶号 = ((e-6+1) << 6) | ((v >> (e-6)) - 64)
//
// 解码时第 k 段的桶宽为 2^(k-1) ns，故桶的**相对**宽度恒为 1/64。
type histogram struct {
	buckets [histBuckets]int64
	count   int64
	sumNs   int64
	minNs   int64
	maxNs   int64
}

func newHistogram() *histogram {
	return &histogram{}
}

// record 记录一个样本（纳秒）。
func (h *histogram) record(ns int64) {
	if ns < 0 {
		ns = 0
	}
	h.count++
	// 饱和加法：极端情况下（超大并发 × 超长样本）宁可让 mean 偏小，也不能溢出成负数。
	if h.sumNs <= math.MaxInt64-ns {
		h.sumNs += ns
	} else {
		h.sumNs = math.MaxInt64
	}
	if h.count == 1 || ns < h.minNs {
		h.minNs = ns
	}
	if ns > h.maxNs {
		h.maxNs = ns
	}
	h.buckets[bucketIndex(ns)]++
}

// merge 把 other 合并进 h（用于合并各 worker 的本地直方图）。
func (h *histogram) merge(other *histogram) {
	if other == nil || other.count == 0 {
		return
	}
	for i := 0; i < histBuckets; i++ {
		h.buckets[i] += other.buckets[i]
	}
	if h.count == 0 || other.minNs < h.minNs {
		h.minNs = other.minNs
	}
	if other.maxNs > h.maxNs {
		h.maxNs = other.maxNs
	}
	h.count += other.count
	if h.sumNs <= math.MaxInt64-other.sumNs {
		h.sumNs += other.sumNs
	} else {
		h.sumNs = math.MaxInt64
	}
}

// meanNS 返回算术均值（纳秒，精确值，不做桶估计）。
func (h *histogram) meanNS() float64 {
	if h == nil || h.count == 0 {
		return 0
	}
	return float64(h.sumNs) / float64(h.count)
}

// quantileNS 返回第 p 分位（0<p<=1）的延迟，单位纳秒。
//
// 返回桶区间中点：误差上界是半个桶宽，即 ≤ 0.78%。
// 用最近秩（ceil(p*n)）而不是线性插值，语义与「排序后取第 k 个」一致，
// 便于测试直接和排序结果对照。
func (h *histogram) quantileNS(p float64) float64 {
	if h == nil || h.count == 0 {
		return 0
	}
	if p <= 0 {
		return 0
	}
	if p > 1 {
		p = 1
	}
	rank := int64(math.Ceil(p * float64(h.count)))
	if rank < 1 {
		rank = 1
	}
	if rank > h.count {
		rank = h.count
	}

	var cumulative int64
	for i := 0; i < histBuckets; i++ {
		c := h.buckets[i]
		if c == 0 {
			continue
		}
		if cumulative+c >= rank {
			low, high := bucketBounds(i)
			return float64(low+high) / 2
		}
		cumulative += c
	}
	// 理论不可达（count 与 buckets 必须自洽），兜底用精确 max。
	return float64(h.maxNs)
}

// bucketIndex 把纳秒值映射到桶号。
func bucketIndex(ns int64) int {
	if ns <= 0 {
		return 0
	}
	e := bits.Len64(uint64(ns)) - 1
	if e < histSubBits {
		return int(ns) // 1..63 ns，1ns 精度
	}
	shift := uint(e - histSubBits)
	sub := int(uint64(ns)>>shift) - histSubCount // 0..63
	idx := ((e - histSubBits + 1) << histSubBits) + sub
	if idx >= histBuckets {
		return histBuckets - 1 // 饱和：> 17.2s 的样本全部落进最后一桶
	}
	return idx
}

// bucketBounds 返回桶号对应的 [low, high] 纳秒区间（闭区间）。
func bucketBounds(idx int) (int64, int64) {
	if idx <= 0 {
		return 0, 0
	}
	if idx < histSubCount {
		v := int64(idx)
		return v, v // 1ns 精度，区间退化为一个点
	}
	group := idx / histSubCount
	sub := idx % histSubCount
	shift := uint(group - 1)
	low := int64(histSubCount+sub) << shift
	high := low + (int64(1) << shift) - 1
	return low, high
}

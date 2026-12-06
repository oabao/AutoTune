package phpadapter

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件负责「运行目标程序」：把统一参数模型翻译为 PHP 的启动形态。
//
// 三种运行形态（serve_mode）：
//  1. cli     ：`php [opts] entry.php [args]`——一次性脚本 / 命令行工具；
//  2. builtin ：`php [opts] -S 127.0.0.1:<port> -t <docroot> [router]`
//     ——PHP 内置 HTTP 服务器，零依赖启动，适合本地 Benchmark；
//  3. fpm     ：`php-fpm -F -y <临时 pool 配置>`——最接近生产形态，
//     并发参数（pm.max_children 等）在此生效。
//
// collect/benchmark 恒走 CLI 一次性执行（内置服务器/php-fpm 会阻塞，不适合采集）。

// 运行模式常量，对应「一次负载」「benchmark」「常驻服务」三种采集语义。
const (
	runModeOnce  = "once"
	runModeBench = "bench"
	runModeServe = "serve"
)

// runSpec 是一次「可执行命令」的完整描述。
type runSpec struct {
	// Dir 是命令工作目录。
	Dir string
	// Bin 是可执行文件（php 或 php-fpm）。
	Bin string
	// Args 是传给 Bin 的参数（已包含 SAPI 选项与入口）。
	Args []string
	// Env 是需要额外注入的环境变量（KEY=VALUE 前缀形式内联到 shell 命令里）。
	Env [][2]string
	// Entry 是最终使用的入口脚本路径。
	Entry string
	// Mode 是运行模式（once / bench / serve）。
	Mode string
	// IniOverrides 是本次注入的 ini 覆盖项（"key=value" 形式，便于审计）。
	IniOverrides []string
	// TempFiles 是需随进程生命周期清理的临时文件（php-fpm pool 配置）。
	TempFiles []string
	// ExtraMounts 是 serve 容器需要额外挂载的宿主文件（php-fpm pool 配置，只读）。
	// local 分支恒为空：宿主进程直接读 TempFiles 里的路径，不需要挂载。
	ExtraMounts []adapter.EnvMount
}

// envList 返回 exec.Cmd.Env 语义的完整环境变量列表（在 os.Environ 之上追加注入项）。
func (r *runSpec) envList() []string {
	env := environ()
	if r == nil {
		return env
	}
	for _, kv := range r.Env {
		env = append(env, kv[0]+"="+kv[1])
	}
	return env
}

// command 返回 `sh -c` 可执行的完整命令字符串。
func (r *runSpec) command() string {
	if r == nil || r.Bin == "" {
		return ""
	}
	parts := make([]string, 0, len(r.Env)+len(r.Args)+1)
	for _, kv := range r.Env {
		parts = append(parts, kv[0]+"="+shellQuote(kv[1]))
	}
	parts = append(parts, shellQuote(r.Bin))
	for _, a := range r.Args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

// serveModeOf 返回生效的常驻服务形态（未配置或非法值回退 builtin）。
func serveModeOf(ctx *adapter.Context) string {
	switch strings.ToLower(configString(ctx, paramServeMode)) {
	case serveModeCLI:
		return serveModeCLI
	case serveModeFPM:
		return serveModeFPM
	case serveModeBuiltin, "":
		return serveModeBuiltin
	default:
		return serveModeBuiltin
	}
}

// entryOf 解析入口脚本：entry 参数 > 工程探测结果。
func entryOf(ctx *adapter.Context, proj *project) (string, error) {
	if proj == nil {
		return "", fmt.Errorf("工程探测结果为空")
	}
	if e := configString(ctx, paramEntry); e != "" {
		abs := resolvePath(proj.Root, e)
		if !fileExists(abs) {
			return "", fmt.Errorf("入口脚本不存在: %s", abs)
		}
		return abs, nil
	}
	if proj.Entry == "" {
		return "", fmt.Errorf("未找到入口脚本，请通过 entry 参数指定（工程根: %s）", proj.Root)
	}
	return proj.Entry, nil
}

// docrootOf 返回内置服务器的文档根目录（docroot 参数 > 入口脚本所在目录）。
func docrootOf(ctx *adapter.Context, proj *project) string {
	if d := configString(ctx, paramDocroot); d != "" && proj != nil {
		return resolvePath(proj.Root, d)
	}
	if proj == nil || proj.Docroot == "" {
		return ""
	}
	return proj.Docroot
}

// routerOf 返回内置服务器的路由脚本（router 参数 > 框架前端控制器约定）。
//
// 默认规则：入口是 `public/index.php` 这类「子目录下的前端控制器」时，
// 同时把它作为 router 传入，否则 Laravel/Symfony 的伪静态路由（/api/foo）
// 会被内置服务器直接 404。根目录入口（index.php）无需 router："/" 默认映射到它。
func routerOf(ctx *adapter.Context, proj *project) string {
	if r := configString(ctx, paramRouter); r != "" && proj != nil {
		return resolvePath(proj.Root, r)
	}
	if proj == nil || proj.Entry == "" {
		return ""
	}
	if !strings.EqualFold(filepath.Base(proj.Entry), "index.php") {
		return ""
	}
	if filepath.Dir(proj.Entry) == proj.Root {
		return ""
	}
	return proj.Entry
}

// newRunSpec 构造运行/benchmark 目标程序的命令。mode 取值见 runMode* 常量。
//
// 路径表达（D1）：命令由 `sh -c` 在 runtime 环境里执行，入口脚本、`-t <docroot>` 与
// router 三处都可能被带进容器，因此都要转成「在 runtime 环境内可表达」的形式：
//   - local / 未配置环境：EnvPath 原样返回，命令行与改造前逐字节一致（零回归）；
//   - docker：改写为相对容器工作目录的 ./public/index.php 形式（执行层 `-w` 正是宿主
//     workDir 的挂载点）；路径落在工作目录之外时直接给出可操作错误（容器内不可见，
//     跑下去只会得到 not found）。
func (a *Adapter) newRunSpec(ctx *adapter.Context, mode string) (*runSpec, error) {
	dir := adapter.ContractWorkDir(ctx)
	proj, err := detectProject(dir)
	if err != nil {
		return nil, err
	}
	entry, err := entryOf(ctx, proj)
	if err != nil {
		return nil, err
	}

	// runEnv 是本次执行的运行环境；hostWorkDir 是执行层实际挂载进容器的宿主目录
	// （= ContractWorkDir 的绝对形式），也是「容器内当前目录」的宿主对应物。
	runEnv := ctx.RuntimeEnvironment()
	hostWorkDir := proj.Root

	spec := &runSpec{
		Dir:          proj.Root,
		Bin:          phpBinFor(runEnv, phpBin()),
		Entry:        entry,
		Mode:         mode,
		IniOverrides: iniOverrides(ctx),
	}
	// SAPI 选项必须在任何位置参数之前：`php [options] [-S addr] [router]`。
	spec.Args = append(spec.Args, phpOptionArgs(ctx)...)

	serveMode := serveModeOf(ctx)
	switch {
	case mode == runModeServe && serveMode == serveModeFPM:
		if verr := validateFPMSettings(ctx); verr != nil {
			return nil, verr
		}
		poolCfg := fpmPoolConfig(ctx, listenPort(ctx))
		spec.Bin = phpBinFor(runEnv, fpmBin())
		if adapter.NeedsServeContainer(runEnv) {
			// 容器 serve：pool 配置必须落在 work_dir 内（唯一被挂载进容器的宿主目录），
			// 再以只读方式挂到容器内固定路径；命令里只出现容器内路径，
			// 宿主的 /tmp/xxx.conf 在容器里并不存在（`-y` 会 not found）。
			hostConf, werr := writeServeFPMConfig(hostWorkDir, poolCfg)
			if werr != nil {
				return nil, werr
			}
			spec.ExtraMounts = append(spec.ExtraMounts, adapter.EnvMount{
				HostPath:      hostConf,
				ContainerPath: serveFPMConfigPath,
				ReadOnly:      true,
			})
			spec.TempFiles = append(spec.TempFiles, hostConf)
			// -F 前台运行（便于进程管理），-y 指向容器内固定路径。
			spec.Args = append(spec.Args, "-F", "-y", serveFPMConfigPath)
			break
		}
		// local / remote：pool 配置仍写宿主临时文件并直接传给 php-fpm（零回归）。
		poolPath, werr := writeTempFPMConfig(poolCfg)
		if werr != nil {
			return nil, fmt.Errorf("生成 php-fpm pool 配置失败: %w", werr)
		}
		spec.Args = append(spec.Args, "-F", "-y", poolPath)
		spec.TempFiles = append(spec.TempFiles, poolPath)
	case mode == runModeServe && serveMode == serveModeBuiltin:
		// 容器内必须绑 0.0.0.0（绑 127.0.0.1 时宿主经 -p 访问会得到 empty reply）；
		// local 仍是 127.0.0.1（零回归）。
		addr := adapter.ContainerListenAddr(runEnv, listenPort(ctx))
		spec.Args = append(spec.Args, "-S", addr)
		if root := docrootOf(ctx, proj); root != "" {
			rootArg, rerr := adapter.MustEnvPath(runEnv, hostWorkDir, root, "内置服务器文档根目录")
			if rerr != nil {
				return nil, rerr
			}
			spec.Args = append(spec.Args, "-t", rootArg)
		}
		if router := routerOf(ctx, proj); router != "" {
			routerArg, rerr := adapter.MustEnvPath(runEnv, hostWorkDir, router, "内置服务器路由脚本")
			if rerr != nil {
				return nil, rerr
			}
			spec.Args = append(spec.Args, routerArg)
		}
	default:
		// 一次性 CLI 执行（once / bench，或 serve_mode=cli）。
		entryArg, aerr := adapter.MustEnvPath(runEnv, hostWorkDir, entry, "入口脚本")
		if aerr != nil {
			return nil, aerr
		}
		spec.Args = append(spec.Args, entryArg)
		spec.Args = append(spec.Args, runExtras(ctx, mode)...)
	}
	spec.Env = runtimeEnv(ctx, mode)
	return spec, nil
}

// phpBinFor 返回「在 env 内可用」的 PHP 可执行文件名。
//
//   - local / 未配置环境：原样返回（php，或 $RSI_PHP_BIN 指定的宿主绝对路径），零回归；
//   - docker：php / php-fpm 由镜像 PATH 提供；$RSI_PHP_BIN 是本机覆盖项，
//     宿主绝对路径在容器里没有意义，因此只保留命令名。
func phpBinFor(env *adapter.Environment, bin string) string {
	if !adapter.NeedsContainerPaths(env) {
		return bin
	}
	base := filepath.Base(strings.TrimSpace(bin))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "php"
	}
	return base
}

// runExtras 返回追加在入口脚本之后的参数（模式 flag、自由参数、负载规模、轮数）。
func runExtras(ctx *adapter.Context, mode string) []string {
	var out []string
	if flag := configString(ctx, paramModeFlag); flag != "" && mode != "" && mode != runModeServe {
		out = append(out, flag+"="+mode)
	}
	if s := configString(ctx, paramRunArgs); s != "" {
		out = append(out, strings.Fields(s)...)
	}
	if mode == runModeBench {
		if s := configString(ctx, paramBenchArgs); s != "" {
			out = append(out, strings.Fields(s)...)
		}
	}
	if v, ok := configValue(ctx, paramSize); ok && v != nil {
		out = append(out, "--size="+formatNumber(v))
	}
	if v, ok := configValue(ctx, paramRounds); ok && v != nil {
		out = append(out, "--rounds="+formatNumber(v))
	}
	return out
}

// runtimeEnv 组装需要注入的环境变量。
//
// PHP_CLI_SERVER_WORKERS 只在 builtin 模式下注入：它是 PHP 官方唯一的
// 「多进程内置服务器」开关（PHP 7.4+），单进程内置服务器是天然并发瓶颈。
// ctx.Environment 最后追加，保证用户显式声明的环境变量优先级最高。
func runtimeEnv(ctx *adapter.Context, mode string) [][2]string {
	var env [][2]string
	if mode == runModeServe && serveModeOf(ctx) == serveModeBuiltin {
		if n, ok := configInt(ctx, paramCLIServerWorkers); ok && n > 1 {
			env = append(env, [2]string{"PHP_CLI_SERVER_WORKERS", strconv.Itoa(n)})
		}
	}
	if ctx != nil && len(ctx.Environment) > 0 {
		keys := make([]string, 0, len(ctx.Environment))
		for k := range ctx.Environment {
			keys = append(keys, k)
		}
		sort.Strings(keys) // 排序保证同一配置产出同一命令（可复现）
		for _, k := range keys {
			if !validEnvKey(k) {
				continue
			}
			env = append(env, [2]string{k, ctx.Environment[k]})
		}
	}
	return env
}

// programTimeoutSeconds 返回目标程序的运行超时（秒）。
func programTimeoutSeconds(ctx *adapter.Context) int {
	if v, ok := configInt(ctx, paramProgramTimeoutSeconds); ok && v > 0 {
		return v
	}
	return defaultProgramTimeoutSeconds
}

// ---- 运行与结果解析 ----

// phpResult 是目标程序输出的结构化结果（对齐 goadapter / jsadapter 的结果协议）。
//
// Correctness 用指针是为了区分「程序明确报告 correctness=false」与
// 「程序根本没有输出该字段」（后者以退出码 0 作为通过依据）。
type phpResult struct {
	Status          string  `json:"status"`
	Throughput      float64 `json:"throughput"`
	LatencyMs       float64 `json:"latency_ms"`
	CPUSeconds      float64 `json:"cpu_seconds"`
	MemoryBytes     int64   `json:"memory_bytes"`
	PeakMemoryBytes int64   `json:"peak_memory_bytes"`
	Checksum        string  `json:"checksum"`
	Correctness     *bool   `json:"correctness"`
	Workers         int     `json:"workers"`
	Size            int64   `json:"size"`
	Rounds          int     `json:"rounds"`
	OpcacheHitRate  float64 `json:"opcache_hit_rate"`
}

// passed 判断目标程序是否通过业务正确性校验。
func (r *phpResult) passed() bool {
	if r == nil || r.Correctness == nil {
		return true // 无 correctness 字段：以退出码 0 为准
	}
	return *r.Correctness
}

// memoryOf 返回内存指标（优先取 PHP 自己的 peak 口径）。
func (r *phpResult) memoryOf() int64 {
	if r == nil {
		return 0
	}
	if r.PeakMemoryBytes > 0 {
		return r.PeakMemoryBytes
	}
	return r.MemoryBytes
}

// execOutcome 是一次目标程序运行的完整观测结果。
type execOutcome struct {
	Result       *phpResult
	Structured   bool
	Output       string
	Duration     time.Duration
	Command      string
	Entry        string
	IniOverrides []string
}

// execute 运行一次目标程序并解析其结构化输出。
func (a *Adapter) execute(ctx *adapter.Context, mode string) (*execOutcome, error) {
	spec, err := a.newRunSpec(ctx, mode)
	if err != nil {
		return nil, err
	}
	// 临时文件（如绝不会出现的 fpm pool 配置）在一次性执行后立即清理。
	defer cleanupTempFiles(spec.TempFiles)

	timeout := programTimeoutSeconds(ctx)
	start := time.Now()
	// 运行被优化的目标程序：走 ctx 声明的 runtime 环境（nil = 本地执行）。
	out, runErr := adapter.RunSpecified(context.Background(), ctx.RuntimeEnvironment(), spec.Dir, spec.command(), timeout)
	elapsed := time.Since(start)
	if runErr != nil {
		return nil, fmt.Errorf("运行目标程序失败: %w\n%s", runErr, truncateText(string(out), 800))
	}

	outcome := &execOutcome{
		Output:       string(out),
		Duration:     elapsed,
		Command:      spec.command(),
		Entry:        spec.Entry,
		IniOverrides: spec.IniOverrides,
	}
	res := &phpResult{}
	if raw, ok := extractJSONObject(out); ok {
		if jerr := json.Unmarshal(raw, res); jerr == nil {
			outcome.Result = res
			outcome.Structured = true
		}
	}
	return outcome, nil
}

// cleanupTempFiles 删除临时文件（幂等；任何失败都不影响主流程）。
func cleanupTempFiles(paths []string) {
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		_ = os.Remove(p)
	}
}

// extractJSONObject 从可能混有日志/警告的输出中提取最后一个完整 JSON 对象。
//
// PHP 程序常把警告打到 stdout/stderr（RunSpecified 返回 stdout+stderr 合并输出），
// 这里从后向前尝试每个 '{' 起点解析，取「最后一个能解析成对象」的片段，
// 即可稳定命中程序末尾输出的结果 JSON。
func extractJSONObject(out []byte) ([]byte, bool) {
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return nil, false
	}
	// 快路径：整段输出就是一个 JSON 对象。
	if json.Valid([]byte(trimmed)) {
		var probe map[string]interface{}
		if err := json.Unmarshal([]byte(trimmed), &probe); err == nil {
			return []byte(trimmed), true
		}
	}
	const maxAttempts = 256
	attempts := 0
	for i := len(trimmed) - 1; i >= 0; i-- {
		if trimmed[i] != '{' {
			continue
		}
		attempts++
		if attempts > maxAttempts {
			break
		}
		cand := []byte(strings.TrimSpace(trimmed[i:]))
		var probe map[string]interface{}
		if err := json.Unmarshal(cand, &probe); err == nil {
			return cand, true
		}
	}
	return nil, false
}

// metricsOf 把运行观测结果映射为带单位的指标集合（D03 §11.2：指标必须含单位）。
func metricsOf(o *execOutcome) map[string]adapter.MetricValue {
	metrics := map[string]adapter.MetricValue{
		"wall_ms": {Value: float64(o.Duration.Milliseconds()), Unit: "ms"},
	}
	if o.Result == nil {
		return metrics
	}
	r := o.Result
	if r.Throughput > 0 {
		metrics["throughput"] = adapter.MetricValue{Value: r.Throughput, Unit: "ops_per_sec"}
	}
	if r.LatencyMs > 0 {
		metrics["latency_ms"] = adapter.MetricValue{Value: r.LatencyMs, Unit: "ms"}
	}
	if r.CPUSeconds > 0 {
		metrics["cpu_seconds"] = adapter.MetricValue{Value: r.CPUSeconds, Unit: "s"}
	}
	if mem := r.memoryOf(); mem > 0 {
		metrics["memory_bytes"] = adapter.MetricValue{Value: float64(mem), Unit: "bytes"}
	}
	if r.OpcacheHitRate > 0 {
		metrics["opcache_hit_rate"] = adapter.MetricValue{Value: r.OpcacheHitRate, Unit: "percent"}
	}
	return metrics
}

// outcomeData 返回运行观测的结构化附加数据（供 Benchmark/CollectMetrics 的 Data 字段）。
func outcomeData(o *execOutcome) map[string]interface{} {
	data := map[string]interface{}{
		"structured_output": o.Structured,
		"command":           o.Command,
		"entry":             o.Entry,
		"duration_ms":       o.Duration.Milliseconds(),
	}
	if len(o.IniOverrides) > 0 {
		data["ini_overrides"] = o.IniOverrides
	}
	if o.Result != nil {
		data["correctness"] = o.Result.passed()
		if o.Result.Checksum != "" {
			data["checksum"] = o.Result.Checksum
			data["output_hash"] = o.Result.Checksum
		}
	}
	return data
}

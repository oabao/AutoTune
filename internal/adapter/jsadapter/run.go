package jsadapter

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件负责「运行目标程序」：把统一参数模型翻译为 Node 的启动形态。
//
// 关键设计：
//  1. V8 引擎参数同时写入 NODE_OPTIONS 与命令行；命令行保证主进程一定生效，
//     NODE_OPTIONS 保证 cluster / child_process fork 出的子进程继承同样的堆配置。
//  2. 并发参数（workers / UV_THREADPOOL_SIZE）只能走环境变量：Node 不认识额外命令行参数。
//  3. 命令通过 adapter.RunSpecified 执行（`sh -c` 语义），因此环境变量以
//     `KEY=VALUE` 前缀形式内联，天然适配 local 与 docker 两类执行环境。

// 运行模式常量，对应「一次负载」与「benchmark」两种采集语义。
const (
	runModeOnce  = "once"
	runModeBench = "bench"
	runModeServe = "serve"
)

// v8Settings 是从配置解析出的 V8 引擎参数集合。
//
// 每个字段配一个 *Set 标记，用于区分「用户显式设为 0/false」与「未设置」：
// 未设置时不注入任何 flag，完全交给 Node 的默认值，避免对普通工程产生副作用。
type v8Settings struct {
	OldSpaceMB      int
	OldSpaceSet     bool
	SemiSpaceMB     int
	SemiSpaceSet    bool
	GCInterval      int
	GCIntervalSet   bool
	OptimizeForSize bool
	Jitless         bool
	ExposeGC        bool
}

// v8SettingsOf 从 ctx.Configuration 解析 V8 参数。
func v8SettingsOf(ctx *adapter.Context) v8Settings {
	var s v8Settings
	if v, ok := configInt(ctx, paramMaxOldSpaceSize); ok {
		s.OldSpaceMB, s.OldSpaceSet = v, true
	}
	if v, ok := configInt(ctx, paramMaxSemiSpaceSize); ok {
		s.SemiSpaceMB, s.SemiSpaceSet = v, true
	}
	if v, ok := configInt(ctx, paramGCInterval); ok {
		s.GCInterval, s.GCIntervalSet = v, true
	}
	if v, ok := configBool(ctx, paramOptimizeForSize); ok {
		s.OptimizeForSize = v
	}
	if v, ok := configBool(ctx, paramJitless); ok {
		s.Jitless = v
	}
	if v, ok := configBool(ctx, paramExposeGC); ok {
		s.ExposeGC = v
	}
	return s
}

// flags 返回 V8 命令行参数列表（顺序固定，保证同一配置产出同一命令，便于复现）。
func (s v8Settings) flags() []string {
	var out []string
	if s.OldSpaceSet && s.OldSpaceMB > 0 {
		out = append(out, fmt.Sprintf("--max-old-space-size=%d", s.OldSpaceMB))
	}
	if s.SemiSpaceSet && s.SemiSpaceMB > 0 {
		out = append(out, fmt.Sprintf("--max-semi-space-size=%d", s.SemiSpaceMB))
	}
	if s.GCIntervalSet && s.GCInterval > 0 {
		out = append(out, fmt.Sprintf("--gc-interval=%d", s.GCInterval))
	}
	if s.OptimizeForSize {
		out = append(out, "--optimize-for-size")
	}
	if s.Jitless {
		out = append(out, "--jitless")
	}
	if s.ExposeGC {
		out = append(out, "--expose-gc")
	}
	return out
}

// nodeOptions 返回写入 NODE_OPTIONS 的 V8 参数（供 cluster 子进程继承）。
func (s v8Settings) nodeOptions() string {
	return strings.Join(s.flags(), " ")
}

// runSpec 是一次「可执行命令」的完整描述。
type runSpec struct {
	// Dir 是命令工作目录。
	Dir string
	// Bin 是可执行文件（node 或 node_modules/.bin/tsx）。
	Bin string
	// Args 是传给 Bin 的参数（已包含入口文件）。
	Args []string
	// Env 是需要额外注入的环境变量（KEY=VALUE 前缀形式内联到命令里）。
	Env [][2]string
	// Entry 是最终使用的入口文件路径。
	Entry string
	// UsesNode 表示 Bin 就是 node 本身（只有此时才额外在命令行注入 V8 flag）。
	UsesNode bool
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

// nodeBareName 是容器内使用的 Node 命令名（由镜像 PATH 解析）。
const nodeBareName = "node"

// newRunSpec 构造运行/benchmark 目标程序的命令。mode 取值见 runMode* 常量。
//
// 路径表达（D1）：命令最终由 `sh -c` 在 runtime 环境里执行，因此入口文件与工程内运行器
// （node_modules/.bin/tsx）必须写成「在 runtime 环境内可见」的形式：
//   - local / 未配置环境：EnvPath 原样返回，命令行与改造前逐字节一致（零回归）；
//   - docker：容器里不存在宿主绝对路径（/Users/.../index.js），会被改写为相对容器工作目录
//     的 ./index.js —— 执行层的 `-w` 正是宿主 workDir 的挂载点，两者严格对应。
func (a *Adapter) newRunSpec(ctx *adapter.Context, mode string) (*runSpec, error) {
	dir := adapter.ContractWorkDir(ctx)
	proj, err := detectProject(dir)
	if err != nil {
		return nil, err
	}
	entry, bin, usesNode, err := resolveRunner(ctx, proj)
	if err != nil {
		return nil, err
	}

	// runEnv 是本次执行的运行环境；hostWorkDir 是执行层实际挂载进容器的宿主目录
	// （= ContractWorkDir 的绝对形式），也是「容器内当前目录」的宿主对应物。
	runEnv := ctx.RuntimeEnvironment()
	hostWorkDir := proj.Root

	entryArg, err := adapter.MustEnvPath(runEnv, hostWorkDir, entry, "入口文件")
	if err != nil {
		return nil, err
	}
	binArg, err := runnerBin(runEnv, hostWorkDir, bin, usesNode)
	if err != nil {
		return nil, err
	}

	// Entry 保留宿主绝对路径：它标识「跑的是哪个文件」（用于结果回显），
	// 而真正拼进命令的是 entryArg（在 runEnv 内可表达的形式）。
	spec := &runSpec{Dir: proj.Root, Bin: binArg, Entry: entry, UsesNode: usesNode}
	v8 := v8SettingsOf(ctx)
	if usesNode {
		spec.Args = append(spec.Args, v8.flags()...)
	}
	spec.Args = append(spec.Args, entryArg)
	spec.Args = append(spec.Args, runExtras(ctx, mode)...)
	spec.Env = runtimeEnv(ctx, v8)
	return spec, nil
}

// runnerBin 返回「在 env 内可用」的运行器命令。
//
//   - local / 未配置环境：原样返回（node、$RSI_NODE_BIN 指定的路径，或工程内 tsx 的绝对路径），零回归；
//   - docker：node 由镜像 PATH 提供，$RSI_NODE_BIN 是本机覆盖项（常为宿主绝对路径），
//     在容器里没有意义，因此统一退化为裸名 node；工程内的 tsx / ts-node 则改写为
//     相对容器工作目录的路径（./node_modules/.bin/tsx）。
func runnerBin(env *adapter.Environment, hostWorkDir, bin string, usesNode bool) (string, error) {
	if !adapter.NeedsContainerPaths(env) {
		return bin, nil
	}
	if usesNode {
		return nodeBareName, nil
	}
	return adapter.MustEnvPath(env, hostWorkDir, bin, "运行器可执行文件")
}

// resolveRunner 决定「用什么可执行文件运行哪个入口」。
//
// 规则：
//   - 入口文件为 .js/.mjs/.cjs → 用 node 直接运行；
//   - 入口文件为 .ts/.mts/.cts → 优先使用工程内 tsx / ts-node（无需预构建），
//     否则报错提示先构建（TypeScript 源码 Node 无法直接执行）。
func resolveRunner(ctx *adapter.Context, proj *project) (entry, bin string, usesNode bool, err error) {
	entry = entryOf(ctx, proj)
	if entry == "" {
		return "", "", false, fmt.Errorf("未找到入口文件，请通过 entry 参数指定（工程根: %s）", proj.Root)
	}
	if !fileExists(entry) {
		return "", "", false, fmt.Errorf("入口文件不存在: %s", entry)
	}
	switch strings.ToLower(filepath.Ext(entry)) {
	case ".ts", ".mts", ".cts":
		for _, name := range []string{"tsx", "ts-node"} {
			cand := filepath.Join(proj.Root, "node_modules", ".bin", name)
			if fileExists(cand) {
				return entry, cand, false, nil
			}
		}
		return "", "", false, fmt.Errorf(
			"TypeScript 入口 %s 需要先构建为 JS（未找到构建产物），或安装 tsx / ts-node；"+
				"请先执行 build，或将 entry 指向构建产物（如 dist/index.js）", entry)
	default:
		return entry, nodeBin(), true, nil
	}
}

// entryOf 解析入口文件：entry 参数 > 工程探测结果。
func entryOf(ctx *adapter.Context, proj *project) string {
	if proj == nil {
		return ""
	}
	if e := configString(ctx, paramEntry); e != "" {
		return resolvePath(proj.Root, e)
	}
	return proj.Entry
}

// runExtras 返回追加在入口文件之后的参数（模式 flag、自由参数、负载规模、轮数）。
//
// 模式 flag 对 once / bench / serve 三种模式**都要传**：常驻服务的入口程序通常只在
// 「模式 == serve」时才启动监听，缺这个参数会静默退化为 once（跑完一轮负载立刻退出，
// 容器化后表现为「容器 1 秒内 Exited(0)」）。rust / csharp 适配器的 workloadArgs 同样
// 显式传 --mode=serve，此处与之对齐。
func runExtras(ctx *adapter.Context, mode string) []string {
	var out []string
	if flag := configString(ctx, paramModeFlag); flag != "" && mode != "" {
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

// runtimeEnv 组装需要注入的环境变量（NODE_OPTIONS / WORKERS / UV_THREADPOOL_SIZE / ctx.Environment）。
//
// ctx.Environment 最后追加，保证用户显式声明的环境变量优先级最高
// （sh 的多重赋值语义为「后者覆盖前者」）。
func runtimeEnv(ctx *adapter.Context, v8 v8Settings) [][2]string {
	var env [][2]string
	if opts := v8.nodeOptions(); opts != "" {
		env = append(env, [2]string{"NODE_OPTIONS", opts})
	}
	if n, ok := configInt(ctx, paramWorkers); ok && n > 0 {
		// WORKERS 是 Node 生态最常见约定；WEB_CONCURRENCY 兼容 Heroku 风格应用。
		env = append(env, [2]string{"WORKERS", strconv.Itoa(n)})
		env = append(env, [2]string{"WEB_CONCURRENCY", strconv.Itoa(n)})
	}
	if n, ok := configInt(ctx, paramUVThreadpoolSize); ok && n > 0 {
		env = append(env, [2]string{"UV_THREADPOOL_SIZE", strconv.Itoa(n)})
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

// jsResult 是目标程序输出的结构化结果（对齐 goadapter 的 demoResult 协议）。
//
// Correctness 用指针是为了区分「程序明确报告 correctness=false」与
// 「程序根本没有输出该字段」（后者以退出码 0 作为通过依据）。
type jsResult struct {
	Status      string  `json:"status"`
	Throughput  float64 `json:"throughput"`
	LatencyMs   float64 `json:"latency_ms"`
	CPUSeconds  float64 `json:"cpu_seconds"`
	MemoryBytes int64   `json:"memory_bytes"`
	Checksum    string  `json:"checksum"`
	Correctness *bool   `json:"correctness"`
	Workers     int     `json:"workers"`
	Size        int64   `json:"size"`
	Rounds      int     `json:"rounds"`
}

// passed 判断目标程序是否通过业务正确性校验。
func (r *jsResult) passed() bool {
	if r == nil || r.Correctness == nil {
		return true // 无 correctness 字段：以退出码 0 为准
	}
	return *r.Correctness
}

// execOutcome 是一次目标程序运行的完整观测结果。
type execOutcome struct {
	Result     *jsResult
	Structured bool
	Output     string
	Duration   time.Duration
	Command    string
	Entry      string
	V8Flags    []string
}

// execute 运行一次目标程序并解析其结构化输出。
func (a *Adapter) execute(ctx *adapter.Context, mode string) (*execOutcome, error) {
	spec, err := a.newRunSpec(ctx, mode)
	if err != nil {
		return nil, err
	}
	timeout := programTimeoutSeconds(ctx)
	start := time.Now()
	// 运行被优化的目标程序：走 ctx 声明的 runtime 环境（nil = 本地执行）。
	out, runErr := adapter.RunSpecified(context.Background(), ctx.RuntimeEnvironment(), spec.Dir, spec.command(), timeout)
	elapsed := time.Since(start)
	if runErr != nil {
		return nil, fmt.Errorf("运行目标程序失败: %w\n%s", runErr, truncateText(string(out), 800))
	}

	outcome := &execOutcome{
		Output:   string(out),
		Duration: elapsed,
		Command:  spec.command(),
		Entry:    spec.Entry,
		V8Flags:  v8SettingsOf(ctx).flags(),
	}
	res := &jsResult{}
	if raw, ok := extractJSONObject(out); ok {
		if jerr := json.Unmarshal(raw, res); jerr == nil {
			outcome.Result = res
			outcome.Structured = true
		}
	}
	return outcome, nil
}

// extractJSONObject 从可能混有日志/警告的输出中提取最后一个完整 JSON 对象。
//
// 目标程序经常把进度日志打到 stdout 或把警告打到 stderr，而 RunSpecified 返回的是
// stdout+stderr 合并输出。这里从后向前尝试每个 '{' 起点解析，取「最后一个能解析
// 成对象」的片段，即可稳定命中程序末尾输出的结果 JSON。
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
	if r.MemoryBytes > 0 {
		metrics["memory_bytes"] = adapter.MetricValue{Value: float64(r.MemoryBytes), Unit: "bytes"}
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
	if len(o.V8Flags) > 0 {
		data["v8_flags"] = o.V8Flags
	}
	if o.Result != nil {
		data["correctness"] = o.Result.passed()
		if o.Result.Checksum != "" {
			data["checksum"] = o.Result.Checksum
		}
	}
	return data
}

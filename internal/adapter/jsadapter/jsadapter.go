// Package jsadapter 实现 JavaScript / TypeScript 语言适配器（D03 §6.1 Language Adapter）。
//
// 与 goadapter / pyadapter 面向 examples/ 内置 demo 不同，本适配器面向**任意 Node 工程**：
//
//	工程发现：package.json / tsconfig.json / 锁文件 → 语言、包管理器、入口文件、依赖规模
//	依赖安装：node_modules 缺失时按锁文件走 npm ci / pnpm / yarn（计入构建超时）
//	构建：TS 走 scripts.build 或 tsc；纯 JS 直接运行；可选 esbuild bundle/minify
//	运行：node [V8 flags] <entry>，V8 参数全量进命令行，NODE_OPTIONS 只带 Node 白名单内的子集（见 run.go v8Flag）
//	指标：目标程序 stdout 输出结构化 JSON（cpu_seconds / memory_bytes / throughput…）；
//	      未输出 JSON 时回退到 Adapter 侧实测 wall_ms（保证非侵入式程序也可观测）
//	Profile：node --cpu-prof 产出 .cpuprofile，解析 hitCount 得到热点函数
//
// 适配器价值集中在参数维度：V8 引擎参数（堆/新生代/GC/JIT）、Node 并发模型
// （worker 数 / libuv 线程池）、TypeScript 构建参数——这三类是 JS 生态性能调优的主战场。
package jsadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"rsi-platform/internal/adapter"
)

// 编译期断言：本适配器实现 Adapter / SourceOptimizationAdapter / ServeExposer 三个接口，
// 外加两个「可选能力」接口（压测驱动 / serve 句柄开放）。
var (
	_ adapter.Adapter                   = (*Adapter)(nil)
	_ adapter.SourceOptimizationAdapter = (*Adapter)(nil)
	_ adapter.ServeExposer              = (*Adapter)(nil)
	_ adapter.LoadDriverProvider        = (*Adapter)(nil)
	_ adapter.ServeHandleProvider       = (*Adapter)(nil)
)

// Adapter 是 JavaScript/TypeScript Language Adapter。
type Adapter struct {
	manifest *adapter.Manifest

	mu sync.Mutex
	// serves 是已启动的 serve 句柄（键 = serveKey(ctx)）。
	//
	// 为什么是 map 而不是单个进程字段：同一个适配器实例可能同时服务多个程序
	// （不同 programID / workDir），map 既能并行又能在 Stop 时精确定位。
	// 句柄的生命周期完全由 adapter.StartServe / StopServe 管理（local 进程 / docker 容器）。
	serves map[string]*adapter.ServeHandle
}

// New 创建 JavaScript/TypeScript 适配器。
func New() *Adapter {
	return &Adapter{manifest: defaultManifest()}
}

// Describe 返回适配器的能力声明（Manifest）。
func (a *Adapter) Describe() *adapter.Manifest { return a.manifest }

// Discover 发现工程结构（语言、包名、包管理器、入口、Node 版本）。
func (a *Adapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	proj, err := detectProject(adapter.ContractWorkDir(ctx))
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	lang := "javascript"
	if proj.TypeScript {
		lang = "typescript"
	}
	data := map[string]interface{}{
		"language":           lang,
		"module":             proj.Name,
		"version":            proj.Version,
		"build_system":       buildSystemOf(proj),
		"package_manager":    proj.PackageManager,
		"lock_file":          proj.LockFile,
		"typescript":         proj.TypeScript,
		"module_type":        proj.ModuleType,
		"entry":              relTo(proj.Root, proj.Entry),
		"dependencies":       proj.Dependencies,
		"node_modules_ready": proj.HasNodeModules,
	}
	// Node 版本是「运行环境发现」的一部分；探测失败不阻断 Discover。
	if out, verr := runTool("", nil, nodeBin(), "--version"); verr == nil {
		data["runtime_version"] = strings.TrimSpace(string(out))
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// ValidateEnvironment 检查 Node 工具链可用性（node 必需，npm/pnpm/yarn 视工程而定）。
//
// 门禁语义（D2）：只有「本次执行依赖宿主工具链」时，宿主缺 node 才构成拒绝理由。
// 运行/构建环境由容器或远端提供工具链时，宿主探测结果与程序能否执行无关，
// 因此降级为信息项（host_node=false），而不是把明明能跑的工程直接拒掉。
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	nodePath, err := lookPath(nodeBin())
	if err != nil {
		if !hostNodeRequired(ctx) {
			return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{
				"node_path":        "",
				"host_node":        false,
				"toolchain_source": "由执行环境提供（宿主未安装 Node.js）",
			}}, nil
		}
		return adapter.NewFailedResult("node 工具链不可用，请安装 Node.js（>= 14）并确保在 PATH 中"), nil
	}
	data := map[string]interface{}{"node_path": nodePath, "host_node": true}
	if out, verr := runTool("", nil, nodeBin(), "--version"); verr == nil {
		data["node_version"] = strings.TrimSpace(string(out))
	} else if hostNodeRequired(ctx) {
		return adapter.NewFailedResult("node 可执行但无法运行（node --version 失败）: " + strings.TrimSpace(string(out))), nil
	}
	// 包管理器可用性只做信息收集：纯 JS 无依赖工程不需要 npm。
	pmAvailable := map[string]bool{}
	for _, pm := range []string{"npm", "pnpm", "yarn"} {
		if _, perr := lookPath(pm); perr == nil {
			pmAvailable[pm] = true
		}
	}
	data["package_managers"] = pmAvailable
	// 本地 esbuild 决定能否走「无构建脚本时打包」路径（相对目标工程根判断）。
	if dir := adapter.ContractWorkDir(ctx); strings.TrimSpace(dir) != "" {
		data["esbuild_local"] = fileExists(filepath.Join(dir, "node_modules", ".bin", "esbuild"))
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// Inspect 分析工程结构（复用 Discover，附加入口文件与源码规模信息）。
func (a *Adapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	res, err := a.Discover(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		return res, err
	}
	proj, perr := detectProject(adapter.ContractWorkDir(ctx))
	if perr != nil {
		return res, nil
	}
	if proj.Entry != "" {
		if b, rerr := os.ReadFile(proj.Entry); rerr == nil {
			res.Data["entry_lines"] = len(strings.Split(string(b), "\n"))
			res.Data["entry_functions"] = listFunctions(string(b))
		}
	}
	res.Data["scripts"] = proj.Scripts
	res.Data["dependency_names"] = proj.DependencyNames
	return res, nil
}

// DiscoverParameters 返回可调参数及约束（D03 §4.3 统一参数模型）。
func (a *Adapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status:     adapter.StatusSuccess,
		Parameters: a.manifest.ParameterSchemas,
	}, nil
}

// ApplyConfiguration 应用候选配置（D03 §3.3 原则二：幂等，覆盖式合并）。
func (a *Adapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	// 应用前必须校验（N46）：未知参数名不会被 newRunSpec 翻译成 --flag / 环境变量，
	// 静默接受它等于让候选「报成功但没生效」—— 程序跑默认值，指标等于基线，
	// 优化器据此得出「这个方向没用」的假结论。
	normalized, err := paramValidator.NormalizeConfiguration(cfg)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	// 合并进**新 map**（不原地改 ctx.Configuration）：配置在整轮任务里被多个环节共享，
	// 原地改会让后面的候选 / 源码优化继承前面的值。理由详见 adapter.ApplyConfig。
	adapter.ApplyConfig(ctx, normalized)
	// ★ N45-j：成功时自报「本适配器会消费哪些键」。清单由**哨兵探测**从真实构建器推导
	// （`injection.go`），不是手写的第二份清单 —— js 的注入由值驱动条件化，手写必然漂移。
	return adapter.NewSuccessResultWithInjection(a.injectedKeys()...), nil
}

// Start 启动常驻目标程序（HTTP 服务 / cluster 主进程）。
//
// 生命周期一律委托 adapter.StartServe：local 环境在宿主起进程组，docker 环境在
// serve 容器里跑（端口发布 + 就绪门禁 + 标签化 GC 全部由执行层负责）。
// 适配器只负责「把 Node 的启动形态翻译成 ServeRequest」这一件事。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	if reason := serveRejection(ctx); reason != "" {
		return adapter.NewFailedResult(reason), nil
	}
	spec, err := a.newRunSpec(ctx, runModeServe)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	key := serveKey(ctx)
	req := adapter.ServeRequest{
		Key:         key,
		ProgramID:   programIDOf(ctx, spec.Dir),
		TaskID:      taskIDOf(ctx),
		Env:         ctx.RuntimeEnvironment(),
		HostWorkDir: spec.Dir,
		// —— local 分支：exec.Command 直启（不经 sh -c），与改造前逐字节一致 ——
		Bin:     spec.Bin,
		Args:    spec.Args,
		Dir:     spec.Dir,
		EnvList: spec.envList(),
		// —— docker 分支：容器内 `sh -c`，路径全部由 EnvPath 产出（无宿主绝对路径）——
		ContainerCommand: spec.command(),
		// js 的 serve 是 HTTP 服务（examples/js-demo 监听 8080）：声明端口后
		// 执行层会用 L2（宿主端口 HTTP 探活）而不是 L3（日志心跳）判定就绪。
		Endpoint: adapter.ServeEndpointOf(a, ctx),
		// 任务专属评测网络：平台在本任务开始评测前写入 ctx.EvalNetwork（B3 方案 A）。
		// 适配器只透传——不判断该不该建、也不创建（网络生命周期归平台编排层）。
		NetworkOverride: ctx.EvalNetworkName(),
	}
	// 同 key 二次 Start：先做一次快速判定（避免白白跑一遍就绪门禁）。
	if a.serveOf(key) != nil {
		return adapter.NewFailedResult(serveAlreadyRunning), nil
	}
	h, serr := adapter.StartServe(context.Background(), req)
	if serr != nil {
		return adapter.NewFailedResult("启动失败: " + serr.Error()), nil
	}
	// 就绪门禁期间可能有并发 Start 抢先登记同 key：后到者让位并回收自己的句柄，
	// 保证「一个 key 只有一个存活服务」。
	a.mu.Lock()
	if a.serves == nil {
		a.serves = make(map[string]*adapter.ServeHandle)
	}
	if existing := a.serves[key]; existing != nil {
		a.mu.Unlock()
		_ = adapter.StopServe(context.Background(), h, 0)
		return adapter.NewFailedResult(serveAlreadyRunning), nil
	}
	a.serves[key] = h
	a.mu.Unlock()

	data := adapter.ServeResultData(h)
	// 保留既有键（command / entry），前端与实验记录已依赖，不因容器化而改变语义。
	data["command"] = spec.command()
	data["entry"] = relTo(spec.Dir, spec.Entry)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		// 容器模式恒为 0（ServeHandle.PID 已保证）；local 模式仍是宿主进程号。
		ProcessID: h.PID,
		Health:    adapter.HealthHealthy,
		Data:      data,
	}, nil
}

// Stop 停止常驻目标程序（local 整组终止；docker `stop` + `rm -f`）。
//
// 幂等：未启动 / key 不匹配时返回成功。
func (a *Adapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	a.mu.Lock()
	stops := make([]*adapter.ServeHandle, 0, len(a.serves))
	if key := serveKey(ctx); key != "" {
		if h := a.serves[key]; h != nil {
			stops = append(stops, h)
			delete(a.serves, key)
		}
	} else {
		// 未指明 workDir：按「全部停止」处理（清理语义，兼容无 ctx 的兜底调用）。
		for k, h := range a.serves {
			stops = append(stops, h)
			delete(a.serves, k)
		}
	}
	a.mu.Unlock()

	for _, h := range stops {
		if err := adapter.StopServe(context.Background(), h, 0); err != nil {
			return adapter.NewFailedResult("停止失败: " + err.Error()), nil
		}
	}
	return adapter.NewSuccessResult(), nil
}

// HealthCheck 检查常驻目标程序状态（local 进程探活 / docker 三级探活）。
func (a *Adapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	h := a.healthTarget(serveKey(ctx))
	if h == nil {
		return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnknown}, nil
	}
	health, detail := adapter.CheckServeHealth(context.Background(), h)
	data := adapter.ServeResultData(h)
	data["health_detail"] = detail
	return &adapter.Result{Status: adapter.StatusSuccess, Health: health, Data: data}, nil
}

// ServeEndpoint 实现 adapter.ServeExposer：js 的 serve 是 HTTP 服务。
//
// 端口 8080 / 探活路径 /healthz 是 examples/js-demo 的既有约定（T5-3 已改为真 HTTP 服务，
// `GET /healthz` 返回 {"status":"ok","workers":N}），容器命令因此**不需要**额外传 --port。
//
// ⚠️ 8080 是**约定端口**，不是从配置读取的：用户自有 JS 程序若监听其他端口，必须通过
// run_args 显式让它改绑 8080（如 run_args="--port=8080"）；否则容器发布了 8080 但没有
// 服务在听，serve 就绪门禁会以「HTTP 探活失败 / 日志超时」失败（而不是静默成功）。
// 之所以不加 serve_port 参数：加参数要同时改 manifest / 前端表单 / DB，而内置 js 程序只有
// js-demo 一个，收益不抵成本——已记入遗留清单。
func (a *Adapter) ServeEndpoint(ctx *adapter.Context) *adapter.ServeEndpoint {
	return &adapter.ServeEndpoint{ContainerPort: serveContainerPort, Path: serveHealthPath}
}

// serveOf 返回指定 key 的 serve 句柄（无则 nil）。
func (a *Adapter) serveOf(key string) *adapter.ServeHandle {
	if key == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.serves[key]
}

// healthTarget 定位 HealthCheck 要检查的句柄。
//
// key 为空（ctx 未声明 workDir）时：只有一个实例就用它，多个实例时返回 nil
// （UNKNOWN）——宁可报告「不知道」也不要随便挑一个实例回答。
func (a *Adapter) healthTarget(key string) *adapter.ServeHandle {
	a.mu.Lock()
	defer a.mu.Unlock()
	if key != "" {
		return a.serves[key]
	}
	if len(a.serves) == 1 {
		for _, h := range a.serves {
			return h
		}
	}
	if len(a.serves) > 1 {
		// 多实例且未指定 workDir：无法确定要回答哪个程序。
		// 打日志是为了排障时能一眼看出「是调用方没给 workDir」，而不是以为执行层坏了。
		log.Printf("[adapter/serve] 有 %d 个 serve 句柄，未指定 workDir 无法确定目标，返回 UNKNOWN", len(a.serves))
	}
	return nil
}

// CollectMetrics 运行一次负载并采集指标（D03 §8 统一指标模型）。
func (a *Adapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	outcome, err := a.execute(ctx, runModeOnce)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: metricsOf(outcome),
		Data:    outcomeData(outcome),
	}, nil
}

// Benchmark 运行 benchmark 负载并采集指标。
func (a *Adapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	outcome, err := a.execute(ctx, runModeBench)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: metricsOf(outcome),
		Data:    outcomeData(outcome),
	}, nil
}

// ValidateCorrectness 验证业务正确性（D06 §4.6：优先用户契约的多检查项）。
func (a *Adapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(adapter.ContractWorkDir(ctx), checks), nil
	}
	outcome, err := a.execute(ctx, runModeOnce)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if outcome.Structured && !outcome.Result.passed() {
		return adapter.NewFailedResult("正确性校验失败：目标程序报告 correctness=false"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"passed":            true,
			"structured_output": outcome.Structured,
			"checksum":          checksumOf(outcome),
			"output_hash":       checksumOf(outcome),
			"command":           outcome.Command,
		},
	}, nil
}

// serve 模式的端口约定与拒绝文案。
const (
	// serveContainerPort 是 js serve 在**容器内**监听的端口（examples/js-demo 的约定）。
	serveContainerPort = 8080
	// serveHealthPath 是 serve 的探活路径（L2 HTTP 探活命中它即视为就绪）。
	serveHealthPath = "/healthz"
	// serveProbePath 是压测入口 / 业务正确性探针路径。
	//
	// 与 serveHealthPath 分开的理由：/healthz 只回答「进程还活着」（{"status":"ok"}），
	// 不含任何业务语义；GET / 才真跑一次完整负载并返回 correctness / checksum。
	// 用探针判「服务算得对不对」必须打 /，用就绪门禁判「端口能不能接」必须打 /healthz
	// ——两者是不同的问题，混成一个路径会让其中一个判据失去意义。
	serveProbePath = "/"
	// serveRemoteUnsupported 是 runtime=remote 时的拒绝原因。
	// docker 已由统一启动器支持（容器内跑 + 端口发布），不再拒绝。
	serveRemoteUnsupported = "serve 模式暂不支持 remote 运行时环境（需远端端口映射与进程托管，待后续实现）；请改用 once/bench 模式，或将 runtime 环境设为 local/docker"
	// serveAlreadyRunning 是同一 key 二次 Start 的固定提示。
	serveAlreadyRunning = "目标程序已在运行（请先 stop）"
	// serveTaskIDKey 是 Configuration 里可选的 task 标识键（只进容器标签，不进参数模型）。
	serveTaskIDKey = "task_id"
)

// hostNodeRequired 报告本次执行是否依赖「宿主 Node 工具链」。
//
// 运行环境与构建环境任一在本机执行，就必须有宿主 node：例如 runtime=docker 但
// build=local 时，npm install / tsc 仍然跑在宿主上，缺 node 则整条链路走不通。
func hostNodeRequired(ctx *adapter.Context) bool {
	return adapter.HostToolchainRequired(ctx.RuntimeEnvironment()) || adapter.HostToolchainRequired(ctx.BuildEnvironment())
}

// serveRejection 返回 serve 模式下必须拒绝的原因（空串表示可以继续）。
//
// 只剩 remote 一条：docker 的 serve 现在由 adapter.StartServe 在容器里执行
// （端口发布 + 就绪门禁 + 生命周期），local 一直是宿主进程。
func serveRejection(ctx *adapter.Context) string {
	if env := ctx.RuntimeEnvironment(); env != nil && env.Kind == adapter.EnvRemote {
		return serveRemoteUnsupported
	}
	return ""
}

// serveKey 返回多实例句柄键：programID|abs(workDir)；ctx 未声明 workDir 时返回空串（泛指）。
//
// 为什么带上 programID：同一台机器上可能有多个程序共享同一个 workDir（如单仓库多入口），
// 只用 workDir 会互相顶掉对方的句柄。
func serveKey(ctx *adapter.Context) string {
	workDir := strings.TrimSpace(adapter.ContractWorkDir(ctx))
	if workDir == "" {
		return ""
	}
	if abs, err := filepath.Abs(workDir); err == nil {
		workDir = abs
	}
	return programIDOf(ctx, workDir) + "|" + workDir
}

// programIDOf 返回用于容器名与标签的程序标识（ctx.ProgramID 为空时退化为目录名）。
func programIDOf(ctx *adapter.Context, workDir string) string {
	if ctx != nil {
		if id := strings.TrimSpace(ctx.ProgramID); id != "" {
			return id
		}
	}
	base := filepath.Base(strings.TrimSpace(workDir))
	if base == "." || base == string(filepath.Separator) {
		return ""
	}
	return base
}

// taskIDOf 返回可选的 task 标识（供容器标签 rsi.task 按任务回收；未提供返回空串）。
//
// 取值优先级：ctx.TaskID（正式契约字段）> Configuration 的 "task_id" 约定键。
// 保留后者是为了不破既有调用方：T5-2 之前 Context 没有 TaskID 字段，
// 上层只能把 task 塞进配置里，这条回退让它们无需改动即可继续按任务回收。
func taskIDOf(ctx *adapter.Context) string {
	if ctx == nil {
		return ""
	}
	if id := strings.TrimSpace(ctx.TaskID); id != "" {
		return id
	}
	if ctx.Configuration == nil {
		return ""
	}
	if v, ok := ctx.Configuration[serveTaskIDKey]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// ServeHandleOf 实现 adapter.ServeHandleProvider：按 Key 返回已启动的 serve 句柄。
//
// 平台层（optimizer / agent）在 serve 评测里必须拿到句柄：RunServe 要用它算客户端可达地址、
// 读容器 cgroup 计数器、判健康；StopServe 也要它。而句柄一直存在适配器自己的 serves map 里，
// 因此这里开放一个只读入口（键与 Start / Stop / HealthCheck 完全一致，否则会出现
// 「Start 成功却取不到句柄」这种最难排的接线缺陷）。
func (a *Adapter) ServeHandleOf(ctx *adapter.Context) *adapter.ServeHandle {
	return a.serveOf(serveKey(ctx))
}

// LoadDriver 实现 adapter.LoadDriverProvider：暴露「怎么在客户端环境发压 + 怎么判业务正确」。
//
// 只有一行委托给内置通用 HTTP 驱动，**唯一**的自定义点是把 VerifyProbe 换成 js 的真实
// 语义校验（见 jsProbeDriver）。这正是 F-补3 要求的形态：能力靠声明，语义判据留在适配器。
//
// ★ 这个方法让 js 适配器进入 serve 评测的候选集合（ResolveEvalMode 第一重条件）。
// 真正是否走 serve 还取决于另两重条件：必须声明 ServeEndpoint（js 恒声明 8080）
// 且 runtime 环境必须是 docker。因此 6 个内置 demo（Environments 全部为 nil）仍然
// 走 once 自测量，行为零变化。
func (a *Adapter) LoadDriver(ctx *adapter.Context) adapter.LoadDriver {
	_ = ctx
	return jsProbeDriver{LoadDriver: adapter.NewHTTPLoadDriver(adapter.HTTPLoadOptions{
		// 压测与探针都打 "/"：examples/js-demo 的 GET / 每次请求都真跑一次完整负载并返回
		// 自校验字段（correctness / checksum），因此它同时是「负载入口」与「业务探针」。
		// 不用 /healthz：那里只有 {"status":"ok"}，不含任何业务语义，用它当探针等于
		// 只判「端口通」，正是 container-serve-design.md 记录的「HTTP 200 + 空壳」事故形态。
		Method: "GET",
		Path:   serveProbePath,
		// 只把「内置压测通路真能产出」的指标声明传下去：Manifest 里 latency_ms /
		// memory_bytes 是 once 语义下由程序自报的指标，serve 模式下由平台换名产出，
		// 原样传下去会被内置驱动判成「声明了给不出的补充指标」而拒绝执行。
		DeclaredMetrics: builtinMetricNamesOf(a.Describe()),
	})}
}

// jsProbeDriver 在通用 HTTP 驱动之上加 js 的业务语义校验。
//
// 用内嵌接口而不是重新实现整个 LoadDriver：BuildLoadPlan / ProbePath 的通用逻辑一行都不用抄，
// 只有 VerifyProbe 需要覆盖——这正是「平台管通用、适配器管语义」的分界线。
type jsProbeDriver struct {
	// LoadDriver 是内置通用 HTTP 驱动（BuildLoadPlan / ProbePath 由它实现）。
	adapter.LoadDriver
}

// jsProbePayload 是 examples/js-demo 的 GET / 响应里与正确性相关的字段。
//
// Correctness 用 *bool 而不是 bool：字段缺省（老版本程序 / 占位实现）与显式 false
// 是两种不同的失败原因，用指针才能分辨并把原因写清楚（「缺少字段」vs「算错了」）。
type jsProbePayload struct {
	Status      string  `json:"status"`
	Correctness *bool   `json:"correctness"`
	Checksum    string  `json:"checksum"`
	Workers     float64 `json:"workers"`
	Size        float64 `json:"size"`
}

// VerifyProbe 校验一次探针响应（serve 模式下**唯一**的业务正确性判据，见 LoadDriver 的强制契约）。
//
// 判据分两层：
//  1. 平台/内置驱动的通用层（先委托）：响应体非空、非全空白；
//  2. js 的业务语义层（本函数）：响应必须是 JSON 对象，且
//     `correctness == true`（并行求和结果等于解析解）**且** `checksum` 非空
//     （确定性哈希确实算出来了，而不是返回一个空壳 200）。
//
// ★ 这里刻意不做「只要状态码 200 就通过」的宽松判定：那会把
// container-serve-design.md:537-541 记录的真实事故（HTTP 200 + Fatal error 空壳）重新放进来。
// 也绝不 return nil——那等于整体关掉 serve 模式的正确性门禁，且平台无法察觉。
func (d jsProbeDriver) VerifyProbe(ctx *adapter.Context, body []byte) error {
	if err := d.LoadDriver.VerifyProbe(ctx, body); err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(body)
	var payload jsProbePayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return fmt.Errorf("探针响应不是合法的 JSON 对象（serve 模式要求被测程序自报 correctness/checksum）: %v；响应体前 200 字节：%s",
			err, probeBodyHint(trimmed))
	}
	if payload.Correctness == nil {
		return fmt.Errorf("探针响应缺少 correctness 字段（无法判定长驻实例算得对不对）；响应体前 200 字节：%s", probeBodyHint(trimmed))
	}
	if !*payload.Correctness {
		return fmt.Errorf("探针响应报告 correctness=false：长驻实例的并行求和结果与解析解不一致（程序逻辑本身算错了，不是压测问题）；响应体前 200 字节：%s",
			probeBodyHint(trimmed))
	}
	if strings.TrimSpace(payload.Checksum) == "" {
		return fmt.Errorf("探针响应 correctness=true 但 checksum 为空：无法确认响应来自真实计算（疑似占位实现）；响应体前 200 字节：%s",
			probeBodyHint(trimmed))
	}
	return nil
}

// probeBodyHint 把响应体截断成可放进错误信息的片段（排障用，不参与判定）。
func probeBodyHint(body []byte) string {
	const maxBytes = 200
	if len(body) > maxBytes {
		return string(body[:maxBytes]) + "…"
	}
	return string(body)
}

// builtinMetricNamesOf 从 Manifest 里挑出「内置压测通路真能产出」的指标名。
//
// 为什么要筛：Manifest 是「这个程序能产出哪些指标」的声明（once 语义，由程序自报），
// 而 serve 模式的指标由平台产出（rsi-loadgen + cgroup），两套名字并不重合。
// 只把交集传给驱动，既保留「声明了内置通路给不出的指标就报错」这条守卫的价值，
// 又不会因为 once 语义的指标名把整条 serve 链路拒掉。
func builtinMetricNamesOf(m *adapter.Manifest) []string {
	if m == nil {
		return nil
	}
	out := make([]string, 0, len(m.MetricSchemas))
	for _, schema := range m.MetricSchemas {
		if adapter.IsBuiltinLoadMetric(schema.Name) {
			out = append(out, schema.Name)
		}
	}
	return out
}

// buildSystemOf 返回工程使用的构建体系描述。
func buildSystemOf(p *project) string {
	if p == nil {
		return "node"
	}
	if p.TypeScript {
		if strings.TrimSpace(p.Scripts["build"]) != "" {
			return p.PackageManager + ":build-script"
		}
		return "tsc"
	}
	return "node"
}

// checksumOf 提取目标程序输出的校验和（未提供时返回空串）。
func checksumOf(o *execOutcome) string {
	if o == nil || o.Result == nil {
		return ""
	}
	return o.Result.Checksum
}

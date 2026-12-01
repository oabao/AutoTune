// Package jsadapter 实现 JavaScript / TypeScript 语言适配器（D03 §6.1 Language Adapter）。
//
// 与 goadapter / pyadapter 面向 examples/ 内置 demo 不同，本适配器面向**任意 Node 工程**：
//
//	工程发现：package.json / tsconfig.json / 锁文件 → 语言、包管理器、入口文件、依赖规模
//	依赖安装：node_modules 缺失时按锁文件走 npm ci / pnpm / yarn（计入构建超时）
//	构建：TS 走 scripts.build 或 tsc；纯 JS 直接运行；可选 esbuild bundle/minify
//	运行：node [V8 flags] <entry>，V8 参数同时写入 NODE_OPTIONS 供 cluster 子进程继承
//	指标：目标程序 stdout 输出结构化 JSON（cpu_seconds / memory_bytes / throughput…）；
//	      未输出 JSON 时回退到 Adapter 侧实测 wall_ms（保证非侵入式程序也可观测）
//	Profile：node --cpu-prof 产出 .cpuprofile，解析 hitCount 得到热点函数
//
// 适配器价值集中在参数维度：V8 引擎参数（堆/新生代/GC/JIT）、Node 并发模型
// （worker 数 / libuv 线程池）、TypeScript 构建参数——这三类是 JS 生态性能调优的主战场。
package jsadapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"rsi-platform/internal/adapter"
)

// 编译期断言：本适配器实现 Adapter 与 SourceOptimizationAdapter 两个接口。
var (
	_ adapter.Adapter                   = (*Adapter)(nil)
	_ adapter.SourceOptimizationAdapter = (*Adapter)(nil)
)

// Adapter 是 JavaScript/TypeScript Language Adapter。
type Adapter struct {
	manifest *adapter.Manifest

	mu   sync.Mutex
	proc *exec.Cmd // Start 启动的常驻服务进程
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
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	nodePath, err := lookPath(nodeBin())
	if err != nil {
		return adapter.NewFailedResult("node 工具链不可用，请安装 Node.js（>= 14）并确保在 PATH 中"), nil
	}
	data := map[string]interface{}{"node_path": nodePath}
	if out, verr := runTool("", nil, nodeBin(), "--version"); verr == nil {
		data["node_version"] = strings.TrimSpace(string(out))
	} else {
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
	if ctx.Configuration == nil {
		ctx.Configuration = make(map[string]interface{})
	}
	for k, v := range cfg {
		ctx.Configuration[k] = v
	}
	return adapter.NewSuccessResult(), nil
}

// Start 启动常驻目标程序（HTTP 服务 / cluster 主进程）。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	spec, err := a.newRunSpec(ctx, runModeServe)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.proc != nil && a.proc.Process != nil {
		return adapter.NewFailedResult("目标程序已在运行（请先 stop）"), nil
	}
	cmd, serr := startProcess(spec.Dir, spec.envList(), spec.Bin, spec.Args...)
	if serr != nil {
		return adapter.NewFailedResult("启动失败: " + serr.Error()), nil
	}
	a.proc = cmd
	return &adapter.Result{
		Status:    adapter.StatusSuccess,
		ProcessID: cmd.Process.Pid,
		Health:    adapter.HealthHealthy,
		Data:      map[string]interface{}{"command": spec.command(), "entry": relTo(spec.Dir, spec.Entry)},
	}, nil
}

// Stop 停止常驻目标程序（含进程组内的 cluster worker 子进程）。
func (a *Adapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.proc == nil {
		return adapter.NewSuccessResult(), nil
	}
	if err := terminateProcess(a.proc); err != nil {
		return adapter.NewFailedResult("停止失败: " + err.Error()), nil
	}
	a.proc = nil
	return adapter.NewSuccessResult(), nil
}

// HealthCheck 检查常驻目标程序状态。
func (a *Adapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.proc == nil || a.proc.Process == nil {
		return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnknown}, nil
	}
	// 信号 0 用于探测进程存活（不实际发送信号）。
	if err := a.proc.Process.Signal(syscall.Signal(0)); err != nil {
		return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnhealthy}, nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthHealthy}, nil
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
			"command":           outcome.Command,
		},
	}, nil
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

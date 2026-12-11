// Package csharpadapter 实现 C#/.NET 的 Language Adapter（D03 §6.1，L3 源码优化）。
//
// 能力范围：
//   - L0 观测：程序发现（.csproj/.sln/dotnet SDK）、结构检查、指标采集；
//   - L1 参数调优：GC / JIT / 线程池 / 构建参数（.NET 特有的调优维度）；
//   - L2 Benchmark + 正确性验证；
//   - L3 源码优化：.cs 源码解析、热点定位、函数级 Patch、dotnet publish、测试。
//
// 目标程序约定（与 go-demo/java-demo 同一套结构化协议，D03 §3.3）：
//   - 接受 `--mode=once|bench|serve`、`--workers=N`、`--size=N`、`--iterations=N`；
//   - 在 stdout 输出单行 JSON：{"status","throughput","latency_ms","cpu_seconds","memory_bytes","checksum","correctness"}。
package csharpadapter

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/sandbox"
)

const (
	// defaultTargetFramework 是没有 csproj 或无法解析 TFM 时的兜底目标框架。
	defaultTargetFramework = "net8.0"
	// programTimeoutSeconds 是运行被优化目标程序的超时（见 tool.go 的 programTimeout）。
	programTimeoutSeconds = int(programTimeout / time.Second)
	// maxScanDepth 是项目/源码扫描的最大目录深度（防止在巨型仓库里全盘遍历）。
	maxScanDepth = 4
	// sourceFileScanLimit 是「无 Program.cs 时」参与候选的 .cs 文件数上限。
	sourceFileScanLimit = 200
)

// serve 模式的拒绝文案与句柄键约定。
const (
	// serveRemoteUnsupported 是 runtime=remote 时的拒绝原因。
	// docker 由统一启动器在容器内执行（端口发布 + 就绪门禁 + 生命周期），不再拒绝。
	serveRemoteUnsupported = "serve 模式暂不支持 remote 运行时环境（需远端端口映射与进程托管，待后续实现）；请改用 once/bench 模式，或将 runtime 环境设为 local/docker"
	// serveAlreadyRunning 是同一 key 二次 Start 的固定提示。
	serveAlreadyRunning = "目标程序已在运行（请先 stop）"
	// serveTaskIDKey 是 Configuration 里可选的 task 标识键（只进容器标签，不进参数模型）。
	serveTaskIDKey = "task_id"
)

// skipScanDirs 是扫描时跳过的目录（构建产物与依赖缓存，均不含用户源码）。
var skipScanDirs = map[string]bool{
	"bin": true, "obj": true, ".git": true, ".vs": true, ".idea": true,
	"node_modules": true, "packages": true, "testresults": true, ".rsi": true,
}

// 编译期断言：C# 适配器必须实现基础接口与源码优化扩展接口。
var (
	_ adapter.Adapter                   = (*Adapter)(nil)
	_ adapter.SourceOptimizationAdapter = (*Adapter)(nil)
)

// Adapter 是 C#/.NET Language Adapter。
type Adapter struct {
	manifest *adapter.Manifest

	// sandbox 用于执行目标程序（D04 §2.2：目标程序必须在 Execution Plane 中运行）。
	sandbox *sandbox.Sandbox

	mu sync.Mutex
	// serves 是已启动的 serve 句柄（键 = serveKey(ctx)，支持多程序并行 serve）。
	// 句柄生命周期完全由 adapter.StartServe / StopServe 管理（local 进程 / docker 容器）。
	serves map[string]*adapter.ServeHandle

	// snapshot 保存 ApplyConfiguration 之前的配置，供 RollbackConfig 回滚。
	// snapshotValid 区分「从未快照」与「快照本身是空配置」两种情形（否则无法正确回滚到初始空配置）。
	snapshot      map[string]interface{}
	snapshotValid bool

	// runtimeBase 是「实验开始前」产物 runtimeconfig.json 的基线（含原始字节）。
	//
	// 非 nil = 本轮实验改过产物文件且尚未成功回滚 —— 这正是 VerifyRolledBack
	// 判定「还有没回滚完的东西」的判据（与 rustadapter 的 tomlBackups 同一个角色）。
	runtimeBase *runtimeConfigBaseline
	// runtimeExpect 是回滚成功之后交接的核验基准（实验前是什么）。
	//
	// 单独留一份而不是复用 runtimeBase：runtimeBase 的语义是「待恢复的快照」，
	// 回滚成功后必须清空；核验却需要「实验前的样子」这个事实继续存在。
	// 两者混用会导致「回滚后无法核验」或「核验把已回滚误判成未回滚」。
	runtimeExpect *runtimeConfigBaseline
}

// New 创建 C#/.NET Adapter。
func New() *Adapter {
	return &Adapter{
		manifest: defaultManifest(),
		sandbox:  sandbox.NewSandbox(sandbox.Limits{TimeoutSeconds: programTimeoutSeconds}),
	}
}

// Describe 返回 C# Adapter 的 Manifest（能力声明）。
func (a *Adapter) Describe() *adapter.Manifest { return a.manifest }

// SetSandboxLimits 注入 sandbox 限制（供分布式 worker 应用 JobSpec.SandboxLimits）。
// 应在 adapter 并发使用前配置；TimeoutSeconds<=0 时回退默认 300s。
func (a *Adapter) SetSandboxLimits(l sandbox.Limits) {
	if l.TimeoutSeconds <= 0 {
		l.TimeoutSeconds = programTimeoutSeconds
	}
	a.sandbox = sandbox.NewSandbox(l)
}

// Discover 发现程序结构、SDK 版本与构建系统（.csproj/.sln）。
//
// 注意：SDK 缺失不视为失败——很多场景（仅源码分析/前端登记）不需要本机 SDK，
// 是否可用通过 Data["dotnet_available"] 表达，由上层决定是否阻断。
func (a *Adapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return adapter.NewFailedResult("work_dir 不能为空"), nil
	}
	data, err := inspectProgram(ctx.WorkDir)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// ValidateEnvironment 校验 dotnet SDK 是否可用。
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	path, version, ok := dotnetInfo()
	if !ok {
		// D2：docker/remote 环境由镜像/远端提供 SDK，宿主探测失败不足以否决本次执行；
		// env 为 nil/local 时 HostToolchainRequired 仍为 true，门禁行为与改造前一致。
		if adapter.HostToolchainRequired(ctx.ValidationEnvironment()) {
			return adapter.NewFailedResult(
				"dotnet SDK 不可用：请安装 .NET SDK（8/9），或为编译环境配置 mcr.microsoft.com/dotnet/sdk 镜像"), nil
		}
		return &adapter.Result{
			Status: adapter.StatusSuccess,
			Data: map[string]interface{}{
				"dotnet_path":      "",
				"dotnet_version":   "",
				"tools":            []string{"dotnet"},
				"toolchain_source": "environment",
				"note":             "宿主未探测到 dotnet：本次执行环境非本机，SDK 由容器镜像/远端提供，dotnet 将在环境内解析",
			},
		}, nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"dotnet_path":    path,
			"dotnet_version": version,
			"tools":          []string{"dotnet"},
		},
	}, nil
}

// Inspect 分析程序结构（在发现结果上追加源码函数与入口点统计）。
func (a *Adapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return adapter.NewFailedResult("work_dir 不能为空"), nil
	}
	data, err := inspectProgram(ctx.WorkDir)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if file, ferr := resolveSourceFile(ctx); ferr == nil {
		if src, rerr := os.ReadFile(file); rerr == nil {
			data["source_file"] = relPath(ctx.WorkDir, file)
			data["functions"] = functionsOf(string(src))
			data["classes"] = classesOf(string(src))
			data["lines"] = len(strings.Split(string(src), "\n"))
		}
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// DiscoverParameters 发现可调参数（GC / JIT / 线程池 / 构建 / 工作负载）。
func (a *Adapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	current := paramValidator.CurrentValues(nil)
	if ctx != nil {
		current = paramValidator.CurrentValues(ctx.Configuration)
	}
	return &adapter.Result{
		Status:     adapter.StatusSuccess,
		Parameters: a.manifest.ParameterSchemas,
		Data: map[string]interface{}{
			"language": "csharp",
			"current":  current,
		},
	}, nil
}

// ApplyConfiguration 应用候选配置（D03 §3.3 原则二：幂等，覆盖式合并）。
//
// 幂等性：重复应用同一份配置结果一致；运行期调优项会同步固化到产物的 runtimeconfig.json
// （configProperties 覆盖式写入），因此「应用 → 启动 → 再应用」不会累积脏状态。
// 应用前保存快照，RollbackConfig 可回到应用前状态。
func (a *Adapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	normalized, verr := paramValidator.NormalizeConfiguration(cfg)
	if verr != nil {
		return adapter.NewFailedResult(verr.Error()), nil
	}
	a.mu.Lock()
	// 只在「本轮第一次应用」时拍快照：连续应用多个候选时回滚目标是进入调优前的原始配置。
	if !a.snapshotValid {
		a.snapshot = cloneConfig(ctx.Configuration)
		a.snapshotValid = true
		// 同时捕获产物 runtimeconfig.json 的实验前基线：必须发生在**任何写入之前**，
		// 且路径推导与 writeRuntimeConfig 完全一致（outputDirOf + findRuntimeConfig）。
		// 这份基线承担两件事：回滚时精确写回原字节、核验时提供期望值。
		a.runtimeBase = captureRuntimeConfigBaseline(outputDirOf(ctx))
		a.runtimeExpect = nil
	}
	a.mu.Unlock()

	// 合并进**新 map**（不原地改 ctx.Configuration，理由见 adapter.ApplyConfig）。
	adapter.ApplyConfig(ctx, normalized)
	// 记录本轮的写入面（configProperties 键并集）：核验据此判断「候选新增的键有没有残留」。
	// 放在 actual 写入之前记录，宁可多记（保守）也不能漏记。
	a.noteWrittenRuntimeProps(runtimeConfigProperties(ctx.Configuration))
	// 自报「本适配器会消费哪些键」（N45-j）：静态事实，写在成功结果上；
	// 失败路径不带（配置没落地时「哪些键被消费」没有意义，与 go/cpp/js/rust 一致）。
	injected := a.injectedKeys()
	if target, err := writeRuntimeConfig(outputDirOf(ctx), ctx.Configuration); err != nil {
		return adapter.NewFailedResult("固化 runtimeconfig.json 失败: " + err.Error()), nil
	} else if target != "" {
		return &adapter.Result{
			Status:   adapter.StatusSuccess,
			Injected: adapter.ReportedInjection(injected),
			Data: map[string]interface{}{
				"runtime_config": target,
				"environment":    runtimeEnvironment(ctx.Configuration),
			},
		}, nil
	}
	return &adapter.Result{
		Status:   adapter.StatusSuccess,
		Injected: adapter.ReportedInjection(injected),
		Data: map[string]interface{}{
			"environment": runtimeEnvironment(ctx.Configuration),
		},
	}, nil
}

// RollbackConfig 回滚到最近一次 ApplyConfiguration 之前的配置（幂等：无快照时直接成功）。
//
// 说明：RollbackConfig 不是 adapter.Adapter 的必需方法，属于本适配器提供的可选能力，
// 供调优实验在候选配置被证伪时快速恢复（D03 §3.3 原则二的安全阀）。
//
// N41 起「恢复产物文件」不再走 writeRuntimeConfig 的合并写回，而是写回实验前捕获的
// 原始字节：merge 只覆盖属性、**从不删键**，候选新增的 System.GC.HeapHardLimit 之类
// 会留在产物里 —— 那就是「回滚报成功但环境没恢复到实验前」。
// 无基线（实验前没有该文件 / 基线不可信）时仍走原路径，保证无基线场景零回归。
func (a *Adapter) RollbackConfig(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	a.mu.Lock()
	if !a.snapshotValid {
		a.mu.Unlock()
		return adapter.NewSuccessResult(), nil
	}
	snapshot := a.snapshot
	base := a.runtimeBase
	a.mu.Unlock()

	ctx.Configuration = cloneConfig(snapshot)
	restored, err := restoreRuntimeConfig(base, outputDirOf(ctx), ctx.Configuration)
	if err != nil {
		// 恢复失败：**保留**快照与基线（不在这里清），让 VerifyRolledBack 报「仍未回滚」，
		// 由 adapter.AssessRollback 判 FAILED_ENV_DIRTY 并要求隔离；重复调用也能重试。
		return adapter.NewFailedResult("回滚 runtimeconfig.json 失败: " + err.Error()), nil
	}

	a.mu.Lock()
	a.snapshot = nil
	a.snapshotValid = false
	a.runtimeBase = nil
	// 基线交接给核验：回滚成功 ≠ 核验通过，事实由 VerifyRolledBack 独立读回确认。
	a.runtimeExpect = base
	a.mu.Unlock()

	data := map[string]interface{}{"configuration": ctx.Configuration}
	if restored != "" {
		// restored_ 前缀是 adapter.restoredFilesOf 的约定：回滚结果里的「被恢复的文件」
		// 会作为 RollbackOutcome.RestoredFiles 上报给用户。
		data["restored_runtime_config"] = []string{restored}
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   data,
	}, nil
}

// Start 启动目标程序（serve 模式）。
//
// 生命周期一律委托 adapter.StartServe：
//   - local  → 宿主进程组（与改造前逐字节一致）；
//   - docker → serve 容器（命令里只出现相对 work_dir 的容器内路径，且恒带 --init）。
//
// csharp-demo 是心跳型程序（无监听端口），因此**不实现** ServeExposer、Endpoint 为 nil：
// 就绪门禁走 L3（容器日志心跳），而不是 L2（HTTP 探活）。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	if reason := serveRejection(ctx); reason != "" {
		return adapter.NewFailedResult(reason), nil
	}

	plan, err := a.resolveRunPlan(ctx, "serve")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}

	key := serveKey(ctx)
	req := adapter.ServeRequest{
		Key:         key,
		ProgramID:   programIDOf(ctx, plan.dir),
		TaskID:      taskIDOf(ctx),
		Env:         runtimeEnvOf(ctx),
		HostWorkDir: plan.dir,
		// —— local 分支：exec.Command 直启 + 独立进程组 ——
		Bin:     plan.program,
		Args:    plan.args,
		Dir:     plan.dir,
		EnvList: plan.env,
		// —— docker 分支：容器内 sh -c。plan.program / args 已由 MustEnvPath 改写为
		// ./bin/... 或 dotnet 裸名；DOTNET_* 调优变量以 KEY=VALUE 前缀内联，与 execPlan
		// 的容器分支完全同一套拼法（同一配置产出同一命令）。
		ContainerCommand: csharpContainerCommand(ctx, plan),
		// csharp-demo 无监听端口：Endpoint 留 nil，靠日志心跳判就绪。
		Endpoint: nil,
		// 任务专属评测网络：平台在评测入口写入 ctx.EvalNetwork（设计 B3 方案 A），
		// 适配器只透传，不负责创建 / 回收。
		NetworkOverride: ctx.EvalNetworkName(),
	}
	if a.serveOf(key) != nil {
		return adapter.NewFailedResult(serveAlreadyRunning), nil
	}
	h, serr := adapter.StartServe(context.Background(), req)
	if serr != nil {
		return adapter.NewFailedResult("启动失败: " + serr.Error()), nil
	}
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
	data["program"] = plan.program
	data["args"] = plan.args
	data["dir"] = plan.dir
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		// 容器模式恒为 0（ServeHandle.PID 已保证）；local 模式是宿主进程号。
		ProcessID: h.PID,
		Health:    adapter.HealthHealthy,
		Data:      data,
	}, nil
}

// Stop 停止目标程序（幂等：未启动或 key 不匹配时返回成功）。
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

// HealthCheck 检查目标程序状态（local 进程探活 / docker 三级探活）。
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

// serveOf 返回指定 key 的 serve 句柄（无则 nil）。
func (a *Adapter) serveOf(key string) *adapter.ServeHandle {
	if key == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.serves[key]
}

// healthTarget 定位 HealthCheck 要检查的句柄（key 为空且多实例时返回 nil = UNKNOWN）。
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

// csharpContainerCommand 拼出容器内执行的命令：DOTNET_* 前缀 + program + args。
//
// 只注入 runtimeEnvironment(cfg) 产出的 KEY=VALUE，**绝不**把宿主 os.Environ() 带进容器。
func csharpContainerCommand(ctx *adapter.Context, plan *runPlan) string {
	if plan == nil {
		return ""
	}
	command := shellJoin(append([]string{plan.program}, plan.args...))
	return envPrefix(runtimeEnvironment(configOf(ctx)), command)
}

// serveRejection 返回 serve 模式下必须拒绝的原因（空串表示可以继续）。
//
// 只剩 remote 一条：docker 的 serve 现在由 adapter.StartServe 在容器里执行。
func serveRejection(ctx *adapter.Context) string {
	if env := runtimeEnvOf(ctx); env != nil && env.Kind == adapter.EnvRemote {
		return serveRemoteUnsupported
	}
	return ""
}

// serveKey 返回多实例句柄键：programID|abs(workDir)；ctx 未声明 workDir 时返回空串（泛指）。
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

// CollectMetrics 运行目标程序单次负载并采集 CPU、内存与业务指标。
func (a *Adapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := a.runTarget(ctx, "once")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	return metricsOf(r, configOf(ctx)), nil
}

// Benchmark 运行目标程序 bench 模式并采集指标。
func (a *Adapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := a.runTarget(ctx, "bench")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	res := metricsOf(r, configOf(ctx))
	res.Data["correctness"] = r.Correctness
	res.Data["checksum"] = r.Checksum
	res.Data["output_hash"] = r.Checksum
	return res, nil
}

// ValidateCorrectness 验证业务正确性（优先用户契约的多检查项，D06 §4.6；回退 correctness 标志）。
func (a *Adapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(adapter.ContractWorkDir(ctx), checks), nil
	}
	r, err := a.runTarget(ctx, "once")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if !r.Correctness {
		return adapter.NewFailedResult("正确性校验失败"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"passed":      true,
			"checksum":    r.Checksum,
			"output_hash": r.Checksum,
		},
	}, nil
}

// ---- 上下文与配置助手 ----

// configOf 返回 ctx 的配置（ctx 为 nil 时返回 nil）。
func configOf(ctx *adapter.Context) map[string]interface{} {
	if ctx == nil {
		return nil
	}
	return ctx.Configuration
}

// cloneConfig 浅拷贝配置（值均为标量，浅拷贝足够；nil 返回 nil）。
func cloneConfig(src map[string]interface{}) map[string]interface{} {
	if src == nil {
		return nil
	}
	out := make(map[string]interface{}, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// outputDirOf 返回 dotnet publish 输出目录（配置优先，缺省 <buildDir>/bin/rsi-publish）。
func outputDirOf(ctx *adapter.Context) string {
	cfg := configOf(ctx)
	if dir := configString(cfg, cfgKeyOutputDir, ""); dir != "" {
		if filepath.IsAbs(dir) {
			return dir
		}
		return filepath.Join(buildDir(ctx), dir)
	}
	base := buildDir(ctx)
	if strings.TrimSpace(base) == "" {
		return ""
	}
	return filepath.Join(base, "bin", "rsi-publish")
}

// buildDir 返回用户契约的源码目录（未指定则 WorkDir）。
func buildDir(ctx *adapter.Context) string {
	if ctx == nil {
		return ""
	}
	if ctx.Build != nil && strings.TrimSpace(ctx.Build.SourceDir) != "" {
		return filepath.Join(ctx.WorkDir, ctx.Build.SourceDir)
	}
	return ctx.WorkDir
}

// buildTimeoutSeconds 返回构建命令的生效超时（秒）。
//
// 未显式配置时用 1800s：dotnet restore + publish 首次执行经常超过默认 600s。
func buildTimeoutSeconds(ctx *adapter.Context) int {
	if ctx != nil && ctx.Build != nil && ctx.Build.BuildTimeoutSeconds > 0 {
		return ctx.Build.BuildTimeoutSeconds
	}
	return int(buildTimeoutDefault / time.Second)
}

// relPath 返回相对 root 的路径（失败时返回原路径，仅用于展示）。
func relPath(root, path string) string {
	if strings.TrimSpace(root) == "" {
		return path
	}
	if rel, err := filepath.Rel(root, path); err == nil {
		return rel
	}
	return path
}

// 项目/源码文件匹配与 TFM 解析。
var (
	// targetFrameworkRe 匹配 <TargetFramework>net8.0</TargetFramework>（含复数形式）。
	targetFrameworkRe = regexp.MustCompile(`<TargetFrameworks?>\s*([^<;]+)`)
	// entryPointRe 匹配 C# 入口点签名（static void Main / static int Main / top-level）。
	entryPointRe = regexp.MustCompile(`static\s+(?:async\s+)?(?:void|int|Task(?:<int>)?)\s+Main\s*\(`)
)

// isProjectFile 判断是否 .NET 项目文件。
func isProjectFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csproj":
		return true
	}
	return false
}

// isSolutionFile 判断是否解决方案文件。
func isSolutionFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sln", ".slnx":
		return true
	}
	return false
}

// isCSharpSource 判断是否 C# 源码文件。
func isCSharpSource(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".cs")
}

// collectFiles 在 root 下按深度上限收集匹配文件（跳过构建产物目录），结果按路径排序。
func collectFiles(root string, match func(string) bool) []string {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	var out []string
	sep := string(filepath.Separator)
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // 忽略权限/竞态错误：扫描是尽力而为
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil || rel == "." {
			return nil
		}
		depth := strings.Count(rel, sep) + 1
		if d.IsDir() {
			if skipScanDirs[strings.ToLower(d.Name())] {
				return filepath.SkipDir
			}
			if depth >= maxScanDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if match(path) {
			out = append(out, path)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// readTargetFramework 从 csproj 读取目标框架（无则返回空串）。
func readTargetFramework(projectPath string) string {
	b, err := os.ReadFile(projectPath)
	if err != nil {
		return ""
	}
	m := targetFrameworkRe.FindStringSubmatch(string(b))
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// projectFilesOf 返回 ctx 指定的项目文件列表（显式配置优先，否则扫描 buildDir）。
func projectFilesOf(ctx *adapter.Context) (projects, solutions []string) {
	base := buildDir(ctx)
	if explicit := configString(configOf(ctx), cfgKeyProjectFile, ""); explicit != "" {
		path := explicit
		if !filepath.IsAbs(path) {
			path = filepath.Join(base, explicit)
		}
		if _, err := os.Stat(path); err == nil {
			return []string{path}, nil
		}
	}
	projects = collectFiles(base, isProjectFile)
	solutions = collectFiles(base, isSolutionFile)
	return projects, solutions
}

// primarySource 选取「首选源码文件」：优先 Program.cs，其次路径最短者。
func primarySource(workDir string, sources []string) string {
	if len(sources) == 0 {
		return ""
	}
	for _, s := range sources {
		if strings.EqualFold(filepath.Base(s), "Program.cs") {
			return s
		}
	}
	best := sources[0]
	for _, s := range sources[1:] {
		if len(relPath(workDir, s)) < len(relPath(workDir, best)) {
			best = s
		}
	}
	return best
}

// inspectProgram 汇总程序结构信息（Discover / Inspect 共用）。
func inspectProgram(workDir string) (map[string]interface{}, error) {
	projects := collectFiles(workDir, isProjectFile)
	solutions := collectFiles(workDir, isSolutionFile)
	sources := collectFiles(workDir, isCSharpSource)
	if len(sources) > sourceFileScanLimit {
		sources = sources[:sourceFileScanLimit]
	}
	if len(projects) == 0 && len(solutions) == 0 && len(sources) == 0 {
		return nil, fmt.Errorf("未找到 .csproj/.sln 或 .cs 源码（%s），不是 C#/.NET 项目", workDir)
	}

	tfm := ""
	if len(projects) > 0 {
		tfm = readTargetFramework(projects[0])
	}
	if tfm == "" {
		tfm = defaultTargetFramework
	}

	primary := primarySource(workDir, sources)
	hasEntry := false
	if primary != "" {
		if b, err := os.ReadFile(primary); err == nil {
			src := string(b)
			hasEntry = entryPointRe.MatchString(src) || strings.Contains(src, "Console.CancelKeyPress")
		}
	}

	rel := func(in []string) []string {
		if len(in) == 0 {
			return nil
		}
		out := make([]string, 0, len(in))
		for _, p := range in {
			out = append(out, relPath(workDir, p))
		}
		return out
	}

	dotnetPath, dotnetVersion, dotnetOK := dotnetInfo()
	data := map[string]interface{}{
		"language":          "csharp",
		"build_system":      "dotnet",
		"project_files":     rel(projects),
		"solution_files":    rel(solutions),
		"source_file_count": len(sources),
		"target_framework":  tfm,
		"has_entry_point":   hasEntry,
		"dotnet_available":  dotnetOK,
	}
	if len(projects) > 0 {
		data["project_file"] = relPath(workDir, projects[0])
	}
	if len(solutions) > 0 {
		data["solution_file"] = relPath(workDir, solutions[0])
	}
	if primary != "" {
		data["source_file"] = relPath(workDir, primary)
	}
	if dotnetOK {
		data["dotnet_version"] = dotnetVersion
		data["dotnet_path"] = dotnetPath
	}
	return data, nil
}

// defaultManifest 返回 C#/.NET Adapter 的能力声明。
func defaultManifest() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "csharp-adapter",
		Name:            "C#/.NET Language Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeLanguage,
		Language:        "csharp",
		CapabilityLevel: adapter.CapabilitySourceOptimization, // L3：源码分析与 Patch + 构建

		CapabilityProfile: &adapter.CapabilityProfile{
			Build:          adapter.BuildModeSource,
			Lifecycle:      adapter.LifecycleModeOneShot,
			Params:         adapter.ParamsModeDeclared,
			Config:         adapter.ConfigModeFile,
			Source:         adapter.SourceModeWritable,
			Workload:       adapter.WorkloadModeInputArgs,
			Correctness:    adapter.CorrectnessModeOutputCompare,
			Rollback:       adapter.RollbackModeSnapshot,
			Reconciliation: adapter.ReconciliationModeNone,
			Warmup:         adapter.WarmupModeUnspecified,
		},
		Capabilities: []string{
			adapter.CapProgramDiscovery,
			adapter.CapParameterDiscovery,
			adapter.CapRuntimeTuning,
			adapter.CapBenchmark,
			adapter.CapCorrectnessValidation,
			adapter.CapSourceAnalysis,
			adapter.CapSourcePatch,
			adapter.CapBuild,
		},
		SupportedProgramTypes: []string{"service", "cli", "library"},
		// 语言键以 "csharp" 为主，同时声明常见别名，便于前端按用户输入匹配。
		SupportedLanguages: []string{"csharp", "cs", "c#", ".net", "dotnet"},
		SupportedOperations: []string{
			"discover", "validate_environment", "inspect", "discover_parameters",
			"apply_configuration", "start", "stop", "health_check",
			"collect_metrics", "benchmark", "validate_correctness",
			"parse_source", "analyze_source", "locate_hotspots", "apply_patch",
			"build", "run_tests",
		},
		Interfaces: []string{
			"describe", "discover", "validate_environment", "inspect",
			"discover_parameters", "apply_configuration", "start", "stop",
			"health_check", "collect_metrics", "benchmark", "validate_correctness",
			"parse_source", "analyze_source", "locate_hotspots", "apply_patch",
			"build", "run_tests",
		},
		ParameterSchemas: parameterSchemas(),
		// 负载维度声明（领域无关的参数化容器）：只声明本 Adapter 的 Benchmark
		// 运行路径上真正读取的配置键，取值均落在 ParameterSchemas 声明的合法区间内。
		LoadDimensions: loadDimensions(),
		MetricSchemas: []adapter.MetricSchema{
			{Name: "throughput", Type: "gauge", Unit: "ops_per_sec", Description: "吞吐量", LowerIsBetter: false},
			{Name: "latency_ms", Type: "gauge", Unit: "ms", Description: "延迟", LowerIsBetter: true},
			{Name: "cpu_seconds", Type: "gauge", Unit: "s", Description: "CPU 时间", LowerIsBetter: true},
			{Name: "memory_bytes", Type: "gauge", Unit: "bytes", Description: "峰值内存（MaxRSS）", LowerIsBetter: true},
			{Name: "gc_heap_bytes", Type: "gauge", Unit: "bytes", Description: "GC 托管堆大小", LowerIsBetter: true},
			{Name: "allocated_bytes", Type: "gauge", Unit: "bytes", Description: "托管分配总量", LowerIsBetter: true},
		},
		RuntimeRequirements: adapter.RuntimeRequirements{
			SupportedOS:            []string{"linux", "darwin", "windows"},
			SupportedArchitectures: []string{"amd64", "arm64"},
			Tools:                  []string{"dotnet"},
			MemoryMB:               4096,
			CPUCores:               2,
			DiskMB:                 4096, // NuGet 缓存 + 中间产物
		},
	}
}

// targetResult 是目标程序输出的结构化结果（与 go-demo / java-demo 协议一致）。
type targetResult struct {
	Status      string  `json:"status"`
	Throughput  float64 `json:"throughput"`
	LatencyMs   float64 `json:"latency_ms"`
	CPUSeconds  float64 `json:"cpu_seconds"`
	MemoryBytes int64   `json:"memory_bytes"`
	Checksum    string  `json:"checksum"`
	Correctness bool    `json:"correctness"`
	Workers     int     `json:"workers"`
	Size        int     `json:"size"`
	Iterations  int     `json:"iterations"`

	// GCHeapBytes / AllocatedBytes 是 .NET 特有指标（可选，被测程序可用 GC.GetTotalMemory 上报）。
	GCHeapBytes    int64 `json:"gc_heap_bytes"`
	AllocatedBytes int64 `json:"allocated_bytes"`
	// GCServer / TieredCompilation 是被测程序自报的运行时状态（用于验证配置真实生效）。
	GCServer          *bool `json:"gc_server"`
	TieredCompilation *bool `json:"tiered_compilation"`
}

// parseTargetOutput 解析目标程序 stdout 的 JSON（容忍前置日志输出）。
//
// 坑：dotnet 运行时/被测程序可能先打印启动日志再输出结果，
// 因此截取「首个 '{' 到末个 '}'」再解析；解析失败时返回结构化错误（含原始输出摘要）。
func parseTargetOutput(out []byte) (*targetResult, error) {
	s := strings.TrimSpace(string(out))
	if s == "" {
		return nil, fmt.Errorf("目标程序无输出，无法解析指标")
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		s = s[start : end+1]
	}
	var r targetResult
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		return nil, fmt.Errorf("解析目标程序输出失败: %w（原始输出：%s）", err, truncate(s, 400))
	}
	return &r, nil
}

// metricsOf 把目标程序结果转成统一指标（D03 §11.2：指标必须带单位）。
func metricsOf(r *targetResult, cfg map[string]interface{}) *adapter.Result {
	metrics := map[string]adapter.MetricValue{
		"throughput":   {Value: r.Throughput, Unit: "ops_per_sec"},
		"latency_ms":   {Value: r.LatencyMs, Unit: "ms"},
		"cpu_seconds":  {Value: r.CPUSeconds, Unit: "s"},
		"memory_bytes": {Value: float64(r.MemoryBytes), Unit: "bytes"},
	}
	if r.GCHeapBytes > 0 {
		metrics["gc_heap_bytes"] = adapter.MetricValue{Value: float64(r.GCHeapBytes), Unit: "bytes"}
	}
	if r.AllocatedBytes > 0 {
		metrics["allocated_bytes"] = adapter.MetricValue{Value: float64(r.AllocatedBytes), Unit: "bytes"}
	}
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: metrics,
		Data: map[string]interface{}{
			// 记录本次生效的 .NET 调优项，便于实验对比（实验记录可回放同一配置）。
			"gc_environment": runtimeEnvironment(cfg),
			"runtime_config": runtimeConfigProperties(cfg),
		},
	}
}

// truncate 截断字符串用于错误信息（max<=0 或无需截断时原样返回）。
func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// workloadArgs 组装传给被测程序的工作负载参数（--mode + 显式配置项）。
func workloadArgs(cfg map[string]interface{}, mode string) []string {
	args := []string{"--mode=" + mode}
	if v, ok := lookupInt(cfg, ParamWorkers); ok {
		args = append(args, "--workers="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamSize); ok {
		args = append(args, "--size="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamIterations); ok {
		args = append(args, "--iterations="+strconv.Itoa(v))
	}
	return args
}

// runtimeEnvOf 返回被测程序的运行环境（nil = 平台本机）。
func runtimeEnvOf(ctx *adapter.Context) *adapter.Environment {
	if ctx == nil {
		return nil
	}
	return ctx.RuntimeEnvironment()
}

// isRemoteKind 判断环境是否为「非本机」执行（docker/remote 需要走执行层而非 sandbox）。
func isRemoteKind(env *adapter.Environment) bool {
	if env == nil {
		return false
	}
	return env.Kind == adapter.EnvDocker || env.Kind == adapter.EnvRemote
}

// contextTimeoutSeconds 返回运行目标程序的超时（秒）。
func contextTimeoutSeconds() int { return programTimeoutSeconds }

// ctxBackground 是执行目标程序时使用的根上下文（脱离调用方 ctx 的取消，超时由沙箱/执行层强制）。
func ctxBackground() context.Context { return context.Background() }

// sandboxDefault 返回默认限制（300s 超时）的沙箱。
func sandboxDefault() *sandbox.Sandbox {
	return sandbox.NewSandbox(sandbox.Limits{TimeoutSeconds: programTimeoutSeconds})
}

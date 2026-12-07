package rustadapter

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/sandbox"
)

// Package rustadapter 实现 Rust 的 Language Adapter（D03 §6.1，L3 源码优化）。
//
// 能力范围：
//   - L0 观测：程序发现（Cargo.toml / cargo 工具链）、结构检查、指标采集；
//   - L1 参数调优：Cargo profile（opt-level/lto/codegen-units/panic/strip/incremental）、
//     RUSTFLAGS（target-cpu/target-feature）、运行时线程与分配器（rayon/tokio/malloc）；
//   - L2 Benchmark + 正确性验证；
//   - L3 源码优化：.rs 源码解析、热点定位、函数级 Patch、cargo build、测试。
//
// 目标程序约定（与 go-demo/java-demo/csharp-demo 同一套结构化协议，D03 §3.3）：
//   - 接受 `--mode=once|bench|serve`、`--workers=N`、`--size=N`、`--iterations=N`；
//   - 在 stdout 输出单行 JSON：
//     {"status","throughput","latency_ms","cpu_seconds","memory_bytes","checksum","correctness"}。

// Constraint 编译期断言：Rust 适配器必须实现基础接口与源码优化扩展接口。
var (
	_ adapter.Adapter                   = (*Adapter)(nil)
	_ adapter.SourceOptimizationAdapter = (*Adapter)(nil)
)

// programTimeoutSeconds 是运行被测程序的超时（秒）。
var programTimeoutSeconds = int(programTimeout / time.Second)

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

// Adapter 是 Rust Language Adapter。
type Adapter struct {
	manifest *adapter.Manifest

	// sandbox 用于执行目标程序（D04 §2.2：目标程序必须在 Execution Plane 中运行）。
	sandbox *sandbox.Sandbox
	// limits 是沙箱限制（每次运行按运行目录重建沙箱时复用）。
	limits sandbox.Limits

	mu sync.Mutex
	// serves 是已启动的 serve 句柄（键 = serveKey(ctx)，支持多程序并行 serve）。
	// 句柄生命周期完全由 adapter.StartServe / StopServe 管理。
	serves map[string]*adapter.ServeHandle

	// snapshot 保存 ApplyConfiguration 之前的配置，供 RollbackConfig 回滚。
	// snapshotValid 区分「从未快照」与「快照本身是空配置」两种情形。
	snapshot      map[string]interface{}
	snapshotValid bool

	// tomlMu 保护 tomlBackups（与 mu 分离，避免「运行期锁」与「文件快照锁」互相牵连）。
	tomlMu sync.Mutex
	// tomlBackups 保存被改写的 Cargo.toml 原始内容（path → 快照）。
	//
	// 语义（N32 P0-2 修正后）：只包含**尚未恢复**的快照。恢复成功一条删一条，
	// 于是 VerifyRolledBack 可以用「非空」直接判定「还有没回滚完的文件」。
	tomlBackups map[string]*tomlBackup
	// restoreRecords 保存最近一次恢复的**期望值**（path → 恢复后应有的内容摘要），
	// 供 VerifyRolledBack 按事实核对（见 cargotoml.go 的 tomlRestoreRecord）。
	restoreRecords map[string]*tomlRestoreRecord
}

// New 创建 Rust Adapter。
func New() *Adapter {
	limits := sandbox.Limits{TimeoutSeconds: programTimeoutSeconds}
	return &Adapter{
		manifest: defaultManifest(),
		sandbox:  sandbox.NewSandbox(limits),
		limits:   limits,
	}
}

// Describe 返回 Rust Adapter 的 Manifest（能力声明）。
func (a *Adapter) Describe() *adapter.Manifest { return a.manifest }

// SetSandboxLimits 注入 sandbox 限制（供分布式 worker 应用 JobSpec.SandboxLimits）。
// 应在 adapter 并发使用前配置；TimeoutSeconds<=0 时回退默认 300s。
func (a *Adapter) SetSandboxLimits(l sandbox.Limits) {
	if l.TimeoutSeconds <= 0 {
		l.TimeoutSeconds = programTimeoutSeconds
	}
	a.mu.Lock()
	a.limits = l
	a.sandbox = sandbox.NewSandbox(l)
	a.mu.Unlock()
}

// Discover 发现程序结构、cargo 工具链与构建系统。
//
// 注意：cargo 缺失不视为失败——很多场景（仅源码分析/前端登记）不需要本机工具链，
// 是否可用通过 Data["cargo_available"] 表达，由上层决定是否阻断。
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

// ValidateEnvironment 校验 cargo 工具链是否可用。
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	path, version, ok := cargoInfo()
	if !ok {
		// D2：docker/remote 环境由镜像/远端提供工具链，宿主探测失败不足以否决本次执行；
		// env 为 nil/local 时 HostToolchainRequired 仍为 true，门禁行为与改造前一致。
		if adapter.HostToolchainRequired(ctx.ValidationEnvironment()) {
			return adapter.NewFailedResult(
				"cargo 工具链不可用：请安装 Rust（https://rustup.rs），或设置 RSI_CARGO_BIN 指向 cargo；" +
					"编译环境也可使用 rust:1-slim 镜像"), nil
		}
		return &adapter.Result{
			Status: adapter.StatusSuccess,
			Data: map[string]interface{}{
				"cargo_path":       "",
				"cargo_version":    "",
				"tools":            []string{"cargo", "rustc"},
				"toolchain_source": "environment",
				"note":             "宿主未探测到 cargo：本次执行环境非本机，工具链由容器镜像/远端提供，cargo 将在环境内解析",
			},
		}, nil
	}
	data := map[string]interface{}{
		"cargo_path":    path,
		"cargo_version": version,
		"tools":         []string{"cargo", "rustc"},
	}
	if v, ok := rustcInfo(); ok {
		data["rustc_version"] = v
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// Inspect 分析程序结构（在发现结果上追加源码函数与类型统计）。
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
			data["types"] = typesOf(string(src))
			data["lines"] = len(strings.Split(string(src), "\n"))
		}
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// DiscoverParameters 发现可调参数（Cargo profile / RUSTFLAGS / 运行时 / 工作负载）。
func (a *Adapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	current := paramValidator.CurrentValues(nil)
	if ctx != nil {
		current = paramValidator.CurrentValues(ctx.Configuration)
	}
	_, cargoVersion, cargoOK := cargoInfo()
	return &adapter.Result{
		Status:     adapter.StatusSuccess,
		Parameters: a.manifest.ParameterSchemas,
		Data: map[string]interface{}{
			"language":        "rust",
			"current":         current,
			"cargo_available": cargoOK,
			"cargo_version":   cargoVersion,
			// 声明参数落地点，便于前端解释「为什么改 opt-level 需要重建」。
			"apply_target": map[string]interface{}{
				"cargo_toml_profile": []string{
					ParamOptLevel, ParamLTO, ParamCodegenUnits, ParamPanic, ParamStrip, ParamIncremental,
				},
				"rustflags": []string{ParamTargetCPU, ParamTargetFeatures},
				"env": []string{
					ParamRayonThreads, ParamTokioWorkerThreads, ParamMallocArenaMax,
				},
			},
		},
	}, nil
}

// ApplyConfiguration 应用候选配置（D03 §3.3 原则二：幂等，覆盖式合并）。
//
// 幂等性：
//   - 配置是覆盖式合并，重复应用同一份配置结果一致；
//   - Cargo.toml 的 [profile.release] 键值覆盖式写入，因此「应用 → 构建 → 再应用」不累积脏状态；
//   - 首次应用前保存快照（配置 + Cargo.toml 原始内容），RollbackConfig 可回到应用前状态。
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
	}
	a.mu.Unlock()

	// 合并进**新 map**（不原地改 ctx.Configuration，理由见 adapter.ApplyConfig）。
	adapter.ApplyConfig(ctx, normalized)

	profile := cargoProfile(ctx.Configuration)
	flags := rustFlags(ctx.Configuration)
	data := map[string]interface{}{
		"environment":      runtimeEnvironment(ctx.Configuration),
		"rustflags":        flags,
		"profile":          profile,
		"rebuild_required": len(profile) > 0 || flags != "",
	}

	// 自报「本适配器会消费哪些键」（N45-j）。放在写 Cargo.toml 之前算好：
	// 它是**静态事实**（哪些键会被读），与本次写入是否成功无关；但只在成功路径返回
	// （失败时配置没落地，「哪些键被消费」没有意义 —— 与 go/cpp/js 一致）。
	injected := a.injectedKeys()

	if len(profile) > 0 {
		manifest, err := readCargoManifest(buildDir(ctx))
		if err != nil {
			// 没有 Cargo.toml：profile 无处落地，回滚配置并明确报错（避免「静默不生效」）。
			a.restoreConfiguration(ctx)
			return adapter.NewFailedResult("应用 Cargo profile 失败: " + err.Error()), nil
		}
		if err := a.applyCargoProfileToFile(manifest.Path, profile); err != nil {
			// 改写失败：立即回滚，避免项目停留在半应用状态。
			if _, rerr := a.rollbackCargoToml(); rerr != nil {
				err = fmt.Errorf("%w（回滚亦失败: %v）", err, rerr)
			}
			a.restoreConfiguration(ctx)
			return adapter.NewFailedResult("改写 Cargo.toml 失败: " + err.Error()), nil
		}
		ctx.Configuration[cfgKeyCargoToml] = manifest.Path
		data["cargo_toml"] = relPath(ctx.WorkDir, manifest.Path)
	}
	res := &adapter.Result{Status: adapter.StatusSuccess, Data: data}
	res.Injected = adapter.ReportedInjection(injected)
	return res, nil
}

// RollbackConfig 回滚到最近一次 ApplyConfiguration 之前的配置与 Cargo.toml（幂等）。
//
// 说明：RollbackConfig 不是 adapter.Adapter 的必需方法，属于本适配器提供的可选能力，
// 供调优实验在候选配置被证伪时快速恢复（D03 §3.3 原则二的安全阀）。
func (a *Adapter) RollbackConfig(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	restored, err := a.rollbackCargoToml()
	if err != nil {
		return adapter.NewFailedResult("回滚 Cargo.toml 失败: " + err.Error()), nil
	}
	a.mu.Lock()
	snapshot := a.snapshot
	hasSnapshot := a.snapshotValid
	a.snapshot = nil
	a.snapshotValid = false
	a.mu.Unlock()

	if !hasSnapshot {
		return &adapter.Result{
			Status: adapter.StatusSuccess,
			Data: map[string]interface{}{
				"rolled_back":         false,
				"restored_cargo_toml": restored,
			},
		}, nil
	}
	ctx.Configuration = cloneConfig(snapshot)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"rolled_back":         true,
			"configuration":       ctx.Configuration,
			"restored_cargo_toml": restored,
		},
	}, nil
}

// restoreConfiguration 把 ctx.Configuration 恢复到快照（内部失败路径使用，不改变快照本身）。
func (a *Adapter) restoreConfiguration(ctx *adapter.Context) {
	if ctx == nil {
		return
	}
	a.mu.Lock()
	snapshot := a.snapshot
	hasSnapshot := a.snapshotValid
	a.mu.Unlock()
	if hasSnapshot {
		ctx.Configuration = cloneConfig(snapshot)
	}
}

// Start 启动目标程序（serve 模式）。
//
// 生命周期一律委托 adapter.StartServe：
//   - local  → 宿主进程组（与改造前逐字节一致）；
//   - docker → serve 容器（命令里只出现相对 work_dir 的容器内路径，且恒带 --init 让
//     PID1 转发 SIGTERM，`docker stop` 才不会退化成 5s 后 SIGKILL）。
//
// rust-demo 是心跳型程序（无监听端口），因此**不实现** ServeExposer、Endpoint 为 nil：
// 就绪门禁走 L3（容器日志心跳），而不是 L2（HTTP 探活）。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	if reason := serveRejection(ctx); reason != "" {
		return adapter.NewFailedResult(reason), nil
	}
	// 运行计划可能在锁外触发按需构建（会改写 Cargo.toml 并申请 tomlMu），
	// 因此必须先解析计划、再取 serve 句柄锁，避免同一把锁的重入死锁。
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
		// —— docker 分支：容器内 sh -c。plan.program 已由 MustEnvPath 改写为
		// ./target/release/xxx 形式；调优变量（RAYON_*/TOKIO_*/MALLOC_*）以 KEY=VALUE
		// 前缀内联，与 execPlan 的容器分支完全同一套拼法（同一配置产出同一命令）。
		ContainerCommand: rustContainerCommand(ctx, plan),
		// rust-demo 无监听端口：Endpoint 留 nil，靠日志心跳判就绪。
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

// rustContainerCommand 拼出容器内执行的命令：调优变量前缀 + program + args。
//
// 只注入 runtimeEnvironment(cfg) 产出的 KEY=VALUE（RAYON_*/TOKIO_*/MALLOC_* 等），
// **绝不**把宿主 os.Environ() 带进容器（宿主路径、代理、凭证都可能在容器内失效或泄漏）。
func rustContainerCommand(ctx *adapter.Context, plan *runPlan) string {
	if plan == nil {
		return ""
	}
	return buildEnvPrefix(runtimeEnvironment(configOf(ctx)),
		append([]string{plan.program}, plan.args...))
}

// serveRejection 返回 serve 模式下必须拒绝的原因（空串表示可以继续）。
//
// 只剩 remote 一条：docker 的 serve 现在由 adapter.StartServe 在容器里执行。
// 这里保留一条明确的中文提示（而不是依赖执行层的 ErrRemoteUnsupported 英文哨兵），
// 让用户在适配器层就能看到「render 环境不支持」的可操作说明。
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

// ---- 程序发现 ----

// inspectProgram 汇总程序结构信息（Discover / Inspect 共用）。
func inspectProgram(workDir string) (map[string]interface{}, error) {
	manifests := collectFiles(workDir, isCargoTomlFile)
	sources := collectFiles(workDir, isRustSource)
	if len(sources) > sourceFileScanLimit {
		sources = sources[:sourceFileScanLimit]
	}
	if len(manifests) == 0 && len(sources) == 0 {
		return nil, fmt.Errorf("未找到 Cargo.toml 或 .rs 源码（%s），不是 Rust/cargo 项目", workDir)
	}

	var cargo *CargoManifest
	if len(manifests) > 0 {
		if b, err := os.ReadFile(manifests[0]); err == nil {
			cargo = parseCargoToml(manifests[0], string(b))
		}
	}

	primary := primarySource(workDir, sources)
	hasMain := false
	if primary != "" {
		if b, err := os.ReadFile(primary); err == nil {
			hasMain = rustEntryPointRe.MatchString(string(b))
		}
	}
	defaultBinEntry := false
	for _, candidate := range []string{
		filepath.Join(workDir, "src", "main.rs"),
		filepath.Join(workDir, "src", "bin"),
	} {
		if info, err := os.Stat(candidate); err == nil && (info.IsDir() || !info.IsDir()) {
			defaultBinEntry = true
			break
		}
	}
	hasLib := false
	if cargo != nil {
		hasLib = cargo.HasLib
	}
	if !hasLib {
		if info, err := os.Stat(filepath.Join(workDir, "src", "lib.rs")); err == nil && !info.IsDir() {
			hasLib = true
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

	cargoPath, cargoVersion, cargoOK := cargoInfo()
	data := map[string]interface{}{
		"language":          "rust",
		"build_system":      "cargo",
		"cargo_toml_files":  rel(manifests),
		"source_file_count": len(sources),
		"has_entry_point":   hasMain,
		"is_bin":            hasMain || defaultBinEntry || (cargo != nil && cargo.IsBin()),
		"is_lib":            hasLib,
		"is_workspace":      cargo != nil && cargo.IsWorkspace,
		"cargo_available":   cargoOK,
	}
	if len(manifests) > 0 {
		data["cargo_toml"] = relPath(workDir, manifests[0])
	}
	if cargo != nil {
		if cargo.PackageName != "" {
			data["package_name"] = cargo.PackageName
		}
		if cargo.PackageVersion != "" {
			data["package_version"] = cargo.PackageVersion
		}
		if cargo.Edition != "" {
			data["edition"] = cargo.Edition
		}
		if cargo.RustVersion != "" {
			data["rust_version"] = cargo.RustVersion
		}
		if len(cargo.BinNames) > 0 {
			data["bin_names"] = cargo.BinNames
			data["bin_name"] = cargo.BinNames[0]
		} else if cargo.PackageName != "" {
			data["bin_name"] = cargo.PackageName
		}
	}
	if primary != "" {
		data["source_file"] = relPath(workDir, primary)
	}
	if cargoOK {
		data["cargo_version"] = cargoVersion
		data["cargo_path"] = cargoPath
	}
	return data, nil
}

// collectFiles 在 root 下按深度上限收集匹配文件（跳过产物目录），结果按路径排序。
func collectFiles(root string, match func(string) bool) []string {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	var out []string
	sep := string(filepath.Separator)
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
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

// primarySource 选取「首选源码文件」：优先 src/main.rs，其次路径最短者。
func primarySource(workDir string, sources []string) string {
	if len(sources) == 0 {
		return ""
	}
	for _, s := range sources {
		if strings.EqualFold(filepath.Base(s), "main.rs") {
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

// isRustSource 判断是否 Rust 源码文件。
func isRustSource(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".rs")
}

// targetResult 是目标程序输出的结构化结果（与 go-demo / csharp-demo 协议一致）。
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

	// BinaryBytes 是 Rust 特有指标：被测程序可用 std::env::current_exe() + metadata 上报体积，
	// 让 strip/lto/panic 的体积收益可被实验对比直接观测。
	BinaryBytes int64 `json:"binary_bytes"`
}

// metricsOf 把目标程序结果转成统一指标（D03 §11.2：指标必须带单位）。
func metricsOf(r *targetResult, cfg map[string]interface{}) *adapter.Result {
	metrics := map[string]adapter.MetricValue{
		"throughput":   {Value: r.Throughput, Unit: "ops_per_sec"},
		"latency_ms":   {Value: r.LatencyMs, Unit: "ms"},
		"cpu_seconds":  {Value: r.CPUSeconds, Unit: "s"},
		"memory_bytes": {Value: float64(r.MemoryBytes), Unit: "bytes"},
	}
	if r.BinaryBytes > 0 {
		metrics["binary_bytes"] = adapter.MetricValue{Value: float64(r.BinaryBytes), Unit: "bytes"}
	}
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: metrics,
		Data: map[string]interface{}{
			// 记录本次生效的 Rust 调优项，便于实验对比（实验记录可回放同一配置）。
			"profile":     cargoProfile(cfg),
			"rustflags":   rustFlags(cfg),
			"environment": runtimeEnvironment(cfg),
		},
	}
}

// ---- 运行链路助手 ----

// runPlan 描述「怎么运行被测程序」。
type runPlan struct {
	// program 是可执行文件。
	program string
	// args 是传给 program 的参数。
	args []string
	// dir 是工作目录。
	dir string
	// env 是完整环境变量（含 RAYON_*/TOKIO_*/MALLOC_* 调优项）。
	env []string
}

// runTarget 运行目标程序（指定模式）并解析其结构化 JSON 输出。
func (a *Adapter) runTarget(ctx *adapter.Context, mode string) (*targetResult, error) {
	plan, err := a.resolveRunPlan(ctx, mode)
	if err != nil {
		return nil, err
	}
	return a.execPlan(ctx, plan)
}

// resolveRunPlan 决定本次运行的可执行文件与参数（必要时按需构建）。
//
// 路径表达契约（D1）：容器内不存在宿主绝对路径，因此 program 必须在这里就统一过
// adapter.MustEnvPath 转成「相对 workDir 的容器内路径」；不可表达时返回可操作错误，
// 绝不静默回退成宿主绝对路径（那只会得到 `sh: not found`）。
// env 为 nil/local 时 MustEnvPath 原样返回，本机执行行为逐字节不变（零回归）。
func (a *Adapter) resolveRunPlan(ctx *adapter.Context, mode string) (*runPlan, error) {
	cfg := configOf(ctx)
	dir := buildDir(ctx)
	env := append(os.Environ(), runtimeEnvironment(cfg)...)
	extra := workloadArgs(cfg, mode)
	runtimeEnv := runtimeEnvOf(ctx)
	// hostWorkDir 与执行层 RunSpecified 的 workDir 严格一致（容器 -w 的挂载点来源）。
	hostWorkDir := adapter.ContractWorkDir(ctx)

	// 1) 显式指定的入口优先（用户可能已把产物装到别处）。
	if command := configString(cfg, cfgKeyCommand, ""); command != "" {
		program, err := adapter.MustEnvPath(runtimeEnv, hostWorkDir, command, "可执行文件")
		if err != nil {
			return nil, err
		}
		return &runPlan{program: program, args: extra, dir: dir, env: env}, nil
	}
	// 2) 已构建产物，或按需构建。
	bin, err := a.resolveBinary(ctx)
	if err != nil {
		return nil, err
	}
	program, err := adapter.MustEnvPath(runtimeEnv, hostWorkDir, bin, "可执行文件")
	if err != nil {
		return nil, err
	}
	return &runPlan{program: program, args: extra, dir: dir, env: env}, nil
}

// resolveBinary 返回可执行文件路径（配置 > target/release 扫描 > 按需构建）。
func (a *Adapter) resolveBinary(ctx *adapter.Context) (string, error) {
	cfg := configOf(ctx)
	if p := configString(cfg, cfgKeyBinPath, ""); p != "" {
		return p, nil
	}
	base := buildDir(ctx)
	if manifest, err := readCargoManifest(base); err == nil {
		if name := binaryNameOf(cfg, manifest); name != "" {
			if found := locateBinary(manifest.Dir, name); found != "" {
				return found, nil
			}
		}
	} else if strings.TrimSpace(base) == "" {
		return "", errors.New("运行目标程序需要 work_dir（或显式配置 command）")
	}
	out, err := a.runCargoBuild(ctx)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(out.binPath) == "" {
		return "", fmt.Errorf("构建完成但未找到可执行文件（%s/target/release）：%s", base, absentBinaryHint(base))
	}
	return out.binPath, nil
}

// execPlan 执行运行计划并解析指标。
//
// 本机执行走 sandbox（超时真实强制 + CPU/MaxRSS 采集）；
// docker/remote 环境走执行层（RunSpecified），沙箱不跨容器。
func (a *Adapter) execPlan(ctx *adapter.Context, plan *runPlan) (*targetResult, error) {
	var (
		stdout     string
		stderr     string
		exitCode   int
		cpuSeconds float64
		maxRSSKB   int64
	)

	if env := runtimeEnvOf(ctx); isRemoteKind(env) {
		// D4：运行时调优变量（RAYON_*/TOKIO_*/MALLOC_* 等）必须一并注入容器。
		// 少了它们，容器里跑的是运行时默认配置，实验数据会与候选配置不符（比跑不通更危险）。
		command := buildEnvPrefix(runtimeEnvironment(configOf(ctx)),
			append([]string{plan.program}, plan.args...))
		out, err := adapter.RunSpecified(ctxBackground(), env, plan.dir, command, programTimeoutSeconds)
		if err != nil {
			return nil, fmt.Errorf("执行目标程序失败: %w\n%s",
				err, truncate(strings.TrimSpace(string(out)), 800))
		}
		stdout = string(out)
		exitCode = 0
	} else {
		sb := a.currentSandbox(plan.dir)
		res, err := sb.Run(ctxBackground(), plan.program, plan.args, plan.env)
		if err != nil {
			return nil, fmt.Errorf("执行目标程序失败: %w", err)
		}
		stdout, stderr, exitCode = res.Stdout, res.Stderr, res.ExitCode
		cpuSeconds, maxRSSKB = res.CPUSeconds, res.MaxRSSKB
	}

	if exitCode != 0 {
		return nil, fmt.Errorf("目标程序退出码 %d: %s", exitCode, truncate(strings.TrimSpace(stderr), 800))
	}
	r, err := parseTargetOutput([]byte(stdout))
	if err != nil {
		return nil, err
	}
	// 目标程序未自报时，用沙箱实测值补齐（保证指标可用）。
	if r.CPUSeconds <= 0 && cpuSeconds > 0 {
		r.CPUSeconds = cpuSeconds
	}
	if r.MemoryBytes <= 0 && maxRSSKB > 0 {
		r.MemoryBytes = maxRSSKB * 1024
	}
	return r, nil
}

// currentSandbox 返回绑定到 dir 的沙箱（dir 为空时复用默认沙箱）。
func (a *Adapter) currentSandbox(dir string) *sandbox.Sandbox {
	a.mu.Lock()
	limits := a.limits
	base := a.sandbox
	a.mu.Unlock()
	if strings.TrimSpace(dir) == "" {
		if base == nil {
			return sandbox.NewSandbox(sandbox.Limits{TimeoutSeconds: programTimeoutSeconds})
		}
		return base
	}
	return sandbox.NewSandboxWithWorkDir(limits, dir)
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

// ctxBackground 是执行目标程序时使用的根上下文（脱离调用方 ctx 的取消，超时由沙箱/执行层强制）。
func ctxBackground() context.Context { return context.Background() }

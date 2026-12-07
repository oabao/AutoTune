// Package phpadapter 实现 PHP 语言适配器（D03 §6.1 Language Adapter）。
//
// 与 goadapter / pyadapter 面向 examples/ 内置 demo 不同，本适配器面向**任意 PHP 工程**：
//
//	工程发现：composer.json / composer.lock → 包名、框架（laravel/symfony/slim…）、
//	          依赖规模、vendor 就绪状态；入口按 public/index.php → index.php → bin/console 探测
//	构建    ：vendor/ 缺失时 composer install（--no-dev --optimize-autoloader，计入构建超时）
//	          + composer dump-autoload -o + php -l 语法门禁
//	运行    ：cli（php entry.php）/ builtin（php -S 127.0.0.1:port -t docroot）
//	          / fpm（php-fpm -F -y <临时 pool 配置>）三种形态
//	参数    ：OPcache（enable / memory / max_accelerated_files / validate_timestamps /
//	          revalidate_freq / jit / jit_buffer_size）、memory_limit、max_execution_time、
//	          realpath_cache_*、php-fpm 并发（pm / pm.max_children…）、PHP_CLI_SERVER_WORKERS
//	指标    ：目标程序 stdout 输出结构化 JSON（cpu_seconds / memory_bytes / throughput…）；
//	          未输出 JSON 时回退 Adapter 侧实测 wall_ms（保证非侵入式程序也可观测）
//	Profile ：Xdebug cachegrind（自身耗时排序），不可用时回退命名 + 调用点频次启发式
//
// 关键设计：所有 php.ini 覆盖项都通过 `-d key=value` 注入本次进程，**绝不改写全局
// php.ini**；这让「配置变更」天然幂等、可回滚，也不会污染同机的其他 PHP 进程。
package phpadapter

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"rsi-platform/internal/adapter"
)

// 编译期断言：本适配器实现 Adapter / SourceOptimizationAdapter / ServeExposer 三个接口。
var (
	_ adapter.Adapter                   = (*Adapter)(nil)
	_ adapter.SourceOptimizationAdapter = (*Adapter)(nil)
	_ adapter.ServeExposer              = (*Adapter)(nil)
)

// Adapter 是 PHP Language Adapter。
type Adapter struct {
	manifest *adapter.Manifest

	mu sync.Mutex
	// serves 是已启动的 serve 句柄（键 = serveKey(ctx)，支持多程序并行 serve）。
	// 句柄生命周期完全由 adapter.StartServe / StopServe 管理（local 进程 / docker 容器）。
	serves map[string]*adapter.ServeHandle
	// serveTempFiles 是「按 serve 键」登记的临时文件（php-fpm pool 配置），
	// 随对应句柄的 Stop 清理。按 key 分组是因为同一适配器可并行多个 serve，
	// 用单个切片会让 A 的 Stop 删掉 B 的配置文件。
	serveTempFiles map[string][]string

	// snapshot 是 ApplyConfiguration 之前的内存配置快照（供 RollbackConfig 使用）。
	snapshot    map[string]interface{}
	hasSnapshot bool
}

// New 创建 PHP 适配器。
func New() *Adapter {
	return &Adapter{manifest: defaultManifest()}
}

// Describe 返回适配器的能力声明（Manifest）。
func (a *Adapter) Describe() *adapter.Manifest { return a.manifest }

// Discover 发现工程结构（包名、框架、入口、依赖、PHP 版本）。
func (a *Adapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	proj, err := detectProject(adapter.ContractWorkDir(ctx))
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	data := map[string]interface{}{
		"language":        "php",
		"module":          proj.Name,
		"version":         proj.Version,
		"build_system":    buildSystemOf(proj),
		"entry":           relTo(proj.Root, proj.Entry),
		"docroot":         relTo(proj.Root, proj.Docroot),
		"composer":        proj.ComposerJSON,
		"composer_lock":   proj.ComposerLock,
		"vendor_ready":    proj.VendorReady,
		"dependencies":    proj.Dependencies,
		"php_files":       proj.PHPFiles,
		"frameworks":      proj.Frameworks,
		"php_requirement": proj.PHPRequirement,
		"scripts":         proj.Scripts,
	}
	// PHP 版本属于「运行环境发现」；探测失败不阻断 Discover。
	if out, verr := runTool("", nil, phpBin(), "--version"); verr == nil {
		data["runtime_version"] = firstLine(string(out))
		data["php_version"] = phpVersionOf(string(out))
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// ValidateEnvironment 检查 PHP 工具链可用性（php 必需；composer / php-fpm 视工程而定）。
//
// 门禁语义（D2）：只有「本次执行依赖宿主工具链」时，宿主缺 php 才构成拒绝理由。
// 运行/构建环境由容器或远端提供工具链时，宿主探测结果与程序能否执行无关，
// 因此降级为信息项（host_php=false），而不是把镜像里明明能跑的工程直接拒掉。
func (a *Adapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	phpPath, err := lookPath(phpBin())
	if err != nil {
		if !hostPHPRequired(ctx) {
			return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{
				"php_path":         "",
				"host_php":         false,
				"toolchain_source": "由执行环境提供（宿主未安装 PHP）",
			}}, nil
		}
		return adapter.NewFailedResult("php 工具链不可用，请安装 PHP（>= 7.4，建议 8.1+）并确保在 PATH 中"), nil
	}
	out, verr := runTool("", nil, phpBin(), "--version")
	if verr != nil {
		if !hostPHPRequired(ctx) {
			return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{
				"php_path":         phpPath,
				"host_php":         false,
				"toolchain_source": "由执行环境提供（宿主 php 无法运行）",
			}}, nil
		}
		return adapter.NewFailedResult("php 可执行但无法运行（php --version 失败）: " + truncateText(string(out), 400)), nil
	}
	data := map[string]interface{}{
		"php_path":         phpPath,
		"host_php":         true,
		"php_version":      phpVersionOf(string(out)),
		"php_version_full": firstLine(string(out)),
		"php_sapi":         phpSAPIOf(string(out)),
	}

	// 扩展清单：OPcache 与 Xdebug 决定能否做「字节码缓存调优」与「Profile 驱动优化」。
	if mods, merr := runTool("", nil, phpBin(), "-m"); merr == nil {
		modules := parsePHPModules(string(mods))
		data["opcache_available"] = modules["Zend OPcache"]
		data["xdebug_available"] = modules["Xdebug"]
		data["extension_count"] = len(modules)
	}

	// composer / php-fpm 只做信息收集：CLI 脚本无依赖时不需要 composer，
	// builtin 形态也不需要 php-fpm。
	if p, cerr := lookPath(composerBin()); cerr == nil {
		data["composer_path"] = p
		if cout, cerr2 := runTool("", nil, composerBin(), "--version", "--no-ansi"); cerr2 == nil {
			data["composer_version"] = firstLine(string(cout))
		}
	}
	if p, ferr := lookPath(fpmBin()); ferr == nil {
		data["php_fpm_path"] = p
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
}

// Inspect 分析工程结构（复用 Discover，附加入口脚本规模与函数列表）。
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
			src := string(b)
			res.Data["entry_lines"] = len(strings.Split(src, "\n"))
			res.Data["entry_functions"] = listPHPFunctions(src)
		}
	}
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
//
// PHP 适配器不做任何持久化写入：配置只存在于 ctx.Configuration（内存），
// 由运行时翻译为 `-d key=value` 注入，因此重复应用天然幂等。
func (a *Adapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// 应用前必须校验（N46）：未知键不会被 iniOverrides / runArgs 读取，
	// 静默接受它等于让候选「报成功但没生效」—— ini 停留默认值，指标等于基线。
	// 校验放在拍快照之前：被拒绝的配置不应产生任何状态（含快照）。
	normalized, verr := paramValidator.NormalizeConfiguration(cfg)
	if verr != nil {
		return adapter.NewFailedResult(verr.Error()), nil
	}
	// 只在首次应用时记录快照，保证多轮应用后仍能回滚到「本轮变更前」。
	if !a.hasSnapshot {
		a.snapshot = copyConfig(ctx.Configuration)
		a.hasSnapshot = true
	}
	// 合并进**新 map**（不原地改 ctx.Configuration，理由见 adapter.ApplyConfig）。
	adapter.ApplyConfig(ctx, normalized)
	// ★ N45-j：成功时自报「本适配器真正会消费的键」（哨兵探测从真实构建器推导）。
	// 失败路径（校验不过）不带自报：配置没落地时「哪些键被消费」没有意义。
	return &adapter.Result{
		Status:   adapter.StatusSuccess,
		Injected: adapter.ReportedInjection(a.injectedKeys()),
		Data: map[string]interface{}{
			"applied":       len(cfg),
			"ini_overrides": iniOverrides(ctx),
		},
	}, nil
}

// RollbackConfig 回滚到 ApplyConfiguration 之前的内存配置。
//
// 由于适配器从不改写 php.ini / pool 配置，"回滚" 只需恢复内存快照：
// 无文件副作用，天然幂等，也让「候选配置被拒绝」时的现场清理变成零成本操作。
func (a *Adapter) RollbackConfig(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.hasSnapshot {
		return &adapter.Result{
			Status: adapter.StatusSuccess,
			Data:   map[string]interface{}{"rolled_back": false, "reason": "没有可回滚的配置变更"},
		}, nil
	}
	restored := len(a.snapshot)
	ctx.Configuration = copyConfig(a.snapshot)
	a.snapshot = nil
	a.hasSnapshot = false
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"rolled_back": true, "restored_keys": restored},
	}, nil
}

// Start 启动常驻目标程序（内置 HTTP 服务器 / php-fpm）。
//
// 生命周期一律委托 adapter.StartServe：
//   - local  → 宿主进程组（与改造前逐字节一致）；
//   - docker → serve 容器（`php -S 0.0.0.0:<port>` 或 `php-fpm -F -y /rsi/fpm/pool.conf`；
//     pool 配置以只读卷挂进容器，命令里绝不出现宿主路径）。
func (a *Adapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	if reason := serveRejection(ctx); reason != "" {
		return adapter.NewFailedResult(reason), nil
	}
	spec, err := a.newRunSpec(ctx, runModeServe)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	mode := serveModeOf(ctx)
	key := serveKey(ctx)
	req := adapter.ServeRequest{
		Key:         key,
		ProgramID:   programIDOf(ctx, spec.Dir),
		TaskID:      taskIDOf(ctx),
		Env:         ctx.RuntimeEnvironment(),
		HostWorkDir: spec.Dir,
		// —— local 分支：exec.Command 直启 + 独立进程组 ——
		Bin:     spec.Bin,
		Args:    spec.Args,
		Dir:     spec.Dir,
		EnvList: spec.envList(),
		// —— docker 分支：容器内 sh -c（入口/docroot/router 均为容器内相对路径）——
		ContainerCommand: spec.command(),
		Endpoint:         adapter.ServeEndpointOf(a, ctx),
		// php-fpm 的 pool 配置：容器服务时以只读方式挂载（local 时为空）。
		ExtraMounts: spec.ExtraMounts,
		// 任务专属评测网络：平台在评测入口写入 ctx.EvalNetwork（设计 B3 方案 A），
		// 适配器只透传，不负责创建 / 回收。
		NetworkOverride: ctx.EvalNetworkName(),
	}
	if a.serveOf(key) != nil {
		cleanupTempFiles(spec.TempFiles)
		return adapter.NewFailedResult(serveAlreadyRunning), nil
	}
	h, serr := adapter.StartServe(context.Background(), req)
	if serr != nil {
		cleanupTempFiles(spec.TempFiles)
		return adapter.NewFailedResult("启动失败: " + serr.Error()), nil
	}
	a.mu.Lock()
	if a.serves == nil {
		a.serves = make(map[string]*adapter.ServeHandle)
	}
	if a.serveTempFiles == nil {
		a.serveTempFiles = make(map[string][]string)
	}
	if existing := a.serves[key]; existing != nil {
		a.mu.Unlock()
		_ = adapter.StopServe(context.Background(), h, 0)
		cleanupTempFiles(spec.TempFiles)
		return adapter.NewFailedResult(serveAlreadyRunning), nil
	}
	a.serves[key] = h
	a.serveTempFiles[key] = spec.TempFiles
	a.mu.Unlock()

	data := adapter.ServeResultData(h)
	// 保留既有键（command / entry / ini_overrides），前端与实验记录已依赖。
	data["command"] = spec.command()
	data["entry"] = relTo(spec.Dir, spec.Entry)
	// php 自己的 SAPI 形态（cli / builtin / fpm）改名到 php_serve_mode：
	// serve_mode 已被执行层统一占用（local / docker），两者语义不同不能混用。
	data["php_serve_mode"] = mode
	// serve_sapi 是同一值的别名：T5-2 之前调用方读的是 serve_mode，这里给一条
	// 无需改脚本的过渡路径（两者恒等，后续可只留 php_serve_mode）。
	data["serve_sapi"] = mode
	if len(spec.IniOverrides) > 0 {
		data["ini_overrides"] = spec.IniOverrides
	}
	if mode == serveModeBuiltin || mode == serveModeFPM {
		data["listen"] = adapter.ContainerListenAddr(ctx.RuntimeEnvironment(), listenPort(ctx))
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		// 容器模式恒为 0（ServeHandle.PID 已保证）；local 模式是宿主进程号。
		ProcessID: h.PID,
		Health:    adapter.HealthHealthy,
		Data:      data,
	}, nil
}

// Stop 停止常驻目标程序（含进程组内的 php-fpm worker 子进程）并清理临时文件。
//
// 幂等：未启动 / key 不匹配时返回成功。
func (a *Adapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	a.mu.Lock()
	stops := make([]*adapter.ServeHandle, 0, len(a.serves))
	tempFiles := make([]string, 0, 4)
	if key := serveKey(ctx); key != "" {
		if h := a.serves[key]; h != nil {
			stops = append(stops, h)
			delete(a.serves, key)
			tempFiles = append(tempFiles, a.serveTempFiles[key]...)
			delete(a.serveTempFiles, key)
		}
	} else {
		// 未指明 workDir：按「全部停止」处理（清理语义，兼容无 ctx 的兜底调用）。
		for k, h := range a.serves {
			stops = append(stops, h)
			delete(a.serves, k)
			tempFiles = append(tempFiles, a.serveTempFiles[k]...)
			delete(a.serveTempFiles, k)
		}
	}
	a.mu.Unlock()

	var stopErr error
	for _, h := range stops {
		if err := adapter.StopServe(context.Background(), h, 0); err != nil && stopErr == nil {
			stopErr = err
		}
	}
	// 临时文件（pool 配置）无论 stop 成败都要清理：残留文件比残留进程危害小。
	cleanupTempFiles(tempFiles)
	if stopErr != nil {
		return adapter.NewFailedResult("停止失败: " + stopErr.Error()), nil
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

// ServeEndpoint 实现 adapter.ServeExposer：PHP 内置服务器 / php-fpm 都监听 listen_port。
//
// 探活路径取 "/"：内置服务器对 "/" 默认映射到 index.php，fpm 前面没有 web server 时
// 也由 SAPI 直接响应根路径，两者都能在就绪前给出 2xx/3xx（或明确非 2xx 的失败详情）。
func (a *Adapter) ServeEndpoint(ctx *adapter.Context) *adapter.ServeEndpoint {
	return &adapter.ServeEndpoint{ContainerPort: listenPort(ctx), Path: "/"}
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

// serveRejection 返回 serve 模式下必须拒绝的原因（空串表示可以继续）。
//
// 只剩 remote 一条：docker 的 serve 现在由 adapter.StartServe 在容器里执行。
func serveRejection(ctx *adapter.Context) string {
	if env := ctx.RuntimeEnvironment(); env != nil && env.Kind == adapter.EnvRemote {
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

// hostPHPRequired 报告本次执行是否依赖「宿主 PHP 工具链」。
//
// 运行环境与构建环境任一在本机执行，就必须有宿主 php：例如 runtime=docker 但
// build=local 时，composer install / php -l 仍然跑在宿主上，缺 php 则整条链路走不通。
func hostPHPRequired(ctx *adapter.Context) bool {
	return adapter.HostToolchainRequired(ctx.RuntimeEnvironment()) || adapter.HostToolchainRequired(ctx.BuildEnvironment())
}

// buildSystemOf 返回工程使用的构建体系描述。
func buildSystemOf(p *project) string {
	if p == nil || !p.ComposerJSON {
		return "none"
	}
	return "composer"
}

// checksumOf 提取目标程序输出的校验和（未提供时返回空串）。
func checksumOf(o *execOutcome) string {
	if o == nil || o.Result == nil {
		return ""
	}
	return o.Result.Checksum
}

// copyConfig 浅拷贝配置映射（值本身是不可变标量，浅拷贝即可满足快照语义）。
func copyConfig(in map[string]interface{}) map[string]interface{} {
	if in == nil {
		return nil
	}
	out := make(map[string]interface{}, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// ---- 版本/扩展解析助手 ----

// phpVersionPattern 从 `php --version` 输出中捕获版本号。
var phpVersionPattern = regexp.MustCompile(`(?i)PHP\s+([0-9][0-9A-Za-z.\-+]*)`)

// phpSAPIPattern 从 `php --version` 输出中捕获 SAPI 名称，例如 "(cli)"。
var phpSAPIPattern = regexp.MustCompile(`\(([a-z][a-z0-9\-]*)\)`)

// phpVersionOf 解析 PHP 版本号（解析失败返回空串）。
func phpVersionOf(out string) string {
	if m := phpVersionPattern.FindStringSubmatch(out); len(m) == 2 {
		return m[1]
	}
	return ""
}

// phpSAPIOf 解析 PHP 的 SAPI（cli / cli-server / fpm-fcgi…）。
func phpSAPIOf(out string) string {
	for _, m := range phpSAPIPattern.FindAllStringSubmatch(out, -1) {
		if len(m) != 2 {
			continue
		}
		switch m[1] {
		case "cli", "cli-server", "fpm-fcgi", "cgi-fcgi", "apache2handler", "litespeed":
			return m[1]
		}
	}
	return ""
}

// parsePHPModules 解析 `php -m` 输出，返回「模块名 → 是否加载」的集合。
//
// `php -m` 会输出 `[PHP Modules]` 与 `[Zend Modules]` 两个分区标题，
// 标题行不是模块名，必须跳过（否则会把标题当成扩展统计进去）。
func parsePHPModules(out string) map[string]bool {
	modules := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		if name == "" || strings.HasPrefix(name, "[") {
			continue
		}
		modules[name] = true
	}
	return modules
}

// firstLine 返回文本的第一个非空行（用于版本号等短信息展示）。
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

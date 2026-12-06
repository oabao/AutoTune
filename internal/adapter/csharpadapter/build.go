package csharpadapter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件实现 C#/.NET 的构建（dotnet publish）与目标程序运行/指标采集链路。
//
// 构建链路（D03 §6.2）：
//  1. 用户声明 BuildSpec.BuildCommand 时优先执行（可配 Env 走 docker 编译环境）；
//  2. 否则用 `dotnet publish -c Release -o <outDir>` + 构建维度调优参数；
//  3. 产物（.dll / apphost）经 sha256 记录为 BuildArtifact；
//  4. 静态检查走用户声明命令（dotnet format / analyzers），未声明则记录为空。
//
// 运行链路：
//  1. 优先使用已发布产物（apphost > dll）；
//  2. 无产物时按需 publish（保证 collect_metrics 开箱可用）；
//  3. 本机执行走 sandbox（真实强制超时 + CPU/MaxRSS 采集）；
//  4. runtime 环境为 docker 时走 adapter.RunSpecified（执行层，D04 §2.2）。

// publishResult 是一次 dotnet publish 的结构化结果。
type publishResult struct {
	// outDir 是发布输出目录。
	outDir string
	// log 是 publish 命令的合并输出。
	log string
	// dllPath 是应用程序集路径（可能为空）。
	dllPath string
	// appHost 是发布出的本机可执行文件路径（可能为空，取决于 RID/自包含设置）。
	appHost string
	// duration 是构建耗时。
	duration time.Duration
}

// runPlan 描述「怎么运行被测程序」。
type runPlan struct {
	// program 是可执行文件（apphost 或 dotnet）。
	program string
	// args 是传给 program 的参数。
	args []string
	// dir 是工作目录。
	dir string
	// env 是完整环境变量（含 DOTNET_* 调优项）。
	env []string
	// appDLL 对应运行的应用集（无则空）。
	appDLL string
}

// Build 构建目标程序（用户契约命令优先，回退 dotnet publish）。
func (a *Adapter) Build(ctx *adapter.Context) (*adapter.Result, error) {
	start := time.Now()
	var log string
	var artifacts []adapter.BuildArtifact

	if ctx != nil && ctx.Build != nil && strings.TrimSpace(ctx.Build.BuildCommand) != "" {
		dir := buildDir(ctx)
		out, err := adapter.RunSpecified(context.Background(), ctx.BuildEnvironment(), dir,
			ctx.Build.BuildCommand, buildTimeoutSeconds(ctx))
		if err != nil {
			return adapter.NewFailedResult("构建失败: " + err.Error() + "\n" + strings.TrimSpace(string(out))), nil
		}
		log = strings.TrimSpace(string(out))
	} else {
		pr, err := a.publish(ctx)
		if err != nil {
			return adapter.NewFailedResult(err.Error()), nil
		}
		log = pr.log
		artifactPath := pr.appHost
		if artifactPath == "" {
			artifactPath = pr.dllPath
		}
		if artifactPath != "" {
			artifacts = []adapter.BuildArtifact{adapter.ComputeArtifact(artifactPath)}
		}
		recordPublish(ctx, pr)
	}

	staticCheck := adapter.RunStaticCheckIn(ctx.BuildEnvironment(), buildDir(ctx),
		staticCheckCommand(ctx), buildTimeoutSeconds(ctx))

	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"build": adapter.BuildResult{
				Status:      adapter.StatusSuccess,
				Log:         log,
				DurationMs:  time.Since(start).Milliseconds(),
				Artifacts:   artifacts,
				StaticCheck: staticCheck,
			},
			"environment": runtimeEnvironment(configOf(ctx)),
		},
	}, nil
}

// RunTests 运行测试/验证（契约检查项 > 用户验证命令 > 跑一次负载校验 correctness）。
func (a *Adapter) RunTests(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(buildDir(ctx), checks), nil
	}
	if ctx != nil && ctx.Build != nil && strings.TrimSpace(ctx.Build.ValidationCmd) != "" {
		// 验证命令通常要运行编译产物，因此在 runtime 环境（回退编译环境）中执行。
		out, err := adapter.RunSpecified(context.Background(), ctx.ValidationEnvironment(), buildDir(ctx),
			ctx.Build.ValidationCmd, ctx.Build.ValidationTimeout())
		if err != nil {
			return adapter.NewFailedResult("验证失败: " + err.Error() + "\n" + strings.TrimSpace(string(out))), nil
		}
		return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true}}, nil
	}
	r, err := a.runTarget(ctx, "once")
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if !r.Correctness {
		return adapter.NewFailedResult("源码修改后正确性校验失败"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"passed": true, "checksum": r.Checksum, "output_hash": r.Checksum},
	}, nil
}

// staticCheckCommand 返回静态检查命令（仅用户声明，未声明则跳过：
// dotnet format/analyzers 在干净项目上也可能改写文件或耗时数分钟，不适合作为默认行为）。
func staticCheckCommand(ctx *adapter.Context) string {
	if ctx != nil && ctx.Build != nil {
		return ctx.Build.StaticCheckCmd
	}
	return ""
}

// publish 执行 dotnet publish 并把产物路径写入 ctx.Configuration。
func (a *Adapter) publish(ctx *adapter.Context) (*publishResult, error) {
	base := buildDir(ctx)
	if strings.TrimSpace(base) == "" {
		return nil, fmt.Errorf("构建需要 work_dir")
	}
	projects, solutions := projectFilesOf(ctx)
	target := ""
	switch {
	case len(projects) > 0:
		target = projects[0]
	case len(solutions) > 0:
		target = solutions[0]
	default:
		return nil, fmt.Errorf("未找到 .csproj/.sln（%s），无法执行 dotnet publish", base)
	}

	// 宿主工具链门禁按「本次构建是否依赖宿主工具链」判定（D2）：
	// 编译环境为 docker/remote 时 dotnet 由镜像提供，宿主探测结果不足以否决构建。
	buildEnvironment := ctx.BuildEnvironment()
	toolchainNote := ""
	dotnet, ok := dotnetProgram(buildEnvironment)
	if !ok {
		return nil, fmt.Errorf("dotnet SDK 不可用，无法构建；请安装 .NET SDK 或为编译环境配置 mcr.microsoft.com/dotnet/sdk 镜像")
	}
	if !adapter.HostToolchainRequired(buildEnvironment) {
		// 降级为提示：容器/远端用裸命令名 dotnet，宿主绝对路径在环境内不存在。
		toolchainNote = "宿主工具链探测已跳过：本次编译环境非本机，dotnet 由容器镜像/远端提供（按裸命令名解析）"
	}

	outDir := outputDirOf(ctx)
	if outDir == "" {
		return nil, fmt.Errorf("无法确定发布输出目录")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建发布目录失败: %w", err)
	}

	cfg := configOf(ctx)
	// D1：容器内不存在宿主绝对路径，发布项目与 -o 输出目录都要改成相对 workDir 的表达。
	publishTarget, publishOutDir := target, outDir
	if adapter.NeedsContainerPaths(buildEnvironment) {
		converted, convErr := adapter.MustEnvPath(buildEnvironment, base, outDir, "发布输出目录")
		if convErr != nil {
			return nil, convErr
		}
		publishOutDir = converted
		if converted, convErr = adapter.MustEnvPath(buildEnvironment, base, target, "项目文件"); convErr != nil {
			return nil, convErr
		}
		publishTarget = converted
	}
	args := publishArgs(publishTarget, publishOutDir, cfg)
	command := shellJoin(append([]string{dotnet}, args...))
	start := time.Now()
	out, err := adapter.RunSpecified(context.Background(), buildEnvironment, base,
		command, buildTimeoutSeconds(ctx))
	log := strings.TrimSpace(string(out))
	if err != nil {
		return nil, fmt.Errorf("dotnet publish 失败: %w\n%s", err, log)
	}

	// publish 成功后按需把 GC/JIT 调优固化到 runtimeconfig.json（幂等）。
	runtimeConfig, rcErr := writeRuntimeConfig(outDir, cfg)
	if rcErr != nil {
		return nil, fmt.Errorf("固化 runtimeconfig.json 失败: %w", rcErr)
	}

	dll, appHost := locateArtifacts(outDir)
	pr := &publishResult{
		outDir:   outDir,
		log:      log,
		dllPath:  dll,
		appHost:  appHost,
		duration: time.Since(start),
	}
	if toolchainNote != "" {
		// 降级为提示（而不是静默）：构建日志里要能看出「为什么没做宿主探测」。
		pr.log = strings.TrimSpace(pr.log + "\n[rsi] " + toolchainNote)
	}
	if runtimeConfig != "" {
		pr.log = strings.TrimSpace(pr.log + "\n[rsi] runtimeconfig: " + runtimeConfig)
	}
	return pr, nil
}

// recordPublish 把发布产物写入 ctx.Configuration（供后续 Start/CollectMetrics 复用，幂等）。
func recordPublish(ctx *adapter.Context, pr *publishResult) {
	if ctx == nil || pr == nil {
		return
	}
	if ctx.Configuration == nil {
		ctx.Configuration = make(map[string]interface{}, 3)
	}
	ctx.Configuration[cfgKeyOutputDir] = pr.outDir
	if pr.dllPath != "" {
		ctx.Configuration[cfgKeyAppDLL] = pr.dllPath
	}
	if pr.appHost != "" {
		ctx.Configuration[cfgKeyCommand] = pr.appHost
	}
}

// locateArtifacts 在发布目录中定位应用程序集与本机可执行文件。
//
// 主线索是 *.runtimeconfig.json（每个可运行 .NET 应用必有），由它推导 dll 名与 apphost 名。
func locateArtifacts(outDir string) (dll, appHost string) {
	if strings.TrimSpace(outDir) == "" {
		return "", ""
	}
	if rc := findRuntimeConfig(outDir); rc != "" {
		base := strings.TrimSuffix(filepath.Base(rc), ".runtimeconfig.json")
		candidateDLL := filepath.Join(outDir, base+".dll")
		if info, err := os.Stat(candidateDLL); err == nil && !info.IsDir() {
			dll = candidateDLL
		}
		for _, candidate := range []string{filepath.Join(outDir, base), filepath.Join(outDir, base+".exe")} {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				appHost = candidate
				break
			}
		}
	}
	if dll != "" {
		return dll, appHost
	}
	// 兜底：取排序后的第一个 .dll（排除依赖库判断不了的场景，仅做尽力而为）。
	matches, err := filepath.Glob(filepath.Join(outDir, "*.dll"))
	if err != nil || len(matches) == 0 {
		return "", appHost
	}
	sort.Strings(matches)
	return matches[0], appHost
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
// 路径表达契约（D1）：容器内不存在宿主绝对路径，因此 program 与 args 里的产物路径
// 必须在这里统一过 adapter.MustEnvPath 转成「相对 workDir 的容器内路径」；
// 不可表达时返回可操作错误，绝不静默回退成宿主绝对路径（那只会得到 `sh: not found`）。
// env 为 nil/local 时 MustEnvPath 原样返回，本机执行行为逐字节不变（零回归）。
func (a *Adapter) resolveRunPlan(ctx *adapter.Context, mode string) (*runPlan, error) {
	cfg := configOf(ctx)
	dir := buildDir(ctx)
	env := append(os.Environ(), runtimeEnvironment(cfg)...)
	extra := workloadArgs(cfg, mode)
	runtimeEnv := runtimeEnvOf(ctx)
	// hostWorkDir 与执行层 RunSpecified 的 workDir 严格一致（容器 -w 的挂载点来源）。
	hostWorkDir := adapter.ContractWorkDir(ctx)

	// 1) 显式指定的入口（apphost 或 .dll）。
	if command := configString(cfg, cfgKeyCommand, ""); command != "" {
		if strings.EqualFold(filepath.Ext(command), ".dll") {
			entry, err := adapter.MustEnvPath(runtimeEnv, hostWorkDir, command, "app_dll")
			if err != nil {
				return nil, err
			}
			dotnet, ok := dotnetProgram(runtimeEnv)
			if !ok {
				return nil, fmt.Errorf("运行 %s 需要 dotnet 运行时，但未找到 dotnet", command)
			}
			return &runPlan{
				program: dotnet,
				args:    append([]string{entry}, extra...),
				dir:     dir,
				env:     env,
				appDLL:  command,
			}, nil
		}
		entry, err := adapter.MustEnvPath(runtimeEnv, hostWorkDir, command, "可执行文件")
		if err != nil {
			return nil, err
		}
		return &runPlan{program: entry, args: extra, dir: dir, env: env}, nil
	}

	// 2) 已发布产物（配置里的 app_dll 或发布目录扫描）。
	dll := configString(cfg, cfgKeyAppDLL, "")
	appHost := ""
	if dll == "" {
		dll, appHost = locateArtifacts(outputDirOf(ctx))
	}

	// 3) 没有产物则按需 publish（保证 collect_metrics/benchmark 开箱可用）。
	if dll == "" && appHost == "" {
		projects, solutions := projectFilesOf(ctx)
		if len(projects) == 0 && len(solutions) == 0 {
			return nil, fmt.Errorf("未找到可运行产物与 .csproj/.sln（%s）", dir)
		}
		pr, err := a.publish(ctx)
		if err != nil {
			return nil, err
		}
		recordPublish(ctx, pr)
		dll, appHost = pr.dllPath, pr.appHost
	}

	if appHost != "" {
		program, err := adapter.MustEnvPath(runtimeEnv, hostWorkDir, appHost, "可执行文件")
		if err != nil {
			return nil, err
		}
		return &runPlan{program: program, args: extra, dir: dir, env: env, appDLL: dll}, nil
	}
	if dll == "" {
		return nil, fmt.Errorf("发布目录 %s 中未找到可运行产物（*.runtimeconfig.json / *.dll）", outputDirOf(ctx))
	}
	dotnet, ok := dotnetProgram(runtimeEnv)
	if !ok {
		return nil, fmt.Errorf("运行 %s 需要 dotnet 运行时，但未找到 dotnet", dll)
	}
	entry, err := adapter.MustEnvPath(runtimeEnv, hostWorkDir, dll, "app_dll")
	if err != nil {
		return nil, err
	}
	return &runPlan{
		program: dotnet,
		args:    append([]string{entry}, extra...),
		dir:     dir,
		env:     env,
		appDLL:  dll,
	}, nil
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
		// D4：GC/JIT/线程池调优变量（DOTNET_*）必须一并注入容器，
		// 否则容器里跑的是运行时默认配置，实验数据会与候选配置不符（比跑不通更危险）。
		command := shellJoin(append([]string{plan.program}, plan.args...))
		command = envPrefix(runtimeEnvironment(configOf(ctx)), command)
		out, err := adapter.RunSpecified(ctxBackground(), env, plan.dir, command, contextTimeoutSeconds())
		if err != nil {
			return nil, fmt.Errorf("执行目标程序失败: %w\n%s",
				err, truncate(strings.TrimSpace(string(out)), 800))
		}
		stdout = string(out)
		exitCode = 0
	} else {
		sb := a.sandbox
		if sb == nil {
			sb = sandboxDefault()
		}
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

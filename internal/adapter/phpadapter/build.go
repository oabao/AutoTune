package phpadapter

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件负责「依赖安装 + 构建 + 测试」（D03 §6.2 Source Optimization Step 4/5）。
//
// PHP 没有传统编译步骤，构建的含义是：
//  1. composer 依赖安装（vendor/ 缺失时）——常是耗时大头，必须计入构建超时；
//  2. 自动加载优化（composer dump-autoload -o）——生成 classmap，减少运行时类查找；
//  3. 语法检查（php -l）——PHP 的「编译级」门禁，语法错误必须拦在构建阶段。
//
// 注意：OPcache 的字节码缓存属于**运行期**能力（-d opcache.*），不在构建阶段产生
// 任何持久化产物，这也是 PHP 与 Go/C++ 的根本差异。

// Build 构建目标工程并返回结构化构建结果（D03 §6.2 Step 4）。
func (a *Adapter) Build(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return adapter.NewFailedResult("构建需要 work_dir"), nil
	}
	dir := adapter.ContractWorkDir(ctx)
	proj, err := detectProject(dir)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	timeout := adapter.EffectiveBuildTimeout(ctx)
	start := time.Now()
	var logBuf strings.Builder

	// 1) composer 依赖安装。
	installLog, installed, derr := a.ensureDependencies(ctx, proj, timeout)
	appendLog(&logBuf, installLog)
	if derr != nil {
		return adapter.NewFailedResult(derr.Error()), nil
	}
	if installed {
		// 安装后重新探测：vendor/ 就绪状态与自动加载信息可能已变化。
		if refreshed, rerr := detectProject(dir); rerr == nil {
			proj = refreshed
		}
	}

	// 2) 自动加载优化。
	dumpLog, merr := a.dumpAutoload(ctx, proj, timeout)
	appendLog(&logBuf, dumpLog)
	if merr != nil {
		return adapter.NewFailedResult(merr.Error()), nil
	}

	// 3) 语法检查（php -l）：构建阶段的硬门禁。
	entry, eerr := entryOf(ctx, proj)
	if eerr != nil {
		return adapter.NewFailedResult(eerr.Error()), nil
	}
	syntaxLog, serr := lintScript(ctx, proj.Root, entry, timeout)
	appendLog(&logBuf, syntaxLog)
	if serr != nil {
		return adapter.NewFailedResult(serr.Error()), nil
	}

	// 4) 静态检查（D03 §6.2 Step 5）：用户契约优先，失败只记录不阻断。
	staticCheck := adapter.RunStaticCheckIn(ctx.BuildEnvironment(), proj.Root, staticCheckCommand(ctx), timeout)

	// 5) 构建产物：入口脚本 + composer 清单（哈希用于可复现与差异检测）。
	artifacts := collectArtifacts(proj)

	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"build": adapter.BuildResult{
				Status:       adapter.StatusSuccess,
				Log:          strings.TrimSpace(logBuf.String()),
				DurationMs:   time.Since(start).Milliseconds(),
				Artifacts:    artifacts,
				Dependencies: proj.DependencyNames,
				StaticCheck:  staticCheck,
			},
			"vendor_ready":       proj.VendorReady,
			"autoload_optimized": optimizeAutoloaderOf(ctx),
		},
	}, nil
}

// ensureDependencies 在 vendor/ 缺失时执行 composer install，返回（日志, 是否执行了安装, 错误）。
func (a *Adapter) ensureDependencies(ctx *adapter.Context, proj *project, timeout int) (string, bool, error) {
	if proj == nil {
		return "", false, fmt.Errorf("工程探测结果为空")
	}
	if proj.VendorReady {
		return "依赖已安装（vendor/ 存在），跳过 composer install", false, nil
	}
	if !proj.ComposerJSON {
		return "无 composer.json，跳过依赖安装", false, nil
	}
	if enabled, ok := configBool(ctx, paramInstallDependencies); ok && !enabled {
		return "按配置跳过依赖安装（install_dependencies=false）", false, nil
	}
	if proj.Dependencies == 0 {
		return "composer.json 未声明第三方依赖，跳过安装", false, nil
	}
	if _, lerr := lookPath(composerBin()); lerr != nil {
		// 门禁只在「构建依赖宿主工具链」时成立：构建环境是容器/远端时，
		// composer 由镜像提供，宿主没装与本次安装能否成功无关。
		if gerr := composerHostGate(ctx.BuildEnvironment()); gerr != nil {
			return "", false, gerr
		}
	}
	cmd := composerInstallCommand(ctx)
	out, err := adapter.RunSpecified(context.Background(), ctx.BuildEnvironment(), proj.Root, cmd, timeout)
	log := labelOutput("依赖安装: "+cmd, out)
	if err != nil {
		return log, false, fmt.Errorf("依赖安装失败（%s）: %v\n%s", cmd, err, truncateText(string(out), 2000))
	}
	return log, true, nil
}

// optimizeAutoloaderOf 返回是否启用自动加载优化（默认 true）。
func optimizeAutoloaderOf(ctx *adapter.Context) bool {
	if v, ok := configBool(ctx, paramOptimizeAutoloader); ok {
		return v
	}
	return true
}

// composerInstallCommand 返回 composer install 命令。
//
// 生产形态默认 `--no-dev --optimize-autoloader --prefer-dist --no-progress`：
// 少装开发依赖、生成 classmap、避免交互与进度条噪声（进度条会污染构建日志）。
func composerInstallCommand(ctx *adapter.Context) string {
	parts := []string{shellQuote(composerBin()), "install", "--no-interaction", "--prefer-dist", "--no-progress"}
	if noDev, ok := configBool(ctx, paramComposerNoDev); !ok || noDev {
		parts = append(parts, "--no-dev")
	}
	if optimizeAutoloaderOf(ctx) {
		parts = append(parts, "--optimize-autoloader")
	}
	return strings.Join(parts, " ")
}

// dumpAutoload 执行 composer dump-autoload 刷新自动加载映射。
//
// composer 不可用或 vendor/ 未就绪时只记录日志、不阻断构建：自动加载优化是
// 「锦上添花」，而缺 composer 环境不应该让一个能跑的工程构建失败。
func (a *Adapter) dumpAutoload(ctx *adapter.Context, proj *project, timeout int) (string, error) {
	if proj == nil || !proj.ComposerJSON {
		return "", nil
	}
	if !proj.VendorReady {
		return "", nil
	}
	if enabled, ok := configBool(ctx, paramDumpAutoload); ok && !enabled {
		return "按配置跳过 composer dump-autoload（dump_autoload=false）", nil
	}
	if _, lerr := lookPath(composerBin()); lerr != nil && adapter.HostToolchainRequired(ctx.BuildEnvironment()) {
		// 仅当构建依赖宿主工具链时才跳过；容器/远端环境里的 composer 与宿主无关。
		return "composer 不可用，跳过 composer dump-autoload", nil
	}
	cmd := shellQuote(composerBin()) + " dump-autoload --no-interaction"
	if optimizeAutoloaderOf(ctx) {
		cmd += " -o"
	}
	out, err := adapter.RunSpecified(context.Background(), ctx.BuildEnvironment(), proj.Root, cmd, timeout)
	log := labelOutput("自动加载优化: "+cmd, out)
	if err != nil {
		return log, fmt.Errorf("composer dump-autoload 失败: %v\n%s", err, truncateText(string(out), 2000))
	}
	return log, nil
}

// lintScript 用 `php -l` 做语法检查（PHP 的编译级门禁）。
//
// 两点与环境相关的处理：
//  1. 门禁（D2）：只有构建依赖宿主工具链时，宿主缺 php 才直接失败；容器/远端由镜像提供 php。
//  2. 路径（D1 同类问题）：待检查脚本要按构建环境表达 —— docker 下宿主绝对路径在容器里
//     并不存在，必须改写为相对容器工作目录的形式，否则 `php -l` 只会报 Could not open input file。
func lintScript(ctx *adapter.Context, dir, script string, timeout int) (string, error) {
	buildEnv := ctx.BuildEnvironment()
	if _, lerr := lookPath(phpBin()); lerr != nil {
		if gerr := lintHostGate(buildEnv); gerr != nil {
			return "", gerr
		}
		// 宿主没有 php，但构建环境自带：继续在构建环境里执行 php -l。
	}
	scriptArg, aerr := adapter.MustEnvPath(buildEnv, dir, script, "待检查的入口脚本")
	if aerr != nil {
		return "", aerr
	}
	cmd := shellQuote(phpBin()) + " -l " + shellQuote(scriptArg)
	out, err := adapter.RunSpecified(context.Background(), buildEnv, dir, cmd, timeout)
	log := labelOutput("语法检查: php -l "+filepath.Base(script), out)
	if err != nil {
		return log, fmt.Errorf("语法检查失败（%s）: %v\n%s", script, err, truncateText(string(out), 2000))
	}
	return log, nil
}

// composerHostGate 判定「宿主缺 composer」是否可以合法地导致依赖安装失败。
//
// 返回 nil 表示构建环境自带 composer（docker / remote），宿主探测结果不构成拒绝理由；
// 返回 error 表示构建就在本机，缺 composer 时确实无法安装依赖，必须给出可操作提示。
func composerHostGate(buildEnv *adapter.Environment) error {
	if !adapter.HostToolchainRequired(buildEnv) {
		return nil
	}
	return fmt.Errorf("composer 不可用，无法安装依赖（请安装 composer，或在工程内提供 vendor/）")
}

// lintHostGate 判定「宿主缺 php」是否可以合法地导致语法检查失败。
//
// 语义同 composerHostGate：只有本机构建才以「宿主有 php」为前置条件。
func lintHostGate(buildEnv *adapter.Environment) error {
	if !adapter.HostToolchainRequired(buildEnv) {
		return nil
	}
	return fmt.Errorf("php 不可用，无法执行语法检查（php -l）")
}

// staticCheckCommand 返回静态检查命令（仅用户契约；PHP 生态的 phpstan/psalm
// 需要工程自身配置，不做隐式猜测以免污染构建日志或误报）。
func staticCheckCommand(ctx *adapter.Context) string {
	if ctx != nil && ctx.Build != nil {
		return strings.TrimSpace(ctx.Build.StaticCheckCmd)
	}
	return ""
}

// collectArtifacts 收集构建产物描述（入口脚本 + composer 清单的哈希与大小）。
func collectArtifacts(proj *project) []adapter.BuildArtifact {
	if proj == nil {
		return nil
	}
	var artifacts []adapter.BuildArtifact
	seen := map[string]bool{}
	for _, path := range []string{proj.Entry, filepath.Join(proj.Root, "composer.json"), filepath.Join(proj.Root, "composer.lock")} {
		if path == "" || seen[path] || !fileExists(path) {
			continue
		}
		seen[path] = true
		artifacts = append(artifacts, adapter.ComputeArtifact(path))
	}
	return artifacts
}

// RunTests 运行测试/验证（D03 §6.2 Step 5 + D06 §4.6 正确性契约）。
//
// 优先级：多检查项契约 > 契约测试命令 > 契约验证命令 > 运行目标程序校验 correctness。
func (a *Adapter) RunTests(ctx *adapter.Context) (*adapter.Result, error) {
	if checks := ctx.CorrectnessChecks(); len(checks) > 0 {
		return adapter.RunCorrectnessContract(adapter.ContractWorkDir(ctx), checks), nil
	}
	dir := adapter.ContractWorkDir(ctx)
	if ctx != nil && ctx.Build != nil {
		if cmd := strings.TrimSpace(ctx.Build.TestCommand); cmd != "" {
			out, err := adapter.RunSpecified(context.Background(), ctx.ValidationEnvironment(), dir, cmd, ctx.Build.TestTimeout())
			if err != nil {
				return adapter.NewFailedResult("测试失败: " + err.Error() + "\n" + truncateText(string(out), 2000)), nil
			}
			return &adapter.Result{
				Status: adapter.StatusSuccess,
				Data:   map[string]interface{}{"passed": true, "command": cmd, "output": truncateText(string(out), 2000)},
			}, nil
		}
		if cmd := strings.TrimSpace(ctx.Build.ValidationCmd); cmd != "" {
			out, err := adapter.RunSpecified(context.Background(), ctx.ValidationEnvironment(), dir, cmd, ctx.Build.ValidationTimeout())
			if err != nil {
				return adapter.NewFailedResult("验证失败: " + err.Error() + "\n" + truncateText(string(out), 2000)), nil
			}
			return &adapter.Result{
				Status: adapter.StatusSuccess,
				Data:   map[string]interface{}{"passed": true, "command": cmd, "output": truncateText(string(out), 2000)},
			}, nil
		}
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
		},
	}, nil
}

// appendLog 追加一行构建日志（自动去空行，保持日志紧凑）。
func appendLog(buf *strings.Builder, line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if buf.Len() > 0 {
		buf.WriteString("\n")
	}
	buf.WriteString(line)
}

// labelOutput 给工具输出加上标签，便于在构建日志中区分阶段。
func labelOutput(label string, out []byte) string {
	body := strings.TrimSpace(string(out))
	if body == "" {
		return label + ": 无输出"
	}
	return label + ":\n" + body
}

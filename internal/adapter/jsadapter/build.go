package jsadapter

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
// Node 生态的构建语义与编译型语言不同：
//   - 纯 JavaScript 不需要编译，构建 = 装依赖 + 可选打包；
//   - TypeScript 需要 tsc（或工程自带的 build 脚本）产出 JS；
//   - 依赖安装（npm ci / install）耗时常常超过编译本身，必须计入构建超时。

// Build 构建目标工程并返回结构化构建结果（D03 §6.2 Step 4）。
//
// 流程：
//  1. 依赖安装：node_modules 缺失且有依赖声明时，按锁文件走 `npm ci` / `npm install`；
//  2. 编译/打包：用户契约 BuildCommand 优先；否则 TS 走 `npm run build` 或 `tsc`，
//     纯 JS 无构建脚本时可选 esbuild bundle；
//  3. 静态检查：用户契约 StaticCheckCmd 优先，TS 默认 `tsc --noEmit`（告警级，不阻断）。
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

	// 1) 依赖安装。
	installLog, installed, err := a.ensureDependencies(ctx, proj, timeout)
	if installLog != "" {
		appendLog(&logBuf, installLog)
	}
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if installed {
		// 安装完成后重新探测：node_modules 可能带来 tsx/esbuild 等本地工具与新的入口产物。
		if refreshed, rerr := detectProject(dir); rerr == nil {
			proj = refreshed
		}
	}

	// 2) 编译 / 打包。
	buildCmd, buildLabel := buildCommand(ctx, proj)
	if buildCmd != "" {
		out, berr := adapter.RunSpecified(context.Background(), ctx.BuildEnvironment(), dir, buildCmd, timeout)
		appendLog(&logBuf, labelOutput(buildLabel, out))
		if berr != nil {
			return adapter.NewFailedResult(fmt.Sprintf("构建失败（%s）: %v\n%s", buildLabel, berr, truncateText(string(out), 2000))), nil
		}
		if refreshed, rerr := detectProject(dir); rerr == nil {
			proj = refreshed
		}
	} else if proj.Entry != "" && proj.ModuleType != "module" {
		// 纯 JS（CommonJS）无构建步骤：用 `node --check` 做一次语法自检（告警级）。
		// ESM 工程跳过：`node --check` 以 CJS 解析，会对 import 语句误报语法错误。
		//
		// 构建环境不是本机时跳过：宿主 node 既看不到容器里的工程，也不是本次构建的工具链，
		// 强行执行只会得到一条与工程无关的告警。
		if !adapter.HostToolchainRequired(ctx.BuildEnvironment()) {
			appendLog(&logBuf, "跳过语法自检（node --check）：构建环境由容器/远端提供工具链")
		} else if out, cerr := runTool(proj.Root, nil, nodeBin(), "--check", proj.Entry); cerr != nil {
			appendLog(&logBuf, "语法自检（node --check）失败（告警，不阻断）:\n"+strings.TrimSpace(string(out)))
		} else {
			appendLog(&logBuf, "语法自检（node --check）通过")
		}
	}

	// 3) 静态检查（D03 §6.2 Step 5），在编译环境中执行，失败只记录不阻断。
	staticCheck := adapter.RunStaticCheckIn(ctx.BuildEnvironment(), dir, staticCheckCommand(ctx, proj), timeout)

	// 4) 构建产物：入口文件（TS 构建产物即 JS 入口）+ 包清单。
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
		},
	}, nil
}

// ensureDependencies 在 node_modules 缺失时安装依赖，返回（日志, 是否执行了安装, 错误）。
//
// 安装命令策略：
//   - 有锁文件：`npm ci` / `pnpm install --frozen-lockfile` / `yarn install --frozen-lockfile`（可复现）；
//   - 无锁文件：`npm install --no-audit --no-fund`（宽松安装）；
//   - `npm ci` 失败时回退 `npm install`：锁文件与 package.json 不同步是常见现场问题，
//     此时应当尽可能把依赖装上，而不是直接判定构建失败。
func (a *Adapter) ensureDependencies(ctx *adapter.Context, proj *project, timeout int) (string, bool, error) {
	if proj == nil {
		return "", false, fmt.Errorf("工程探测结果为空")
	}
	if proj.HasNodeModules {
		return "", false, nil
	}
	if enabled, ok := configBool(ctx, paramInstallDependencies); ok && !enabled {
		return "按配置跳过依赖安装（install_dependencies=false）", false, nil
	}
	if proj.Dependencies == 0 {
		return "", false, nil
	}

	pm := packageManagerOf(ctx, proj)
	cmd := installCommand(pm, proj.LockFile)
	out, err := adapter.RunSpecified(context.Background(), ctx.BuildEnvironment(), proj.Root, cmd, timeout)
	log := labelOutput("依赖安装: "+cmd, out)
	if err != nil {
		if pm == "npm" && strings.HasPrefix(cmd, "npm ci") {
			fallback := "npm install --no-audit --no-fund"
			out2, err2 := adapter.RunSpecified(context.Background(), ctx.BuildEnvironment(), proj.Root, fallback, timeout)
			log += "\n" + labelOutput("npm ci 失败，回退 "+fallback, out2)
			if err2 != nil {
				return log, false, fmt.Errorf("依赖安装失败（%s）: %v\n%s", fallback, err2, truncateText(string(out2), 2000))
			}
			return log, true, nil
		}
		return log, false, fmt.Errorf("依赖安装失败（%s）: %v\n%s", cmd, err, truncateText(string(out), 2000))
	}
	return log, true, nil
}

// installCommand 返回包管理器对应的依赖安装命令。
func installCommand(pm, lockFile string) string {
	switch pm {
	case "pnpm":
		if lockFile == "pnpm-lock.yaml" {
			return "pnpm install --frozen-lockfile"
		}
		return "pnpm install"
	case "yarn":
		if lockFile == "yarn.lock" {
			return "yarn install --frozen-lockfile"
		}
		return "yarn install"
	default:
		if lockFile == "package-lock.json" || lockFile == "npm-shrinkwrap.json" {
			return "npm ci"
		}
		return "npm install --no-audit --no-fund"
	}
}

// buildCommand 返回（构建命令, 构建方式标签）。
//
// 优先级：用户契约 BuildCommand > typecheck 之外的工程脚本 > tsc > esbuild 打包。
// 返回空命令表示「纯 JavaScript，无需构建」。
func buildCommand(ctx *adapter.Context, proj *project) (string, string) {
	if ctx != nil && ctx.Build != nil && strings.TrimSpace(ctx.Build.BuildCommand) != "" {
		return ctx.Build.BuildCommand, "用户契约构建命令"
	}
	if proj == nil {
		return "", ""
	}
	pm := packageManagerOf(ctx, proj)
	if proj.TypeScript {
		if strings.TrimSpace(proj.Scripts["build"]) != "" {
			return pm + " run build", "package.json scripts.build"
		}
		return tscCommand(configString(ctx, paramTSTarget)), "tsc 编译"
	}
	if bundle, ok := configBool(ctx, paramBundle); ok && bundle {
		if cmd, ok := bundleCommandForProbe(ctx, proj); ok {
			return cmd, "esbuild 打包"
		}
	}
	return "", ""
}

// esbuildExists 是 `buildCommand` 判断「本地 esbuild 在不在」的唯一入口。
//
// ★ 抽成变量（而不是内联 `fileExists`）是为了让注入探测能**替换文件系统事实**：
// 探测现场没有 node_modules，若直接 fileExists 则 bundle/minify/ts_target 恒不可观测
// ⇒ 只能靠人写例外清单（N45-j 的 65% 覆盖率就是这么来的）。
// 生产路径上它恒为 `fileExists`，行为与抽之前完全一致。
var esbuildExists = fileExists

// bundleCommandForProbe 是 `buildCommand` 调用打包的那一步：
// 取值（ctx）→ 前置条件（esbuild 存在）→ 拼装（纯函数）。
func bundleCommandForProbe(ctx *adapter.Context, proj *project) (string, bool) {
	if !bundleUsable(proj, esbuildExists) {
		return "", false
	}
	return bundleCommandFor(esbuildPathOf(proj), proj.Entry, configString(ctx, paramTSTarget),
		minifyEnabled(ctx))
}

// minifyEnabled 读取 minify 的生效值（未设置/非法 ⇒ false）。
//
// ★ 为什么不直接在调用点写 `configBoolOr`：源码扫描守卫（N45-j 的反向断言）
// 认的是 `configBool(ctx, <ident>)` 这一种写法，用别名会让 minify 变成
// 「探测表里有、但扫描判定它没被读取」——同一语义两种写法是自己制造的不一致。
func minifyEnabled(ctx *adapter.Context) bool {
	v, _ := configBool(ctx, paramMinify)
	return v
}

// tscCommand 返回 TypeScript 编译命令。
//
// target 为空 ⇒ 只用 tsconfig.json（用户没指定时不强加 --target，避免与工程配置打架）。
//
// ★ 拆成纯函数的理由（N45-k）：`ts_target` 原先隐在 `buildCommand` 内部，
// 而 `buildCommand` 需要 `*project`（真实工程目录）才能调用 ⇒ 注入自报只能靠
// 人手写例外清单。抽出来后 `ts_target` 由机器验证（见 `injection_ctx.go`）。
func tscCommand(target string) string {
	cmd := "npx --no-install tsc -p tsconfig.json"
	if target != "" {
		cmd += " --target " + target
	}
	return cmd
}

// esbuildPathOf 返回工程内本地 esbuild 的路径。
//
// ★ 单独抽出的理由（N45-k）：`bundleCommand` 原先自己拼这个路径，于是
// 「esbuild 在不在」与「bundle/minify/ts_target 怎么写进命令」耦合在一起，
// 探测没法只替换前者。拆开后探测可以给一个虚构路径、保留后者，从而
// 观测到这三个键的真实影响。
//
// 返回空串表示没有可用的本地 esbuild（`bundleCommandFor` 会判 false）。
func esbuildPathOf(proj *project) string {
	if proj == nil || proj.Root == "" {
		return ""
	}
	return filepath.Join(proj.Root, "node_modules", ".bin", "esbuild")
}

// bundleCommandFor 是 `bundleCommand` 的**纯参数**形态：只依赖（esbuild 路径, 入口, 配置值）。
//
// 为什么保留 `bundleCommand` 而不直接改签名：`bundleCommand` 是「从 ctx+proj 取值」
// 的那一层，取值语义（configString/configBool 的归一化）变了要能被既有用例抓到；
// 而这里只负责「值 → 命令串」，是探测真正要比较的那一段。
func bundleCommandFor(esbuild, entry, target string, minify bool) (string, bool) {
	if esbuild == "" || entry == "" {
		return "", false
	}
	outFile := filepath.Join("dist", "bundle.js")
	parts := []string{
		shellQuote(esbuild),
		shellQuote(entry),
		"--bundle",
		"--platform=node",
		"--outfile=" + shellQuote(outFile),
		"--log-level=warning",
	}
	if target != "" {
		parts = append(parts, "--target="+shellQuote(strings.ToLower(target)))
	}
	if minify {
		parts = append(parts, "--minify")
	}
	return strings.Join(parts, " "), true
}

// bundleUsable 判断工程里是否真的能打包（本地 esbuild 存在且入口已探测到）。
//
// 这是 `bundleCommandFor` 的**前置条件**，单独成函数是为了让注入探测可以
// 「假定前置条件成立、只比较命令串」——否则探测在没有 node_modules 的空白现场
// 永远拿不到输出，于是 bundle/minify/ts_target 看起来「不被消费」（少报）。
func bundleUsable(proj *project, exists func(string) bool) bool {
	if proj == nil || proj.Entry == "" {
		return false
	}
	p := esbuildPathOf(proj)
	return p != "" && exists(p)
}


// staticCheckCommand 返回静态检查命令（用户契约优先；TS 默认 tsc --noEmit）。
func staticCheckCommand(ctx *adapter.Context, proj *project) string {
	if ctx != nil && ctx.Build != nil && strings.TrimSpace(ctx.Build.StaticCheckCmd) != "" {
		return ctx.Build.StaticCheckCmd
	}
	if proj != nil && proj.TypeScript {
		return "npx --no-install tsc --noEmit"
	}
	return ""
}

// collectArtifacts 收集构建产物描述（入口文件 + package.json 的哈希与大小）。
func collectArtifacts(proj *project) []adapter.BuildArtifact {
	if proj == nil {
		return nil
	}
	var artifacts []adapter.BuildArtifact
	if proj.Entry != "" && fileExists(proj.Entry) {
		artifacts = append(artifacts, adapter.ComputeArtifact(proj.Entry))
	}
	pkgPath := filepath.Join(proj.Root, "package.json")
	if fileExists(pkgPath) {
		pkgArtifact := adapter.ComputeArtifact(pkgPath)
		if len(artifacts) == 0 || artifacts[0].Path != pkgArtifact.Path {
			artifacts = append(artifacts, pkgArtifact)
		}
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

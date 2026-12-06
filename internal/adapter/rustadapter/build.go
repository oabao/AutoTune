package rustadapter

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件实现 Rust 的构建（cargo build --release）与运行链路辅助。
//
// 构建链路（D03 §6.2）：
//  1. 用户声明 BuildSpec.BuildCommand 时优先执行（可配 Env 走 docker 编译环境）；
//  2. 否则用 `cargo build --release [--bin <name>] [-j N]`，并在命令前注入 RUSTFLAGS；
//  3. 构建前把 profile 参数写进 Cargo.toml 的 [profile.release]（先备份，可回滚）；
//  4. 产物 `<dir>/target/release/<bin>` 经 sha256 记录为 BuildArtifact；
//  5. 静态检查只走用户声明命令（`cargo clippy` 未必安装，不适合作为默认行为）。

const (
	// maxScanDepth 是项目/源码扫描的最大目录深度（防止在巨型 workspace 里全盘遍历）。
	maxScanDepth = 4
	// sourceFileScanLimit 是参与候选的 .rs 文件数上限。
	sourceFileScanLimit = 200
)

// skipScanDirs 是扫描时跳过的目录（构建产物与依赖缓存，均不含用户源码）。
var skipScanDirs = map[string]bool{
	"target": true, ".git": true, ".idea": true, "node_modules": true,
	"vendor": true, ".rsi": true, "benches_cache": true,
}

// buildOutput 是一次 cargo build 的结构化结果。
type buildOutput struct {
	// binPath 是构建出的可执行文件绝对路径（可能为空：纯 lib crate）。
	binPath string
	// log 是 cargo build 的合并输出。
	log string
	// profile 是本次写入 Cargo.toml 的 profile 键值。
	profile map[string]string
	// cargoToml 是被改写的 Cargo.toml 绝对路径（未改写则为空）。
	cargoToml string
	// rustflags 是本次构建注入的 RUSTFLAGS。
	rustflags string
	// duration 是构建耗时。
	duration time.Duration
}

// Build 构建目标程序（用户契约命令优先，回退 cargo build --release）。
func (a *Adapter) Build(ctx *adapter.Context) (*adapter.Result, error) {
	start := time.Now()
	var log string
	var artifacts []adapter.BuildArtifact
	// binPath 记录本次构建产物，用于回填 binary_bytes 指标（strip/lto 的体积收益可直接观测）。
	var binPath string

	// 无论走自定义命令还是内置 cargo build，profile 参数都必须先落到 Cargo.toml，
	// 否则「opt_level/lto 等参数」对用户自定义构建静默失效。
	profile := cargoProfile(configOf(ctx))
	if len(profile) > 0 {
		if manifest, err := readCargoManifest(buildDir(ctx)); err == nil {
			if err := a.applyCargoProfileToFile(manifest.Path, profile); err != nil {
				return adapter.NewFailedResult("改写 Cargo.toml 失败: " + err.Error()), nil
			}
			if ctx != nil {
				if ctx.Configuration == nil {
					ctx.Configuration = make(map[string]interface{}, 2)
				}
				ctx.Configuration[cfgKeyCargoToml] = manifest.Path
			}
		}
	}

	if ctx != nil && ctx.Build != nil && strings.TrimSpace(ctx.Build.BuildCommand) != "" {
		dir := buildDir(ctx)
		out, err := adapter.RunSpecified(context.Background(), ctx.BuildEnvironment(), dir,
			ctx.Build.BuildCommand, buildTimeoutSeconds(ctx))
		if err != nil {
			return adapter.NewFailedResult("构建失败: " + err.Error() + "\n" + strings.TrimSpace(string(out))), nil
		}
		log = strings.TrimSpace(string(out))
	} else {
		out, err := a.runCargoBuild(ctx)
		if err != nil {
			return adapter.NewFailedResult(err.Error()), nil
		}
		log = out.log
		if out.binPath != "" {
			binPath = out.binPath
			artifacts = []adapter.BuildArtifact{adapter.ComputeArtifact(out.binPath)}
		}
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
			"binary_bytes": binarySizeOf(binPath),
			"profile":      cargoProfile(configOf(ctx)),
			"rustflags":    rustFlags(configOf(ctx)),
			"environment":  runtimeEnvironment(configOf(ctx)),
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

// staticCheckCommand 返回静态检查命令（仅用户声明；cargo clippy 未必安装，不设默认值）。
func staticCheckCommand(ctx *adapter.Context) string {
	if ctx != nil && ctx.Build != nil {
		return ctx.Build.StaticCheckCmd
	}
	return ""
}

// runCargoBuild 执行 cargo build --release 并记录产物路径（幂等：已构建则 cargo 自身快速返回）。
func (a *Adapter) runCargoBuild(ctx *adapter.Context) (*buildOutput, error) {
	base := buildDir(ctx)
	if strings.TrimSpace(base) == "" {
		return nil, fmt.Errorf("构建需要 work_dir")
	}
	manifest, err := readCargoManifest(base)
	if err != nil {
		return nil, err
	}
	// 宿主工具链门禁按「本次构建是否依赖宿主工具链」判定（D2）：
	// 编译环境为 docker/remote 时工具链由镜像/远端提供，宿主探测失败不应否决构建。
	buildEnvironment := ctx.BuildEnvironment()
	toolchainNote := ""
	cargo, _, ok := cargoInfo()
	switch {
	case !ok && adapter.HostToolchainRequired(buildEnvironment):
		return nil, fmt.Errorf("cargo 工具链不可用，无法构建；请安装 Rust（https://rustup.rs）或设置 RSI_CARGO_BIN")
	case !ok:
		// 容器/远端自带工具链：用裸命令名，交给环境内 PATH 解析。
		cargo = "cargo"
		toolchainNote = "宿主未探测到 cargo：编译环境非本机，已改为在环境内解析 cargo（工具链由镜像/远端提供）"
	case !adapter.HostToolchainRequired(buildEnvironment):
		// 宿主 cargo 的绝对路径在容器内不存在，同样改用裸命令名。
		cargo = "cargo"
	}

	cfg := configOf(ctx)
	profile := cargoProfile(cfg)
	if len(profile) > 0 {
		if err := a.applyCargoProfileToFile(manifest.Path, profile); err != nil {
			return nil, fmt.Errorf("改写 Cargo.toml 失败: %w", err)
		}
	}

	args := append([]string{cargo}, cargoBuildArgs(cfg, manifest)...)
	command := buildEnvPrefix(buildEnv(cfg), args)
	start := time.Now()
	out, err := adapter.RunSpecified(context.Background(), ctx.BuildEnvironment(), manifest.Dir,
		command, buildTimeoutSeconds(ctx))
	log := strings.TrimSpace(string(out))
	if err != nil {
		return nil, fmt.Errorf("cargo build 失败: %w\n%s", err, log)
	}

	result := &buildOutput{
		log:       log,
		profile:   profile,
		rustflags: rustFlags(cfg),
		duration:  time.Since(start),
	}
	if toolchainNote != "" {
		// 降级为提示（而不是静默）：让用户在构建日志里看到「为什么没做宿主探测」。
		result.log = strings.TrimSpace(result.log + "\n[rsi] " + toolchainNote)
	}
	if len(profile) > 0 {
		result.cargoToml = manifest.Path
	}
	if name := binaryNameOf(cfg, manifest); name != "" {
		if found := locateBinary(manifest.Dir, name); found != "" {
			result.binPath = found
		}
	}
	recordBuild(ctx, result)
	return result, nil
}

// cargoBuildArgs 组装 cargo build 参数（构建维度调优）。
func cargoBuildArgs(cfg map[string]interface{}, m *CargoManifest) []string {
	args := []string{"build", "--release"}
	if name, ok := buildBinTarget(cfg, m); ok {
		args = append(args, "--bin", name)
	}
	if jobs, ok := lookupInt(cfg, ParamJobs); ok && jobs > 0 {
		args = append(args, "-j", strconv.Itoa(jobs))
	}
	return args
}

// buildBinTarget 返回 `cargo build --bin` 的目标名，以及是否需要显式指定。
//
// 纯 lib crate（无 [[bin]]、无 src/main.rs）必须不带 --bin，否则 cargo 会直接报错。
func buildBinTarget(cfg map[string]interface{}, m *CargoManifest) (string, bool) {
	if m == nil {
		return "", false
	}
	if name := configString(cfg, ParamBinName, ""); name != "" {
		return name, true
	}
	if len(m.BinNames) > 0 {
		return m.BinNames[0], true
	}
	if m.PackageName == "" {
		return "", false
	}
	if info, err := os.Stat(filepath.Join(m.Dir, "src", "main.rs")); err == nil && !info.IsDir() {
		return m.PackageName, true
	}
	return "", false
}

// recordBuild 把构建产物写入 ctx.Configuration（供后续 Start/CollectMetrics 复用，幂等）。
func recordBuild(ctx *adapter.Context, out *buildOutput) {
	if ctx == nil || out == nil {
		return
	}
	if ctx.Configuration == nil {
		ctx.Configuration = make(map[string]interface{}, 2)
	}
	if out.binPath != "" {
		ctx.Configuration[cfgKeyBinPath] = out.binPath
	}
	if out.cargoToml != "" {
		ctx.Configuration[cfgKeyCargoToml] = out.cargoToml
	}
}

// buildTimeoutSeconds 返回构建命令的生效超时（秒）。
//
// 未显式配置时用 1800s：cargo 首次编译依赖树经常超过默认 600s。
func buildTimeoutSeconds(ctx *adapter.Context) int {
	if ctx != nil && ctx.Build != nil && ctx.Build.BuildTimeoutSeconds > 0 {
		return ctx.Build.BuildTimeoutSeconds
	}
	return int(buildTimeoutDefault / time.Second)
}

// parseTargetOutput 解析目标程序 stdout 的 JSON（容忍前置日志输出）。
//
// 坑：目标程序可能先打印启动日志再输出结果，因此截取「首个 '{' 到末个 '}'」再解析；
// 解析失败时返回结构化错误（含原始输出摘要）。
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

// binarySizeOf 返回文件体积（不存在返回 0）。
func binarySizeOf(path string) int64 {
	if strings.TrimSpace(path) == "" {
		return 0
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return 0
	}
	return info.Size()
}

// absentBinaryHint 生成「产物缺失」的可诊断提示（列出 target/release 是否已存在）。
func absentBinaryHint(dir string) string {
	release := filepath.Join(dir, "target", "release")
	if info, err := os.Stat(release); err == nil && info.IsDir() {
		return "target/release 已存在但未找到目标二进制，请确认 Cargo.toml 的 [[bin]] 名与 bin_name 参数"
	}
	return "target/release 不存在，说明 cargo build 未成功执行"
}

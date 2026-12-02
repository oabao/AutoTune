package adapter

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	// dockerProbeTimeout 是探测 docker daemon 是否可用的超时。
	dockerProbeTimeout = 15 * time.Second
	// dockerInspectTimeout 是检查镜像是否存在的超时。
	dockerInspectTimeout = 30 * time.Second
	// dockerCleanupTimeout 是超时后清理孤儿容器的超时（不能复用已过期的执行 context）。
	dockerCleanupTimeout = 20 * time.Second
	// dockerExecNamePrefix 是一次性执行容器的名字前缀，便于超时后按名字强制清理。
	dockerExecNamePrefix = "rsi-exec-"
)

// DockerExecutor 在一次性容器中执行命令（`docker run --rm`）。
//
// 设计取舍：每次命令都新起一个容器，而不是维护长生命周期容器。
// 优点是不需要容器生命周期管理、状态不串味、异常退出天然清理；
// 代价是每次都有容器启动开销（百毫秒级，相对编译/压测时长可忽略）。
type DockerExecutor struct{}

// Kind 实现 Executor。
func (DockerExecutor) Kind() EnvKind { return EnvDocker }

// Exec 实现 Executor：在独立容器中执行 `sh -c <command>`，返回合并输出。
//
// 超时处理：context 到期后先终止宿主机上的 docker CLI 进程，再用
// `docker rm -f <name>` 强制删除容器，避免留下孤儿容器继续占用 CPU/内存。
func (DockerExecutor) Exec(ctx context.Context, req ExecRequest) (*ExecResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	env := req.Env
	if env == nil {
		env = &Environment{Kind: EnvDocker}
	}
	if k := effectiveKind(env); k != EnvDocker {
		return &ExecResult{}, fmt.Errorf("%w: DockerExecutor 无法处理 %q", ErrUnknownEnvKind, k)
	}
	if strings.TrimSpace(env.Image) == "" {
		return &ExecResult{}, fmt.Errorf("docker 环境缺少 image 字段，无法创建容器")
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = shellTimeout
	}

	// 执行前校验 -w 处的容器目录确实映射到本次执行的宿主 workDir（见 validateWorkDirMounted）。
	cwd := containerWorkDir(env)
	if err := validateWorkDirMounted(resolveMounts(env, req.WorkDir, cwd), req.WorkDir, cwd); err != nil {
		return &ExecResult{}, err
	}

	name := dockerExecNamePrefix + randomSuffix()
	args := dockerRunArgsWithNetwork(env, req.WorkDir, req.Command, req.EnvVars, name, req.NetworkOverride)

	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var buf bytes.Buffer
	cmd := exec.CommandContext(cctx, dockerBinary(), args...)
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	cmd.WaitDelay = 2 * time.Second

	start := time.Now()
	runErr := cmd.Run()
	res := &ExecResult{Output: buf.Bytes(), Duration: time.Since(start), ExitCode: -1}
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	}

	// 父 context 被取消（不是超时）：清理容器后返回取消原因。
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(ctxErr, context.DeadlineExceeded) {
		cleanupContainer(name)
		return res, ctxErr
	}
	// 超时：强制清理容器，防止孤儿进程继续占资源。
	if cctx.Err() == context.DeadlineExceeded {
		cleanupContainer(name)
		res.TimedOut = true
		return res, fmt.Errorf("命令执行超时（%s）: %s", timeout, strings.TrimSpace(req.Command))
	}

	if runErr != nil {
		// 失败诊断增强：宿主绝对路径在容器内必然不存在（典型表现是 `sh: xxx: not found`）。
		// 这里只追加提示行，**绝不做字符串替换**——路径完全可能作为数据出现在命令里，
		// 替换会把正常参数改坏。
		res.Output = appendHostPathHint(res.Output, req.WorkDir, req.Command)
		if errors.Is(runErr, exec.ErrNotFound) {
			return res, fmt.Errorf("%w: 找不到可执行文件 %q", ErrDockerUnavailable, dockerBinary())
		}
		lowered := strings.ToLower(buf.String())
		switch {
		case isDockerDaemonUnavailable(lowered):
			return res, fmt.Errorf("%w: %s", ErrDockerUnavailable, truncateOutput(buf.String(), 400))
		case isImageNotFound(lowered):
			return res, fmt.Errorf("%w（镜像: %s）: %s", ErrImageNotFound, env.Image, truncateOutput(buf.String(), 400))
		case res.ExitCode == 125:
			// 125 是 docker CLI 自身的失败码（参数错误、daemon 异常等），不是被测命令退出码。
			return res, fmt.Errorf("docker 执行失败: %s", truncateOutput(buf.String(), 400))
		}
		return res, &ExecExitError{Env: EnvDocker, ExitCode: res.ExitCode, Output: string(res.Output)}
	}
	return res, nil
}

// dockerRunArgs 构造 `docker run` 的完整参数（不含程序名）。
//
// 生成模板：
//
//	docker run --rm --name <name>
//	  -v <hostWorkDir>:<containerWorkDir>
//	  -w <containerWorkDir>
//	  --cpus <CPULimit> --memory <MemLimitMB>m
//	  --network <Network>
//	  -e KEY=VALUE ...
//	  <Image>
//	  sh -c "<Command>"
//
// 中段（挂载 / 工作目录 / 资源限制 / 网络 / 环境变量）由 dockerMountArgs、
// dockerLimitArgs、dockerEnvArgs 三个公共前缀函数拼装；长驻 serve 容器
// （dockerServeArgs，见 container.go）复用同一套函数，避免两处拼装再次漂移。
func dockerRunArgs(env *Environment, hostWorkDir, command string, extraEnv []string, name string) []string {
	return dockerRunArgsWithNetwork(env, hostWorkDir, command, extraEnv, name, "")
}

// dockerRunArgsWithNetwork 是 dockerRunArgs 的完整版：额外接受网络覆盖值。
//
// 为什么另开一个函数而不是改签名：dockerRunArgs 被大量单测直接调用（断言参数逐字节稳定），
// 改签名会让那些用例为了一个「默认不生效」的字段被迫改动，掩盖真正的行为差异。
//
// 网络覆盖只影响 `--network` 的取值，挂载 / 工作目录 / 资源限制 / 环境变量全部不变。
func dockerRunArgsWithNetwork(env *Environment, hostWorkDir, command string, extraEnv []string, name, networkOverride string) []string {
	cwd := containerWorkDir(env)
	args := []string{"run", "--rm"}
	if name != "" {
		args = append(args, "--name", name)
	}
	args = append(args, dockerMountArgs(resolveMounts(env, hostWorkDir, cwd))...)
	args = append(args, "-w", cwd)
	args = append(args, dockerLimitArgsWithNetwork(env, networkOverride)...)
	args = append(args, dockerEnvArgs(env, extraEnv)...)
	args = append(args, strings.TrimSpace(env.Image), "sh", "-c", command)
	return args
}

// dockerMountArgs 渲染挂载参数（`-v <host>:<container>[:ro]`，按给定顺序）。
//
// 一次性执行与长驻 serve 共用同一套渲染：挂载语义只有一套，差别只在
// 「隐式 work_dir 挂载是否只读」——那由上游的 resolveMounts / resolveServeMounts 决定。
func dockerMountArgs(mounts []EnvMount) []string {
	args := make([]string, 0, len(mounts)*2)
	for _, m := range mounts {
		args = append(args, "-v", mountSpec(m))
	}
	return args
}

// dockerLimitArgs 渲染资源与网络参数（--cpus / --memory / --network）。
//
// 0 值表示「不限制」，此时不产生对应参数（与历史行为逐字节一致）。
func dockerLimitArgs(env *Environment) []string {
	return dockerLimitArgsWithNetwork(env, "")
}

// dockerLimitArgsWithNetwork 在 dockerLimitArgs 基础上用 networkOverride 覆盖网络模式。
//
// networkOverride 为空时行为与 dockerLimitArgs 逐字节一致（既有用例零回归）。
// 覆盖是「替换」而不是「追加」：docker 只有最后一个 `--network` 生效，
// 追加两条会让参数表出现互相矛盾的声明，排障时极易误读。
func dockerLimitArgsWithNetwork(env *Environment, networkOverride string) []string {
	args := make([]string, 0, 6)
	if env != nil {
		if env.CPULimit > 0 {
			args = append(args, "--cpus", trimFloat(env.CPULimit))
		}
		if env.MemLimitMB > 0 {
			args = append(args, "--memory", fmt.Sprintf("%dm", env.MemLimitMB))
		}
	}
	args = append(args, "--network", networkOfWithOverride(env, networkOverride))
	return args
}

// dockerEnvArgs 渲染环境变量参数：先环境定义的 `-e K=V`（按键字典序，保证参数稳定），
// 再追加调用方给出的 `-e K=V`（跳过空白项）。
func dockerEnvArgs(env *Environment, extraEnv []string) []string {
	var defined map[string]string
	if env != nil {
		defined = env.Env
	}
	args := make([]string, 0, len(defined)*2+len(extraEnv)*2)
	for _, k := range sortedEnvKeys(defined) {
		args = append(args, "-e", k+"="+defined[k])
	}
	for _, kv := range extraEnv {
		if strings.TrimSpace(kv) != "" {
			args = append(args, "-e", kv)
		}
	}
	return args
}

// containerWorkDir 返回容器内工作目录（保证是绝对路径）。
func containerWorkDir(env *Environment) string {
	wd := ""
	if env != nil {
		wd = strings.TrimSpace(env.WorkDir)
	}
	if wd == "" {
		return defaultContainerWorkDir
	}
	if !path.IsAbs(wd) {
		return path.Join("/", wd)
	}
	return path.Clean(wd)
}

// networkOf 返回容器网络模式，缺省为 bridge（需要访问宿主上的被测服务时用 host）。
func networkOf(env *Environment) string {
	if env != nil {
		if n := strings.TrimSpace(env.Network); n != "" {
			return n
		}
	}
	return "bridge"
}

// networkOfWithOverride 在前者基础上优先使用 override（空则回落 Env.Network / bridge）。
func networkOfWithOverride(env *Environment, override string) string {
	if n := strings.TrimSpace(override); n != "" {
		return n
	}
	return networkOf(env)
}

// validateWorkDirMounted 保证 -w 处的容器目录内容 == 宿主 workDir 的内容。
//
// 为什么需要它：resolveMounts 只在「容器工作目录尚未被用户显式 Mounts 覆盖」时才隐式挂载
// 宿主 work_dir。若用户显式写了一条 Mounts 指向同一个 containerPath（但 host_path 是别的目录），
// 隐式挂载会被抑制，`-w` 就静默指向了别人的目录——命令会在错误的文件上跑，且报错信息毫无线索。
// 这里把这种配置冲突提前变成一条可操作的错误。
//
// 判定规则：
//   - 未声明宿主 workDir → 无冲突（此时压根没有 -v，-w 指向镜像自带目录）；
//   - 没有任何挂载落在 cwd 上 → 无冲突（隐式挂载会补上）；
//   - 落在 cwd 上的挂载其 host_path 就是宿主 workDir（允许符号链接别名）→ 无冲突；
//   - 否则 → 冲突。
func validateWorkDirMounted(mounts []EnvMount, hostWorkDir, cwd string) error {
	wd := strings.TrimSpace(hostWorkDir)
	if wd == "" {
		return nil
	}
	target := path.Clean(strings.TrimSpace(cwd))
	if target == "." || target == "" {
		return nil
	}
	for _, m := range mounts {
		cp := strings.TrimSpace(m.ContainerPath)
		if cp == "" {
			continue
		}
		if !path.IsAbs(cp) {
			cp = path.Join("/", cp)
		}
		if path.Clean(cp) != target {
			continue
		}
		hp := strings.TrimSpace(m.HostPath)
		if hp != "" && sameHostPath(hp, wd) {
			// 这条挂载确实把宿主 workDir 送到了 -w 处，符合契约。
			return nil
		}
		return fmt.Errorf(
			"环境的 Mounts 把容器目录 %s 映射到了 %s，与本次执行的宿主工作目录 %s 不一致；-w 必须指向宿主 workDir 的挂载点，请删除该 mount 或修正其 host_path",
			target, hp, wd)
	}
	return nil
}

// appendHostPathHint 在命令失败且命令里含宿主绝对工作目录时，往输出尾部追加一行提示。
//
// 只提示、不改写：真正的修法在 Adapter 侧（用相对 work_dir 的路径），执行层无权替它猜。
func appendHostPathHint(output []byte, hostWorkDir, command string) []byte {
	wd := strings.TrimSpace(hostWorkDir)
	if wd == "" || strings.TrimSpace(command) == "" {
		return output
	}
	abs := wd
	if resolved, err := filepath.Abs(wd); err == nil {
		abs = resolved
	}
	// 命令里可能写的是原始 workDir 或绝对化后的形式（含 macOS 符号链接别名），逐一比对。
	candidates := []string{abs}
	if abs != wd {
		candidates = append(candidates, wd)
	}
	if slashed := filepath.ToSlash(abs); slashed != abs {
		candidates = append(candidates, slashed)
	}
	hit := ""
	for _, c := range candidates {
		if strings.Contains(command, c) {
			hit = c
			break
		}
	}
	if hit == "" {
		return output
	}
	hint := fmt.Sprintf("[rsi] 提示：命令包含宿主绝对路径 %s，容器内不存在该路径；受测程序/入口文件应使用相对 work_dir 的路径（构建契约命令同理）\n", hit)
	out := make([]byte, 0, len(output)+len(hint)+1)
	out = append(out, output...)
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	out = append(out, hint...)
	return out
}

// resolveMounts 计算最终挂载列表：
//  1. 用户显式声明的 Mounts（宿主相对路径转为绝对路径）；
//  2. 若未对容器工作目录声明挂载，则把宿主机 workDir 挂到容器工作目录（可写，编译产物需落地）。
func resolveMounts(env *Environment, hostWorkDir, containerWorkDir string) []EnvMount {
	mounts := make([]EnvMount, 0, 2)
	covered := make(map[string]bool)
	if env != nil {
		for _, m := range env.Mounts {
			hp := strings.TrimSpace(m.HostPath)
			cp := strings.TrimSpace(m.ContainerPath)
			if hp == "" || cp == "" {
				continue
			}
			if abs, err := filepath.Abs(hp); err == nil {
				hp = abs
			}
			if !path.IsAbs(cp) {
				cp = path.Join("/", cp)
			}
			mounts = append(mounts, EnvMount{HostPath: hp, ContainerPath: path.Clean(cp), ReadOnly: m.ReadOnly})
			covered[path.Clean(cp)] = true
		}
	}
	if wd := strings.TrimSpace(hostWorkDir); wd != "" && !covered[containerWorkDir] {
		if abs, err := filepath.Abs(wd); err == nil {
			wd = abs
		}
		mounts = append(mounts, EnvMount{HostPath: wd, ContainerPath: containerWorkDir})
	}
	return mounts
}

// mountSpec 把 EnvMount 渲染为 docker -v 的取值。
func mountSpec(m EnvMount) string {
	spec := m.HostPath + ":" + m.ContainerPath
	if m.ReadOnly {
		spec += ":ro"
	}
	return spec
}

// trimFloat 去掉浮点数多余的小数位（4.0 → "4"，1.5 → "1.5"）。
func trimFloat(f float64) string {
	s := fmt.Sprintf("%.2f", f)
	s = strings.TrimRight(s, "0")
	s = strings.TrimSuffix(s, ".")
	return s
}

// randomSuffix 返回 8 字节随机十六进制串，用于构造一次性容器名。
func randomSuffix() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		// 随机源不可用时退化为纳秒时间戳，名字唯一性只用于清理，足够。
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// cleanupContainer 尽力清理一个一次性容器（`docker rm -f` 会同时 kill 运行中的容器）。
//
// 使用独立的短超时 context：执行 context 此时通常已经过期，不能复用来做清理。
func cleanupContainer(name string) {
	if strings.TrimSpace(name) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dockerCleanupTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, dockerBinary(), "rm", "-f", name)
	// --rm 已经清理过的容器会返回非零，这里不关心：清理是尽力而为。
	_, _ = cmd.CombinedOutput()
}

// dockerBinary 返回 docker CLI 的可执行文件名，可用环境变量 RSI_DOCKER_BIN 覆盖（便于测试注入假实现）。
func dockerBinary() string {
	if bin := strings.TrimSpace(os.Getenv("RSI_DOCKER_BIN")); bin != "" {
		return bin
	}
	return "docker"
}

// isDockerDaemonUnavailable 判断输出是否表示 docker daemon 不可用。
func isDockerDaemonUnavailable(loweredOutput string) bool {
	patterns := []string{
		"cannot connect to the docker daemon",
		"is the docker daemon running",
		"docker daemon is not running",
		"error during connect",
		"permission denied while trying to connect to the docker daemon socket",
	}
	for _, p := range patterns {
		if strings.Contains(loweredOutput, p) {
			return true
		}
	}
	return false
}

// isImageNotFound 判断输出是否表示镜像不存在/无法拉取。
func isImageNotFound(loweredOutput string) bool {
	patterns := []string{
		"no such image",
		"unable to find image",
		"manifest unknown",
		"repository does not exist",
		"pull access denied",
		"not found: manifest",
	}
	for _, p := range patterns {
		if strings.Contains(loweredOutput, p) {
			return true
		}
	}
	return false
}

// CheckEnvironment 校验环境是否就绪（创建任务前调用，避免跑到一半才发现环境没准备好）。
//
//   - nil / local：无需准备，直接返回 nil；
//   - docker：检查 docker daemon 可用 + 镜像已存在（缺失时提示 docker pull）；
//   - remote：返回未支持错误。
func CheckEnvironment(ctx context.Context, env *Environment) error {
	if ctx == nil {
		ctx = context.Background()
	}
	switch effectiveKind(env) {
	case EnvLocal:
		return nil
	case EnvRemote:
		return ErrRemoteUnsupported
	case EnvDocker:
		// 继续下面的 docker 检查。
	default:
		return fmt.Errorf("%w: %q", ErrUnknownEnvKind, env.Kind)
	}
	if env == nil || strings.TrimSpace(env.Image) == "" {
		return fmt.Errorf("docker 环境缺少 image 字段")
	}
	image := strings.TrimSpace(env.Image)

	if probeOut, err := runDocker(ctx, dockerProbeTimeout, "version", "--format", "{{.Server.Version}}"); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return fmt.Errorf("%w: 找不到可执行文件 %q", ErrDockerUnavailable, dockerBinary())
		}
		return fmt.Errorf("%w: %s", ErrDockerUnavailable, firstNonEmpty(truncateOutput(probeOut, 400), err.Error()))
	}

	out, err := runDocker(ctx, dockerInspectTimeout, "image", "inspect", image, "--format", "{{.Id}}")
	if err != nil {
		lowered := strings.ToLower(out)
		if isDockerDaemonUnavailable(lowered) {
			return fmt.Errorf("%w: %s", ErrDockerUnavailable, truncateOutput(out, 400))
		}
		if isImageNotFound(lowered) {
			return fmt.Errorf("%w（镜像: %s），请先执行 `%s pull %s`", ErrImageNotFound, image, dockerBinary(), image)
		}
		return fmt.Errorf("检查镜像 %q 失败: %s", image, firstNonEmpty(truncateOutput(out, 400), err.Error()))
	}
	return nil
}

// firstNonEmpty 返回第一个非空字符串（用于错误信息兜底）。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// runDocker 执行一条 docker CLI 子命令（带超时），返回合并输出。
func runDocker(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, dockerBinary(), args...)
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if cctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("docker %s 超时（%s）", strings.Join(args, " "), timeout)
	}
	return string(out), err
}

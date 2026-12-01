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

	name := dockerExecNamePrefix + randomSuffix()
	args := dockerRunArgs(env, req.WorkDir, req.Command, req.EnvVars, name)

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
		return res, &ExecExitError{Env: EnvDocker, ExitCode: res.ExitCode, Output: buf.String()}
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
func dockerRunArgs(env *Environment, hostWorkDir, command string, extraEnv []string, name string) []string {
	cwd := containerWorkDir(env)
	args := []string{"run", "--rm"}
	if name != "" {
		args = append(args, "--name", name)
	}
	for _, m := range resolveMounts(env, hostWorkDir, cwd) {
		args = append(args, "-v", mountSpec(m))
	}
	args = append(args, "-w", cwd)

	if env.CPULimit > 0 {
		args = append(args, "--cpus", trimFloat(env.CPULimit))
	}
	if env.MemLimitMB > 0 {
		args = append(args, "--memory", fmt.Sprintf("%dm", env.MemLimitMB))
	}
	args = append(args, "--network", networkOf(env))

	for _, k := range sortedEnvKeys(env.Env) {
		args = append(args, "-e", k+"="+env.Env[k])
	}
	for _, kv := range extraEnv {
		if strings.TrimSpace(kv) != "" {
			args = append(args, "-e", kv)
		}
	}

	args = append(args, strings.TrimSpace(env.Image), "sh", "-c", command)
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

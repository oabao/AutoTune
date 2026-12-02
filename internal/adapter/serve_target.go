package adapter

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// 本文件是「serve 目标」的统一启动器：四个语言适配器的 Start/Stop/HealthCheck
// 全部委托到这里，从而把「进程 / 容器的生命周期」收敛到一处。
//
// 为什么必须收敛：容器 serve 有端口发布、就绪门禁、标签化 GC、超时清理等一堆
// 容易各错一次的细节（真机实测踩过 127.0.0.1 vs 0.0.0.0、忘了 --init、
// 加了 --rm 拿不到日志）。四个适配器各写一份副本 = 同样的错误各犯一次。
//
// # 两个分支的语义差别
//
//   - local：`exec.Command` 直启（不经 `sh -c`）+ 独立进程组，与现有适配器逐字节一致；
//     同时修 D-2：启动后立刻 `go cmd.Wait()` 回收子进程，避免僵尸被 Signal(0) 误判为存活。
//   - docker：容器内 `sh -c <ContainerCommand>`，命令里**绝不出现宿主绝对路径**，
//     容器内监听 0.0.0.0，宿主只发布到 127.0.0.1 的动态端口。

// ServeRequest 一次 serve 启动请求（适配器填充 → 统一启动器执行）。
type ServeRequest struct {
	// Key 是多实例句柄键：programID|abs(workDir)。适配器用它做「同 key 二次 Start 拒绝」。
	Key string
	// ProgramID 是程序 ID（进容器名与标签）。
	ProgramID string
	// TaskID 是任务 ID（可为空；进标签，供按任务回收）。
	TaskID string
	// Env 是运行环境；nil / local → 宿主进程，docker → serve 容器，remote → 拒绝。
	Env *Environment
	// HostWorkDir 是挂载源（= ContractWorkDir 的绝对形式）。
	HostWorkDir string

	// —— local 分支（保持现有零回归：exec.Command 直启，不经 sh -c）——
	// Bin 是可执行文件（宿主路径或 PATH 中的裸名）。
	Bin string
	// Args 是命令行参数。
	Args []string
	// Dir 是工作目录。
	Dir string
	// EnvList 是完整环境变量列表（nil 表示继承当前进程）。
	EnvList []string

	// —— docker 分支（容器内 sh -c，路径必须是相对 -w 的容器内表达）——
	// ContainerCommand 是容器内执行的命令，由适配器用 EnvPath / MustEnvPath 产出。
	ContainerCommand string

	// Endpoint 是可选端口声明（nil = 无端口，用日志心跳探活）。
	Endpoint *ServeEndpoint
	// ReadyTimeout 是就绪门禁超时（0 → RSI_SERVE_READY_TIMEOUT 或默认 30s）。
	ReadyTimeout time.Duration
	// ExtraMounts 是额外挂载（如 php-fpm 的 pool 配置文件，通常 ReadOnly）。
	ExtraMounts []EnvMount
}

// ServeHandle 一个已启动的 serve 目标句柄（local 进程或 docker 容器）。
//
// 句柄的持有与释放由适配器负责（典型是 `serves map[string]*ServeHandle` + `a.mu`）；
// 本结构只在内部做并发保护（exited 原子标记 + waitDone 通道）。
type ServeHandle struct {
	// Kind 是该句柄的环境类型（EnvLocal / EnvDocker）。
	Kind EnvKind
	// Key 是请求里的多实例键。
	Key string

	// —— local ——
	// Proc 是宿主进程（local 分支）。
	Proc *exec.Cmd
	// PID 是宿主进程号（docker 分支恒为 0：容器无常驻宿主 PID）。
	PID int

	// —— docker ——
	// Container 是容器句柄（docker 分支）。
	Container *ContainerHandle

	// Endpoint 是该 serve 声明的端口入口（可能为 nil）。
	Endpoint *ServeEndpoint

	// exited 在进程被 wait 回收后置位（修 D-2：僵尸进程对 Signal(0) 返回 nil，会误报 HEALTHY）。
	exited atomic.Bool
	// waitDone 在 wait goroutine 返回后关闭（StopServe 用它等优雅退出）。
	waitDone chan struct{}
	// env 保留运行环境，供失败提示取内存上限（OOM 文案需要 mem_limit_mb）。
	env *Environment
}

// StartServe 启动 serve 目标（local 进程 / docker 容器），完成就绪门禁后返回句柄。
func StartServe(ctx context.Context, req ServeRequest) (*ServeHandle, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	switch effectiveKind(req.Env) {
	case EnvDocker:
		return startServeContainer(ctx, req)
	case EnvLocal:
		return startServeLocal(ctx, req)
	case EnvRemote:
		return nil, fmt.Errorf("%w: serve 不支持 remote 环境", ErrRemoteUnsupported)
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownEnvKind, req.Env.Kind)
	}
}

// startServeLocal 在宿主启动常驻进程（与现有适配器的 startProcess 逐字节一致）。
//
// D-2 修复：启动成功后立刻起一个 goroutine 做 `cmd.Wait()`。既回收僵尸进程，
// 又让 CheckServeHealth 能靠 exited 原子标记识别「已退出」，而不是被
// Signal(0)（对僵尸返回 nil）骗成 HEALTHY。
func startServeLocal(_ context.Context, req ServeRequest) (*ServeHandle, error) {
	// local 分支不使用 ctx：进程生命周期由 Stop / wait goroutine 管理（与现有适配器一致）。
	bin := strings.TrimSpace(req.Bin)
	if bin == "" {
		return nil, errors.New("local serve 缺少可执行文件（Bin 不能为空）")
	}
	cmd := exec.Command(bin, req.Args...)
	if dir := strings.TrimSpace(req.Dir); dir != "" {
		cmd.Dir = dir
	}
	if req.EnvList != nil {
		cmd.Env = req.EnvList
	}
	// WaitDelay 确保孙进程仍持有输出管道时 Wait 不会永久阻塞（与 internal/sandbox 一致）。
	cmd.WaitDelay = 500 * time.Millisecond
	// 独立进程组：Stop 时可整组清理，避免被测程序派生的子进程残留。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动失败: %w", err)
	}
	h := &ServeHandle{
		Kind:     EnvLocal,
		Key:      req.Key,
		Proc:     cmd,
		PID:      cmd.Process.Pid,
		Endpoint: req.Endpoint,
		waitDone: make(chan struct{}),
		env:      req.Env,
	}
	go func() {
		_ = cmd.Wait()
		h.exited.Store(true)
		close(h.waitDone)
	}()
	return h, nil
}

// startServeContainer 在 serve 容器里启动目标程序，并完成就绪门禁。
func startServeContainer(ctx context.Context, req ServeRequest) (*ServeHandle, error) {
	rt, err := ContainerRuntimeFor(EnvDocker)
	if err != nil {
		return nil, err
	}
	spec := ServeContainerSpec{
		Env:          req.Env,
		HostWorkDir:  req.HostWorkDir,
		Command:      req.ContainerCommand,
		ExtraMounts:  req.ExtraMounts,
		Labels:       ServeLabels(req.ProgramID, req.TaskID, req.HostWorkDir),
		UseInit:      true,
		readyTimeout: req.ReadyTimeout,
	}
	if req.Endpoint != nil && req.Endpoint.ContainerPort > 0 {
		spec.PublishPort = req.Endpoint.ContainerPort
		spec.probePath = req.Endpoint.Path
	}
	container, serr := rt.StartServe(ctx, spec)
	if serr != nil {
		return nil, serr
	}
	return &ServeHandle{
		Kind:      EnvDocker,
		Key:       req.Key,
		Container: container,
		// 容器模式没有常驻宿主 PID：Result.ProcessID 必须为 0。
		PID:      0,
		Endpoint: req.Endpoint,
		env:      req.Env,
	}, nil
}

// StopServe 停止并清理 serve 目标（幂等；句柄置空由调用方的 map 负责）。
func StopServe(ctx context.Context, h *ServeHandle, grace time.Duration) error {
	if h == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if h.Kind == EnvDocker {
		if h.Container == nil {
			return nil
		}
		rt, err := ContainerRuntimeFor(EnvDocker)
		if err != nil {
			return err
		}
		return rt.StopServe(ctx, h.Container, grace)
	}
	return stopServeLocal(h, grace)
}

// stopServeLocal 先礼后兵终止 local 进程组：SIGTERM → 宽限期 → SIGKILL。
//
// 幂等：进程已退出（含已被 wait goroutine 回收）时直接返回 nil。
func stopServeLocal(h *ServeHandle, grace time.Duration) error {
	if h == nil || h.Proc == nil || h.Proc.Process == nil {
		return nil
	}
	if grace <= 0 {
		grace = serveStopGraceDefault
	}
	pid := h.Proc.Process.Pid
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
		// 进程组不存在时退回单进程信号；仍失败说明进程已退出。
		_ = h.Proc.Process.Signal(syscall.SIGTERM)
	}
	if h.waitExited(grace) {
		return nil
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		_ = h.Proc.Process.Kill()
	}
	// 宽限期后仍不退出属于异常，但清理是尽力而为：返回 nil，调用方置空句柄即可。
	h.waitExited(2 * time.Second)
	return nil
}

// waitExited 等待进程退出（最多 d），返回是否已退出。
func (h *ServeHandle) waitExited(d time.Duration) bool {
	if h == nil {
		return true
	}
	if h.exited.Load() {
		return true
	}
	if h.waitDone == nil {
		return false
	}
	if d <= 0 {
		d = time.Millisecond
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-h.waitDone:
		return true
	case <-timer.C:
		return h.exited.Load()
	}
}

// CheckServeHealth 返回 (HealthHealthy|HealthUnhealthy|HealthUnknown, detail)。
//
// docker：L1 inspect 运行态；运行中再走 L2（HTTP）或 L3（日志心跳）。
// local ：先看 exited 原子标记（D-2），再看 Signal(0)。
func CheckServeHealth(ctx context.Context, h *ServeHandle) (string, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	if h == nil {
		return HealthUnknown, "serve 句柄为空"
	}
	if h.Kind == EnvDocker {
		return checkServeContainerHealth(ctx, h)
	}
	if h.Proc == nil || h.Proc.Process == nil {
		return HealthUnknown, "serve 进程尚未启动"
	}
	// D-2：先看 wait 回收标记。僵尸进程对 Signal(0) 返回 nil，只看信号会误报 HEALTHY。
	if h.exited.Load() {
		return HealthUnhealthy, "进程已退出（已被 wait 回收）"
	}
	if err := h.Proc.Process.Signal(syscall.Signal(0)); err != nil {
		return HealthUnhealthy, "进程已退出: " + err.Error()
	}
	return HealthHealthy, "local 进程存活"
}

// checkServeContainerHealth 是 docker 分支的三级探活。
func checkServeContainerHealth(ctx context.Context, h *ServeHandle) (string, string) {
	if h.Container == nil {
		return HealthUnknown, "docker 句柄缺少容器信息"
	}
	rt, err := ContainerRuntimeFor(EnvDocker)
	if err != nil {
		return HealthUnknown, err.Error()
	}
	state, insErr := rt.InspectServe(ctx, h.Container)
	if insErr != nil {
		if errors.Is(insErr, ErrContainerGone) {
			return HealthUnhealthy, "容器已不存在（可能已被回收或手工删除）：" + h.Container.Name
		}
		return HealthUnknown, insErr.Error()
	}
	if !state.Running {
		logs, _ := rt.ServeLogs(ctx, h.Container, serveLogTail, 0)
		hint := ServeFailureHint(state, logs, h.env)
		detail := fmt.Sprintf("容器已退出（exit=%d）", state.ExitCode)
		if hint != "" {
			detail += "：" + hint
		}
		return HealthUnhealthy, detail
	}
	probe := probeServeReady(ctx, rt, h.Container, h.Endpoint)
	if probe.Ready {
		return HealthHealthy, probe.Detail
	}
	return HealthUnhealthy, probe.Detail
}

// ServeResultData 组装 Start / HealthCheck 的 Result.Data（统一字段名，前端与排障可依赖）。
//
// 返回键：container_name / container_id / host_port / endpoint / container_port /
// serve_mode / mount_readonly / health_detail。local 分支这些值恒为空 / 0，
// 调用方不必区分分支即可安全取值。
func ServeResultData(h *ServeHandle) map[string]interface{} {
	data := map[string]interface{}{
		"container_name": "",
		"container_id":   "",
		"host_port":      0,
		"endpoint":       "",
		"container_port": 0,
		"serve_mode":     "none",
		"mount_readonly": false,
		"health_detail":  "",
	}
	if h == nil {
		return data
	}
	if h.Kind == EnvDocker {
		data["serve_mode"] = "docker"
	} else {
		data["serve_mode"] = "local"
	}
	if h.Endpoint != nil && h.Endpoint.ContainerPort > 0 {
		data["container_port"] = h.Endpoint.ContainerPort
	}
	if h.Container != nil {
		data["container_name"] = h.Container.Name
		data["container_id"] = h.Container.ID
		data["host_port"] = h.Container.HostPort
		data["endpoint"] = h.Container.Endpoint
		data["mount_readonly"] = h.Container.ReadOnly
	}
	return data
}

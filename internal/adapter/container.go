package adapter

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// 本文件是 Docker 环境层的「长驻 serve 容器」执行层。
//
// 与 executor_docker.go 的分工：
//   - executor_docker.go：`docker run --rm sh -c <cmd>`，语义是「跑一条命令拿输出」；
//   - 本文件：`docker run -d`，语义是「持有一个长期存在的资源 + 宿主端口 + 生命周期」。
//
// 两者共用同一套参数拼装函数（dockerMountArgs / dockerLimitArgs / dockerEnvArgs，
// 见 executor_docker.go）与同一套路径契约（EnvPath / containerWorkDir /
// validateWorkDirMounted），差别只在「一次性 vs 长驻」本身。
//
// # 真机实测得到的硬约束（不可改）
//
//  1. 容器内监听必须 0.0.0.0：绑 127.0.0.1 时 `docker port` 仍会「发布成功」，
//     但宿主经 -p 访问得到的是 `curl exit 52 empty reply`（极易被误判成程序崩溃）。
//     统一由 containerListenAddr 产出。
//  2. 宿主发布一律 `-p 127.0.0.1::<cport>`（宿主端口由 docker 动态分配 + `docker port` 查询），
//     绝不允许 `-p 0.0.0.0::` / 裸 `-p <cport>` / `--network host`。
//  3. 不加 `--rm`：否则容器一退出就被删除，失败诊断拿不到 `docker logs`
//     （而「1 秒内 Exited(0)」正是最常见的 serve 缺陷表现）。
//     清理只有三条路径：ctx watcher / StopServe / ReapServe。
//  4. 加 `--init`：让 PID1 是 docker-init，`sh -c` 下的 node/php/dotnet 才能收到
//     并转发 SIGTERM，`docker stop` 才有机会优雅退出。

const (
	// dockerServeNamePrefix 是长驻 serve 容器的名字前缀（与一次性 rsi-exec-* 区分）。
	dockerServeNamePrefix = "rsi-serve-"
	// dockerServeRoleLabelValue 是 serve 容器的角色标签值。
	dockerServeRoleLabelValue = "serve"
	// dockerServeManagedLabelValue 是 GC 过滤器的主键值。
	dockerServeManagedLabelValue = "rsi"
	// serveSlugMaxLen 是容器名里程序 slug 的最大长度（容器名过长不利于排障阅读）。
	serveSlugMaxLen = 24
)

// serve 容器标签键（全部小写点号，docker label 规范）。
const (
	// ServeLabelManaged 标记「由 RSI 管理」，是孤儿 GC 的过滤器主键。
	ServeLabelManaged = "rsi.managed"
	// ServeLabelRole 标记角色：serve（长驻）区别于一次性的 rsi-exec-*。
	ServeLabelRole = "rsi.role"
	// ServeLabelServeID 是平台侧 serve 句柄 ID（日志关联用）。
	ServeLabelServeID = "rsi.serve_id"
	// ServeLabelProgram 是程序 ID。
	ServeLabelProgram = "rsi.program"
	// ServeLabelTask 是任务 ID（可为空）。
	ServeLabelTask = "rsi.task"
	// ServeLabelWorkDirHash 是 abs(work_dir) 的 sha1 前 12 位（避免把宿主路径写进标签）。
	ServeLabelWorkDirHash = "rsi.workdir_hash"
	// ServeLabelOwner 是 `<hostname>/<pid>`，用于判断启动它的平台进程是否还活着。
	ServeLabelOwner = "rsi.owner"
	// ServeLabelCreatedAt 是容器创建时刻（unix 秒），用于 TTL 兜底回收。
	ServeLabelCreatedAt = "rsi.created_at"
)

// serve 容器的超时与探活参数（集中声明便于测试与文档引用）。
const (
	// dockerServeStopTimeout 是 `docker stop` 的超时（stop -t 5 之后仍可能卡住）。
	dockerServeStopTimeout = 7 * time.Second
	// dockerServeRmTimeout 是 `docker rm -f` 的超时（复用一次性执行的清理超时）。
	dockerServeRmTimeout = dockerCleanupTimeout
	// dockerServeRunTimeout 是 `docker run -d` 创建容器的超时（与镜像检查同量级）。
	dockerServeRunTimeout = dockerInspectTimeout
	// dockerServeExecTimeout 是 `docker exec` 的超时（读 cgroup 计数器只需毫秒级）。
	//
	// 独立于 inspect 的 30s：exec 卡住通常意味着容器内 PID 命名空间异常或容器已退出，
	// 等 30s 只会让采样窗口整体超时、连带把本来可用的窗口判成失败。
	dockerServeExecTimeout = 5 * time.Second

	// serveReadyTimeoutDefault 是 serve 就绪门禁的默认超时（可被 RSI_SERVE_READY_TIMEOUT 覆盖）。
	serveReadyTimeoutDefault = 30 * time.Second
	// serveReadyPollInterval 是就绪门禁的轮询间隔。
	serveReadyPollInterval = 500 * time.Millisecond
	// serveStopGraceDefault 是 `docker stop -t` 与 local 分支 SIGTERM 宽限期的默认值。
	serveStopGraceDefault = 5 * time.Second
	// serveReapDefaultTTL 是「无法探活 owner」时的孤儿回收兜底 TTL。
	//
	// 24h 而非 6h：一轮优化可持续 2 天，serve 容器活过 6h 完全正常；
	// TTL 只是「owner 在本机探不到（容器来自别的机器 / 没有 owner 标签）」时的兜底手段，
	// 本机能探活时一律以 owner pid 的死活为准（见 shouldReapServe）。
	serveReapDefaultTTL = 24 * time.Hour

	// serveLogTail 是常规探活（L3 心跳）抓取的日志行数。
	serveLogTail = 40
	// serveLogTailOnFailure 是就绪失败时抓取的日志行数。
	serveLogTailOnFailure = 100
	// serveLogLinesInError 是拼进错误信息的最大日志行数。
	serveLogLinesInError = 20
	// serveLogSince 是 L3 心跳的观察窗口（15s 内没有心跳即判不健康）。
	serveLogSince = 15 * time.Second
	// serveHTTPProbeTimeout 是 L2 HTTP 探活的单次超时。
	serveHTTPProbeTimeout = 2 * time.Second
)

// inspectStateFormat 是 L1（运行态）的 inspect 模板，输出 `true|0|false`。
const inspectStateFormat = "{{.State.Running}}|{{.State.ExitCode}}|{{.State.OOMKilled}}"

// inspectLabelsFormat 是标签读取模板，输出 `<owner>|<created_at>|<task>`。
const inspectLabelsFormat = `{{index .Config.Labels "` + ServeLabelOwner + `"}}|` +
	`{{index .Config.Labels "` + ServeLabelCreatedAt + `"}}|` +
	`{{index .Config.Labels "` + ServeLabelTask + `"}}`

// ContainerRuntime 相关的哨兵错误。
var (
	// ErrNoContainerRuntime 表示该环境类型不需要（也不支持）容器运行时。
	ErrNoContainerRuntime = errors.New("local 环境不需要容器运行时：serve 直接以宿主进程方式运行")
	// ErrContainerGone 表示 serve 容器已不存在（被回收、被手工删除或从未创建成功）。
	ErrContainerGone = errors.New("serve 容器已不存在（可能已被回收或删除）")
)

// ServeEndpoint 描述 serve 容器对宿主的访问入口（可选能力：无端口的 serve 返回 nil）。
type ServeEndpoint struct {
	// ContainerPort 是容器内监听端口（>0；0 表示该 serve 不监听端口，只能靠日志心跳探活）。
	ContainerPort int
	// Path 是探活路径，缺省 "/"。
	Path string
}

// ServeExposer 由「serve 时真的监听端口」的适配器实现（js / php 实现；rust / csharp 不实现）。
//
// 为什么用可选接口而不是 Environment 字段：Environment 是 DB / 前端共享 DTO
// （web/src/api/types.ts 的 ProgramEnvironment 连 mounts 都没映射），
// 给它加 serve 端口字段会被前端表单静默丢弃；端口本就是「语言 / demo 的约定」，
// 由适配器用代码声明最省事也最不容易漂移。
type ServeExposer interface {
	// ServeEndpoint 返回容器内监听端口与探活路径；无端口返回 nil。
	ServeEndpoint(ctx *Context) *ServeEndpoint
}

// ServeEndpointOf 取适配器的 serve 入口声明（未实现接口或返回 nil / 端口非法 → nil）。
func ServeEndpointOf(a Adapter, ctx *Context) *ServeEndpoint {
	if a == nil {
		return nil
	}
	exposer, ok := a.(ServeExposer)
	if !ok {
		return nil
	}
	ep := exposer.ServeEndpoint(ctx)
	if ep == nil || ep.ContainerPort <= 0 {
		return nil
	}
	out := *ep
	out.Path = normalizeServePath(out.Path)
	return &out
}

// normalizeServePath 把探活路径归一为「以 / 开头」的形式（空 → "/"）。
func normalizeServePath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "/"
	}
	if !strings.HasPrefix(trimmed, "/") {
		return "/" + trimmed
	}
	return trimmed
}

// containerListenAddr 返回「在被测程序所在环境内」应绑定的监听地址。
//
//   - local / nil：127.0.0.1:<port>（与现状逐字节一致，零回归）
//   - docker   ：0.0.0.0:<port>（★ 必须是 0.0.0.0：绑 127.0.0.1 时宿主经 -p 访问会得到
//     curl exit 52 empty reply —— 真机实测，见 docs/design/container-serve-design.md §1）
//   - remote   ：127.0.0.1:<port>（远端主机内进程，语义同 local）
//
// port <= 0 时返回空串（调用方应保证端口合法；空串便于上层判定「未声明端口」）。
func containerListenAddr(env *Environment, port int) string {
	if port <= 0 {
		return ""
	}
	host := "127.0.0.1"
	if effectiveKind(env) == EnvDocker {
		host = "0.0.0.0"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// ContainerListenAddr 是 containerListenAddr 的导出形式，供四个语言适配器
// （internal/adapter/jsadapter 等**另一个包**）复用同一条「容器内必须 0.0.0.0」的约定。
//
// 为什么两个名字都留：设计文档把内部实现命名为 containerListenAddr（包内使用），
// 而 T5-2 的 php 适配器需要用它拼 `php -S <addr>` —— 跨包调用必须导出。
// 两者语义完全一致，导出版只是薄封装，避免出现「两个包各写一份 host 判定」的漂移。
func ContainerListenAddr(env *Environment, port int) string {
	return containerListenAddr(env, port)
}

// NeedsServeContainer 报告该环境是否需要容器 serve（nil / local / remote → false）。
func NeedsServeContainer(env *Environment) bool {
	return effectiveKind(env) == EnvDocker
}

// ServeContainerSpec 一次 serve 容器的创建规格。
type ServeContainerSpec struct {
	// Env 必须 Kind=docker 且 Image 非空。
	Env *Environment
	// HostWorkDir 是宿主挂载源（空 = 不挂载 work_dir）。
	HostWorkDir string
	// Command 是容器内 `sh -c` 命令：只允许相对 -w 的路径（由 EnvPath / MustEnvPath 产出），
	// ★ 绝不允许出现宿主绝对路径。
	Command string
	// EnvVars 追加 `-e`（适配器侧通常已内联到 Command，视语言而定；local 的 os.Environ 不得传进来）。
	EnvVars []string
	// ExtraMounts 是额外挂载（如 php-fpm pool 配置文件），同样受「命令里不出现宿主路径」约束。
	ExtraMounts []EnvMount
	// PublishPort >0 时发布到宿主（只绑 127.0.0.1，宿主端口由 docker 动态分配）。
	PublishPort int
	// NetworkOverride 非空时覆盖 Env.Network（serve 评测时注入任务专属网络）。
	//
	// 为什么单独开一个字段而不是让调用方改 Env.Network：网络名由平台在运行时生成
	// （rsi-eval-<taskID>），用户无法预先填写；直接改 Env 会污染用户配置对象，
	// 而同一个 Env 指针可能被并发复用（构建 / 运行 / 压测共用一份 DTO）。
	//
	// ★ 仍受 validateServeContainerSpec 的 host / container: 禁令约束，
	//   且**不影响**端口发布：`-p 127.0.0.1::<cport>` 恒存在（不变量 C10-1）。
	NetworkOverride string
	// Labels 是 §2.1 的标签集合（由 ServeLabels 生成）。
	Labels map[string]string
	// UseInit 控制是否加 `--init`。
	//
	// ★ 零值 false 表示「不加 --init」；真机需要 --init 才能让 PID1 转发 SIGTERM
	//   （否则 `docker stop` 只好等 5s 后 SIGKILL，被测程序丢失优雅退出）。
	//   生产路径请一律走 StartServe(ServeRequest)（内部恒置 true）；
	//   自行构造本结构体时必须显式写 UseInit: true。
	UseInit bool

	// name 由 StartServe 填充，保证 `--name` 与返回的句柄一致（避免随机名生成两次）。
	// 为空时 dockerServeArgs 现场生成一个（仅便于单测与调试）。
	name string
	// readyTimeout 是就绪门禁超时（0 表示走 RSI_SERVE_READY_TIMEOUT 或默认 30s）。
	readyTimeout time.Duration
	// probePath 是 L2 探活路径（PublishPort>0 时生效，缺省 "/"）。
	probePath string
}

// ContainerHandle 一个已启动的 serve 容器句柄。
type ContainerHandle struct {
	// Name 是容器名（rsi-serve-<slug>-<rand8>）。
	Name string
	// ID 是 `docker run -d` 输出的容器 ID。
	ID string
	// HostPort 是已发布的宿主端口（PublishPort==0 时恒 0）。
	HostPort int
	// Endpoint 是宿主访问入口 "127.0.0.1:<port>"（HostPort==0 时为空）。
	Endpoint string
	// ReadOnly 表示 work_dir 是否为只读挂载（用于失败提示）。
	ReadOnly bool
	// CreatedAt 是句柄创建时刻。
	CreatedAt time.Time

	// done 在容器被 StopServe 停止时关闭，用于让 ctx watcher 退出（避免 goroutine 泄漏）。
	done chan struct{}
	// stopOnce 保证 done 只关闭一次（watcher 与 StopServe 可能并发触发）。
	stopOnce sync.Once
}

// target 返回 docker CLI 的操作目标（优先容器名，其次 ID）。
func (h *ContainerHandle) target() string {
	if h == nil {
		return ""
	}
	if name := strings.TrimSpace(h.Name); name != "" {
		return name
	}
	return strings.TrimSpace(h.ID)
}

// signalDone 通知 ctx watcher 退出（幂等）。
func (h *ContainerHandle) signalDone() {
	if h == nil {
		return
	}
	h.stopOnce.Do(func() {
		if h.done != nil {
			close(h.done)
		}
	})
}

// ContainerState 是 `docker inspect` 的关键状态。
type ContainerState struct {
	// Running 容器是否在运行。
	Running bool
	// ExitCode 退出码（运行中恒 0）。
	ExitCode int
	// OOMKilled 是否因内存上限被 OOM kill。
	OOMKilled bool
}

// ReapOptions 孤儿回收选项。
type ReapOptions struct {
	// TaskID 非空时只回收该任务遗留的容器。
	TaskID string
	// TTL 默认 24h：仅当「无法探活 owner」时，created_at 超过 TTL 的容器才视为孤儿。
	TTL time.Duration
	// DryRun 只返回名单，不真正删除。
	DryRun bool
}

// ContainerRuntime 管理长期驻留的 serve 容器。
//
// 为什么与 Executor 分开：Executor.Exec 的语义是「跑一条命令拿输出」，而 serve 的语义是
// 「持有一个长期存在的资源 + 端口 + 生命周期」。塞进同一个接口会让 Exec 的每个实现都被迫
// 回答生命周期问题（LocalExecutor 根本不需要），也会破坏 Executor 现有的单一职责与测试。
type ContainerRuntime interface {
	// StartServe 创建并启动一个 serve 容器，完成就绪门禁后返回句柄。
	StartServe(ctx context.Context, spec ServeContainerSpec) (*ContainerHandle, error)
	// StopServe 停止并删除容器（幂等；容器不存在视为成功）。
	StopServe(ctx context.Context, h *ContainerHandle, grace time.Duration) error
	// InspectServe 查询容器运行态。
	InspectServe(ctx context.Context, h *ContainerHandle) (*ContainerState, error)
	// ServeLogs 读取容器日志尾部（tail<=0 表示取默认 100 行；since>0 时带 --since）。
	ServeLogs(ctx context.Context, h *ContainerHandle, tail int, since time.Duration) (string, error)
	// ExecInServe 在 serve 容器内执行一条命令并返回合并输出。
	//
	// 用途：读取 cgroup 计数器（cat /sys/fs/cgroup/cpu.stat）。不用 docker stats 的
	// 理由见 serve-eval-design.md Part B4 的真机证据（CPUPerc 两次调用差 50 个百分点）。
	// 实现约束：超时 5s；容器不存在返回 ErrContainerGone（与 InspectServe 一致）。
	ExecInServe(ctx context.Context, h *ContainerHandle, cmd []string) (string, error)
	// ReapServe 回收孤儿 serve 容器，返回被（将）删除的容器名。
	ReapServe(ctx context.Context, opts ReapOptions) ([]string, error)
}

// ContainerRuntimeFor 按环境类型返回实现。
//
//   - EnvDocker → DockerContainerRuntime
//   - local / "" → ErrNoContainerRuntime（local serve 走宿主进程，不需要容器）
//   - EnvRemote  → ErrRemoteUnsupported（与 ExecutorFor 语义一致）
func ContainerRuntimeFor(kind EnvKind) (ContainerRuntime, error) {
	switch kind {
	case "", EnvLocal:
		return nil, ErrNoContainerRuntime
	case EnvDocker:
		return DockerContainerRuntime{}, nil
	case EnvRemote:
		return nil, ErrRemoteUnsupported
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownEnvKind, kind)
	}
}

// DockerContainerRuntime 是 ContainerRuntime 的 docker 实现（无状态，可并发复用）。
type DockerContainerRuntime struct{}

// StartServe 实现 ContainerRuntime：`docker run -d` → 端口发现 → 就绪门禁。
//
// 三层防泄漏的 L1 就挂在这里：启动成功后立刻起一个 ctx watcher，
// 任务 ctx 取消（用户取消 / 超时）时立即停容器并删除（与 sandbox.go 的进程组 watcher 同构）。
func (DockerContainerRuntime) StartServe(ctx context.Context, spec ServeContainerSpec) (*ContainerHandle, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := validateServeContainerSpec(spec); err != nil {
		return nil, err
	}
	cwd := containerWorkDir(spec.Env)
	mounts := serveMountsFor(spec.Env, spec.HostWorkDir, cwd, spec.ExtraMounts)
	// 先校验 -w 处的挂载确实来自本次 work_dir，再起容器（否则命令会跑在别人的目录上）。
	if err := validateWorkDirMounted(mounts, spec.HostWorkDir, cwd); err != nil {
		return nil, err
	}

	spec.name = serveContainerName(programIDOf(spec.Labels))
	args := dockerServeArgs(spec, cwd)
	out, err := runDocker(ctx, dockerServeRunTimeout, args...)
	if err != nil {
		// 启动失败时尽力清理（run 可能在容器已创建后才失败）。
		cleanupContainer(spec.name)
		return nil, serveRunError(spec, out, err)
	}

	h := &ContainerHandle{
		Name:      spec.name,
		ID:        containerIDFrom(out),
		CreatedAt: time.Now(),
		ReadOnly:  serveMountReadOnly(mounts, cwd),
		done:      make(chan struct{}),
	}

	// L1：ctx 取消即停容器。必须用全新的 context（此时任务 ctx 已过期，
	// 拿它做 docker stop 会立刻超时，容器就泄漏了）。
	if ctx.Done() != nil {
		go func() {
			select {
			case <-ctx.Done():
				_ = DockerContainerRuntime{}.StopServe(context.Background(), h, serveStopGraceDefault)
			case <-h.done:
			}
		}()
	}

	if err := waitServeReady(ctx, spec.Env, specEndpointOf(spec), spec.readyTimeout, h); err != nil {
		return nil, err
	}
	return h, nil
}

// specEndpointOf 从规格里还原「探活入口」（PublishPort<=0 时返回 nil，走日志心跳）。
func specEndpointOf(spec ServeContainerSpec) *ServeEndpoint {
	if spec.PublishPort <= 0 {
		return nil
	}
	return &ServeEndpoint{ContainerPort: spec.PublishPort, Path: normalizeServePath(spec.probePath)}
}

// StopServe 实现 ContainerRuntime（幂等）。
//
// 语义：`docker stop -t <grace>` → `docker rm -f`。任一失败只告警、不阻塞返回；
// 容器不存在（no such container）视为成功——这正是「重复调用 Stop 必须幂等」的要求。
func (DockerContainerRuntime) StopServe(ctx context.Context, h *ContainerHandle, grace time.Duration) error {
	if h == nil {
		return nil
	}
	// 无论 stop 成败，都要让 ctx watcher 退出（否则 goroutine 会一直挂到 ctx 取消）。
	defer h.signalDone()
	if ctx == nil {
		ctx = context.Background()
	}
	target := h.target()
	if target == "" {
		return nil
	}
	if grace <= 0 {
		grace = serveStopGraceDefault
	}
	seconds := int(math.Ceil(grace.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	if stopOut, err := runDocker(ctx, dockerServeStopTimeout, "stop", "-t", strconv.Itoa(seconds), target); err != nil {
		// 不是「容器不存在」的失败也继续尝试 rm -f：清理是尽力而为。
		if !isNoSuchContainer(stopOut) {
			logServeWarn("docker stop %s 未成功: %s", target, firstNonEmpty(truncateOutput(stopOut, 200), err.Error()))
		}
	}
	if rmOut, err := runDocker(ctx, dockerServeRmTimeout, "rm", "-f", target); err != nil {
		if !isNoSuchContainer(rmOut) {
			logServeWarn("docker rm -f %s 未成功: %s", target, firstNonEmpty(truncateOutput(rmOut, 200), err.Error()))
		}
	}
	return nil
}

// InspectServe 实现 ContainerRuntime：`docker inspect -f '{{.State.Running}}|{{.State.ExitCode}}|{{.State.OOMKilled}}'`。
func (DockerContainerRuntime) InspectServe(ctx context.Context, h *ContainerHandle) (*ContainerState, error) {
	target := h.target()
	if target == "" {
		return nil, errors.New("容器句柄缺少 name / ID，无法检查状态")
	}
	out, err := runDocker(ctx, dockerInspectTimeout, "inspect", "-f", inspectStateFormat, target)
	if err != nil {
		if isNoSuchContainer(out) {
			return nil, fmt.Errorf("%w: %s", ErrContainerGone, target)
		}
		return nil, fmt.Errorf("检查 serve 容器 %s 状态失败: %s", target, firstNonEmpty(truncateOutput(out, 400), err.Error()))
	}
	state, perr := parseInspectState(out)
	if perr != nil {
		return nil, fmt.Errorf("解析 serve 容器 %s 状态失败: %w", target, perr)
	}
	return state, nil
}

// parseInspectState 解析 inspectStateFormat 的输出（`true|0|false`）。
func parseInspectState(out string) (*ContainerState, error) {
	line := firstLine(out)
	if line == "" {
		return nil, errors.New("docker inspect 无输出")
	}
	parts := strings.Split(line, "|")
	if len(parts) < 3 {
		return nil, fmt.Errorf("docker inspect 输出格式不符（期望 3 段，实际 %d 段）: %s", len(parts), line)
	}
	running, err := strconv.ParseBool(strings.TrimSpace(parts[0]))
	if err != nil {
		return nil, fmt.Errorf("解析 Running 失败: %w", err)
	}
	exitCode, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return nil, fmt.Errorf("解析 ExitCode 失败: %w", err)
	}
	oom, err := strconv.ParseBool(strings.TrimSpace(parts[2]))
	if err != nil {
		return nil, fmt.Errorf("解析 OOMKilled 失败: %w", err)
	}
	return &ContainerState{Running: running, ExitCode: exitCode, OOMKilled: oom}, nil
}

// ServeLogs 实现 ContainerRuntime：`docker logs --tail <n> [--since <d>] <name>`。
//
// 日志可能含用户数据，因此只取尾部；拼进错误信息时还会再截断一次。
func (DockerContainerRuntime) ServeLogs(ctx context.Context, h *ContainerHandle, tail int, since time.Duration) (string, error) {
	target := h.target()
	if target == "" {
		return "", errors.New("容器句柄缺少 name / ID，无法读取日志")
	}
	if tail <= 0 {
		tail = serveLogTailOnFailure
	}
	args := []string{"logs", "--tail", strconv.Itoa(tail)}
	if since > 0 {
		args = append(args, "--since", strconv.Itoa(int(since.Seconds()))+"s")
	}
	args = append(args, target)
	out, err := runDocker(ctx, dockerInspectTimeout, args...)
	if err != nil {
		if isNoSuchContainer(out) {
			return "", fmt.Errorf("%w: %s", ErrContainerGone, target)
		}
		// 容器存在但退出码非零时 docker logs 仍会给出内容，尽量返回已拿到部分。
		if strings.TrimSpace(out) == "" {
			return "", fmt.Errorf("读取 serve 容器 %s 日志失败: %w", target, err)
		}
	}
	return out, nil
}

// ExecInServe 实现 ContainerRuntime：`docker exec <name> <cmd...>`。
//
// 为什么需要它：serve 容器在一个独立 cgroup 里，只有容器内视角的 /sys/fs/cgroup
// 才挂着它自己的计数器。资源指标必须由平台采（客户端在另一个容器里读不到），
// 因此平台必须能进 serve 容器读文件。
//
// 语义约定：
//   - 不做 shell 解释（cmd 是 argv 切片）：避免把路径 / 数值拼进 shell 字符串；
//   - 容器不存在 → ErrContainerGone（与 InspectServe / ServeLogs 一致）；
//   - 超时 5s（dockerServeExecTimeout）：卡住即视为读不到，交给降级链处理。
func (DockerContainerRuntime) ExecInServe(ctx context.Context, h *ContainerHandle, cmd []string) (string, error) {
	if h == nil {
		return "", errors.New("容器句柄为空，无法在 serve 容器内执行命令")
	}
	target := h.target()
	if target == "" {
		return "", errors.New("容器句柄缺少 name / ID，无法在 serve 容器内执行命令")
	}
	if len(cmd) == 0 {
		return "", errors.New("容器内命令为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	args := make([]string, 0, len(cmd)+2)
	args = append(args, "exec", target)
	args = append(args, cmd...)
	out, err := runDocker(ctx, dockerServeExecTimeout, args...)
	if err != nil {
		if isNoSuchContainer(out) {
			return out, fmt.Errorf("%w: %s", ErrContainerGone, target)
		}
		return out, fmt.Errorf("在 serve 容器 %s 内执行 %q 失败: %s",
			target, strings.Join(cmd, " "), firstNonEmpty(truncateOutput(out, 400), err.Error()))
	}
	return out, nil
}

// ReapServe 实现 ContainerRuntime：回收孤儿 serve 容器（L3 兜底）。
//
// 判定：过滤 `rsi.managed=rsi` + `rsi.role=serve`，再看
// `rsi.owner` 里的 pid 是否还活着 **或** `rsi.created_at` 是否超过 TTL；
// 满足任一条件即 `docker rm -f`。DryRun 只返回名单。
func (DockerContainerRuntime) ReapServe(ctx context.Context, opts ReapOptions) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = serveReapDefaultTTL
	}
	args := []string{
		"ps", "-a",
		"--filter", "label=" + ServeLabelManaged + "=" + dockerServeManagedLabelValue,
		"--filter", "label=" + ServeLabelRole + "=" + dockerServeRoleLabelValue,
	}
	if task := strings.TrimSpace(opts.TaskID); task != "" {
		args = append(args, "--filter", "label="+ServeLabelTask+"="+task)
	}
	args = append(args, "--format", "{{.ID}}|{{.Names}}")
	out, err := runDocker(ctx, dockerInspectTimeout, args...)
	if err != nil {
		return nil, fmt.Errorf("列举 serve 容器失败: %s", firstNonEmpty(truncateOutput(out, 400), err.Error()))
	}

	reaped := make([]string, 0, 2)
	now := time.Now()
	for _, line := range nonEmptyLines(out) {
		id, name := splitIDAndName(line)
		if id == "" {
			continue
		}
		owner, createdAt, task, lerr := dockerContainerServeLabels(ctx, id)
		if lerr != nil {
			// 单个容器读标签失败不影响其余回收（可能是并发删除）。
			continue
		}
		if want := strings.TrimSpace(opts.TaskID); want != "" && strings.TrimSpace(task) != want {
			continue
		}
		if !shouldReapServe(owner, createdAt, now, ttl) {
			continue
		}
		label := name
		if label == "" {
			label = id
		}
		if opts.DryRun {
			reaped = append(reaped, label)
			continue
		}
		rmOut, rmErr := runDocker(ctx, dockerServeRmTimeout, "rm", "-f", id)
		if rmErr != nil && !isNoSuchContainer(rmOut) {
			logServeWarn("回收 serve 容器 %s 失败: %s", label, firstNonEmpty(truncateOutput(rmOut, 200), rmErr.Error()))
			continue
		}
		reaped = append(reaped, label)
	}
	return reaped, nil
}

// dockerContainerServeLabels 读取容器的 owner / created_at / task 三个标签。
func dockerContainerServeLabels(ctx context.Context, id string) (owner string, createdAt time.Time, task string, err error) {
	out, runErr := runDocker(ctx, dockerInspectTimeout, "inspect", "-f", inspectLabelsFormat, id)
	if runErr != nil {
		return "", time.Time{}, "", fmt.Errorf("读取容器 %s 标签失败: %w", id, runErr)
	}
	parts := strings.Split(firstLine(out), "|")
	for len(parts) < 3 {
		parts = append(parts, "")
	}
	owner = strings.TrimSpace(parts[0])
	task = strings.TrimSpace(parts[2])
	if secs, convErr := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64); convErr == nil && secs > 0 {
		createdAt = time.Unix(secs, 0)
	}
	return owner, createdAt, task, nil
}

// shouldReapServe 判断一个 serve 容器是否是孤儿。
//
// 判定优先级（**本机能探活时 pid 是唯一权威依据，TTL 只是兜底**）：
//   - owner hostname == 本机 且 pid 存活   → 不是孤儿（**不看 TTL**）；
//     一轮优化可持续 2 天，serve 容器活过 24h 完全正常，按 TTL 杀活跃容器是真缺陷；
//   - owner hostname == 本机 且 pid 已死   → 孤儿，立即回收（不看 TTL）；
//   - owner hostname != 本机（容器来自别的机器的平台进程，本机无法探活）→ 仅按 TTL；
//   - 无 owner 标签 / owner 格式非法 / 取不到本机 hostname → 仅按 TTL。
func shouldReapServe(owner string, createdAt, now time.Time, ttl time.Duration) bool {
	host, pid := splitServeOwner(owner)
	if local := currentHostName(); host != "" && local != "" && host == local && pid > 0 {
		return !processAlive(pid)
	}
	return serveExpired(createdAt, now, ttl)
}

// serveExpired 判断容器是否超过 TTL。
//
// createdAt 为零值（老版本容器没有 created_at 标签）时返回 false：宁可漏收也不误杀。
func serveExpired(createdAt, now time.Time, ttl time.Duration) bool {
	if createdAt.IsZero() {
		return false
	}
	if ttl <= 0 {
		ttl = serveReapDefaultTTL
	}
	return now.Sub(createdAt) > ttl
}

// splitServeOwner 解析 `<hostname>/<pid>`。最后一个 '/' 用于分隔，
// 避免 hostname 里含分隔符时解析错。
func splitServeOwner(owner string) (host string, pid int) {
	trimmed := strings.TrimSpace(owner)
	if trimmed == "" {
		return "", 0
	}
	idx := strings.LastIndex(trimmed, "/")
	if idx <= 0 || idx == len(trimmed)-1 {
		return "", 0
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(trimmed[idx+1:]))
	if err != nil || parsed <= 0 {
		return strings.TrimSpace(trimmed[:idx]), 0
	}
	return strings.TrimSpace(trimmed[:idx]), parsed
}

// currentHostName 返回本机 hostname（失败时返回空串，调用方据此跳过 pid 判定）。
func currentHostName() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(name)
}

// processAlive 判断宿主进程是否存活（signal 0 探活）。
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return syscall.Kill(pid, syscall.Signal(0)) == nil
}

// serveRunError 把 `docker run -d` 的失败翻译成可辨识错误。
func serveRunError(spec ServeContainerSpec, out string, err error) error {
	image := ""
	if spec.Env != nil {
		image = strings.TrimSpace(spec.Env.Image)
	}
	lowered := strings.ToLower(out)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return fmt.Errorf("%w: 找不到可执行文件 %q", ErrDockerUnavailable, dockerBinary())
	case isDockerDaemonUnavailable(lowered):
		return fmt.Errorf("%w: %s", ErrDockerUnavailable, truncateOutput(out, 400))
	case isImageNotFound(lowered):
		return fmt.Errorf("%w（镜像: %s）: %s", ErrImageNotFound, image, truncateOutput(out, 400))
	}
	return fmt.Errorf("启动 serve 容器失败（image=%s）: %s", image,
		firstNonEmpty(truncateOutput(out, 800), errorText(err)))
}

// errorText 返回 err 的文本（nil 安全，便于 firstNonEmpty 组合）。
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// validateServeContainerSpec 校验创建规格（把所有「配置错误」变成可操作错误，
// 而不是让 docker 在容器里以神秘方式失败）。
func validateServeContainerSpec(spec ServeContainerSpec) error {
	if spec.Env == nil {
		return errors.New("serve 容器缺少环境定义（Environment 不能为空）")
	}
	if kind := effectiveKind(spec.Env); kind != EnvDocker {
		return fmt.Errorf("%w: serve 容器只支持 docker 环境，当前为 %q", ErrUnknownEnvKind, kind)
	}
	if strings.TrimSpace(spec.Env.Image) == "" {
		return errors.New("docker 环境缺少 image 字段，无法启动 serve 容器")
	}
	if strings.TrimSpace(spec.Command) == "" {
		return errors.New("serve 容器缺少容器内启动命令（ContainerCommand 不能为空）")
	}
	if spec.PublishPort < 0 {
		return fmt.Errorf("serve 容器端口不合法（%d）：应为 >0 的容器内端口，或 0 表示不发布端口", spec.PublishPort)
	}
	// 网络禁令对「生效网络」判定：NetworkOverride 非空时它才是真正渲染进去的值，
	// 只校验 Env.Network 会让覆盖通道绕过禁令（设计 C5 明确要求两者同等受限）。
	network := strings.TrimSpace(spec.NetworkOverride)
	if network == "" {
		network = strings.TrimSpace(spec.Env.Network)
	}
	switch {
	case strings.EqualFold(network, "host"):
		return errors.New("serve 容器禁止使用 host 网络：在 macOS 上 host 指向 Docker VM 而非宿主（静默失效），且会暴露容器全部端口；请改用 bridge 或具名网络")
	case strings.HasPrefix(network, "container:"):
		return errors.New("serve 容器禁止共享其他容器的网络命名空间（container:<name>）：端口发布语义会失效")
	}
	for _, m := range append(append([]EnvMount{}, spec.Env.Mounts...), spec.ExtraMounts...) {
		if isDockerSocketPath(m.HostPath) {
			return fmt.Errorf("serve 容器禁止挂载 docker socket（%s）：会获得宿主 docker 完全控制权", strings.TrimSpace(m.HostPath))
		}
	}
	return nil
}

// isDockerSocketPath 判断宿主路径是否是 docker socket。
func isDockerSocketPath(p string) bool {
	lowered := strings.ToLower(strings.TrimSpace(p))
	return lowered != "" && strings.Contains(lowered, "docker.sock")
}

// dockerServeArgs 拼装 `docker run -d` 的完整参数。
//
// 生成模板（与 dockerRunArgs 同一套风格，复用公共前缀函数）：
//
//	docker run -d
//	  [--init]
//	  --name rsi-serve-<prog>-<rand>
//	  --label rsi.managed=rsi --label rsi.role=serve --label ...   （按键字典序）
//	  -v <hostWorkDir>:<containerWorkDir>[:ro]
//	  -w <containerWorkDir>
//	  --cpus <CPULimit> --memory <MemLimitMB>m
//	  --network <NetworkOverride 或 Env.Network 或 bridge>
//	  -p 127.0.0.1::<containerPort>                                （仅当 PublishPort>0，恒不省略）
//	  -e <env 键值> ...
//	  <Image>
//	  sh -c "<ContainerCommand>"                                   （容器内相对路径，绝不含宿主绝对路径）
func dockerServeArgs(spec ServeContainerSpec, cwd string) []string {
	name := strings.TrimSpace(spec.name)
	if name == "" {
		name = serveContainerName(programIDOf(spec.Labels))
	}
	args := []string{"run", "-d"}
	if spec.UseInit {
		args = append(args, "--init")
	}
	args = append(args, "--name", name)
	for _, k := range sortedEnvKeys(spec.Labels) {
		args = append(args, "--label", k+"="+spec.Labels[k])
	}
	args = append(args, dockerMountArgs(serveMountsFor(spec.Env, spec.HostWorkDir, cwd, spec.ExtraMounts))...)
	args = append(args, "-w", cwd)
	args = append(args, dockerLimitArgsWithNetwork(spec.Env, spec.NetworkOverride)...)
	if spec.PublishPort > 0 {
		// 只绑宿主 loopback；宿主端口留空由 docker 分配（多实例天然不冲突）。
		//
		// ★ 不变量 C10-1：即使用了任务专属评测网络（NetworkOverride），这一行也不能省——
		// probeServeReady 的 L2 探活唯一依赖 h.HostPort > 0；去掉就退化成 L3 日志心跳判据，
		// 等于废掉 PR #17 建好的就绪门禁。真机实测（B3-E3b）两者可并存。
		args = append(args, "-p", fmt.Sprintf("127.0.0.1::%d", spec.PublishPort))
	}
	args = append(args, dockerEnvArgs(spec.Env, spec.EnvVars)...)
	image := ""
	if spec.Env != nil {
		image = strings.TrimSpace(spec.Env.Image)
	}
	args = append(args, image, "sh", "-c", spec.Command)
	return args
}

// containerIDFrom 从 `docker run -d` 的输出里取容器 ID。
//
// ★ 不能直接用首行：runDocker 抓的是 stdout+stderr 的合并输出，而 docker 会把
// 「镜像平台与宿主不一致」这类告警写到 stderr，其顺序在 ID 之前。真机验证时
// （arm64 宿主 + amd64-only 镜像）首行就是：
//
//	WARNING: The requested image's platform (linux/amd64) does not match the detected host platform ...
//
// 直接把首行当 ID 会让 Result.Data["container_id"] 变成这句告警（前端与排障脚本
// 都无法定位容器）。因此优先返回「整行都是 12~64 位十六进制」的行，其次返回
// 第一条非告警行，最后退回首行。
func containerIDFrom(out string) string {
	fallback := ""
	for _, line := range nonEmptyLines(out) {
		if isContainerIDLine(line) {
			return line
		}
		if fallback == "" && !strings.HasPrefix(strings.ToUpper(line), "WARNING") {
			fallback = line
		}
	}
	if fallback != "" {
		return fallback
	}
	return firstLine(out)
}

// isContainerIDLine 判断整行是否形如容器 ID（12~64 位十六进制，不含空格）。
func isContainerIDLine(line string) bool {
	if len(line) < 12 || len(line) > 64 {
		return false
	}
	for _, r := range line {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// parseDockerPort 解析 `docker port <name> <cport>/tcp` 的输出，取宿主端口。
//
// 输出形如（每行一条绑定）：
//
//	127.0.0.1:32768
//
// 也兼容 `docker ps` 风格的 `8080/tcp -> 127.0.0.1:32768`。
// 优先返回 loopback 绑定；没有 loopback 时返回第一个可解析端口。
// 空输出 / 无可解析端口 → (0, false)。
func parseDockerPort(out string, containerPort int) (int, bool) {
	best := 0
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if idx := strings.Index(line, "->"); idx >= 0 {
			containerSide := strings.TrimSpace(line[:idx])
			if containerPort > 0 && !strings.HasPrefix(containerSide, strconv.Itoa(containerPort)+"/") {
				continue
			}
			line = strings.TrimSpace(line[idx+2:])
		}
		sep := strings.LastIndex(line, ":")
		if sep < 0 || sep == len(line)-1 {
			continue
		}
		portText := strings.TrimSpace(line[sep+1:])
		if slash := strings.Index(portText, "/"); slash >= 0 {
			portText = portText[:slash]
		}
		port, err := strconv.Atoi(portText)
		if err != nil || port <= 0 || port > 65535 {
			continue
		}
		if strings.HasPrefix(line, "127.0.0.1:") {
			return port, true
		}
		if best == 0 {
			best = port
		}
	}
	if best > 0 {
		return best, true
	}
	return 0, false
}

// serveContainerName 生成唯一的 serve 容器名：rsi-serve-<programSlug>-<rand8>。
func serveContainerName(programID string) string {
	suffix := randomSuffix()
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	return dockerServeNamePrefix + slugifyProgramID(programID) + "-" + suffix
}

// slugifyProgramID 把程序 ID 归一为可用于容器名的 slug（小写字母 / 数字 / '-'）。
func slugifyProgramID(programID string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(programID)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == '_' || r == '-' || r == '.' || r == '/' || r == ' ' || r == ':':
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) > serveSlugMaxLen {
		slug = strings.Trim(slug[:serveSlugMaxLen], "-")
	}
	if slug == "" {
		slug = "program"
	}
	return slug
}

// resolveServeMounts 计算 serve 容器的挂载列表（与 resolveMounts 同构，唯一差别：
// 隐式挂载 work_dir 时默认只读）。
//
// 三条理由（按重要性）：
//  1. 安全：容器内 root 写挂载目录会在宿主留下 root 属主文件（PR #16 已知的 R6 风险），
//     serve 容器活得越久，写坏的范围越大；
//  2. 正确性：serve 跑的是已构建产物，残留容器若能写工程目录，会在下一轮候选构建时
//     改坏别人的产物 → 假数据；
//  3. 可逃逸：用户显式声明 Mounts（read_only:false）指向同一容器路径时会抑制隐式挂载，
//     从而「只读 → 可写」，零新字段。排障兜底开关为 RSI_SERVE_MOUNT_RW=1。
func resolveServeMounts(env *Environment, hostWorkDir, cwd string) []EnvMount {
	return serveMountsFor(env, hostWorkDir, cwd, nil)
}

// serveMountsFor 是 resolveServeMounts 的完整版：额外接受 adapter 声明的一次性挂载
// （如 php-fpm 的 pool 配置文件），它们在隐式 work_dir 挂载之前生效。
func serveMountsFor(env *Environment, hostWorkDir, cwd string, extra []EnvMount) []EnvMount {
	mounts := make([]EnvMount, 0, 2+len(extra))
	covered := make(map[string]bool)
	appendMount := func(m EnvMount) {
		hp := strings.TrimSpace(m.HostPath)
		cp := strings.TrimSpace(m.ContainerPath)
		if hp == "" || cp == "" {
			return
		}
		if abs, err := filepath.Abs(hp); err == nil {
			hp = abs
		}
		if !path.IsAbs(cp) {
			cp = path.Join("/", cp)
		}
		cp = path.Clean(cp)
		mounts = append(mounts, EnvMount{HostPath: hp, ContainerPath: cp, ReadOnly: m.ReadOnly})
		covered[cp] = true
	}
	if env != nil {
		for _, m := range env.Mounts {
			appendMount(m)
		}
	}
	for _, m := range extra {
		appendMount(m)
	}
	target := path.Clean(cwd)
	if wd := strings.TrimSpace(hostWorkDir); wd != "" && !covered[target] {
		if abs, err := filepath.Abs(wd); err == nil {
			wd = abs
		}
		mounts = append(mounts, EnvMount{HostPath: wd, ContainerPath: target, ReadOnly: !serveMountWritable()})
	}
	return mounts
}

// serveMountWritable 报告是否通过 RSI_SERVE_MOUNT_RW=1 显式要求「隐式 work_dir 挂载可写」。
//
// 这是排障兜底开关：默认只读，只有在用户确认程序必须写 work_dir 且不便声明 mounts 时才用。
func serveMountWritable() bool {
	return strings.TrimSpace(os.Getenv("RSI_SERVE_MOUNT_RW")) == "1"
}

// serveMountReadOnly 返回落在容器工作目录上的挂载是否只读（用于失败提示）。
func serveMountReadOnly(mounts []EnvMount, cwd string) bool {
	target := path.Clean(cwd)
	for _, m := range mounts {
		if path.Clean(strings.TrimSpace(m.ContainerPath)) == target {
			return m.ReadOnly
		}
	}
	return false
}

// ServeLabels 生成 serve 容器的标签集合（GC 与排障依赖这些键，不可省略）。
//
//   - rsi.managed=rsi：GC 过滤器主键
//   - rsi.role=serve：与一次性 rsi-exec-* 区分
//   - rsi.serve_id=<rand>：平台侧句柄 ID，便于日志关联
//   - rsi.program=<programID>
//   - rsi.task=<taskID>（为空时省略）
//   - rsi.workdir_hash=<sha1 前 12 位 abs(workDir)>（不把宿主路径写进标签）
//   - rsi.owner=<hostname>/<pid>
//   - rsi.created_at=<unix>
func ServeLabels(programID, taskID, hostWorkDir string) map[string]string {
	ownerHost := currentHostName()
	if ownerHost == "" {
		ownerHost = "unknown"
	}
	labels := map[string]string{
		ServeLabelManaged:   dockerServeManagedLabelValue,
		ServeLabelRole:      dockerServeRoleLabelValue,
		ServeLabelServeID:   randomSuffix(),
		ServeLabelProgram:   strings.TrimSpace(programID),
		ServeLabelOwner:     fmt.Sprintf("%s/%d", ownerHost, os.Getpid()),
		ServeLabelCreatedAt: strconv.FormatInt(time.Now().Unix(), 10),
	}
	if task := strings.TrimSpace(taskID); task != "" {
		labels[ServeLabelTask] = task
	}
	if hash := workDirHash(hostWorkDir); hash != "" {
		labels[ServeLabelWorkDirHash] = hash
	}
	return labels
}

// workDirHash 返回 abs(workDir) 的 sha1 前 12 位（空路径 → 空串）。
func workDirHash(hostWorkDir string) string {
	wd := strings.TrimSpace(hostWorkDir)
	if wd == "" {
		return ""
	}
	if abs, err := filepath.Abs(wd); err == nil {
		wd = abs
	}
	sum := sha1.Sum([]byte(wd))
	return hex.EncodeToString(sum[:])[:12]
}

// programIDOf 从标签里取程序 ID。
func programIDOf(labels map[string]string) string {
	if labels == nil {
		return ""
	}
	return strings.TrimSpace(labels[ServeLabelProgram])
}

// ServeFailureHint 把 serve 容器的失败特征翻译成可操作的中文提示。
//
// 输入：容器状态（可能为 nil）+ `docker logs` 尾部 + 环境定义（取内存上限用）。
// 输出：以「；」分隔的提示串；无匹配特征时返回空串。
//
// 映射表见 docs/design/container-serve-design.md §5：
//   - exit=0 且未进入长驻 → serve 模式参数没传（D-1 的兜底）
//   - Read-only file system → 只读挂载 + 显式 mounts / RSI_SERVE_MOUNT_RW=1
//   - exec format error → 镜像架构与宿主不一致
//   - OOMKilled / exit=137 → mem_limit_mb 过小
//   - EADDRINUSE → 容器内端口冲突
//   - Cannot find module / No such file or directory → 容器内路径应按 ./xxx 相对 work_dir 表达
func ServeFailureHint(st *ContainerState, logs string, env *Environment) string {
	hints := make([]string, 0, 4)
	lowered := strings.ToLower(logs)

	oom := (st != nil && st.OOMKilled) ||
		(st != nil && !st.Running && st.ExitCode == 137) ||
		strings.Contains(lowered, "out of memory") ||
		strings.Contains(lowered, "oomkilled")
	if oom {
		limit := 0
		if env != nil {
			limit = env.MemLimitMB
		}
		if limit > 0 {
			hints = append(hints, fmt.Sprintf("容器被 OOM kill：mem_limit_mb=%d 过小，请为该 runtime 环境调大内存上限（注意 sandbox 的 limits 在容器模式不生效）", limit))
		} else {
			hints = append(hints, "容器被 OOM kill：请为该 runtime 环境设置更大的 mem_limit_mb（注意 sandbox 的 limits 在容器模式不生效）")
		}
	}

	if st != nil && !st.Running && st.ExitCode == 0 && !oom {
		hints = append(hints, "容器启动后立即以 exit=0 退出：目标程序的 serve 模式可能未真正进入长驻分支（检查是否传入了 serve 模式参数）")
	}

	if strings.Contains(lowered, "read-only file system") || strings.Contains(lowered, "erofs") {
		hints = append(hints, "serve 默认以只读方式挂载 work_dir；该程序需要写目录，请为其 runtime 环境显式声明 mounts（read_only=false），或设置 RSI_SERVE_MOUNT_RW=1")
	}
	if strings.Contains(lowered, "exec format error") {
		hints = append(hints, "镜像架构与宿主不一致（exec format error）：请换用与本机同架构的镜像，或在环境中声明匹配的 platform")
	}
	if strings.Contains(lowered, "eaddrinuse") || strings.Contains(lowered, "address already in use") {
		hints = append(hints, "程序在容器内尝试绑定的端口已被占用（同一容器内重复绑定或配置冲突）")
	}
	if strings.Contains(lowered, "cannot find module") || strings.Contains(lowered, "no such file or directory") {
		hints = append(hints, "容器内不存在宿主绝对路径：受测程序 / 入口文件应使用相对 work_dir 的路径（如 ./index.js）")
	}
	return strings.Join(hints, "；")
}

// waitServeReady 是 StartServe 的就绪门禁：轮询 L1（运行态）+ L2（HTTP）或 L3（日志心跳）。
//
// 失败语义：
//   - 容器在就绪前退出 → 立即失败，给出 exit code + 映射提示 + 最后日志（D-1 那类缺陷的暴露点）；
//   - 超时 → 抓 `docker logs --tail 100` → 停容器 → 返回可操作错误。
func waitServeReady(ctx context.Context, env *Environment, endpoint *ServeEndpoint, timeout time.Duration, h *ContainerHandle) error {
	if h == nil {
		return errors.New("就绪门禁缺少容器句柄")
	}
	rt := DockerContainerRuntime{}
	readyTimeout := resolveServeReadyTimeout(timeout)
	deadline := time.Now().Add(readyTimeout)
	lastDetail := "尚未开始探活"

	for {
		// 端口发现：`docker run -d` 返回后端口映射已生效，但仍放在循环里容忍偶发失败。
		if endpoint != nil && endpoint.ContainerPort > 0 && h.HostPort == 0 {
			discoverHostPort(ctx, h, endpoint.ContainerPort)
		}

		state, insErr := rt.InspectServe(ctx, h)
		switch {
		case insErr != nil:
			lastDetail = insErr.Error()
			if errors.Is(insErr, ErrContainerGone) {
				return fmt.Errorf("容器 %s 在就绪前消失：%s", h.Name, lastDetail)
			}
		case !state.Running:
			// 就绪前退出：立即失败（不要等到超时，否则错误信息会指向「超时」而掩盖真因）。
			logs, _ := rt.ServeLogs(context.Background(), h, serveLogTailOnFailure, 0)
			_ = rt.StopServe(context.Background(), h, serveStopGraceDefault)
			return fmt.Errorf("容器 %s 在就绪前立即以 exit=%d 退出：%s；最后日志：\n%s",
				h.Name, state.ExitCode, ServeFailureHint(state, logs, env), tailLines(logs, serveLogLinesInError))
		default:
			probe := probeServeReady(ctx, rt, h, endpoint)
			if probe.Ready {
				return nil
			}
			lastDetail = probe.Detail
		}

		if !time.Now().Before(deadline) {
			logs, _ := rt.ServeLogs(context.Background(), h, serveLogTailOnFailure, 0)
			_ = rt.StopServe(context.Background(), h, serveStopGraceDefault)
			return fmt.Errorf("容器启动后 %s 内未就绪（container=%s）：%s；最后 %d 行日志：\n%s",
				readyTimeout, h.Name, lastDetail, serveLogLinesInError, tailLines(logs, serveLogLinesInError))
		}

		select {
		case <-ctx.Done():
			_ = rt.StopServe(context.Background(), h, serveStopGraceDefault)
			return fmt.Errorf("serve 启动被取消（container=%s）：%w", h.Name, ctx.Err())
		case <-time.After(serveReadyPollInterval):
		}
	}
}

// resolveServeReadyTimeout 返回就绪门禁的生效超时：
// RSI_SERVE_READY_TIMEOUT（如 "45s" / "45"）> 调用方给出的 fallback > 默认 30s。
func resolveServeReadyTimeout(fallback time.Duration) time.Duration {
	if raw := strings.TrimSpace(os.Getenv("RSI_SERVE_READY_TIMEOUT")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			return d
		}
		if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	if fallback > 0 {
		return fallback
	}
	return serveReadyTimeoutDefault
}

// discoverHostPort 查询 `docker port <name> <cport>/tcp` 并回填句柄。
func discoverHostPort(ctx context.Context, h *ContainerHandle, containerPort int) {
	out, err := runDocker(ctx, dockerInspectTimeout, "port", h.Name, strconv.Itoa(containerPort)+"/tcp")
	if err != nil {
		return
	}
	port, ok := parseDockerPort(out, containerPort)
	if !ok {
		return
	}
	h.HostPort = port
	h.Endpoint = fmt.Sprintf("127.0.0.1:%d", port)
}

// serveProbeResult 一次 L2 / L3 探活的结果。
type serveProbeResult struct {
	// Ready 是否通过。
	Ready bool
	// Detail 是给人看（也给 Data["health_detail"] 用）的判据说明。
	Detail string
}

// probeServeReady 执行 L2（HTTP）或 L3（日志心跳）探活。
//
// 有端口 → L2：GET http://127.0.0.1:<hostPort><path>，2s 超时，2xx/3xx 通过；
// 无端口 → L3：`docker logs --tail 40 --since 15s` 最后一行可解析 JSON 且 status=="running"。
//
// # L3 契约（无端口 serve 程序必须遵守）
//
// 无端口的 serve 程序必须在启动后 15s 内输出一行可解析 JSON 且含 status=="running"，
// 否则就绪门禁判失败（错误信息会带上最后若干行日志）。这是内置 demo（rust-demo /
// csharp-demo 等心跳型程序）的既有协议；**用户自有程序若不遵守，必须实现
// ServeExposer 声明监听端口**，改走 L2 HTTP 探活，否则 serve 永远无法就绪。
func probeServeReady(ctx context.Context, rt ContainerRuntime, h *ContainerHandle, endpoint *ServeEndpoint) serveProbeResult {
	if h == nil {
		return serveProbeResult{Ready: false, Detail: "容器句柄为空"}
	}
	if endpoint != nil && endpoint.ContainerPort > 0 {
		if h.HostPort <= 0 {
			return serveProbeResult{Ready: false, Detail: "容器端口尚未发布"}
		}
		url := fmt.Sprintf("http://127.0.0.1:%d%s", h.HostPort, normalizeServePath(endpoint.Path))
		code, body, err := httpProbe(ctx, url, serveHTTPProbeTimeout)
		if err != nil {
			return serveProbeResult{Ready: false, Detail: fmt.Sprintf("HTTP 探活失败（%s）：%v", url, err)}
		}
		if code >= 200 && code < 400 {
			return serveProbeResult{Ready: true, Detail: fmt.Sprintf("http %d %s", code, url)}
		}
		return serveProbeResult{Ready: false, Detail: fmt.Sprintf("HTTP %d（%s）：%s", code, url, truncateOutput(body, 200))}
	}
	logs, err := rt.ServeLogs(ctx, h, serveLogTail, serveLogSince)
	if err != nil {
		return serveProbeResult{Ready: false, Detail: "读取容器日志失败：" + err.Error()}
	}
	if line, ok := lastHeartbeatLine(logs); ok {
		return serveProbeResult{Ready: true, Detail: "log-heartbeat " + truncateOutput(line, 120)}
	}
	return serveProbeResult{Ready: false, Detail: fmt.Sprintf("%s 内无心跳输出", serveLogSince)}
}

// lastHeartbeatLine 判断日志里「最后一条可解析 JSON」是否声明 status=="running"。
//
// 只认最后一个 JSON 对象：如果它自己都说自己不在 running，前面的历史心跳没有意义。
func lastHeartbeatLine(logs string) (string, bool) {
	lines := nonEmptyLines(logs)
	for i := len(lines) - 1; i >= 0; i-- {
		var payload map[string]interface{}
		if err := json.Unmarshal([]byte(lines[i]), &payload); err != nil {
			continue
		}
		status, _ := payload["status"].(string)
		return lines[i], strings.EqualFold(strings.TrimSpace(status), "running")
	}
	return "", false
}

// httpProbe 发起一次 GET 探活，返回状态码与响应体（最多 4KB）。
//
// 显式禁用代理：容器端口只在 127.0.0.1 上，走企业代理只会得到无意义的失败。
func httpProbe(ctx context.Context, url string, timeout time.Duration) (int, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", err
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{Proxy: nil},
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, string(body), nil
}

// isNoSuchContainer 判断输出是否表示容器不存在（Stop / Reap 的幂等依据）。
func isNoSuchContainer(out string) bool {
	lowered := strings.ToLower(out)
	return strings.Contains(lowered, "no such container") ||
		strings.Contains(lowered, "no such object") ||
		strings.Contains(lowered, "does not exist")
}

// logServeWarn 输出 serve 生命周期的告警（清理失败等尽力而为的路径）。
func logServeWarn(format string, args ...interface{}) {
	log.Printf("[adapter/serve] "+format, args...)
}

// firstLine 返回第一行（去首尾空白）。
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// nonEmptyLines 返回所有非空行（每行去首尾空白）。
func nonEmptyLines(s string) []string {
	lines := make([]string, 0, 8)
	for _, line := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

// tailLines 取最后 n 行（n<=0 时返回全部），用于把容器日志塞进错误信息。
func tailLines(s string, n int) string {
	lines := nonEmptyLines(s)
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// splitIDAndName 拆解 `docker ps --format '{{.ID}}|{{.Names}}'` 的一行。
func splitIDAndName(line string) (id, name string) {
	parts := strings.SplitN(strings.TrimSpace(line), "|", 2)
	id = strings.TrimSpace(parts[0])
	if len(parts) > 1 {
		name = strings.TrimSpace(parts[1])
	}
	return id, name
}

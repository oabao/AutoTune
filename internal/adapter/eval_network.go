package adapter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

// 本文件是 serve 长驻模式的「任务专属 docker 网络 + 目标地址解析 + 压测窗口执行器」。
//
// # 为什么必须按任务隔离网络（不变量 C10-4）
//
// 真机实测（docs/design/serve-eval-design.md Part B3-E4）：**不同 docker 网络内的容器
// 互相解析不到**。反过来说，**同一网络内可达**——若全局共用一个固定网络名，
// 同一台机器上两个并发任务的压测客户端就能解析到对方的 serve 容器，
// 表现为「延迟莫名变好」且极难排查的跨任务数据污染。
//
// # 为什么客户端在容器里不能打宿主 loopback（B3-E1b 的决定性证据）
//
// 宿主只把 serve 端口发布到 127.0.0.1（container.go 的硬约束），而容器内的 127.0.0.1
// 是容器自己的网络命名空间；`host.docker.internal` 在 OrbStack / Docker Desktop 上
// 解析到虚拟化层提供的宿主代理（0.250.250.254），在 Linux 原生 daemon 上却解析到
// docker 网关（172.17.0.1）——而网关地址通向「只发布在宿主 loopback 的端口」时
// 得到 Connection refused。即：同一份配置按宿主 OS 分叉行为，生产环境（Linux）静默失效。
// 因此本文件对「client=docker + serve=local」组合**显式拒绝**并给出可操作提示。

// 压测网络与窗口执行器的常量。
const (
	// evalNetworkPrefix 是任务专属压测网络的固定前缀（回收时按前缀过滤）。
	evalNetworkPrefix = "rsi-eval-"
	// evalNetworkSuffixMaxLen 是网络名里 taskID 保留的字符数。
	evalNetworkSuffixMaxLen = 12
	// evalNetworkDefaultSuffix 是 taskID 为空时的网络名后缀。
	evalNetworkDefaultSuffix = "default"
	// evalNetworkStateFormat 是网络巡检模板，输出 `<连接容器数>|<创建时刻>`。
	evalNetworkStateFormat = `{{len .Containers}}|{{.Created}}`
	// evalNetworkCreateTimeout 是 `docker network create` 的超时。
	evalNetworkCreateTimeout = 20 * time.Second
	// evalNetworkRmTimeout 是 `docker network rm` 的超时。
	evalNetworkRmTimeout = 20 * time.Second
	// evalNetworkReapDefaultTTL 是孤儿网络回收的默认 TTL（与 serve 容器同一策略）。
	evalNetworkReapDefaultTTL = 24 * time.Hour

	// defaultLoadWindowTimeout 是压测命令未声明超时时的兜底值。
	//
	// 设计给 T02 的约定是「Timeout 由驱动按 DurationSeconds 推导（Duration*3 + 30s）」；
	// 驱动没填时这里给一个足够宽松的兜底，避免把正常的慢窗口误判为失败。
	defaultLoadWindowTimeout = 2 * time.Minute
	// defaultLoadgenName 是未提供压测客户端产物时使用的兜底命令名（依赖镜像 / 本机 PATH）。
	defaultLoadgenName = "rsi-loadgen"
)

// ErrLoadProtocol 客户端输出不符合 rsi.load.v1 协议。
var ErrLoadProtocol = errors.New("压测客户端输出不符合协议")

// EvalNetwork 是一个任务专属的压测网络。
type EvalNetwork struct {
	Name string
}

// evalNetworkName 由 taskID 算出网络名：rsi-eval-<taskID 前 12 位，非法字符替换为 '-'，空则 'default'>。
//
// 归一规则（docker 网络名只允许首字符为字母数字，其后允许字母数字 / '_' / '-' / '.'）：
//   - 按**字符**（rune）截取前 12 个——按字节截断会把多字节字符切成半个，
//     得到非法 UTF-8 名字，docker 与日志都会出现乱码；
//   - 非法字符替换为 '-'（含中文、空格、'/'、':' 等）；
//   - 去掉首尾的 '-'（首字符必须是字母数字，否则 docker 直接拒绝创建）；
//   - 结果为空 → 'default'。
func evalNetworkName(taskID string) string {
	suffix := strings.TrimSpace(taskID)
	runes := []rune(suffix)
	if len(runes) > evalNetworkSuffixMaxLen {
		runes = runes[:evalNetworkSuffixMaxLen]
	}
	var b strings.Builder
	for _, r := range strings.ToLower(string(runes)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	cleaned := strings.Trim(b.String(), "-")
	if cleaned == "" {
		cleaned = evalNetworkDefaultSuffix
	}
	return evalNetworkPrefix + cleaned
}

// EvalNetworkName 返回 taskID 对应的任务专属压测网络名（纯函数，不碰 docker）。
//
// 为什么要导出：任务级回收点（controlplane 的 defer，PR-B 接线任务）与进程启动时的
// 孤儿回收都要**不创建任何资源**地知道名字——它们手上只有 taskID。
// 让调用方自己拼 "rsi-eval-" + id[:12] 是最糟的做法：归一规则（非法字符 / 截断 / 空值）
// 会立刻在两处产生分叉，症状是「回收了别人的网络」或「自己的网络越积越多」。
func EvalNetworkName(taskID string) string {
	return evalNetworkName(taskID)
}

// NeedsEvalNetwork 报告「本次 serve 评测是否必须建立任务专属网络」。
//
// 只有 **serve 与被测程序都在容器里** 时才需要：
//   - 客户端在宿主：目标地址是已发布的 127.0.0.1:<HostPort>（不变量 C10-1），
//     本来就能通，再建一个网络纯属白增一个 docker 资源；
//   - 两侧都是本机进程：更不需要。
//
// 不在本函数处理「客户端在容器 + serve 在本机」：那个组合本来就不可达
// （B3-E1b 的决定性证据），已由 ResolveLoadTarget 显式拒绝。
// ★ 调用方不要用本函数判可达性——它只回答「要不要建网络」。
func NeedsEvalNetwork(runtimeEnv, clientEnv *Environment) bool {
	return effectiveKind(runtimeEnv) == EnvDocker && effectiveKind(clientEnv) == EnvDocker
}

// EnsureEvalNetwork 确保 <taskID> 对应的网络存在（幂等）。
//
// 命名：rsi-eval-<taskID 前 12 位，非法字符替换为 '-'，空则 'default'>。
// 实现：docker network inspect 成功即返回；失败才 docker network create。
//
// 幂等的必要性：同一候选的每次 serve 评测都会走这里（矩阵模式下还有多个 case），
// 而 `docker network create` 对同名网络直接报错；不先 inspect 就会把「已存在」
// 误判成「创建失败」，进而把整个候选跳过。
func EnsureEvalNetwork(ctx context.Context, taskID string) (*EvalNetwork, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	name := evalNetworkName(taskID)
	if out, err := runDocker(ctx, dockerInspectTimeout, "network", "inspect", name); err == nil {
		return &EvalNetwork{Name: name}, nil
	} else if isDockerDaemonUnavailable(strings.ToLower(out)) {
		return nil, fmt.Errorf("%w: %s", ErrDockerUnavailable, truncateOutput(out, 400))
	}

	out, err := runDocker(ctx, evalNetworkCreateTimeout, "network", "create", name)
	if err == nil {
		return &EvalNetwork{Name: name}, nil
	}
	// 并发创建竞态：另一个协程刚刚建好同名网络 → 视为成功。
	if isNetworkAlreadyExists(out) {
		return &EvalNetwork{Name: name}, nil
	}
	if isDockerDaemonUnavailable(strings.ToLower(out)) {
		return nil, fmt.Errorf("%w: %s", ErrDockerUnavailable, truncateOutput(out, 400))
	}
	return nil, fmt.Errorf("创建压测网络 %s 失败（同一任务的压测客户端与 serve 容器需要加入该网络才能互相访问）: %s",
		name, firstNonEmpty(truncateOutput(out, 400), err.Error()))
}

// Remove 删除网络（best effort：有容器连着时必然失败，只返回错误供调用方记 warn）。
//
// 网络已不存在视为成功：回收路径必须幂等，否则任务结束的清理会反复报错。
func (n *EvalNetwork) Remove(ctx context.Context) error {
	if n == nil {
		return nil
	}
	name := strings.TrimSpace(n.Name)
	if name == "" {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	out, err := runDocker(ctx, evalNetworkRmTimeout, "network", "rm", name)
	if err == nil || isNoSuchNetwork(out) {
		return nil
	}
	return fmt.Errorf("删除压测网络 %s 未成功（可能仍有容器连接；已记录告警，由孤儿回收按 TTL 兜底）: %s",
		name, firstNonEmpty(truncateOutput(out, 400), err.Error()))
}

// ReapEvalNetworks 回收孤儿网络（前缀 rsi-eval- + 无容器连接 + 创建时间超 TTL）。
//
// 三条判定必须**同时**满足，宁可漏收也不误杀活跃任务的网络：
//   - 前缀匹配：`docker network ls --filter name=` 是子串匹配，必须自己再校验一次前缀，
//     否则 `xrsi-eval-foo` 这类用户自建网络会被误删；
//   - 无容器连接：仍有容器连着说明任务可能在进行中（`docker network rm` 也会失败）；
//   - 超 TTL：创建时刻读不到（零值）时一律不删，与 serveExpired 的保守策略一致。
func ReapEvalNetworks(ctx context.Context, ttl time.Duration) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ttl <= 0 {
		ttl = evalNetworkReapDefaultTTL
	}
	out, err := runDocker(ctx, dockerInspectTimeout,
		"network", "ls", "--filter", "name="+evalNetworkPrefix, "--format", "{{.Name}}")
	if err != nil {
		return nil, fmt.Errorf("列举压测网络失败: %s", firstNonEmpty(truncateOutput(out, 400), err.Error()))
	}
	reaped := make([]string, 0, 2)
	now := time.Now()
	for _, line := range nonEmptyLines(out) {
		name := strings.TrimSpace(line)
		if !strings.HasPrefix(name, evalNetworkPrefix) {
			continue
		}
		containers, createdAt, ierr := inspectEvalNetwork(ctx, name)
		if ierr != nil {
			// 单个网络巡检失败不影响其余回收（可能正被并发删除）。
			continue
		}
		if containers > 0 {
			continue
		}
		if !serveExpired(createdAt, now, ttl) {
			continue
		}
		rmOut, rmErr := runDocker(ctx, evalNetworkRmTimeout, "network", "rm", name)
		if rmErr != nil && !isNoSuchNetwork(rmOut) {
			logServeWarn("回收压测网络 %s 失败: %s", name, firstNonEmpty(truncateOutput(rmOut, 200), rmErr.Error()))
			continue
		}
		reaped = append(reaped, name)
	}
	return reaped, nil
}

// inspectEvalNetwork 读取网络的「连接容器数」与「创建时刻」。
func inspectEvalNetwork(ctx context.Context, name string) (int, time.Time, error) {
	out, err := runDocker(ctx, dockerInspectTimeout, "network", "inspect", "-f", evalNetworkStateFormat, name)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("巡检压测网络 %s 失败: %s", name, firstNonEmpty(truncateOutput(out, 200), err.Error()))
	}
	parts := strings.SplitN(firstLine(out), "|", 2)
	containers, convErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	if convErr != nil {
		return 0, time.Time{}, fmt.Errorf("网络 %s 的容器数无法解析: %q", name, parts[0])
	}
	createdAt := time.Time{}
	if len(parts) > 1 {
		createdAt = parseDockerTimestamp(parts[1])
	}
	return containers, createdAt, nil
}

// parseDockerTimestamp 解析 docker 的时间戳（RFC3339 带纳秒；也兼容 unix 秒）。
//
// 解析失败返回零值——调用方（serveExpired）对零值的语义是「不删」，这是刻意的保守取舍。
func parseDockerTimestamp(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}
	}
	if secs, err := strconv.ParseInt(trimmed, 10, 64); err == nil && secs > 0 {
		return time.Unix(secs, 0)
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

// isNetworkAlreadyExists 判断输出是否表示网络已存在（并发创建的竞态处理）。
func isNetworkAlreadyExists(out string) bool {
	lowered := strings.ToLower(out)
	return strings.Contains(lowered, "already exists")
}

// isNoSuchNetwork 判断输出是否表示网络不存在（Remove / 回收的幂等依据）。
func isNoSuchNetwork(out string) bool {
	lowered := strings.ToLower(out)
	return strings.Contains(lowered, "no such network") || strings.Contains(lowered, "not found")
}

// ResolveLoadTarget 由 serve 句柄 + 客户端环境算出可达地址。
//
// 规则（与 Part B3 的结论一一对应）：
//
//	client 为 nil/local + serve 为 docker → 127.0.0.1:h.HostPort       （local-loopback）
//	client 为 nil/local + serve 为 local  → 127.0.0.1:h.Endpoint.port  （local-loopback）
//	client 为 docker    + serve 为 docker → h.Container.Name:port      （docker-network）
//	client 为 docker    + serve 为 local  → 错误（不可达，见 B3-E1b）
//	任一侧 remote                          → ErrRemoteUnsupported
func ResolveLoadTarget(h *ServeHandle, clientEnv *Environment) (LoadTarget, error) {
	if h == nil {
		return LoadTarget{}, errors.New("解析压测目标失败：serve 句柄为空")
	}
	clientKind := effectiveKind(clientEnv)
	serveKind := serveHandleKind(h)
	switch clientKind {
	case "", EnvLocal, EnvDocker:
	case EnvRemote:
		return LoadTarget{}, fmt.Errorf("%w：压测客户端环境不支持 remote（本轮未实现，无法在其上执行命令）", ErrRemoteUnsupported)
	default:
		return LoadTarget{}, fmt.Errorf("%w: %q", ErrUnknownEnvKind, clientKind)
	}
	switch serveKind {
	case EnvRemote:
		return LoadTarget{}, fmt.Errorf("%w：被测程序运行在 remote 环境，压测客户端无法从本平台访问", ErrRemoteUnsupported)
	case EnvDocker:
		return resolveDockerServeTarget(h, clientKind)
	case "", EnvLocal:
		return resolveLocalServeTarget(h, clientKind)
	default:
		return LoadTarget{}, fmt.Errorf("%w: %q", ErrUnknownEnvKind, serveKind)
	}
}

// resolveDockerServeTarget 解析「被测程序在容器里」的可达地址。
func resolveDockerServeTarget(h *ServeHandle, clientKind EnvKind) (LoadTarget, error) {
	if clientKind == EnvDocker {
		// 同一任务专属网络内，docker 内置 DNS 直接解析容器名（B3-E3 实测）。
		if h.Container == nil || strings.TrimSpace(h.Container.Name) == "" {
			return LoadTarget{}, errors.New("serve 容器名未知，无法在同一 docker 网络内按容器名直达；请确认 serve 句柄来自 StartServe")
		}
		port := serveEndpointPort(h)
		if port <= 0 {
			return LoadTarget{}, errors.New("serve 未声明容器内端口（Endpoint 为空），压测客户端无法确定目标端口；请让 Adapter 实现 ServeExposer 声明端口")
		}
		return newLoadTarget(h.Container.Name, port, LoadTargetModeDockerNetwork), nil
	}
	// 客户端在宿主：只能经已发布的 127.0.0.1 端口访问（不变量 C10-1 的唯一入口）。
	if h.Container == nil || h.Container.HostPort <= 0 {
		return LoadTarget{}, errors.New("serve 容器尚未发布宿主端口（-p 127.0.0.1::<cport>），宿主侧没有可达入口；请检查容器是否启动成功、Endpoint 是否声明了端口")
	}
	return newLoadTarget("127.0.0.1", h.Container.HostPort, LoadTargetModeLocalLoopback), nil
}

// resolveLocalServeTarget 解析「被测程序是宿主进程」的可达地址。
func resolveLocalServeTarget(h *ServeHandle, clientKind EnvKind) (LoadTarget, error) {
	if clientKind == EnvDocker {
		// 拒绝理由见文件头 B3-E1b：容器内没有宿主 loopback，host.docker.internal 在
		// Linux 原生 daemon 上会落到网关地址并得到 Connection refused（静默失效）。
		return LoadTarget{}, errors.New(
			"压测客户端在容器内无法访问宿主本地服务（容器内的 127.0.0.1 是它自己的网络命名空间）：请把客户端环境也设为 local，或把被测程序放进容器（runtime 配 docker）")
	}
	port := serveEndpointPort(h)
	if port <= 0 {
		return LoadTarget{}, errors.New("serve 目标未声明端口（Endpoint 为空），无法被外部压测；请让 Adapter 实现 ServeExposer 声明端口")
	}
	return newLoadTarget("127.0.0.1", port, LoadTargetModeLocalLoopback), nil
}

// serveHandleKind 返回 serve 句柄的环境类型（Kind 为空按 local 处理）。
func serveHandleKind(h *ServeHandle) EnvKind {
	if h == nil {
		return EnvLocal
	}
	if kind := EnvKind(strings.TrimSpace(string(h.Kind))); kind != "" {
		return kind
	}
	return EnvLocal
}

// serveEndpointPort 返回 serve 声明的容器内端口（未声明返回 0）。
func serveEndpointPort(h *ServeHandle) int {
	if h == nil || h.Endpoint == nil || h.Endpoint.ContainerPort <= 0 {
		return 0
	}
	return h.Endpoint.ContainerPort
}

// newLoadTarget 拼装 LoadTarget（BaseURL 只覆盖 HTTP 语义，非 HTTP 协议用 Host/Port）。
func newLoadTarget(host string, port int, mode string) LoadTarget {
	return LoadTarget{
		BaseURL: fmt.Sprintf("http://%s:%d", host, port),
		Host:    host,
		Port:    port,
		Mode:    mode,
	}
}

// LoadWindowRequest 一次压测窗口的执行请求。
type LoadWindowRequest struct {
	// Env 客户端环境（nil = 平台本机）。
	Env *Environment
	// WorkDir 宿主工程目录（docker 下作为默认挂载源）。
	WorkDir string
	// Plan 由 LoadDriver.BuildLoadPlan 产出。
	Plan *LoadPlan
	// Target 用于把 {{loadgen}} / {{target}} 占位符替换成实际值。
	Target LoadTarget
	// NetworkOverride 非空时覆盖 Env.Network（平台注入任务专属网络名）。
	NetworkOverride string
	// DurationSeconds 是本窗口的计划采样时长（秒）。
	//
	// 用途：Plan.Timeout <= 0 时按 Duration*3 + 30s 推导命令超时；同样也是
	// 调用方采样资源时应使用的窗口长度（SampleServeResources 的 window 参数）。
	// <= 0 表示未声明，命令超时回落 defaultLoadWindowTimeout（2 分钟）。
	DurationSeconds int
}

// loadWindowExecutor 覆盖 RunLoadWindow 使用的执行器（仅测试注入探针用；nil = 默认分派器）。
//
// 存在的理由：超时推导（Duration*3+30s）如果只靠纯函数单测，无法证明「推导结果真的
// 传到了执行层」——而这正是语义所在（推导对、但用了没传 = 等于没推导）。
// 生产路径恒为 nil，行为与直接调用 DefaultExecutor() 完全一致。
var loadWindowExecutor Executor

// windowExecutor 返回本次压测窗口使用的执行器。
func windowExecutor() Executor {
	if loadWindowExecutor != nil {
		return loadWindowExecutor
	}
	return DefaultExecutor()
}

// loadgenResolution 是一次 {{loadgen}} 解析的结果。
//
// 为什么不是「只返回一个字符串」：内置压测器的产物在**宿主**上，要在客户端容器里跑
// 就必须把它只读挂载进容器（/rsi/bin/rsi-loadgen）。把挂载和命令一起返回，
// 才能保证「命令里出现的路径」与「容器里实际存在的路径」不会各自漂移
// （只返回字符串时，挂载要由调用方另行安排，漏了就是 exit 127）。
type loadgenResolution struct {
	// Command 是 {{loadgen}} 的替换值（docker 下是容器内绝对路径，local 下是宿主路径）。
	Command string
	// Mounts 是需要追加到客户端环境的只读挂载（无产物 / local 时为空）。
	Mounts []EnvMount
}

// loadgenCommandResolver 解析 {{loadgen}} 占位符。
//
// 注入点：loadgen_artifact.go 在 init 里把它设成「按 client 平台挑产物 + sha256 校验 +
// 只读挂载」。为空时走 defaultLoadgenCommand（RSI_LOADGEN_BIN / 裸名），
// 保证「用户自备压测器」与单测场景可用。
//
// 约定：
//   - 返回 (*loadgenResolution, nil) = 正常；
//   - 返回 (nil, error) = **不可降级的失败**（如 sha256 不匹配，防篡改）；
//   - 「无可用产物」不是错误——注入实现应自己回落到 defaultLoadgenCommand。
var loadgenCommandResolver func(env *Environment, workDir string) (*loadgenResolution, error)

// resolveLoadgenCommand 返回 {{loadgen}} 的替换值（必要时附带只读挂载）。
func resolveLoadgenCommand(env *Environment, workDir string) (*loadgenResolution, error) {
	if loadgenCommandResolver != nil {
		return loadgenCommandResolver(env, workDir)
	}
	command, err := defaultLoadgenCommand(env, workDir)
	if err != nil {
		return nil, err
	}
	return &loadgenResolution{Command: command}, nil
}

// defaultLoadgenCommand 是无产物时的兜底取值：
//  1. 环境变量 RSI_LOADGEN_BIN（宿主路径经 EnvPath 转成容器内相对路径，
//     ★ 绝不把宿主绝对路径写进容器命令——见 container-serve-design.md Part F 第 1 条）；
//  2. 裸名 rsi-loadgen（依赖 client 镜像的 PATH 或本机 PATH）。
func defaultLoadgenCommand(env *Environment, workDir string) (string, error) {
	bin := strings.TrimSpace(os.Getenv("RSI_LOADGEN_BIN"))
	if bin == "" {
		return defaultLoadgenName, nil
	}
	path, ok := EnvPath(env, workDir, bin)
	if !ok {
		return "", fmt.Errorf(
			"压测客户端可执行文件 %s 不在工作目录 %s 之内，容器执行时不可见；请把它放进工程目录，或为该路径增加环境 Mounts",
			bin, workDir)
	}
	return path, nil
}

// envWithExtraMounts 返回「在 env 基础上追加挂载」的副本（绝不修改调用方的 Env 指针）。
//
// 为什么必须复制：Environment 指针常被 build / runtime / client 三个角色共享，
// 直接 append 会把压测产物挂载泄漏到别的环境里，且并发调用时会触发 data race。
// 容器目录已被用户显式挂载时以用户配置为准（不覆盖）。
func envWithExtraMounts(env *Environment, extra []EnvMount) *Environment {
	if len(extra) == 0 {
		return env
	}
	copied := Environment{}
	if env != nil {
		copied = *env
	}
	covered := make(map[string]bool, len(copied.Mounts)+len(extra))
	for _, m := range copied.Mounts {
		covered[path.Clean(m.ContainerPath)] = true
	}
	mounts := make([]EnvMount, 0, len(copied.Mounts)+len(extra))
	mounts = append(mounts, copied.Mounts...)
	for _, m := range extra {
		if strings.TrimSpace(m.ContainerPath) == "" || covered[path.Clean(m.ContainerPath)] {
			continue
		}
		mounts = append(mounts, m)
		covered[path.Clean(m.ContainerPath)] = true
	}
	copied.Mounts = mounts
	return &copied
}

// RunLoadWindow 在客户端环境执行一次压测窗口并解析指标。
//
// 语义：
//   - 用 Executor.Exec（每次一个新容器/新进程，零泄漏）；
//   - 只认最后一行 RSI_LOAD_RESULT: 前缀的 JSON；
//   - 协议缺失 / JSON 非法 / ExitCode != 0 → 返回 ErrLoadProtocol（带 stdout 末尾 2KB）。
//
// 退出码契约（T04 的 rsi-loadgen 实测，其它客户端应保持一致）：
//
//	0 = 产出了合法报告（即使 error_rate=1 也算正常完成）；
//	1 = 压测器自身失败；2 = 参数错误 —— 这两种情况 stdout 里**仍有**合法协议行，
//	    所以 ExitCode != 0 时先尝试解析该行，把客户端自报的 error 作为失败原因
//	    （否则用户只看到「exit code 1」，丢掉唯一可操作的信息）；
//	其它（如 127）= sh 找不到可执行文件 → 只可能是产物缺失 / PATH 配置错。
//
// ★ 不要断言 report.WindowSeconds == 计划时长：它报的是真实墙钟（可能比 -duration
// 最多多出一个单请求超时，默认 5s），也不要用它当分母做校验。
//
// 调用方须知：客户端**自报**失败（LoadReport.Error 非空而 ExitCode == 0）不属于协议错误，
// 本函数返回 (report, nil)；调用方按 report.Error 判「本窗口失败」并继续下一窗口
// （与 RunMatrix 的单用例失败语义一致），不要把它当作基础设施错误中止候选。
func RunLoadWindow(ctx context.Context, req LoadWindowRequest) (*LoadReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.Plan == nil {
		return nil, fmt.Errorf("%w：缺少压测计划（LoadPlan 为空）", ErrLoadProtocol)
	}
	command := strings.TrimSpace(req.Plan.Command)
	if command == "" {
		return nil, fmt.Errorf("%w：压测计划缺少命令（LoadPlan.Command 为空）", ErrLoadProtocol)
	}
	// {{loadgen}} 只在命令真的用到时才解析：
	// F-补5 的降级路径是「本平台没有产物 → 用 Adapter 自带命令」，那种命令里没有占位符，
	// 若仍无条件解析，产物选择器的一个「无产物」错误就会把本来能跑的窗口判成失败。
	clientEnv := req.Env
	if strings.Contains(command, LoadPlaceholderLoadgen) {
		resolution, lerr := resolveLoadgenCommand(req.Env, req.WorkDir)
		if lerr != nil {
			return nil, lerr
		}
		if len(resolution.Mounts) > 0 {
			// 产物在宿主上，必须只读挂进客户端容器，否则容器里那个路径不存在。
			clientEnv = envWithExtraMounts(req.Env, resolution.Mounts)
		}
		// ★ 替换只引入「容器内相对路径」与「http://host:port」，不会引入宿主绝对路径。
		command = strings.ReplaceAll(command, LoadPlaceholderLoadgen, resolution.Command)
	}
	command = strings.ReplaceAll(command, LoadPlaceholderTarget, req.Target.BaseURL)

	timeout := req.Plan.Timeout
	if timeout <= 0 {
		timeout = loadWindowTimeoutFor(req.DurationSeconds)
	}
	res, execErr := windowExecutor().Exec(ctx, ExecRequest{
		Env:             clientEnv,
		WorkDir:         req.WorkDir,
		Command:         command,
		Timeout:         timeout,
		EnvVars:         req.Plan.EnvVars,
		NetworkOverride: req.NetworkOverride,
	})
	output := ""
	exitCode := -1
	if res != nil {
		output = string(res.Output)
		exitCode = res.ExitCode
	}
	if execErr != nil || res == nil || exitCode != 0 {
		// 退出码非零时优先取协议行里的 error 字段（T04 在 exit=1/2 时仍会输出它）。
		if clientErr := clientReportedError(output, req.Plan.Protocol); clientErr != "" {
			return nil, fmt.Errorf("%w：压测客户端执行失败（exit=%d），客户端自报 %q；stdout 末尾 %d 字节：%s",
				ErrLoadProtocol, exitCode, clientErr, loadResultTailBytes, protocolTail(output, execErr))
		}
		return nil, fmt.Errorf("%w：压测客户端执行失败（exit=%d）：%s",
			ErrLoadProtocol, exitCode, protocolTail(output, execErr))
	}
	report, perr := parseLoadReportLine(output, req.Plan.Protocol)
	if perr != nil {
		return nil, fmt.Errorf("%w：%v；stdout 末尾 %d 字节：%s",
			ErrLoadProtocol, perr, loadResultTailBytes, protocolTail(output, nil))
	}
	mergePlanExtra(report, req.Plan.Extra)
	return report, nil
}

// mergePlanExtra 把驱动侧产生的补充指标并入报告（不覆盖客户端上报的同名键）。
//
// 典型用途：并发被 MaxLoadConcurrency 收敛时记 concurrency_clamped_from，
// 让「参数没生效」在指标里可见，而不是表现为「调大并发吞吐不涨」。
func mergePlanExtra(report *LoadReport, extra map[string]float64) {
	if report == nil || len(extra) == 0 {
		return
	}
	if report.Extra == nil {
		report.Extra = make(map[string]float64, len(extra))
	}
	for key, value := range extra {
		if _, exists := report.Extra[key]; exists {
			continue
		}
		report.Extra[key] = value
	}
}

// clientReportedError 尽力从输出里取出客户端自报的失败原因（取不到返回空串）。
//
// 只在「退出码非零」的诊断路径使用：解析失败/协议行缺失都不是这里要报的错，
// 真正的错因是退出码本身，本函数只是尽量别把可操作信息丢掉。
func clientReportedError(output, protocol string) string {
	report, err := parseLoadReportLine(output, protocol)
	if err != nil || report == nil {
		return ""
	}
	return strings.TrimSpace(report.Error)
}

// loadWindowTimeoutFor 由计划窗口时长推导命令超时：Duration*3 + 30s。
//
// 取值理由（设计 C2）：压测器在窗口到点后还要等在途请求收尾（最多一个单请求超时），
// 再加上容器冷启动（拉镜像 / 起进程）与输出落盘，3 倍窗口 + 30s 是实测够用的余量。
//
// ★ 声明了时长就**严格**按公式给：10s 窗口 → 60s 超时，不再抬到 2min。
//
//	超时窗口是「命令卡死」的判据，人为抬高会让卡死的窗口拖满整个候选的评测时长；
//	真正的短窗口（如 8s → 54s）也已覆盖冷启动，不需要额外下限。
//	DurationSeconds <= 0（调用方未声明）时才用 defaultLoadWindowTimeout（2min）兜底。
func loadWindowTimeoutFor(durationSeconds int) time.Duration {
	if durationSeconds <= 0 {
		return defaultLoadWindowTimeout
	}
	return time.Duration(durationSeconds)*time.Second*3 + 30*time.Second
}

// protocolTail 取 stdout 末尾便于排障的一段（无输出时退回错误文本）。
func protocolTail(output string, err error) string {
	tail := truncateOutput(tailBytes(output, loadResultTailBytes), loadResultTailBytes)
	if tail == "" {
		return errorText(err)
	}
	if err != nil {
		return tail + "（" + err.Error() + "）"
	}
	return tail
}

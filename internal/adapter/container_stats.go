package adapter

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// 本文件是 serve 容器的**资源采样**（平台侧采集，不信任客户端自报）。
//
// # 为什么必须由平台采
//
// 压测客户端与被测程序在不同容器（B1），客户端读不到 serve 的 cgroup；
// 若让客户端「报一下 CPU」，任何配置错误都会变成一组看起来很正常的假数据。
//
// # 为什么用 cgroup 计数器而不是 `docker stats`
//
// 真机实测（docs/design/serve-eval-design.md Part B4）：同一容器、同一负载下，
// `docker stats --no-stream` 的 CPUPerc 两次调用分别得到 205.06% 与 154.80%
// ——因为它是「与 daemon 上一次采样点的差分」，缓存间隔不确定，数值随调用时机漂移。
// 而 cgroup 的 `cpu.stat:usage_usec` 是**单调累计量**，两次读数之差即精确的 CPU 时间。
//
// # 有序降级链（F-补4 裁决，不允许跨级）
//
//	cgroup v2（cpu.stat / memory.current / memory.peak）
//	  ↓ 读失败（镜像里没有 /bin/cat，或目录结构不符）
//	cgroup v1（cpuacct.usage / memory.usage_in_bytes / memory.max_usage_in_bytes）
//	  ↓ 读失败
//	docker stats --no-stream（CPUPerc / MemUsage）→ Residual="docker_stats_degraded"
//	  ↓ 仍失败
//	不产出资源指标 → 返回错误（上层据此判「资源指标不可得」）
//
// 不允许从 cgroup 直接跳到「无指标」：docker stats 精度差但方向可用，
// 而「无指标」会让本来能出结果的候选全被约束判 INFEASIBLE。
//
// # 为什么在容器内执行 cat，而不是挂载宿主路径
//
// /sys/fs/cgroup 是**容器内视角**的 cgroup 文件系统（容器自己的 cgroup 子树被挂到
// /sys/fs/cgroup）；宿主的 /sys/fs/cgroup 上读不到容器内的计数器路径。

// 资源采样相关常量。
const (
	// cgroupV2CPUStatPath 是 cgroup v2 的 CPU 统计文件（容器内路径）。
	cgroupV2CPUStatPath = "/sys/fs/cgroup/cpu.stat"
	// cgroupV2MemCurrentPath 是 cgroup v2 的当前内存占用。
	cgroupV2MemCurrentPath = "/sys/fs/cgroup/memory.current"
	// cgroupV2MemPeakPath 是 cgroup v2 的内存水位（创建以来的最高值）。
	cgroupV2MemPeakPath = "/sys/fs/cgroup/memory.peak"
	// cgroupV1CPUUsagePath 是 cgroup v1 的累计 CPU 时间（纳秒）。
	cgroupV1CPUUsagePath = "/sys/fs/cgroup/cpuacct/cpuacct.usage"
	// cgroupV1MemCurrentPath 是 cgroup v1 的当前内存占用。
	cgroupV1MemCurrentPath = "/sys/fs/cgroup/memory/memory.usage_in_bytes"
	// cgroupV1MemPeakPath 是 cgroup v1 的内存水位。
	cgroupV1MemPeakPath = "/sys/fs/cgroup/memory/memory.max_usage_in_bytes"
	// dockerStatsFormat 是 docker stats 的输出模板（CPU 百分比 + 内存用量）。
	//
	// 只在降级路径使用：CPUPerc 会随调用时机漂移，不可用于打分（见文件头实测）。
	dockerStatsFormat = `{{.CPUPerc}}|{{.MemUsage}}`
	// defaultResourceWindow 是 window<=0 时的兜底采样时长。
	defaultResourceWindow = time.Second
)

// ResourceResidualDockerStats 是「降级到 docker stats」的留痕值。
//
// 平台把它原样传给上层（ServeRunSummary.ResourceSrc / 事件流），让用户知道
// 这批资源指标的可信度低于 cgroup 计数器，而不是让它静默混进打分。
const ResourceResidualDockerStats = "docker_stats_degraded"

// ServeResourceSample 是 serve 容器在一个时间窗口内的资源消耗。
//
// 零值语义：CPUSeconds / CPUCores 为 0 表示「取不到」，而不是「没消耗」——
// 调用方必须结合 Residual 与 error 判断，不要直接把 0 当成测量结果。
type ServeResourceSample struct {
	// CPUSeconds 是窗口内的 CPU 时间增量（秒）。
	CPUSeconds float64
	// CPUCores 是 CPUSeconds / 窗口秒数（相当于「平均占用了几核」）。
	CPUCores float64
	// MemoryPeakBytes 是窗口内观测到的内存水位（cgroup 的 memory.peak 是
	// 「cgroup 创建以来的最高值」，因此对长驻 serve 它包含预热期的峰值）。
	MemoryPeakBytes int64
	// MemoryPeakSinceBoot 标记 MemoryPeakBytes 的口径：true = 「cgroup 创建以来的水位」，
	// false = 「采样瞬间的即时值」（docker stats 降级路径）。
	//
	// ★ 为 true 时上层**不得**把它与其他候选的窗口峰值横向比较：容器启动峰值不同，
	// 这个数就不同，先跑的候选会天然吃亏——一旦拿它参与 Pareto 排序，
	// 资源维度会系统性地偏向「后跑 / 启动更省」的候选。它只能用于
	// 「本候选是否超限」这类绝对判定（例如 mem_limit 的 OOM 判定）。
	MemoryPeakSinceBoot bool
	// MemoryMeanBytes 是窗口起止两次采样的均值。
	//
	// cgroup 不提供「窗口内真实内存均值」，这里用起止均值近似；
	// 需要精确均值必须高频采样，成本远高于收益，故按设计 B4 的口径近似。
	MemoryMeanBytes int64
	// Residual 是降级留痕（cgroup 路径为空；降级到 docker stats 时为
	// ResourceResidualDockerStats）。上层据此 emit「数据可信度」告警。
	Residual string
}

// serveCounters 是一次计数器快照（内部类型，统一 v2 / v1 两种口径）。
type serveCounters struct {
	// cpuSeconds 是累计 CPU 时间（已从 usec / nsec 归一为秒）。
	cpuSeconds float64
	// memCurrent 是当前内存占用（字节）。
	memCurrent int64
	// memPeak 是内存水位（字节）。
	memPeak int64
}

// SampleServeResources 采样 serve 容器在 window 时长内的资源消耗。
//
// 调用方式：与压测窗口**并发**执行（一个 goroutine 发压、一个 goroutine 采资源），
// 窗口时长取与压测窗口一致的值。函数内部先读一次计数器基线，等待 window，
// 再读一次终值做差分；等待期间响应 ctx 取消。
//
// 降级链见文件头（cgroup v2 → v1 → docker stats → 错误），落点写进 Residual。
func SampleServeResources(ctx context.Context, h *ContainerHandle, window time.Duration) (*ServeResourceSample, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if h == nil {
		return nil, errors.New("采样 serve 容器资源失败：容器句柄为空")
	}
	if window <= 0 {
		window = defaultResourceWindow
	}
	rt, err := ContainerRuntimeFor(EnvDocker)
	if err != nil {
		return nil, err
	}

	// 一级：cgroup v2（现代 docker 默认）。
	sample, v2Err := sampleByCounters(ctx, rt, h, window, readCgroupV2Counters)
	if v2Err == nil {
		return sample, nil
	}
	// 容器已经不在了：后续降级一定同样失败，直接返回，免得把「容器消失」
	// 报成「资源指标不可得」而误导用户去查镜像。
	if errors.Is(v2Err, ErrContainerGone) {
		return nil, v2Err
	}

	// 二级：cgroup v1（老内核 / 老 docker）。
	sample, v1Err := sampleByCounters(ctx, rt, h, window, readCgroupV1Counters)
	if v1Err == nil {
		return sample, nil
	}
	if errors.Is(v1Err, ErrContainerGone) {
		return nil, v1Err
	}

	// 三级：docker stats（精度低，留痕）。
	sample, statsErr := sampleByDockerStats(ctx, h, window)
	if statsErr == nil {
		return sample, nil
	}
	if errors.Is(statsErr, ErrContainerGone) {
		return nil, statsErr
	}

	// 四级：全失败 → 返回错误，由上层决定「不产出资源指标」并 emit 事件。
	return nil, fmt.Errorf(
		"serve 容器 %s 的资源指标不可得（cgroup v2 / cgroup v1 / docker stats 全部失败）：cgroup v2: %v；cgroup v1: %v；docker stats: %v",
		h.target(), v2Err, v1Err, statsErr)
}

// sampleByCounters 用两次数值读数做差分（cgroup v2 / v1 共用流程）。
func sampleByCounters(ctx context.Context, rt ContainerRuntime, h *ContainerHandle, window time.Duration,
	read func(context.Context, ContainerRuntime, *ContainerHandle) (serveCounters, error)) (*ServeResourceSample, error) {
	begin, err := read(ctx, rt, h)
	if err != nil {
		return nil, err
	}
	if err := waitResourceWindow(ctx, window); err != nil {
		return nil, err
	}
	end, err := read(ctx, rt, h)
	if err != nil {
		return nil, err
	}
	return buildCounterSample(begin, end, window), nil
}

// buildCounterSample 由两次计数器快照算出样本。
func buildCounterSample(begin, end serveCounters, window time.Duration) *ServeResourceSample {
	seconds := window.Seconds()
	if seconds <= 0 {
		seconds = 1
	}
	cpuSeconds := end.cpuSeconds - begin.cpuSeconds
	if cpuSeconds < 0 {
		// 计数器回绕 / 容器被重建：保守归零，绝不把负数当「更省 CPU」送进打分。
		cpuSeconds = 0
	}
	peak := begin.memPeak
	if end.memPeak > peak {
		peak = end.memPeak
	}
	mean := (begin.memCurrent + end.memCurrent) / 2
	if mean < 0 {
		mean = 0
	}
	return &ServeResourceSample{
		CPUSeconds:      cpuSeconds,
		CPUCores:        cpuSeconds / seconds,
		MemoryPeakBytes: peak,
		MemoryMeanBytes: mean,
		// cgroup 的 memory.peak / max_usage_in_bytes 都是「cgroup 创建以来的水位」，
		// 必须显式标记口径，避免上层把它当窗口峰值横向比较。
		MemoryPeakSinceBoot: true,
		Residual:            "",
	}
}

// waitResourceWindow 等待采样窗口（响应 ctx 取消）。
func waitResourceWindow(ctx context.Context, window time.Duration) error {
	if window <= 0 {
		return nil
	}
	timer := time.NewTimer(window)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("资源采样窗口被取消（%s）：%w", window, ctx.Err())
	case <-timer.C:
		return nil
	}
}

// readCgroupV2Counters 读取 cgroup v2 的 cpu.stat / memory.current / memory.peak。
func readCgroupV2Counters(ctx context.Context, rt ContainerRuntime, h *ContainerHandle) (serveCounters, error) {
	statOut, err := execInServeText(ctx, rt, h, "cat", cgroupV2CPUStatPath)
	if err != nil {
		return serveCounters{}, fmt.Errorf("读取 %s 失败: %w", cgroupV2CPUStatPath, err)
	}
	usageUsec, err := parseCPUStatUsageUsec(statOut)
	if err != nil {
		return serveCounters{}, fmt.Errorf("解析 %s 失败: %w", cgroupV2CPUStatPath, err)
	}
	currentOut, err := execInServeText(ctx, rt, h, "cat", cgroupV2MemCurrentPath)
	if err != nil {
		return serveCounters{}, fmt.Errorf("读取 %s 失败: %w", cgroupV2MemCurrentPath, err)
	}
	memCurrent, err := parseCountBytes(currentOut)
	if err != nil {
		return serveCounters{}, fmt.Errorf("解析 %s 失败: %w", cgroupV2MemCurrentPath, err)
	}
	peakOut, err := execInServeText(ctx, rt, h, "cat", cgroupV2MemPeakPath)
	if err != nil {
		return serveCounters{}, fmt.Errorf("读取 %s 失败: %w", cgroupV2MemPeakPath, err)
	}
	memPeak, err := parseCountBytes(peakOut)
	if err != nil {
		return serveCounters{}, fmt.Errorf("解析 %s 失败: %w", cgroupV2MemPeakPath, err)
	}
	return serveCounters{cpuSeconds: float64(usageUsec) / 1e6, memCurrent: memCurrent, memPeak: memPeak}, nil
}

// readCgroupV1Counters 读取 cgroup v1 的 cpuacct.usage（纳秒）与内存计数。
func readCgroupV1Counters(ctx context.Context, rt ContainerRuntime, h *ContainerHandle) (serveCounters, error) {
	usageOut, err := execInServeText(ctx, rt, h, "cat", cgroupV1CPUUsagePath)
	if err != nil {
		return serveCounters{}, fmt.Errorf("读取 %s 失败: %w", cgroupV1CPUUsagePath, err)
	}
	usageNsec, err := parseCountBytes(usageOut)
	if err != nil {
		return serveCounters{}, fmt.Errorf("解析 %s 失败: %w", cgroupV1CPUUsagePath, err)
	}
	currentOut, err := execInServeText(ctx, rt, h, "cat", cgroupV1MemCurrentPath)
	if err != nil {
		return serveCounters{}, fmt.Errorf("读取 %s 失败: %w", cgroupV1MemCurrentPath, err)
	}
	memCurrent, err := parseCountBytes(currentOut)
	if err != nil {
		return serveCounters{}, fmt.Errorf("解析 %s 失败: %w", cgroupV1MemCurrentPath, err)
	}
	peakOut, err := execInServeText(ctx, rt, h, "cat", cgroupV1MemPeakPath)
	if err != nil {
		return serveCounters{}, fmt.Errorf("读取 %s 失败: %w", cgroupV1MemPeakPath, err)
	}
	memPeak, err := parseCountBytes(peakOut)
	if err != nil {
		return serveCounters{}, fmt.Errorf("解析 %s 失败: %w", cgroupV1MemPeakPath, err)
	}
	return serveCounters{cpuSeconds: float64(usageNsec) / 1e9, memCurrent: memCurrent, memPeak: memPeak}, nil
}

// sampleByDockerStats 降级路径：`docker stats --no-stream`（精度低，留痕）。
//
// 只调一次：CPUPerc 本身就是 daemon 采样间隔内的平均值，再取两次读数差分没有意义。
// CPUSeconds 由「百分比 × 窗口秒数」换算，等价于「窗口内平均占用 CPUPerc% 的一核」。
func sampleByDockerStats(ctx context.Context, h *ContainerHandle, window time.Duration) (*ServeResourceSample, error) {
	target := h.target()
	if target == "" {
		return nil, errors.New("容器句柄缺少 name / ID，无法读取 docker stats")
	}
	out, err := runDocker(ctx, dockerInspectTimeout,
		"stats", "--no-stream", "--format", dockerStatsFormat, target)
	if err != nil {
		if isNoSuchContainer(out) {
			return nil, fmt.Errorf("%w: %s", ErrContainerGone, target)
		}
		return nil, fmt.Errorf("docker stats %s 失败: %s", target, firstNonEmpty(truncateOutput(out, 200), err.Error()))
	}
	cores, memBytes, perr := parseDockerStatsLine(out)
	if perr != nil {
		return nil, perr
	}
	seconds := window.Seconds()
	if seconds <= 0 {
		seconds = 1
	}
	return &ServeResourceSample{
		CPUSeconds:      cores * seconds,
		CPUCores:        cores,
		MemoryPeakBytes: memBytes,
		MemoryMeanBytes: memBytes,
		// docker stats 给的是采样瞬间的用量，不是水位 → 与 cgroup 口径相反。
		MemoryPeakSinceBoot: false,
		Residual:            ResourceResidualDockerStats,
	}, nil
}

// parseDockerStatsLine 解析 `<CPUPerc>|<MemUsage>`（如 `50.00%|1.5MiB / 2GiB`）。
//
// CPUPerc 可能超过 100%（多核），直接除以 100 得到「占用的核数」。
func parseDockerStatsLine(out string) (cores float64, memBytes int64, err error) {
	line := firstLine(out)
	if line == "" {
		return 0, 0, errors.New("docker stats 无输出（无法取得资源指标）")
	}
	parts := strings.SplitN(line, "|", 2)
	if len(parts) < 2 {
		return 0, 0, fmt.Errorf("docker stats 输出格式不符（期望 `<cpu>|<mem>`）: %s", truncateOutput(line, 120))
	}
	cores, err = parseDockerPercent(parts[0])
	if err != nil {
		return 0, 0, err
	}
	memBytes, err = parseDockerMemUsage(parts[1])
	if err != nil {
		return 0, 0, err
	}
	return cores, memBytes, nil
}

// parseDockerPercent 解析 `50.00%` → 0.5（核）。
func parseDockerPercent(raw string) (float64, error) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimSuffix(trimmed, "%")
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == "" {
		return 0, fmt.Errorf("docker stats 的 CPU 百分比为空")
	}
	value, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, fmt.Errorf("docker stats 的 CPU 百分比无法解析（%q）: %w", raw, err)
	}
	if value < 0 {
		value = 0
	}
	return value / 100, nil
}

// parseDockerMemUsage 解析 `1.5MiB / 2GiB` → 已用字节数（取 '/' 前的部分）。
func parseDockerMemUsage(raw string) (int64, error) {
	used := strings.TrimSpace(raw)
	if idx := strings.Index(used, "/"); idx >= 0 {
		used = strings.TrimSpace(used[:idx])
	}
	if used == "" {
		return 0, fmt.Errorf("docker stats 的内存用量为空（原始值 %q）", raw)
	}
	return parseHumanBytes(used)
}

// memUnitFactors 是人类可读内存单位的换算表（docker stats 用小写 b / 大写 B 两种写法）。
var memUnitFactors = map[string]float64{
	"b":   1,
	"kb":  1000,
	"mb":  1000 * 1000,
	"gb":  1000 * 1000 * 1000,
	"kib": 1024,
	"mib": 1024 * 1024,
	"gib": 1024 * 1024 * 1024,
	"tib": 1024 * 1024 * 1024 * 1024,
}

// parseHumanBytes 解析 `896KiB` / `1.5MiB` / `2048` 这类写法为字节数。
func parseHumanBytes(raw string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, errors.New("内存用量为空")
	}
	// 找到数字部分与单位部分的边界。
	split := len(trimmed)
	for i, r := range trimmed {
		if (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '+' {
			continue
		}
		split = i
		break
	}
	numberPart := strings.TrimSpace(trimmed[:split])
	unitPart := strings.ToLower(strings.TrimSpace(trimmed[split:]))
	value, err := strconv.ParseFloat(numberPart, 64)
	if err != nil {
		return 0, fmt.Errorf("内存用量无法解析（%q）: %w", raw, err)
	}
	if unitPart == "" {
		unitPart = "b"
	}
	factor, ok := memUnitFactors[unitPart]
	if !ok {
		return 0, fmt.Errorf("内存单位无法识别（%q，原始值 %q）", unitPart, raw)
	}
	bytes := value * factor
	if bytes < 0 {
		return 0, nil
	}
	return int64(bytes), nil
}

// parseCPUStatUsageUsec 从 cpu.stat 里取 usage_usec 的值（单位：微秒）。
func parseCPUStatUsageUsec(raw string) (int64, error) {
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || fields[0] != "usage_usec" {
			continue
		}
		value, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("usage_usec 无法解析（%q）: %w", fields[1], err)
		}
		return value, nil
	}
	return 0, fmt.Errorf("cgroup cpu.stat 里没有 usage_usec 字段（内容前 120 字节: %q）", truncateOutput(raw, 120))
}

// parseCountBytes 解析单个整数计数器（cgroup 的 memory.current / *.usage 都是纯数字）。
func parseCountBytes(raw string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, errors.New("计数器输出为空")
	}
	// 只取首行的第一个字段：某些实现会在同一行带额外空白或注释。
	fields := strings.Fields(trimmed)
	value, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("计数器的值无法解析（%q）: %w", fields[0], err)
	}
	return value, nil
}

// execInServeText 在 serve 容器内执行一条命令并返回去空白后的输出。
func execInServeText(ctx context.Context, rt ContainerRuntime, h *ContainerHandle, cmd ...string) (string, error) {
	out, err := rt.ExecInServe(ctx, h, cmd)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

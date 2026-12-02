package adapter

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 本文件覆盖 T01 的 serve 资源采样（有序降级链，F-补4）：
//   - cgroup v2 可用 → 直接用，Residual 为空；
//   - v2 失败但 v1 成功 → 用 v1，Residual 仍为空（同属「精确计数器」档）；
//   - 两者都失败 → 降级 docker stats，Residual == "docker_stats_degraded"；
//   - 三级全失败 → 返回错误（上层据此判「资源指标不可得」，绝不产出假数据）。
//
// 以及 ExecInServe 的参数拼装与 ErrContainerGone 映射。
//
// 手法：RSI_DOCKER_BIN 指向假 docker 脚本，脚本按 RSI_FAKE_CGROUP_MODE 分档输出
// cgroup 计数器（用计数文件模拟「单调累计量」的两次读数），其余子命令按桩输出。

// fakeStatsDockerScript 是资源采样用的假 docker。
//
// 计数器语义：cpu.stat / cpuacct.usage 每读一次就让计数文件 +1，
// 于是「窗口起点」读到 n=1、「窗口终点」读到 n=2，差分恒定 → 断言可精确计算。
const fakeStatsDockerScript = `#!/bin/sh
log="${RSI_FAKE_DOCKER_LOG}"
if [ -n "$log" ]; then
  printf '%s\n' "$*" >> "$log"
fi
sub="$1"
shift
case "$sub" in
  exec)
    if [ -n "${RSI_FAKE_EXEC_ERR}" ]; then
      printf '%s\n' "${RSI_FAKE_EXEC_ERR}" >&2
      exit 1
    fi
    case "$*" in
      *cpu.stat*)
        if [ "${RSI_FAKE_CGROUP_MODE:-v2}" = "v2" ]; then
          n=$(cat "${RSI_FAKE_COUNTER}" 2>/dev/null || echo 0)
          n=$((n + 1))
          printf '%s' "$n" > "${RSI_FAKE_COUNTER}"
          printf 'usage_usec %s\n' $((n * 1000000))
          printf 'user_usec 10\nsystem_usec 20\nnr_periods 0\n'
          exit 0
        fi
        printf '%s\n' "cat: can't open '/sys/fs/cgroup/cpu.stat': No such file or directory" >&2
        exit 1
        ;;
      *memory.current*)
        n=$(cat "${RSI_FAKE_COUNTER}" 2>/dev/null || echo 1)
        printf '%s\n' $((n * 2000000))
        ;;
      *memory.peak*)
        printf '%s\n' "${RSI_FAKE_MEM_PEAK:-9000000}"
        ;;
      *cpuacct.usage*)
        if [ "${RSI_FAKE_CGROUP_MODE:-v2}" = "v1" ]; then
          n=$(cat "${RSI_FAKE_COUNTER}" 2>/dev/null || echo 0)
          n=$((n + 1))
          printf '%s' "$n" > "${RSI_FAKE_COUNTER}"
          printf '%s\n' $((n * 1000000000))
          exit 0
        fi
        printf '%s\n' "cat: can't open '/sys/fs/cgroup/cpuacct/cpuacct.usage': No such file or directory" >&2
        exit 1
        ;;
      *memory.usage_in_bytes*)
        n=$(cat "${RSI_FAKE_COUNTER}" 2>/dev/null || echo 1)
        printf '%s\n' $((n * 2000000))
        ;;
      *max_usage_in_bytes*)
        printf '%s\n' "${RSI_FAKE_MEM_PEAK_V1:-8000000}"
        ;;
      *)
        printf '%s\n' "cat: can't open: No such file or directory" >&2
        exit 1
        ;;
    esac
    ;;
  stats)
    if [ -n "${RSI_FAKE_STATS_OUT}" ]; then
      printf '%s\n' "${RSI_FAKE_STATS_OUT}"
      exit 0
    fi
    printf '%s\n' "Error response from daemon: stats failed" >&2
    exit 1
    ;;
esac
exit 0
`

// installFakeStatsDocker 安装假 docker 并返回参数日志路径（计数器文件已就绪）。
func installFakeStatsDocker(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "docker")
	if err := os.WriteFile(script, []byte(fakeStatsDockerScript), 0o755); err != nil {
		t.Fatalf("写入假 docker 脚本失败: %v", err)
	}
	logPath := filepath.Join(dir, "docker-args.log")
	counter := filepath.Join(dir, "counter")
	if err := os.WriteFile(counter, []byte("0"), 0o644); err != nil {
		t.Fatalf("初始化计数器失败: %v", err)
	}
	t.Setenv("RSI_DOCKER_BIN", script)
	t.Setenv("RSI_FAKE_DOCKER_LOG", logPath)
	t.Setenv("RSI_FAKE_COUNTER", counter)
	return logPath
}

// statsTestHandle 返回一个最小 serve 容器句柄。
func statsTestHandle() *ContainerHandle {
	return &ContainerHandle{Name: "rsi-serve-js-demo-4f2a1c8e", ID: "0123456789ab"}
}

// sampleWindowForTest 是测试用的采样窗口（够短以保持用例速度）。
const sampleWindowForTest = 200 * time.Millisecond

// TestSampleServeResources_CgroupV2 校验一级（cgroup v2）命中且不降级。
func TestSampleServeResources_CgroupV2(t *testing.T) {
	logPath := installFakeStatsDocker(t) // 默认 mode=v2

	sample, err := SampleServeResources(context.Background(), statsTestHandle(), sampleWindowForTest)
	if err != nil {
		t.Fatalf("cgroup v2 可用时应采样成功，实际错误: %v", err)
	}
	if sample.Residual != "" {
		t.Fatalf("精确计数器路径不应留降级标记，实际: %q", sample.Residual)
	}
	assertFloatNear(t, "CPUSeconds", sample.CPUSeconds, 1.0)
	assertFloatNear(t, "CPUCores", sample.CPUCores, 1.0/sampleWindowForTest.Seconds())
	if sample.MemoryPeakBytes != 9000000 {
		t.Fatalf("MemoryPeakBytes 应取 memory.peak，实际: %d", sample.MemoryPeakBytes)
	}
	if sample.MemoryMeanBytes != 3000000 {
		t.Fatalf("MemoryMeanBytes 应是起止两次采样的均值（2e6 与 4e6），实际: %d", sample.MemoryMeanBytes)
	}
	// cgroup 的 memory.peak 是「创建以来的水位」→ 必须显式标记，否则上层会把它
	// 当窗口峰值横向比较，导致 Pareto 资源维度系统性偏向后跑/启动更省的候选。
	if !sample.MemoryPeakSinceBoot {
		t.Fatalf("cgroup v2 的 MemoryPeakBytes 是创建以来水位，MemoryPeakSinceBoot 必须为 true")
	}
	// 一级命中时不得触碰 v1 路径与 docker stats（有序降级链「不许跨级」）。
	for _, sub := range []string{"cpuacct.usage", "memory.max_usage_in_bytes", "stats --no-stream"} {
		if hits := callsContaining(t, logPath, sub); len(hits) != 0 {
			t.Fatalf("v2 可用时不应读取 %s，实际调用: %v", sub, hits)
		}
	}
}

// TestSampleServeResources_CgroupV1Fallback 校验 v2 失败后只降一级到 v1。
func TestSampleServeResources_CgroupV1Fallback(t *testing.T) {
	logPath := installFakeStatsDocker(t)
	t.Setenv("RSI_FAKE_CGROUP_MODE", "v1")

	sample, err := SampleServeResources(context.Background(), statsTestHandle(), sampleWindowForTest)
	if err != nil {
		t.Fatalf("v1 可用时应采样成功，实际错误: %v", err)
	}
	if sample.Residual != "" {
		t.Fatalf("v1 仍是精确计数器，不应留降级标记，实际: %q", sample.Residual)
	}
	assertFloatNear(t, "CPUSeconds", sample.CPUSeconds, 1.0)
	if sample.MemoryPeakBytes != 8000000 {
		t.Fatalf("v1 应取 memory.max_usage_in_bytes，实际: %d", sample.MemoryPeakBytes)
	}
	if sample.MemoryMeanBytes != 3000000 {
		t.Fatalf("内存均值应为 3e6，实际: %d", sample.MemoryMeanBytes)
	}
	if !sample.MemoryPeakSinceBoot {
		t.Fatalf("cgroup v1 的 max_usage_in_bytes 同样是创建以来水位，MemoryPeakSinceBoot 必须为 true")
	}
	if hits := callsContaining(t, logPath, "stats --no-stream"); len(hits) != 0 {
		t.Fatalf("v1 成功时不应再降级到 docker stats，实际: %v", hits)
	}
}

// TestSampleServeResources_DockerStatsDegraded 校验两级 cgroup 都失败后降级并留痕。
func TestSampleServeResources_DockerStatsDegraded(t *testing.T) {
	installFakeStatsDocker(t)
	t.Setenv("RSI_FAKE_CGROUP_MODE", "none")
	t.Setenv("RSI_FAKE_STATS_OUT", "50.00%|1.5MiB / 2GiB")

	sample, err := SampleServeResources(context.Background(), statsTestHandle(), sampleWindowForTest)
	if err != nil {
		t.Fatalf("docker stats 可用时应降级成功，实际错误: %v", err)
	}
	if sample.Residual != ResourceResidualDockerStats {
		t.Fatalf("降级必须留痕 %q（上层据此 emit 精度告警），实际: %q", ResourceResidualDockerStats, sample.Residual)
	}
	assertFloatNear(t, "CPUCores", sample.CPUCores, 0.5)
	assertFloatNear(t, "CPUSeconds", sample.CPUSeconds, 0.5*sampleWindowForTest.Seconds())
	if sample.MemoryPeakBytes != 1572864 {
		t.Fatalf("1.5MiB 应换算为 1572864 字节，实际: %d", sample.MemoryPeakBytes)
	}
	if sample.MemoryMeanBytes != sample.MemoryPeakBytes {
		t.Fatalf("降级路径只有一次采样，峰值与均值应相同，实际: 峰值 %d 均值 %d",
			sample.MemoryPeakBytes, sample.MemoryMeanBytes)
	}
	// docker stats 给的是瞬时用量，不是水位 → 与 cgroup 口径相反，必须为 false。
	if sample.MemoryPeakSinceBoot {
		t.Fatalf("docker stats 降级路径的 MemoryPeakBytes 是瞬时值，MemoryPeakSinceBoot 必须为 false")
	}
}

// TestSampleServeResources_Unavailable 校验三级全失败时返回错误（绝不产出零值假数据）。
func TestSampleServeResources_Unavailable(t *testing.T) {
	installFakeStatsDocker(t)
	t.Setenv("RSI_FAKE_CGROUP_MODE", "none")
	// 不设置 RSI_FAKE_STATS_OUT：stats 分支以非零退出。

	sample, err := SampleServeResources(context.Background(), statsTestHandle(), sampleWindowForTest)
	if err == nil {
		t.Fatalf("三级全失败应返回错误，实际得到样本: %+v", sample)
	}
	if sample != nil {
		t.Fatalf("失败时不应返回半成品样本: %+v", sample)
	}
	for _, want := range []string{"资源指标不可得", "cgroup v2", "cgroup v1", "docker stats"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("错误信息应包含 %q 便于定位降级落点，实际: %v", want, err)
		}
	}
}

// TestSampleServeResources_ContainerGone 校验容器消失时直接返回 ErrContainerGone，
// 不再逐级降级（否则用户会被误导成「镜像不支持 cgroup」）。
func TestSampleServeResources_ContainerGone(t *testing.T) {
	installFakeStatsDocker(t)
	t.Setenv("RSI_FAKE_EXEC_ERR", "Error: No such container: rsi-serve-js-demo-4f2a1c8e")

	_, err := SampleServeResources(context.Background(), statsTestHandle(), 10*time.Millisecond)
	if !errors.Is(err, ErrContainerGone) {
		t.Fatalf("容器消失应返回 ErrContainerGone，实际: %v", err)
	}
}

// TestSampleServeResources_NilHandle 校验入参防御。
func TestSampleServeResources_NilHandle(t *testing.T) {
	if _, err := SampleServeResources(context.Background(), nil, time.Millisecond); err == nil {
		t.Fatalf("nil 句柄应返回错误")
	}
}

// TestSampleServeResources_DefaultsWindow 校验 window<=0 时用兜底窗口而不是除零。
func TestSampleServeResources_DefaultsWindow(t *testing.T) {
	installFakeStatsDocker(t)
	sample, err := SampleServeResources(context.Background(), statsTestHandle(), 0)
	if err != nil {
		t.Fatalf("应采样成功，实际错误: %v", err)
	}
	assertFloatNear(t, "CPUCores", sample.CPUCores, 1.0/defaultResourceWindow.Seconds())
}

// TestExecInServeArgs 校验 `docker exec <name> <cmd...>` 的参数拼装与输出透传。
func TestExecInServeArgs(t *testing.T) {
	logPath := installFakeStatsDocker(t) // mode=v2，cpu.stat 可读
	out, err := (DockerContainerRuntime{}).ExecInServe(context.Background(), statsTestHandle(),
		[]string{"cat", cgroupV2CPUStatPath})
	if err != nil {
		t.Fatalf("exec 应成功，实际错误: %v", err)
	}
	if !strings.Contains(out, "usage_usec") {
		t.Fatalf("应透传容器内输出，实际: %q", out)
	}
	calls := callsContaining(t, logPath, "exec")
	want := "exec rsi-serve-js-demo-4f2a1c8e cat " + cgroupV2CPUStatPath
	found := false
	for _, call := range calls {
		if call == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("参数应形如 %q，实际调用: %v", want, calls)
	}
}

// TestExecInServeContainerGone 校验容器不存在映射为 ErrContainerGone。
func TestExecInServeContainerGone(t *testing.T) {
	installFakeStatsDocker(t)
	t.Setenv("RSI_FAKE_EXEC_ERR", "Error: No such container: rsi-serve-js-demo-4f2a1c8e")
	_, err := (DockerContainerRuntime{}).ExecInServe(context.Background(), statsTestHandle(), []string{"cat", "/x"})
	if !errors.Is(err, ErrContainerGone) {
		t.Fatalf("应返回 ErrContainerGone（与 InspectServe 一致），实际: %v", err)
	}
}

// TestExecInServeRejectsEmptyArgs 校验入参防御（空句柄 / 空命令不得发 docker 调用）。
func TestExecInServeRejectsEmptyArgs(t *testing.T) {
	logPath := installFakeStatsDocker(t)
	rt := DockerContainerRuntime{}
	if _, err := rt.ExecInServe(context.Background(), nil, []string{"cat", "/x"}); err == nil {
		t.Fatalf("nil 句柄应返回错误")
	}
	if _, err := rt.ExecInServe(context.Background(), &ContainerHandle{}, []string{"cat", "/x"}); err == nil {
		t.Fatalf("缺少 name / ID 应返回错误")
	}
	if _, err := rt.ExecInServe(context.Background(), statsTestHandle(), nil); err == nil {
		t.Fatalf("空命令应返回错误")
	}
	if calls := dockerCallLog(t, logPath); len(calls) != 0 {
		t.Fatalf("入参非法时不应调用 docker，实际: %v", calls)
	}
}

// TestBuildCounterSampleClampsNegativeDelta 校验计数器回绕时保守归零。
func TestBuildCounterSampleClampsNegativeDelta(t *testing.T) {
	sample := buildCounterSample(
		serveCounters{cpuSeconds: 5, memCurrent: 100, memPeak: 200},
		serveCounters{cpuSeconds: 2, memCurrent: 50, memPeak: 150},
		time.Second)
	if sample.CPUSeconds != 0 || sample.CPUCores != 0 {
		t.Fatalf("计数器回绕应归零（绝不把负数当「更省 CPU」），实际: %+v", sample)
	}
	if sample.MemoryPeakBytes != 200 {
		t.Fatalf("内存水位应取两次读数的较大值，实际: %d", sample.MemoryPeakBytes)
	}
	if sample.MemoryMeanBytes != 75 {
		t.Fatalf("内存均值应为 (100+50)/2=75，实际: %d", sample.MemoryMeanBytes)
	}
}

// TestParseCPUStatUsageUsec 校验 cpu.stat 解析（只取 usage_usec）。
func TestParseCPUStatUsageUsec(t *testing.T) {
	value, err := parseCPUStatUsageUsec("usage_usec 6125680\nuser_usec 100\nsystem_usec 200\nnr_periods 0\n")
	if err != nil || value != 6125680 {
		t.Fatalf("应解析出 6125680，实际: (%d,%v)", value, err)
	}
	if _, err := parseCPUStatUsageUsec("user_usec 1\n"); err == nil {
		t.Fatalf("缺少 usage_usec 应报错")
	}
	if _, err := parseCPUStatUsageUsec("usage_usec abc\n"); err == nil {
		t.Fatalf("非法数值应报错")
	}
}

// TestParseCountBytes 校验纯数字计数器解析。
func TestParseCountBytes(t *testing.T) {
	if got, err := parseCountBytes("  1331200 \n"); err != nil || got != 1331200 {
		t.Fatalf("应解析出 1331200，实际: (%d,%v)", got, err)
	}
	if _, err := parseCountBytes(""); err == nil {
		t.Fatalf("空输出应报错")
	}
	if _, err := parseCountBytes("nope"); err == nil {
		t.Fatalf("非数字应报错")
	}
}

// TestParseDockerStatsLine 校验降级路径的输出解析。
func TestParseDockerStatsLine(t *testing.T) {
	cores, mem, err := parseDockerStatsLine("205.06%|896KiB / 15.66GiB")
	if err != nil {
		t.Fatalf("应解析成功，实际错误: %v", err)
	}
	assertFloatNear(t, "cores", cores, 2.0506)
	if mem != 896*1024 {
		t.Fatalf("896KiB 应换算为 %d 字节，实际: %d", 896*1024, mem)
	}
	if _, _, err := parseDockerStatsLine(""); err == nil {
		t.Fatalf("空输出应报错")
	}
	if _, _, err := parseDockerStatsLine("50.00%"); err == nil {
		t.Fatalf("缺少内存段应报错")
	}
	if _, _, err := parseDockerStatsLine("bad%|1MiB / 2GiB"); err == nil {
		t.Fatalf("非法百分比应报错")
	}
}

// TestParseHumanBytes 校验人类可读内存单位换算。
func TestParseHumanBytes(t *testing.T) {
	cases := map[string]int64{
		"2048":   2048,
		"1KiB":   1024,
		"1.5MiB": 1572864,
		"2GiB":   2 * 1024 * 1024 * 1024,
		"1MB":    1000 * 1000,
		"0B":     0,
	}
	for in, want := range cases {
		got, err := parseHumanBytes(in)
		if err != nil {
			t.Fatalf("parseHumanBytes(%q) 报错: %v", in, err)
		}
		if got != want {
			t.Fatalf("parseHumanBytes(%q) = %d，期望 %d", in, got, want)
		}
	}
	if _, err := parseHumanBytes("1ZiB"); err == nil {
		t.Fatalf("未知单位应报错")
	}
	if _, err := parseHumanBytes(""); err == nil {
		t.Fatalf("空串应报错")
	}
}

// assertFloatNear 断言浮点近似相等（避免二进制浮点误差导致的假失败）。
func assertFloatNear(t *testing.T, what string, got, want float64) {
	t.Helper()
	diff := got - want
	if diff < 0 {
		diff = -diff
	}
	if diff > 1e-6 {
		t.Fatalf("%s = %v，期望 %v", what, got, want)
	}
}

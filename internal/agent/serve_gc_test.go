package agent

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
)

// 本文件覆盖「任务结束回收 serve 容器」这个钩子（internal/agent/serve_gc.go）。
//
// 手法与其它 docker 相关单测一致：RSI_DOCKER_BIN 指向假 docker 脚本，
// 脚本把每次调用的参数追加落盘；需要时用 RSI_FAKE_DOCKER_FAIL=1 模拟 daemon 报错。
//
// 钉住的三条（对应 team-lead 的验收点）：
//  1. 回收时**按 TaskID 精确过滤**（`--filter label=rsi.task=<id>`），不误伤其他任务；
//  2. **非容器环境一次都不碰 docker**（local/remote 直接返回）；
//  3. 回收报错**不影响任务结果**：Run 返回的仍是业务错误（这里用「未发现可调参数」），
//     绝不是 docker 的错误。

// installFakeReapDocker 安装假 docker 脚本并返回参数日志路径。
//
// 脚本行为：
//   - 任何调用都把完整参数追加到 $RSI_FAKE_DOCKER_LOG（一行一次）；
//   - RSI_FAKE_DOCKER_FAIL=1 时一律 exit 1（模拟 daemon 故障）；
//   - ps 输出 $RSI_FAKE_PS_OUT、inspect 输出 $RSI_FAKE_INSPECT_OUT（`{{.ID}}|{{.Names}}` 与
//     `owner|created_at|task` 两条格式都由同一个 env 驱动，测试里按需设置）。
func installFakeReapDocker(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "docker")
	body := `#!/bin/sh
if [ -n "$RSI_FAKE_DOCKER_LOG" ]; then
  printf '=== %s\n' "$*" >> "$RSI_FAKE_DOCKER_LOG"
fi
if [ -n "$RSI_FAKE_DOCKER_FAIL" ]; then
  exit 1
fi
case "$1" in
  ps)
    if [ -n "$RSI_FAKE_PS_OUT" ]; then printf '%s\n' "$RSI_FAKE_PS_OUT"; fi
    ;;
  inspect)
    if [ -n "$RSI_FAKE_INSPECT_OUT" ]; then printf '%s\n' "$RSI_FAKE_INSPECT_OUT"; fi
    ;;
esac
exit 0
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("写入假 docker 脚本失败: %v", err)
	}
	logPath := filepath.Join(dir, "docker-args.log")
	t.Setenv("RSI_DOCKER_BIN", script)
	t.Setenv("RSI_FAKE_DOCKER_LOG", logPath)
	return logPath
}

// readFakeDockerLog 读取假 docker 的参数日志（文件不存在视为「一次都没调用」）。
func readFakeDockerLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("读取假 docker 日志失败: %v", err)
	}
	return string(data)
}

// deadChildPID 返回一个已退出子进程的 pid（用于伪造「owner 已死」的遗留容器）。
func deadChildPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatalf("启动辅助进程失败: %v", err)
	}
	pid := cmd.Process.Pid
	if err := cmd.Wait(); err != nil {
		t.Fatalf("等待辅助进程退出失败: %v", err)
	}
	return pid
}

// dockerRuntimeContext 返回「运行环境是容器」的调用上下文。
func dockerRuntimeContext(t *testing.T) *adapter.Context {
	t.Helper()
	return &adapter.Context{
		ProgramID: "go-demo",
		WorkDir:   t.TempDir(),
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "golang:1.22"},
		},
	}
}

// enabledGateway 返回一个「已启用」的模型网关（不发起任何请求，只为通过 Run 的 enabled 门禁）。
func enabledGateway() llm.Resolver {
	return llm.NewGateway(map[string]llm.Config{
		llm.RoleDefault: {BaseURL: "http://127.0.0.1:1/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI},
	})
}

// TestReapTaskServeFiltersByTaskID 证明回收按 TaskID 过滤，且真的执行了 rm -f。
func TestReapTaskServeFiltersByTaskID(t *testing.T) {
	logPath := installFakeReapDocker(t)
	host, err := os.Hostname()
	if err != nil {
		t.Fatalf("取 hostname 失败: %v", err)
	}
	// owner pid 已死 → shouldReapServe 判为孤儿 → 会被 rm -f。
	t.Setenv("RSI_FAKE_PS_OUT", "abc123def456|rsi-serve-go-demo-dead")
	t.Setenv("RSI_FAKE_INSPECT_OUT", host+"/"+strconv.Itoa(deadChildPID(t))+"|0|task-42")

	r := New(enabledGateway(), nil, nil, benchmark.Workload{}, benchmark.RunSpec{})
	r.SetTaskID("task-42")
	r.reapTaskServe(dockerRuntimeContext(t))

	log := readFakeDockerLog(t, logPath)
	if log == "" {
		t.Fatalf("容器环境下 reapTaskServe 没有调用 docker")
	}
	if !strings.Contains(log, "label=rsi.task=task-42") {
		t.Fatalf("回收没有按任务过滤（缺少 --filter label=rsi.task=task-42）:\n%s", log)
	}
	if !strings.Contains(log, "rm -f abc123def456") {
		t.Fatalf("owner pid 已死的容器没有被 rm -f:\n%s", log)
	}
}

// TestReapTaskServeSkipsDockerForNonContainerEnv 证明 local / remote / 无环境时不碰 docker。
func TestReapTaskServeSkipsDockerForNonContainerEnv(t *testing.T) {
	cases := []struct {
		name string
		actx *adapter.Context
	}{
		{name: "local", actx: &adapter.Context{ProgramID: "go-demo", WorkDir: t.TempDir(),
			Environments: &adapter.ProgramEnvironments{Runtime: &adapter.Environment{Kind: adapter.EnvLocal}}}},
		{name: "remote", actx: &adapter.Context{ProgramID: "go-demo", WorkDir: t.TempDir(),
			Environments: &adapter.ProgramEnvironments{Runtime: &adapter.Environment{Kind: adapter.EnvRemote}}}},
		{name: "未配置环境", actx: &adapter.Context{ProgramID: "go-demo", WorkDir: t.TempDir()}},
		{name: "nil ctx", actx: nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			logPath := installFakeReapDocker(t)
			r := New(enabledGateway(), nil, nil, benchmark.Workload{}, benchmark.RunSpec{})
			r.SetTaskID("task-9")
			r.reapTaskServe(c.actx)
			if log := readFakeDockerLog(t, logPath); log != "" {
				t.Fatalf("非容器环境不该调用 docker，实际:\n%s", log)
			}
		})
	}
}

// TestReapTaskServeNoTaskIDSkips 证明「无 TaskID 不做任务级回收」（避免全机扫描）。
func TestReapTaskServeNoTaskIDSkips(t *testing.T) {
	logPath := installFakeReapDocker(t)
	r := New(enabledGateway(), nil, nil, benchmark.Workload{}, benchmark.RunSpec{})
	r.reapTaskServe(dockerRuntimeContext(t))
	if log := readFakeDockerLog(t, logPath); log != "" {
		t.Fatalf("无 TaskID 时不该扫描（会看到其他任务的容器），实际:\n%s", log)
	}
}

// noParamAdapter 是一个「发现不到任何可调参数」的最小适配器。
//
// 用内嵌 adapter.Adapter（nil）满足接口的其余方法：Run 在 AnalyzeProgram 阶段只会调用
// Discover / Inspect / DiscoverParameters 三个，其余方法不会被触达；
// 而 ConfigRollbacker 等扩展接口不在 Adapter 方法集里，所以回滚断言会失败 → 视为无需回滚。
type noParamAdapter struct{ adapter.Adapter }

// Describe 返回最小能力声明。
func (noParamAdapter) Describe() *adapter.Manifest { return &adapter.Manifest{} }

// Discover 模拟「程序不可发现」。
func (noParamAdapter) Discover(*adapter.Context) (*adapter.Result, error) {
	return nil, errors.New("stub: 程序不可发现")
}

// Inspect 模拟「程序不可分析」。
func (noParamAdapter) Inspect(*adapter.Context) (*adapter.Result, error) {
	return nil, errors.New("stub: 程序不可分析")
}

// DiscoverParameters 返回空参数集，使 Run 在「未发现可调参数」处提前返回。
func (noParamAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

// TestReapTaskServeFailureDoesNotAffectTaskResult 证明「docker 回收报错不影响任务结果」。
//
// 手法：跑一次会在「未发现可调参数」提前返回的 Run（会触发全部 defer，包括回收钩子），
// 但把 docker 脚本设成一律 exit 1。断言：
//   - Run 返回的错误是业务错误「未发现可调参数」，**不是** docker 的错误；
//   - Report 为 nil（与没有回收钩子时一致）；
//   - 回收确实执行过（假 docker 被调用且带 rsi.task 过滤）。
func TestReapTaskServeFailureDoesNotAffectTaskResult(t *testing.T) {
	logPath := installFakeReapDocker(t)
	t.Setenv("RSI_FAKE_DOCKER_FAIL", "1")

	r := New(enabledGateway(), noParamAdapter{}, nil, benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-77"})
	report, err := r.Run(&optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}, dockerRuntimeContext(t))

	if err == nil || !strings.Contains(err.Error(), "未发现可调参数") {
		t.Fatalf("Run 应返回业务错误「未发现可调参数」（docker 回收错误不得顶替任务结果），实际: %v", err)
	}
	if report != nil {
		t.Fatalf("任务失败时 Report 应为 nil，实际: %+v", report)
	}
	log := readFakeDockerLog(t, logPath)
	if log == "" {
		t.Fatalf("回收钩子没有执行（假 docker 未被调用）")
	}
	if !strings.Contains(log, "label=rsi.task=task-77") {
		t.Fatalf("回收钩子没带上任务过滤（RunSpec.TaskID 回退失效）:\n%s", log)
	}
}

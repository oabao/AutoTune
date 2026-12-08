package controlplane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件钉住一个**回归缺口**：serve 容器回收必须发生在「两条执行路径的汇合点」。
//
// `Runner.execute` 有两条互斥路径：
//   - LLM 路径：`agent.New(...).Run(...)`（agent 内部有自己的 defer）
//   - 无模型回退路径：`optimizer.NewEngine(...).Run(...)` ← 默认部署走的就是这条
//
// 只在 agent 里做 defer 时，**没配模型就永远不回收 serve 容器**。本文件的用例构造
// `resolver == nil`（无模型）的 Runner 并跑一次 execute，断言回收确实发生 ——
// 如果只测 LLM 路径，这个缺口永远测不出来。

// installFakeGCDocker 安装假 docker 脚本并返回参数日志路径。
//
// 只做两件事：把每次调用参数追加落盘；`ps` 输出一条容器行、`inspect` 输出
// 「owner|created_at|task」三个标签（owner pid 由 RSI_FAKE_INSPECT_OUT 指定）。
func installFakeGCDocker(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "docker")
	body := `#!/bin/sh
if [ -n "$RSI_FAKE_DOCKER_LOG" ]; then
  printf '=== %s\n' "$*" >> "$RSI_FAKE_DOCKER_LOG"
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

// readFakeGCDockerLog 读取假 docker 参数日志（文件不存在 = 一次都没调用）。
func readFakeGCDockerLog(t *testing.T, path string) string {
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

// TestExecuteFallbackPathReapsServeContainers 证明**无模型回退路径**也会回收 serve 容器。
//
// 构造：`resolver == nil`（→ 走 optimizer.Engine 兜底），目标是非法 goal（minimize 为空）
// 让 Engine.Run 立刻返回错误 —— 这样用例既快又确定，而「err 早退」正是最容易漏掉回收的出口。
func TestExecuteFallbackPathReapsServeContainers(t *testing.T) {
	logPath := installFakeGCDocker(t)
	// owner pid 用 0（无法解析）→ 只按 TTL 判定；created_at=0 → 永不过期。
	// 这里只关心「回收被调用且带了任务过滤」，不关心是否真的删掉某个容器。
	t.Setenv("RSI_FAKE_PS_OUT", "abc123def456|rsi-serve-go-demo-gc")
	t.Setenv("RSI_FAKE_INSPECT_OUT", "other-host/12345|0|task-fallback-gc")

	const taskID = "task-fallback-gc"
	// 桩适配器注册表：go-demo 的 Language 是 "Go"，桩集合里的 go-adapter 声明
	// 同一个归一化语言，因此 Resolve 链路与真实集合完全同构（p1b-design §3.7）。
	reg := NewRegistryWithAdapters(t.TempDir(), filepath.Join(t.TempDir(), "go-demo"), stubAdapterRegistry(t))
	// 让 go-demo 的运行环境是容器 —— ReapServeContainers 只在容器环境下才会碰 docker。
	reg.SetProgramEnvironments("go-demo", &adapter.ProgramEnvironments{
		Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "golang:1.22"},
	})

	// resolver = nil → 无模型回退路径（optimizer.Engine）。
	r := NewRunner(reg, nil, nil, nil)
	task := &Task{TaskID: taskID, Status: "CREATED", Events: []AgentEvent{}}
	r.mu.Lock()
	r.tasks[taskID] = task
	r.brokers[taskID] = newEventBroker()
	r.mu.Unlock()

	// Goal.Minimize 为空 → Engine.Run 立刻返回「minimize 目标不能为空」。
	r.execute(task, CreateTaskRequest{ProgramID: "go-demo", Goal: Goal{}, Rounds: 1}, nil)

	log := readFakeGCDockerLog(t, logPath)
	if log == "" {
		t.Fatalf("无模型回退路径执行完之后没有发生任何 serve 容器回收（假 docker 一次都没被调用）")
	}
	if !strings.Contains(log, "label=rsi.task="+taskID) {
		t.Fatalf("回收调用没有带任务过滤（期望 --filter label=rsi.task=%s）:\n%s", taskID, log)
	}

	// 回收不得改变任务结果：任务仍应因业务错误失败，且错误是业务错误而不是 docker 错误。
	r.mu.RLock()
	st, errMsg := task.Status, task.Error
	r.mu.RUnlock()
	if st != "FAILED" {
		t.Fatalf("任务状态应为 FAILED（业务错误），实际 %q", st)
	}
	if !strings.Contains(errMsg, "minimize 目标不能为空") {
		t.Fatalf("失败原因应是业务错误「minimize 目标不能为空」，实际 %q", errMsg)
	}
}

// TestExecuteFallbackPathSkipsReapForLocalEnv 证明非容器环境下回退路径不碰 docker。
func TestExecuteFallbackPathSkipsReapForLocalEnv(t *testing.T) {
	logPath := installFakeGCDocker(t)
	const taskID = "task-local-gc"
	reg := NewRegistryWithAdapters(t.TempDir(), filepath.Join(t.TempDir(), "go-demo"), stubAdapterRegistry(t))

	r := NewRunner(reg, nil, nil, nil)
	task := &Task{TaskID: taskID, Status: "CREATED", Events: []AgentEvent{}}
	r.mu.Lock()
	r.tasks[taskID] = task
	r.brokers[taskID] = newEventBroker()
	r.mu.Unlock()

	r.execute(task, CreateTaskRequest{ProgramID: "go-demo", Goal: Goal{}, Rounds: 1}, nil)

	if log := readFakeGCDockerLog(t, logPath); log != "" {
		t.Fatalf("本机执行（无 Docker 运行环境）不该调用 docker，实际:\n%s", log)
	}
}

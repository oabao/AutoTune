package pulsar

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// 本文件提供 Pulsar 适配器内部的外部命令执行助手。
//
// 目标：把裸 `exec.Command` 统一替换为带超时的 `exec.CommandContext`，避免
// docker CLI（容器重启、容器内 pulsar-client 执行）卡住导致优化任务永久阻塞。
// docker 命令本身一般不 hang，但容器异常（daemon 无响应、容器处于 D 状态）时可能长时间阻塞，
// 因此给一个较宽松的超时（300s），只用于兜底而不影响正常流程。

// dockerTimeout 是 docker CLI 调用的超时（docker restart / docker exec）。
const dockerTimeout = 300 * time.Second

// runTool 带超时执行外部工具并返回合并输出（替代裸 exec.Command，避免永久阻塞）。
//
// dir 非空时作为工作目录；env 非 nil 时整体替换进程环境变量（与 exec.Cmd.Env 语义一致）。
// 超时后 ctx 取消会终止子进程，返回的错误包含「超时」字样，便于上层识别并给出明确提示。
func runTool(dir string, env []string, name string, args ...string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(context.Background(), dockerTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if env != nil {
		cmd.Env = env
	}
	out, err := cmd.CombinedOutput()
	if cctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("工具 %s 执行超时（%s）", name, dockerTimeout)
	}
	return out, err
}

package adapter

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// shellTimeout 是用户声明 shell 命令（BuildSpec 的构建/测试/验证命令与正确性校验命令）
// 的默认超时。
//
// 这些命令由用户自带，可能包含大项目编译、打包镜像等耗时操作，因此给一个较宽松的值；
// 但必须存在上限，否则命令卡死（等待交互输入、网络阻塞、死循环）会让整条优化链路永久阻塞。
const shellTimeout = 600 * time.Second

// RunShellCommand 在 workDir 下执行一条 shell 命令，返回合并输出。
//
// 用于执行用户在 BuildSpec 中声明的构建/测试/验证命令（D03 §3.3），
// 以及正确性契约中用户声明的校验命令（D06 §4.6）。
// 默认超时为 shellTimeout（600s），超时后强制终止子进程并返回含「超时」字样的错误。
func RunShellCommand(workDir, command string) ([]byte, error) {
	return RunShellCommandTimeout(workDir, command, shellTimeout)
}

// RunShellCommandTimeout 与 RunShellCommand 相同，但允许调用方指定超时。
//
// timeout <= 0 时回退到默认的 shellTimeout，避免误传导致命令被立即取消。
// workDir 为空白时使用当前进程工作目录；输出为 stdout 与 stderr 的合并结果。
// 超时后返回 `命令执行超时（<timeout>）` 形式的错误，调用方可用字符串包含「超时」判断。
func RunShellCommandTimeout(workDir, command string, timeout time.Duration) ([]byte, error) {
	if timeout <= 0 {
		timeout = shellTimeout
	}
	cctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "sh", "-c", command)
	if strings.TrimSpace(workDir) != "" {
		cmd.Dir = workDir
	}
	out, err := cmd.CombinedOutput()
	if cctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("命令执行超时（%s）: %s", timeout, strings.TrimSpace(command))
	}
	return out, err
}

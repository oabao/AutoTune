package adapter

import (
	"os/exec"
	"strings"
)

// RunShellCommand 在 workDir 下执行一条 shell 命令，返回合并输出。
//
// 用于执行用户在 BuildSpec 中声明的构建/测试/验证命令（D03 §3.3）。
func RunShellCommand(workDir, command string) ([]byte, error) {
	cmd := exec.Command("sh", "-c", command)
	if strings.TrimSpace(workDir) != "" {
		cmd.Dir = workDir
	}
	return cmd.CombinedOutput()
}

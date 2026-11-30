package sandbox

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRunSuccess(t *testing.T) {
	s := NewSandbox(Limits{TimeoutSeconds: 10})
	res, err := s.Run(context.Background(), "echo", []string{"hello"}, nil)
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if res.ExitCode != 0 {
		t.Errorf("exit code 应为 0，实际 %d", res.ExitCode)
	}
	if !strings.Contains(res.Stdout, "hello") {
		t.Errorf("stdout 应含 hello，实际 %q", res.Stdout)
	}
}

func TestRunNonZeroExit(t *testing.T) {
	s := NewSandbox(Limits{TimeoutSeconds: 10})
	res, err := s.Run(context.Background(), "sh", []string{"-c", "exit 3"}, nil)
	if err != nil {
		t.Fatalf("程序自身非零退出不应返回 error，实际: %v", err)
	}
	if res.ExitCode != 3 {
		t.Errorf("exit code 应为 3，实际 %d", res.ExitCode)
	}
}

func TestRunTimeout(t *testing.T) {
	s := NewSandbox(Limits{TimeoutSeconds: 1})
	res, err := s.Run(context.Background(), "sleep", []string{"10"}, nil)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("应返回 ErrTimeout，实际: %v", err)
	}
	if !res.TimedOut {
		t.Errorf("应标记 TimedOut")
	}
}

func TestRunCommandNotFound(t *testing.T) {
	s := NewSandbox(Limits{TimeoutSeconds: 10})
	if _, err := s.Run(context.Background(), "definitely-not-a-command-xyz", nil, nil); err == nil {
		t.Errorf("命令不存在应返回 error")
	}
}

func TestRunCollectsMetrics(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 不可用，跳过指标采集测试")
	}
	s := NewSandbox(Limits{TimeoutSeconds: 30})
	res, err := s.Run(context.Background(), "python3", []string{"-c", "sum(range(10000000))"}, nil)
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if res.CPUSeconds <= 0 {
		t.Errorf("应采集到 CPU 时间，实际 %v", res.CPUSeconds)
	}
	if res.MaxRSSKB <= 0 {
		t.Errorf("应采集到 MaxRSS，实际 %d", res.MaxRSSKB)
	}
}

func TestMemoryLimitExceeded(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 不可用，跳过内存限制测试")
	}
	s := NewSandbox(Limits{TimeoutSeconds: 30, MemoryLimitMB: 1})
	res, err := s.Run(context.Background(), "python3", []string{"-c", "x=[0]*10000000"}, nil)
	if !errors.Is(err, ErrMemoryExceeded) {
		t.Fatalf("应返回 ErrMemoryExceeded，实际 err=%v", err)
	}
	if res.MaxRSSKB <= 1024 {
		t.Errorf("检测式限制应基于真实 MaxRSS，实际 %d KB", res.MaxRSSKB)
	}
}

// B2 修复回归：timeout 必须能终止持有管道写端的孙进程，且快速返回。
func TestRunTimeoutKillsChildProcesses(t *testing.T) {
	s := NewSandbox(Limits{TimeoutSeconds: 1})
	start := time.Now()
	res, err := s.Run(context.Background(), "sh", []string{"-c", "sleep 30 & sleep 30 & wait"}, nil)
	elapsed := time.Since(start)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("应返回 ErrTimeout，实际: %v", err)
	}
	if !res.TimedOut {
		t.Errorf("应标记 TimedOut")
	}
	if elapsed > 5*time.Second {
		t.Errorf("timeout 应快速返回（<5s），实际 %v", elapsed)
	}
}

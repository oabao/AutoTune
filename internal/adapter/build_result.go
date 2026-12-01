package adapter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
)

// BuildArtifact 是构建产物（二进制 / 字节码等）的描述（D03 §6.2 Step 4「Binary Artifact + Artifact Hash」）。
type BuildArtifact struct {
	Path string `json:"path"`
	Hash string `json:"hash,omitempty"`
	Size int64  `json:"size,omitempty"`
}

// BuildResult 是构建的结构化结果（D03 §6.2 Step 4：
// Build Status / Build Log / Binary Artifact / Dependency Manifest / Build Duration / Artifact Hash）。
// StaticCheck 是静态检查/安全检查的输出（D03 §6.2 Step 5），非空表示有警告或已执行。
type BuildResult struct {
	Status       string          `json:"status"`
	Log          string          `json:"log,omitempty"`
	DurationMs   int64           `json:"duration_ms,omitempty"`
	Artifacts    []BuildArtifact `json:"artifacts,omitempty"`
	Dependencies []string        `json:"dependencies,omitempty"`
	StaticCheck  string          `json:"static_check,omitempty"`
}

// ComputeArtifact 计算制品文件的哈希（sha256）与大小，返回 BuildArtifact。
func ComputeArtifact(path string) BuildArtifact {
	a := BuildArtifact{Path: path}
	b, err := os.ReadFile(path)
	if err != nil {
		return a
	}
	h := sha256.Sum256(b)
	a.Hash = hex.EncodeToString(h[:])
	a.Size = int64(len(b))
	return a
}

// RunStaticCheck 执行静态检查命令（D03 §6.2 Step 5），返回输出；空命令返回空串。
//
// 固定走本地执行，保持历史行为；需要指定编译环境时使用 RunStaticCheckIn。
func RunStaticCheck(workDir, command string) string {
	return runStaticCheckInEnv(nil, workDir, command, 0)
}

// RunStaticCheckIn 在指定环境中执行静态检查命令（D03 §6.2 Step 5），返回输出；空命令返回空串。
//
// env 为 nil 时本地执行；timeoutSeconds <= 0 时使用默认超时（600s）。
// 静态检查失败不会中断构建，只在结果中记录（静态检查是告警级信息）。
func RunStaticCheckIn(env *Environment, workDir, command string, timeoutSeconds int) string {
	return runStaticCheckInEnv(env, workDir, command, timeoutSeconds)
}

// runStaticCheckInEnv 是 RunStaticCheck / RunStaticCheckIn 的共同实现。
func runStaticCheckInEnv(env *Environment, workDir, command string, timeoutSeconds int) string {
	if strings.TrimSpace(command) == "" {
		return ""
	}
	out, err := RunSpecified(context.Background(), env, workDir, command, timeoutSeconds)
	s := strings.TrimSpace(string(out))
	if err != nil {
		s = "静态检查失败: " + err.Error() + "\n" + s
	}
	return s
}

package adapter

import (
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
func RunStaticCheck(workDir, command string) string {
	if strings.TrimSpace(command) == "" {
		return ""
	}
	out, err := RunShellCommand(workDir, command)
	s := strings.TrimSpace(string(out))
	if err != nil {
		s = "静态检查失败: " + err.Error() + "\n" + s
	}
	return s
}

package remote

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// tarFile 是 tar.gz 内的一个普通文件条目。
type tarFile struct {
	data []byte
	mode int64
}

// writeTarGz 将 files 打包为 tar.gz 写到 path。
func writeTarGz(t *testing.T, path string, files map[string]tarFile) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, f := range files {
		mode := f.mode
		if mode == 0 {
			mode = 0o644
		}
		if err := tw.WriteHeader(&tar.Header{
			Name:     name,
			Mode:     mode,
			Size:     int64(len(f.data)),
			Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatalf("写 tar 头失败: %v", err)
		}
		if _, err := tw.Write(f.data); err != nil {
			t.Fatalf("写 tar 内容失败: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("关闭 tar 失败: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("关闭 gzip 失败: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("写制品失败: %v", err)
	}
}

// goBin 定位 Go 工具链（优先 RSI_GO_BIN，其次本地 toolchain，最后系统 go）。
func goBin() string {
	if p := os.Getenv("RSI_GO_BIN"); p != "" {
		return p
	}
	if home := os.Getenv("HOME"); home != "" {
		cand := filepath.Join(home, "rsi-toolchain/go/bin/go")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "go"
}

// buildTestPlugin 编译 testdata/plugin 为可执行二进制，返回路径。
func buildTestPlugin(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "plugin")
	cmd := exec.Command(goBin(), "build", "-o", bin, "rsi-platform/internal/adapter/remote/testdata/plugin")
	cmd.Env = append(os.Environ(),
		"CGO_ENABLED=0",
		"GOTOOLCHAIN=local",
		"GOPROXY=https://goproxy.cn,direct",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("构建测试插件失败: %v\n%s", err, out)
	}
	return bin
}

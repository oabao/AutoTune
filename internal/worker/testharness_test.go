package worker_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// 跨进程集成测试工具：构建 rsi-worker / go-demo / rsi-slow 二进制，供真实 OS 进程启动。

type binaries struct {
	workerBin string
	demoBin   string
	slowBin   string
}

var (
	binOnce sync.Once
	binDir  string
	binErr  error
)

// buildTestBinaries 构建一次并复用（同包测试串行执行）。
func buildTestBinaries(t *testing.T) *binaries {
	t.Helper()
	binOnce.Do(func() {
		dir, err := os.MkdirTemp("", "rsi-worker-e2e-")
		if err != nil {
			binErr = err
			return
		}
		root := moduleRoot()
		gobin := goBin()
		workerBin := filepath.Join(dir, "rsi-worker")
		demoBin := filepath.Join(dir, "go-demo")
		slowBin := filepath.Join(dir, "rsi-slow")

		if err := goBuild(gobin, root, "./cmd/rsi-worker", workerBin); err != nil {
			binErr = err
			return
		}
		if err := goBuild(gobin, root, "./examples/go-demo", demoBin); err != nil {
			binErr = err
			return
		}
		slowSrc := filepath.Join(dir, "slow_main.go")
		if err := os.WriteFile(slowSrc, []byte(slowDemoSrc), 0o644); err != nil {
			binErr = err
			return
		}
		if err := goBuildFile(gobin, dir, "slow_main.go", slowBin); err != nil {
			binErr = err
			return
		}
		binDir = dir
	})
	if binErr != nil {
		t.Fatalf("构建测试二进制失败: %v", binErr)
	}
	return &binaries{
		workerBin: filepath.Join(binDir, "rsi-worker"),
		demoBin:   filepath.Join(binDir, "go-demo"),
		slowBin:   filepath.Join(binDir, "rsi-slow"),
	}
}

// slowDemoSrc 是一个 go-demo 兼容的慢速目标程序：bench 模式按 RSI_SLOW_SECONDS 休眠，
// 输出与 go-demo 相同结构（demoResult）的 JSON。用于可靠地制造「执行中」窗口以验证故障接管。
const slowDemoSrc = `package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"time"
)

func main() {
	mode := flag.String("mode", "once", "")
	flag.Parse()
	if *mode == "bench" {
		seconds := 1.0
		if v := os.Getenv("RSI_SLOW_SECONDS"); v != "" {
			if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
				seconds = n
			}
		}
		time.Sleep(time.Duration(seconds * float64(time.Second)))
	}
	out := map[string]interface{}{
		"status": "ok", "throughput": 100.0, "latency_ms": 1.0,
		"cpu_seconds": 0.01, "memory_bytes": 1024, "checksum": "deadbeef",
		"correctness": true, "workers": 1, "buffer_size": 0, "size": 1,
	}
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
}
`

func goBuild(gobin, dir, pkg, out string) error {
	cmd := exec.Command(gobin, "build", "-o", out, pkg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOPROXY=https://goproxy.cn,direct")
	if outb, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s: %v\n%s", pkg, err, outb)
	}
	return nil
}

func goBuildFile(gobin, dir, src, out string) error {
	cmd := exec.Command(gobin, "build", "-o", out, src)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GO111MODULE=off")
	if outb, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s: %v\n%s", src, err, outb)
	}
	return nil
}

func goBin() string {
	if p := os.Getenv("RSI_GO_BIN"); p != "" {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		cand := filepath.Join(home, "rsi-toolchain", "go", "bin", "go")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "go"
}

func moduleRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return wd
		}
	}
}

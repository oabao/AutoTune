// rsi-worker：实验执行 Worker 独立二进制。
//
// 通过 HTTP 向平台控制面注册/心跳/领任务（claim），在自身进程内复用
// adapter/benchmark/sandbox 执行原语真实执行 benchmark，再回传结果。
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"log"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/worker"
)

func main() {
	var (
		server   = flag.String("server", "http://127.0.0.1:8088", "平台控制面地址")
		workerID = flag.String("worker-id", "", "worker 唯一标识（默认 hostname-<随机>）")
		token    = flag.String("token", "", "共享 worker token（X-Worker-Token，默认取 RSI_WORKER_TOKEN）")
		caps     = flag.String("capabilities", "", "逗号分隔能力（默认内置语言 + remote_exec）")
		hb       = flag.Duration("heartbeat-interval", 10*time.Second, "心跳间隔")
		poll     = flag.Duration("poll-interval", 2*time.Second, "claim 轮询间隔")
	)
	flag.Parse()

	if *workerID == "" {
		host, err := os.Hostname()
		if err != nil || host == "" {
			host = "worker"
		}
		*workerID = host + "-" + shortID()
	}
	if *token == "" {
		*token = os.Getenv("RSI_WORKER_TOKEN")
	}

	areg := bootstrap.Builtins()
	capabilities := defaultCapabilities(areg)
	if strings.TrimSpace(*caps) != "" {
		capabilities = splitCSV(*caps)
	}
	if !hasCapability(capabilities, worker.CapRemoteExec) {
		capabilities = append(capabilities, worker.CapRemoteExec)
	}

	n := runtime.NumCPU()
	cfg := worker.AgentConfig{
		ServerURL:         strings.TrimRight(*server, "/"),
		WorkerID:          *workerID,
		Token:             *token,
		Resources:         worker.Resources{CPUTotal: n, CPUAvailable: n, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
		Capabilities:      capabilities,
		Labels:            map[string]string{"host": *workerID, "transport": "http"},
		HeartbeatInterval: *hb,
		PollInterval:      *poll,
		ResolveAdapter:    areg.Get,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		<-stop
		log.Printf("[worker %s] 收到关停信号", *workerID)
		cancel()
	}()

	agent := worker.NewAgent(cfg)
	if err := agent.Run(ctx); err != nil {
		log.Fatalf("worker 退出: %v", err)
	}
}

// defaultCapabilities 从内置 adapter manifest 收集支持语言（去重），作为默认能力。
func defaultCapabilities(areg *adapter.Registry) []string {
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, m := range areg.List() {
		for _, l := range m.SupportedLanguages {
			c := adapter.CanonicalLanguage(l)
			if c != "" && !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func hasCapability(caps []string, want string) bool {
	for _, c := range caps {
		if c == want {
			return true
		}
	}
	return false
}

func shortID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// go-demo 是 RSI 平台的通用 Go 示例程序（P2-04）。
//
// 它作为一个可重复、可配置、可验证的目标程序，用于验证 RSI 的端到端自动调优能力。
// 能力（对应 D03 §13 的 my-service）：
//   - 参数配置：worker_threads、buffer_size、mode（命令行 flag + 环境变量覆盖）。
//   - 可重复工作负载：确定性输入 + 并行求和，输出确定性 checksum。
//   - 正确性验证：并发求和结果必须等于解析解，输出 correctness 布尔。
//   - 运行指标：throughput（ops/sec）、latency_ms（stdout JSON）。
//   - 启动/停止：-mode=serve 常驻、-mode=once 单次。
//   - 版本识别：-version。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// 版本号（供 Adapter 做版本识别）。
const version = "1.0.0"

// Result 是单次负载运行的结构化结果（stdout JSON，供 Adapter 解析）。
type Result struct {
	Status      string  `json:"status"`
	Throughput  float64 `json:"throughput"`   // ops/sec
	LatencyMs   float64 `json:"latency_ms"`   // 总耗时毫秒
	CPUSeconds  float64 `json:"cpu_seconds"`  // 本次负载消耗的 CPU 时间（秒）
	MemoryBytes int64   `json:"memory_bytes"` // 本次负载累计分配的堆内存（字节）
	Checksum    string  `json:"checksum"`     // 结果哈希（确定性）
	Correctness bool    `json:"correctness"`  // 并发结果是否等于解析解
	Workers     int     `json:"workers"`
	BufferSize  int     `json:"buffer_size"`
	Size        int     `json:"size"`
}

func main() {
	var (
		mode    = flag.String("mode", "once", "once / bench / serve")
		workers = flag.Int("workers", 4, "worker thread count")
		buffer  = flag.Int("buffer", 0, "channel buffer size")
		size    = flag.Int("size", 1000000, "workload data size")
		profile = flag.String("profile", "", "cpu profile 输出路径（供 Adapter 热点定位）")
		ver     = flag.Bool("version", false, "print version")
	)
	flag.Parse()

	if *ver {
		fmt.Println("go-demo " + version)
		return
	}

	// 环境变量覆盖 flag（供 Adapter 通过 ApplyConfiguration 注入）。
	*workers = envInt("GODEMO_WORKERS", *workers)
	*buffer = envInt("GODEMO_BUFFER", *buffer)
	*size = envInt("GODEMO_SIZE", *size)

	// CPU Profile 采集（供 Adapter 做 Profile 驱动的热点定位，D03 §10.4）。
	if *profile != "" {
		f, err := os.Create(*profile)
		if err == nil {
			_ = pprof.StartCPUProfile(f)
			defer func() {
				pprof.StopCPUProfile()
				_ = f.Close()
			}()
		}
	}

	switch *mode {
	case "serve":
		serve(*workers)
	case "bench":
		emit(runBenchmark(*workers, *buffer, *size))
	default:
		emit(runOnce(*workers, *buffer, *size))
	}
}

// runOnce 执行一次可重复工作负载并返回结构化结果。
func runOnce(workers, bufferSize, size int) Result {
	if size <= 0 {
		return Result{
			Status:      "error",
			Correctness: false,
			Workers:     workers,
			BufferSize:  bufferSize,
			Size:        size,
		}
	}
	cpuBefore := cpuSeconds()
	var memBefore runtime.MemStats
	runtime.ReadMemStats(&memBefore)

	start := time.Now()
	sum := parallelSum(size, workers, bufferSize)
	elapsed := time.Since(start)

	cpuAfter := cpuSeconds()
	var memAfter runtime.MemStats
	runtime.ReadMemStats(&memAfter)

	// 解析解：0 + 1 + ... + (size-1) = size*(size-1)/2。
	expected := int64(size) * int64(size-1) / 2
	correct := sum == expected

	return Result{
		Status:      "ok",
		Throughput:  float64(size) / elapsed.Seconds(),
		LatencyMs:   float64(elapsed.Microseconds()) / 1000.0,
		CPUSeconds:  cpuAfter - cpuBefore,
		MemoryBytes: int64(memAfter.TotalAlloc) - int64(memBefore.TotalAlloc),
		Checksum:    checksumOf(sum),
		Correctness: correct,
		Workers:     workers,
		BufferSize:  bufferSize,
		Size:        size,
	}
}

// cpuSeconds 返回当前进程累计消耗的用户态 + 内核态 CPU 时间（秒）。
func cpuSeconds() float64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return timevalSeconds(ru.Utime) + timevalSeconds(ru.Stime)
}

func timevalSeconds(tv syscall.Timeval) float64 {
	return float64(tv.Sec) + float64(tv.Usec)/1e6
}

// parallelSum 将 [0, size) 的求和任务分片到 workers 个 goroutine 并行执行，
// 结果通过缓冲大小为 bufferSize 的 channel 汇总。
//
// 这是真实的可并发负载：worker 数量与 channel 缓冲大小会影响并发调度性能，
// 若存在数据竞争或丢失，最终 sum 会偏离解析解，从而被正确性检查捕获。
func parallelSum(size, workers, bufferSize int) int64 {
	if size <= 0 {
		return 0
	}
	if workers <= 0 {
		workers = 1
	}
	if workers > size {
		workers = size
	}
	chunk := size / workers
	results := make(chan int64, bufferSize+1)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		start := w * chunk
		end := start + chunk
		if w == workers-1 {
			end = size
		}
		wg.Add(1)
		go func(s, e int) {
			defer wg.Done()
			var local int64
			for i := s; i < e; i++ {
				local += int64(i)
			}
			results <- local
		}(start, end)
	}
	go func() {
		wg.Wait()
		close(results)
	}()

	var sum int64
	for v := range results {
		sum += v
	}
	return sum
}

// checksumOf 计算结果的确定性哈希。
func checksumOf(sum int64) string {
	h := sha256.Sum256([]byte(strconv.FormatInt(sum, 10)))
	return hex.EncodeToString(h[:8])
}

// runBenchmark 多次运行负载并输出平均指标（供 Benchmark 使用）。
//
// 返回的 CPU/Memory 为多次运行的平均值，correctness 为所有迭代的 AND（任一迭代
// 正确性失败则整体失败），checksum 为确定性结果（各迭代应一致）。
func runBenchmark(workers, bufferSize, size int) Result {
	const iterations = 3
	var totalThroughput, totalLatency, totalCPU float64
	var totalMemory int64
	allCorrect := true
	lastChecksum := ""
	for i := 0; i < iterations; i++ {
		r := runOnce(workers, bufferSize, size)
		totalThroughput += r.Throughput
		totalLatency += r.LatencyMs
		totalCPU += r.CPUSeconds
		totalMemory += r.MemoryBytes
		if !r.Correctness {
			allCorrect = false
		}
		lastChecksum = r.Checksum
	}
	return Result{
		Status:      "ok",
		Throughput:  totalThroughput / iterations,
		LatencyMs:   totalLatency / iterations,
		CPUSeconds:  totalCPU / iterations,
		MemoryBytes: totalMemory / iterations,
		Checksum:    lastChecksum,
		Correctness: allCorrect,
		Workers:     workers,
		BufferSize:  bufferSize,
		Size:        size,
	}
}

// serve 常驻运行，周期性输出心跳指标，直到收到 SIGINT/SIGTERM。
func serve(workers int) {
	fmt.Printf("go-demo %s serving with workers=%d\n", version, workers)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		// 输出运行指标，供 Adapter 采集。
		emit(Result{Status: "running", Workers: workers})
	}
}

func emit(r Result) {
	b, err := json.Marshal(r)
	if err != nil {
		fmt.Fprintf(os.Stderr, `{"status":"error","error":%q}`+"\n", err.Error())
		return
	}
	fmt.Println(string(b))
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

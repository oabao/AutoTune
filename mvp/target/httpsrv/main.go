// RSI MVP 目标程序 2：模拟 HTTP 服务（吞吐/延迟/错误率）。
//
// 与 transagg 一样是可执行、参数可调的 Go 程序，通过「有界队列 + worker 池」
// 并发处理一批合成请求。关键设计（保证确定性）：
//   - 请求按「突发批次」注入，每批 BURST 个；队列满则拒绝（计入 error_rate）；
//   - 每批注入后等待本批全部处理完再注入下一批，因此 error_rate 与并发时序无关，
//     只由 queue_size 与 BURST 的确定关系决定。
//
// 可调参数：
//   -workers  goroutine 并发度（1~16），影响吞吐与 P99
//   -queue    请求队列容量（10~1000），过小 → 排队溢出 → error_rate > 0
//   -cache    模拟缓存大小 MB（1~32），影响峰值内存
//
// 正确性契约：error_rate 必须为 0（无请求丢失），且 checksum 与参考值一致。
// 输出：向 stdout 打印一行 JSON。

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"runtime"
	"sort"
	"sync"
	"syscall"
	"time"
)

var (
	workers  = flag.Int("workers", 4, "goroutine 并发度（1~16）")
	queueSz  = flag.Int("queue", 500, "请求队列容量（10~1000）")
	cacheMB  = flag.Int("cache", 16, "模拟缓存大小 MB（1~32）")
	requests = flag.Int("requests", 20000, "合成请求总数")
)

const (
	burstSize = 300 // 每批突发请求数
	blobKB    = 32  // 每请求哈希的大块大小 KB
	loopIter  = 500 // 每请求的绑定小循环次数
)

type job struct {
	id      int64
	payload []byte
	enq     time.Time
	done    chan struct{}
}

func main() {
	flag.Parse()

	start := time.Now()

	// 1) 分配并触摸 cache_size MB 缓存（cache 参数影响峰值内存）
	cache := make([]byte, *cacheMB*1024*1024)
	for i := range cache {
		cache[i] = byte(i % 251)
	}
	_ = cache

	// 2) 大块哈希负载（每请求 hash 一次，CPU 密集，可多核并行）
	blob := make([]byte, blobKB*1024)
	for i := range blob {
		blob[i] = byte(i % 256)
	}

	// 3) 有界队列 + worker 池
	jobs := make(chan job, *queueSz)

	var wg sync.WaitGroup
	var mu sync.Mutex
	var totalHash uint64
	var latencies []float64

	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				h := process(j.payload, blob)
				lat := float64(time.Since(j.enq).Microseconds()) / 1000.0
				mu.Lock()
				totalHash ^= h
				latencies = append(latencies, lat)
				mu.Unlock()
				close(j.done)
			}
		}()
	}

	// 4) 突发式注入请求（每批 burstSize 个，队列溢出即拒绝）
	var rejected int64
	total := *requests
	for startIdx := 0; startIdx < total; startIdx += burstSize {
		endIdx := startIdx + burstSize
		if endIdx > total {
			endIdx = total
		}
		batch := make([]job, 0, burstSize)
		for id := startIdx; id < endIdx; id++ {
			j := job{
				id:      int64(id),
				payload: genPayload(int64(id)),
				enq:     time.Now(),
				done:    make(chan struct{}),
			}
			select {
			case jobs <- j:
				batch = append(batch, j)
			default:
				rejected++
			}
		}
		// 等待本批全部处理完，保证确定性
		for _, j := range batch {
			<-j.done
		}
	}
	close(jobs)
	wg.Wait()

	elapsed := time.Since(start).Seconds()
	accepted := int64(total) - rejected
	errorRate := float64(rejected) / float64(total)
	throughput := float64(accepted) / elapsed

	sort.Float64s(latencies)
	p99 := 0.0
	if len(latencies) > 0 {
		p99 = latencies[int(float64(len(latencies)-1)*0.99)]
	}

	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	peakRSSKB := int64(ru.Maxrss)
	if runtime.GOOS == "darwin" {
		peakRSSKB /= 1024
	}

	out := map[string]interface{}{
		"error_rate":  errorRate,
		"throughput":  throughput,
		"p99_ms":      p99,
		"elapsed_ms":  elapsed * 1000,
		"peak_rss_kb": peakRSSKB,
		"checksum":    totalHash,
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}

// genPayload 生成确定性的请求 payload。
func genPayload(id int64) []byte {
	return []byte(fmt.Sprintf("user_id=%d&amount=%.2f&category=%d", id%1000000, float64(id%10000)/100, id%8))
}

// process 处理单个请求：FNV 哈希 payload + 大块哈希 + 小循环。
func process(payload, blob []byte) uint64 {
	h := fnv.New64a()
	h.Write(blob)
	h.Write(payload)
	digest := h.Sum64()
	acc := digest
	for i := 0; i < loopIter; i++ {
		acc = acc*31 + 7
	}
	return acc
}

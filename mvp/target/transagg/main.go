// RSI MVP 目标程序：CSV 分组聚合（group-by）
//
// 这是一个真实、可执行、参数可调的 Go 程序，作为 RSI 平台「参数自动调优」的
// 被优化对象。它读取一个 CSV 交易数据文件，按 category 分组，统计每个分类的
// 总金额、交易笔数、去重用户数，并输出确定性的校验和 + 性能统计。
//
// 可调参数（均通过命令行传入，范围由 Adapter 的参数元数据声明）：
//   -workers  goroutine 并发度（1~16），影响并行度与调度开销
//   -buffer   bufio 缓冲区大小 KB（4~512），影响读取 IO 效率与内存
//   -batch    每批处理行数（1000~100000），影响内存分配与 channel 通信频率
//
// 正确性契约：校验和 checksum 只取决于输入数据与聚合语义，与 workers/buffer/batch
// 无关。为保证这一点，金额在解析时即转为「整数分」累加（避免浮点累加顺序带来的
// 误差），因此任何参数组合下 checksum 必须一致，否则判定正确性失败。
//
// 输出：向 stdout 打印一行 JSON。

package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	filePath = flag.String("file", "", "CSV 数据文件路径（必填）")
	workers  = flag.Int("workers", 1, "goroutine 并发度（1~16）")
	bufferKB = flag.Int("buffer", 16, "bufio 缓冲区大小 KB（4~512）")
	batch    = flag.Int("batch", 10000, "每批处理行数（1000~100000）")
)

// agg 是单个 category 的聚合结果（金额用「分」存储，保证累加顺序无关）
type agg struct {
	TotalCents int64
	Count      int64
	Users      map[int64]struct{}
}

type lines struct {
	data []string
}

func main() {
	flag.Parse()
	if *filePath == "" {
		fmt.Fprintln(os.Stderr, `{"error": "missing -file"}`)
		os.Exit(2)
	}

	start := time.Now()

	f, err := os.Open(*filePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, `{"error": "open failed"}`)
		os.Exit(2)
	}
	defer f.Close()

	// 可配置大小的 bufio 缓冲区（buffer 参数真实影响 IO 效率）
	br := bufio.NewReaderSize(f, *bufferKB*1024)

	// 跳过表头
	if _, err := br.ReadString('\n'); err != nil {
		fmt.Fprintln(os.Stderr, `{"error": "read header failed"}`)
		os.Exit(2)
	}

	// 通道：主协程读行、按批分发给 worker
	jobs := make(chan lines, *workers*2)
	results := make(chan map[string]*agg, *workers)

	var wg sync.WaitGroup
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make(map[string]*agg)
			for blk := range jobs {
				processLines(blk.data, local)
			}
			results <- local
		}()
	}

	// 主协程按 batch 读取行并组成批
	totalRows := int64(0)
	buf := make([]string, 0, *batch)
	for {
		buf = buf[:0]
		for i := 0; i < *batch; i++ {
			line, err := br.ReadString('\n')
			if err != nil {
				goto eof
			}
			buf = append(buf, line)
		}
		if len(buf) > 0 {
			blk := make([]string, len(buf))
			copy(blk, buf)
			jobs <- lines{data: blk}
			totalRows += int64(len(buf))
		}
	}
eof:
	// 收尾：最后一组不满一批的行
	if len(buf) > 0 {
		blk := make([]string, len(buf))
		copy(blk, buf)
		jobs <- lines{data: blk}
		totalRows += int64(len(buf))
	}
	close(jobs)
	wg.Wait()
	close(results)

	// 合并所有 worker 的本地聚合
	final := make(map[string]*agg)
	for r := range results {
		merge(final, r)
	}

	checksum := computeChecksum(final)
	elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
	throughput := float64(totalRows) / (elapsedMs / 1000.0)

	// 峰值 RSS：macOS 上 Maxrss 单位是字节，Linux 上是 KB，统一换算为 KB
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	peakRSSKB := int64(ru.Maxrss)
	if isDarwin() {
		peakRSSKB = peakRSSKB / 1024
	}

	out := map[string]interface{}{
		"checksum":    checksum,
		"total_rows":  totalRows,
		"categories":  len(final),
		"elapsed_ms":  elapsedMs,
		"throughput":  throughput,
		"peak_rss_kb": peakRSSKB,
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}

// processLines 解析一批行并累加到本地聚合
func processLines(ls []string, aggs map[string]*agg) {
	for _, line := range ls {
		line = strings.TrimRight(line, "\r\n")
		// 字段: user_id, amount, category, ts
		parts := strings.Split(line, ",")
		if len(parts) < 3 {
			continue
		}
		uid, err1 := strconv.ParseInt(parts[0], 10, 64)
		cents, err2 := parseAmountCents(parts[1])
		cat := parts[2]
		if err1 != nil || err2 != nil {
			continue
		}
		a, ok := aggs[cat]
		if !ok {
			a = &agg{Users: make(map[int64]struct{})}
			aggs[cat] = a
		}
		a.TotalCents += cents
		a.Count++
		a.Users[uid] = struct{}{}
	}
}

// parseAmountCents 把金额字符串（如 "45.67"）解析为整数分（4567），
// 保证累加顺序无关，避免浮点误差破坏 checksum 确定性。
func parseAmountCents(s string) (int64, error) {
	parts := strings.SplitN(s, ".", 2)
	yuan, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, err
	}
	var cents int64
	if len(parts) == 2 {
		frac := parts[1]
		if len(frac) < 2 {
			frac += strings.Repeat("0", 2-len(frac))
		} else if len(frac) > 2 {
			frac = frac[:2]
		}
		if frac != "" {
			c, e := strconv.ParseInt(frac, 10, 64)
			if e != nil {
				return 0, e
			}
			cents = c
		}
	}
	return yuan*100 + cents, nil
}

// merge 把 src 聚合合并到 dst
func merge(dst, src map[string]*agg) {
	for cat, sa := range src {
		da, ok := dst[cat]
		if !ok {
			da = &agg{Users: make(map[int64]struct{})}
			dst[cat] = da
		}
		da.TotalCents += sa.TotalCents
		da.Count += sa.Count
		for u := range sa.Users {
			da.Users[u] = struct{}{}
		}
	}
}

// computeChecksum 对聚合结果做确定性 FNV-1a 哈希（keys 排序保证顺序无关）
func computeChecksum(aggs map[string]*agg) uint64 {
	keys := make([]string, 0, len(aggs))
	for k := range aggs {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	h := fnv.New64a()
	var b [8]byte
	for _, k := range keys {
		a := aggs[k]
		h.Write([]byte(k))
		binary.LittleEndian.PutUint64(b[:], uint64(a.TotalCents))
		h.Write(b[:])
		binary.LittleEndian.PutUint64(b[:], uint64(a.Count))
		h.Write(b[:])
		binary.LittleEndian.PutUint64(b[:], uint64(len(a.Users)))
		h.Write(b[:])
	}
	return h.Sum64()
}

// isDarwin 判断是否 macOS（用于 Maxrss 单位换算）
func isDarwin() bool {
	return runtime.GOOS == "darwin"
}

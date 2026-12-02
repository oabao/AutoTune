package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

// ---------------------------------------------------------------------------
// 测试基础设施
// ---------------------------------------------------------------------------

// invoke 在进程内跑一次完整 CLI，返回退出码、解析后的协议报告与原始 JSON 行。
//
// 所有用例都走 runCLI 而不是直接调内部函数，这样「参数解析 → 压测 → 协议输出」
// 全链路都在测试覆盖范围内。
func invoke(t *testing.T, args ...string) (int, *loadReport, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := runCLI(args, &stdout, &stderr)
	rep, raw := scanResult(t, stdout.String())
	if rep.Error != "" {
		t.Logf("stderr: %s", stderr.String())
	}
	return code, rep, raw
}

// scanResult 从 stdout 里取出最后一行 RSI_LOAD_RESULT: 并解析。
func scanResult(t *testing.T, stdout string) (*loadReport, string) {
	t.Helper()
	var payload string
	for _, line := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(line, resultPrefix) {
			payload = strings.TrimPrefix(line, resultPrefix)
		}
	}
	if payload == "" {
		t.Fatalf("stdout 里没有 %s 行，实际输出：\n%s", resultPrefix, stdout)
	}
	var rep loadReport
	if err := json.Unmarshal([]byte(payload), &rep); err != nil {
		t.Fatalf("协议行不是合法 JSON：%v\n原文：%s", err, payload)
	}
	return &rep, payload
}

// requireFieldset 断言 latency_ms 六个必需分位/统计量齐全且非负。
func requireFieldset(t *testing.T, rep *loadReport) {
	t.Helper()
	for _, key := range []string{"p50", "p90", "p95", "p99", "max", "mean"} {
		v, ok := rep.LatencyMS[key]
		if !ok {
			t.Fatalf("latency_ms 缺少 %q，实际：%v", key, rep.LatencyMS)
		}
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("latency_ms[%q] = %v 非法", key, v)
		}
	}
}

// ---------------------------------------------------------------------------
// 协议与基本功能
// ---------------------------------------------------------------------------

func TestLoadgenReportsFullProtocol(t *testing.T) {
	var hits int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&hits, 1)
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	code, rep, raw := invoke(t, "-url", srv.URL, "-duration", "0.5", "-concurrency", "4", "-quiet")

	if code != 0 {
		t.Fatalf("退出码 = %d，期望 0；协议行：%s", code, raw)
	}
	if rep.Schema != schemaVersion {
		t.Fatalf("schema = %q，期望 %q", rep.Schema, schemaVersion)
	}
	if rep.Error != "" {
		t.Fatalf("不应有 error 字段：%q", rep.Error)
	}
	if rep.Requests <= 0 {
		t.Fatalf("requests = %d，期望 > 0", rep.Requests)
	}
	if rep.Errors != 0 {
		t.Fatalf("errors = %d，期望 0", rep.Errors)
	}
	if rep.ErrorRate != 0 {
		t.Fatalf("error_rate = %v，期望 0", rep.ErrorRate)
	}
	if rep.Throughput <= 0 {
		t.Fatalf("throughput = %v，期望 > 0", rep.Throughput)
	}
	if rep.WindowSeconds <= 0 {
		t.Fatalf("window_seconds = %v，期望 > 0", rep.WindowSeconds)
	}
	if got := atomic.LoadInt64(&hits); got < rep.Requests {
		t.Fatalf("服务端收到 %d 个请求，少于报告的 %d 个", got, rep.Requests)
	}
	requireFieldset(t, rep)

	// 单调性自检：p50 <= p90 <= p95 <= p99 <= max，且 mean 落在 [p50, max]。
	if !(rep.LatencyMS["p50"] <= rep.LatencyMS["p90"] &&
		rep.LatencyMS["p90"] <= rep.LatencyMS["p95"] &&
		rep.LatencyMS["p95"] <= rep.LatencyMS["p99"] &&
		rep.LatencyMS["p99"] <= rep.LatencyMS["max"]) {
		t.Fatalf("分位数不单调：%v", rep.LatencyMS)
	}
	if rep.LatencyMS["mean"] < rep.LatencyMS["p50"] || rep.LatencyMS["mean"] > rep.LatencyMS["max"] {
		t.Fatalf("mean=%v 不在 [p50=%v, max=%v] 之间",
			rep.LatencyMS["mean"], rep.LatencyMS["p50"], rep.LatencyMS["max"])
	}
}

// 服务端固定 sleep 20ms，断言观测到的 p50 与「同环境串行参考延迟」相差不超过 5%，
// 且不低于 sleep 本身的时长。
//
// 为什么不用「p50 必须落在 20ms±5%」的绝对区间：本机（macOS 沙箱）上一次
// httptest 往返的固有开销就有 ~2ms（顺序 http.Get 实测 22ms），绝对区间测的是
// 宿主环境而不是分位数算法。改成相对同一个测试内测出的串行参考值比较，既能
// 抓住「直方图把延迟算歪了」，又不会被环境开销误伤。
func TestLoadgenLatencyPercentileAccuracy(t *testing.T) {
	const sleep = 20 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(sleep)
		_, _ = io.WriteString(w, "slow")
	}))
	defer srv.Close()

	reference := medianSerialRoundTrip(t, srv.URL, 15)

	code, rep, raw := invoke(t, "-url", srv.URL, "-duration", "2", "-concurrency", "8", "-quiet")
	if code != 0 || rep.Error != "" {
		t.Fatalf("压测失败：code=%d err=%q raw=%s", code, rep.Error, raw)
	}
	requireFieldset(t, rep)

	got := rep.LatencyMS["p50"]
	rel := math.Abs(got-reference) / reference
	if rel > 0.05 {
		t.Fatalf("p50 = %.3fms，与同环境串行参考 %.3fms 相差 %.2f%%（> 5%%）",
			got, reference, rel*100)
	}
	// 下限：分位数不可能小于服务端固定的 sleep，否则说明统计链路错了。
	if got < float64(sleep)/float64(time.Millisecond) {
		t.Fatalf("p50 = %.3fms 小于服务端 sleep %0.0fms", got, sleep.Seconds()*1000)
	}
	if rep.LatencyMS["p99"] < got {
		t.Fatalf("p99 = %.3f < p50 = %.3f", rep.LatencyMS["p99"], got)
	}
	t.Logf("固定 %0.0fms 延迟：串行参考 p50=%.3fms，压测 p50=%.3fms（偏差 %.2f%%），p90=%.3f p95=%.3f p99=%.3f max=%.3f mean=%.3f，请求数=%d",
		sleep.Seconds()*1000, reference, got, rel*100,
		rep.LatencyMS["p90"], rep.LatencyMS["p95"], rep.LatencyMS["p99"],
		rep.LatencyMS["max"], rep.LatencyMS["mean"], rep.Requests)
}

// 一半请求返回 500，断言 error_rate ≈ 0.5 且延迟只统计成功请求。
func TestLoadgenCountsErrorsAndRate(t *testing.T) {
	var counter int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt64(&counter, 1)%2 == 0 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	code, rep, raw := invoke(t, "-url", srv.URL, "-duration", "0.8", "-concurrency", "4", "-quiet")
	if code != 0 {
		t.Fatalf("退出码 = %d（大量 5xx 属于被测服务的问题，不应让压测器失败）；raw=%s", code, raw)
	}
	if rep.Error != "" {
		t.Fatalf("不应有 error 字段：%q", rep.Error)
	}
	if rep.Errors <= 0 || rep.Requests <= 0 {
		t.Fatalf("requests=%d errors=%d，期望两者都 > 0", rep.Requests, rep.Errors)
	}
	if rep.ErrorRate < 0.4 || rep.ErrorRate > 0.6 {
		t.Fatalf("error_rate = %v，期望约 0.5（±0.1）", rep.ErrorRate)
	}
	if rep.Errors > rep.Requests {
		t.Fatalf("errors=%d > requests=%d", rep.Errors, rep.Requests)
	}
	requireFieldset(t, rep)
	t.Logf("错误计数：requests=%d errors=%d error_rate=%v p50=%.3fms",
		rep.Requests, rep.Errors, rep.ErrorRate, rep.LatencyMS["p50"])
}

// 全部返回 503 时，error_rate 必须是 1（且不是客户端失败）。
func TestLoadgenAllRequestsFail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	code, rep, raw := invoke(t, "-url", srv.URL, "-duration", "0.4", "-concurrency", "2", "-quiet")
	if code != 0 || rep.Error != "" {
		t.Fatalf("code=%d err=%q raw=%s", code, rep.Error, raw)
	}
	if rep.Errors != rep.Requests {
		t.Fatalf("errors=%d 应等于 requests=%d", rep.Errors, rep.Requests)
	}
	if rep.ErrorRate != 1 {
		t.Fatalf("error_rate = %v，期望 1", rep.ErrorRate)
	}
	if rep.Throughput != 0 {
		t.Fatalf("throughput = %v，全失败时成功吞吐必须为 0", rep.Throughput)
	}
}

// --rate 10 --duration 2 → 约 20 个请求（±20%）。
func TestLoadgenRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	code, rep, raw := invoke(t, "-url", srv.URL, "-duration", "2", "-concurrency", "4", "-rate", "10", "-quiet")
	if code != 0 || rep.Error != "" {
		t.Fatalf("code=%d err=%q raw=%s", code, rep.Error, raw)
	}
	const want = 20 // 10 req/s × 2s
	if rep.Requests < int64(want*0.8) || rep.Requests > int64(want*1.2) {
		t.Fatalf("requests = %d，期望 %d±20%%（%d~%d）", rep.Requests, want, int64(want*0.8), int64(want*1.2))
	}
	t.Logf("限速 10 req/s × 2s → requests=%d，实测吞吐=%.3f ops/s，window=%.3fs",
		rep.Requests, rep.Throughput, rep.WindowSeconds)
}

// 预热数据必须被丢弃：window_seconds 不含预热时长，请求数不含预热请求。
func TestLoadgenWarmupDiscarded(t *testing.T) {
	var hits int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&hits, 1)
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	const warmup = 0.4
	const window = 0.6
	const rate = 50
	code, rep, raw := invoke(t, "-url", srv.URL,
		"-warmup", fmt.Sprintf("%g", warmup),
		"-duration", fmt.Sprintf("%g", window),
		"-rate", fmt.Sprintf("%d", rate),
		"-concurrency", "4", "-quiet")
	if code != 0 || rep.Error != "" {
		t.Fatalf("code=%d err=%q raw=%s", code, rep.Error, raw)
	}

	total := atomic.LoadInt64(&hits)
	if total <= rep.Requests {
		t.Fatalf("服务端共收到 %d 个请求，报告 %d 个：预热数据没有被丢弃（或预热根本没跑）",
			total, rep.Requests)
	}
	if rep.Requests > int64(window*rate*1.3) {
		t.Fatalf("requests = %d 超出测量窗口配额 %d×1.3，预热请求疑似被计入",
			rep.Requests, int(window*rate))
	}
	if rep.WindowSeconds > window+warmup {
		t.Fatalf("window_seconds = %.3f 把预热时长也算进去了（期望 ≈ %.3f）", rep.WindowSeconds, window)
	}
	t.Logf("预热丢弃验证：服务端总请求 %d，报告 requests=%d，window=%.3fs（预热 %.1fs + 采样 %.1fs）",
		total, rep.Requests, rep.WindowSeconds, warmup, window)
}

// 方法 / header / body / 路径 都要真的生效（否则「压通了」但压的是别的东西）。
func TestLoadgenMethodHeaderBodyAndPath(t *testing.T) {
	const wantPath = "/api/bench"
	const wantBody = `{"probe":1}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != wantPath {
			http.Error(w, "bad path", http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "bad method", http.StatusMethodNotAllowed)
			return
		}
		if got := r.Header.Get("X-Probe"); got != "yes" {
			http.Error(w, "bad header", http.StatusBadRequest)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != wantBody {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	t.Run("path 走 -path", func(t *testing.T) {
		code, rep, raw := invoke(t, "-url", srv.URL, "-path", wantPath,
			"-method", "post", "-header", "X-Probe: yes", "-body", wantBody,
			"-duration", "0.4", "-concurrency", "2", "-quiet")
		if code != 0 || rep.Error != "" || rep.Errors != 0 {
			t.Fatalf("code=%d err=%q errors=%d raw=%s", code, rep.Error, rep.Errors, raw)
		}
		if rep.Requests <= 0 {
			t.Fatalf("requests = %d", rep.Requests)
		}
	})

	t.Run("path 直接拼在 -url 上", func(t *testing.T) {
		code, rep, raw := invoke(t, "-url", srv.URL+wantPath,
			"-method", "POST", "-header", "X-Probe=yes", "-body", wantBody,
			"-duration", "0.4", "-concurrency", "2", "-quiet")
		if code != 0 || rep.Error != "" || rep.Errors != 0 {
			t.Fatalf("code=%d err=%q errors=%d raw=%s", code, rep.Error, rep.Errors, raw)
		}
	})

	t.Run("body-file", func(t *testing.T) {
		bodyPath := filepath.Join(t.TempDir(), "payload.json")
		if err := os.WriteFile(bodyPath, []byte(wantBody), 0o600); err != nil {
			t.Fatalf("写入 payload 失败：%v", err)
		}
		code, rep, raw := invoke(t, "-url", srv.URL+wantPath,
			"-method", "POST", "-header", "X-Probe: yes", "-body-file", bodyPath,
			"-duration", "0.4", "-concurrency", "2", "-quiet")
		if code != 0 || rep.Error != "" || rep.Errors != 0 {
			t.Fatalf("code=%d err=%q errors=%d raw=%s", code, rep.Error, rep.Errors, raw)
		}
	})
}

// -expect-status 指定后期望码之外的状态都算错误。
func TestLoadgenExpectStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()

	_, rep, _ := invoke(t, "-url", srv.URL, "-expect-status", "418",
		"-duration", "0.3", "-concurrency", "2", "-quiet")
	if rep.Errors != 0 {
		t.Fatalf("匹配 -expect-status 418 时不应有错误，errors=%d", rep.Errors)
	}

	_, rep2, _ := invoke(t, "-url", srv.URL, "-expect-status", "200",
		"-duration", "0.3", "-concurrency", "2", "-quiet")
	if rep2.Errors != rep2.Requests || rep2.ErrorRate != 1 {
		t.Fatalf("期望 200 实得 418：errors=%d requests=%d error_rate=%v",
			rep2.Errors, rep2.Requests, rep2.ErrorRate)
	}
}

// ---------------------------------------------------------------------------
// 参数校验
// ---------------------------------------------------------------------------

func TestLoadgenRejectsInvalidArgs(t *testing.T) {
	bodyFile := filepath.Join(t.TempDir(), "body.txt")
	if err := os.WriteFile(bodyFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("写入临时文件失败：%v", err)
	}

	cases := []struct {
		name string
		args []string
	}{
		{"缺少 url", []string{"-duration", "1"}},
		{"非 http scheme", []string{"-url", "ftp://example.com"}},
		{"url 缺 host", []string{"-url", "http:///path"}},
		{"并发为 0", []string{"-url", "http://127.0.0.1:1", "-concurrency", "0"}},
		{"并发超上限", []string{"-url", "http://127.0.0.1:1", "-concurrency", fmt.Sprintf("%d", maxConcurrency+1)}},
		{"时长为 0", []string{"-url", "http://127.0.0.1:1", "-duration", "0"}},
		{"超时为 0", []string{"-url", "http://127.0.0.1:1", "-timeout", "0"}},
		{"预热为负", []string{"-url", "http://127.0.0.1:1", "-warmup", "-1"}},
		{"限速为负", []string{"-url", "http://127.0.0.1:1", "-rate", "-5"}},
		{"协议版本不支持", []string{"-url", "http://127.0.0.1:1", "-proto", "rsi.load.v2"}},
		{"方法非法", []string{"-url", "http://127.0.0.1:1", "-method", "GET POST"}},
		{"header 格式错误", []string{"-url", "http://127.0.0.1:1", "-header", "broken"}},
		{"body 与 body-file 冲突", []string{"-url", "http://127.0.0.1:1", "-body", "a", "-body-file", bodyFile}},
		{"body-file 不存在", []string{"-url", "http://127.0.0.1:1", "-body-file", filepath.Join(t.TempDir(), "nope")}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCLI(tc.args, &stdout, &stderr)
			if code == 0 {
				t.Fatalf("期望非 0 退出码，实际 0（stdout=%s）", stdout.String())
			}
			if !strings.Contains(stdout.String(), resultPrefix) {
				t.Fatalf("参数错误也必须输出协议行，实际 stdout=%q", stdout.String())
			}
			rep, _ := scanResult(t, stdout.String())
			if rep.Error == "" {
				t.Fatalf("参数错误时 error 字段不能为空")
			}
			if rep.Schema != schemaVersion {
				t.Fatalf("schema = %q", rep.Schema)
			}
		})
	}
}

// 目标不可达：压测器本身不失败（退出码 0），但 error_rate 必须是 1。
func TestLoadgenUnreachableTarget(t *testing.T) {
	// 关闭的端口：127.0.0.1:1 在测试环境里必然 connection refused。
	code, rep, raw := invoke(t, "-url", "http://127.0.0.1:1", "-duration", "0.3",
		"-concurrency", "1", "-timeout", "300ms", "-quiet")
	if code != 0 {
		t.Fatalf("退出码 = %d，期望 0（目标不可达属于被测环境问题）；raw=%s", code, raw)
	}
	if rep.Error != "" {
		t.Fatalf("不应有 error 字段：%q", rep.Error)
	}
	if rep.Requests <= 0 {
		t.Fatalf("requests = %d，期望 > 0（每轮都应产生一个失败样本）", rep.Requests)
	}
	if rep.ErrorRate != 1 {
		t.Fatalf("error_rate = %v，期望 1", rep.ErrorRate)
	}
}

// 一个请求都没完成的阶段必须显式报错，而不是报「0 请求 0 错误」的空窗口。
//
// 这里直接对 reportFromPhase 做单测：正常路径下每个 worker 至少会发一次请求，
// 因此「0 请求」只能由异常情况（父 context 被取消等）产生，端到端构造不稳定。
func TestZeroRequestPhaseReportsError(t *testing.T) {
	rep := reportFromPhase(&phaseResult{
		elapsed: time.Second,
		ok:      newHistogram(),
		bad:     newHistogram(),
	})
	if rep.Error == "" {
		t.Fatalf("0 请求的窗口必须带 error 字段，实际：%+v", rep)
	}
	if rep.Throughput != 0 || rep.ErrorRate != 0 {
		t.Fatalf("0 请求时 throughput/error_rate 必须为 0，实际 %v/%v", rep.Throughput, rep.ErrorRate)
	}
	requireFieldset(t, rep)
}

// ---------------------------------------------------------------------------
// 直方图（分位数算法）
// ---------------------------------------------------------------------------

// 内存必须与样本数无关：喂 100 万样本，桶数固定、堆增长可忽略。
func TestHistogramMemoryIsConstant(t *testing.T) {
	h := newHistogram()
	buckets := len(h.buckets)
	if buckets != histBuckets {
		t.Fatalf("桶数 = %d，期望常量 %d", buckets, histBuckets)
	}
	structSize := int(memorySizeOfHistogram())

	for i := 0; i < 10; i++ {
		h.record(int64(i+1) * 1000)
	}

	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	const samples = 1 << 20 // 1,048,576
	for i := 0; i < samples; i++ {
		h.record(int64((i%5000)+1) * 1000)
	}

	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)

	if len(h.buckets) != buckets {
		t.Fatalf("插入 %d 个样本后桶数变成 %d（原 %d）：内存不再是 O(桶数)", samples, len(h.buckets), buckets)
	}
	if int(memorySizeOfHistogram()) != structSize {
		t.Fatalf("直方图结构体大小从 %d 变成 %d", structSize, memorySizeOfHistogram())
	}
	if h.count != samples+10 {
		t.Fatalf("count = %d，期望 %d", h.count, samples+10)
	}

	// 堆增长允许 1MiB 噪声（GC 账面水位抖动）；O(n) 实现（存 100 万个 int64）至少要 8MiB。
	const tolerance = 1 << 20
	var grown uint64
	if after.HeapAlloc > before.HeapAlloc {
		grown = after.HeapAlloc - before.HeapAlloc
	}
	if grown > tolerance {
		t.Fatalf("插入 %d 个样本后堆增长 %d 字节（> %d），分位数实现疑似 O(n)", samples, grown, tolerance)
	}
	t.Logf("直方图内存：桶数=%d（固定）结构体=%d 字节，插入 %d 个样本后堆增长=%d 字节",
		len(h.buckets), structSize, samples, grown)
}

// 分位数精度：与「全量排序取最近秩」的精确值对比，相对误差必须 < 2%（要求是 5%）。
func TestHistogramPercentileAccuracyVsExactSort(t *testing.T) {
	rng := rand.New(rand.NewSource(20240117))
	h := newHistogram()
	exact := make([]int64, 0, 200000)
	for i := 0; i < 200000; i++ {
		// 长尾分布：1ms 基线 + 指数抖动 + 偶发尖刺，接近真实服务延迟。
		ns := int64(1_000_000) + int64(rng.ExpFloat64()*3_000_000)
		if i%997 == 0 {
			ns += int64(rng.Intn(50_000_000)) // 偶发慢请求，撑出长尾
		}
		h.record(ns)
		exact = append(exact, ns)
	}
	sort.Slice(exact, func(i, j int) bool { return exact[i] < exact[j] })

	for _, p := range []float64{0.5, 0.9, 0.95, 0.99} {
		want := float64(exactNearestRank(exact, p))
		got := h.quantileNS(p)
		rel := math.Abs(got-want) / want
		if rel > 0.02 {
			t.Fatalf("p%.0f 精度不足：直方图 %.0fns vs 精确排序 %.0fns（相对误差 %.3f%% > 2%%）",
				p*100, got, want, rel*100)
		}
		t.Logf("p%.0f：直方图 %.0fns，精确 %.0fns，相对误差 %.4f%%", p*100, got, want, rel*100)
	}
}

// 单一取值的分布：分位数必须精确（退化到 1ns 精度桶或单点桶）。
func TestHistogramSingleValueDistribution(t *testing.T) {
	h := newHistogram()
	const value = 10_000_000 // 10ms
	for i := 0; i < 10000; i++ {
		h.record(value)
	}
	for _, p := range []float64{0.5, 0.9, 0.99, 1.0} {
		got := h.quantileNS(p)
		if math.Abs(got-value)/value > 0.01 {
			t.Fatalf("p%.2f = %.0fns，期望 ≈ %.0fns（±1%%）", p, got, float64(value))
		}
	}
	if h.maxNs != value || h.minNs != value {
		t.Fatalf("min/max = %d/%d，期望都是 %d", h.minNs, h.maxNs, value)
	}
	if mean := h.meanNS(); mean != float64(value) {
		t.Fatalf("mean = %v，期望精确的 %d", mean, value)
	}
}

// 桶边界与解码必须自洽：任意桶的 [low,high] 必须包含落进该桶的样本。
func TestHistogramBucketBoundsAreConsistent(t *testing.T) {
	values := []int64{0, 1, 63, 64, 65, 127, 128, 129, 1000, 999_999, 1_000_000,
		10_000_000, 1_000_000_000, 17_000_000_000, 60_000_000_000}
	for _, v := range values {
		idx := bucketIndex(v)
		if idx < 0 || idx >= histBuckets {
			t.Fatalf("bucketIndex(%d) = %d，越界 [0,%d)", v, idx, histBuckets)
		}
		low, high := bucketBounds(idx)
		if low > high {
			t.Fatalf("桶 %d 边界非法：low=%d > high=%d", idx, low, high)
		}
		if v == 0 {
			continue
		}
		if v < low || v > high {
			// 饱和桶（> 17.2s）允许样本落在边界之外。
			if idx == histBuckets-1 {
				continue
			}
			t.Fatalf("样本 %dns 落在桶 %d 的边界 [%d,%d] 之外", v, idx, low, high)
		}
		// 桶宽相对误差必须 <= 1/64（保证分位数中点估计误差 <= 0.78%）。
		if v >= 64 {
			width := float64(high - low + 1)
			if width/float64(v) > 1.0/float64(histSubCount)+0.02 {
				t.Fatalf("桶 %d 宽度 %.0f 相对样本 %d 过大（> 1/%d）", idx, width, v, histSubCount)
			}
		}
	}
}

// merge 后统计必须等价于「所有样本直接进一个直方图」。
func TestHistogramMerge(t *testing.T) {
	all := newHistogram()
	var parts []*histogram
	rng := rand.New(rand.NewSource(7))
	for p := 0; p < 8; p++ {
		h := newHistogram()
		for i := 0; i < 1000; i++ {
			ns := int64(rng.Intn(5_000_000)) + 1
			h.record(ns)
			all.record(ns)
		}
		parts = append(parts, h)
	}
	merged := newHistogram()
	for _, h := range parts {
		merged.merge(h)
	}
	if merged.count != all.count {
		t.Fatalf("合并后 count = %d，期望 %d", merged.count, all.count)
	}
	if merged.sumNs != all.sumNs || merged.maxNs != all.maxNs || merged.minNs != all.minNs {
		t.Fatalf("合并后 sum/max/min = %d/%d/%d，期望 %d/%d/%d",
			merged.sumNs, merged.maxNs, merged.minNs, all.sumNs, all.maxNs, all.minNs)
	}
	for _, p := range []float64{0.5, 0.9, 0.99} {
		if got, want := merged.quantileNS(p), all.quantileNS(p); got != want {
			t.Fatalf("p%.2f：合并 %.0f vs 直录 %.0f", p, got, want)
		}
	}
}

// 空直方图不能 panic、不能返回 NaN（平台会把它写进 Metrics）。
func TestHistogramEmpty(t *testing.T) {
	h := newHistogram()
	for _, p := range []float64{0, 0.5, 1} {
		if got := h.quantileNS(p); got != 0 {
			t.Fatalf("空直方图 p%v = %v，期望 0", p, got)
		}
	}
	if h.meanNS() != 0 {
		t.Fatalf("空直方图 mean = %v", h.meanNS())
	}
}

// ---------------------------------------------------------------------------
// 真二进制端到端（验证「可被 exec 调用」这一契约本身）
// ---------------------------------------------------------------------------

// 平台是通过 sh -c '<loadgen> -url ...' 调用的，所以必须验证「真二进制 + 真进程」
// 也能产出协议行，而不只是进程内函数返回对了。
func TestLoadgenBinaryEndToEnd(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("找不到 go 可执行文件，跳过真二进制用例：%v", err)
	}

	binPath := filepath.Join(t.TempDir(), "rsi-loadgen-e2e")
	build := exec.Command(goBin, "build", "-trimpath", "-buildvcs=false", "-o", binPath, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("构建测试二进制失败：%v\n%s", buildErr, out)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	cmd := exec.Command(binPath, "-url", srv.URL, "-duration", "0.4", "-concurrency", "2", "-quiet")
	stdout, runErr := cmd.Output()
	if runErr != nil {
		t.Fatalf("运行 rsi-loadgen 失败：%v", runErr)
	}
	rep, raw := scanResult(t, string(stdout))
	if rep.Schema != schemaVersion || rep.Requests <= 0 || rep.Errors != 0 {
		t.Fatalf("二进制输出不符合协议：%s", raw)
	}
	if code := cmd.ProcessState.ExitCode(); code != 0 {
		t.Fatalf("退出码 = %d", code)
	}
	requireFieldset(t, rep)
	t.Logf("真二进制端到端：requests=%d throughput=%.3f p50=%.3fms",
		rep.Requests, rep.Throughput, rep.LatencyMS["p50"])
}

// ---------------------------------------------------------------------------
// 小工具
// ---------------------------------------------------------------------------

// medianSerialRoundTrip 用普通 http.Client 串行打 n 次，返回耗时中位数（毫秒）。
//
// 它测的是「同一环境下、不含并发调度开销的一次往返成本」，用作分位数测试的
// 参考基准：压测器的 p50 应当与它接近，否则说明统计链路（计时起点/终点、
// 分桶、单位换算）出错了。
func medianSerialRoundTrip(t *testing.T, target string, n int) float64 {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	samples := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		start := time.Now()
		resp, err := client.Get(target)
		if err != nil {
			t.Fatalf("串行参考请求失败：%v", err)
		}
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			t.Fatalf("读取参考响应失败：%v", err)
		}
		_ = resp.Body.Close()
		samples = append(samples, float64(time.Since(start))/float64(time.Millisecond))
	}
	sort.Float64s(samples)
	return samples[len(samples)/2]
}

// exactNearestRank 用「全量排序 + 最近秩」算精确分位数，作为直方图的对照组。
func exactNearestRank(sorted []int64, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(math.Ceil(p * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

// memorySizeOfHistogram 返回直方图结构体的字节数（用于断言内存不随样本数增长）。
func memorySizeOfHistogram() uintptr {
	return unsafe.Sizeof(histogram{})
}

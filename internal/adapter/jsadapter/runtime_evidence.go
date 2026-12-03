package jsadapter

import (
	"math"
	"sort"
)

// 本文件定义「运行时证据」的数据模型，并与探针（probe/rsi_probe.cjs）输出的 JSON 对齐。
//
// # 为什么这些字段长这样
//
// 采集侧（Node）只记录**客观观测值**：时刻、时长、计数、采样命中。所有派生结论
// （中位数、占比、cohort 合并）都在这里做，理由有两条：
//  1. 探针要在每个 worker 里重复执行，必须尽可能短小；算术留在 Go 侧不增加被测进程负担；
//  2. 派生规则一旦要改（例如换分位数），只改一处，不用重新分发探针。

// probeReport 是主线程探针产出的证据（`runtime.json`）。
type probeReport struct {
	Schema       string   `json:"schema"`
	ProbeVersion string   `json:"probeVersion"`
	GeneratedAt  string   `json:"generatedAt"`
	Node         string   `json:"node"`
	Platform     string   `json:"platform"`
	Pid          int      `json:"pid"`
	Entry        string   `json:"entry"`
	Args         []string `json:"args"`
	ExecArgv     []string `json:"execArgv"`
	Probe        struct {
		SampleIntervalMs float64 `json:"sampleIntervalMs"`
		WorkerInjection  bool    `json:"workerInjection"`
		SelfPath         string  `json:"selfPath"`
	} `json:"probe"`
	Total         probeTotal          `json:"total"`
	EventLoop     *probeEventLoop     `json:"eventLoop"`
	ResourceUsage *probeResourceUsage `json:"resourceUsage"`
	Workers       []probeWorker       `json:"workers"`
	Timeline      []probeTimeline     `json:"timeline"`
}

// probeTotal 是进程级总量（wall/cpu/rss）。
type probeTotal struct {
	WallMs        float64 `json:"wallMs"`
	CpuUserMs     float64 `json:"cpuUserMs"`
	CpuSystemMs   float64 `json:"cpuSystemMs"`
	CpuTotalMs    float64 `json:"cpuTotalMs"`
	CpuPerWall    float64 `json:"cpuPerWall"`
	RssPeakBytes  int64   `json:"rssPeakBytes"`
	HeapUsedBytes int64   `json:"heapUsedBytes"`
}

// probeEventLoop 是主线程事件循环的累计 active / idle 时长。
type probeEventLoop struct {
	ActiveMs    float64 `json:"activeMs"`
	IdleMs      float64 `json:"idleMs"`
	Utilization float64 `json:"utilization"`
}

// probeResourceUsage 是进程级资源用量（含上下文切换次数）。
type probeResourceUsage struct {
	MaxRssKb                   int64 `json:"maxRssKb"`
	VoluntaryContextSwitches   int64 `json:"voluntaryContextSwitches"`
	InvoluntaryContextSwitches int64 `json:"involuntaryContextSwitches"`
	FsRead                     int64 `json:"fsRead"`
	FsWrite                    int64 `json:"fsWrite"`
	SignalCount                int64 `json:"signalCount"`
}

// probeWorker 是一次 Worker 生命周期的观测记录（时刻均相对「构造调用」）。
//
// 三个阶段必须分开看：
//   - CtorMs     ：`new Worker()` 这一次调用自身阻塞了多久；
//   - OnlineMs   ：从调用到线程真正可通信（'online' 事件）——真正的大头通常在这里；
//   - FirstMessageMs - OnlineMs：线程可用之后到吐出第一个结果，这才是「在算」的部分。
//
// 把三者混成一个「启动耗时」是常见错误：那样会把「线程还没起来」和「线程在算」混为一谈，
// 而这两者的优化手段完全不同。
type probeWorker struct {
	Seq            int      `json:"seq"`
	ThreadID       int      `json:"threadId"`
	Eval           bool     `json:"eval"`
	Script         string   `json:"script"`
	StartAtMs      float64  `json:"startAtMs"`
	CtorAtEpochMs  int64    `json:"ctorAtEpochMs"`
	CtorMs         float64  `json:"ctorMs"`
	OnlineMs       *float64 `json:"onlineMs"`
	FirstMessageMs *float64 `json:"firstMessageMs"`
	ExitMs         *float64 `json:"exitMs"`
	ExitCode       *int     `json:"exitCode"`
}

// probeTimeline 是时间线的单个采样点。
type probeTimeline struct {
	TMs         float64  `json:"tMs"`
	CpuUserMs   float64  `json:"cpuUserMs"`
	CpuSystemMs float64  `json:"cpuSystemMs"`
	EluActiveMs *float64 `json:"eluActiveMs"`
	EluIdleMs   *float64 `json:"eluIdleMs"`
	RssBytes    int64    `json:"rssBytes"`
}

// workerCohortMs 是「同批创建」的判定阈值。
//
// 为什么按时间聚类而不是按轮次分组：探针不知道程序有几轮，只知道每次构造的时刻。
// 相邻两次构造的间隔超过阈值即视为另起一批——这与「每轮重新创建」的调用模式吻合，
// 但对「一次性建一批就一直复用」的程序同样成立（那样只会得到 1 个 cohort）。
const workerCohortMs = 5.0

// workerCohort 是一批在时间上紧邻创建的 Worker。
type workerCohort struct {
	FirstSeq int
	Count    int
	// SpanMs 是这批从「第一个开始构造」到「最后一个产出首条结果」的墙钟跨度。
	//
	// 为什么不用最后一个 exit 收尾：线程可以在下一批开始之后才退出（程序通常只等结果、
	// 不等线程结束），用 exit 会让相邻批次的区间互相重叠，累计值直接把墙钟撑爆。
	// 用「最后一个产出结果」收尾，区间必然落在批次真实的关键路径上。
	SpanMs float64
	// StartupMs 是这批里最慢的一个从构造到 online 的耗时。
	// 同一批是并行启动的，因此「这批就绪共花了多久」= 最慢者的耗时，不能求和。
	StartupMs float64
	// ReadyToResultMs 是这批全部就绪之后，到最后一个吐出首条结果的耗时。
	ReadyToResultMs float64
}

// workerSummary 是一份证据里所有 Worker 生命周期的聚合视图。
type workerSummary struct {
	Count int
	// OnlineMedianMs / OnlineMaxMs：从构造到 online 的中位数与最大值。
	OnlineMedianMs float64
	OnlineMaxMs    float64
	// FirstMessageMedianMs：从构造到首条结果消息的中位数。
	FirstMessageMedianMs float64
	// AfterOnlineMedianMs：online → 首条结果的中位数（「线程可用之后才真的在算」）。
	AfterOnlineMedianMs float64
	// CtorMedianMs：`new Worker()` 调用本身阻塞住调用方的时长中位数。
	CtorMedianMs float64
	Cohorts      []workerCohort
	// StartupWallMs = Σ cohort.StartupMs：全部批次「等并发对象就绪」的累计墙钟。
	StartupWallMs float64
	// CohortSpanMs = Σ cohort.SpanMs：全部批次从建到灭的累计墙钟。
	CohortSpanMs float64
}

// summarizeWorkers 聚合 Worker 观测记录。
//
// wallMs 是进程墙钟总时长：用于给「直到进程结束仍未退出」的线程收尾（否则它们的
// 生命周期会被算成 0ms，batch 跨度直接塌成 0）。
//
// 缺失字段（online 从未触发 = 线程启动失败）不参与中位数计算，但计数仍然保留，
// 这样报告里「N 个里 M 个有完整生命周期」是可读的，不会把失败样本算成 0ms。
func summarizeWorkers(ws []probeWorker, wallMs float64) workerSummary {
	s := workerSummary{Count: len(ws)}
	if len(ws) == 0 {
		return s
	}
	var online, first, afterOnline, ctor []float64
	for _, w := range ws {
		ctor = append(ctor, w.CtorMs)
		if w.OnlineMs != nil {
			online = append(online, *w.OnlineMs)
			if w.FirstMessageMs != nil {
				afterOnline = append(afterOnline, *w.FirstMessageMs-*w.OnlineMs)
			}
		}
		if w.FirstMessageMs != nil {
			first = append(first, *w.FirstMessageMs)
		}
	}
	s.OnlineMedianMs = median(online)
	s.OnlineMaxMs = maxFloat(online)
	s.FirstMessageMedianMs = median(first)
	s.AfterOnlineMedianMs = median(afterOnline)
	s.CtorMedianMs = median(ctor)

	// 聚类：按构造时刻排序后，与前一个的间隔超过阈值即另起一批。
	ordered := make([]probeWorker, len(ws))
	copy(ordered, ws)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].StartAtMs < ordered[j].StartAtMs })
	for i := 0; i < len(ordered); {
		j := i + 1
		for j < len(ordered) && ordered[j].StartAtMs-ordered[j-1].StartAtMs <= workerCohortMs {
			j++
		}
		s.Cohorts = append(s.Cohorts, buildCohort(ordered[i:j], wallMs))
		i = j
	}
	for _, c := range s.Cohorts {
		s.StartupWallMs += c.StartupMs
		s.CohortSpanMs += c.SpanMs
	}
	s.StartupWallMs = round3(s.StartupWallMs)
	s.CohortSpanMs = round3(s.CohortSpanMs)
	return s
}

// buildCohort 汇总一批 Worker 的跨度与就绪耗时。
//
// 所有相对时刻（CtorMs / OnlineMs / FirstMessageMs / ExitMs）都是「相对该线程的构造时刻」，
// 因此算批次区间前必须先加上 StartAtMs 换算成进程内绝对时刻；直接拿相对值比较是
// 最容易犯的错，症状是同一批里出现「退出时刻早于创建时刻」。
func buildCohort(batch []probeWorker, wallMs float64) workerCohort {
	c := workerCohort{Count: len(batch)}
	if len(batch) == 0 {
		return c
	}
	c.FirstSeq = batch[0].Seq
	start := batch[0].StartAtMs
	var onlineMaxRel, onlineMaxAbs, firstMessageMaxAbs float64
	for _, w := range batch {
		if w.StartAtMs < start {
			start = w.StartAtMs
		}
		if w.OnlineMs != nil {
			if *w.OnlineMs > onlineMaxRel {
				onlineMaxRel = *w.OnlineMs
			}
			if abs := w.StartAtMs + *w.OnlineMs; abs > onlineMaxAbs {
				onlineMaxAbs = abs
			}
		}
		if w.FirstMessageMs != nil {
			if abs := w.StartAtMs + *w.FirstMessageMs; abs > firstMessageMaxAbs {
				firstMessageMaxAbs = abs
			}
		} else if w.ExitMs != nil {
			// 没有消息事件（例如线程只写入文件）：退回 exit 作为这批的收尾时刻。
			if abs := w.StartAtMs + *w.ExitMs; abs > firstMessageMaxAbs {
				firstMessageMaxAbs = abs
			}
		}
	}
	// 兜底：整批都没有可用收尾时刻（仍未结束）→ 用进程墙钟收尾。
	if firstMessageMaxAbs <= 0 {
		firstMessageMaxAbs = wallMs
		if firstMessageMaxAbs < start {
			firstMessageMaxAbs = start
		}
	}
	c.SpanMs = round3(firstMessageMaxAbs - start)
	c.StartupMs = round3(onlineMaxRel)
	if firstMessageMaxAbs > onlineMaxAbs {
		c.ReadyToResultMs = round3(firstMessageMaxAbs - onlineMaxAbs)
	}
	return c
}

// median 返回中位数（空集合返回 0）。拷贝后再排序，不修改调用方的切片顺序。
func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := make([]float64, len(values))
	copy(sorted, values)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return round3(sorted[mid])
	}
	return round3((sorted[mid-1] + sorted[mid]) / 2)
}

// maxFloat 返回最大值（空集合返回 0）。
func maxFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	best := values[0]
	for _, v := range values[1:] {
		if v > best {
			best = v
		}
	}
	return round3(best)
}

// round3 把浮点保留 3 位小数，避免报告里出现一长串浮点噪声。
func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}

// percentOf 返回 part 占 whole 的百分比（whole <= 0 时返回 0）。
func percentOf(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return round3(part * 100 / whole)
}

// workerProfileFile 是单个 worker 线程内部画像（`<out>.<threadId>.worker.json`）。
type workerProfileFile struct {
	Schema           string          `json:"schema"`
	ThreadID         int             `json:"threadId"`
	PreloadAtEpochMs int64           `json:"preloadAtEpochMs"`
	WallMs           float64         `json:"wallMs"`
	EventLoop        *probeEventLoop `json:"eventLoop"`
	Profiling        bool            `json:"profiling"`
	SampleCount      int             `json:"sampleCount"`
	AvgSampleSpacing float64         `json:"avgSampleSpacingMs"`
	Profile          *cpuProfileFile `json:"profile"`
}

// workerProfileSummary 是多份 worker 内部画像的聚合。
type workerProfileSummary struct {
	Files int
	// WallMsMedian：worker 线程「从自己的第一行 JS 开始」到事件循环变空的中位时长。
	WallMsMedian float64
	Samples      int
	// Attribution 是所有 worker 合并后的自命中归因（跨线程累加同一函数/位置）。
	Attribution []selfAttribution
	// PerWorker 保留每份画像的摘要，便于发现「个别 worker 异常」。
	PerWorker []workerProfileRow
}

// workerProfileRow 是单个 worker 画像的摘要行。
type workerProfileRow struct {
	ThreadID    int     `json:"threadId"`
	WallMs      float64 `json:"wallMs"`
	SampleCount int     `json:"sampleCount"`
}

// summarizeWorkerProfiles 把多份 worker 画像合并成一张归因表。
//
// 合并时必须重新按「样本数」聚合而不是简单相加百分比：每份画像的总样本数不同
// （有的 worker 只活了几毫秒），直接平均百分比会让「样本极少的线程」和
// 「跑了很久的线程」等权，结论被短命线程带偏。
func summarizeWorkerProfiles(files []workerProfileFile) workerProfileSummary {
	s := workerProfileSummary{Files: len(files)}
	if len(files) == 0 {
		return s
	}
	var walls []float64
	agg := map[string]*selfAttribution{}
	totalSamples := 0
	for _, f := range files {
		walls = append(walls, f.WallMs)
		totalSamples += f.SampleCount
		s.PerWorker = append(s.PerWorker, workerProfileRow{
			ThreadID:    f.ThreadID,
			WallMs:      round3(f.WallMs),
			SampleCount: f.SampleCount,
		})
		if f.Profile == nil {
			continue
		}
		doc, derr := buildCPUProfileDoc(f.Profile)
		if derr != nil {
			continue
		}
		for _, a := range doc.attributionByLocation() {
			key := a.Function + "\x00" + a.Location
			if cur, ok := agg[key]; ok {
				cur.Samples += a.Samples
				continue
			}
			cp := a
			cp.Samples = a.Samples
			agg[key] = &cp
		}
	}
	s.WallMsMedian = median(walls)
	s.Samples = totalSamples
	for _, a := range agg {
		pct := 0.0
		if totalSamples > 0 {
			pct = round3(float64(a.Samples) * 100 / float64(totalSamples))
		}
		s.Attribution = append(s.Attribution, selfAttribution{
			Function: a.Function,
			Location: a.Location,
			Samples:  a.Samples,
			Percent:  pct,
			Milli:    round3(float64(a.Samples) * medianSpacing(files)),
		})
	}
	sort.SliceStable(s.Attribution, func(i, j int) bool {
		if s.Attribution[i].Samples != s.Attribution[j].Samples {
			return s.Attribution[i].Samples > s.Attribution[j].Samples
		}
		return s.Attribution[i].Function < s.Attribution[j].Function
	})
	return s
}

// medianSpacing 返回各画像平均采样间隔的中位数，用于把样本数换算成毫秒。
func medianSpacing(files []workerProfileFile) float64 {
	var xs []float64
	for _, f := range files {
		if f.AvgSampleSpacing > 0 {
			xs = append(xs, f.AvgSampleSpacing)
		}
	}
	return median(xs)
}

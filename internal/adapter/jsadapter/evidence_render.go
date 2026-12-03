package jsadapter

import (
	"fmt"
	"sort"
	"strings"
)

// 本文件把证据包渲染成 Markdown。
//
// # 渲染原则：只陈述观测事实，不给结论、不给建议
//
// 这份文件的读者是「负责改进程序的那个编码 agent」，它的价值恰恰在于**自己从证据里
// 推出结论**。因此本文件：
//   - 允许出现：时刻、时长、占比、计数、采样命中、调用关系、文件与行号、算术关系；
//   - 不允许出现：「瓶颈是 X」「应该采用 Y 方案」「建议复用/预建/缓存」这类判断。
//
// 唯一「像结论」的句子是纯算术复述（例如「主线程 80.6% 的墙钟时间事件循环处于空闲」），
// 因为那是对已采集数字的等价重述，不引入新的信息量，也不指向任何具体手段。

// renderMarkdown 输出完整的诊断文件。
func (b *evidenceBundle) renderMarkdown() string {
	var sb strings.Builder
	sb.WriteString("# 运行时性能证据（RSI 自动采集）\n\n")
	sb.WriteString("> 本文件由平台在**不修改被测程序任何源码**的前提下自动采集生成。\n")
	sb.WriteString("> 采集手段：Node 的 `--require` 预加载探针 + V8 `--cpu-prof`；两项都在命令行上注入，不改工程文件。\n\n")

	b.renderMeta(&sb)
	b.renderTimeBudget(&sb)
	b.renderWorkers(&sb)
	b.renderMainProfile(&sb)
	b.renderWorkerProfiles(&sb)
	b.renderProgramSelfReport(&sb)
	b.renderFiles(&sb)
	return sb.String()
}

// renderMeta 输出采集口径（谁被采、怎么采、采了几次、各自失真多少）。
func (b *evidenceBundle) renderMeta(sb *strings.Builder) {
	sb.WriteString("## 1. 采集口径\n\n")
	sb.WriteString("| 项 | 值 |\n|---|---|\n")
	writeRow(sb, "程序入口", codeOrDash(b.Entry))
	writeRow(sb, "运行参数", codeOrDash(strings.Join(b.Args, " ")))
	writeRow(sb, "Node / 平台", dashIfEmpty(b.Node+" / "+b.Platform))
	writeRow(sb, "证据目录（相对工程根）", codeOrDash(b.RelDir))
	sb.WriteString("\n")

	sb.WriteString("### 1.1 两次运行的分工\n\n")
	sb.WriteString("| 运行 | 采集内容 | 命令行 |\n|---|---|---|\n")
	fmt.Fprintf(sb, "| A（低开销） | 墙钟、CPU、事件循环、Worker 生命周期 | `%s` |\n", escapeCell(b.CommandA))
	if b.CommandB != "" {
		fmt.Fprintf(sb, "| B（含采样） | 主线程调用树、按文件归因、worker 内部画像 | `%s` |\n", escapeCell(b.CommandB))
	} else {
		sb.WriteString("| B（含采样） | 未执行或失败 | — |\n")
	}
	sb.WriteString("\n")

	// 采集自身开销必须显式披露：不披露的话，第 4/5 节里被采样器抬高的绝对耗时
	// 会被当成程序本身的耗时用，而那是错的。
	if b.Attribution != nil && b.Instrumented != nil {
		sb.WriteString("### 1.2 采集自身开销（实测）\n\n")
		sb.WriteString("| 运行 | 程序自报墙钟 |\n|---|---|\n")
		fmt.Fprintf(sb, "| A（低开销） | %.3f ms |\n", b.Attribution.Total.WallMs)
		fmt.Fprintf(sb, "| B（含采样与 worker 注入） | %.3f ms |\n", b.Instrumented.Total.WallMs)
		sb.WriteString("\n")
		fmt.Fprintf(sb, "运行 B 比运行 A 慢 **%.1f%%**，这部分来自采样器本身，与被测程序的实现无关。\n", b.SelfOverhead)
		sb.WriteString("**因此：第 2、3 节的绝对耗时取自运行 A；第 4、5 节只使用占比与调用结构，其绝对耗时不得当作基线。**\n\n")
	}

	if len(b.Notes) > 0 {
		sb.WriteString("### 1.3 采集降级说明\n\n")
		for _, n := range b.Notes {
			fmt.Fprintf(sb, "- %s\n", n)
		}
		sb.WriteString("\n")
	}
}

// renderTimeBudget 输出「时间去哪了」的总体读数（墙钟 vs CPU vs 事件循环）。
func (b *evidenceBundle) renderTimeBudget(sb *strings.Builder) {
	sb.WriteString("## 2. 时间去向总览（运行 A）\n\n")
	if b.Attribution == nil {
		sb.WriteString("_本次未采集到探针数据。_\n\n")
		return
	}
	t := b.Attribution.Total
	sb.WriteString("| 指标 | 数值 |\n|---|---|\n")
	fmt.Fprintf(sb, "| 进程墙钟总时长 | %.3f ms |\n", t.WallMs)
	fmt.Fprintf(sb, "| 进程 CPU 时间合计 | %.3f ms（user %.3f / sys %.3f） |\n", t.CpuTotalMs, t.CpuUserMs, t.CpuSystemMs)
	fmt.Fprintf(sb, "| CPU / 墙钟 | %.2f（>1 表示同一时刻有多个执行体在消耗 CPU） |\n", t.CpuPerWall)
	// CPU 折合核数：CPU/墙钟 是最容易误读的一个数，直接换算成「平均有几个核在忙」。
	if t.WallMs > 0 {
		fmt.Fprintf(sb, "| 折算平均占用核数 | %.2f |\n", t.CpuTotalMs/t.WallMs)
	}
	if el := b.Attribution.EventLoop; el != nil {
		fmt.Fprintf(sb, "| 主线程事件循环 active | %.3f ms（占墙钟 %.2f%%） |\n", el.ActiveMs, percentOf(el.ActiveMs, t.WallMs))
		fmt.Fprintf(sb, "| 主线程事件循环 idle | %.3f ms（占墙钟 %.2f%%） |\n", el.IdleMs, percentOf(el.IdleMs, t.WallMs))
	}
	fmt.Fprintf(sb, "| 峰值 RSS | %s |\n", formatBytes(t.RssPeakBytes))
	if ru := b.Attribution.ResourceUsage; ru != nil {
		fmt.Fprintf(sb, "| 上下文切换（主动 / 被动） | %d / %d |\n", ru.VoluntaryContextSwitches, ru.InvoluntaryContextSwitches)
	}
	sb.WriteString("\n")

	sb.WriteString("**读法（纯定义，不含判断）**\n\n")
	sb.WriteString("- `active` = 主线程真正在执行 JS 的累计时长；`idle` = 主线程把控制权交出、等待异步结果的累计时长；两者之和 ≈ 墙钟总时长。\n")
	sb.WriteString("- `CPU / 墙钟 > 1` 说明程序同时在多个执行体上消耗 CPU，此时「墙钟长」不等于「计算量大」。\n")
	sb.WriteString("- 被动上下文切换（involuntary）= 操作系统强行切换执行流的次数（并非程序主动让出）。\n\n")

	// 时间线抽样：把 CPU 与事件循环活跃度按时间铺开，用于看出「哪一段时间在等」。
	if len(b.Attribution.Timeline) > 0 {
		fmt.Fprintf(sb, "### 2.1 时间线抽样（每 %.1f ms 一点，最多 24 行）\n\n", b.Attribution.Probe.SampleIntervalMs)
		sb.WriteString("| t(ms) | CPU user(ms) | CPU sys(ms) | 事件循环 active(ms) | 事件循环 idle(ms) | RSS |\n|---|---|---|---|---|---|\n")
		for _, s := range pickTimeline(b.Attribution.Timeline, 24) {
			fmt.Fprintf(sb, "| %.1f | %.3f | %.3f | %s | %s | %s |\n",
				s.TMs, s.CpuUserMs, s.CpuSystemMs, fmtOptMs(s.EluActiveMs), fmtOptMs(s.EluIdleMs), formatBytes(s.RssBytes))
		}
		sb.WriteString("\n")
	}
}

// renderWorkers 输出并发执行体的生命周期明细与聚合。
func (b *evidenceBundle) renderWorkers(sb *strings.Builder) {
	sb.WriteString("## 3. Worker 生命周期（运行 A）\n\n")
	if b.Attribution == nil {
		sb.WriteString("_本次未采集到探针数据。_\n\n")
		return
	}
	ws := b.Attribution.Workers
	s := summarizeWorkers(ws, b.Attribution.Total.WallMs)
	if s.Count == 0 {
		sb.WriteString("观测窗口内没有创建任何 Worker（程序走的是单执行体路径）。\n\n")
		return
	}
	fmt.Fprintf(sb, "共观测到 **%d** 次 Worker 创建。三个阶段分开记录：\n\n", s.Count)
	sb.WriteString("1. `new Worker()` 调用本身阻塞调用方多久；\n")
	sb.WriteString("2. 从调用到 Worker 可通信（`online` 事件）；\n")
	sb.WriteString("3. 从可通信到吐出第一个结果（`message` 事件）—— 这一段才是 Worker 真的在算的时间。\n\n")

	sb.WriteString("### 3.1 聚合\n\n")
	sb.WriteString("| 指标 | 中位数(ms) | 最大(ms) |\n|---|---|---|\n")
	fmt.Fprintf(sb, "| 从调用 `new Worker()` 到 `online` | %.3f | %.3f |\n", s.OnlineMedianMs, s.OnlineMaxMs)
	fmt.Fprintf(sb, "| 从 `new Worker()` 返回到 `online` | %.3f | — |\n", round3(s.OnlineMedianMs-s.CtorMedianMs))
	fmt.Fprintf(sb, "| 从 `online` 到收到首条结果 | %.3f | — |\n", s.AfterOnlineMedianMs)
	fmt.Fprintf(sb, "| `new Worker()` 调用自身阻塞 | %.3f | — |\n", s.CtorMedianMs)
	fmt.Fprintf(sb, "| 从调用到收到首条结果 | %.3f | — |\n", s.FirstMessageMedianMs)
	sb.WriteString("\n")

	sb.WriteString("### 3.2 按「同批创建」聚合\n\n")
	sb.WriteString("相邻两次创建间隔 ≤ 5ms 视为同一批（同一批是同时启动的，因此「这批多久就绪」= 最慢者的耗时，不能求和）。\n")
	sb.WriteString("批次区间按「第一个开始构造 → 最后一个产出结果」计：Worker 可能在下一批开始之后才退出，用 exit 收尾会让相邻批次重叠。\n\n")
	sb.WriteString("| 批次 | 起始# | 数量 | 首个创建→最后一个产出结果(ms) | 最慢一个变为可用(ms) | 全部可用后到首条结果(ms) |\n|---|---|---|---|---|---|\n")
	for i, c := range s.Cohorts {
		fmt.Fprintf(sb, "| %d | %d | %d | %.3f | %.3f | %.3f |\n", i+1, c.FirstSeq, c.Count, c.SpanMs, c.StartupMs, c.ReadyToResultMs)
	}
	sb.WriteString("\n")
	t := b.Attribution.Total
	fmt.Fprintf(sb, "累计：所有批次的关键路径共 **%.3f ms**（占墙钟 %.2f%%）；其中「等 Worker 变为可用」累计 **%.3f ms**（占墙钟 %.2f%%）。\n\n",
		s.CohortSpanMs, percentOf(s.CohortSpanMs, t.WallMs), s.StartupWallMs, percentOf(s.StartupWallMs, t.WallMs))

	// 明细表：前 40 行足够看出模式，超出部分明确标注「其余省略」而不是静默截断。
	sb.WriteString("### 3.3 逐个明细\n\n")
	sb.WriteString("| # | 入口 | 创建时刻(ms) | `new Worker()`(ms) | → online(ms) | → 首条消息(ms) | → exit(ms) | 退出码 |\n|---|---|---|---|---|---|---|---|\n")
	limit := len(ws)
	if limit > 40 {
		limit = 40
	}
	for _, w := range ws[:limit] {
		fmt.Fprintf(sb, "| %d | %s | %.3f | %.3f | %s | %s | %s | %s |\n",
			w.Seq, escapeCell(w.Script), w.StartAtMs, w.CtorMs,
			fmtOptMs(w.OnlineMs), fmtOptMs(w.FirstMessageMs), fmtOptMs(w.ExitMs), fmtOptInt(w.ExitCode))
	}
	if len(ws) > limit {
		fmt.Fprintf(sb, "\n其余 %d 条同上模式，已在 `%s` 中完整保留。\n", len(ws)-limit, evidenceRuntimeFile)
	}
	sb.WriteString("\n")
}

// renderMainProfile 输出主线程调用树、自底向上热点、按位置归因。
func (b *evidenceBundle) renderMainProfile(sb *strings.Builder) {
	sb.WriteString("## 4. 主线程 CPU Profile（运行 B）\n\n")
	if b.MainProfile == nil {
		sb.WriteString("_本次未产出主线程 .cpuprofile。_\n\n")
		return
	}
	d := b.MainProfile
	fmt.Fprintf(sb, "采样 %d 个，跨度 %.3f ms，平均采样间隔 %.3f ms。百分比都以**总采样数**为分母，\n", d.SampleNum, d.DurationMs, d.IntervalMs)
	sb.WriteString("因此 `(idle)` 这类合成节点本身就是一条重要读数，已一并保留（历史实现会把它们过滤掉）。\n\n")

	sb.WriteString("### 4.1 自顶向下调用树（self% / 含子树%）\n\n")
	sb.WriteString("```\n")
	// 探针帧不打印但继续下潜（见 cpuNode.isInstrument）：观测工具自己的栈帧
	// 如果出现在「热点」里，等于报告在展示自己制造的噪声。
	var walk func(n *cpuNode, depth int)
	walk = func(n *cpuNode, depth int) {
		if n == nil {
			return
		}
		if n.excluded() {
			return // 采样回调子树整棵不显示（它是观测工具的固定开销）
		}
		next := depth
		if !n.isInstrument() {
			cumPct := d.pct(n.cumulative)
			if depth > 0 && cumPct < 1.0 {
				return // 低于 1% 的子树不展开，否则树会淹没在细节里
			}
			indent := strings.Repeat("  ", depth)
			fmt.Fprintf(sb, "%s%s  [self %.1f%% / cum %.1f%%]\n", indent, n.display(), d.pct(n.Self), cumPct)
			next = depth + 1
		}
		children := append([]*cpuNode(nil), n.Children...)
		sortNodesByCumulative(children)
		for _, c := range children {
			if next <= 5 {
				walk(c, next)
			}
		}
	}
	walk(d.Root, 0)
	sb.WriteString("```\n\n")

	sb.WriteString("### 4.2 自底向上热点（自身消耗 CPU 最多的函数 + 主要调用来源）\n\n")
	sb.WriteString("| 函数 | 位置 | self 样本 | self% | 估算 self 时长(ms) | 主要调用来源 |\n|---|---|---|---|---|---|\n")
	for i, n := range d.sortedBySelf() {
		if i >= 20 {
			break
		}
		caller := "—"
		if c := primaryCaller(n); c != nil {
			caller = c.display()
		}
		fmt.Fprintf(sb, "| %s | %s | %d | %.1f%% | %.3f | %s |\n",
			escapeCell(n.name()), locOrDash(n.location()), n.Self, d.pct(n.Self), d.selfMs(n.Self), escapeCell(caller))
	}
	sb.WriteString("\n")

	sb.WriteString("### 4.3 按「文件:行」归因\n\n")
	sb.WriteString("| 位置 | 函数 | self 样本 | self% | 估算 self 时长(ms) |\n|---|---|---|---|---|\n")
	for i, a := range d.attributionByLocation() {
		if i >= 20 {
			break
		}
		fmt.Fprintf(sb, "| %s | %s | %d | %.1f%% | %.3f |\n", locOrDash(a.Location), escapeCell(a.Function), a.Samples, a.Percent, a.Milli)
	}
	sb.WriteString("\n")
}

// renderWorkerProfiles 输出 worker 线程内部画像（补上主线程火焰图上看不见的那一段）。
func (b *evidenceBundle) renderWorkerProfiles(sb *strings.Builder) {
	sb.WriteString("## 5. Worker 内部画像（运行 B）\n\n")
	wp := b.WorkerProfile
	if wp.Files == 0 {
		sb.WriteString("_本次未采集到 worker 内部画像。_\n\n")
		return
	}
	fmt.Fprintf(sb, "共 %d 个 worker 各自采集了自身进程内的 CPU profile，合计 %d 个样本；\n", wp.Files, wp.Samples)
	fmt.Fprintf(sb, "每个 worker 从「自己第一行 JS 开始」到事件循环空，中位时长 **%.3f ms**。\n\n", wp.WallMsMedian)

	sb.WriteString("⚠️ 本节数据来自运行 B（保留了向 worker 注入的探针）。注入本身会让 worker 的启动变慢，\n")
	sb.WriteString("因此这里**只看占比**（线程内部的时间都花在哪一类代码上），不要用绝对时长。\n\n")

	sb.WriteString("### 5.1 跨线程合并的自身消耗归因\n\n")
	sb.WriteString("| 位置 | 函数 | 样本 | 占比 |\n|---|---|---|---|\n")
	limit := len(wp.Attribution)
	if limit > 20 {
		limit = 20
	}
	for _, a := range wp.Attribution[:limit] {
		fmt.Fprintf(sb, "| %s | %s | %d | %.1f%% |\n", locOrDash(a.Location), escapeCell(a.Function), a.Samples, a.Percent)
	}
	sb.WriteString("\n")

	sb.WriteString("### 5.2 逐个 Worker\n\n")
	sb.WriteString("| threadId | Worker 内墙钟(ms) | 样本数 |\n|---|---|---|\n")
	rows := wp.PerWorker
	if len(rows) > 24 {
		rows = rows[:24]
	}
	for _, r := range rows {
		fmt.Fprintf(sb, "| %d | %.3f | %d |\n", r.ThreadID, r.WallMs, r.SampleCount)
	}
	if len(wp.PerWorker) > len(rows) {
		fmt.Fprintf(sb, "\n其余 %d 个 Worker 同上，原始画像已完整落盘。\n", len(wp.PerWorker)-len(rows))
	}
	sb.WriteString("\n")
}

// renderProgramSelfReport 输出被测程序自己上报的指标（与基线数字对齐用）。
func (b *evidenceBundle) renderProgramSelfReport(sb *strings.Builder) {
	sb.WriteString("## 6. 被测程序自报指标（运行 A 的 stdout）\n\n")
	if b.ProgramSelf == nil {
		sb.WriteString("_本次运行没有解析到程序自报的结构化结果。_\n\n")
		return
	}
	r := b.ProgramSelf
	sb.WriteString("| 字段 | 值 |\n|---|---|\n")
	if r.Status != "" {
		writeRow(sb, "status", r.Status)
	}
	fmt.Fprintf(sb, "| latency_ms | %.3f |\n", r.LatencyMs)
	fmt.Fprintf(sb, "| cpu_seconds | %.6f |\n", r.CPUSeconds)
	fmt.Fprintf(sb, "| throughput | %.3f |\n", r.Throughput)
	fmt.Fprintf(sb, "| memory_bytes | %s |\n", formatBytes(r.MemoryBytes))
	if r.Checksum != "" {
		writeRow(sb, "checksum", r.Checksum)
	}
	if r.Correctness != nil {
		writeRow(sb, "correctness", fmt.Sprintf("%v", *r.Correctness))
	}
	if r.Workers > 0 {
		writeRow(sb, "workers", fmt.Sprintf("%d", r.Workers))
	}
	if r.Size > 0 {
		writeRow(sb, "size", fmt.Sprintf("%d", r.Size))
	}
	if r.Rounds > 0 {
		writeRow(sb, "rounds", fmt.Sprintf("%d", r.Rounds))
	}
	sb.WriteString("\n")
	if b.OutputA != "" {
		sb.WriteString("原始输出（截断）：\n\n```\n")
		sb.WriteString(b.OutputA)
		sb.WriteString("\n```\n\n")
	}
}

// renderFiles 列出证据目录里的原始文件（模型可能想直接读原始样本）。
func (b *evidenceBundle) renderFiles(sb *strings.Builder) {
	sb.WriteString("## 7. 证据文件清单\n\n")
	sb.WriteString("| 文件 | 内容 |\n|---|---|\n")
	rows := [][2]string{
		{evidenceDiagnosticsMD, "本文件（人/模型可读的完整诊断）"},
		{evidenceDiagnosticsJSON, "同内容的机器可读版本"},
		{evidenceRuntimeFile, "运行 A 的原始探针数据（时间线、Worker 逐个记录）"},
	}
	if b.Instrumented != nil {
		rows = append(rows, [2]string{evidenceInstrumentedFile, "运行 B 的原始探针数据（含注入，占比可用、绝对时长不可用）"})
	}
	if b.MainProfile != nil {
		rows = append(rows, [2]string{evidenceMainProfileFile, "主线程 V8 CPU profile 原始 JSON（可用 Chrome DevTools 打开）"})
	}
	if b.WorkerProfile.Files > 0 {
		rows = append(rows, [2]string{"runtime-instrumented.json.<threadId>.worker.json", "各 worker 线程内部的 CPU profile 原始样本"})
	}
	rows = append(rows, [2]string{"../probe/rsi_probe.cjs", "本次使用的采集探针（可自行重跑：node --require <此文件> <入口> <原参数>）"})
	for _, r := range rows {
		fmt.Fprintf(sb, "| `%s/%s` | %s |\n", b.RelDir, r[0], r[1])
	}
	sb.WriteString("\n")
}

// ---- 渲染小工具 ----

// writeRow 写一行两列表格。
func writeRow(sb *strings.Builder, key, value string) {
	fmt.Fprintf(sb, "| %s | %s |\n", key, value)
}

// escapeCell 转义表格里的竖线与换行，避免 Markdown 表格被内容打断。
func escapeCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", "")
	return s
}

// locOrDash 把可能为空的位置串渲染成破折号。
func locOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return escapeCell(s)
}

// dashIfEmpty 空值显示为破折号（避免表格里出现空洞）。
func dashIfEmpty(s string) string {
	if strings.TrimSpace(s) == "" || strings.TrimSpace(s) == "/" {
		return "—"
	}
	return escapeCell(s)
}

// codeOrDash 把值渲染成行内代码（空值显示破折号）。
func codeOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return "`" + escapeCell(s) + "`"
}

// fmtOptMs 渲染可空毫秒值。
func fmtOptMs(v *float64) string {
	if v == nil {
		return "—"
	}
	return fmt.Sprintf("%.3f", *v)
}

// fmtOptInt 渲染可空整数。
func fmtOptInt(v *int) string {
	if v == nil {
		return "—"
	}
	return fmt.Sprintf("%d", *v)
}

// formatBytes 把字节数渲染成人类可读（保留一位小数）。
func formatBytes(v int64) string {
	const kb = 1024
	switch {
	case v <= 0:
		return "—"
	case v < kb:
		return fmt.Sprintf("%d B", v)
	case v < kb*kb:
		return fmt.Sprintf("%.1f KB", float64(v)/kb)
	default:
		return fmt.Sprintf("%.2f MB", float64(v)/(kb*kb))
	}
}

// pickTimeline 从时间线里等距抽最多 n 个采样点（保留首尾）。
//
// 为什么不直接全部输出：长任务的采样点可达数万行，Markdown 会被撑爆，
// 而「等距抽样 + 完整原始数据落盘」既保证可读性又不丢信息。
func pickTimeline(all []probeTimeline, n int) []probeTimeline {
	if n <= 0 || len(all) <= n {
		return all
	}
	out := make([]probeTimeline, 0, n)
	step := float64(len(all)-1) / float64(n-1)
	for i := 0; i < n; i++ {
		out = append(out, all[int(float64(i)*step+0.5)])
	}
	return out
}

// sortNodesByCumulative 按含子树样本数降序（同值时按函数名升序，保证输出确定性）。
func sortNodesByCumulative(nodes []*cpuNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if a.cumulative != b.cumulative {
			return a.cumulative > b.cumulative
		}
		if a.Function != b.Function {
			return a.Function < b.Function
		}
		return a.Line < b.Line
	})
}

package jsadapter

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// 本文件把 V8 `.cpuprofile` 从「一堆函数名」还原成可读的调用树与热点归因。
//
// # 为什么必须重做解析
//
// 历史上的 parseCPUProfile 只做了一件事：把每个节点的 hitCount 按函数名累加，返回
// 一个 []string。这丢掉了 profile 里 95% 的信息：
//   - 调用关系（谁是根、谁调用了谁）—— 看不到「这些时间是被谁带进来的」；
//   - 位置（文件/行号）—— 无法定位到代码，只能靠猜函数名；
//   - 占比（self / cumulative）—— 「命中 5 次」是多是少完全取决于总样本数；
//   - 非业务节点（(idle) / (program) / (garbage collector)）—— 被过滤掉之后，
//     「主线程 84% 的时间是空闲」这个关键事实直接消失，剩下的 16% 看起来像是全部。
//
// 因此这里保留完整节点图，并提供三种视图：自顶向下调用树、自底向上热点、按位置归因。
// 唯一被刻意保留的行为是「热点函数名列表」——它仍由 parseCPUProfile 产出，供
// LocateHotspots 做函数级 Patch 定位，语义与之前逐字节一致。

// cpuProfileNodeFile 是 `.cpuprofile` 里单个节点的 JSON 形态。
type cpuProfileNodeFile struct {
	ID        int   `json:"id"`
	HitCount  int   `json:"hitCount"`
	Children  []int `json:"children"`
	CallFrame struct {
		FunctionName string `json:"functionName"`
		URL          string `json:"url"`
		LineNumber   int    `json:"lineNumber"`
		ColumnNumber int    `json:"columnNumber"`
	} `json:"callFrame"`
}

// cpuNode 是解析后的节点（带父子指针，便于上下双向遍历）。
type cpuNode struct {
	ID         int
	Function   string
	URL        string
	Line       int // 1 基行号（V8 的 lineNumber 是 0 基）
	Column     int
	Self       int // hitCount：采样落在「本函数自身」的次数
	Children   []*cpuNode
	Parent     *cpuNode
	cumulative int // 含子树的自命中数，parse 后一次性算出
}

// location 返回「文件:行」形式的定位串（无 URL 时返回空串，由渲染层显示破折号）。
//
// 刻意不退回函数名：`memoryUsage` 这类原生绑定的 URL 为空，若拿函数名顶替，
// 表格里会出现「函数 memoryUsage / 位置 memoryUsage」这种自我重复的噪声行。
func (n *cpuNode) location() string {
	if n == nil || n.URL == "" {
		return ""
	}
	url := shortURL(n.URL)
	if n.Line > 0 {
		return fmt.Sprintf("%s:%d", url, n.Line)
	}
	return url
}

// display 返回「函数名 @ 位置」的展示串。
func (n *cpuNode) display() string {
	name := n.name()
	if loc := n.location(); loc != "" {
		return name + " @ " + loc
	}
	return name
}

// name 返回函数名（匿名函数统一显示为 (anonymous)，避免表格出现空白单元格）。
func (n *cpuNode) name() string {
	if n == nil || strings.TrimSpace(n.Function) == "" {
		return "(anonymous)"
	}
	return n.Function
}

// instrumentMarker 是探针模块的文件名标记：带这个标记的节点是「观测工具自己的帧」，
// 必须在归因时排除。
//
// 为什么必须排除：探针在主线程里做定时采样、在 Worker 构造上挂监听，这些都会真实占用
// CPU 采样。把它们算进热点，会让报告出现「瓶颈是 rsi_probe.cjs」这种由观测行为制造的
// 假热点 —— 自己制造噪声再自己报告，比不报告更糟。
// 排除是**透明**的：节点自身不计，但它的子树照常统计（探针调用的原生函数仍归原生）。
const instrumentMarker = "rsi_probe.cjs"

// instrumentSampleTick 是探针里「定时采样回调」的函数名。
//
// 两种探针帧必须区别对待，否则报告一定错一头：
//   - **采样回调**（本名字）：它调用的 process.cpuUsage / memoryUsage / ELU 全是
//     探针自己的开销，整棵子树都要剔除；
//   - **Worker 构造包装**（RsiProbedWorker）：它是透明壳，壳内 super() 展开的
//     线程创建过程是真业务开销，壳本身要剔除、子节点必须保留。
const instrumentSampleTick = "rsiProbeSampleTick"

// isInstrument 报告该节点是否是采集探针自身的栈帧。
func (n *cpuNode) isInstrument() bool {
	return n != nil && strings.Contains(filepathToSlash(n.URL), instrumentMarker)
}

// isProbeOverhead 报告该节点是否落在「探针定时采样回调」的子树里（含回调自身）。
//
// 沿父链判定而不是只比对当前节点：native 函数（cpuUsage / memoryUsage /
// eventLoopUtilization）的 url 为空，无法靠文件名识别，只能靠「谁调用了它」判断。
func (n *cpuNode) isProbeOverhead() bool {
	for p := n; p != nil; p = p.Parent {
		if p.Function == instrumentSampleTick {
			return true
		}
	}
	return false
}

// excluded 报告该节点是否完全不计入归因。
//
// 注意与 isInstrument 的区别：采样回调子树「整棵剔除」（excluded），
// Worker 包装壳只剔除自身（仍然计入遍历，由调用方决定是否显示）。
func (n *cpuNode) excluded() bool {
	return n != nil && n.isProbeOverhead()
}

// isSynthetic 报告该节点是否是 V8 的合成节点（不是真实业务函数）。
//
// 这些节点必须**保留**在报告里：它们恰恰承载了「时间根本没花在业务代码上」这个判断，
// 例如 (idle)=主线程在等异步结果、(garbage collector)=在回收、(program)=引擎自身。
func (n *cpuNode) isSynthetic() bool {
	switch n.Function {
	case "", "(root)", "(program)", "(idle)", "(garbage collector)", "(unknown)":
		return true
	}
	return false
}

// shortURL 把 V8 的 url 压成可读短名（保留最后两段，避免绝对路径泄进报告）。
func shortURL(url string) string {
	if url == "" {
		return ""
	}
	if strings.HasPrefix(url, "node:") {
		return url
	}
	parts := strings.Split(filepathToSlash(url), "/")
	if len(parts) <= 2 {
		return url
	}
	return strings.Join(parts[len(parts)-2:], "/")
}

// filepathToSlash 把反斜杠统一为斜杠（V8 在 Windows 上给的是反斜杠）。
func filepathToSlash(p string) string { return strings.ReplaceAll(p, "\\", "/") }

// cpuProfileDoc 是一份完整解析后的 profile。
type cpuProfileDoc struct {
	Root      *cpuNode
	Nodes     []*cpuNode
	SampleNum int
	// IntervalMs 是相邻两个采样的平均间隔（由 endTime-startTime 与样本数推出）。
	// V8 的 .cpuprofile 不记录 --cpu-prof-interval，只能反推。
	IntervalMs float64
	// DurationMs 是 profile 覆盖的墙钟跨度。
	DurationMs float64
}

// parseFullCPUProfile 解析 V8 `.cpuprofile` 字节流为节点图。
func parseFullCPUProfile(data []byte) (*cpuProfileDoc, error) {
	var prof cpuProfileFile
	if err := json.Unmarshal(data, &prof); err != nil {
		return nil, err
	}
	return buildCPUProfileDoc(&prof)
}

// buildCPUProfileDoc 把已反序列化的 profile 装配成节点图。
//
// 与 parseFullCPUProfile 分开的原因：worker 内部画像的 profile 是嵌在另一份 JSON 里
// 的（`<out>.<id>.worker.json` 的 profile 字段），已经由外层 Unmarshal 处理过一遍，
// 再序列化-反序列化一次纯属浪费；两条入口共用同一份装配逻辑，避免两份实现漂移。
func buildCPUProfileDoc(prof *cpuProfileFile) (*cpuProfileDoc, error) {
	if prof == nil || len(prof.Nodes) == 0 {
		return nil, fmt.Errorf("profile 不含任何节点")
	}

	byID := make(map[int]*cpuNode, len(prof.Nodes))
	doc := &cpuProfileDoc{}
	for _, raw := range prof.Nodes {
		n := &cpuNode{
			ID:       raw.ID,
			Function: raw.CallFrame.FunctionName,
			URL:      raw.CallFrame.URL,
			Line:     raw.CallFrame.LineNumber + 1,
			Column:   raw.CallFrame.ColumnNumber + 1,
			Self:     raw.HitCount,
		}
		byID[raw.ID] = n
		doc.Nodes = append(doc.Nodes, n)
	}
	childSeen := make(map[int]bool, len(prof.Nodes))
	for _, raw := range prof.Nodes {
		parent := byID[raw.ID]
		if parent == nil {
			continue
		}
		for _, cid := range raw.Children {
			child := byID[cid]
			if child == nil {
				continue
			}
			child.Parent = parent
			parent.Children = append(parent.Children, child)
			childSeen[cid] = true
		}
	}
	// 根 = 唯一没有父亲的节点。V8 通常把根放在 nodes[0]，但不依赖这个顺序：
	// 顺序在合并多份 profile / 裁剪节点时会变，靠「没父亲」判定永远正确。
	for _, n := range doc.Nodes {
		if !childSeen[n.ID] && n.Parent == nil {
			doc.Root = n
			break
		}
	}
	if doc.Root == nil {
		doc.Root = doc.Nodes[0]
	}

	// cumulative 自底向上累加（后序），避免递归过深时爆栈，用迭代式后序。
	computeCumulative(doc.Root)

	doc.SampleNum = len(prof.Samples)
	doc.DurationMs = (prof.EndTime - prof.StartTime) / 1000.0
	if doc.SampleNum > 0 && doc.DurationMs > 0 {
		doc.IntervalMs = doc.DurationMs / float64(doc.SampleNum)
	}
	return doc, nil
}

// computeCumulative 迭代计算每个节点的「含子树样本数」。
func computeCumulative(root *cpuNode) {
	if root == nil {
		return
	}
	order := make([]*cpuNode, 0, 64)
	stack := []*cpuNode{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		order = append(order, n)
		stack = append(stack, n.Children...)
	}
	// 逆前序 = 一种合法的后序（父一定排在子之后），足够做自底向上累加。
	//
	// 探针节点按「透明」处理：自身计 0，但子树照常累加。这样「(idle) 占 84%」
	// 与「程序自身的子树占比」用的是同一个分母，累计百分比不会超过 100%。
	for i := len(order) - 1; i >= 0; i-- {
		n := order[i]
		switch {
		case n.excluded():
			// 采样回调子树整棵不计（含其子树）：它是观测工具的固定开销。
			n.cumulative = 0
		case n.isInstrument():
			// 透明壳：自身不计，子树照常累加。
			n.cumulative = 0
		default:
			n.cumulative = n.Self
		}
		for _, c := range n.Children {
			n.cumulative += c.cumulative
		}
	}
}

// totalSelf 返回「被测程序自身」的样本总数，是百分比的分母。
//
// 探针自身的命中被排除（见 isInstrument）：分母必须与分子同口径，
// 否则排除分子却不排除分母，算出来的占比会系统性偏小。
func (d *cpuProfileDoc) totalSelf() int {
	if d == nil {
		return 0
	}
	total := 0
	for _, n := range d.Nodes {
		if n.isInstrument() || n.excluded() {
			continue
		}
		total += n.Self
	}
	return total
}

// pct 把样本数换算成占总样本的百分比。
func (d *cpuProfileDoc) pct(count int) float64 {
	total := d.totalSelf()
	if total <= 0 {
		return 0
	}
	return float64(count) * 100 / float64(total)
}

// selfMs 把样本数换算成毫秒（用平均采样间隔）。
func (d *cpuProfileDoc) selfMs(count int) float64 {
	return float64(count) * d.IntervalMs
}

// sortedBySelf 返回按自命中数降序排列的节点（同值时按函数名、行号升序保证确定性）。
//
// 按「函数 + 位置」去重：V8 会为同一函数在相同位置生成多个节点（不同调用点的
// 独立节点），逐节点列出会让报告出现两条一模一样的行，读者无法判断该看哪个。
// 保留自命中数最大的那一个节点（它的调用来源最有代表性）。
func (d *cpuProfileDoc) sortedBySelf() []*cpuNode {
	best := map[string]*cpuNode{}
	for _, n := range d.Nodes {
		if n.Self == 0 || n.isInstrument() || n.excluded() {
			continue
		}
		key := n.Function + "\x00" + n.location()
		if cur, ok := best[key]; !ok || n.Self > cur.Self {
			best[key] = n
		}
	}
	out := make([]*cpuNode, 0, len(best))
	for _, n := range best {
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Self != out[j].Self {
			return out[i].Self > out[j].Self
		}
		if out[i].Function != out[j].Function {
			return out[i].Function < out[j].Function
		}
		return out[i].Line < out[j].Line
	})
	return out
}

// primaryCaller 返回「主要的调用来源」：向上找到第一个非合成祖先。
//
// 为什么要跳过合成祖先：父子链常常是 `foo ← (anon) ← (anon) ← (root)`，
// 直接报父亲等于报了一串匿名壳，对定位毫无帮助。跳到第一个有名字的祖先才能回答
// 「是谁把时间带进来的」。
func primaryCaller(n *cpuNode) *cpuNode {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.isSynthetic() || p.isInstrument() || p.excluded() || strings.TrimSpace(p.Function) == "" {
			continue
		}
		return p
	}
	return nil
}

// selfAttribution 是按「函数 + 位置」聚合后的自命中归因。
type selfAttribution struct {
	Function string
	Location string
	Samples  int
	Percent  float64
	Milli    float64
}

// attributionByLocation 按「函数 + 文件:行」聚合自命中，降序返回。
//
// 为什么要按位置而不是按函数名聚合：同名函数可能来自不同文件（`sum`、`main`、
// `render` 无处不在），只按名字聚合会把两个完全无关的实现混成一条，
// 拿到报告的人无法据此判断该看哪个文件。
func (d *cpuProfileDoc) attributionByLocation() []selfAttribution {
	type key struct {
		fn  string
		loc string
	}
	agg := map[key]int{}
	for _, n := range d.Nodes {
		if n.Self == 0 || n.isInstrument() || n.excluded() {
			continue
		}
		agg[key{fn: n.Function, loc: n.location()}] += n.Self
	}
	out := make([]selfAttribution, 0, len(agg))
	for k, v := range agg {
		fn := k.fn
		if strings.TrimSpace(fn) == "" {
			fn = "(anonymous)"
		}
		out = append(out, selfAttribution{
			Function: fn,
			Location: k.loc,
			Samples:  v,
			Percent:  d.pct(v),
			Milli:    d.selfMs(v),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Samples != out[j].Samples {
			return out[i].Samples > out[j].Samples
		}
		if out[i].Function != out[j].Function {
			return out[i].Function < out[j].Function
		}
		return out[i].Location < out[j].Location
	})
	return out
}

package experiment

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

// 本文件实现 ④-5b 的**工作负载快照与样本容器**。
//
// 依据：设计 §7.2「结果可信」第 1 条（重复次数 ≥ MinRepeats）；
// codex 第二阶段评审指出「预热降级是统计有效性风险」。
//
// 这两件事被放在同一个 PR 不是偶然：它们回答同一个问题 ——
// **「这份指标到底是在什么条件下测出来的」**。
// 负载决定条件，样本标记记录条件的破坏情况。

// MinRepeats 是最小重复轮次（设计 §7.2 第 1 条，默认 3）。
//
// 少于 3 轮时 BCa Bootstrap 的置信区间宽度会大到无法区分
// 「真的改善」与「噪声」—— 而报告上它照样显示「显著改善」。
const MinRepeats = 3

// MaxRepeats 是单次实验的轮次上限。
//
// 不设上限的后果：配置写 1000 轮就真跑 1000 轮，而预算按
// 「1 次实验」扣 —— 配额被单次实验吃光。
const MaxRepeats = 50

// WorkloadSnapshot 是冻结的工作负载。
//
// 为什么需要「快照」而不直接用 benchmark.Workload：
// 快照有指纹、可校验、可落库对账。裸结构体传参时，
// 「这次实验用的并发度是多少」只能从日志里翻。
type WorkloadSnapshot struct {
	ID              string
	DurationSeconds int
	WarmupSeconds   int
	Concurrency     int
	RequestRate     int
}

// Fingerprint 计算负载指纹。
//
// 格式：sha256("rsi-workload-v1:" + "id|duration|warmup|concurrency|rate")
//
// 用竖线分隔而非 JSON：字段全是标量，没有嵌套结构，
// JSON 只是多了一层转义。更要紧的是**不受 map 遍历顺序影响** ——
// 这里本来就没有 map，格式就不会因 Go 版本变化而漂移。
//
// 每个字段都必须参与：漏一个的后果是「改了负载却命中旧缓存」，
// 而报告里的数字看起来正常，实际跑的是另一个负载。
func (w WorkloadSnapshot) Fingerprint() (string, error) {
	if err := w.validate(); err != nil {
		return "", err
	}
	raw := fmt.Sprintf("%s|%d|%d|%d|%d",
		w.ID, w.DurationSeconds, w.WarmupSeconds, w.Concurrency, w.RequestRate)
	sum := sha256.Sum256([]byte("rsi-workload-v1:" + raw))
	return hex.EncodeToString(sum[:]), nil
}

// validate 校验负载合法性。
//
// 三条必须拒绝的输入，理由都不是「格式不对」而是「语义歧义」：
//
//	并发 0     ⇒ 「不限并发」还是「不跑」？两种理解都成立
//	时长 0     ⇒ 「跑到结束」还是「立刻结束」？
//	预热 ≥ 时长 ⇒ 预热占满全程，正式采样窗口为 0
func (w WorkloadSnapshot) validate() error {
	if w.ID == "" {
		return fmt.Errorf("工作负载缺 ID：无法在报告里引用")
	}
	if w.DurationSeconds <= 0 {
		return fmt.Errorf("工作负载时长必须为正，实际 %d", w.DurationSeconds)
	}
	if w.Concurrency <= 0 {
		return fmt.Errorf("工作负载并发必须为正，实际 %d", w.Concurrency)
	}
	if w.WarmupSeconds < 0 {
		return fmt.Errorf("预热时长不能为负，实际 %d", w.WarmupSeconds)
	}
	if w.WarmupSeconds >= w.DurationSeconds {
		return fmt.Errorf("预热时长 %d 不小于总时长 %d：正式采样窗口为 0",
			w.WarmupSeconds, w.DurationSeconds)
	}
	if w.RequestRate < 0 {
		return fmt.Errorf("请求速率不能为负，实际 %d", w.RequestRate)
	}
	return nil
}

// ValidateRepeatCount 校验并归一化重复轮次。
//
// 三个规则：
//
//	低于 MinRepeats ⇒ 报错（不是压到下限）
//	    压到下限会让「配置写 1 轮」的实验悄悄变成 3 轮，
//	    而报告里写的是 1 轮 —— 数字对不上，且单样本检验的
//	    风险被掩盖了。
//	高于 MaxRepeats ⇒ 压到上限（不报错）
//	    压上限是安全的：多跑几轮只是浪费，不会让结论错。
//	    报错则会让一个「想跑 60 轮」的合法意图失败。
//	0 或负         ⇒ 报错（与「低于下限」同因）
func ValidateRepeatCount(rounds int) (int, error) {
	if rounds < MinRepeats {
		return 0, fmt.Errorf(
			"重复轮次 %d 低于下限 %d：单样本/双样本无法做显著性检验，报告却会显示「显著」",
			rounds, MinRepeats)
	}
	if rounds > MaxRepeats {
		return MaxRepeats, nil
	}
	return rounds, nil
}

// MetricSample 是一轮的采样结果。
type MetricSample struct {
	// Round 是轮次（1-based）。
	Round int
	// Values 是本轮各指标取值。
	Values map[string]float64
	// ColdStart 表示这是首轮（可能受页缓存/连接池/JIT 未预热影响）。
	//
	// 标出来让统计层**能**决定是否剔除，但**不默认剔除**：
	// n=3 时剔掉首轮只剩 2 个，低于 MinRepeats。
	ColdStart bool
	// WarmupDegraded 表示本轮处于「预热降级」状态。
	//
	// codex 评审的关键点：降级后样本可能混入冷启动、缓存未命中、
	// JIT 未完成的观测。若降级与候选特征相关，偏差**不是随机噪声**，
	// 加样本也消不掉 —— 所以必须标记，让统计层能分层或告警。
	WarmupDegraded bool
	// DegradedReason 是降级原因。
	DegradedReason string
	// Unusable 表示本轮数据不可用于统计
	// （程序崩溃、正确性校验失败、预热阻断后强行产出的轮次）。
	//
	// 与「性能差」是两件事：不可用是「没测到」，性能差是「测到了但不好」。
	Unusable bool
}

// NewMetricSample 构造一轮采样，并自动标记首轮为冷启动。
//
// 为什么首轮标记放在构造函数而不是 MarkWarmupDegraded 里：
// 两者语义正交 —— 「首轮」与「预热降级」是独立的事实。
// 混在一起会让「预热正常但首轮仍偏冷」的情况漏标，
// 也会让「降级发生在第 2 轮」时错误地把首轮标记塞进去。
func NewMetricSample(round int, values map[string]float64) MetricSample {
	return MetricSample{
		Round:     round,
		Values:    values,
		ColdStart: round == 1,
	}
}

// MarkWarmupDegraded 把降级标记写到**副本**上并返回。
//
// 不原地修改：调用方可能还持有原切片（例如用于对比），
// 原地改会让它的数据被悄悄污染，而它自己是干净的。
//
// 只标降级，不动 ColdStart —— 后者由 NewMetricSample 负责。
// 两个标记正交：可以同时为真（首轮且降级），但一个不能推出另一个。
func MarkWarmupDegraded(samples []MetricSample, reason string) []MetricSample {
	out := make([]MetricSample, len(samples))
	copy(out, samples)
	for i := range out {
		out[i].WarmupDegraded = true
		out[i].DegradedReason = reason
	}
	return out
}

// UsableSamples 剔除不可用样本。
//
// 只过滤、不判「够不够」：数量判断由调用方做，因为「剩 0 个」
// 与「剩 2 个」的处置不同（前者查原因，后者补采样）。
// 但调用方**必须**判 —— 返回空切片直接送进统计层的话，
// 统计层会判「样本不足」，而真实原因是「这几轮全部作废」。
func UsableSamples(samples []MetricSample) []MetricSample {
	out := make([]MetricSample, 0, len(samples))
	for _, s := range samples {
		if !s.Unusable {
			out = append(out, s)
		}
	}
	return out
}

// MissingMetrics 返回 required 中缺失或无效的指标（有序）。
//
// 「缺失」的判据包含三种，都必须算缺失：
//
//	键不存在      ⇒ 采集端没给
//	NaN           ⇒ 采集端给了个无法参与运算的值
//	±Inf          ⇒ 同上
//
// 只判「键不存在」时，NaN 会一路带到统计层：均值变 NaN、
// 置信区间变 NaN，报告显示「该项无法计算」—— 看起来像统计层有 bug，
// 真实原因是采集端给了 NaN。
func MissingMetrics(required []string, values map[string]float64) []string {
	var missing []string
	for _, name := range required {
		v, ok := values[name]
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	return missing
}

// SampleMetricGaps 返回每一轮的缺失指标（按轮次顺序）。
//
// 与 MissingMetrics 的区别（codex 评审指出的真实缺陷）：
//
//	MissingMetrics(required, values)  只检查**一组**取值
//	SampleMetricGaps(required, samples) 检查**每一轮**
//
// 只检查第 1 轮时，「第 1 轮完整、第 2 轮缺 throughput」会照样通过 ——
// 而统计层随后会把缺指标的样本混进计算，报告显示
// 「throughput 的中位数」实际只来自部分轮次。
func SampleMetricGaps(required []string, samples []MetricSample) []SampleMetricGap {
	var out []SampleMetricGap
	for _, s := range samples {
		if s.Unusable {
			continue
		}
		missing := MissingMetrics(required, s.Values)
		if len(missing) > 0 {
			out = append(out, SampleMetricGap{Round: s.Round, Missing: missing})
		}
	}
	return out
}

// SampleMetricGap 是某一轮的缺失指标。
type SampleMetricGap struct {
	// Round 是轮次。
	Round int
	// Missing 是该轮缺失的指标（有序）。
	Missing []string
}

// String 便于生成稳定的错误文本（落库对账用）。
func (g SampleMetricGap) String() string {
	return fmt.Sprintf("第 %d 轮缺 %s", g.Round, strings.Join(g.Missing, ","))
}

// MetricSampleCount 返回每个**必需指标**各自的有效样本数。
//
// 为什么需要按指标分别计数：
//
//	「有 3 个样本」不等于「每个指标都有 3 个样本」。
//	第 2 轮缺 throughput 时，latency 有 3 个样本、throughput 只有 2 个。
//	按「样本数」判断完整性会把后者当成合格的 3 样本 ——
//	而 2 个样本做显著性检验本身就低于最低要求。
func MetricSampleCount(required []string, samples []MetricSample) map[string]int {
	counts := make(map[string]int, len(required))
	for _, name := range required {
		counts[name] = 0
	}
	for _, s := range samples {
		if s.Unusable {
			continue
		}
		for _, name := range required {
			v, ok := s.Values[name]
			if ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
				counts[name]++
			}
		}
	}
	return counts
}

// CompleteMetricSet 判断指标集合是否完整（便捷封装）。
func CompleteMetricSet(required []string, values map[string]float64) bool {
	return len(MissingMetrics(required, values)) == 0
}

// 保证 json 包被使用（样本容器将来要序列化落库）。
var _ = json.Marshal

package worker

// 本文件是 N36 的**传输类型**：控制面在 `DispatchAndWait` 失败时拿到的错误。
//
// # 核心设计：实现现有契约，不新增第二条分类路径
//
//	RemoteFailure ──(adapter.SkipCauser)──►  optimizer.ClassifyApplySkip / ClassifyMeasureSkip
//	              ──(warmup.Coder)───────►  optimizer.skipCauseOfWarmup
//
// 后两者**一行都不改**。`ClassifyMeasureSkip` 本来就是「哨兵 → 适配器码 → 预热码 → 未知」
// 四段；本文件只是让第 2/3 段在跨进程场景下也拿得到。绝不允许在 agent / engine 里各写
// 一段 `if remote: ...` —— 那会立刻产生第二条分类路径（`skip_classify.go` 的注释已把
// 这条写成教训：两处一漂移就没人能判断哪个对）。
//
// # ★ 遮蔽陷阱：必须**条件实现** SkipCauser（N36 §6.2）
//
// `ClassifyMeasureSkip` 的顺序是：
//
//	① errors.Is(err, benchmark.ErrInsufficientWindows)
//	② adapter.CauseOfError(err)     // ← 只要返回 ok 就**终止**
//	③ skipCauseOfWarmup(err)
//	④ Unclassified
//
// 而 `adapter.CauseOfError` 只问「错误链里有没有 SkipCauser」，**不看码值**：
//
//	var causer SkipCauser
//	if !errors.As(err, &causer) { return SkipCauseUnclassified, false }
//	return causer.SkipCause(), true          // ← 码是 Unclassified 也返回 ok=true
//
// 所以如果本类型**无条件**实现 SkipCauser，「无码但有预热类别」的失败会走成：
//
//	SkipCause() → Unclassified ⇒ CauseOfError → (Unclassified, true) ⇒ ③ 被跳过
//	⇒ KindCandidateDefect 被吞 ⇒ 候选 panic 又变回「未归因」
//
// 这正是 N36 要消灭的原始症状，只是从「丢字段」变成「有字段但被遮蔽」——更难发现。
//
// ⇒ 裁决：有码返回 `*remoteFailureWithCause`（实现 SkipCauser），
//   无码返回 `*RemoteFailure`（**不**实现）。构造器收口，调用方只见 `error`。

import (
	"errors"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/warmup"
)

// remoteFailurePrefix 是既有文案前缀，**一个字不改**（N36 §7-6）：
// 文案是排障第一手信息，既有断言与日志检索都依赖它。
const remoteFailurePrefix = "远端执行失败: "

// RemoteFailure 是「远端 Job 失败」的结构化错误。
//
// ★ 它**不实现** adapter.SkipCauser —— 这是刻意的（见文件头的遮蔽陷阱）。
// 有码时由 NewRemoteFailure 返回内嵌了它的 remoteFailureWithCause。
type RemoteFailure struct {
	// JobID 是失败的远端任务 ID（排障用：能直接对到 worker 侧日志）。
	JobID string
	// Text 是人读原文（= ResultReport.Error，未加工）。
	Text string
	// Facts 是结构化事实（零值 = 旧 worker）。
	Facts FailureFacts
}

// Error 保留既有前缀与原文（N36 §7-6）。
func (e *RemoteFailure) Error() string {
	if e == nil {
		return ""
	}
	if strings.TrimSpace(e.Text) == "" {
		// 旧 worker 可能只给 rollback 事实而没填 Error；不能因此产生一个空文案。
		return strings.TrimSuffix(remoteFailurePrefix, ": ") + "（worker 未给出原因）"
	}
	return remoteFailurePrefix + e.Text
}

// Unwrap 恒返回 nil：跨进程没有可保留的错误链，**不伪造**一条。
//
// 为什么不是省略这个方法：实现 `Unwrap() error` 显式返回 nil 比「不实现」更能表达
// 「这里检查过、确实没有链」，也避免后来者以为漏了。
//
// ★ 因此**不能**靠 Unwrap 让哨兵穿透：那会让 `errors.Is/As` 沿着一条不存在的链去
// 匹配任意目标（例如「远端普通失败」意外命中某个哨兵）。哨兵走下面的 `Is`。
func (e *RemoteFailure) Unwrap() error { return nil }

// Is 让「窗口不足」哨兵在跨进程之后仍能被 `errors.Is` 命中（N36）。
//
// # 为什么必须有它（否则 InsufficientWindows 是个没人读的字段）
//
// `optimizer.ClassifyMeasureSkip` 的第一步就是
// `errors.Is(err, benchmark.ErrInsufficientWindows)`，而本类型的 `Unwrap()` 恒为 nil
// ⇒ 没有这个方法时，远端「窗口不足」会一路掉到未归因（`Unclassified`），
// 与进程内（`SAMPLE_INSUFFICIENT`，可重试）**结论不同** —— 正是 N36 要消灭的不对称。
// 而 `Facts.InsufficientWindows` 也就成了「有生产者、无消费者」的字段。
//
// # 为什么用 Is 而不是「Unwrap 返回一个包装过的 error」
//
// Unwrap 会让 `errors.Is/As` 沿链匹配**任意**目标（架构师点名的风险：一个不该命中的
// 哨兵被意外命中）。`Is` 是**枚举式**的：只承认这一个哨兵，其它目标一律 false。
func (e *RemoteFailure) Is(target error) bool {
	if e == nil || !e.Facts.InsufficientWindows {
		// ★ 未命中哨兵时必须返回 false：多认一个哨兵 = 把「基础设施失败」判成
		// 「样本不足（可重试）」，处置方向相反。
		return false
	}
	return errors.Is(target, benchmark.ErrInsufficientWindows)
}

// WarmupFailureKind 实现 warmup.Coder：把 Facts.WarmupKind 还原成结构化类别。
//
// 空 / 未知 ⇒ `KindUnspecified`（「产生方没给码」），**不是** `KindUnknown`
// （「给了码但平台没登记」）—— 两者的语义差别由 warmup 侧定义，这里不替它选。
func (e *RemoteFailure) WarmupFailureKind() warmup.Kind {
	if e == nil || e.Facts.WarmupKind == "" {
		return warmup.KindUnspecified
	}
	return warmup.Kind(e.Facts.WarmupKind)
}

// FailureStage 返回失败阶段（未知 ⇒ FailureStageUnknown）。
func (e *RemoteFailure) FailureStage() FailureStage {
	if e == nil {
		return FailureStageUnknown
	}
	return e.Facts.Stage
}

// FailureWarnings 返回「成功但可能不算数」的告警（可能为空）。
//
// 单独给一个访问器：消费方拿到的静态类型是 `error`，不该为了读告警而做一次
// `errors.As` 之外的字段猜解。
func (e *RemoteFailure) FailureWarnings() []string {
	if e == nil {
		return nil
	}
	return e.Facts.Warnings
}

// remoteFailureWithCause 在**确实有码**时使用：它是唯一实现 adapter.SkipCauser 的类型。
type remoteFailureWithCause struct {
	*RemoteFailure
}

// SkipCause 返回远端给出的原因码。
//
// ★ 未知码降级为未归因（N36 §4.3）：新 worker 可能带着比本控制面更新的码来，
// 原样塞进报告会让报告出现一个**没有处置规则**的码（`skipCauseDisposition` 会落到
// 「需人工判断」，而用户读到的是一个平台不认识的字符串）。
func (e *remoteFailureWithCause) SkipCause() adapter.SkipCause {
	if e == nil {
		return adapter.SkipCauseUnclassified
	}
	cause := adapter.SkipCause(e.Facts.Cause)
	if !cause.Known() {
		return adapter.SkipCauseUnclassified
	}
	return cause
}

// 编译期断言：两条都要写 ——
//
//   - 无码类型**必须**是实现 warmup.Coder 的那个（否则远端 panic 的分类彻底没了）；
//   - 带码类型**必须**实现 adapter.SkipCauser（否则有码也传不回分类器）；
//   - 无码类型**不得**被断言成 SkipCauser —— 它刻意不实现（遮蔽陷阱）。
//
// 第三条没法写成编译期断言（Go 不能断言「不实现某接口」），由
// `TestRemoteFailureWithoutCauseDoesNotImplementSkipCauser` 在运行时钉住。
var (
	_ warmup.Coder       = (*RemoteFailure)(nil)
	_ error              = (*RemoteFailure)(nil)
	_ adapter.SkipCauser = (*remoteFailureWithCause)(nil)
)

// NewRemoteFailure 是**唯一**的构造入口：按 Facts 选择是否带 SkipCauser。
//
// 调用方只看见 `error`，所以「有没有码」这件事不会被误用成类型分支 —— 分类器
// 通过 `errors.As` 拿到的结果就是事实本身。
//
// 判据是 `Facts.Cause != ""`：只有非空才认为「产生方给了码」。
// 空 Cause + 非空 WarmupKind 必须走**不带码**的那个类型，否则预热类别被遮蔽。
func NewRemoteFailure(jobID, text string, facts FailureFacts) error {
	base := &RemoteFailure{JobID: jobID, Text: text, Facts: facts}
	if strings.TrimSpace(facts.Cause) == "" {
		return base
	}
	return &remoteFailureWithCause{RemoteFailure: base}
}

// RemoteFailureOf 从错误链里取回远端失败事实（不是远端失败 ⇒ ok=false）。
//
// 控制面用它读 Stage / Warnings；分类仍走 errors.As(SkipCauser)，两条路互不干扰。
func RemoteFailureOf(err error) (*RemoteFailure, bool) {
	if err == nil {
		return nil, false
	}
	var rf *RemoteFailure
	if errors.As(err, &rf) {
		return rf, true
	}
	// 带码形态内嵌了 *RemoteFailure，errors.As 已经能命中；这里只为防御。
	var withCause *remoteFailureWithCause
	if errors.As(err, &withCause) && withCause != nil {
		return withCause.RemoteFailure, true
	}
	return nil, false
}

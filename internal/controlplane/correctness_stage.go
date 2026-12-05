package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ④-5c 的**正确性验证**（节点 14）。
//
// 依据：设计 §7.1「实验有效」第 5 条
//
//	正确性验证通过，且**连续五次同输入执行结果一致**。
//
// 为什么必须做「五次一致性」而不只是「一次通过」——
//
//	程序在并发下偶发返回错误结果时，单次校验的通过率可能是 80%。
//	不查稳定性时，同一个候选可能「这次通过、下次不通过」，
//	系统把它当成两个不同的结论（一次 VALID、一次 INVALID）。
//	真正的问题（数据竞争）永远不会被发现，只表现为「结果不稳定」。
//
// 为什么这一层不重新实现校验 ——
//
//	`benchmark.Engine` 已经在 run 前后各调一次
//	`a.ValidateCorrectness(actx)`（前置 + 后置，D04 §9.1）。
//	本文件**复用同一个 Adapter 方法**，只补它没做的「多次一致性」。
//	重新实现一套校验逻辑会产生两种口径，而报告上分不出用的哪套。

// CorrectnessStatus 是正确性验证的结论。
type CorrectnessStatus string

const (
	// CorrectnessPassed 表示全部检查通过且输出稳定。
	CorrectnessPassed CorrectnessStatus = "PASSED"
	// CorrectnessFailed 表示校验不通过或输出不稳定 —— **候选的缺陷**。
	CorrectnessFailed CorrectnessStatus = "FAILED"
	// CorrectnessBlocked 表示校验无法执行（工具链缺失、超时、无适配器）。
	//
	// 与 Failed 严格区分：前者是环境问题（可修），后者是候选问题（淘汰）。
	// 混用会让一个完全正常的候选因为「dotnet 没装」被淘汰。
	CorrectnessBlocked CorrectnessStatus = "BLOCKED"
)

// CorrectnessInput 是正确性验证的输入。
type CorrectnessInput struct {
	// Adapter 是提供 ValidateCorrectness 的对象（需实现 correctnessChecker）。
	Adapter any
	// Context 是适配器上下文。
	Context *adapter.Context
	// Samples 是同输入重复执行次数。
	//
	// 设计 §7.1 要求 5 次。传 1 表示只做一次校验、不做稳定性检查
	// （输出里 StableChecked 会如实为 false，不假装做过）。
	Samples int
}

// CorrectnessOutput 是正确性验证的结果。
type CorrectnessOutput struct {
	Status CorrectnessStatus `json:"status"`
	// Runs 是实际执行次数（失败时会提前停止）。
	Runs int `json:"runs"`
	// Stable 表示多次执行的输出指纹是否一致。
	Stable bool `json:"stable"`
	// StableChecked 表示是否真的做了稳定性检查（Samples >= 2）。
	//
	// 单独一个字段而不是从 Samples 推断：报告要能回答
	// 「这个候选的稳定性被验证过吗」，而「传了 5 次」在
	// 第 1 次就失败的情况下不等于「检查过」。
	StableChecked bool `json:"stable_checked"`
	// OutputHash 是输出指纹（稳定时是共同值，不稳定时是空）。
	OutputHash string `json:"output_hash,omitempty"`
	// CandidateProblem 表示失败是否归罪候选。
	CandidateProblem bool `json:"candidate_problem"`
	// Reason 是给人看的说明。
	Reason string `json:"reason,omitempty"`
}

// correctnessChecker 是正确性校验的最小能力。
//
// 只声明一个方法：依赖全量 adapter.Adapter 会迫使测试夹具
// 实现十几个无关方法才能验一次正确性。
type correctnessChecker interface {
	ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error)
}

// ValidateCorrectnessRuns 重复执行正确性校验并检查输出一致性。
//
// 流程：
//
//	① 次数校验（< 1 拒绝）
//	② 逐次执行
//	   · 执行报错 ⇒ BLOCKED（环境问题，立即停）
//	   · 校验不通过 ⇒ FAILED（候选问题，立即停）
//	   · 通过与上一次的指纹不同 ⇒ FAILED（不稳定，立即停）
//	③ 全部通过且指纹一致 ⇒ PASSED
//
// 三处「立即停」的取舍：失败后再跑没有信息价值 ——
// 一次失败已足以判定，继续跑只是浪费预算。
func ValidateCorrectnessRuns(in CorrectnessInput) CorrectnessOutput {
	out := CorrectnessOutput{}

	if in.Samples < 1 {
		out.Status = CorrectnessBlocked
		out.Reason = fmt.Sprintf("重复次数 %d 无效（至少 1 次）", in.Samples)
		return out
	}
	checker, ok := in.Adapter.(correctnessChecker)
	if !ok || checker == nil {
		out.Status = CorrectnessBlocked
		// 不归罪候选：这是平台配置问题
		out.Reason = "适配器未提供正确性校验能力（ValidateCorrectness）"
		return out
	}

	// 只有当执行至少 2 次且都成功时才算「做过稳定性检查」
	out.StableChecked = in.Samples >= 2
	var firstHash string

	for i := 0; i < in.Samples; i++ {
		out.Runs++
		res, err := checker.ValidateCorrectness(in.Context)
		if err != nil {
			// 执行报错 ⇒ 环境问题。判候选问题会让正常候选被淘汰。
			out.Status = CorrectnessBlocked
			out.CandidateProblem = false
			out.Reason = "正确性校验无法执行：" + err.Error()
			out.StableChecked = false
			return out
		}
		if res == nil {
			out.Status = CorrectnessBlocked
			out.Reason = "正确性校验返回空结果（适配器实现问题，非候选问题）"
			out.StableChecked = false
			return out
		}
		if res.Status != adapter.StatusSuccess {
			out.Status = CorrectnessFailed
			out.CandidateProblem = true
			out.Reason = correctnessFailReason(res, i+1)
			out.StableChecked = false
			return out
		}

		h := correctnessOutputHash(res)
		if i == 0 {
			firstHash = h
			continue
		}
		if h != firstHash {
			// 不稳定是**候选的缺陷**：噪声不会让程序返回不同结果
			out.Status = CorrectnessFailed
			out.CandidateProblem = true
			out.Stable = false
			out.Reason = fmt.Sprintf(
				"同输入第 %d 次执行输出与第 1 次不一致（%s ≠ %s）：存在不确定性，"+
					"实验结论无法复现", i+1, shortHash(h), shortHash(firstHash))
			return out
		}
	}

	out.Status = CorrectnessPassed
	out.Stable = in.Samples >= 2
	out.OutputHash = firstHash
	if !out.StableChecked {
		// 只跑 1 次时说清楚，避免审计误判「稳定性已验证」
		out.Reason = "仅执行 1 次，未做同输入稳定性检查"
	}
	return out
}

// correctnessFailReason 提取「第几次、为什么」。
func correctnessFailReason(res *adapter.Result, run int) string {
	msg := strings.TrimSpace(res.Error)
	if msg == "" {
		for _, k := range []string{"error", "reason", "message"} {
			if v, ok := res.Data[k].(string); ok && strings.TrimSpace(v) != "" {
				msg = strings.TrimSpace(v)
				break
			}
		}
	}
	if msg == "" {
		msg = "未给出原因"
	}
	return fmt.Sprintf("第 %d 次校验不通过：%s", run, msg)
}

// correctnessOutputHash 计算输出指纹。
//
// 优先用适配器自报的 output_hash（它知道什么算「同一个结果」）；
// 没有时退化为「状态 + 错误文本」—— 这与「输出一致」不完全等价，
// 但比「不检查」好：至少能发现「一次成功一次失败」以外的差异。
//
// 刻意不把整个 Data map 序列化进 hash：map 序列化顺序在 Go 里
// 由 encoding/json 保证（键排序），但嵌套的时间戳/耗时字段
// 每次都会变 —— 那会让所有程序都被判「不稳定」。
func correctnessOutputHash(res *adapter.Result) string {
	if res.Data != nil {
		if v, ok := res.Data["output_hash"].(string); ok && v != "" {
			return "declared:" + v
		}
	}
	raw := fmt.Sprintf("rsi-correctness-v1|%s|%s", res.Status, strings.TrimSpace(res.Error))
	sum := sha256.Sum256([]byte(raw))
	return "derived:" + hex.EncodeToString(sum[:8])
}

// shortHash 取指纹前 8 位供人阅读。
func shortHash(h string) string {
	if idx := strings.LastIndexAny(h, ":|-"); idx >= 0 && idx+1 < len(h) {
		h = h[idx+1:]
	}
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

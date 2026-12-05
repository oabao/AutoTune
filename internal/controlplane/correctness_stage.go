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

// FingerprintEvidence 说明输出指纹的证据来源。
//
// 为什么必须区分来源（codex 评审的核心缺陷）：
//
//	真实 Adapter 返回的是 `checksum`（rustadapter.go:567、
//	cppadapter.go:384）或 `checks`（RunCorrectnessContract），
//	**不是** `output_hash`。初版只认 output_hash，退化为
//	hash("SUCCESS"+"") —— 于是「两次都成功但业务输出不同」
//	永远发现不了。
//
//	而退化的指纹比「不检查」更糟：报告显示「五次一致」，
//	但那句话没有依据。
type FingerprintEvidence string

const (
	// FingerprintDeclared 表示 Adapter 自报 output_hash。
	FingerprintDeclared FingerprintEvidence = "DECLARED"
	// FingerprintChecksum 表示用 Adapter 的 checksum（Rust/C++ 主路径）。
	FingerprintChecksum FingerprintEvidence = "CHECKSUM"
	// FingerprintChecks 表示用契约检查项详情（契约路径）。
	FingerprintChecks FingerprintEvidence = "CHECKS"
	// FingerprintNone 表示没有任何业务输出证据。
	//
	// 此时**不做稳定性判定**：没有任何东西可比，
	// 「五次一致」这句话无从成立。
	FingerprintNone FingerprintEvidence = "NONE"
)

// CorrectnessOutput 是正确性验证的结果。
type CorrectnessOutput struct {
	Status CorrectnessStatus `json:"status"`
	// Runs 是实际执行次数（失败时会提前停止）。
	Runs int `json:"runs"`
	// Stable 表示多次执行的输出指纹是否一致。
	Stable bool `json:"stable"`
	// InstabilityObserved 表示**已发现**至少两次输出不同。
	//
	// 与 StableChecked 分开（codex 评审 A4）：
	//
	//	StableChecked=false, InstabilityObserved=true  ⇒ 已知不稳定（必淘汰）
	//	StableChecked=false, InstabilityObserved=false ⇒ 只是没检查
	//
	// 合并成一个字段会丢失「已知不稳定」这个关键信息。
	InstabilityObserved bool `json:"instability_observed"`
	// StableChecked 表示是否真的做了完整的稳定性检查（Samples >= 2 且跑完）。
	//
	// 单独一个字段而不是从 Samples 推断：报告要能回答
	// 「这个候选的稳定性被验证过吗」，而「传了 5 次」在
	// 第 1 次就失败的情况下不等于「检查过」。
	StableChecked bool `json:"stable_checked"`
	// OutputHash 是输出指纹（稳定时是共同值，不稳定时是空）。
	OutputHash string `json:"output_hash,omitempty"`
	// FingerprintEvidence 说明指纹来自哪类证据。
	FingerprintEvidence FingerprintEvidence `json:"fingerprint_evidence"`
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

	// 只有当执行至少 2 次、都成功、**且有可比证据**时才算做过稳定性检查
	out.StableChecked = in.Samples >= 2
	var firstHash string
	var evidence FingerprintEvidence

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

		h, ev := correctnessOutputHash(res)
		if i == 0 {
			firstHash = h
			evidence = ev
			out.FingerprintEvidence = ev
			// 无证据 ⇒ 后续轮次无从比较，稳定性「未检查」
			if ev == FingerprintNone {
				out.StableChecked = false
			}
			continue
		}
		if firstHash == "" {
			// 第 1 次就没有证据：所有轮次都无法比较
			continue
		}
		if h != firstHash {
			// 不稳定是**候选的缺陷**：噪声不会让程序返回不同结果
			out.Status = CorrectnessFailed
			out.CandidateProblem = true
			out.Stable = false
			out.InstabilityObserved = true
			out.Reason = fmt.Sprintf(
				"同输入第 %d 次执行输出与第 1 次不一致（%s ≠ %s）：存在不确定性，"+
					"实验结论无法复现", i+1, shortHash(h), shortHash(firstHash))
			return out
		}
	}

	out.Status = CorrectnessPassed
	out.Stable = out.StableChecked
	out.OutputHash = firstHash
	out.FingerprintEvidence = evidence
	if !out.StableChecked {
		switch {
		case in.Samples < 2:
			out.Reason = "仅执行 1 次，未做同输入稳定性检查"
		case evidence == FingerprintNone:
			// 必须说清楚：不是「忘了做」，是「Adapter 没给可比证据」
			out.Reason = "适配器未提供输出证据（output_hash / checksum / checks 均缺失），" +
				"无法判断同输入是否一致"
		}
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

// correctnessOutputHash 计算输出指纹，并说明证据来源。
//
// 四种证据按可信度排序：
//
//	① output_hash  Adapter 自报的「什么算同一个结果」—— 最权威
//	② checksum     Rust/C++ Adapter 的**实际主路径**（原本被漏掉）
//	③ checks       契约路径的检查项详情（无 checksum 时的唯一证据）
//	④ 无证据       返回空 + FingerprintNone，**不做稳定性判定**
//
// 关于 ④：初版在此退化为 hash("SUCCESS"+"")，于是所有程序
// 都被判「五次一致」。那不是「检查较弱」，是**假阳性** ——
// 报告里写的「五次一致」没有任何依据。
//
// 刻意不把整个 Data map 序列化：嵌套的时间戳/耗时字段每次都会变，
// 那会让所有程序都被判「不稳定」。
func correctnessOutputHash(res *adapter.Result) (string, FingerprintEvidence) {
	if res.Data == nil {
		return "", FingerprintNone
	}
	// ① 自报
	if v, ok := res.Data["output_hash"].(string); ok && strings.TrimSpace(v) != "" {
		return "declared:" + v, FingerprintDeclared
	}
	// ② checksum（Rust/C++ 主路径）
	if v, ok := res.Data["checksum"].(string); ok && strings.TrimSpace(v) != "" {
		return "checksum:" + v, FingerprintChecksum
	}
	// ③ 契约检查项：只取「能反映业务输出」的字段（name/type/passed/detail）
	if v, ok := res.Data["checks"]; ok {
		if h := hashChecks(v); h != "" {
			return h, FingerprintChecks
		}
	}
	return "", FingerprintNone
}

// hashChecks 对契约检查项做稳定指纹。
//
// 只取 name/type/passed/detail 四个字段：
//
//	· 全部检查项都取 —— 任何一项的 detail 变化都说明业务输出变了
//	· 不取耗时类字段（duration_ms 之类）—— 那每次都不同，
//	  会让所有程序都被判「不稳定」
//	· 顺序固定（按列表顺序拼接），不做排序 ——
//	  检查项顺序本身由契约定义，是稳定的事实
func hashChecks(v any) string {
	list, ok := v.([]interface{})
	if !ok || len(list) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("rsi-checks-v1")
	wrote := false
	for _, item := range list {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		// 必须至少有一个可辨识字段，否则这个检查项不构成证据
		name, _ := m["name"].(string)
		typ, _ := m["type"].(string)
		detail, _ := m["detail"].(string)
		if name == "" && typ == "" && detail == "" {
			continue
		}
		passed := fmt.Sprintf("%v", m["passed"])
		sb.WriteString("|")
		sb.WriteString(name + "," + typ + "," + passed + "," + detail)
		wrote = true
	}
	if !wrote {
		return ""
	}
	sum := sha256.Sum256([]byte(sb.String()))
	return "checks:" + hex.EncodeToString(sum[:8])
}

// fingerprintEvidenceOf 判断结果里有哪些可用的输出证据（供测试与审计）。
func fingerprintEvidenceOf(res *adapter.Result) FingerprintEvidence {
	if res == nil {
		return FingerprintNone
	}
	_, ev := correctnessOutputHash(res)
	return ev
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

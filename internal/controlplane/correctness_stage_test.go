package controlplane

import (
	"strings"
	"errors"
	"fmt"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件测试 ④-5c 的正确性验证（节点 14）。
//
// 依据：设计 §7.1「实验有效」第 5 条
//
//	正确性验证通过，且**连续五次同输入执行结果一致**。
//
// 「五次一致」这一条最容易被忽略，但它决定实验结论是否成立：
//
//	程序在并发下偶发返回错误结果时，单次校验 80% 通过。
//	若不查稳定性，同一个候选可能「这次通过、下次不通过」，
//	而系统会把它当成两个不同的结论 —— 一次 VALID、一次 INVALID。
//	真正的问题（数据竞争）永远不会被发现，只会表现为「结果不稳定」。

// ------------------------------------------------------------
// 1. 单次正确性
// ------------------------------------------------------------

// TestCorrectnessPassesWhenAllChecksPass 验证全部通过时判 PASSED。
func TestCorrectnessPassesWhenAllChecksPass(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "same-output"}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a,
		Context: &adapter.Context{},
		Samples: 5,
	})
	if out.Status != CorrectnessPassed {
		t.Fatalf("应判 PASSED，实际 %s（%s）", out.Status, out.Reason)
	}
	if out.Runs != 5 {
		t.Fatalf("应执行 5 次，实际 %d", out.Runs)
	}
	if !out.StableChecked {
		t.Fatal("未标记已做稳定性检查")
	}
}

// TestCorrectnessFailsOnSingleRunFailure 验证任一次失败即判 FAILED。
//
// 「四次通过一次失败」不能算通过：偶发失败本身就是候选的缺陷，
// 而非测量噪声 —— 噪声不会让程序返回错误的计算结果。
func TestCorrectnessFailsOnSingleRunFailure(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "x", failOnRun: 3}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a,
		Context: &adapter.Context{},
		Samples: 5,
	})
	if out.Status != CorrectnessFailed {
		t.Fatalf("第 3 次失败应判 FAILED，实际 %s", out.Status)
	}
	if out.Runs != 3 {
		t.Fatalf("应在第 3 次失败时停止，实际执行 %d 次", out.Runs)
	}
	if out.Reason == "" {
		t.Fatal("失败原因缺失")
	}
}

// TestCorrectnessExecuteErrorIsInfraNotCandidate 验证「校验执行报错」
// 与「校验不通过」是两件事。
//
// 执行报错（Adapter 调不起来、超时、工具链缺失）是环境问题，
// 判成候选问题会让一个完全正常的候选被淘汰。
func TestCorrectnessExecuteErrorIsInfraNotCandidate(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "x", errOnRun: 2, runErr: errors.New("dotnet SDK not found")}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a,
		Context: &adapter.Context{},
		Samples: 5,
	})
	if out.Status != CorrectnessBlocked {
		t.Fatalf("执行报错应判 BLOCKED（基础设施问题），实际 %s", out.Status)
	}
	if out.CandidateProblem {
		t.Fatal("执行报错被判成候选问题（会淘汰一个正常候选）")
	}
	if out.Reason == "" || out.Reason == "correctness failed" {
		t.Fatalf("应保留原始错误: %q", out.Reason)
	}
}

// ------------------------------------------------------------
// 2. 同输入稳定性
// ------------------------------------------------------------

// TestCorrectnessDetectsUnstableOutput 验证同输入多次执行输出不一致时判 FAILED。
//
// 这是本文件最重要的一条。设计 §7.1 第 5 条要求「连续五次同输入
// 执行结果一致」—— 只校验「都通过」而不校验「结果相同」时，
// 一个每次返回不同结果（但都「合法」）的程序会全绿通过。
//
// 这类缺陷在并发程序里极其常见（数据竞争），而它的表现是
// 「结果不稳定」，不是「结果错误」—— 单次校验永远发现不了。
func TestCorrectnessDetectsUnstableOutput(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, unstable: true}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a,
		Context: &adapter.Context{},
		Samples: 5,
	})
	if out.Status != CorrectnessFailed {
		t.Fatalf("输出不稳定应判 FAILED，实际 %s（%s）", out.Status, out.Reason)
	}
	if out.Stable {
		t.Fatal("标了 Stable")
	}
}

// TestCorrectnessOutputHashStable 验证输出指纹稳定可复现。
func TestCorrectnessOutputHashStable(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "deterministic-output"}
	out1 := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 5})
	out2 := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 5})

	if out1.OutputHash == "" {
		t.Fatal("输出指纹为空")
	}
	if out1.OutputHash != out2.OutputHash {
		t.Fatal("同输入两次算出不同指纹（稳定性判定会永远失败）")
	}
}

// TestCorrectnessStabilityCheckCanBeSkipped 验证样本数不足时如实标注未做稳定性检查。
//
// 不能假装做了：`StableChecked=false` 让上层知道「这个候选的稳定性
// 没被验证过」，而 `StableChecked=true` 却只跑了 1 次会让审计误判。
func TestCorrectnessStabilityCheckCanBeSkipped(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "x"}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a, Context: &adapter.Context{}, Samples: 1,
	})
	if out.Status != CorrectnessPassed {
		t.Fatalf("单次通过应判 PASSED，实际 %s", out.Status)
	}
	if out.StableChecked {
		t.Fatal("只跑 1 次却标「已做稳定性检查」")
	}
	if out.Stable {
		t.Fatal("只跑 1 次却标 Stable（1 次无所谓稳定）")
	}
}

// TestCorrectnessRequiresAtLeastOneSample 验证样本数 < 1 时拒绝。
func TestCorrectnessRequiresAtLeastOneSample(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: true, stable: "x"}
	out := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 0})
	if out.Status != CorrectnessBlocked {
		t.Fatalf("0 样本应判 BLOCKED，实际 %s", out.Status)
	}
}

// TestCorrectnessWithoutAdapterIsBlocked 验证没有适配器时 BLOCKED。
//
// 与「候选正确性失败」区分：前者是平台配置问题。
func TestCorrectnessWithoutAdapterIsBlocked(t *testing.T) {
	out := ValidateCorrectnessRuns(CorrectnessInput{Samples: 5})
	if out.Status != CorrectnessBlocked {
		t.Fatalf("无适配器应判 BLOCKED，实际 %s", out.Status)
	}
	if out.CandidateProblem {
		t.Fatal("无适配器被判候选问题")
	}
}

// ------------------------------------------------------------
// 3. 与「正确性失败」的归因分离
// ------------------------------------------------------------

// TestCorrectnessFailuresAreCandidateProblems 验证正确性不通过归罪候选。
//
// 与「执行报错」相反：程序跑起来了但算错了，那是候选的缺陷。
func TestCorrectnessFailuresAreCandidateProblems(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: false}
	out := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 5})
	if out.Status != CorrectnessFailed {
		t.Fatalf("应判 FAILED，实际 %s", out.Status)
	}
	if !out.CandidateProblem {
		t.Fatal("正确性不通过未归罪候选（性能再好也不能接受）")
	}
	if out.Runs != 1 {
		t.Fatalf("不通过时应在第 1 次就停，实际 %d", out.Runs)
	}
}

// ============================================================
// 测试夹具
// ============================================================

// fakeCorrectnessAdapter 是可编排的校验适配器。
type fakeCorrectnessAdapter struct {
	passes    bool
	stable    string
	unstable  bool
	failOnRun int   // >0 表示第 N 次「不通过」
	errOnRun  int   // >0 表示第 N 次「执行报错」
	runErr    error // errOnRun 时返回的错误

	calls int
}

func (f *fakeCorrectnessAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	f.calls++
	run := f.calls

	if f.errOnRun > 0 && run == f.errOnRun {
		return nil, f.runErr
	}
	if f.failOnRun > 0 && run == f.failOnRun {
		return &adapter.Result{Status: adapter.StatusFailed, Error: "断言失败：期望 42 得到 41"}, nil
	}
	if !f.passes {
		return &adapter.Result{Status: adapter.StatusFailed, Error: "输出与期望不符"}, nil
	}
	_ = f.runErr

	// 输出指纹：unstable 时每次不同
	out := f.stable
	if f.unstable {
		out = fmt.Sprintf("%s-run%d", f.stable, run)
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"output_hash": out},
	}, nil
}

// ============================================================
// 4. 真实 Adapter 路径的输出指纹（codex 评审指出的核心缺陷）
// ============================================================
//
// 真实 Adapter 返回的是 `checksum`（rustadapter.go:567、
// cppadapter.go:384）或 `checks`（RunCorrectnessContract），
// **不是** `output_hash`。
//
// 初版只读 output_hash，退化为 hash("SUCCESS"+"") ——
// 于是「两次都成功但业务输出不同」永远发现不了。
// 这不是「效果弱」，是「真实路径下完全失效」。

// checksumAdapter 模拟 Rust/C++ Adapter：返回 checksum。
type checksumAdapter struct {
	checksums []string // 按调用次序返回
	calls     int
}

func (c *checksumAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	idx := c.calls
	if idx >= len(c.checksums) {
		idx = len(c.checksums) - 1
	}
	c.calls++
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"passed":   true,
			"checksum": c.checksums[idx],
		},
	}, nil
}

// TestCorrectnessDetectsChecksumDifference 验证 checksum 不同被判不稳定。
//
// 这是本文件最关键的一条：真实 Adapter 只给 checksum。
// 不认 checksum 时，一个每次算出不同校验和的程序（数据竞争）
// 会被判「五次一致」。
func TestCorrectnessDetectsChecksumDifference(t *testing.T) {
	a := &checksumAdapter{checksums: []string{"abc123", "abc123", "def456"}}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a, Context: &adapter.Context{}, Samples: 5,
	})
	if out.Status != CorrectnessFailed {
		t.Fatalf("checksum 第 3 次不同应判 FAILED，实际 %s（只在指纹里认 output_hash 时发现不了）", out.Status)
	}
	if out.Stable {
		t.Fatal("标了 Stable")
	}
	if !strings.Contains(out.Reason, "不一致") {
		t.Fatalf("原因应说明不一致: %q", out.Reason)
	}
}

// TestCorrectnessStableChecksumPasses 是对照组：checksum 一致时通过。
func TestCorrectnessStableChecksumPasses(t *testing.T) {
	a := &checksumAdapter{checksums: []string{"abc123"}}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a, Context: &adapter.Context{}, Samples: 5,
	})
	if out.Status != CorrectnessPassed {
		t.Fatalf("checksum 一致应通过，实际 %s（%s）", out.Status, out.Reason)
	}
	if out.OutputHash == "" {
		t.Fatal("指纹为空：无法判断后续轮次是否一致")
	}
}

// contractAdapter 模拟 RunCorrectnessContract 路径：返回 checks 列表。
type contractAdapter struct {
	variant string // 变化时 checks 内容不同
	calls   int
}

func (c *contractAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	c.calls++
	checks := []interface{}{
		map[string]interface{}{
			"name":    "output_compare",
			"type":    "output_compare",
			"passed":  true,
			"detail":  "输出一致（变体 " + c.variant + "）",
		},
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"checks": checks, "passed": true},
	}, nil
}

// TestCorrectnessDetectsContractChecksDifference 验证契约路径的 checks 差异被检出。
//
// 契约路径没有 checksum（它校验的是「输出是否符合期望」），
// 此时 checks 的 detail 是唯一能反映「业务输出是否变化」的证据。
// 不认它时，契约路径的稳定性检查同样失效。
func TestCorrectnessDetectsContractChecksDifference(t *testing.T) {
	a := &contractAdapter{variant: "A"}
	// 通过第 1 次后切换变体（第 2 次起不同）
	first := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 1})
	if first.Status != CorrectnessPassed {
		t.Fatalf("首次应通过: %s", first.Reason)
	}
	a.variant = "B"
	out := ValidateCorrectnessRuns(CorrectnessInput{Adapter: a, Context: &adapter.Context{}, Samples: 3})
	// 三次都是变体 B ⇒ 稳定
	if out.Status != CorrectnessPassed {
		t.Fatalf("同变体应稳定，实际 %s", out.Status)
	}
	// 但指纹必须与变体 A 不同 —— 证明 checks 参与了指纹
	if out.OutputHash == first.OutputHash {
		t.Fatal("checks 内容变了但指纹不变（指纹没覆盖契约路径的业务输出）")
	}
}

// TestCorrectnessReportsMissingFingerprintEvidence 验证无任何业务输出证据时
// 如实标注，而不是假装检查过。
//
// 退化为 hash("SUCCESS"+"") 时，检查会「通过」但实际没验任何东西 ——
// 这比不检查更糟：报告显示「五次一致」而那是假的。
func TestCorrectnessReportsMissingFingerprintEvidence(t *testing.T) {
	a := &noEvidenceAdapter{}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a, Context: &adapter.Context{}, Samples: 5,
	})
	if out.Status != CorrectnessPassed {
		t.Fatalf("校验本身通过，应 PASSED，实际 %s", out.Status)
	}
	if out.FingerprintEvidence != FingerprintNone {
		t.Fatalf("无业务输出证据时应标 FingerprintNone，实际 %q", out.FingerprintEvidence)
	}
	if out.StableChecked {
		t.Fatal("无证据却标「已做稳定性检查」（报告会显示「五次一致」而那是假的）")
	}
	if out.Reason == "" {
		t.Fatal("应说明为什么没做稳定性检查")
	}
}

// noEvidenceAdapter 返回成功但不给任何业务输出证据。
type noEvidenceAdapter struct{}

func (noEvidenceAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

// TestFingerprintEvidenceLevels 验证指纹证据等级的判定。
func TestFingerprintEvidenceLevels(t *testing.T) {
	cases := []struct {
		name string
		data map[string]interface{}
		want FingerprintEvidence
	}{
		{"output_hash", map[string]interface{}{"output_hash": "h"}, FingerprintDeclared},
		{"checksum", map[string]interface{}{"checksum": "c"}, FingerprintChecksum},
		{"checks", map[string]interface{}{"checks": []interface{}{map[string]interface{}{"detail": "x"}}}, FingerprintChecks},
		{"什么都没有", nil, FingerprintNone},
		{"只有 passed", map[string]interface{}{"passed": true}, FingerprintNone},
	}
	for _, tc := range cases {
		got := fingerprintEvidenceOf(&adapter.Result{Status: adapter.StatusSuccess, Data: tc.data})
		if got != tc.want {
			t.Fatalf("%s：期望 %q，实际 %q", tc.name, tc.want, got)
		}
	}
}

// ============================================================
// 5. 失败后的信息保留（codex 评审 A3/A4）
// ============================================================

// TestFailurePreservesInstabilityInfo 验证失败时也记录「是否已发现不稳定」。
//
// codex 评审 A4：`StableChecked=false` 在失败时也设，丢掉了
// 「我们已经知道至少两次结果不同」这个信息。
//
// 两者必须分开表达：
//
//	StableChecked=false, InstabilityObserved=true  ⇒ 已知不稳定
//	StableChecked=false, InstabilityObserved=false ⇒ 只是没检查
//
// 处置不同：前者必淘汰（程序不确定），后者可能补一次检查。
func TestFailurePreservesInstabilityInfo(t *testing.T) {
	a := &checksumAdapter{checksums: []string{"a", "b"}}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a, Context: &adapter.Context{}, Samples: 5,
	})
	if out.Status != CorrectnessFailed {
		t.Fatalf("应失败，实际 %s", out.Status)
	}
	if !out.InstabilityObserved {
		t.Fatal("已发现两次结果不同，却没标 InstabilityObserved（丢失关键信息）")
	}
	// 稳定性判定本身给出了结论（不稳定），所以 StableChecked 应为 true：
	// 语义是「稳定性已经被判定过」，不是「跑满了 5 轮」。
	// 「跑了几轮」由 Runs 表达，不需要 StableChecked 再重复。
	if !out.StableChecked {
		t.Fatal("已判定不稳定却标「未做稳定性检查」（判定做过就是做过）")
	}
	if out.Runs != 2 {
		t.Fatalf("应在第 2 次发现不一致时停止，实际执行 %d 次", out.Runs)
	}
}

// TestValidationFailureDoesNotClaimInstability 验证「一次不通过」不算发现不稳定。
//
// 校验不通过与输出不一致是两件事：前者程序算错了（一次就够判），
// 后者程序不确定（需要多次比较才能发现）。把它们混成
// InstabilityObserved=true 会让报告说「结果不稳定」，而真相是
// 「结果稳定地错」。
func TestValidationFailureDoesNotClaimInstability(t *testing.T) {
	a := &fakeCorrectnessAdapter{passes: false}
	out := ValidateCorrectnessRuns(CorrectnessInput{
		Adapter: a, Context: &adapter.Context{}, Samples: 5,
	})
	if out.Status != CorrectnessFailed {
		t.Fatalf("应失败，实际 %s", out.Status)
	}
	if out.InstabilityObserved {
		t.Fatal("校验不通过被标成「不稳定」（真相是「稳定地错」）")
	}
}

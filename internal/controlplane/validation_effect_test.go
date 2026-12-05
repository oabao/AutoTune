package controlplane

import (
	"testing"
	"time"
)

// 本文件是 ①-A 节点 16-19（参数生效/测试/正确性/依赖摸底）的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 16-19
//
// 这四个节点里，**节点 16 是最关键的**：它是 VALIDATED 的唯一产地。
//
// 为什么这条独木桥要守住：
//
//	参数三态里只有 VALIDATED 能进搜索空间（节点 8 定过这条）。
//	如果节点 16 判得太松 —— 比如「配置写进去了」就判 VALIDATED ——
//	搜索空间会混入一批「改了但程序不读」的参数。
//	后果不是报错，而是**悄悄变差**：
//	预算花在无效维度上，真实信号被稀释，
//	最后结论是「这程序没有优化空间」—— 而实际上根本没试对地方。

// ============================================================
// 节点 16：验证参数或配置实际生效
// ============================================================

// TestVerifyParams_WriteOnlyIsNotValidated 验证「只写入」不足以判 VALIDATED。
//
// 写入成功只证明「文件改了」，不证明「程序读了、用了」。
// 参数可能被更高优先级的配置覆盖、被硬编码兜底、或读进来后没影响任何行为。
func TestVerifyParams_WriteOnlyIsNotValidated(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode15(t, r)

	status, err := r.Step(AccessNodeVerifyParams, &VerifyParamsInput{
		Parameters: []ParameterVerification{
			{
				ParameterID:       "max_conn",
				DeclaredValue:     100,
				AppliedValue:      100,
				ApplicationStatus: "APPLIED",
				// 无 ReadbackValue、无执行路径证据
			},
		},
	})
	if err != nil {
		t.Fatalf("节点 16 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	v := r.Context().Validation
	res, ok := v.ParameterResults["max_conn"]
	if !ok {
		t.Fatal("应记录参数验证结果")
	}
	if res.Status == ParameterValidated {
		t.Error("只写入不足以判 VALIDATED：必须同时有读回值与执行路径证据")
	}
	if res.Status != ParameterObserved {
		t.Errorf("应停留在 OBSERVED，实际 %s", res.Status)
	}
}

// TestVerifyParams_FullEvidenceIsValidated 验证三项证据齐备才判 VALIDATED。
func TestVerifyParams_FullEvidenceIsValidated(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode15(t, r)

	status, err := r.Step(AccessNodeVerifyParams, &VerifyParamsInput{
		Parameters: []ParameterVerification{
			{
				ParameterID:       "max_conn",
				DeclaredValue:     100,
				AppliedValue:      100,
				ReadbackValue:     100,
				ApplicationStatus: "APPLIED",
				EffectStatus:      "EFFECTIVE",
				// 关键：证明该值进入了实际执行路径
				ExecutionPathObserved: true,
			},
		},
	})
	if err != nil {
		t.Fatalf("节点 16 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	res := r.Context().Validation.ParameterResults["max_conn"]
	if res.Status != ParameterValidated {
		t.Errorf("三项证据齐备应判 VALIDATED，实际 %s", res.Status)
	}
}

// TestVerifyParams_ReadbackMismatchNotValidated 验证读回值不符不能 VALIDATED。
//
// 读回值不符说明「写进去的没生效」——
// 可能是配置被覆盖、可能是格式化错误。
// 这种情况判 VALIDATED 会让优化器朝着一个**程序实际不认的值**优化。
func TestVerifyParams_ReadbackMismatchNotValidated(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode15(t, r)

	if _, err := r.Step(AccessNodeVerifyParams, &VerifyParamsInput{
		Parameters: []ParameterVerification{
			{
				ParameterID:       "workers",
				DeclaredValue:     8,
				AppliedValue:      8,
				ReadbackValue:     4, // 不符
				ApplicationStatus: "APPLIED",
				ExecutionPathObserved: true,
			},
		},
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	res := r.Context().Validation.ParameterResults["workers"]
	if res.Status == ParameterValidated {
		t.Error("读回值与目标值不符时不得判 VALIDATED")
	}
}

// TestVerifyParams_NoMetricChangeStillValidateable 验证指标未变不影响生效判定。
//
// 这是 codex 明确的结论，我认同：
// 参数可能只影响尾延迟、错误率或极端输入，当前工作负载未触发。
// 若要求「指标必须变」才能 VALIDATED，
// 这类合法参数会被永久排除在搜索空间外 —— 而它们恰恰是深度优化的入口。
//
// 「生效」由节点 16 证明，「有收益」由后续实验证明，两者不能混。
func TestVerifyParams_NoMetricChangeStillValidateable(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode15(t, r)

	if _, err := r.Step(AccessNodeVerifyParams, &VerifyParamsInput{
		Parameters: []ParameterVerification{
			{
				ParameterID:       "tail_timeout_ms",
				DeclaredValue:     50,
				AppliedValue:      50,
				ReadbackValue:     50,
				ApplicationStatus: "APPLIED",
				// 指标没变
				EffectStatus:          "NO_EFFECT",
				ExecutionPathObserved: true,
			},
		},
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	res := r.Context().Validation.ParameterResults["tail_timeout_ms"]
	if res.Status != ParameterValidated {
		t.Errorf("指标未变不应阻止 VALIDATED（可能只影响极端情况），实际 %s", res.Status)
	}
}

// TestVerifyParams_FeedsSearchSpace 验证 VALIDATED 参数能进搜索空间。
//
// 这是节点 16 存在意义的最终体现：
// 只有经过它确认的参数，才会出现在优化器的搜索空间里。
func TestVerifyParams_FeedsSearchSpace(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode15(t, r)
	// 节点 8 已产出两个参数
	setupParams(t, r)

	if _, err := r.Step(AccessNodeVerifyParams, &VerifyParamsInput{
		Parameters: []ParameterVerification{
			{
				ParameterID: "p_ok", DeclaredValue: 10, AppliedValue: 10, ReadbackValue: 10,
				ApplicationStatus: "APPLIED", ExecutionPathObserved: true,
			},
			{
				ParameterID: "p_writeonly", DeclaredValue: 20, AppliedValue: 20,
				ApplicationStatus: "APPLIED", // 无读回
			},
		},
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	space := ValidatedParameters(r.Context())
	if len(space) != 1 {
		t.Fatalf("应只有 1 个参数进搜索空间，实际 %d 个", len(space))
	}
	if space[0].Name != "p_ok" {
		t.Errorf("进搜索空间的应是 p_ok，实际 %s", space[0].Name)
	}
}

// ============================================================
// 节点 17：验证测试能力
// ============================================================

// TestVerifyTests_FailureIsFailed 验证测试失败返回 FAILED。
func TestVerifyTests_FailureIsFailed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode16(t, r)

	status, err := r.Step(AccessNodeVerifyTests, &VerifyTestsInput{
		Passed:     false,
		TotalTests: 10,
		Failures:   []string{"TestFoo: expected 1 got 2"},
	})
	if err == nil {
		t.Fatal("测试失败应报错")
	}
	if status != NodeStatusFailed {
		t.Errorf("应为 FAILED，实际 %s", status)
	}
}

// TestVerifyTests_PassedIsDone 验证测试通过。
func TestVerifyTests_PassedIsDone(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode16(t, r)

	status, err := r.Step(AccessNodeVerifyTests, &VerifyTestsInput{Passed: true, TotalTests: 12})
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}
}

// ============================================================
// 节点 18：验证正确性契约（稳定性检查）
// ============================================================

// TestVerifyCorrectness_StableWhenIdentical 验证结果完全一致判 STABLE。
func TestVerifyCorrectness_StableWhenIdentical(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode17(t, r)

	status, err := r.Step(AccessNodeVerifyCorrectness, &VerifyCorrectnessInput{
		Runs: []string{"abc", "abc", "abc", "abc", "abc"},
		// 离散输出：容差必须为 0
		Tolerance: 0,
	})
	if err != nil {
		t.Fatalf("节点 18 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	res := r.Context().Validation.Correctness
	if res.Stability != StabilityStable {
		t.Errorf("应为 STABLE，实际 %s", res.Stability)
	}
}

// TestVerifyCorrectness_TooFewRunsIsBlocked 验证运行次数不足阻断。
//
// codex 明确要求 5 次。只跑 1-2 次无法区分
// 「真的稳定」和「碰巧这次一样」。
func TestVerifyCorrectness_TooFewRunsIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode17(t, r)

	status, err := r.Step(AccessNodeVerifyCorrectness, &VerifyCorrectnessInput{
		Runs: []string{"abc", "abc"},
	})
	if err == nil {
		t.Fatal("运行次数不足应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyCorrectness)
	if res.Code != CodeInsufficientRuns {
		t.Errorf("错误码应为 %s，实际 %s", CodeInsufficientRuns, res.Code)
	}
}

// TestVerifyCorrectness_UnstableIsBlocked 验证不稳定阻断。
//
// 结果不一致意味着程序行为不确定。
// 此时任何「优化」都无法验证 —— 因为你分不清
// 「这次快了」是优化生效还是本来就会波动。
func TestVerifyCorrectness_UnstableIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode17(t, r)

	status, err := r.Step(AccessNodeVerifyCorrectness, &VerifyCorrectnessInput{
		Runs:      []string{"abc", "abd", "abe", "abf", "abg"},
		Tolerance: 0,
	})
	if err == nil {
		t.Fatal("结果不一致应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyCorrectness)
	if res.Code != string(BlockerMissingCorrectnessCode) {
		t.Errorf("错误码应为 %s，实际 %s", BlockerMissingCorrectnessCode, res.Code)
	}
}

// TestVerifyCorrectness_WithinToleranceIsAccepted 验证容差内接受。
//
// 数值输出天然有微小抖动（浮点、时间戳、并发顺序）。
// 要求字节级一致会让所有数值型程序无法通过正确性验证。
func TestVerifyCorrectness_WithinToleranceIsAccepted(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode17(t, r)

	status, err := r.Step(AccessNodeVerifyCorrectness, &VerifyCorrectnessInput{
		Runs:      []string{"100.0", "100.5", "99.5", "100.2", "99.8"},
		Tolerance: 0.01, // 1%
		Numeric:   true,
	})
	if err != nil {
		t.Fatalf("容差内应接受：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}

	res := r.Context().Validation.Correctness
	if res.Stability != StabilityStableWithTolerance {
		t.Errorf("应为 STABLE_WITH_TOLERANCE，实际 %s", res.Stability)
	}
}

// TestVerifyCorrectness_NumericWithoutToleranceIsBlocked 验证数值无容差且不一致时阻断。
//
// 设计文档要求：没有容忍度且结果非完全一致 → BLOCKED。
// 不能因为「数值嘛，差一点正常」就放过 —— 那个判断需要契约给出立场。
func TestVerifyCorrectness_NumericWithoutToleranceIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode17(t, r)

	status, err := r.Step(AccessNodeVerifyCorrectness, &VerifyCorrectnessInput{
		Runs:      []string{"100.0", "100.5", "99.5"},
		Tolerance: 0,
		Numeric:   true,
	})
	if err == nil {
		t.Fatal("数值不一致且无容差应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}
}

// ============================================================
// 节点 19：依赖能力摸底和稳定工作点
// ============================================================

// TestCheckDepCapacity_SkippedWhenNoDependency 验证无依赖时跳过。
func TestCheckDepCapacity_SkippedWhenNoDependency(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode18(t, r)

	status, err := r.Step(AccessNodeCheckDepCapacity, &CheckDepCapacityInput{
		// 上下文里依赖是 AllowNone
	})
	if err != nil {
		t.Fatalf("无依赖不应报错：%v", err)
	}
	if status != NodeStatusSkipped {
		t.Errorf("应为 SKIPPED，实际 %s", status)
	}

	v, _ := r.Context().Validation.Get(19)
	if v.Reason == "" {
		t.Error("跳过必须有明确原因，不能静默")
	}
}

// TestCheckDepCapacity_QueueGrowthIsBlocked 验证队列持续增长阻断。
//
// 队列持续增长说明消费跟不上生产 —— 依赖已经饱和。
// 此时测出来的性能数字全是「被依赖拖累」的结果，
// 拿来比较候选等于在测依赖的瓶颈，不是程序本身。
func TestCheckDepCapacity_QueueGrowthIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode18(t, r)
	setDependencies(t, r)

	status, err := r.Step(AccessNodeCheckDepCapacity, &CheckDepCapacityInput{
		WorkPoint: WorkPoint{
			InputRate:     1000,
			AcceptedRate:  1000,
			ProducedRate:  1000,
			QueueGrowth:   500, // 持续增长
			RejectedRate:  0,
			Duration:      30 * time.Second,
		},
		Tolerance: 0.05,
	})
	if err == nil {
		t.Fatal("队列持续增长应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeCheckDepCapacity)
	if res.Code != CodeDependencyCapacity {
		t.Errorf("错误码应为 %s，实际 %s", CodeDependencyCapacity, res.Code)
	}
}

// TestCheckDepCapacity_StableWorkPointIsDone 验证满足条件时确认工作点。
func TestCheckDepCapacity_StableWorkPointIsDone(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode18(t, r)
	setDependencies(t, r)

	status, err := r.Step(AccessNodeCheckDepCapacity, &CheckDepCapacityInput{
		WorkPoint: WorkPoint{
			InputRate:    1000,
			AcceptedRate: 1000,
			ProducedRate: 1000,
			QueueGrowth:  0,
			RejectedRate: 0,
			Duration:     30 * time.Second,
		},
		Tolerance: 0.05,
	})
	if err != nil {
		t.Fatalf("稳定工作点应通过：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}

	// 节点 23 基线采集要用这个工作点，必须存下来
	if r.Context().Validation.WorkPoint == nil {
		t.Error("必须保存确认的工作点，供节点 23 复用（不得重新摸底）")
	}
}

// TestCheckDepCapacity_RejectedTooHighIsBlocked 验证拒绝率过高阻断。
func TestCheckDepCapacity_RejectedTooHighIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode18(t, r)
	setDependencies(t, r)

	status, err := r.Step(AccessNodeCheckDepCapacity, &CheckDepCapacityInput{
		WorkPoint: WorkPoint{
			InputRate:    1000,
			AcceptedRate: 500,
			ProducedRate: 500,
			QueueGrowth:  0,
			RejectedRate: 500, // 50% 被拒
			Duration:     30 * time.Second,
		},
		Tolerance: 0.05,
	})
	if err == nil {
		t.Fatal("拒绝率过高应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}
}

// ============================================================
// 测试辅助
// ============================================================

// runToNode15 跑到节点 15 完成。
func runToNode15(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode14(t, r)
	if _, err := r.Step(AccessNodeVerifyReady, &VerifyReadyInput{
		Adapter:       &fakeAdapter{},
		LifecycleKind: "LONG_RUNNING",
		Ready:         &ReadyCriteria{Kind: "http", Path: "/healthz", TimeoutSeconds: 5},
	}); err != nil {
		t.Fatalf("节点 15 执行失败：%v", err)
	}
}

// runToNode16 跑到节点 16 完成。
func runToNode16(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode15(t, r)
	if _, err := r.Step(AccessNodeVerifyParams, &VerifyParamsInput{
		Parameters: []ParameterVerification{
			{ParameterID: "p", DeclaredValue: 1, AppliedValue: 1, ReadbackValue: 1,
				ApplicationStatus: "APPLIED", ExecutionPathObserved: true},
		},
	}); err != nil {
		t.Fatalf("节点 16 执行失败：%v", err)
	}
}

// runToNode17 跑到节点 17 完成。
func runToNode17(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode16(t, r)
	if _, err := r.Step(AccessNodeVerifyTests, &VerifyTestsInput{Passed: true, TotalTests: 1}); err != nil {
		t.Fatalf("节点 17 执行失败：%v", err)
	}
}

// runToNode18 跑到节点 18 完成。
func runToNode18(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode17(t, r)
	if _, err := r.Step(AccessNodeVerifyCorrectness, &VerifyCorrectnessInput{
		Runs: []string{"a", "a", "a", "a", "a"}, Tolerance: 0,
	}); err != nil {
		t.Fatalf("节点 18 执行失败：%v", err)
	}
}

// setupParams 在上下文里放两个参数。
func setupParams(t *testing.T, r *accessRun) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Discovery == nil {
		t.Fatalf("发现结果不存在")
	}
	r.ctx.Discovery.Parameters.Params = []ParameterFact{
		{Name: "p_ok", Type: "int", State: ParameterObserved},
		{Name: "p_writeonly", Type: "int", State: ParameterObserved},
	}
}

// setDependencies 把上下文依赖改成「有依赖」。
func setDependencies(t *testing.T, r *accessRun) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ctx.Dependencies = DependencyManifest{
		AllowNone: false,
		Dependencies: []DependencySpec{
			{ID: "q1", Kind: "queue", Name: "q1", Endpoint: "mq:6650", Required: true},
		},
	}
	if r.ctx.Discovery != nil {
		r.ctx.Discovery.Dependency.Status = DiscoveryConfirmed
	}
}

// TestJudgeParameter_EachCheckIndependent 逐条验证 judgeParameter 的三道检查。
//
// 为什么要单独测每一道：
//
//	judgeParameter 有三道闸门（应用成功 / 读回相符 / 有执行路径证据）。
//	只断言「结果不是 VALIDATED」的话，删掉任一道都不会被测出来 ——
//	另外两道还在拦，结果一样。
//
//	必须构造「只差某一项」的输入，才能钉住每一道。
func TestJudgeParameter_EachCheckIndependent(t *testing.T) {
	base := ParameterVerification{
		ParameterID:           "p",
		DeclaredValue:         1,
		AppliedValue:          10,
		ReadbackValue:         10,
		ApplicationStatus:     "APPLIED",
		ExecutionPathObserved: true,
	}
	// 先确认基准输入判 VALIDATED
	if got := judgeParameter(base); got != ParameterValidated {
		t.Fatalf("基准输入应判 VALIDATED，实际 %s", got)
	}

	// 闸门 1：应用失败（其余齐全）
	noApply := base
	noApply.ApplicationStatus = "REJECTED"
	if got := judgeParameter(noApply); got == ParameterValidated {
		t.Error("应用失败时不得 VALIDATED")
	}

	// 闸门 2：无读回值（其余齐全）
	noReadback := base
	noReadback.ReadbackValue = nil
	if got := judgeParameter(noReadback); got == ParameterValidated {
		t.Error("无读回值时不得 VALIDATED：写入成功只证明文件改了，不证明程序认了")
	}

	// 闸门 3：读回不符（其余齐全）
	mismatch := base
	mismatch.ReadbackValue = 99
	if got := judgeParameter(mismatch); got == ParameterValidated {
		t.Error("读回值不符时不得 VALIDATED：写进去的没生效")
	}

	// 闸门 4：无执行路径证据（其余齐全）
	noPath := base
	noPath.ExecutionPathObserved = false
	if got := judgeParameter(noPath); got == ParameterValidated {
		t.Error("无执行路径证据时不得 VALIDATED：无法证明程序真的用了这个值")
	}
}

// TestVerifyTests_ZeroCasesIsBlocked 验证零测试用例被阻断。
//
// 这是一个真实存在的陷阱：很多测试框架在「没匹配到任何用例」时
// 退出码是 0，看起来全过了，实际什么都没测。
// 不拦这个，「测试通过」会变成一句空话。
func TestVerifyTests_ZeroCasesIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode16(t, r)

	status, err := r.Step(AccessNodeVerifyTests, &VerifyTestsInput{
		Passed:     true, // 框架说成功了
		TotalTests: 0,    // 但一个用例都没跑
	})
	if err == nil {
		t.Fatal("零测试用例不应算通过")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyTests)
	if res.Code != "NO_TEST_CASES" {
		t.Errorf("错误码应为 NO_TEST_CASES，实际 %s", res.Code)
	}
}

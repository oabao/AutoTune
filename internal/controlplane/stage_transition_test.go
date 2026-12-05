package controlplane

import (
	"context"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件测试 ④-6 的**回跳链路**：节点 16 的 NEEDS_SUPPLEMENT 是否
// 真的驱动编排器回到节点 11。
//
// 这是 codex 报告 05 指出的核心缺口：
//
//	「NewStageHandler 尚未接入 TransitionHandler，节点 16 不能真正
//	  驱动 Jump」—— Transition 模型完成但链路未通。
//
// 因此这里的测试必须**经过真实编排器**（RunPipelineWithTransitions）。
// 只测 handler 返回值无法证明「回跳真的发生了」—— 那只是
// 「handler 说它想回跳」，与「编排器真的回去了」是两件事。

// TestStageTransitionHandlerDrivesJump 验证样本不足时真的回跳重跑工作负载。
func TestStageTransitionHandlerDrivesJump(t *testing.T) {
	dir := t.TempDir()
	deps := StageDeps{
		Snapshot: SnapshotDeps{Input: ExperimentSnapshotInput{
			ExperimentID:   "e1",
			WorkspaceRoot:  dir,
			CandidateFiles: []SnapshotFile{{RelPath: "app.yaml", Content: "x: 1\n"}},
		}},
		Runtime: RuntimeDeps{
			Deployer:      &fakeDeployAdapter{},
			DeployRequest: deployRequest(adapter.LifecycleModeOneShot),
		},
		Build: BuildDeps{Builder: newFakeBuilder(), Request: buildRequest(dir)},
		Sampling: SamplingDeps{
			Workload:        experiment.WorkloadSnapshot{ID: "wl", DurationSeconds: 60, Concurrency: 1},
			Rounds:          3,
			RequiredMetrics: []string{"latency"},
			WarmupInput:     WarmupInput{Policy: WarmupPolicyWarnAndContinue},
			// 只有 1 轮样本 ⇒ 节点 16 判 NEEDS_SUPPLEMENT ⇒ 回跳
			Samples: []experiment.MetricSample{
				experiment.NewMetricSample(1, map[string]float64{"latency": 1}),
			},
			// 允许补采样
			RepeatOrSupplement: &SupplementPolicy{MaxRounds: 2},
		},
		Verify: VerifyDeps{
			Correctness: CorrectnessInput{
				Adapter: &fakeCorrectnessAdapter{passes: true, stable: "x"},
				Context: &adapter.Context{}, Samples: 1,
			},
		},
	}

	ctx, err := experiment.NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}
	deps.Orchestration.RegisterCleanup = ctx.RegisterCleanup

	// 前 4 个节点未实现，预置为已完成
	for _, c := range experiment.AllNodeCodes()[:4] {
		_ = ctx.RecordResult(experiment.NodeResult{Code: c, Status: experiment.NodePassed})
	}

	h := NewStageTransitionHandler(context.Background(), deps)
	err = experiment.RunPipelineWithTransitions(ctx, nil, h, experiment.NewJumpBudget(2))

	// 样本始终只有 1 个 ⇒ 永远不足 ⇒ 预算用尽后报错
	if err == nil {
		t.Fatal("样本始终不足却成功结束（回跳没生效）")
	}
	if !strings.Contains(err.Error(), "回跳") {
		t.Fatalf("错误应指出回跳预算用尽: %v", err)
	}

	// 关键证据：节点 11 被**执行了多次**（原一轮 + 回跳补采样）
	if n := ctx.ExecCount(experiment.NodeRunWorkload); n < 2 {
		t.Fatalf("工作负载只执行了 %d 次：节点 16 的 NEEDS_SUPPLEMENT 没有驱动回跳", n)
	}
	if n := ctx.ExecCount(experiment.NodeRepeatOrSupplement); n < 2 {
		t.Fatalf("补采样节点只执行了 %d 次", n)
	}
}

// TestStageTransitionHandlerNoJumpWithoutPolicy 验证未配策略时不回跳。
//
// 没配策略却回跳，等于「调用方没想清楚要不要补采样，系统自作主张」。
// 如实返回 NEEDS_SUPPLEMENT_NO_JUMP，让上层决定。
func TestStageTransitionHandlerNoJumpWithoutPolicy(t *testing.T) {
	deps := StageDeps{
		Sampling: SamplingDeps{
			// 不给 RepeatOrSupplement
			Samples: []experiment.MetricSample{
				experiment.NewMetricSample(1, map[string]float64{"latency": 1}),
			},
		},
	}
	h := NewStageTransitionHandler(context.Background(), deps)
	_, st, ec, _, tr := h(&StageOutput{
		Warmup:  &WarmupOutput{},
		Samples: deps.Sampling.Samples,
		Selection: &experiment.SampleSelection{
			Primary: []experiment.MetricSample{experiment.NewMetricSample(1, map[string]float64{"latency": 1})},
		},
	}, experiment.NodeRepeatOrSupplement)

	if tr.Kind != "" && tr.Kind != experiment.TransitionContinue {
		t.Fatalf("未配策略却回跳（调用方没想清楚就重跑）: %v", tr)
	}
	if st != experiment.NodePassed {
		t.Fatalf("应 PASSED，实际 %s", st)
	}
	if ec != "NEEDS_SUPPLEMENT_NO_JUMP" {
		t.Fatalf("机器码应为 NEEDS_SUPPLEMENT_NO_JUMP，实际 %q", ec)
	}
}

// TestStageTransitionHandlerOnlySupplementJumps 验证只有节点 16 产生回跳。
//
// 其他节点若也产生 Jump，编排器会莫名其妙地回退 ——
// 而报告里看起来只是「多跑了几轮」。
func TestStageTransitionHandlerOnlySupplementJumps(t *testing.T) {
	h := NewStageTransitionHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Sampling: SamplingDeps{
			RepeatOrSupplement: &SupplementPolicy{MaxRounds: 2},
		},
	})
	for _, code := range []experiment.NodeCode{
		experiment.NodeWarmup, experiment.NodeCollectMetrics, experiment.NodeValidateInput,
		experiment.NodeRunWorkload, experiment.NodeReconcileDependencies,
	} {
		_, _, _, _, tr := h(nil, code)
		if tr.Kind != "" && tr.Kind != experiment.TransitionContinue {
			t.Fatalf("节点 %s 产生了非 Continue 转移: %v", code, tr)
		}
	}
}

// TestStageTransitionHandlerNoJumpWhenEnoughSamples 验证样本充足时不回跳。
//
// 这是最关键的反向对照：没有它，一个「永远回跳」的实现
// 也能让 TestStageTransitionHandlerDrivesJump 通过（因为那个测试
// 期望的正是「回跳后预算用尽」）。
func TestStageTransitionHandlerNoJumpWhenEnoughSamples(t *testing.T) {
	enough := []experiment.MetricSample{
		experiment.NewMetricSample(1, map[string]float64{"latency": 1}),
		experiment.NewMetricSample(2, map[string]float64{"latency": 1}),
		experiment.NewMetricSample(3, map[string]float64{"latency": 1}),
	}
	h := NewStageTransitionHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Sampling: SamplingDeps{
			Samples:            enough,
			RepeatOrSupplement: &SupplementPolicy{MaxRounds: 2},
		},
	})
	_, st, ec, _, tr := h(&StageOutput{
		Warmup:  &WarmupOutput{},
		Samples: enough,
		Selection: &experiment.SampleSelection{
			Primary: enough,
		},
	}, experiment.NodeRepeatOrSupplement)

	if tr.Kind != "" && tr.Kind != experiment.TransitionContinue {
		t.Fatalf("样本充足却回跳（会让实验无限重跑）: %v", tr)
	}
	if st != experiment.NodePassed || ec != "" {
		t.Fatalf("样本充足应 PASSED 无标注，实际 %s/%q", st, ec)
	}
}

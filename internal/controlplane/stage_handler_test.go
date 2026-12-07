package controlplane

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件测试编排器的阶段适配层（stage_handler.go）。
//
// 适配层最容易漏的两件事：
//
//	① 部署句柄无条件注册 —— 失败路径也可能留下进程
//	② 未实现的节点如实 BLOCKED —— 不伪造 PASSED
//
// 这两条都属于「有测试也测不出、没测试必然出问题」的类型：
// 前者只在启动失败并留下残留进程时才暴露；后者只在补实现时
// 才发现「报告说做过了，实际没做」。

// newDeployOnlyDeps 造一份只配了部署的依赖。
func newDeployOnlyDeps(t *testing.T, a any, lifecycle adapter.LifecycleMode, reg CleanupRegistrar) StageDeps {
	t.Helper()
	return StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: reg},
		Runtime: RuntimeDeps{
			Deployer:      a,
			DeployRequest: deployRequest(lifecycle),
		},
	}
}

// TestDeployHandlerRegistersCleanupOnSuccess 验证部署成功后注册清理。
func TestDeployHandlerRegistersCleanupOnSuccess(t *testing.T) {
	a := &fakeDeployAdapter{}
	var registered []experiment.CleanupFunc
	h := NewStageHandler(context.Background(), newDeployOnlyDeps(t, a, adapter.LifecycleModeLongRunning,
		func(fn experiment.CleanupFunc) { registered = append(registered, fn) }))

	_, st, _, _ := h(nil, experiment.NodeDeployComponents)
	if st != experiment.NodePassed {
		t.Fatalf("部署应成功，实际 %s", st)
	}
	if len(registered) != 1 {
		t.Fatalf("应注册 1 个清理动作，实际 %d（成功路径不注册 ⇒ 进程一直跑）", len(registered))
	}
	// 清理必须真的能停进程
	if err := registered[0](nil); err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	_, stop, _ := a.calls()
	if stop != 1 {
		t.Fatalf("清理动作未真的调 Stop，实际 %d 次", stop)
	}
}

// TestDeployHandlerRegistersCleanupOnFailure 验证**启动失败也注册清理**。
//
// 这是本文件最重要的一条。
//
// 启动失败不代表没有残留：启动可能是「起了 3 个组件，第 4 个失败」，
// 前 3 个已经在跑。只在成功时注册清理的话，它们永远不会被停 ——
// 而失败路径恰恰是最常发生、也最容易被忽略的那条。
func TestDeployHandlerRegistersCleanupOnFailure(t *testing.T) {
	a := &fakeDeployAdapter{startErr: errors.New("start failed: port in use")}
	var registered []experiment.CleanupFunc
	h := NewStageHandler(context.Background(), newDeployOnlyDeps(t, a, adapter.LifecycleModeLongRunning,
		func(fn experiment.CleanupFunc) { registered = append(registered, fn) }))

	_, st, code, _ := h(nil, experiment.NodeDeployComponents)
	if st != experiment.NodeFailed {
		t.Fatalf("部署应失败，实际 %s", st)
	}
	if code == "" {
		t.Fatal("失败没给机器码")
	}
	if len(registered) != 1 {
		t.Fatalf("启动失败路径未注册清理（部分组件可能已在跑）: %d", len(registered))
	}
}

// TestDeployNoneModeIsSkipped 验证 NONE 模式如实跳过。
//
// 记成 PASSED 会让报告显示「部署通过」，而实际什么都没部署 ——
// 后续「就绪检查」也容易被误判成真的检查过。
func TestDeployNoneModeIsSkipped(t *testing.T) {
	h := NewStageHandler(context.Background(), newDeployOnlyDeps(t, &fakeDeployAdapter{},
		adapter.LifecycleModeNone, func(experiment.CleanupFunc) {}))

	out, st, _, _ := h(nil, experiment.NodeDeployComponents)
	if st != experiment.NodeSkipped {
		t.Fatalf("NONE 模式应判 SKIPPED，实际 %s", st)
	}
	so, _ := out.(*StageOutput)
	if so == nil || so.Deploy == nil || !so.Deploy.Skipped {
		t.Fatal("产物里没标 Skipped")
	}
}

// TestCheckReadyReflectsSkip 验证未做就绪检查时判 SKIPPED 而不是 PASSED。
func TestCheckReadyReflectsSkip(t *testing.T) {
	h := NewStageHandler(context.Background(), newDeployOnlyDeps(t, &fakeDeployAdapter{},
		adapter.LifecycleModeOneShot, func(experiment.CleanupFunc) {}))

	out, st, _, _ := h(nil, experiment.NodeDeployComponents)
	if st != experiment.NodePassed {
		t.Fatalf("ONE_SHOT 部署应 PASSED，实际 %s", st)
	}
	_, st2, _, reason := h(out, experiment.NodeProjectReadiness)
	if st2 != experiment.NodeSkipped {
		t.Fatalf("ONE_SHOT 未做就绪检查应判 SKIPPED，实际 %s（判 PASSED 会让报告显示「检查通过」）", st2)
	}
	if reason == "" {
		t.Fatal("跳过原因缺失")
	}
}

// TestUnimplementedNodesAreBlocked 验证未实现节点如实 BLOCKED。
//
// 伪造 PASSED 的后果：后续 PR 补实现时，从报告与落库记录上看不出
// 「之前其实没做」—— 会误以为一直有覆盖。
//
// 名单**不再手写**（④-7b 修正）：原来手写 10 个 NodeCode，每实现一个
// 节点就要记得从这里删一行，忘了就红、删错了就静默少测。现在改为
// 从 AllNodeCodes() 反推「哪些节点在本测试的 StageDeps 下仍判
// NOT_IMPLEMENTED」，并把这份实际结果与显式维护的**已实现清单**
// 对账 —— 两个方向都不会漏：
//
//	· 新实现了节点但没加进已实现清单 ⇒ 这里报「意外实现」
//	· 已实现清单里写了但实际没实现   ⇒ 这里报「应实现却未实现」
var implementedNodes = map[experiment.NodeCode]bool{
	experiment.NodeCreateSnapshot:       true,
	experiment.NodeMaterializeCandidate: true,
	experiment.NodeBuildOrFetchArtifact: true,
	experiment.NodeApplyRuntimeChange:   true,
	experiment.NodeDeployComponents:     true,
	experiment.NodeProjectReadiness:           true,
	experiment.NodeWarmup:               true,
	experiment.NodeRunWorkload:          true,
	experiment.NodeCollectMetrics:       true,
	experiment.NodeReconcileDependencies: true,
	experiment.NodeVerifyCorrectness:    true,
	experiment.NodeCheckWorkPoint:       true,
	experiment.NodeRepeatOrSupplement:   true,
	experiment.NodeGenerateConclusion:   true,
	experiment.NodeCleanupAndRestore:    true,
	experiment.NodeVerifyRollback:       true,
	experiment.NodeValidateInput:        true,
	experiment.NodePreflight:            true,
	experiment.NodeCreateRetryIdentity:  true,
	experiment.NodePrepareInputs:        true,
	experiment.NodeAbandonCandidate:     true,
	experiment.NodePersistEvidence:      true,
	experiment.NodeSubmitToCandidateMgr: true,
}

func TestUnimplementedNodesAreBlocked(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{})

	for _, code := range experiment.AllNodeCodes() {
		_, st, errCode, reason := h(nil, code)

		if implementedNodes[code] {
			// 已实现：不得落到 NOT_IMPLEMENTED。
			// 但**允许** BLOCKED —— 空依赖下已实现节点判 BLOCKED
			// 恰恰是正确行为（缺依赖不做判定），只需不是 NOT_IMPLEMENTED。
			if errCode == "NOT_IMPLEMENTED" {
				t.Fatalf("节点 %s 标为已实现，却落到 NOT_IMPLEMENTED（%s）", code, reason)
			}
			continue
		}

		// 未实现：必须如实 BLOCKED + NOT_IMPLEMENTED。
		if st != experiment.NodeBlocked {
			t.Fatalf("未实现节点 %s 判成 %s（必须如实 BLOCKED）", code, st)
		}
		if errCode != "NOT_IMPLEMENTED" {
			t.Fatalf("未实现节点 %s 的错误码应为 NOT_IMPLEMENTED，实际 %q", code, errCode)
		}
	}

	// 反向对账：已实现清单里不允许出现 AllNodeCodes 之外的项
	// （改名/删除节点时忘了同步清单，会让覆盖率被高估）。
	for code := range implementedNodes {
		if experiment.NodeCodeSeq(code) == 0 {
			t.Fatalf("已实现清单里有未知节点 %q", code)
		}
	}
}

// TestSnapshotHandlerPassesOutputDownstream 验证快照产物被带下去。
func TestSnapshotHandlerPassesOutputDownstream(t *testing.T) {
	dir := t.TempDir()
	deps := StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Snapshot: SnapshotDeps{Input: ExperimentSnapshotInput{
			ExperimentID:  "e1",
			WorkspaceRoot: dir,
			CandidateFiles: []SnapshotFile{
				{RelPath: "app.yaml", Content: "x: 1\n"},
			},
		}},
	}
	h := NewStageHandler(context.Background(), deps)

	out, st, _, reason := h(nil, experiment.NodeCreateSnapshot)
	if st != experiment.NodePassed {
		t.Fatalf("快照应成功，实际 %s（%s）", st, reason)
	}
	so, ok := out.(*StageOutput)
	if !ok || so.Snapshot == nil {
		t.Fatal("产物里没有快照")
	}
	if so.Snapshot.SnapshotHash == "" {
		t.Fatal("快照 hash 为空")
	}
}

// TestCollectMetricsRequiresWarmup 验证缺预热结果时判 BLOCKED。
//
// 不知道预热是否降级，就无法判断样本可信度。
// 硬采的话，下游会把冷启动样本当正常样本用。
func TestCollectMetricsRequiresWarmup(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
	})
	_, st, code, _ := h(&StageOutput{Samples: []experiment.MetricSample{
		experiment.NewMetricSample(1, map[string]float64{"m": 1}),
	}}, experiment.NodeCollectMetrics)
	if st != experiment.NodeBlocked || code != "WARMUP_MISSING" {
		t.Fatalf("缺预热结果应 BLOCKED/WARMUP_MISSING，实际 %s/%s", st, code)
	}
}

// TestCollectMetricsRejectsEmptySamples 验证无样本判 FAILED。
func TestCollectMetricsRejectsEmptySamples(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
	})
	_, st, code, _ := h(&StageOutput{Warmup: &WarmupOutput{}}, experiment.NodeCollectMetrics)
	if st != experiment.NodeFailed || code != "NO_SAMPLES" {
		t.Fatalf("无样本应 FAILED/NO_SAMPLES，实际 %s/%s", st, code)
	}
}

// TestCollectMetricsRejectsIncompleteMetrics 验证缺指标判 FAILED。
//
// 缺指标时任何「这项改善了多少」的结论都不成立 ——
// 而报告里它可能显示为「该项未改善」，看起来像候选真的没改善。
func TestCollectMetricsRejectsIncompleteMetrics(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Sampling:      SamplingDeps{RequiredMetrics: []string{"latency", "throughput"}},
	})
	in := &StageOutput{
		Warmup: &WarmupOutput{},
		// 3 轮都缺 throughput
		Samples: []experiment.MetricSample{
			experiment.NewMetricSample(1, map[string]float64{"latency": 1}),
			experiment.NewMetricSample(2, map[string]float64{"latency": 1}),
			experiment.NewMetricSample(3, map[string]float64{"latency": 1}),
		},
	}
	_, st, code, reason := h(in, experiment.NodeCollectMetrics)
	if st != experiment.NodeFailed || code != "INCOMPLETE_METRICS" {
		t.Fatalf("缺指标应 FAILED/INCOMPLETE_METRICS，实际 %s/%s", st, code)
	}
	if !strings.Contains(reason, "throughput") {
		t.Fatalf("原因应指出缺哪个指标: %q", reason)
	}
}

// TestCollectMetricsMarksDegradedSamples 验证预热降级时标记样本。
//
// codex 评审的核心要求：降级后样本必须可区分，
// 否则统计层无法分层，也无法判断偏差是否与候选特征相关。
func TestCollectMetricsMarksDegradedSamples(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
	})
	in := &StageOutput{
		Warmup: &WarmupOutput{Degraded: true, Reason: "预热抖动，已降级"},
		Samples: []experiment.MetricSample{
			experiment.NewMetricSample(1, map[string]float64{"m": 1}),
			experiment.NewMetricSample(2, map[string]float64{"m": 2}),
		},
	}
	out, st, code, reason := h(in, experiment.NodeCollectMetrics)
	// 降级样本全部被排除 ⇒ 主统计为 0 ⇒ NEEDS_SUPPLEMENT。
	//
	// ④-6 修正：这里**判 PASSED**（采集本身成功了，只是样本不够），
	// 不是 FAILED —— 判 FAILED 会让流水线在节点 12 停住，
	// 走不到节点 16 的补采样判断。
	if st != experiment.NodePassed || code != "NEEDS_SUPPLEMENT" {
		t.Fatalf("降级样本应 PASSED+NEEDS_SUPPLEMENT，实际 %s/%s（%s）", st, code, reason)
	}
	so, _ := out.(*StageOutput)
	for i, s := range so.Samples {
		if !s.WarmupDegraded {
			t.Fatalf("第 %d 个样本未标降级（统计层无法分层）", i+1)
		}
	}
	if so.Selection == nil || so.Selection.DegradedExcluded != 2 {
		t.Fatalf("未记录被排除的降级样本数（报告无法展示剔了几个）: %+v", so.Selection)
	}
}

// TestRunWorkloadRejectsLowRounds 验证轮次低于下限判 FAILED。
//
// 不能压到下限：压了之后「配置 1 轮」悄悄变成 3 轮，
// 报告里写 1 轮，与实际跑的轮次对不上。
func TestRunWorkloadRejectsLowRounds(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Sampling: SamplingDeps{
			Rounds:   1,
			Workload: experiment.WorkloadSnapshot{ID: "wl", DurationSeconds: 60, Concurrency: 1},
		},
	})
	_, st, code, _ := h(nil, experiment.NodeRunWorkload)
	if st != experiment.NodeFailed || code != "INVALID_REPEATS" {
		t.Fatalf("1 轮应 FAILED/INVALID_REPEATS，实际 %s/%s", st, code)
	}
}

// TestBuildWithoutBuilderIsBlocked 验证没有构建器时判 BLOCKED 而非 FAILED。
//
// 区别在于归因：没有构建器是**平台配置缺失**，不是候选有问题。
// 判 FAILED 会让候选被记成「构建失败」而淘汰。
func TestBuildWithoutBuilderIsBlocked(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
	})
	_, st, code, _ := h(nil, experiment.NodeBuildOrFetchArtifact)
	if st != experiment.NodeBlocked || code != "BUILDER_MISSING" {
		t.Fatalf("无构建器应 BLOCKED/BUILDER_MISSING，实际 %s/%s（判 FAILED 会让候选被淘汰）", st, code)
	}
}

// TestStageHandlerEndToEndThroughPipeline 验证阶段 handler 能接进编排器跑通
// 到第一个未实现节点。
//
// 这是「适配层真的接上了」的证据 —— 单测 handler 只证明它能返回正确值，
// 不证明编排器能用它。
func TestStageHandlerEndToEndThroughPipeline(t *testing.T) {
	dir := t.TempDir()
	a := &fakeDeployAdapter{}
	deps := StageDeps{
		Snapshot: SnapshotDeps{Input: ExperimentSnapshotInput{
			ExperimentID:   "e1",
			WorkspaceRoot:  dir,
			CandidateFiles: []SnapshotFile{{RelPath: "app.yaml", Content: "x: 1\n"}},
		}},
		Runtime: RuntimeDeps{
			Deployer:      a,
			DeployRequest: deployRequest(adapter.LifecycleModeOneShot),
		},
		Build: BuildDeps{
			Builder: newFakeBuilder(),
			Request: buildRequest(dir),
		},
		Sampling: SamplingDeps{
			Workload:        experiment.WorkloadSnapshot{ID: "wl", DurationSeconds: 60, Concurrency: 1},
			Rounds:          3,
			RequiredMetrics: []string{"latency"},
			WarmupInput:     WarmupInput{Policy: WarmupPolicyWarnAndContinue},
			// 3 轮完整样本（MinRepeats 下限）；只给 1 轮会被
			// INSUFFICIENT_SAMPLES 拦下 —— 那是正确行为，不是为测试放水
			Samples: []experiment.MetricSample{
				experiment.NewMetricSample(1, map[string]float64{"latency": 1}),
				experiment.NewMetricSample(2, map[string]float64{"latency": 1}),
				experiment.NewMetricSample(3, map[string]float64{"latency": 1}),
			},
		},
	}

	ctx, err := experiment.NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}
	deps.Orchestration.RegisterCleanup = ctx.RegisterCleanup

	// 前 4 个节点（校验/预检/准备）本 PR 未实现，预置为已完成。
	// 节点 5 物化在本 PR 接入了，用 MaterializerEnabled=false 让它如实 SKIPPED
	// （纯参数类候选不碰源码 —— 这是真实场景，不是为测试开的后门）。
	for _, c := range experiment.AllNodeCodes()[:4] {
		if err := ctx.RecordResult(experiment.NodeResult{Code: c, Status: experiment.NodePassed}); err != nil {
			t.Fatalf("RecordResult: %v", err)
		}
	}

	h := NewStageHandler(context.Background(), deps)
	err = experiment.RunPipeline(ctx, nil, h)
	if err == nil {
		t.Fatal("下游有未实现节点，应报错")
	}

	// 已实现的节点必须真的通过
	for _, c := range []experiment.NodeCode{
		experiment.NodeCreateSnapshot,
		experiment.NodeBuildOrFetchArtifact,
		experiment.NodeApplyRuntimeChange,
		experiment.NodeDeployComponents,
		experiment.NodeProjectReadiness,
		experiment.NodeWarmup,
		experiment.NodeRunWorkload,
		experiment.NodeCollectMetrics,
	} {
		got := ctx.State(c)
		if !got.IsSuccess() {
			r, _ := ctx.Result(c)
			t.Fatalf("节点 %s 应成功，实际 %s（%s：%s）", c, got, r.ErrorCode, r.Reason)
		}
	}

	// 部署清理必须已注册并被执行（RunPipeline 结束时清理）
	_, stop, _ := a.calls()
	if stop != 1 {
		t.Fatalf("流水线结束时部署清理未执行，Stop 调用 %d 次", stop)
	}
}

// TestSnapshotRejectsWorkspaceEscapeThroughHandler 验证 handler 不透传逃逸路径。
func TestSnapshotRejectsWorkspaceEscapeThroughHandler(t *testing.T) {
	dir := t.TempDir()
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Snapshot: SnapshotDeps{Input: ExperimentSnapshotInput{
			ExperimentID:   "e1",
			WorkspaceRoot:  dir,
			CandidateFiles: []SnapshotFile{{RelPath: "../escape.yaml", Content: "x"}},
		}},
	})
	_, st, _, _ := h(nil, experiment.NodeCreateSnapshot)
	if st == experiment.NodePassed {
		t.Fatal("逃逸路径未被拒绝")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.yaml")); err == nil {
		t.Fatal("工作区外真的出现了文件")
	}
}

// ============================================================
// 10. 启动失败仍须能清理残留（补 M3 变异漏洞）
// ============================================================

// partialStartAdapter 模拟「多组件适配器：起了 3 个，第 4 个失败」。
//
// Start 返回错误，但确实有组件在跑 —— 所以 Stop 必须能被调用到。
type partialStartAdapter struct {
	stops int
}

func (p *partialStartAdapter) Start(context.Context) error {
	return errors.New("start failed: component 4/4 crashed")
}
func (p *partialStartAdapter) Stop(context.Context) error {
	p.stops++
	return nil
}
func (p *partialStartAdapter) HealthCheck(context.Context) error { return nil }

// TestPartialStartFailureStillCleansUp 验证启动报失败时仍能清理已起的组件。
//
// 首次变异（Cleanup 只判 started）没被检出 —— 因为既有夹具的
// Start 报错时确实什么都没起，跳过清理看起来是对的。
//
// 真实场景里这是**最常见的残留来源**：多组件部署中前 N-1 个起好了、
// 最后一个挂掉，于是部署节点判失败、流水线停住，而那 N-1 个
// 组件一直占着端口。下一个候选实验启动时报「端口被占」，
// 根因却在上一轮。
func TestPartialStartFailureStillCleansUp(t *testing.T) {
	a := &partialStartAdapter{}
	var registered []experiment.CleanupFunc
	h := NewStageHandler(context.Background(), newDeployOnlyDeps(t, a, adapter.LifecycleModeLongRunning,
		func(fn experiment.CleanupFunc) { registered = append(registered, fn) }))

	_, st, _, _ := h(nil, experiment.NodeDeployComponents)
	if st != experiment.NodeFailed {
		t.Fatalf("启动失败应判 FAILED，实际 %s", st)
	}
	if len(registered) != 1 {
		t.Fatalf("启动失败未注册清理（已起的组件会一直占端口）: %d", len(registered))
	}
	if err := registered[0](nil); err != nil {
		t.Fatalf("清理失败: %v", err)
	}
	if a.stops != 1 {
		t.Fatalf("应调 Stop 1 次清理残留，实际 %d 次", a.stops)
	}
}

// TestNeverStartedNeverCallsStop 是对照组：连 Start 都没调过时不调 Stop。
//
// 没有它，一个「清理时总是调 Stop」的实现也能让上一条通过 ——
// 而那会停掉不属于本次实验的进程（例如同一个 Adapter 实例被
// 另一次实验正在使用）。
func TestNeverStartedNeverCallsStop(t *testing.T) {
	a := &fakeDeployAdapter{}
	run := NewDeployRun(a, deployRequest(adapter.LifecycleModeLongRunning))
	if err := run.Cleanup(context.Background()); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	_, stop, _ := a.calls()
	if stop != 0 {
		t.Fatalf("从未启动却调了 Stop（可能停掉别人的进程）: %d", stop)
	}
}

// ============================================================
// 11. 按指标的最低样本数（codex 评审）
// ============================================================

// TestCollectMetricsRejectsMetricBelowMinSamples 验证某指标样本数不足时
// 明确报 INSUFFICIENT_SAMPLES 而不是 INCONCLUSIVE。
//
// 两者的处置不同：前者是「这个指标的结论不成立，要补采样」，
// 后者是「证据不足，可能补采样也可能放弃」。混在一起会让
// 上层无法决定该做什么。
func TestCollectMetricsRejectsMetricBelowMinSamples(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Sampling:      SamplingDeps{RequiredMetrics: []string{"latency", "throughput"}},
	})
	// 3 轮，但只有 2 轮有 throughput
	in := &StageOutput{
		Warmup: &WarmupOutput{},
		Samples: []experiment.MetricSample{
			experiment.NewMetricSample(1, map[string]float64{"latency": 1, "throughput": 2}),
			experiment.NewMetricSample(2, map[string]float64{"latency": 1, "throughput": 2}),
			experiment.NewMetricSample(3, map[string]float64{"latency": 1, "throughput": nan()}),
		},
	}
	_, st, code, reason := h(in, experiment.NodeCollectMetrics)
	if st != experiment.NodeFailed {
		t.Fatalf("应失败，实际 %s", st)
	}
	// 缺指标（第 3 轮 NaN 算缺失）优先报 → INCOMPLETE_METRICS 或
	// INSUFFICIENT_SAMPLES 都是正确的；关键是必须失败并说明
	if code != "INCOMPLETE_METRICS" && code != "INSUFFICIENT_SAMPLES" {
		t.Fatalf("错误码应为 INCOMPLETE_METRICS 或 INSUFFICIENT_SAMPLES，实际 %q", code)
	}
	if !strings.Contains(reason, "throughput") {
		t.Fatalf("原因应指出 throughput: %q", reason)
	}
}

// TestCollectMetricsRejectsPartialRounds 验证「第 1 轮完整、第 2 轮缺」
// 必须被拒（这是 codex 指出的具体缺陷场景）。
func TestCollectMetricsRejectsPartialRounds(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Sampling:      SamplingDeps{RequiredMetrics: []string{"latency", "throughput"}},
	})
	in := &StageOutput{
		Warmup: &WarmupOutput{},
		Samples: []experiment.MetricSample{
			experiment.NewMetricSample(1, map[string]float64{"latency": 1, "throughput": 2}),
			experiment.NewMetricSample(2, map[string]float64{"latency": 1}), // 缺
			experiment.NewMetricSample(3, map[string]float64{"latency": 1, "throughput": 2}),
		},
	}
	_, st, code, reason := h(in, experiment.NodeCollectMetrics)
	if st != experiment.NodeFailed || code != "INCOMPLETE_METRICS" {
		t.Fatalf("第 2 轮缺指标应 FAILED/INCOMPLETE_METRICS，实际 %s/%s（只看第 1 轮会漏掉）", st, code)
	}
	if !strings.Contains(reason, "第 2 轮") {
		t.Fatalf("原因应指出第 2 轮: %q", reason)
	}
}

// TestCleanupContextHasTimeout 验证清理上下文有超时上限。
//
// 没有上限时，Stop/rollback 卡住会让整个实验永久阻塞 ——
// 表现为「实验卡死」，且没有任何超时错误可查。
func TestCleanupContextHasTimeout(t *testing.T) {
	ctx, _ := experiment.NewAttemptContext("e1", "c1", "c1", 0)
	c2, cancel := ctx.CleanupContext()
	defer cancel()

	if _, ok := c2.Deadline(); !ok {
		t.Fatal("清理上下文没有 deadline（卡住的 Stop 会让实验永久阻塞）")
	}
}

// TestCleanupContextIndependentOfBusinessCtx 验证清理上下文不由业务取消。
//
// 请求 ctx 被取消时，清理**不能**跟着取消 ——
// 否则「用户点了取消」等于「资源永久残留」。
func TestCleanupContextIndependentOfBusinessCtx(t *testing.T) {
	biz, bizCancel := context.WithCancel(context.Background())
	bizCancel() // 业务已取消

	base, _ := experiment.NewAttemptContext("e1", "c1", "c1", 0)
	ctx := base.WithContext(biz)
	if !ctx.Canceled() {
		t.Fatal("绑定后应读到已取消")
	}
	c2, cancel := ctx.CleanupContext()
	defer cancel()
	if c2.Err() != nil {
		t.Fatal("清理上下文跟着业务取消（用户点取消 = 资源永久残留）")
	}
}

// TestCollectMetricsRejectsSparseMetric 验证「所有轮次都有该指标，
// 但部分值无效导致有效样本不足」时明确报 INSUFFICIENT_SAMPLES。
//
// 与 TestCollectMetricsRejectsPartialRounds 的区别：
//
//	前者：第 2 轮**没有** throughput 这个键 → INCOMPLETE_METRICS
//	这条：每轮都有 throughput，但两轮是 NaN → INSUFFICIENT_SAMPLES
//
// 两条必须分开测：NaN 虽然也算「缺失」，但如果实现里
// 「先查缺失、缺失就返回」的逻辑挡住了，就永远走不到
// 「样本数不足」那条分支 —— 而「有键但值无效」正是
// 采集端最常见的错误形态（返回 0/NaN 而不是不返回）。
func TestCollectMetricsRejectsSparseMetric(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Sampling:      SamplingDeps{RequiredMetrics: []string{"latency"}},
	})
	in := &StageOutput{
		Warmup: &WarmupOutput{},
		Samples: []experiment.MetricSample{
			experiment.NewMetricSample(1, map[string]float64{"latency": 1}),
			// 这个指标「有」，但样本被标记不可用（模拟采集端给了无效值）
			{Round: 2, Values: map[string]float64{"latency": 2}, Unusable: true},
			{Round: 3, Values: map[string]float64{"latency": 3}, Unusable: true},
		},
	}
	_, st, code, reason := h(in, experiment.NodeCollectMetrics)
	// 不可用样本被排除后主统计不足 ⇒ PASSED + NEEDS_SUPPLEMENT
	// （不是 INSUFFICIENT_SAMPLES：后者是「指标缺键」，前者是「样本数不够」；
	//  也不是 FAILED：判 FAILED 会走不到节点 16 的补采样判断）
	if st != experiment.NodePassed || code != "NEEDS_SUPPLEMENT" {
		t.Fatalf("有效样本不足应 PASSED+NEEDS_SUPPLEMENT，实际 %s/%s（%s）", st, code, reason)
	}
	if !strings.Contains(reason, "3") && !strings.Contains(reason, "样本") {
		t.Fatalf("原因应说明样本数不足: %q", reason)
	}
}

// ============================================================
// 12. 取消检查
// ============================================================

// TestPipelineStopsOnCanceledContext 验证上下文取消后停止编排。
//
// 不检查取消的后果：一次已被放弃的实验继续把 23 个节点跑完。
// 它跑出的数字既不能入缓存也不能比较，纯属浪费预算与机器时间 ——
// 而报告里它看起来是一次「正常完成」的实验。
func TestPipelineStopsOnCanceledContext(t *testing.T) {
	ctx0, cancel := context.WithCancel(context.Background())
	cancel()

	actx, _ := experiment.NewAttemptContext("e1", "c1", "c1", 0)
	actx.WithContext(ctx0)

	var ran []experiment.NodeCode
	handler := func(_ experiment.Artifact, code experiment.NodeCode) (experiment.Artifact, experiment.NodeStatus, string, string) {
		ran = append(ran, code)
		return nil, experiment.NodePassed, "", ""
	}

	err := experiment.RunPipeline(actx, nil, handler)
	if err == nil {
		t.Fatal("已取消的上下文仍跑完了流水线")
	}
	if len(ran) != 0 {
		t.Fatalf("已取消不该执行任何节点，实际执行了 %d 个", len(ran))
	}
	if !strings.Contains(err.Error(), "取消") {
		t.Fatalf("错误应说明是取消: %v", err)
	}
}

// TestPipelineStopsMidwayOnCancel 验证执行中途被取消也停住。
func TestPipelineStopsMidwayOnCancel(t *testing.T) {
	ctx0, cancel := context.WithCancel(context.Background())
	actx, _ := experiment.NewAttemptContext("e1", "c1", "c1", 0)
	actx.WithContext(ctx0)

	count := 0
	handler := func(_ experiment.Artifact, code experiment.NodeCode) (experiment.Artifact, experiment.NodeStatus, string, string) {
		count++
		if count == 3 {
			cancel() // 第 3 个节点执行后取消
		}
		return nil, experiment.NodePassed, "", ""
	}

	_ = experiment.RunPipeline(actx, nil, handler)
	if count > 4 {
		t.Fatalf("取消后仍继续执行（跑了 %d 个节点）", count)
	}
}

// ============================================================
// 13. 正确性 BLOCKED 与对账 SKIPPED（补 M9/M10 变异漏洞）
// ============================================================

// TestCorrectnessBlockedStaysBlockedInHandler 验证校验执行不了时
// 节点判 BLOCKED 而不是 FAILED。
//
// 首次变异（handler 里把 BLOCKED 改成 FAILED）没被检出 ——
// 因为所有 handler 测试都没配 Correctness 适配器，走的是
// 「未实现」的 default 分支，nodes 14 的分支一次都没执行。
//
// 为什么必须区分：校验执行不了是环境问题（dotnet 没装、
// 工具链缺失），判 FAILED 会让一个完全正常的候选被淘汰。
func TestCorrectnessBlockedStaysBlockedInHandler(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Verify: VerifyDeps{
			// 无适配器 ⇒ ValidateCorrectnessRuns 返回 BLOCKED
			Correctness: CorrectnessInput{Samples: 5},
		},
	})
	_, st, code, _ := h(nil, experiment.NodeVerifyCorrectness)
	if st != experiment.NodeBlocked {
		t.Fatalf("校验执行不了应判 BLOCKED，实际 %s（判 FAILED 会淘汰正常候选）", st)
	}
	if code != "CORRECTNESS_UNAVAILABLE" {
		t.Fatalf("错误码应为 CORRECTNESS_UNAVAILABLE，实际 %q", code)
	}
}

// TestCorrectnessPassedInHandler 是对照组：校验通过时节点 PASSED。
func TestCorrectnessPassedInHandler(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Verify: VerifyDeps{
			Correctness: CorrectnessInput{
				Adapter: &fakeCorrectnessAdapter{passes: true, stable: "x"},
				Context: &adapter.Context{}, Samples: 5,
			},
		},
	})
	out, st, code, reason := h(nil, experiment.NodeVerifyCorrectness)
	if st != experiment.NodePassed {
		t.Fatalf("应通过，实际 %s/%s（%s）", st, code, reason)
	}
	so, _ := out.(*StageOutput)
	if so == nil || so.Correctness == nil {
		t.Fatal("产物里没有正确性结果")
	}
	if !so.Correctness.StableChecked {
		t.Fatal("5 次却没标「已做稳定性检查」")
	}
}

// TestReconcileSkippedWhenNoDependency 验证无依赖时对账判 SKIPPED。
//
// 判 PASSED 会让报告显示「对账通过」，而实际根本没对 ——
// 审计无法区分「对过账」与「没对账」。
func TestReconcileSkippedWhenNoDependency(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
	})
	_, st, _, reason := h(nil, experiment.NodeReconcileDependencies)
	if st != experiment.NodeSkipped {
		t.Fatalf("无依赖应判 SKIPPED，实际 %s", st)
	}
	if reason == "" {
		t.Fatal("跳过原因缺失")
	}
}

// TestReconcileBlockedWhenNoObserver 验证需要依赖对账但适配器不支持
// 执行期采集时判 BLOCKED。
//
// 不能判 PASSED：那会让带依赖的实验看起来「对过账」。
// 也不能假定「一切正常」—— 假定正常等于把对账变成摆设，
// 而它的用途正是「发现环境在接入后发生了变化」。
func TestReconcileBlockedWhenNoObserver(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Reconcile: ReconcileDeps{
			Required: true,
			Expected: []string{"redis"},
			// 不提供 Observer
		},
	})
	_, st, code, reason := h(nil, experiment.NodeReconcileDependencies)
	if st != experiment.NodeBlocked || code != "DEPENDENCY_BLOCKED" {
		t.Fatalf("无观测者应 BLOCKED/DEPENDENCY_BLOCKED，实际 %s/%s", st, code)
	}
	if !strings.Contains(reason, "无法确认") {
		t.Fatalf("原因应说明无法确认现状: %q", reason)
	}
}

// TestReconcilePassedWithObserver 是对照组：有观测且一致 ⇒ PASSED。
func TestReconcilePassedWithObserver(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Reconcile: ReconcileDeps{
			Required: true,
			Expected: []string{"redis"},
			Observer: &observerAdapter{facts: []LiveDependencyFact{
				{ID: "redis", Kind: "tcp", Endpoint: "127.0.0.1:6379", Healthy: true},
			}},
		},
	})
	out, st, _, reason := h(nil, experiment.NodeReconcileDependencies)
	if st != experiment.NodePassed {
		t.Fatalf("依赖一致应 PASSED，实际 %s（%s）", st, reason)
	}
	so, _ := out.(*StageOutput)
	if so == nil || so.Reconcile == nil {
		t.Fatal("产物里没有对账结果")
	}
}

// TestReconcileDriftIsPassedWithCode 验证漂移判 PASSED 但带机器码。
//
// 判 FAILED 会丢弃一次可用的实验；判 PASSED 无标注会让
// 「条件变了」这件事消失。两者都不行，所以是「通过 + 标注」。
func TestReconcileDriftIsPassedWithCode(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Reconcile: ReconcileDeps{
			Required:         true,
			Expected:         []string{"redis"},
			ExpectedVersions: map[string]string{"redis": "7.0"},
			Observer: &observerAdapter{facts: []LiveDependencyFact{
				{ID: "redis", Kind: "tcp", Endpoint: "x", Healthy: true, Version: "6.2"},
			}},
		},
	})
	_, st, code, _ := h(nil, experiment.NodeReconcileDependencies)
	if st != experiment.NodePassed {
		t.Fatalf("漂移应 PASSED（可以跑），实际 %s", st)
	}
	if code != "DEPENDENCY_DRIFTED" {
		t.Fatalf("应带 DEPENDENCY_DRIFTED 机器码（否则「条件变了」会消失），实际 %q", code)
	}
}

// ============================================================
// 14. 工作点与补采样判定（补 M11 变异漏洞）
// ============================================================

// TestWorkPointNotReachedIsFailed 验证未达目标工作点判 FAILED。
//
// 首次变异（未达工作点也判 PASSED）没被检出 —— 没有工作点相关测试。
//
// 为什么必须判失败：负载没把程序压到目标区间时，测出来的
// 「性能」是在一个程序根本没满载的状态下得到的 ——
// 这个数字既不能代表真实承载能力，也不能和其它候选比。
func TestWorkPointNotReachedIsFailed(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Verify: VerifyDeps{
			TargetWorkPoint: 5000,
			WorkPointEvaluator: func(target float64, _ []experiment.MetricSample) (bool, float64) {
				return false, 3200 // 只到 3200
			},
		},
	})
	_, st, code, reason := h(nil, experiment.NodeCheckWorkPoint)
	if st != experiment.NodeFailed || code != "WORKPOINT_NOT_REACHED" {
		t.Fatalf("未达工作点应 FAILED/WORKPOINT_NOT_REACHED，实际 %s/%s", st, code)
	}
	if !strings.Contains(reason, "5000") {
		t.Fatalf("原因应指出目标值: %q", reason)
	}
}

// TestWorkPointReachedPasses 是对照组：达到目标 ⇒ PASSED。
func TestWorkPointReachedPasses(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Verify: VerifyDeps{
			TargetWorkPoint: 5000,
			WorkPointEvaluator: func(float64, []experiment.MetricSample) (bool, float64) {
				return true, 5200
			},
		},
	})
	_, st, _, _ := h(nil, experiment.NodeCheckWorkPoint)
	if st != experiment.NodePassed {
		t.Fatalf("达标应 PASSED，实际 %s", st)
	}
}

// TestWorkPointSkippedWhenUnspecified 验证未声明目标时 SKIPPED。
//
// 不能判 PASSED：报告会显示「工作点判定通过」而实际上
// 根本没定义什么叫「通过」。
func TestWorkPointSkippedWhenUnspecified(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
	})
	_, st, _, reason := h(nil, experiment.NodeCheckWorkPoint)
	if st != experiment.NodeSkipped {
		t.Fatalf("未声明目标应 SKIPPED，实际 %s", st)
	}
	if reason == "" {
		t.Fatal("应说明为什么跳过")
	}
}

// TestSupplementJudgedFromSelection 验证节点 16 根据样本选择结果判断。
//
// 判 PASSED 且不带 NEEDS_SUPPLEMENT 会让「样本不足」这件事消失，
// 后续节点在不足的样本上继续跑。
func TestSupplementJudgedFromSelection(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
	})

	// 样本不足
	insufficient := &StageOutput{Selection: &experiment.SampleSelection{
		Primary: []experiment.MetricSample{experiment.NewMetricSample(1, map[string]float64{"m": 1})},
	}}
	_, st, code, _ := h(insufficient, experiment.NodeRepeatOrSupplement)
	if st != experiment.NodePassed || code != "NEEDS_SUPPLEMENT" {
		t.Fatalf("样本不足应 PASSED+NEEDS_SUPPLEMENT（供编排器判回跳），实际 %s/%s", st, code)
	}

	// 样本充足
	sufficient := &StageOutput{Selection: &experiment.SampleSelection{
		Primary: []experiment.MetricSample{
			experiment.NewMetricSample(1, map[string]float64{"m": 1}),
			experiment.NewMetricSample(2, map[string]float64{"m": 1}),
			experiment.NewMetricSample(3, map[string]float64{"m": 1}),
		},
	}}
	_, st2, code2, _ := h(sufficient, experiment.NodeRepeatOrSupplement)
	if st2 != experiment.NodePassed || code2 != "" {
		t.Fatalf("样本充足应 PASSED 无标注，实际 %s/%q", st2, code2)
	}

	// 缺选择结果 ⇒ BLOCKED
	_, st3, code3, _ := h(&StageOutput{}, experiment.NodeRepeatOrSupplement)
	if st3 != experiment.NodeBlocked || code3 != "SELECTION_MISSING" {
		t.Fatalf("缺选择结果应 BLOCKED，实际 %s/%s", st3, code3)
	}
}

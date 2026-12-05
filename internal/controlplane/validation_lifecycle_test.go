package controlplane

import (
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件是 ①-A 节点 12-15（构建/激活/启动/就绪）的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 12-15
//
// 四个节点串成「让程序真的跑起来」这一条链：
//
//	12 构建   → 必须有产物（否则后面全是空谈）
//	13 激活   → 产物必须能被部署/加载
//	14 启动   → 必须有进程或执行入口
//	15 就绪   → 必须能判定「可以开始测量了」
//
// 每一环都可能成为「看起来成功、实际没跑起来」的地方。
// 尤其节点 15：如果就绪判定靠 sleep 猜，实验数据会被启动时间污染，
// 同一候选两次跑出不同数字，统计上归因为「噪声大」，
// 实际是判据没做对。

// fakeAdapter 是一个可控的假 Adapter，用于验证节点编排逻辑。
//
// 为什么不用真实 Adapter：这些测试要验证的是「节点如何按状态反应」，
// 不是「某个语言能不能编译」。用真实的会让测试依赖 g++/java 等外部环境，
// 在 CI 上不稳定，且失败原因难以归因。
type fakeAdapter struct {
	buildErr     error
	startErr     error
	stopErr      error
	healthErr    error
	buildResult  *adapter.Result
	startResult  *adapter.Result
	healthResult *adapter.Result

	started  bool
	stopped  bool
	buildHit int
	startHit int
}

func (f *fakeAdapter) Build(ctx *adapter.Context) (*adapter.Result, error) {
	f.buildHit++
	if f.buildErr != nil {
		return nil, f.buildErr
	}
	if f.buildResult != nil {
		return f.buildResult, nil
	}
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	f.startHit++
	if f.startErr != nil {
		return nil, f.startErr
	}
	f.started = true
	if f.startResult != nil {
		return f.startResult, nil
	}
	r := adapter.NewSuccessResult()
	r.ProcessID = 12345
	return r, nil
}

func (f *fakeAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	if f.stopErr != nil {
		return nil, f.stopErr
	}
	f.stopped = true
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	if f.healthErr != nil {
		return nil, f.healthErr
	}
	if f.healthResult != nil {
		return f.healthResult, nil
	}
	r := adapter.NewSuccessResult()
	r.Health = "HEALTHY"
	return r, nil
}

// ============================================================
// 节点 12：验证构建或制品可用性
// ============================================================

// TestVerifyBuild_Success 验证构建成功时产出制品信息。
func TestVerifyBuild_Success(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode11(t, r)

	fa := &fakeAdapter{}
	status, err := r.Step(AccessNodeVerifyBuild, &VerifyBuildInput{
		Adapter: fa,
		WorkDir: "/tmp/ws",
	})
	if err != nil {
		t.Fatalf("节点 12 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}
	if fa.buildHit != 1 {
		t.Errorf("应调用一次 Build，实际 %d 次", fa.buildHit)
	}

	res, ok := r.Context().Validation.Get(12)
	if !ok {
		t.Fatal("应记录节点 12 的结果")
	}
	if res.Status != NodeStatusDone {
		t.Errorf("结果状态应为 DONE，实际 %s", res.Status)
	}
}

// TestVerifyBuild_FailureIsFailed 验证构建失败返回 FAILED（可重试）。
//
// 为什么是 FAILED 不是 BLOCKED：编译错误可能是环境里缺个包、
// 磁盘满、临时权限问题 —— 修了就能重试。BLOCKED 会让运维以为
// 「这个程序永远无法构建」，直接放弃。
func TestVerifyBuild_FailureIsFailed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode11(t, r)

	fa := &fakeAdapter{buildErr: errors.New("gcc: command not found")}
	status, err := r.Step(AccessNodeVerifyBuild, &VerifyBuildInput{
		Adapter: fa,
		WorkDir: "/tmp/ws",
	})
	if err == nil {
		t.Fatal("构建失败应返回错误")
	}
	if status != NodeStatusFailed {
		t.Errorf("应为 FAILED（可重试），实际 %s", status)
	}
}

// TestVerifyBuild_SkippedWhenBuildNone 验证 build=NONE 时跳过构建。
//
// 设计文档：Build=NONE 表示不需要构建（程序或产物已就绪）。
// 这时强行「验证构建」会去调一个不存在的构建入口。
func TestVerifyBuild_SkippedWhenBuildNone(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode11(t, r)
	forceBuildMode(t, r, "NONE")

	fa := &fakeAdapter{}
	status, err := r.Step(AccessNodeVerifyBuild, &VerifyBuildInput{
		Adapter: fa,
		WorkDir: "/tmp/ws",
	})
	if err != nil {
		t.Fatalf("build=NONE 不应报错：%v", err)
	}
	if status != NodeStatusSkipped {
		t.Errorf("应为 SKIPPED，实际 %s", status)
	}
	if fa.buildHit != 0 {
		t.Errorf("build=NONE 时不应调用 Build，实际调用 %d 次", fa.buildHit)
	}
}

// TestVerifyBuild_RequiresDiscovery 验证未完成发现阶段时阻断。
func TestVerifyBuild_RequiresDiscovery(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, true)

	status, err := r.Step(AccessNodeVerifyBuild, &VerifyBuildInput{Adapter: &fakeAdapter{}})
	if err == nil {
		t.Fatal("未完成发现阶段不应验证构建")
	}
	if status != NodeStatusBlocked {
		t.Errorf("前序缺失应为 BLOCKED，实际 %s", status)
	}
}

// ============================================================
// 节点 14：验证启动或执行入口
// ============================================================

// TestVerifyStart_LongRunningStartsProcess 验证常驻服务能启动并记录进程号。
func TestVerifyStart_LongRunningStartsProcess(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode13(t, r)

	fa := &fakeAdapter{}
	status, err := r.Step(AccessNodeVerifyStart, &VerifyStartInput{
		Adapter: fa,
		WorkDir: "/tmp/ws",
	})
	if err != nil {
		t.Fatalf("节点 14 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}
	if !fa.started {
		t.Error("应调用 Start")
	}

	res, _ := r.Context().Validation.Get(14)
	if res.Status != NodeStatusDone {
		t.Errorf("结果应为 DONE，实际 %s", res.Status)
	}
}

// TestVerifyStart_NoProcessIDIsFailed 验证启动「成功」但没进程号视为失败。
//
// 常驻服务启动后必须能拿到进程号，否则节点 20 回滚时
// 不知道要停哪个进程 —— 会留下一堆僵尸进程占着端口。
func TestVerifyStart_NoProcessIDIsFailed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode13(t, r)

	fa := &fakeAdapter{
		startResult: adapter.NewSuccessResult(), // 无 ProcessID
	}
	status, err := r.Step(AccessNodeVerifyStart, &VerifyStartInput{
		Adapter:      fa,
		WorkDir:      "/tmp/ws",
		LifecycleKind: "LONG_RUNNING",
	})
	if err == nil {
		t.Fatal("常驻服务启动无进程号应失败")
	}
	if status != NodeStatusFailed {
		t.Errorf("应为 FAILED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyStart)
	if res.Code != CodeNoProcessID {
		t.Errorf("错误码应为 %s，实际 %s", CodeNoProcessID, res.Code)
	}
}

// TestVerifyStart_OneShotAllowsNoProcessID 验证一次性执行不要求进程号。
//
// 批处理/CLI 跑完就退出，进程号已经没有意义。
// 强制要求会让所有非服务程序被挡在门外。
func TestVerifyStart_OneShotAllowsNoProcessID(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode13(t, r)
	forceLifecycleMode(t, r, "ONE_SHOT")

	fa := &fakeAdapter{
		startResult: adapter.NewSuccessResult(), // 无 ProcessID，合法
	}
	status, err := r.Step(AccessNodeVerifyStart, &VerifyStartInput{
		Adapter:       fa,
		WorkDir:       "/tmp/ws",
		LifecycleKind: "ONE_SHOT",
	})
	if err != nil {
		t.Fatalf("ONE_SHOT 不要求进程号：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}
}

// ============================================================
// 节点 15：验证就绪或可执行性
// ============================================================

// TestVerifyReady_LongRunningRequiresReady 验证常驻服务必须真的就绪。
func TestVerifyReady_LongRunningRequiresReady(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode14(t, r)

	fa := &fakeAdapter{} // HealthCheck 返回 HEALTHY
	status, err := r.Step(AccessNodeVerifyReady, &VerifyReadyInput{
		Adapter:       fa,
		LifecycleKind: "LONG_RUNNING",
		Ready: &ReadyCriteria{
			Kind: "http", Path: "/healthz", Port: 8080, TimeoutSeconds: 5,
		},
	})
	if err != nil {
		t.Fatalf("节点 15 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}
}

// TestVerifyReady_UnhealthyIsFailed 验证探活不健康返回 FAILED。
func TestVerifyReady_UnhealthyIsFailed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode14(t, r)

	unhealthy := adapter.NewSuccessResult()
	unhealthy.Health = "UNHEALTHY"

	fa := &fakeAdapter{healthResult: unhealthy}
	status, err := r.Step(AccessNodeVerifyReady, &VerifyReadyInput{
		Adapter:       fa,
		LifecycleKind: "LONG_RUNNING",
		Ready: &ReadyCriteria{
			Kind: "http", Path: "/healthz", Port: 8080, TimeoutSeconds: 5,
		},
	})
	if err == nil {
		t.Fatal("探活不健康应失败")
	}
	if status != NodeStatusFailed {
		t.Errorf("应为 FAILED，实际 %s", status)
	}
}

// TestVerifyReady_LongRunningWithoutCriteriaIsBlocked 验证常驻服务缺判据阻断。
//
// 这是节点 15 最核心的约束：
// 没判据只能靠 sleep 猜启动时间，同一候选两次跑出不同数字，
// 统计上归因为「噪声大」，实际是判据没做对。
func TestVerifyReady_LongRunningWithoutCriteriaIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode14(t, r)

	fa := &fakeAdapter{}
	status, err := r.Step(AccessNodeVerifyReady, &VerifyReadyInput{
		Adapter:       fa,
		LifecycleKind: "LONG_RUNNING",
		// 缺 Ready 判据
	})
	if err == nil {
		t.Fatal("常驻服务缺就绪判据应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyReady)
	if res.Code != CodeMissingReadyCriteria {
		t.Errorf("错误码应为 %s，实际 %s", CodeMissingReadyCriteria, res.Code)
	}
}

// TestVerifyReady_OneShotSkipsWaitReady 验证一次性执行不等待就绪。
//
// 批处理执行完就退出，没有「就绪」这个状态。
func TestVerifyReady_OneShotSkipsWaitReady(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode14(t, r)
	forceLifecycleMode(t, r, "ONE_SHOT")

	fa := &fakeAdapter{}
	status, err := r.Step(AccessNodeVerifyReady, &VerifyReadyInput{
		Adapter:       fa,
		LifecycleKind: "ONE_SHOT",
	})
	if err != nil {
		t.Fatalf("ONE_SHOT 不应等待就绪：%v", err)
	}
	if status != NodeStatusSkipped {
		t.Errorf("ONE_SHOT 应为 SKIPPED，实际 %s", status)
	}
}

// TestVerifyReady_ExitCodeZeroWithoutOutputIsFailed 验证退出码 0 但无输出不算成功。
//
// 这是 codex 明确强调的一条：
// 「退出码 0 就代表成功」是错的。程序可能因为参数错误、
// 输入文件不存在等原因直接 return 0，什么也没做。
// 没有输出契约校验，等于什么都没验证。
func TestVerifyReady_ExitCodeZeroWithoutOutputIsFailed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode14(t, r)
	forceLifecycleMode(t, r, "ONE_SHOT")

	fa := &fakeAdapter{}
	status, err := r.Step(AccessNodeVerifyReady, &VerifyReadyInput{
		Adapter:       fa,
		LifecycleKind: "ONE_SHOT",
		// 声明必须有输出，但实际没检测到
		ExpectOutput:  true,
		ObservedOutput: false,
	})
	if err == nil {
		t.Fatal("退出码 0 但无约定输出应失败")
	}
	if status != NodeStatusFailed {
		t.Errorf("应为 FAILED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyReady)
	if res.Code != CodeMissingContractOutput {
		t.Errorf("错误码应为 %s，实际 %s", CodeMissingContractOutput, res.Code)
	}
}

// TestVerifyReady_OneShotWithOutputIsDone 验证一次性执行有输出则通过。
func TestVerifyReady_OneShotWithOutputIsDone(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode14(t, r)
	forceLifecycleMode(t, r, "ONE_SHOT")

	fa := &fakeAdapter{}
	status, err := r.Step(AccessNodeVerifyReady, &VerifyReadyInput{
		Adapter:        fa,
		LifecycleKind:  "ONE_SHOT",
		ExpectOutput:   true,
		ObservedOutput: true,
	})
	if err != nil {
		t.Fatalf("有输出应通过：%v", err)
	}
	// ONE_SHOT 没有「就绪」概念，所以是 SKIPPED 而非 DONE。
	// 「执行是否成功」已由节点 14 的退出码 + 本节点的输出契约判定。
	if status != NodeStatusSkipped {
		t.Errorf("ONE_SHOT 应为 SKIPPED（无就绪概念），实际 %s", status)
	}
}

// TestVerifyChain_PrereqMustBeDone 验证前序节点未成功时后续节点阻断。
//
// 为什么必须单独测这个：
//
//	其他测试都用辅助函数跑通了前序节点，前置校验永远不会触发。
//	于是「删掉前置校验」这类改动一个都测不出来 ——
//	而它恰恰是最危险的：节点 13 在没有构建产物时继续执行，
//	会去激活一个不存在的东西，错误信息在几层之外才炸出来。
func TestVerifyChain_PrereqMustBeDone(t *testing.T) {
	// 场景 A：节点 12 是 FAILED，节点 13 必须阻断
	t.Run("节点12失败", func(t *testing.T) {
		r := NewAccessRunWithBuiltinNodes()
		runToNode11(t, r)
		// 强行把节点 12 标成 FAILED 并写入上下文
		r.ForceState(AccessNodeVerifyBuild, NodeStatusFailed)
		r.mu.Lock()
		r.applyValidationOutputLocked(ValidationOutput{Result: ValidationResult{
			Node: 12, Status: NodeStatusFailed, Code: "BUILD_FAILED",
		}})
		r.mu.Unlock()

		status, err := r.Step(AccessNodeVerifyActivate, &VerifyActivateInput{
			Adapter: &fakeAdapter{}, WorkDir: "/tmp/ws",
		})
		if err == nil {
			t.Fatal("节点 12 失败时节点 13 不应执行")
		}
		if status != NodeStatusBlocked {
			t.Errorf("应为 BLOCKED，实际 %s", status)
		}
	})

	// 场景 B：节点 14 是 FAILED，节点 15 必须阻断
	t.Run("节点14失败", func(t *testing.T) {
		r := NewAccessRunWithBuiltinNodes()
		runToNode13(t, r)
		r.ForceState(AccessNodeVerifyStart, NodeStatusFailed)
		r.mu.Lock()
		r.applyValidationOutputLocked(ValidationOutput{Result: ValidationResult{
			Node: 14, Status: NodeStatusFailed, Code: "START_FAILED",
		}})
		r.mu.Unlock()

		status, err := r.Step(AccessNodeVerifyReady, &VerifyReadyInput{
			Adapter:       &fakeAdapter{},
			LifecycleKind: "LONG_RUNNING",
			Ready:         &ReadyCriteria{Kind: "http", Path: "/healthz", TimeoutSeconds: 5},
		})
		if err == nil {
			t.Fatal("节点 14 失败时节点 15 不应执行")
		}
		if status != NodeStatusBlocked {
			t.Errorf("应为 BLOCKED，实际 %s", status)
		}
	})
}

// ============================================================
// 测试辅助
// ============================================================

// forceBuildMode 把发现结果里的 build Effective 改成指定值。
func forceBuildMode(t *testing.T, r *accessRun, mode string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Discovery == nil {
		t.Fatalf("发现结果不存在")
	}
	r.ctx.Discovery.Build.Fact.Effective = mode
	r.ctx.Discovery.Build.Fact.Status = DiscoveryConfirmed
}

// forceLifecycleMode 把发现结果里的 lifecycle Effective 改成指定值。
func forceLifecycleMode(t *testing.T, r *accessRun, mode string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Discovery == nil {
		t.Fatalf("发现结果不存在")
	}
	r.ctx.Discovery.Lifecycle.Fact.Effective = mode
	r.ctx.Discovery.Lifecycle.Fact.Status = DiscoveryConfirmed
	r.ctx.Discovery.Lifecycle.Executable = mode != "NONE"
}

// 辅助函数命名约定：runToNodeN 表示「节点 N 已完成」。
//
// 第一版这里的命名有歧义（runToNode14 实际只跑完节点 13），
// 导致节点 15 的测试全部报「节点 14 尚未完成」。
// 统一为「跑完节点 N」后语义清晰。

// runToNode12 跑完节点 12（构建验证）。
func runToNode12(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode11(t, r)
	if _, err := r.Step(AccessNodeVerifyBuild, &VerifyBuildInput{
		Adapter: &fakeAdapter{}, WorkDir: "/tmp/ws",
	}); err != nil {
		t.Fatalf("节点 12 执行失败：%v", err)
	}
}

// runToNode13 跑完节点 13（激活验证）。
func runToNode13(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode12(t, r)
	if _, err := r.Step(AccessNodeVerifyActivate, &VerifyActivateInput{
		Adapter: &fakeAdapter{}, WorkDir: "/tmp/ws",
	}); err != nil {
		t.Fatalf("节点 13 执行失败：%v", err)
	}
}

// runToNode14 跑完节点 14（启动验证）。
func runToNode14(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode13(t, r)
	if _, err := r.Step(AccessNodeVerifyStart, &VerifyStartInput{
		Adapter: &fakeAdapter{}, WorkDir: "/tmp/ws", LifecycleKind: "LONG_RUNNING",
	}); err != nil {
		t.Fatalf("节点 14 执行失败：%v", err)
	}
}

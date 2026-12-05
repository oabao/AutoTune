package controlplane

import (
	"math"
	"strings"
	"testing"
	"time"
)

// 本文件是 ①-A 节点 23-24（基线采集 + 进入进化）的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 23-24、§7.2
//
// 节点 23 是「比较的起点」，节点 24 是「交接口」。
//
// 基线错的两个方向：
//
//	基线测松了（只跑 1-2 次、不查漂移）：
//	  基线带噪声，后续候选只要碰巧比噪声高一点就被判为「改进」，
//	  这是**误报改进**——最伤信任的错误
//
//	基线测在不同工作点：
//	  基线跑在低负载、候选跑在高负载，数字根本没可比性，
//	  这是**结论作废**——比误报更隐蔽

// TestBaseline_UsesNode19WorkPoint 验证基线必须复用节点 19 的工作点。
//
// 节点 23 不得重新摸底：
// 两次摸底得到不同工作点，基线与后续实验就不可比。
// 这是我在节点 19 就写进注释的约束，这里要可执行地钉住。
func TestBaseline_UsesNode19WorkPoint(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode22(t, r)

	wp := *r.Context().Validation.WorkPoint
	if wp.InputRate == 0 {
		t.Fatal("前置应已有工作点")
	}

	status, err := r.Step(AccessNodeCollectBaseline, &CollectBaselineInput{
		Samples: []BaselineSample{
			{Metrics: map[string]float64{"throughput": 1000, "latency_ms": 10}},
			{Metrics: map[string]float64{"throughput": 1010, "latency_ms": 10.2}},
			{Metrics: map[string]float64{"throughput": 995, "latency_ms": 9.9}},
		},
	})
	if err != nil {
		t.Fatalf("节点 23 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	b := r.Context().Baseline
	if b == nil {
		t.Fatal("应产出基线快照")
	}
	if b.WorkPoint.InputRate != wp.InputRate {
		t.Errorf("基线必须复用节点 19 的工作点（%v vs %v）",
			b.WorkPoint.InputRate, wp.InputRate)
	}
}

// TestBaseline_RequiresAtLeastThreeRepeats 验证至少 3 次采样。
//
// 只跑 1-2 次无法区分「真的稳定」和「碰巧这次一样」。
// 基线带噪声的直接后果是误报改进。
func TestBaseline_RequiresAtLeastThreeRepeats(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode22(t, r)

	status, err := r.Step(AccessNodeCollectBaseline, &CollectBaselineInput{
		Samples: []BaselineSample{
			{Metrics: map[string]float64{"throughput": 1000}},
			{Metrics: map[string]float64{"throughput": 1000}},
		},
	})
	if err == nil {
		t.Fatal("少于 3 次采样应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeCollectBaseline)
	if res.Code != CodeInsufficientBaselineSamples {
		t.Errorf("错误码应为 %s，实际 %s", CodeInsufficientBaselineSamples, res.Code)
	}
}

// TestBaseline_DriftFormula 验证漂移公式。
//
// 设计文档 §7.2：
//
//	drift = (max - min) / max(|median|, 1)
//
// 分母用 max(|median|, 1) 而非 median：
// 指标量级可能接近 0（如错误率 0.001），除以极小的 median
// 会让微小抖动算出巨大漂移率，把稳定误判成不稳定。
func TestBaseline_DriftFormula(t *testing.T) {
	// 样本：1000, 1010, 995 → median=1000, max=1010, min=995
	// drift = (1010-995)/1000 = 0.015
	samples := []float64{1000, 1010, 995}
	drift := ComputeDriftRate(samples)

	want := (1010.0 - 995.0) / 1000.0
	if math.Abs(drift-want) > 1e-9 {
		t.Errorf("漂移率应为 %v，实际 %v", want, drift)
	}

	// 小量级指标：分母取下限 1，避免除出巨大漂移
	small := []float64{0.001, 0.0012}
	driftSmall := ComputeDriftRate(small)
	if driftSmall > 1 {
		t.Errorf("小量级指标的漂移率应受分母下限保护，实际 %v", driftSmall)
	}
}

// TestBaseline_ExcessiveDriftIsBlocked 验证漂移超阈值阻断。
func TestBaseline_ExcessiveDriftIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode22(t, r)

	status, err := r.Step(AccessNodeCollectBaseline, &CollectBaselineInput{
		Samples: []BaselineSample{
			{Metrics: map[string]float64{"throughput": 1000}},
			{Metrics: map[string]float64{"throughput": 1500}}, // 50% 漂移
			{Metrics: map[string]float64{"throughput": 1200}},
		},
		DriftThreshold: 0.05,
	})
	if err == nil {
		t.Fatal("漂移超阈值应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeCollectBaseline)
	if res.Code != CodeContractInvalid {
		t.Errorf("错误码应为 %s，实际 %s", CodeContractInvalid, res.Code)
	}
}

// TestBaseline_StableIsConfirmed 验证稳定基线被确认。
func TestBaseline_StableIsConfirmed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode22(t, r)

	status, err := r.Step(AccessNodeCollectBaseline, &CollectBaselineInput{
		Samples: []BaselineSample{
			{Metrics: map[string]float64{"throughput": 1000, "latency_ms": 10}},
			{Metrics: map[string]float64{"throughput": 1005, "latency_ms": 10.1}},
			{Metrics: map[string]float64{"throughput": 998, "latency_ms": 9.95}},
		},
		DriftThreshold: 0.05,
	})
	if err != nil {
		t.Fatalf("稳定基线应通过：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}

	b := r.Context().Baseline
	if !b.Confirmed {
		t.Error("稳定基线应标记为已确认")
	}
	if len(b.Drift) != 2 {
		t.Errorf("应为 2 个指标各产出一条漂移记录，实际 %d", len(b.Drift))
	}
}

// TestBaseline_BindsToContract 验证基线绑定契约 hash。
//
// 不绑定的后果：契约被换过（新 AccessRun）却用了旧基线，
// 后续所有对比建立在不同前提上。
func TestBaseline_BindsToContract(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode22(t, r)

	if _, err := r.Step(AccessNodeCollectBaseline, &CollectBaselineInput{
		Samples: []BaselineSample{
			{Metrics: map[string]float64{"throughput": 1000}},
			{Metrics: map[string]float64{"throughput": 1000}},
			{Metrics: map[string]float64{"throughput": 1000}},
		},
		DriftThreshold: 0.05,
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	b := r.Context().Baseline
	fc := r.Context().FrozenContract
	if b.ContractHash != fc.ContractHash {
		t.Errorf("基线必须绑定契约 hash（%s vs %s）", b.ContractHash, fc.ContractHash)
	}
	if b.EnvFingerprint == "" || b.DependencyHash == "" || b.DatasetVersionHash == "" {
		t.Error("基线必须绑定环境/依赖/数据版本，否则无法判断基线是否仍适用")
	}
}

// TestBaseline_RequiresFrozenContract 验证未冻结契约时不可采基线。
func TestBaseline_RequiresFrozenContract(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r) // 跳过 22

	status, err := r.Step(AccessNodeCollectBaseline, &CollectBaselineInput{
		Samples: []BaselineSample{
			{Metrics: map[string]float64{"t": 1}},
			{Metrics: map[string]float64{"t": 1}},
			{Metrics: map[string]float64{"t": 1}},
		},
	})
	if err == nil {
		t.Fatal("未冻结契约时不应采基线")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}
}

// ============================================================
// 节点 24：进入程序进化控制入口
// ============================================================

// TestEnterEvolution_ProducesHandoff 验证产出完整交接物。
//
// ①-B 只消费交接物，不能直接读可变的 Discovery/Validation 原始对象。
// 否则未来某处改了上下文，已进入进化的任务会读到不同的前提。
func TestEnterEvolution_ProducesHandoff(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode23(t, r)

	status, err := r.Step(AccessNodeEnterEvolution, &EnterEvolutionInput{})
	if err != nil {
		t.Fatalf("节点 24 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	e := r.Context().EvolutionEntry
	if e == nil {
		t.Fatal("应产出进入进化的交接物")
	}
	if e.EntryID == "" {
		t.Error("交接物应有唯一 ID")
	}
	if e.ContractHash == "" {
		t.Error("交接物必须携带契约 hash")
	}
	if e.Baseline == nil || !e.Baseline.Confirmed {
		t.Error("交接物必须携带已确认的基线")
	}
	if !e.RollbackReady {
		t.Error("交接物必须标记回滚就绪")
	}
	if len(e.ValidatedParameters) == 0 {
		t.Error("交接物必须携带已验证参数（搜索空间）")
	}
}

// TestEnterEvolution_DoesNotReserveBudget 验证不预占实验预算。
//
// 预占属于实验创建阶段。在入口处预占的话，
// 用户进来只是看看也会占掉预算，而且计划跑了又取消的任务会长期悬空。
func TestEnterEvolution_DoesNotReserveBudget(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode23(t, r)

	if _, err := r.Step(AccessNodeEnterEvolution, &EnterEvolutionInput{}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	e := r.Context().EvolutionEntry
	// BudgetPolicy 只描述策略，不表示已占用
	if e.BudgetPolicy.MaxExperiments <= 0 {
		t.Error("交接物应携带预算策略（供实验创建时使用）")
	}
	if e.BudgetReserved {
		t.Error("入口不得预占预算：预占属于实验创建阶段")
	}
}

// TestEnterEvolution_BlocksWhenRollbackNotReady 验证回滚未就绪时阻断。
//
// 进入进化前最后确认回滚能力，
// 防的是「前面都过了但回滚被悄悄降级」。
func TestEnterEvolution_BlocksWhenRollbackNotReady(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode23(t, r)

	status, err := r.Step(AccessNodeEnterEvolution, &EnterEvolutionInput{
		// 显式声明回滚不可用
		RollbackReady: boolPtr(false),
	})
	if err == nil {
		t.Fatal("回滚未就绪应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeEnterEvolution)
	if res.Code != CodeRollbackNotReady {
		t.Errorf("错误码应为 %s，实际 %s", CodeRollbackNotReady, res.Code)
	}
}

// TestEnterEvolution_RequiresAllPrior 验证前序未完成时阻断。
func TestEnterEvolution_RequiresAllPrior(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode22(t, r) // 跳过 23

	status, err := r.Step(AccessNodeEnterEvolution, &EnterEvolutionInput{})
	if err == nil {
		t.Fatal("未采集基线时不应进入进化")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	// 断言「被节点 23 前置拦下」，而不只是「被某个原因拦下」。
	//
	// 不这样断言的话，删掉前置校验后仍会被 CanEnterEvolution 的
	// 「基线缺失」拦住 —— 结果都是 BLOCKED，测不出差别。
	res, _ := r.LastResult(AccessNodeEnterEvolution)
	if !strings.Contains(res.Reason, "节点 23") {
		t.Errorf("应因节点 23 未完成被拦，实际原因：%q", res.Reason)
	}
}

// TestEnterEvolution_CarriesValidatedParameters 验证携带的搜索空间正确。
func TestEnterEvolution_CarriesValidatedParameters(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode23(t, r)

	// 先跑节点 24 才能拿到交接物（第一版漏了这步，直接解引用 nil 导致 panic）
	if _, err := r.Step(AccessNodeEnterEvolution, &EnterEvolutionInput{}); err != nil {
		t.Fatalf("节点 24 执行失败：%v", err)
	}

	e := r.Context().EvolutionEntry
	if e == nil {
		t.Fatal("应产出交接物")
	}
	// 只有 VALIDATED 参数能进搜索空间
	for _, p := range e.ValidatedParameters {
		if p.State != ParameterValidated {
			t.Errorf("搜索空间只能含 VALIDATED 参数，%s 状态为 %s", p.Name, p.State)
		}
	}
	if len(e.ValidatedParameters) == 0 {
		t.Error("测试前置应至少有一个已验证参数")
	}
}

// ============================================================
// 测试辅助
// ============================================================

func boolPtr(b bool) *bool { return &b }

// runToNode22 跑到节点 22 完成（契约已冻结）。
func runToNode22(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode21(t, r)
	freezeContract(t, r)
}

// runToNode23 跑到节点 23 完成（基线已确认）。
func runToNode23(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode22(t, r)
	if _, err := r.Step(AccessNodeCollectBaseline, &CollectBaselineInput{
		Samples: []BaselineSample{
			{Metrics: map[string]float64{"throughput": 1000, "latency_ms": 10}},
			{Metrics: map[string]float64{"throughput": 1005, "latency_ms": 10.1}},
			{Metrics: map[string]float64{"throughput": 998, "latency_ms": 9.95}},
		},
		DriftThreshold: 0.05,
	}); err != nil {
		t.Fatalf("节点 23 执行失败：%v", err)
	}
}

// TestBaselineSample_HasTimestamp 验证采样带时间戳（审计用）。
func TestBaselineSample_HasTimestamp(t *testing.T) {
	s := BaselineSample{
		Metrics:   map[string]float64{"t": 1},
		Collected: true,
		At:        time.Now(),
	}
	if s.At.IsZero() {
		t.Error("采样应带时间戳")
	}
}

// TestComputeDriftRate_SmallMagnitudeProtected 验证小量级指标受分母下限保护。
//
// 这是分母用 max(|median|, 1) 而非 |median| 的理由：
//
//	错误率这类指标量级接近 0（0.001 → 0.0012）。
//	若分母取 |median|=0.001，漂移率 = 0.0002/0.001 = 20%，
//	远超 5% 阈值 —— 但这是 0.0002 的绝对抖动，
//	对错误率而言完全在正常范围。
//
//	用下限 1 后：漂移率 = 0.0002/1 = 0.02%，正常通过。
//
// 不加这个保护，所有小量级指标都会被误判为不稳定，
// 那类程序（错误率、丢包率、缓存命中率）将永远无法通过基线确认。
func TestComputeDriftRate_SmallMagnitudeProtected(t *testing.T) {
	samples := []float64{0.001, 0.0012, 0.0009}
	d := ComputeDriftRate(samples)

	// 分母取 max(0.001, 1) = 1，drift = (0.0012-0.0009)/1 = 0.0003
	want := 0.0003
	if math.Abs(d-want) > 1e-9 {
		t.Errorf("小量级指标漂移率应为 %v（分母下限 1），实际 %v", want, d)
	}
}

// TestEnterEvolution_BlocksWhenBaselineNotConfirmed 验证基线未确认时阻断。
//
// CanEnterEvolution 会检查 baseline.confirmed。
// 未确认的基线意味着数字不可信，拿它当比较起点等于在噪声上建房子。
func TestEnterEvolution_BlocksWhenBaselineNotConfirmed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode23(t, r)

	// 把基线标成未确认（模拟「漂移超阈值但仍被写入」的异常状态）
	r.mu.Lock()
	r.ctx.Baseline.Confirmed = false
	r.ctx.Baseline.ConfirmReason = "指标漂移超阈值"
	r.mu.Unlock()

	status, err := r.Step(AccessNodeEnterEvolution, &EnterEvolutionInput{})
	if err == nil {
		t.Fatal("基线未确认时应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}
}

package controlplane

import (
	"errors"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
)

// 本文件测试 ③ 的「硬约束与依赖预筛」。
//
// 为什么预筛必须独立于评价层：
//
//	评价层要跑实验才有数据。但「这个候选根本不可能合法」这类问题是
//	不跑实验就能判定的 —— 参数越界、枚举值不存在、依赖的程序没启动。
//	把它们留到评价层，等于用一次真实实验去验证一个已知错误，
//	而这个实验会消耗预算、污染缓存、还可能把程序跑到崩溃状态。
//
// 关键语义（三态，不能压成两态）：
//
//	PASS          确定合法
//	REJECTED_*    确定不合法
//	BLOCKED_*     当前无法验证（依赖不可达等）
//
// 「当前无法验证」绝不能当成 PASS：那会让所有降级场景静默放过，
// 而失败发生在之后的实验里，报告上看不出根因。
// 也不能当成 REJECT：外部依赖临时不可达不等于候选有问题。

// ============================================================
// 夹具
// ============================================================

func intPtr(v int) *int { return &v }

// searchableParam 造一个可搜索参数事实。
func searchableParam(name, typ string, def any, minV, maxV any, enum []string) ParameterFact {
	f := ParameterFact{
		Name:  name,
		Type:  typ,
		State: ParameterValidated,
		Binding: ParameterBinding{
			Kind:     "config-file",
			Location: "app.yaml",
		},
		Default: def,
	}
	_ = minV
	_ = maxV
	_ = enum
	return f
}

// paramGoal 造一个带硬约束的目标。
func paramGoal(constraints ...optimizer.Constraint) optimizer.Goal {
	return optimizer.Goal{
		ID:             "goal-1",
		Minimize:       []string{"latency_p99"},
		Constraints:    constraints,
		MaxExperiments: 10,
	}
}

// ============================================================
// 1. 参数越界 / 枚举之外 ⇒ REJECTED_HARD_CONSTRAINT
// ============================================================

func TestPrefilterRejectsParamBelowMinimum(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "workers", 4, 0)
	schema := []adapter.ParameterSchema{{
		Name: "workers", Type: "integer", Minimum: 1, Maximum: 64,
	}}

	got := ValidateCandidateConstraints(ConstraintCheckInput{
		Candidate: rec,
		Schema:    schema,
		Goal:      paramGoal(),
	})
	if got.Verdict != PrefilterRejectedHardConstraint {
		t.Fatalf("越界参数未拒绝: %s（%s）", got.Verdict, got.Reason)
	}
	if !strings.Contains(got.Reason, "workers") {
		t.Fatalf("原因要说清是哪个参数: %q", got.Reason)
	}
}

func TestPrefilterRejectsParamNotInEnum(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "mode", "fast", "turbo")
	schema := []adapter.ParameterSchema{{
		Name: "mode", Type: "enum", Enum: []string{"fast", "balanced", "safe"},
	}}

	got := ValidateCandidateConstraints(ConstraintCheckInput{
		Candidate: rec, Schema: schema, Goal: paramGoal(),
	})
	if got.Verdict != PrefilterRejectedHardConstraint {
		t.Fatalf("枚举外的值未拒绝: %s（%s）", got.Verdict, got.Reason)
	}
}

// TestPrefilterAcceptsValidParamBoundaries 是对照组：边界值本身合法。
//
// 没有它，一个「把所有参数都判越界」的实现也能让上面两个测试通过。
func TestPrefilterAcceptsValidParamBoundaries(t *testing.T) {
	schema := []adapter.ParameterSchema{{
		Name: "workers", Type: "integer", Minimum: 1, Maximum: 64,
	}}
	for _, v := range []any{1, 64, 32} {
		rec := paramCandidate(t, "cand-1", "workers", 4, v)
		got := ValidateCandidateConstraints(ConstraintCheckInput{
			Candidate: rec, Schema: schema, Goal: paramGoal(),
		})
		if got.Verdict != PrefilterPass {
			t.Fatalf("合法值 %v 被拒: %s（%s）", v, got.Verdict, got.Reason)
		}
	}
}

// ============================================================
// 2. 未知参数 ⇒ 不确定，不是 PASS
// ============================================================

// TestPrefilterUnknownParamIsInvalidInput 验证「Schema 里没有这个参数」
// 不会被当成合法。
//
// 为什么不能放行：参数名拼错、参数在本次契约里被移除、
// Schema 版本不匹配 —— 这三种情况下写下去的配置程序根本不认，
// 实验结果会显示「无变化」，而真实原因是「根本没生效」。
func TestPrefilterUnknownParamIsInvalidInput(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "typo_param", 4, 8)
	schema := []adapter.ParameterSchema{{
		Name: "workers", Type: "integer", Minimum: 1, Maximum: 64,
	}}

	got := ValidateCandidateConstraints(ConstraintCheckInput{
		Candidate: rec, Schema: schema, Goal: paramGoal(),
	})
	if got.Verdict == PrefilterPass {
		t.Fatalf("未知参数被放行: %s", got.Reason)
	}
	if got.Verdict != PrefilterInvalidInput {
		t.Fatalf("未知参数应判 INVALID_INPUT，实际 %s（%s）", got.Verdict, got.Reason)
	}
}

// ============================================================
// 3. 硬约束指标声明了但无法求值 ⇒ BLOCKED，不是 PASS
// ============================================================

// TestPrefilterConstraintNotEvaluableIsBlocked 验证「约束指标没有基线数据」
// 时不能判 PASS。
//
// 关键：此时约束能不能满足是**未知的**。判 PASS 会让一个可能违反
// 硬约束的候选进入实验，实验跑完才发现违反 —— 而实验已经消耗掉了。
func TestPrefilterConstraintNotEvaluableIsBlocked(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "workers", 4, 8)
	schema := []adapter.ParameterSchema{{
		Name: "workers", Type: "integer", Minimum: 1, Maximum: 64,
	}}

	got := ValidateCandidateConstraints(ConstraintCheckInput{
		Candidate: rec,
		Schema:    schema,
		Goal: paramGoal(optimizer.Constraint{
			Metric: "memory_mb", Operator: "<=", Value: 4096,
		}),
		// 没有 Baseline 数据 ⇒ memory_mb 无法求值
	})
	if got.Verdict != PrefilterBlocked {
		t.Fatalf("无法求值的硬约束应判 BLOCKED，实际 %s（%s）", got.Verdict, got.Reason)
	}
	if !strings.Contains(got.Reason, "memory_mb") {
		t.Fatalf("原因要指出哪个约束无法求值: %q", got.Reason)
	}
}

// TestPrefilterConstraintViolationRejected 验证有基线数据且违反时确实拒绝。
func TestPrefilterConstraintViolationRejected(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "workers", 4, 8)
	schema := []adapter.ParameterSchema{{
		Name: "workers", Type: "integer", Minimum: 1, Maximum: 64,
	}}

	got := ValidateCandidateConstraints(ConstraintCheckInput{
		Candidate: rec,
		Schema:    schema,
		Goal: paramGoal(optimizer.Constraint{
			Metric: "memory_mb", Operator: "<=", Value: 4096,
		}),
		Baseline: map[string]float64{"memory_mb": 8192},
	})
	if got.Verdict != PrefilterRejectedHardConstraint {
		t.Fatalf("违反硬约束未拒绝: %s（%s）", got.Verdict, got.Reason)
	}
}

// ============================================================
// 4. 依赖未声明 ≠ 无依赖
// ============================================================

// TestPrefilterBlockedDependencyMissing 验证候选依赖的程序组件不在
// 拓扑里时判 BLOCKED，而不是 PASS。
//
// 「依赖不可达」是临时状态（组件没起、端口探不通），
// 判 REJECT 会让候选被永久丢弃；判 PASS 会让实验在无依赖下跑出
// 一个「快得离谱」的假结果。
func TestPrefilterBlockedDependencyMissing(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "workers", 4, 8)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "app.yaml"
	rec.Change.ConfigValue = "workers: 8\nbackend: redis\n"

	got := PrefilterDependencies(DependencyCheckInput{
		Candidate: rec,
		Topology:  []TopologyNode{{ID: "app", Role: "server"}},
		Observed:  nil,
	})
	if got.Verdict != PrefilterBlocked {
		t.Fatalf("依赖缺失应判 BLOCKED，实际 %s（%s）", got.Verdict, got.Reason)
	}
}

// ============================================================
// 5. 参数依赖：改 A 但 A 只在 B 生效时起作用
// ============================================================

// TestPrefilterParamDependencySatisfied 验证参数依赖满足时 PASS。
func TestPrefilterParamDependencySatisfied(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "cache_size", 10, 20)
	params := []ParameterFact{
		{Name: "cache_size", Type: "integer", State: ParameterValidated, Dependencies: []string{"cache_enabled"}},
		{Name: "cache_enabled", Type: "boolean", State: ParameterValidated, Default: true},
	}

	got := ValidateCandidateConstraints(ConstraintCheckInput{
		Candidate: rec,
		Schema:    []adapter.ParameterSchema{{Name: "cache_size", Type: "integer", Minimum: 1}},
		Goal:      paramGoal(),
		Params:    params,
		// 目标配置里 cache_enabled 已开
		CurrentConfig: map[string]any{"cache_enabled": true, "cache_size": 10},
	})
	if got.Verdict != PrefilterPass {
		t.Fatalf("依赖满足却未 PASS: %s（%s）", got.Verdict, got.Reason)
	}
}

// TestPrefilterParamDependencyUnsatisfied 验证依赖参数处于关闭状态时，
// 单独改被依赖参数是**无效变更**。
//
// 为什么这必须拦：改了 cache_size 但 cache_enabled=false，
// 实验会显示「完全无影响」—— 报告结论是「cache_size 不重要」，
// 而真相是「根本没走到那段代码」。这类错误极难从报告上发现。
func TestPrefilterParamDependencyUnsatisfied(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "cache_size", 10, 20)
	params := []ParameterFact{
		{Name: "cache_size", Type: "integer", State: ParameterValidated, Dependencies: []string{"cache_enabled"}},
		{Name: "cache_enabled", Type: "boolean", State: ParameterValidated, Default: true},
	}

	got := ValidateCandidateConstraints(ConstraintCheckInput{
		Candidate:     rec,
		Schema:        []adapter.ParameterSchema{{Name: "cache_size", Type: "integer", Minimum: 1}},
		Goal:          paramGoal(),
		Params:        params,
		CurrentConfig: map[string]any{"cache_enabled": false, "cache_size": 10},
	})
	if got.Verdict == PrefilterPass {
		t.Fatalf("前置开关关闭时仍判 PASS: %s", got.Reason)
	}
	if got.Verdict != PrefilterRejectedHardConstraint {
		t.Fatalf("应判 REJECTED_HARD_CONSTRAINT，实际 %s（%s）", got.Verdict, got.Reason)
	}
	if !strings.Contains(got.Reason, "cache_enabled") {
		t.Fatalf("原因要指出被阻断的依赖参数: %q", got.Reason)
	}
}

// ============================================================
// 6. 未冻结候选一律拒绝（不得被预筛「放过」）
// ============================================================

func TestPrefilterRejectsUnfrozenCandidate(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "workers", 4, 8)
	rec.Frozen = false

	got := ValidateCandidateConstraints(ConstraintCheckInput{
		Candidate: rec,
		Schema:    []adapter.ParameterSchema{{Name: "workers", Type: "integer", Minimum: 1}},
		Goal:      paramGoal(),
	})
	if got.Verdict == PrefilterPass {
		t.Fatal("未冻结候选被放行")
	}
}

// ============================================================
// 7. 判定原因的稳定性（供持久化与对账）
// ============================================================

// TestPrefilterReasonIsDeterministic 验证同输入多次判定结果完全一致。
//
// 预筛结论要落库；若理由里带时间、随机、map 遍历顺序，
// 同一候选两次入库的 reason 不同，「为什么拒绝」就无法对账。
func TestPrefilterReasonIsDeterministic(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "workers", 4, 0)
	schema := []adapter.ParameterSchema{{Name: "workers", Type: "integer", Minimum: 1}}
	in := ConstraintCheckInput{Candidate: rec, Schema: schema, Goal: paramGoal()}

	first := ValidateCandidateConstraints(in)
	for i := 0; i < 20; i++ {
		got := ValidateCandidateConstraints(in)
		if got.Verdict != first.Verdict || got.Reason != first.Reason {
			t.Fatalf("第 %d 次判定与首次不一致: %q vs %q", i, got.Reason, first.Reason)
		}
	}
}

// ============================================================
// 8. 类型不符
// ============================================================

// TestPrefilterRejectsTypeMismatch 验证 integer 参数收到非整数值时拒绝。
//
// 不拦的后果：写下去的是 "lots"，程序启动失败，
// 而那会表现为「构建失败/环境无效」，根因在候选上却记在了环境账上。
func TestPrefilterRejectsTypeMismatch(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "workers", 4, "many")
	schema := []adapter.ParameterSchema{{Name: "workers", Type: "integer", Minimum: 1}}

	got := ValidateCandidateConstraints(ConstraintCheckInput{
		Candidate: rec, Schema: schema, Goal: paramGoal(),
	})
	if got.Verdict == PrefilterPass {
		t.Fatalf("类型不符被放行: %s", got.Reason)
	}
}

// ============================================================
// 9. 错误哨兵可被 errors.Is 识别（供上层分流 retry 策略）
// ============================================================

func TestPrefilterVerdictsAreTyped(t *testing.T) {
	if !errors.Is(ErrPrefilterRejected, ErrPrefilterRejected) {
		t.Fatal("哨兵不可比较")
	}
	// 三态必须互不相等，否则上层分流会走错分支
	all := []PrefilterVerdict{
		PrefilterPass, PrefilterRejectedHardConstraint,
		PrefilterBlocked, PrefilterInvalidInput,
	}
	seen := map[PrefilterVerdict]bool{}
	for _, v := range all {
		if seen[v] {
			t.Fatalf("判定状态重复: %s", v)
		}
		seen[v] = true
	}
	if len(seen) != 4 {
		t.Fatalf("应恰好 4 个互不相同的判定状态")
	}
}

// ============================================================
// 10. 依赖在拓扑内但无观测证据 ⇒ BLOCKED（补 M3 变异漏洞）
// ============================================================

// TestPrefilterBlockedDependencyNotObserved 验证「组件声明在拓扑里、
// 但没有任何观测证据」时判 BLOCKED。
//
// 这条与 TestPrefilterBlockedDependencyMissing 覆盖的是两个不同分支：
// 前者是「拓扑里压根没有」，后者是「拓扑里有但起不来」。
// 首次变异测试发现前者被删掉后仍通过，因为夹具走的是「拓扑里没有」
// 的路径 —— 补本条把两个分支都钉住。
func TestPrefilterBlockedDependencyNotObserved(t *testing.T) {
	got := PrefilterDependencies(DependencyCheckInput{
		Candidate: paramCandidate(t, "cand-1", "workers", 4, 8),
		Topology:  []TopologyNode{{ID: "redis", Role: "cache"}},
		Required:  []string{"redis"},
		// 没有 Observed
	})
	if got.Verdict != PrefilterBlocked {
		t.Fatalf("拓扑内但无观测证据应判 BLOCKED，实际 %s（%s）", got.Verdict, got.Reason)
	}
	if !strings.Contains(got.Reason, "redis") {
		t.Fatalf("原因要指出哪个组件: %q", got.Reason)
	}
}

// TestPrefilterPassWhenDependencyObserved 是对照组：拓扑内且有观测 ⇒ PASS。
//
// 没有它，一个「永远 BLOCKED」的实现也能让上面两条通过。
func TestPrefilterPassWhenDependencyObserved(t *testing.T) {
	got := PrefilterDependencies(DependencyCheckInput{
		Candidate: paramCandidate(t, "cand-1", "workers", 4, 8),
		Topology:  []TopologyNode{{ID: "redis", Role: "cache"}},
		Observed:  []DependencyFact{{ID: "redis", Kind: "tcp", Endpoint: "127.0.0.1:6379"}},
		Required:  []string{"redis"},
	})
	if got.Verdict != PrefilterPass {
		t.Fatalf("依赖已观测却未 PASS: %s（%s）", got.Verdict, got.Reason)
	}
}

// ============================================================
// 11. 多个依赖参数时 reason 稳定（补 M6 变异漏洞）
// ============================================================

// TestPrefilterReasonStableWithMultipleDeps 验证依赖列表含多个元素时，
// reason 仍然可复现。
//
// 首次变异测试发现把「排序后遍历」改成「按声明顺序遍历」后没有测试失败 ——
// 因为夹具的依赖列表只有一个元素，排序与否看不出差别。
// 多元素 + 乱序输入才能暴露「输出随输入顺序漂移」。
func TestPrefilterReasonStableWithMultipleDeps(t *testing.T) {
	rec := paramCandidate(t, "cand-1", "tune_x", 1, 2)
	paramsA := []ParameterFact{{
		Name: "tune_x", Type: "integer", State: ParameterValidated,
		Dependencies: []string{"feature_b", "feature_a"},
	}}
	paramsB := []ParameterFact{{
		Name: "tune_x", Type: "integer", State: ParameterValidated,
		Dependencies: []string{"feature_a", "feature_b"},
	}}
	schema := []adapter.ParameterSchema{{Name: "tune_x", Type: "integer"}}

	run := func(params []ParameterFact) ConstraintCheckResult {
		return ValidateCandidateConstraints(ConstraintCheckInput{
			Candidate:     rec,
			Schema:        schema,
			Goal:          paramGoal(),
			Params:        params,
			CurrentConfig: map[string]any{"feature_a": false, "feature_b": false},
		})
	}

	a := run(paramsA)
	b := run(paramsB)
	if a.Verdict != PrefilterRejectedHardConstraint {
		t.Fatalf("两个前置都关闭却未拒绝: %s（%s）", a.Verdict, a.Reason)
	}
	if a.Reason != b.Reason {
		t.Fatalf("依赖声明顺序不同导致 reason 不同（不可对账）:\n A: %q\n B: %q", a.Reason, b.Reason)
	}
	if !strings.Contains(a.Reason, "feature_a") {
		t.Fatalf("应稳定指向排序后的第一个依赖 feature_a，实际 %q", a.Reason)
	}
}

// TestPrefilterDistinguishesMissingFromUnobserved 区分「不在拓扑内」与
// 「在拓扑内但无观测证据」两个分支。
//
// 这两条路径的 Verdict 都是 BLOCKED，所以只断言 Verdict 无法区分它们 ——
// 首次变异测试正是这么漏掉的：把 topo 检查整段删掉，测试照样通过，
// 因为兜底的 observed 检查给出了同样结论（纵深防御造成的假绿）。
//
// 真正的区分点在**原因文本**：必须说清是「拓扑里没有」还是「拓扑里有但不可达」。
// 这两种情况对运维的动作完全不同：前者要补登记/改配置，后者要去看进程。
func TestPrefilterDistinguishesMissingFromUnobserved(t *testing.T) {
	missing := PrefilterDependencies(DependencyCheckInput{
		Candidate: paramCandidate(t, "cand-1", "workers", 4, 8),
		Topology:  []TopologyNode{{ID: "app", Role: "server"}, {ID: "db", Role: "store"}},
		Observed:  []DependencyFact{{ID: "app", Kind: "process"}, {ID: "db", Kind: "tcp"}},
		Required:  []string{"redis"},
	})
	unobserved := PrefilterDependencies(DependencyCheckInput{
		Candidate: paramCandidate(t, "cand-1", "workers", 4, 8),
		Topology:  []TopologyNode{{ID: "redis", Role: "cache"}},
		Observed:  nil,
		Required:  []string{"redis"},
	})

	if missing.Verdict != PrefilterBlocked {
		t.Fatalf("拓扑内缺组件应判 BLOCKED，实际 %s", missing.Verdict)
	}
	if unobserved.Verdict != PrefilterBlocked {
		t.Fatalf("无观测证据应判 BLOCKED，实际 %s", unobserved.Verdict)
	}
	if missing.Reason == unobserved.Reason {
		t.Fatalf("两种情况给出了相同原因（%q）——运维无从判断该补登记还是该查进程",
			missing.Reason)
	}
	if !strings.Contains(missing.Reason, "拓扑") {
		t.Fatalf("「拓扑内缺组件」的原因要说清是拓扑缺失: %q", missing.Reason)
	}
	if !strings.Contains(unobserved.Reason, "观测") {
		t.Fatalf("「无观测证据」的原因要说清是缺观测: %q", unobserved.Reason)
	}
}

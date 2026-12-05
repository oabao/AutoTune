package controlplane

import (
	"testing"
)

// 本文件是 ①-A 节点 8-9（参数发现、依赖发现）的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 8-9
//
// 节点 8 的核心不是「找到参数」，而是**参数三态流转**：
//
//	DECLARED  → 有人声明了这个参数存在
//	OBSERVED  → 找到了实际绑定位置，能定位、能改
//	VALIDATED → 真实实验证明「改了它，行为确实变」
//
// 只有 VALIDATED 可进搜索空间。这条约束是「调优效果」与「准确性」的交点：
//
//	把 DECLARED/OBSERVED 放进搜索空间 → 改了半天参数程序根本不读，
//	搜索空间白白扩大，实验预算浪费在无效维度上，
//	统计上表现为「所有候选都没有改进」——看起来像程序没优化空间，
//	实际是搜了一堆假参数。

// TestDiscoverParameters_DeclaredDoesNotEnterSearchSpace 验证 DECLARED 不进搜索空间。
func TestDiscoverParameters_DeclaredDoesNotEnterSearchSpace(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, false)

	status, err := r.Step(AccessNodeDiscoverParameters, &DiscoverParametersInput{
		Parameters: []ParameterFact{
			{Name: "max_connections", Type: "int", State: ParameterDeclared},
		},
	})
	if err != nil {
		t.Fatalf("节点 8 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	space := BuildSearchSpace(r.Context().Discovery.Parameters.Params)
	if len(space) != 0 {
		t.Errorf("DECLARED 参数不得进入搜索空间，实际进了 %d 个", len(space))
	}
}

// TestDiscoverParameters_ObservedDoesNotEnterSearchSpace 验证 OBSERVED 也不进搜索空间。
//
// 这是最容易做错的一条：找到了参数的绑定位置，看起来「已经确认存在」，
// 但「能定位」不等于「改了有效果」。
// 参数可能被配置覆盖、被硬编码兜底、或读取后没有影响任何行为。
func TestDiscoverParameters_ObservedDoesNotEnterSearchSpace(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, false)

	if _, err := r.Step(AccessNodeDiscoverParameters, &DiscoverParametersInput{
		Parameters: []ParameterFact{
			{
				Name: "buffer_size", Type: "int", State: ParameterObserved,
				Binding:        ParameterBinding{Kind: "config-file", Location: "conf/app.yml:12"},
				SourceLocation: "internal/app/config.go:88",
			},
		},
	}); err != nil {
		t.Fatalf("节点 8 执行失败：%v", err)
	}

	space := BuildSearchSpace(r.Context().Discovery.Parameters.Params)
	if len(space) != 0 {
		t.Errorf("OBSERVED 参数不得进入搜索空间（能定位≠改了有效果），实际进了 %d 个", len(space))
	}
}

// TestDiscoverParameters_NodeCannotProduceValidated 验证节点 8 不得产出 VALIDATED。
//
// VALIDATED 的定义是「真实实验证明改了它有可重复的效果」，
// 那是节点 16 的职责。若节点 8 能自称 VALIDATED，
// 等于让「静态发现」冒充「实验验证」，后续所有统计结论都建立在这个谎上。
func TestDiscoverParameters_NodeCannotProduceValidated(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, false)

	status, err := r.Step(AccessNodeDiscoverParameters, &DiscoverParametersInput{
		Parameters: []ParameterFact{
			{Name: "workers", Type: "int", State: ParameterValidated},
		},
	})
	if err == nil {
		t.Fatal("节点 8 声称产出 VALIDATED 应被拒绝")
	}
	if status != NodeStatusFailed {
		t.Errorf("应为 FAILED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverParameters)
	if res.Code != CodeValidatedNotAllowed {
		t.Errorf("错误码应为 %s，实际 %s", CodeValidatedNotAllowed, res.Code)
	}
}

// TestDiscoverParameters_StateUpgradeDeclaredToObserved 验证找到绑定后状态可升级。
func TestDiscoverParameters_StateUpgradeDeclaredToObserved(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, false)

	if _, err := r.Step(AccessNodeDiscoverParameters, &DiscoverParametersInput{
		Parameters: []ParameterFact{
			{
				Name: "cache_ttl", Type: "int", State: ParameterDeclared,
				Binding: ParameterBinding{Kind: "env", Location: "CACHE_TTL"},
			},
		},
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	params := r.Context().Discovery.Parameters.Params
	if len(params) != 1 {
		t.Fatalf("应有 1 个参数，实际 %d", len(params))
	}
	// 声明了且找到了绑定 → 至少是 OBSERVED
	if params[0].State != ParameterObserved {
		t.Errorf("找到绑定的参数应为 OBSERVED，实际 %s", params[0].State)
	}
}

// TestDiscoverParameters_ObservedWithoutBindingRejected 验证无绑定的 OBSERVED 被拒。
//
// OBSERVED 的定义是「找到了实际绑定位置」。
// 没有绑定的 OBSERVED 是自相矛盾的 —— 允许它会让
// 「我猜这个参数可改」被当成「确认可改」。
func TestDiscoverParameters_ObservedWithoutBindingRejected(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, false)

	status, err := r.Step(AccessNodeDiscoverParameters, &DiscoverParametersInput{
		Parameters: []ParameterFact{
			{Name: "x", Type: "int", State: ParameterObserved}, // 无 Binding
		},
	})
	if err == nil {
		t.Fatal("OBSERVED 但无绑定应被拒绝")
	}
	if status != NodeStatusFailed {
		t.Errorf("应为 FAILED，实际 %s", status)
	}
}

// TestDiscoverParameters_RequiresBuildDiscovery 验证未发现构建能力时不可发现参数。
func TestDiscoverParameters_RequiresBuildDiscovery(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)

	status, err := r.Step(AccessNodeDiscoverParameters, &DiscoverParametersInput{
		Parameters: []ParameterFact{{Name: "a", Type: "int", State: ParameterDeclared}},
	})
	if err == nil {
		t.Fatal("未完成构建发现时不应发现参数")
	}
	if status != NodeStatusBlocked {
		t.Errorf("前序缺失应为 BLOCKED，实际 %s", status)
	}
}

// ============================================================
// 节点 9：外部依赖、拓扑和数据流
// ============================================================

// TestDiscoverDependency_SkippedOnlyWhenExplicitlyAllowNone 验证空依赖需显式声明。
//
// 设计文档说节点 9「可为空」，但「可为空」不等于「随便空」。
// 合法的空要同时满足：用户明确声明无依赖 + 静态分析也没找到。
// 否则「漏填」会被当成「无依赖」，一路跑到节点 19 才发现问题。
func TestDiscoverDependency_SkippedOnlyWhenExplicitlyAllowNone(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, true) // AllowNone

	status, err := r.Step(AccessNodeDiscoverDependency, &DiscoverDependencyInput{
		Observed:  nil,
		Topology:  nil,
		DataFlows: nil,
		Evidence:  []EvidenceRef{{Kind: "source", URI: "grep queue|db|http → 0 hits"}},
	})
	if err != nil {
		t.Fatalf("显式声明无依赖时不应报错：%v", err)
	}
	if status != NodeStatusSkipped {
		t.Errorf("应为 SKIPPED，实际 %s", status)
	}
}

// TestDiscoverDependency_EmptyWithoutAllowNoneIsNotSkipped 验证未声明时不能算空。
func TestDiscoverDependency_EmptyWithoutAllowNoneIsNotSkipped(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, false) // 未声明 AllowNone

	status, err := r.Step(AccessNodeDiscoverDependency, &DiscoverDependencyInput{
		Observed: nil,
	})
	if err == nil {
		t.Fatal("未声明 AllowNone 且未发现依赖时不应 SKIPPED")
	}
	if status == NodeStatusSkipped || status == NodeStatusDone {
		t.Errorf("不得当作空依赖处理，实际 %s", status)
	}
}

// TestDiscoverDependency_MismatchWhenDeclaredButNotFound 验证声明有依赖但没找到调用 → 冲突。
//
// 用户说程序依赖消息队列，静态分析却一处调用都没找到。
// 这不是「无依赖」，而是「声明与代码不一致」：
//   - 可能依赖写在动态配置里（分析没覆盖）
//   - 也可能用户填错了
// 无论哪种，都不能静默当无依赖 —— 节点 19 的容量摸底会因此跳过，
// 实验跑起来才发现依赖不稳，数据全废。
func TestDiscoverDependency_MismatchWhenDeclaredButNotFound(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, false)
	// 节点 4 声明了一个依赖
	addDeclaredDependency(t, r, "queue-main")

	status, err := r.Step(AccessNodeDiscoverDependency, &DiscoverDependencyInput{
		Observed: nil, // 静态分析没找到
	})
	if err == nil {
		t.Fatal("声明有依赖但未发现调用应报冲突")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverDependency)
	if res.Code != CodeDependencyMismatch {
		t.Errorf("错误码应为 %s，实际 %s", CodeDependencyMismatch, res.Code)
	}
}

// TestDiscoverDependency_MismatchWhenNotDeclaredButFound 验证声明无依赖却找到调用 → 冲突。
//
// 用户声明无依赖，代码里却在连外部服务。
// 这种情况更危险：优化时不知道有外部依赖，改动可能压垮下游服务，
// 而平台完全没做容量摸底和保护。
func TestDiscoverDependency_MismatchWhenNotDeclaredButFound(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, true) // 用户声明无依赖

	status, err := r.Step(AccessNodeDiscoverDependency, &DiscoverDependencyInput{
		Observed: []DependencyFact{
			{ID: "db-1", Kind: "database", Endpoint: "db:5432", Evidence: "internal/store/db.go:20"},
		},
	})
	if err == nil {
		t.Fatal("声明无依赖但发现外部调用应报冲突")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverDependency)
	if res.Code != CodeDependencyMismatch {
		t.Errorf("错误码应为 %s，实际 %s", CodeDependencyMismatch, res.Code)
	}
}

// TestDiscoverDependency_MatchesProducesTopology 验证一致时产出拓扑与数据流。
func TestDiscoverDependency_MatchesProducesTopology(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, false)
	addDeclaredDependency(t, r, "queue-main")

	status, err := r.Step(AccessNodeDiscoverDependency, &DiscoverDependencyInput{
		Observed: []DependencyFact{
			{ID: "queue-main", Kind: "queue", Endpoint: "mq:6650", Evidence: "internal/producer.go:42"},
		},
		Topology: []TopologyNode{
			{ID: "app", Role: "producer"},
			{ID: "queue-main", Role: "broker"},
			{ID: "consumer", Role: "consumer"},
		},
		DataFlows: []DataFlow{
			{From: "app", To: "queue-main", Kind: "messages", Topic: "orders"},
			{From: "queue-main", To: "consumer", Kind: "messages", Topic: "orders"},
		},
	})
	if err != nil {
		t.Fatalf("节点 9 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	d := r.Context().Discovery.Dependency
	if len(d.Topology) != 3 {
		t.Errorf("应保留 3 个拓扑节点，实际 %d", len(d.Topology))
	}
	if len(d.DataFlows) != 2 {
		t.Errorf("应保留 2 条数据流，实际 %d", len(d.DataFlows))
	}
}

// TestDiscoverDependency_ProducesHash 验证产出稳定 hash 供契约冻结使用。
func TestDiscoverDependency_ProducesHash(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepWorkspaceAndDiscovery(t, r, false)
	addDeclaredDependency(t, r, "queue-main")

	if _, err := r.Step(AccessNodeDiscoverDependency, &DiscoverDependencyInput{
		Observed: []DependencyFact{
			{ID: "queue-main", Kind: "queue", Endpoint: "mq:6650"},
		},
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	if r.Context().Discovery.Dependency.Hash == "" {
		t.Error("必须产出依赖 hash，供节点 21 契约校验使用")
	}
}

// ============================================================
// 测试辅助
// ============================================================

// addDeclaredDependency 在上下文的 Dependencies 里加一条已声明的依赖。
//
// 直接改上下文而非重跑节点 4：本测试关注的是节点 9 的仲裁，
// 节点 4 的行为已由它自己的测试钉住。
func addDeclaredDependency(t *testing.T, r *accessRun, id string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ctx.Dependencies = DependencyManifest{
		Dependencies: []DependencySpec{
			{ID: id, Kind: "queue", Name: id, Endpoint: "mq:6650", Required: true},
		},
		AllowNone: false,
	}
}

// registerTestEnvBindDepWorkspaceAndDiscovery 跑到节点 7。
//
// allowNone 显式控制上下文里的依赖声明状态：
//   - 传 true  → AllowNone=true（用户声明无外部依赖）
//   - 传 false → AllowNone=false 且依赖为空（用户没给出结论）
//
// 必须显式覆盖而不是「不传就保持原样」：
// registerTestEnvBindAndDep 内部跑的节点 4 用的是 AllowNone=true，
// 不覆盖会让「未声明 AllowNone」的用例实际带着 AllowNone=true，
// 测出来的行为与用例名不符（第一版就栽在这里）。
func registerTestEnvBindDepWorkspaceAndDiscovery(t *testing.T, r *accessRun, allowNone bool) {
	t.Helper()
	registerTestEnvBindAndDep(t, r)
	r.SetRunID("run_disc2")
	if _, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{
		RootDir: t.TempDir(),
	}); err != nil {
		t.Fatalf("建工作区失败：%v", err)
	}
	runDiscoverBuild(t, r)
	if _, err := r.Step(AccessNodeDiscoverLifecycle, &DiscoverLifecycleInput{
		Declared: "ONE_SHOT",
		Observed: "ONE_SHOT",
		Start:    &ExecutionEntry{Kind: "cli", Command: "./app run"},
	}); err != nil {
		t.Fatalf("节点 7 执行失败：%v", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if allowNone {
		r.ctx.Dependencies = DependencyManifest{AllowNone: true}
	} else {
		// 保留「未给出结论」的状态：AllowNone=false 且无依赖
		r.ctx.Dependencies = DependencyManifest{AllowNone: false}
	}
}

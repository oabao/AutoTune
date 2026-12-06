package agent

// 本文件是 N27 在 **agent 侧**的收口断言：runCandidate 不再自己拼 JobSpec。
//
// 覆盖三件事：
//
//	1. candidateJobSpec 与 worker 的单点入口逐字段相同（证明委托是真的）；
//	2. 与**旧实现快照**（legacyAgentJobSpec，含 canonicalCaps 的替换语义）差分对照，
//	   证明这次重构没有改变 agent 路径的行为（除两处已留档的退化场景修正）；
//	3. 「追加 vs 替换在 agent 场景下结果相同」这条**前提**本身 ——
//	   controlplane 用追加、旧 agent 用替换，两者当前恰好等价，
//	   依据是 agent 的 Requirements 没有初始 Capabilities。
//	   前提必须写在测试里：注释不会让人红，测试会。

import (
	"reflect"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/worker"
)

// identityProbeAdapter 只覆盖 Describe()，其余方法走嵌入的 nil 接口。
//
// 仅用于测试：candidateJobSpec 只会碰 Describe()，不会调到其余方法。
// 与 controlplane 的 identityTestAdapter 同一手法，保证两边的被测输入同构。
type identityProbeAdapter struct {
	adapter.Adapter
	manifest *adapter.Manifest
}

func (a identityProbeAdapter) Describe() *adapter.Manifest { return a.manifest }

// legacyCanonicalCaps 是 N27 之前 agent.canonicalCaps 的逐行快照。
//
// 注意它返回的是**非 nil 的空切片**（make(...,0,n)），而权威实现返回 nil ——
// 这是这次重构唯一无法避免的表示差异，见
// TestCandidateJobSpecCapabilitiesEmptyDeclarationBecomesZeroValue。
func legacyCanonicalCaps(langs []string) []string {
	out := make([]string, 0, len(langs))
	for _, l := range langs {
		if c := adapter.CanonicalLanguage(l); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// legacyAgentJobSpec 是 N27 之前 runCandidate 的构造序列（差分对照的判定基准）。
//
// 不要在任何生产路径引用它；它随旧行为一起过期后就该删掉。
func legacyAgentJobSpec(actx *adapter.Context, rs benchmark.RunSpec, wl benchmark.Workload, rounds int, a adapter.Adapter) worker.JobSpec {
	req := worker.Requirements{CPU: 1, MemoryMB: 512}
	spec := worker.NewJobSpec(actx, rs, wl, rounds, req)
	if a != nil {
		if m := a.Describe(); m != nil {
			spec.AdapterID = m.AdapterID
			spec.AdapterVersion = m.Version
			spec.Requirements.Capabilities = legacyCanonicalCaps(m.SupportedLanguages)
		}
	}
	return spec
}

// newCandidateRunner 造一个只用于 candidateJobSpec 的 Runner。
//
// resolver 给 nil、bench 给真实 Engine：candidateJobSpec 只读 spec/workload/
// bench.Rounds()/adapter 四个字段，不需要模型也不需要跑实验。
func newCandidateRunner(rs benchmark.RunSpec, wl benchmark.Workload, rounds int, a adapter.Adapter) *Runner {
	return New(nil, a, benchmark.NewEngineWithRounds(rounds), wl, rs)
}

// equivalenceManifests 是等价性矩阵的「适配器实例」维度（至少 3 种）。
func equivalenceManifests() map[string]*adapter.Manifest {
	return map[string]*adapter.Manifest{
		"完整声明":  {AdapterID: "go-adapter", Version: "1.0.0", SupportedLanguages: []string{"Go", "C++"}},
		"只有ID":  {AdapterID: "js-adapter"},
		"无语言声明": {AdapterID: "rust-adapter", Version: "0.3"},
	}
}

// equivalenceRunSpecs 是「RunSpec 声明」维度（至少 2 种）。
func equivalenceRunSpecs() map[string]benchmark.RunSpec {
	return map[string]benchmark.RunSpec{
		"无声明身份": {
			ExperimentID: "e1", CandidateID: "c1", TaskID: "t1", ProgramID: "go-demo",
		},
		"声明身份冲突": {
			ExperimentID: "e1", CandidateID: "c1", TaskID: "t1", ProgramID: "go-demo",
			AdapterID: "declared-adapter", AdapterVersion: "9.9",
		},
	}
}

// equivalenceContexts 是执行上下文维度。
func equivalenceContexts() map[string]*adapter.Context {
	return map[string]*adapter.Context{
		"带command": {
			ProgramID: "go-demo", WorkDir: "/ws/c1",
			Configuration: map[string]interface{}{"command": "/ws/c1/bin/demo", "workers": 8},
		},
		"空上下文": nil,
	}
}

// TestCandidateJobSpecMatchesLegacyAgentComposition 是 agent 路径的**行为等价**断言。
//
// 每个用例同时跑旧实现快照与新实现，要求逐字段相同。
//
// 允许的差异只有两类，都在此**显式**处理，不靠放宽比较：
//
//	1. manifest 字段为空时「保留 RunSpec 声明」（新行为）vs「整体覆盖成空」（旧行为）。
//	   由 applyRunSpecIdentityFallback 精确复现规则，并由
//	   TestCandidateJobSpecKeepsRunSpecIdentityWhenManifestIncomplete 单独钉住旧值；
//	2. Capabilities 的 nil vs 空切片（零值表示不同、语义相同），由
//	   normalizeEmptyCaps 归一，并由
//	   TestCandidateJobSpecCapabilitiesEmptyDeclarationBecomesZeroValue 单独钉住。
func TestCandidateJobSpecMatchesLegacyAgentComposition(t *testing.T) {
	for mName, m := range equivalenceManifests() {
		for sName, rs := range equivalenceRunSpecs() {
			for cName, actx := range equivalenceContexts() {
				name := mName + "/" + sName + "/" + cName
				t.Run(name, func(t *testing.T) {
					a := identityProbeAdapter{manifest: m}
					wl := benchmark.Workload{ID: "wl-1"}

					want := normalizeEmptyCaps(
						applyRunSpecIdentityFallback(legacyAgentJobSpec(actx, rs, wl, 3, a), m, rs))
					got := normalizeEmptyCaps(newCandidateRunner(rs, wl, 3, a).candidateJobSpec(actx))

					if !reflect.DeepEqual(got, want) {
						t.Fatalf("与旧实现不等价:\n got=%+v\nwant=%+v", got, want)
					}
				})
			}
		}
	}
}

// applyRunSpecIdentityFallback 把旧快照里「manifest 字段为空 → 覆盖成空串」
// 的结果，校正成新实现「manifest 字段为空 → 保留 RunSpec 声明」的结果。
//
// 这是**语义表达**，不是为了让红灯变绿：它把 N27 承认的唯一一处取值规则改进
// 写成可读的三行，并且只在校正条件成立时才生效。若新实现在 manifest 完整时
// 也偏离旧实现，校正不会掩盖它（条件不成立 → 仍由 DeepEqual 抓住）。
func applyRunSpecIdentityFallback(spec worker.JobSpec, m *adapter.Manifest, rs benchmark.RunSpec) worker.JobSpec {
	if m.AdapterID == "" {
		spec.AdapterID = rs.AdapterID
	}
	if m.Version == "" {
		spec.AdapterVersion = rs.AdapterVersion
	}
	return spec
}

// TestCandidateJobSpecEqualsWorkerSingleEntry 证明 agent 路径确实走的是
// worker 的单点入口（而不是「碰巧同结果」的第二份实现）。
func TestCandidateJobSpecEqualsWorkerSingleEntry(t *testing.T) {
	for mName, m := range equivalenceManifests() {
		for sName, rs := range equivalenceRunSpecs() {
			for cName, actx := range equivalenceContexts() {
				name := mName + "/" + sName + "/" + cName
				t.Run(name, func(t *testing.T) {
					a := identityProbeAdapter{manifest: m}
					wl := benchmark.Workload{ID: "wl-1"}

					want := worker.NewJobSpecWithAdapter(
						actx, rs, wl, 3, worker.DefaultRunRequirements(), a)
					got := newCandidateRunner(rs, wl, 3, a).candidateJobSpec(actx)

					if !reflect.DeepEqual(got, want) {
						t.Fatalf("agent 路径与 worker 单点入口不等价:\n got=%+v\nwant=%+v", got, want)
					}
					// 无语言声明时 Requirements 必须**保持默认值原样**：
					// 一旦掺入任何能力标签，追加与替换语义就不再等价（见
					// TestCandidateJobSpecAppendEqualsReplaceForAgentRequirements）。
					if len(m.SupportedLanguages) == 0 &&
						!reflect.DeepEqual(got.Requirements, worker.DefaultRunRequirements()) {
						t.Fatalf("无语言声明时 Requirements 应等于默认值: %+v，期望 %+v",
							got.Requirements, worker.DefaultRunRequirements())
					}
				})
			}
		}
	}
}

// TestCandidateJobSpecAppendEqualsReplaceForAgentRequirements 是 N27 的**前提钉住**。
//
// controlplane 的权威实现是「把适配器语言**追加**到 Requirements.Capabilities」，
// 旧 agent 实现是「**整体替换**」。两者只有在 base 为空时结果相同。
//
// 本用例直接构造两个语义分支跑同一组输入，断言结果一致 —— 如果哪天 agent 的
// Requirements 带了初始能力（或有人把默认需求改了），这个用例会红，
// 强迫改动者正面回答「两条路径要不要继续等价」。
func TestCandidateJobSpecAppendEqualsReplaceForAgentRequirements(t *testing.T) {
	req := worker.DefaultRunRequirements()
	if len(req.Capabilities) != 0 {
		t.Fatalf("前提被破坏：agent 的 Requirements 已带初始能力 %v。"+
			"追加与替换语义从此不再等价，必须先明确两条路径的期望行为", req.Capabilities)
	}

	for mName, m := range equivalenceManifests() {
		t.Run(mName, func(t *testing.T) {
			actx := &adapter.Context{WorkDir: "/ws/c1", Configuration: map[string]interface{}{"command": "/ws/c1/bin/demo"}}
			rs := benchmark.RunSpec{ExperimentID: "e1", TaskID: "t1", ProgramID: "go-demo"}
			wl := benchmark.Workload{ID: "wl-1"}

			// 追加语义（权威实现 = controlplane 口径）。
			appended := worker.NewJobSpecWithAdapter(actx, rs, wl, 3, req, identityProbeAdapter{manifest: m})

			// 替换语义（旧 agent 口径）：整体赋值为规范化后的语言列表。
			replaced := worker.NewJobSpec(actx, rs, wl, 3, req)
			ident := worker.ResolveAdapterIdentity(identityProbeAdapter{manifest: m}, rs.AdapterID, rs.AdapterVersion)
			replaced.AdapterID = ident.AdapterID
			replaced.AdapterVersion = ident.AdapterVersion
			replaced.Requirements.Capabilities = normalizeNilCaps(ident.Capabilities)

			if !reflect.DeepEqual(normalizeEmptyCaps(appended), normalizeEmptyCaps(replaced)) {
				t.Fatalf("追加与替换在 agent 需求下结果不同（前提已失效）:\nappend   =%+v\nreplace  =%+v",
					appended.Requirements, replaced.Requirements)
			}
		})
	}
}

// TestCandidateJobSpecCapabilitiesEmptyDeclarationBecomesZeroValue 如实留档
// **唯一**一处表示差异：manifest 未声明任何语言时，旧实现留下 []string{}，
// 新实现留下 nil。
//
// 为什么这不是回归：两者 len 都是 0，dispatcher.hasAllCapabilities 只按
// req 逐项遍历，Requirements.Capabilities 也没有 omitempty（JSON 上 null 与 []）
// 对 worker 侧的解析结果同为「零个要求」。选 nil 是因为 controlplane 路径
// 一直产出 nil —— 统一成零值才能让「三处等价」成为可断言的事实。
func TestCandidateJobSpecCapabilitiesEmptyDeclarationBecomesZeroValue(t *testing.T) {
	m := &adapter.Manifest{AdapterID: "rust-adapter", Version: "0.3"}
	rs := benchmark.RunSpec{ExperimentID: "e1", TaskID: "t1", ProgramID: "go-demo"}
	wl := benchmark.Workload{ID: "wl-1"}
	actx := &adapter.Context{WorkDir: "/ws/c1"}

	legacy := legacyAgentJobSpec(actx, rs, wl, 3, identityProbeAdapter{manifest: m})
	got := newCandidateRunner(rs, wl, 3, identityProbeAdapter{manifest: m}).candidateJobSpec(actx)

	if legacy.Requirements.Capabilities == nil {
		t.Fatalf("旧实现快照应产出非 nil 空切片，实际 nil（快照写错了？）")
	}
	if got.Requirements.Capabilities != nil {
		t.Fatalf("新实现应产出零值 nil，实际 %#v", got.Requirements.Capabilities)
	}
	if len(legacy.Requirements.Capabilities) != len(got.Requirements.Capabilities) {
		t.Fatalf("零值表示不同但长度必须相同: legacy=%d new=%d",
			len(legacy.Requirements.Capabilities), len(got.Requirements.Capabilities))
	}
}

// TestCandidateJobSpecKeepsRunSpecIdentityWhenManifestIncomplete 如实留档
// agent 路径的一处**行为改进**（与 N26 在 controlplane 侧记录的同类改进一致）。
//
// 旧实现在 manifest 非 nil 时**无条件**赋值 AdapterID/AdapterVersion：
// manifest 只声明了 ID 却把 RunSpec 里已有的版本号清成空串。
// 新实现只在 manifest 给出非空值时覆盖，其余保留 RunSpec 声明。
//
// 影响面：只在这类「manifest 字段不全」的退化场景下改变取值，
// 而取值变化的方向是「不再丢掉上游声明」—— 空 AdapterID 在 Worker 侧
// 必然解析失败（worker.Executor 按 ID 解析），所以保留声明只会减少失败。
func TestCandidateJobSpecKeepsRunSpecIdentityWhenManifestIncomplete(t *testing.T) {
	m := &adapter.Manifest{Version: "5.0.0"} // 有版本、无 AdapterID
	rs := benchmark.RunSpec{
		ExperimentID: "e1", TaskID: "t1", ProgramID: "go-demo",
		AdapterID: "declared-adapter", AdapterVersion: "9.9",
	}
	wl := benchmark.Workload{ID: "wl-1"}
	actx := &adapter.Context{WorkDir: "/ws/c1"}

	spec := newCandidateRunner(rs, wl, 3, identityProbeAdapter{manifest: m}).candidateJobSpec(actx)
	if spec.AdapterID != "declared-adapter" {
		t.Fatalf("AdapterID = %q，期望保留 RunSpec 声明的 declared-adapter", spec.AdapterID)
	}
	if spec.AdapterVersion != "5.0.0" {
		t.Fatalf("AdapterVersion = %q，期望 manifest 的 5.0.0", spec.AdapterVersion)
	}

	// 旧行为对照：无声明时整体覆盖 → AdapterID 被清空。留档以免日后误判为回归。
	legacy := legacyAgentJobSpec(actx, rs, wl, 3, identityProbeAdapter{manifest: m})
	if legacy.AdapterID != "" {
		t.Fatalf("旧实现快照应把 AdapterID 覆盖为空串，实际 %q（快照写错了？）", legacy.AdapterID)
	}
}

// TestCandidateJobSpecNilAdapterUsesRunSpec 覆盖 r.adapter == nil（旧实现跳过覆盖）。
func TestCandidateJobSpecNilAdapterUsesRunSpec(t *testing.T) {
	rs := benchmark.RunSpec{
		ExperimentID: "e1", TaskID: "t1", ProgramID: "go-demo",
		AdapterID: "declared-adapter", AdapterVersion: "9.9",
	}
	spec := newCandidateRunner(rs, benchmark.Workload{ID: "wl-1"}, 3, nil).
		candidateJobSpec(&adapter.Context{WorkDir: "/ws/c1"})
	if spec.AdapterID != "declared-adapter" || spec.AdapterVersion != "9.9" {
		t.Fatalf("nil 适配器应保留 RunSpec 身份: id=%q version=%q", spec.AdapterID, spec.AdapterVersion)
	}
	if spec.Requirements.Capabilities != nil {
		t.Fatalf("nil 适配器不应产生能力: %#v", spec.Requirements.Capabilities)
	}
}

// normalizeEmptyCaps 把「非 nil 的空切片」折成 nil，用于跨实现比较
// **零值表示**不同的字段。只动长度 0 的切片，非空切片原样返回。
func normalizeEmptyCaps(spec worker.JobSpec) worker.JobSpec {
	if len(spec.Requirements.Capabilities) == 0 {
		spec.Requirements.Capabilities = nil
	}
	return spec
}

// normalizeNilCaps 把 nil 折成空切片（替换语义在旧实现里恒为非 nil）。
func normalizeNilCaps(caps []string) []string {
	if caps == nil {
		return []string{}
	}
	return caps
}

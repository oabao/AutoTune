package worker

// 本文件测的是 N27 的权威实现本身：worker.ResolveAdapterIdentity。
//
// 为什么要在这里单独测一遍，而不是只靠 controlplane / agent 的等价性测试：
// 等价性测试只能证明「两条路径走同一个实现」，它证明不了那个实现**是对的**。
// 三处拷贝之所以危险，正是因为「三份都错得一样」时它们看起来完全等价。

import (
	"reflect"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// TestResolveAdapterIdentity 覆盖身份解析的每一条分支。
func TestResolveAdapterIdentity(t *testing.T) {
	tests := []struct {
		name            string
		a               adapter.Adapter
		fallbackID      string
		fallbackVersion string
		wantID          string
		wantVersion     string
		wantCaps        []string
	}{
		{
			// nil 适配器 = 只有声明、没有实例（④ Dispatcher 的 BuildJobSpec 路径）。
			name:            "nil适配器全部回落",
			a:               nil,
			fallbackID:      "declared-adapter",
			fallbackVersion: "2.0.0",
			wantID:          "declared-adapter",
			wantVersion:     "2.0.0",
			wantCaps:        nil,
		},
		{
			// Describe() 返回 nil：实例存在但没声明元数据。这不是错误路径，
			// 某些适配器的 Describe 在未初始化时就是这样，必须与 nil 适配器同义。
			name:            "Describe返回nil全部回落",
			a:               &fakeAdapter{manifest: nil},
			fallbackID:      "declared-adapter",
			fallbackVersion: "2.0.0",
			wantID:          "declared-adapter",
			wantVersion:     "2.0.0",
			wantCaps:        nil,
		},
		{
			name:            "实例覆盖兜底",
			a:               &fakeAdapter{manifest: &adapter.Manifest{AdapterID: "go-adapter", Version: "1.0.0"}},
			fallbackID:      "declared-adapter",
			fallbackVersion: "2.0.0",
			wantID:          "go-adapter",
			wantVersion:     "1.0.0",
			wantCaps:        nil,
		},
		{
			// N26 记录过的坑：manifest 不给版本时**不得**清空上游声明。
			// 旧实现无条件赋值，把 "2.0.0" 覆盖成空串，等于丢掉上游的版本事实。
			name:            "版本回落不被清空",
			a:               &fakeAdapter{manifest: &adapter.Manifest{AdapterID: "go-adapter"}},
			fallbackID:      "declared-adapter",
			fallbackVersion: "2.0.0",
			wantID:          "go-adapter",
			wantVersion:     "2.0.0",
			wantCaps:        nil,
		},
		{
			// 反过来也要成立：manifest 有版本、兜底没有。
			name:            "兜底为空时用实例版本",
			a:               &fakeAdapter{manifest: &adapter.Manifest{Version: "3.1.4"}},
			fallbackID:      "declared-adapter",
			fallbackVersion: "",
			wantID:          "declared-adapter",
			wantVersion:     "3.1.4",
			wantCaps:        nil,
		},
		{
			name:            "空语言列表不产生能力",
			a:               &fakeAdapter{manifest: &adapter.Manifest{AdapterID: "go-adapter", Version: "1.0.0"}},
			fallbackID:      "",
			fallbackVersion: "",
			wantID:          "go-adapter",
			wantVersion:     "1.0.0",
			wantCaps:        nil,
		},
		{
			// 归一化的真实目的：Worker 侧的能力标签是小写的 "go"/"cpp"，
			// 透传 "Go"/"C++" 会让 CanDispatch 恒为 false（永远回退进程内）。
			name: "语言归一化并剔除空白项",
			a: &fakeAdapter{manifest: &adapter.Manifest{
				AdapterID:          "multi-adapter",
				SupportedLanguages: []string{"Go", "C++", " ", "Python", ""},
			}},
			fallbackID:      "declared-adapter",
			fallbackVersion: "",
			wantID:          "multi-adapter",
			wantVersion:     "",
			wantCaps:        []string{"go", "cpp", "python"},
		},
		{
			// 未知语言**不会**被丢弃：adapter.CanonicalLanguage 的 default 分支
			// 返回小写化后的原值（manifest.go:94），不是空串。
			// 这里断言现实行为而不是期望行为 —— 如果哪天 CanonicalLanguage 改成
			// 对未知语言返回空串，这个用例会红，提醒改动者去看是否所有人都有意为之。
			name:            "未知语言保留为小写原值",
			a:               &fakeAdapter{manifest: &adapter.Manifest{AdapterID: "x-adapter", SupportedLanguages: []string{"Rust", "Kotlin"}}},
			fallbackID:      "",
			fallbackVersion: "",
			wantID:          "x-adapter",
			wantVersion:     "",
			wantCaps:        []string{"rust", "kotlin"},
		},
		{
			// 兜底也是空：解析结果全空，由调用方决定是否报错
			// （controlplane 报错、agent 交给 Worker 侧解析失败）。
			// 本函数不替调用方做这个决定 —— 那是策略，不是解析。
			name:            "全空不报错",
			a:               &fakeAdapter{manifest: &adapter.Manifest{}},
			fallbackID:      "",
			fallbackVersion: "",
			wantID:          "",
			wantVersion:     "",
			wantCaps:        nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveAdapterIdentity(tc.a, tc.fallbackID, tc.fallbackVersion)
			if got.AdapterID != tc.wantID {
				t.Errorf("AdapterID = %q，期望 %q", got.AdapterID, tc.wantID)
			}
			if got.AdapterVersion != tc.wantVersion {
				t.Errorf("AdapterVersion = %q，期望 %q", got.AdapterVersion, tc.wantVersion)
			}
			if !reflect.DeepEqual(got.Capabilities, tc.wantCaps) {
				t.Errorf("Capabilities = %v，期望 %v", got.Capabilities, tc.wantCaps)
			}
		})
	}
}

// TestApplyAdapterIdentityAppendsToDeclaredCapabilities 钉住「追加」语义。
//
// 这是 controlplane 路径与 agent 路径唯一真正的语义差别所在：
// agent 的旧实现是**整体替换**（spec.Requirements.Capabilities = canonicalCaps(...)），
// 权威实现是**追加**。整体替换会静默丢掉调用方声明的能力，让 CanDispatch 变宽 ——
// 任务被派到不满足调用方要求的 worker 上，全程不报错。
func TestApplyAdapterIdentityAppendsToDeclaredCapabilities(t *testing.T) {
	spec := JobSpec{Requirements: Requirements{CPU: 1, MemoryMB: 512, Capabilities: []string{"remote_exec"}}}
	ApplyAdapterIdentity(&spec, AdapterIdentity{
		AdapterID:      "go-adapter",
		AdapterVersion: "1.0.0",
		Capabilities:   []string{"go", "cpp"},
	})

	want := []string{"remote_exec", "go", "cpp"}
	if !reflect.DeepEqual(spec.Requirements.Capabilities, want) {
		t.Fatalf("Capabilities = %v，期望 %v（追加而非替换）", spec.Requirements.Capabilities, want)
	}
	if spec.Requirements.CPU != 1 || spec.Requirements.MemoryMB != 512 {
		t.Fatalf("Requirements 资源字段被意外修改: %+v", spec.Requirements)
	}
	if spec.AdapterID != "go-adapter" || spec.AdapterVersion != "1.0.0" {
		t.Fatalf("身份未写入: id=%q version=%q", spec.AdapterID, spec.AdapterVersion)
	}
}

// TestApplyAdapterIdentityEmptyCapabilitiesKeepsZeroValue 钉住「空增量不动字段」。
//
// 两条路径（controlplane 的追加、agent 的替换）在「manifest 无语言声明」时
// 会产生 nil 与 []string{} 的差异。两者 len 都是 0、序列化后对下游等价，
// 但 reflect.DeepEqual 不等 —— 而 N27 的等价性测试就是用 DeepEqual 断言的。
// 统一成零值（nil）才能让「三处等价」成为可断言的事实。
func TestApplyAdapterIdentityEmptyCapabilitiesKeepsZeroValue(t *testing.T) {
	spec := JobSpec{}
	ApplyAdapterIdentity(&spec, AdapterIdentity{AdapterID: "go-adapter"})
	if spec.Requirements.Capabilities != nil {
		t.Fatalf("Capabilities = %#v，期望 nil（空增量不得把零值变成空切片）",
			spec.Requirements.Capabilities)
	}
}

// TestApplyAdapterIdentityNilSpecIsNoop 保证错误分支上传零值指针时不 panic。
func TestApplyAdapterIdentityNilSpecIsNoop(t *testing.T) {
	ApplyAdapterIdentity(nil, AdapterIdentity{AdapterID: "go-adapter"}) // 不得 panic
}

// TestNewJobSpecWithAdapterEqualsManualComposition 是 worker 包内的自洽断言：
// 单点入口与「NewJobSpec + Apply」序列必须逐字段相同。
//
// 保留手工序列作为对照，是为了让 NewJobSpecWithAdapter 的封装不产生第二套口径 ——
// controlplane 走的是「NewJobSpec + Apply」（因为它要在两者之间插入注册表兜底），
// 如果封装版与序列版不等价，两条路径立刻分叉。
func TestNewJobSpecWithAdapterEqualsManualComposition(t *testing.T) {
	actx := &adapter.Context{
		WorkDir:       "/ws/c1",
		Configuration: map[string]interface{}{"command": "/ws/c1/bin/demo", "workers": 8},
	}
	rs := benchmark.RunSpec{
		ExperimentID: "e1", CandidateID: "c1", TaskID: "t1", ProgramID: "go-demo",
		AdapterID: "declared-adapter", AdapterVersion: "0.9",
	}
	wl := benchmark.Workload{ID: "wl-1"}
	a := &fakeAdapter{manifest: &adapter.Manifest{
		AdapterID: "go-adapter", Version: "1.0.0", SupportedLanguages: []string{"Go", "C++"},
	}}

	want := NewJobSpec(actx, rs, wl, 3, DefaultRunRequirements())
	ApplyAdapterIdentity(&want, ResolveAdapterIdentity(a, rs.AdapterID, rs.AdapterVersion))

	got := NewJobSpecWithAdapter(actx, rs, wl, 3, DefaultRunRequirements(), a)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("单点入口与手工序列不等价:\n got=%+v\nwant=%+v", got, want)
	}
	if got.AdapterID != "go-adapter" || got.AdapterVersion != "1.0.0" {
		t.Fatalf("身份未应用: id=%q version=%q", got.AdapterID, got.AdapterVersion)
	}
	if !reflect.DeepEqual(got.Requirements.Capabilities, []string{"go", "cpp"}) {
		t.Fatalf("Capabilities = %v，期望 [go cpp]", got.Requirements.Capabilities)
	}
}

// TestNewJobSpecWithAdapterNilAdapterUsesRunSpec 保证 nil 适配器时不 panic、
// 且身份完全来自 RunSpec（agent 侧 r.adapter 可能为 nil）。
func TestNewJobSpecWithAdapterNilAdapterUsesRunSpec(t *testing.T) {
	rs := benchmark.RunSpec{
		ExperimentID: "e1", TaskID: "t1", ProgramID: "go-demo",
		AdapterID: "declared-adapter", AdapterVersion: "0.9",
	}
	got := NewJobSpecWithAdapter(nil, rs, benchmark.Workload{ID: "wl"}, 3, DefaultRunRequirements(), nil)
	if got.AdapterID != "declared-adapter" || got.AdapterVersion != "0.9" {
		t.Fatalf("身份未回落到 RunSpec: id=%q version=%q", got.AdapterID, got.AdapterVersion)
	}
	if got.Requirements.Capabilities != nil {
		t.Fatalf("nil 适配器不应产生能力: %#v", got.Requirements.Capabilities)
	}
	if got.Source.WorkDir != "" || got.Source.Type != "local" {
		t.Fatalf("nil actx 的 Source 不符合 NewJobSpec 既有行为: %+v", got.Source)
	}
}

// TestDefaultRunRequirementsHasNoCapabilities 是 N27 的**前提断言**。
//
// 「controlplane 追加」与「agent 替换」当前恰好等价，其唯一依据是：
// agent 侧的 Requirements 里 Capabilities 为空。这条前提一旦被破坏，
// 两条路径就会静默分叉。前提写在测试里、不写在注释里 —— 注释不会让人红。
func TestDefaultRunRequirementsHasNoCapabilities(t *testing.T) {
	req := DefaultRunRequirements()
	if req.CPU != 1 || req.MemoryMB != 512 {
		t.Fatalf("默认资源需求变了: %+v（改它需要重新验证两条路径的配额账）", req)
	}
	if len(req.Capabilities) != 0 {
		t.Fatalf("默认资源需求带了初始能力 %v：追加与替换语义从此不再等价，"+
			"必须回去检查 controlplane.BuildJobSpecForRun 与 agent.candidateJobSpec 是否分叉",
			req.Capabilities)
	}
}

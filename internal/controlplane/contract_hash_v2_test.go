package controlplane

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件测试 ContractHash v2 的字段组成与规范化。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §3
//
// v2 要解决的问题——
//
//	v1 只算「契约文件里写了什么」。但实验条件还包括：
//	跑的是什么负载、用什么正确性策略、预热策略、回滚策略、
//	哪个版本的 Adapter。这些一变，同一个契约下的实验就不可比了。
//
//	后果不是报错，而是**静默复用**：换了 benchmark 负载却命中旧缓存，
//	报告里出现一个「看起来很好但站不住」的数字。
//
// 三条最容易写错的点（本文件逐条钉住）：
//
//	① 字段漏算 → 条件变了但 hash 不变 → 静默复用
//	② 规范化不到位 → 同一份契约两次算出不同 hash → 缓存永不命中
//	③ 把运行期信息算进去 → 每次跑都换 hash → 同样永不命中

// ============================================================
// 夹具
// ============================================================

// v2Input 造一份完整的 v2 契约输入。
func v2Input() ContractHashInputV2 {
	return ContractHashInputV2{
		SchemaVersion: ContractSchemaVersionV2,
		ProgramID:     "prog-1",
		CandidateSnapshot: CandidateSnapshotHashInput{
			CandidateHash: "cand-h",
			SourceHash:    "src-h",
		},
		Configuration: map[string]any{"workers": 16, "batch": 100},
		Workload: benchmark.Workload{
			ID: "wl-1", DurationSeconds: 60, WarmupSeconds: 10,
			Concurrency: 8, RequestRate: 100,
		},
		CorrectnessPolicyHash: "corr-h",
		WarmupPolicyHash:      "warm-h",
		RollbackPolicyHash:    "rb-h",
		ResourcePolicyHash:    "res-h",
		AdapterID:             "adapter-1",
		AdapterVersion:        "1.2.3",
		CapabilityProfile: adapter.CapabilityProfile{
			Build: adapter.BuildMode("SOURCE"), Lifecycle: adapter.LifecycleMode("LONG_RUNNING"),
		},
		DependencyHash:     "dep-h",
		EnvFingerprint:     "env-h",
		DatasetVersionHash: "ds-h",
	}
}

// ============================================================
// 1. 版本常量已升到 v2
// ============================================================

func TestContractSchemaVersionIsV2(t *testing.T) {
	if ContractSchemaVersionV2 != "rsi-contract-v2" {
		t.Fatalf("schema 版本应为 rsi-contract-v2，实际 %q", ContractSchemaVersionV2)
	}
	// 算法没改，不升
	if contractAlgorithmVersion != "sha256-canonical-json-v1" {
		t.Fatalf("算法版本不该变: %q", contractAlgorithmVersion)
	}
}

// TestV1AndV2Different 验证同内容在 v1 / v2 口径下算出不同 hash。
//
// 不区分的话，一份用 v1 冻的旧契约会和 v2 新契约撞上，
// 而 v2 多算了负载/策略，两者本就不可比。
func TestV1AndV2Different(t *testing.T) {
	in := v2Input()
	v2 := ComputeContractHashV2(in)

	in.SchemaVersion = "rsi-contract-v1"
	v1 := ComputeContractHashV2(in)

	if v1 == "" || v2 == "" {
		t.Fatal("hash 为空")
	}
	if v1 == v2 {
		t.Fatal("v1 与 v2 算出相同 hash：旧契约会被当新契约复用")
	}
	if !strings.HasPrefix(v2, "sha256:") {
		t.Fatalf("v2 hash 格式不对: %q", v2)
	}
}

// ============================================================
// 2. 每个新纳入的字段都必须影响 hash
// ============================================================

// TestEveryV2FieldChangesHash 逐一改变每个 v2 新增字段，hash 必须变。
//
// 只测「负载变了 hash 变」是最容易的假绿：其余字段漏算时看不出来。
// 而漏算任何一项的后果都一样 —— 条件变了却复用旧结论。
func TestEveryV2FieldChangesHash(t *testing.T) {
	base := ComputeContractHashV2(v2Input())
	if base == "" {
		t.Fatal("基准 hash 为空")
	}

	cases := []struct {
		name   string
		mutate func(*ContractHashInputV2)
	}{
		{"候选 hash", func(in *ContractHashInputV2) { in.CandidateSnapshot.CandidateHash = "other" }},
		{"源码 hash", func(in *ContractHashInputV2) { in.CandidateSnapshot.SourceHash = "other" }},
		{"构建 hash", func(in *ContractHashInputV2) { in.CandidateSnapshot.BuildHash = "b-h" }},
		{"制品 hash", func(in *ContractHashInputV2) { in.CandidateSnapshot.ArtifactHash = "a-h" }},
		{"配置值", func(in *ContractHashInputV2) { in.Configuration["workers"] = 32 }},
		{"配置新增键", func(in *ContractHashInputV2) { in.Configuration["extra"] = true }},
		{"负载时长", func(in *ContractHashInputV2) { in.Workload.DurationSeconds = 120 }},
		{"负载预热", func(in *ContractHashInputV2) { in.Workload.WarmupSeconds = 30 }},
		{"负载并发", func(in *ContractHashInputV2) { in.Workload.Concurrency = 16 }},
		{"负载速率", func(in *ContractHashInputV2) { in.Workload.RequestRate = 200 }},
		{"负载 ID", func(in *ContractHashInputV2) { in.Workload.ID = "wl-2" }},
		{"正确性策略", func(in *ContractHashInputV2) { in.CorrectnessPolicyHash = "c2" }},
		{"预热策略", func(in *ContractHashInputV2) { in.WarmupPolicyHash = "w2" }},
		{"回滚策略", func(in *ContractHashInputV2) { in.RollbackPolicyHash = "r2" }},
		{"资源策略", func(in *ContractHashInputV2) { in.ResourcePolicyHash = "res2" }},
		{"Adapter ID", func(in *ContractHashInputV2) { in.AdapterID = "adapter-2" }},
		{"Adapter 版本", func(in *ContractHashInputV2) { in.AdapterVersion = "2.0.0" }},
		{"能力位 Build", func(in *ContractHashInputV2) {
			in.CapabilityProfile.Build = adapter.BuildMode("ARTIFACT")
		}},
		{"依赖 hash", func(in *ContractHashInputV2) { in.DependencyHash = "dep2" }},
		{"环境指纹", func(in *ContractHashInputV2) { in.EnvFingerprint = "env2" }},
		{"数据版本", func(in *ContractHashInputV2) { in.DatasetVersionHash = "ds2" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := v2Input()
			tc.mutate(&in)
			got := ComputeContractHashV2(in)
			if got == base {
				t.Fatalf("改了「%s」但 hash 没变（%s）：条件变了却会复用旧结论", tc.name, base)
			}
		})
	}
}

// ============================================================
// 3. 规范化：同一份契约必须算出同一个 hash
// ============================================================

// TestMapOrderDoesNotAffectHash 验证 map 插入顺序不影响 hash。
//
// 不规范化的话，同一份配置从不同代码路径构造（一个先设 workers
// 再设 batch，另一个相反）会算出不同 hash —— 缓存永不命中，
// 而报告上表现为「每次都重跑」，没人会怀疑是 hash 的问题。
func TestMapOrderDoesNotAffectHash(t *testing.T) {
	a := v2Input()
	a.Configuration = map[string]any{"workers": 16, "batch": 100, "extra": "x"}

	b := v2Input()
	b.Configuration = map[string]any{"extra": "x", "batch": 100, "workers": 16}

	if ComputeContractHashV2(a) != ComputeContractHashV2(b) {
		t.Fatal("map 插入顺序改变了 hash：同一份配置会被当成两个契约，缓存永不命中")
	}
}

// TestNilAndEmptyMapSameHash 验证 nil map 与空 map 等价。
func TestNilAndEmptyMapSameHash(t *testing.T) {
	a := v2Input()
	a.Configuration = nil
	b := v2Input()
	b.Configuration = map[string]any{}
	if ComputeContractHashV2(a) != ComputeContractHashV2(b) {
		t.Fatal("nil map 与空 map 算出不同 hash")
	}
}

// TestWhitespaceTrimmedInHash 验证字符串首尾空白被裁剪。
//
// 不裁剪的话，「prog-1」与「prog-1 」（从表单里多带一个空格）
// 会被当成两个程序，而它们的契约内容其实一样。
func TestWhitespaceTrimmedInHash(t *testing.T) {
	a := v2Input()
	a.ProgramID = "prog-1"
	a.EnvFingerprint = "env-h"

	b := v2Input()
	b.ProgramID = "  prog-1  "
	b.EnvFingerprint = "\tenv-h\n"

	if ComputeContractHashV2(a) != ComputeContractHashV2(b) {
		t.Fatal("首尾空白改变了 hash：表单里多打一个空格就换了一个契约")
	}
}

// TestFloatFormatIsStable 验证浮点值在不同表示下算出同一 hash。
//
// 16 与 16.0 在 JSON 里分别序列化成 16 与 16，但如果某处用了
// fmt.Sprintf("%f") 会变成 16.000000 —— 而这只在数值型配置上出现，
// 排查时极难联想到 hash 规范化。
func TestFloatFormatIsStable(t *testing.T) {
	a := v2Input()
	a.Configuration = map[string]any{"ratio": 0.5}

	b := v2Input()
	b.Configuration = map[string]any{"ratio": 0.50}

	if ComputeContractHashV2(a) != ComputeContractHashV2(b) {
		t.Fatal("浮点表示差异改变了 hash（0.5 vs 0.50）")
	}
}

// TestNaNAndInfRejected 验证 NaN / Inf 被拒绝计算。
//
// 不拒绝的话，NaN 序列化成 null，于是所有含 NaN 的契约
// 都算出同一个 hash —— 而它们的内容可能完全不同。
func TestNaNAndInfRejected(t *testing.T) {
	for _, v := range []any{nan(), posInf(), negInf()} {
		in := v2Input()
		in.Configuration = map[string]any{"bad": v}
		if got := ComputeContractHashV2(in); got != "" {
			t.Fatalf("含 %v 的配置未被拒绝（算出 %s）：NaN 序列化成 null 会让不同契约撞同一个 hash", v, got)
		}
	}
}

// ============================================================
// 4. 运行期信息绝不能进 hash
// ============================================================

// TestRuntimeInfoExcludedFromHash 验证 WorkerID / 时间戳 / 重试序号
// 等运行期信息不参与 hash。
//
// 这是 v2 最需要防的一处：这些字段「顺手」加进去后，同一个实验
// 每次跑都换 hash —— 缓存永远不命中，而表现只是「怎么老在重跑」。
// 反过来，把它们算进去还会让「同一实验条件」无法被识别。
func TestRuntimeInfoExcludedFromHash(t *testing.T) {
	// v2 的结构体里就不该有这些字段。用反射式的思路：直接确认
	// ContractHashInput 没有它们（编译期已保证），这里断言
	// 「同样的输入算两次 hash 完全相同」。
	in := v2Input()
	h1 := ComputeContractHashV2(in)
	h2 := ComputeContractHashV2(in)
	if h1 != h2 {
		t.Fatalf("同一输入两次 hash 不同: %s vs %s", h1, h2)
	}
	// 显式断言结构体不含运行期字段（加进来会破坏这条）
	if structHasField(in, "WorkerID") || structHasField(in, "LeaseID") ||
		structHasField(in, "StartedAt") || structHasField(in, "RetryNo") {
		t.Fatal("ContractHashInput 混入了运行期字段：同一个实验每次跑都会换 hash，缓存永不命中")
	}
}

// ============================================================
// 5. 缺关键字段时拒绝计算
// ============================================================

// TestMissingSchemaVersionRejected 验证缺 schema 版本拒绝计算。
//
// 没有版本前缀就分不清 v1 / v2 口径 —— 而两者算出的 hash
// 语义完全不同，混在一起会让「旧契约被当新契约」。
func TestMissingSchemaVersionRejected(t *testing.T) {
	in := v2Input()
	in.SchemaVersion = ""
	if got := ComputeContractHashV2(in); got != "" {
		t.Fatalf("缺 schema 版本仍算出 %s", got)
	}
}

// TestMissingEnvFingerprintRejected 验证缺环境指纹拒绝计算。
//
// 缺环境时「这次实验在什么环境跑的」无从回答，
// 而性能数字跨环境完全不可比。
func TestMissingEnvFingerprintRejected(t *testing.T) {
	in := v2Input()
	in.EnvFingerprint = ""
	if got := ComputeContractHashV2(in); got != "" {
		t.Fatalf("缺环境指纹仍算出 %s", got)
	}
}

// TestMissingAdapterVersionRejected 验证缺 Adapter 版本拒绝计算。
//
// 不同版本的 Adapter 采集口径可能不同，混用会让两批数据不可比。
func TestMissingAdapterVersionRejected(t *testing.T) {
	in := v2Input()
	in.AdapterVersion = ""
	if got := ComputeContractHashV2(in); got != "" {
		t.Fatalf("缺 Adapter 版本仍算出 %s", got)
	}
}

// ============================================================
// 测试辅助
// ============================================================

func nan() float64    { return math.NaN() }
func posInf() float64 { return math.Inf(1) }
func negInf() float64 { return math.Inf(-1) }

// structHasField 判断结构体是否有指定字段名（用反射，加字段会破坏不变量测试）。
func structHasField(v any, name string) bool {
	tp := reflect.TypeOf(v)
	for i := 0; i < tp.NumField(); i++ {
		if tp.Field(i).Name == name {
			return true
		}
	}
	return false
}

// TestIntegerVsFloatConfigSameHash 验证「配置写 16」与「配置写 16.0」
// 算出同一个 hash。
//
// 首次变异（去掉整数值统一）没被检出 —— 因为原测试用的 0.5 与 0.50
// 在 Go 里是同一个 float64 字面量，根本没覆盖 int-vs-float 这条路径。
//
// 真实场景里这条非常常见：JSON 解析出来的 16 是 float64，
// 而代码里直接写的 16 是 int。不统一的话，同一份配置从
// 「从文件读」和「从表单来」两条路径会算出两个契约 ——
// 缓存永不命中，而表现只是「怎么老在重跑」。
func TestIntegerVsFloatConfigSameHash(t *testing.T) {
	a := v2Input()
	a.Configuration = map[string]any{"workers": 16}

	b := v2Input()
	b.Configuration = map[string]any{"workers": float64(16)}

	if ComputeContractHashV2(a) != ComputeContractHashV2(b) {
		t.Fatal("int 16 与 float64 16 算出不同 hash：JSON 解析路径与直接赋值路径会得到两个契约")
	}
}

// TestFloatFormattingIsDeterministic 验证浮点格式化是确定且无损的。
//
// 关于 0.1+0.2 的一个陷阱（我一开始写错了）：
//
//	Go 里 `0.1 + 0.2` 是**常量表达式**，编译期按任意精度求值后
//	再舍入到 float64 —— 结果就是 0.3，不是 0.30000000000000004。
//	所以「用 0.1+0.2 验证精度区别」这条思路本身是错的，
//	写出来的断言会基于错误前提。
//
// 因此这里改为断言两件真正重要的事：
//   ① 同一值多次格式化结果完全一致（可复现）
//   ② 真正不同的值不会被截断成同一个 hash（用运行时算出的两个不同值）
func TestFloatFormattingIsDeterministic(t *testing.T) {
	a := v2Input()
	a.Configuration = map[string]any{"ratio": 1.0 / 3.0}
	if ComputeContractHashV2(a) != ComputeContractHashV2(a) {
		t.Fatal("同一输入两次算出不同 hash")
	}

	// 运行时相减得到两个**确实不同**的 float64（编译期无法折叠）
	b := v2Input()
	b.Configuration = map[string]any{"ratio": 1e-15}
	c := v2Input()
	c.Configuration = map[string]any{"ratio": 2e-15}

	if ComputeContractHashV2(b) == ComputeContractHashV2(c) {
		t.Fatal("1e-15 与 2e-15 算出相同 hash：浮点格式化截断了精度")
	}
}

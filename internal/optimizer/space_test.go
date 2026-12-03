package optimizer

import (
	"testing"

	"rsi-platform/internal/adapter"
)

func TestBuildSpace(t *testing.T) {
	schemas := []adapter.ParameterSchema{
		{Name: "workers", Type: "integer", Default: 4, Minimum: 1, Maximum: 64},
		{Name: "buffer_size", Type: "integer", Default: 0, Minimum: 0, Maximum: 1024},
		{Name: "mode", Type: "enum", Enum: []string{"naive", "fast"}, Default: "naive"},
	}
	space, err := BuildSpace(schemas)
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}
	if len(space.Parameters) != 3 {
		t.Fatalf("应有 3 个参数，实际 %d", len(space.Parameters))
	}
	w := space.Parameters[0]
	if w.Name != "workers" || w.Type != "integer" {
		t.Errorf("参数名/类型错误: %+v", w)
	}
	if w.Min != 1 || w.Max != 64 {
		t.Errorf("参数范围错误: min=%v max=%v", w.Min, w.Max)
	}
	m := space.Parameters[2]
	if m.Type != "enum" || len(m.Enum) != 2 {
		t.Errorf("枚举参数错误: %+v", m)
	}
}

func TestBuildSpaceEmpty(t *testing.T) {
	space, err := BuildSpace(nil)
	if err != nil {
		t.Fatalf("空 schema 不应报错: %v", err)
	}
	if len(space.Parameters) != 0 {
		t.Errorf("空 schema 应产生空空间")
	}
}

// TestBuildSpaceSkipsStringPolicyParams 钉住「string 参数不进搜索空间」。
//
// 真实事故（PR-B2 端到端真机验证发现）：js-demo 的 mode_flag 声明在程序配置里
// （"--mode"），而它是 string 类型。网格搜索按「默认值」提出候选时把 mode_flag 写成空串，
// ApplyConfiguration 覆盖后 serve 命令不再带 `--mode=serve`，容器立刻 exit=0 退出，
// **所有候选都被跳过** —— 症状是「serve 判定成立、基线正常、但一个候选都出不来」。
func TestBuildSpaceSkipsStringPolicyParams(t *testing.T) {
	schemas := []adapter.ParameterSchema{
		{Name: "workers", Type: "integer", Default: 4, Minimum: 1, Maximum: 64},
		{Name: "mode_flag", Type: "string"}, // 程序策略，不可调
		{Name: "entry", Type: "string"},     // 同上
		{Name: "jitless", Type: "boolean", Default: false},
	}
	space, err := BuildSpace(schemas)
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}
	if len(space.Parameters) != 2 {
		t.Fatalf("string 参数不应进入搜索空间（实际留下 %d 个: %+v）", len(space.Parameters), space.Parameters)
	}
	for _, p := range space.Parameters {
		if p.Type == "string" {
			t.Fatalf("搜索空间里仍有 string 参数 %q（候选会把它写成空串，抹掉程序策略）", p.Name)
		}
	}
}

// TestBuildSpaceCarriesParameterSemantics 守住「参数语义不许在转换层被丢掉」。
//
// 背景：候选是模型判断出来的，而模型判断的依据只有这些语义字段。历史实现只透传
// 名称/类型/范围/默认值，于是模型看到的是 `gc_interval(integer:0~10000000)` ——
// 一个 0 到一千万的整数，既不知道它在调什么，也不知道默认是 0（=交给 V8 自适应）。
// 结果就是模型倾向于「每个参数都填一个值」，把预算摊在与目标无关的参数上。
func TestBuildSpaceCarriesParameterSemantics(t *testing.T) {
	schemas := []adapter.ParameterSchema{
		{
			Name: "gc_interval", Type: "integer", Default: 0, Minimum: 0, Maximum: 10000000,
			Description: "强制 GC 间隔（分配次数；0 表示交给 V8 自适应）",
			Scope:       "runtime", Mutability: "static", Risk: "medium",
		},
		{
			Name: "workers", Type: "integer", Default: 4, Minimum: 1, Maximum: 128,
			Description: "worker 数", Scope: "env", Mutability: "dynamic", Risk: "low",
		},
	}
	space, err := BuildSpace(schemas)
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}
	if len(space.Parameters) != 2 {
		t.Fatalf("应有 2 个参数，实际 %d", len(space.Parameters))
	}
	got := space.Parameters[0]
	want := Parameter{
		Name: got.Name, Type: got.Type, Default: got.Default,
		Min: got.Min, Max: got.Max,
		Description: "强制 GC 间隔（分配次数；0 表示交给 V8 自适应）",
		Scope:       "runtime", Mutability: "static", Risk: "medium",
	}
	if got.Description != want.Description || got.Scope != want.Scope ||
		got.Mutability != want.Mutability || got.Risk != want.Risk {
		t.Fatalf("语义字段未透传：got %+v", got)
	}
	// 没有描述的参数必须保持空串（渲染层据此决定不加「 — 」尾巴）。
	if space.Parameters[1].Description != "worker 数" {
		t.Fatalf("第二个参数的描述丢失: %q", space.Parameters[1].Description)
	}
}

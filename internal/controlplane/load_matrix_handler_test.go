package controlplane

import (
	"net/http"
	"testing"
	"time"

	"rsi-platform/internal/benchmark"
)

// 本文件只保留**必须访问包内未导出符号**的负载矩阵用例（P1b）。
//
// 判据（p1b-design §3.1 J3，优先级最高）：用例依赖 programDef / programRecordFromDef /
// programDefFromRecord / loadDimensionsOf ⇒ 无法跨包，只能留。
//
// 其余用例已迁到 tests/controlplanewiring/load_matrix_handler_test.go：
//   - 它们只用导出的 NewProgramHandler + ProgramRequest + Registry.AdapterManifest /
//     ProgramInfo，且断言里出现具体领域 Adapter 的维度语义（J1 产品事实）。

// TestLoadMatrixPersistenceRoundTrip 验证矩阵能经 JSONB 快照往返（落库/回载不丢字段）。
//
// 往返与 Adapter ID 的取值无关：这里用一个中性 ID，避免把「持久化正确」与
// 「某个产品的维度长什么样」混在一条断言里。
func TestLoadMatrixPersistenceRoundTrip(t *testing.T) {
	def := programDef{
		ID:          "rt",
		Name:        "往返程序",
		Language:    "C++",
		AdapterID:   "svc-domain-adapter",
		Minimize:    []string{"cpu_used_pct"},
		ProgramType: "distributed",
		SourceType:  "docker",
		LoadMatrix: &benchmark.LoadMatrix{
			Strategy:   benchmark.StrategySampling,
			MaxCases:   6,
			Evaluation: benchmark.EvalWeightedMean,
			Cases: []benchmark.LoadCase{
				{Name: "a", Params: map[string]string{"bench_mode": "static"}, Weight: 0.6},
				{Name: "b", Params: map[string]string{"bench_mode": "compaction"}, Weight: 0.4},
			},
		},
	}
	rec, err := programRecordFromDef(def, nil, timeZeroForTest())
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.LoadMatrix) == 0 {
		t.Fatal("矩阵应被序列化进持久化实体")
	}
	back, _, err := programDefFromRecord(rec)
	if err != nil {
		t.Fatal(err)
	}
	if back.LoadMatrix == nil {
		t.Fatal("回载后矩阵不应丢失")
	}
	if back.LoadMatrix.Evaluation != benchmark.EvalWeightedMean {
		t.Fatalf("聚合方式丢失: %q", back.LoadMatrix.Evaluation)
	}
	if back.LoadMatrix.Strategy != benchmark.StrategySampling || back.LoadMatrix.MaxCases != 6 {
		t.Fatalf("策略/上限丢失: %+v", back.LoadMatrix)
	}
	if len(back.LoadMatrix.Cases) != 2 || back.LoadMatrix.Cases[0].Name != "a" {
		t.Fatalf("用例丢失: %+v", back.LoadMatrix.Cases)
	}
	if back.LoadMatrix.Cases[1].Params["bench_mode"] != "compaction" {
		t.Fatalf("维度取值丢失: %+v", back.LoadMatrix.Cases[1].Params)
	}
}

// TestLoadMatrixPersistenceEmpty 验证未配置矩阵时快照为空且回载为 nil（向后兼容）。
func TestLoadMatrixPersistenceEmpty(t *testing.T) {
	def := programDef{ID: "empty", Name: "无矩阵", Minimize: []string{"cpu_used_pct"}}
	rec, err := programRecordFromDef(def, nil, timeZeroForTest())
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.LoadMatrix) != 0 {
		t.Fatalf("未配置矩阵时快照应为空，实际 %+v", rec.LoadMatrix)
	}
	back, _, err := programDefFromRecord(rec)
	if err != nil {
		t.Fatal(err)
	}
	if back.LoadMatrix != nil {
		t.Fatalf("回载后应为 nil，实际 %+v", back.LoadMatrix)
	}
}

// TestLoadDimensionsOfUnknownAdapter 验证未注册 Adapter 不透出维度（前端据此隐藏表单）。
//
// loadDimensionsOf 是未导出函数（程序 DTO 组装的一部分），只能包内测。
// 两个分支都不关心 ID 的具体取值：一个验「查不到」，一个验「registry 为 nil」。
func TestLoadDimensionsOfUnknownAdapter(t *testing.T) {
	reg, _ := newProgramTestEnv(t)
	if got := loadDimensionsOf(reg.registry, "no-such-adapter"); got != nil {
		t.Fatalf("未注册 Adapter 应返回 nil，实际 %+v", got)
	}
	if got := loadDimensionsOf(nil, "svc-adapter"); got != nil {
		t.Fatalf("Registry 为空时应返回 nil，实际 %+v", got)
	}
}

// timeZeroForTest 返回一个固定时间，避免测试依赖当前时钟。
//
// 消费点：本文件的持久化往返用例（programRecordFromDef 的 createdAt 参数）。
func timeZeroForTest() time.Time {
	return time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
}

// TestProgramLoadMatrixGoAdapter 验证**语言 Adapter** 也能配置负载矩阵。
//
// 回归场景：Adapter 未声明 load_dimensions 时，提交 load_matrix 会被 400 拒绝
// （参数未在维度中声明）；此用例保证语言 Adapter 声明了 workers/size/buffer_size
// 之后可通过。桩集合的维度形状刻意与真实语言 Adapter 同构（5×3，buffer_size 非穷举），
// 因此「穷举 15 个用例」这条断言强度不变。
func TestProgramLoadMatrixGoAdapter(t *testing.T) {
	_, r := newProgramTestEnv(t)
	req := ProgramRequest{
		ID:        "mtx-lang",
		Name:      "语言矩阵程序",
		AdapterID: "go-adapter",
		Minimize:  []string{"cpu_seconds"},
		LoadMatrix: &benchmark.LoadMatrix{
			Strategy:   benchmark.StrategyCartesian,
			Evaluation: benchmark.EvalWeightedMean,
		},
	}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("语言 Adapter 程序带 load_matrix 应创建成功，实际 %d: %s", code, string(body))
	}
	p := decodeProgramDTO(t, body)
	if p.LoadMatrix == nil || len(p.LoadMatrix.Cases) == 0 {
		t.Fatalf("应生成非空用例: %+v", p.LoadMatrix)
	}
	if len(p.LoadDimensions) == 0 {
		t.Fatal("语言 Adapter 应透出负载维度")
	}
	// 每个参数名都必须来自声明的维度。
	declared := map[string]bool{}
	for _, d := range p.LoadDimensions {
		declared[d.Name] = true
	}
	for _, c := range p.LoadMatrix.Cases {
		if len(c.Params) == 0 {
			t.Fatalf("用例应带维度取值: %+v", c)
		}
		for key := range c.Params {
			if !declared[key] {
				t.Fatalf("用例参数 %q 未在维度声明中: %+v", key, declared)
			}
		}
	}
	// workers 5 个取值 × size 3 个取值 = 15（buffer_size 为固定维度）。
	if got := len(p.LoadMatrix.Cases); got != 15 {
		t.Fatalf("穷举维度 5x3 应生成 15 个用例，实际 %d", got)
	}
}

// TestProgramLoadMatrixSamplingBalanced 验证注册 API 上的采样同样不漏取值。
func TestProgramLoadMatrixSamplingBalanced(t *testing.T) {
	_, r := newProgramTestEnv(t)
	req := ProgramRequest{
		ID:        "mtx-sampling",
		Name:      "采样矩阵程序",
		AdapterID: "go-adapter",
		Minimize:  []string{"cpu_seconds"},
		LoadMatrix: &benchmark.LoadMatrix{
			Strategy:   benchmark.StrategySampling,
			MaxCases:   6,
			Evaluation: benchmark.EvalWorstCase,
		},
	}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("采样矩阵应创建成功，实际 %d: %s", code, string(body))
	}
	p := decodeProgramDTO(t, body)
	if len(p.LoadMatrix.Cases) != 6 {
		t.Fatalf("应采样 6 个用例，实际 %d", len(p.LoadMatrix.Cases))
	}
	counts := map[string]int{}
	for _, c := range p.LoadMatrix.Cases {
		counts[c.Params["workers"]]++
	}
	for _, d := range p.LoadDimensions {
		if d.Name != "workers" {
			continue
		}
		for _, v := range d.Values {
			if counts[v] == 0 {
				t.Fatalf("采样未覆盖 workers=%s，分布有偏: %v", v, counts)
			}
		}
	}
}

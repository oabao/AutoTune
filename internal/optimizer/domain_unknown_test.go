package optimizer

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件守住 N45-g：**「取值域未知」必须是一等状态**。
//
// # 缺陷（三张脸中的脸 1 与范围）
//
// StarRocks / Pulsar 这类「配置中心式」目标，参数只有 key→当前值，**没有边界**：
//
//	FE: `admin show frontend config` 只给 Key/Value/IsMutable
//	BE: /varz 只给 key=value
//
// 而 BuildSpace 用 `toFloat(s.Minimum)` 把「没有下界」压成 0，于是
//
//	Min=0, Max=0  ⇒  sampling span=0  ⇒  规则采样返回 Min = **0**
//
// 结果：StarRocks 一次 grid 搜索会把**发现到的全部数值参数（FE ~500 + BE ~700）
// 一起写成 0**，再经 apply 路径真的下发到集群。
//
// 为什么这不是「参数没生效」（N42/N46 那一族）：那些是保守失败（指标=基线 ⇒ 结论
// 「这个方向没用」）；这里写进集群的是**一个具体的错值**，而且会被当作正常候选
// 参加评价 —— 集群可能因为没有工作线程而不做压缩，报告却说「候选 A：VALID」。
//
// # 为什么不能靠 Min==Max==0 猜
//
// 根因就是 `toFloat(nil)==0`：它让「没有下界」与「下界是 0」不可区分。真正合法的
// 零宽取值域（Minimum=0, Maximum=0）是存在的，猜就是又造一条假依据。

// numericDomainlessSchemas 是 BE /varz 参数发现结果的真实形态：
// 有名字、有类型、有当前值（Default），**没有 Minimum / Maximum**，且全是数值。
func numericDomainlessSchemas() []adapter.ParameterSchema {
	return []adapter.ParameterSchema{
		{Name: "compaction_threads", Type: "integer", Default: "8", Description: "BE 配置", Scope: "be"},
		{Name: "storage_page_cache_limit", Type: "integer", Default: "4294967296", Description: "BE 配置", Scope: "be"},
		{Name: "max_connection_scheduler_threads_num", Type: "integer", Default: "4096", Description: "FE 配置", Scope: "fe"},
	}
}

// domainlessSchemas 在上面基础上加上 FE 配置里真实存在的开关维度（boolean）。
//
// 保留它是因为「修复不许矫枉过正」：boolean / enum 的取值由类型自身给出，
// 不该被「取值域未知」的判定连坐关掉（否则这类目标会从「写错值」变成「什么都不能调」）。
func domainlessSchemas() []adapter.ParameterSchema {
	return append(numericDomainlessSchemas(), adapter.ParameterSchema{
		Name: "enable_something", Type: "boolean", Default: "true", Description: "BE 配置", Scope: "be",
	})
}

// TestBuildSpaceMarksUnknownDomain 断言「有没有取值域」被显式记录，而不是压成 0。
//
// 这是本次修复的地基：没有这个状态位，下游只能拿 Min/Max 猜，而 Min 恒可能是
// 「被压成 0 的 nil」。
func TestBuildSpaceMarksUnknownDomain(t *testing.T) {
	space, err := BuildSpace([]adapter.ParameterSchema{
		{Name: "compaction_threads", Type: "integer", Default: "8"},
		{Name: "workers", Type: "integer", Default: 4, Minimum: 1, Maximum: 64},
		{Name: "buffer_size", Type: "integer", Default: 0, Minimum: 0, Maximum: 0}, // 合法的零宽取值域
	})
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}
	if len(space.Parameters) != 3 {
		t.Fatalf("应有 3 个参数，实际 %d", len(space.Parameters))
	}
	if space.Parameters[0].DomainKnown {
		t.Fatalf("没有 Maximum/Minimum 的参数必须标成「取值域未知」，实际 %+v", space.Parameters[0])
	}
	if !space.Parameters[1].DomainKnown {
		t.Fatalf("同时给了 Minimum/Maximum 的参数必须标成「取值域已知」，实际 %+v", space.Parameters[1])
	}
	// ★ 这一条是「不许用 Min==Max==0 猜」的反面：真实的零宽取值域必须被认出是**已知**。
	// 若用 Min==Max==0 判「未知」，这个参数会被误判成无边界（反向错误）。
	if !space.Parameters[2].DomainKnown {
		t.Fatalf("显式声明 0~0 是**已知**的零宽取值域，不得当成未知: %+v", space.Parameters[2])
	}
}

// TestRuleSamplingSkipsParametersWithoutDomain 断言规则采样不再把无边界参数写成 0。
//
// 缺陷复现：修复前 grid 与 random 都会给 compaction_threads 填 0。
func TestRuleSamplingSkipsParametersWithoutDomain(t *testing.T) {
	space, err := BuildSpace([]adapter.ParameterSchema{
		{Name: "compaction_threads", Type: "integer", Default: "8"},
		{Name: "workers", Type: "integer", Default: 4, Minimum: 1, Maximum: 8},
	})
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}
	for _, alg := range []string{SearchStrategyGrid, SearchStrategyRandom} {
		cfgs := NewSearcher(alg, 42).Propose(space, 4)
		if len(cfgs) == 0 {
			t.Fatalf("%s：空间里还有 workers 可采样，不应返回空", alg)
		}
		for i, cfg := range cfgs {
			v, ok := cfg["compaction_threads"]
			if ok {
				t.Fatalf("%s：第 %d 个候选把无边界参数写成了 %v（取值域未知就不许写出任何值，"+
					"更不许写 0 —— 那个值会被真的下发到集群）", alg, i, v)
			}
			if w, ok := cfg["workers"].(int); !ok || w < 1 || w > 8 {
				t.Fatalf("%s：第 %d 个候选的有边界参数应正常采样，实际 %v", alg, i, cfg["workers"])
			}
		}
	}
}

// TestRuleSamplingReturnsNoCandidateWhenAllDomainsUnknown 断言「全部跳过 ⇒ 返回空」。
//
// ★ 不许补 0，也不许返回 n 个空 map（空配置 == 基线，那不是候选）。
func TestRuleSamplingReturnsNoCandidateWhenAllDomainsUnknown(t *testing.T) {
	space, err := BuildSpace(numericDomainlessSchemas())
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}
	if len(SamplableParameters(space)) != 0 {
		t.Fatalf("这批参数里没有一个是「数值且有取值域」的，可采样参数应为 0，实际 %d",
			len(SamplableParameters(space)))
	}
	for _, alg := range []string{SearchStrategyGrid, SearchStrategyRandom} {
		cfgs := NewSearcher(alg, 42).Propose(space, 8)
		if len(cfgs) != 0 {
			t.Fatalf("%s：所有数值参数的取值域都未知时不得产出候选（不许用 0 填充），实际 %d 个: %v",
				alg, len(cfgs), cfgs)
		}
	}
}

// TestRuleSamplingKeepsTypeDefinedDimensions 断言修复没有矫枉过正。
//
// boolean 的两个取值与 enum 的候选值由**类型自身**给出，不需要取值域。若把「取值域未知」
// 的判定套到它们头上，一批「数值参数都没有边界」的目标会从「写入错值」变成
// 「一个维度都调不了」—— 那是把可用的搜索空间也一起关掉。
func TestRuleSamplingKeepsTypeDefinedDimensions(t *testing.T) {
	space, err := BuildSpace(domainlessSchemas())
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}
	samplable := SamplableParameters(space)
	if len(samplable) != 1 || samplable[0].Name != "enable_something" {
		t.Fatalf("只有 boolean 维度可采样，实际 %+v", samplable)
	}
	for _, alg := range []string{SearchStrategyGrid, SearchStrategyRandom} {
		cfgs := NewSearcher(alg, 42).Propose(space, 4)
		if len(cfgs) != 4 {
			t.Fatalf("%s：boolean 维度仍应产出 4 个候选，实际 %d 个", alg, len(cfgs))
		}
		for i, cfg := range cfgs {
			if len(cfg) != 1 {
				t.Fatalf("%s：第 %d 个候选只该含 boolean 维度（数值参数全都不可采样），实际 %v", alg, i, cfg)
			}
			if _, ok := cfg["enable_something"].(bool); !ok {
				t.Fatalf("%s：第 %d 个候选的 boolean 维度缺失或类型错误: %v", alg, i, cfg)
			}
		}
	}
}

// TestRuleSamplersDeclareDomainRequirement 断言两个规则采样器都声明了「必须有取值域」。
//
// 这条声明是「无模型 + domain 任务 ⇒ 在基线之前失败」的唯一开关：算法自己不说，
// 引擎就没有理由拒绝一个「空间里全是无边界参数」的任务，于是又回到「产出 0 个候选、
// 出空报告」。所以它必须被钉住，而不是作为实现细节存在。
func TestRuleSamplersDeclareDomainRequirement(t *testing.T) {
	for _, alg := range []string{SearchStrategyGrid, SearchStrategyRandom} {
		s := NewSearcher(alg, 1)
		d, ok := s.(DomainRequirement)
		if !ok {
			t.Fatalf("%s（%T）必须实现 DomainRequirement：否则引擎无法在基线之前拦住注定失败的路径", alg, s)
		}
		if !d.RequiresDomain() {
			t.Fatalf("%s 必须声明 RequiresDomain()=true（它除了 Min/Max 没有任何依据决定取值）", alg)
		}
	}
}

// TestSamplersDoNotRequireDomainForFixedCandidates 断言「自带候选的搜索器」不被这条校验误伤。
//
// fixedSearcher 不实现 DomainRequirement ⇒ 引擎不要求它的空间可采样。这条区分是必要的：
// 模型路径下候选由模型给出，参数没有取值域也照样能跑 —— 校验不能把它一起关掉。
func TestSamplersDoNotRequireDomainForFixedCandidates(t *testing.T) {
	if requiresDomain(fixedSearcher{}) {
		t.Fatal("自带候选的 Searcher 不应被要求「空间可采样」")
	}
	if !requiresDomain(NewSearcher(SearchStrategyGrid, 1)) {
		t.Fatal("grid 必须被要求「空间可采样」")
	}
}

// silentSearcher 是不产任何候选的搜索器（模拟注入的 Searcher 接线错误）。
type silentSearcher struct{}

func (silentSearcher) Propose(*SearchSpace, int) []map[string]interface{} { return nil }

// TestEngineRunFailsWhenSearcherProposesNothing 断言「一个候选都没生成」不许出空报告。
//
// 这一格与上面的取值域前置校验是**并列**关系（不是替代）：前置校验保证有可采样参数，
// 本格保证「可采样但一个候选都没出来」（注入的 Searcher 自己不出货）同样如实失败。
// 少了它，这条路径会回到「0 个候选、改善率全 0、状态 COMPLETED」的成功形状空报告。
func TestEngineRunFailsWhenSearcherProposesNothing(t *testing.T) {
	engine := NewEngine(&fakeAdapter{}, benchmark.NewEngineWithRounds(1), silentSearcher{},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45g-silent"})
	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
	if err == nil {
		t.Fatalf("一个候选都没生成时必须如实失败，实际产出报告（%d 个候选）: %+v",
			len(report.Candidates), report.Candidates)
	}
	if !strings.Contains(err.Error(), "没有产出任何候选") {
		t.Fatalf("失败原因必须说清「一个候选都没生成」，实际：%v", err)
	}
}

// domainlessAdapter 是「配置中心式目标」的适配器替身：只有 key→当前值，没有边界。
type domainlessAdapter struct {
	*fakeAdapter
}

func (a *domainlessAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Parameters: numericDomainlessSchemas()}, nil
}

// TestEngineRunFailsBeforeBaselineWhenNoDomainKnown 断言无模型 + domain 任务**如实失败**。
//
// # 为什么必须失败而不是出报告
//
// 规则化路径（runner.go 的「未启用模型，使用规则化搜索」）是**活的生产分支**，不是
// 降级路径。它走 optimizer.NewSearcher ⇒ 会对全部无边界参数写 0 ⇒ 真的下发到集群。
// 修复后这条路径在这些目标上产不出候选，那它就必须**明确失败**：产出一份
// 「0 个候选、Improvement 全 0」的报告是「成功形状的空报告」，本族已经禁了一路。
//
// # 为什么必须在采基线之前失败
//
// 基线是一次完整压测（StarRocks 上是真的打流量）。注定失败的路径先把基线跑完，
// 等于让用户白等一场压测再告诉他「跑不了」。
func TestEngineRunFailsBeforeBaselineWhenNoDomainKnown(t *testing.T) {
	ad := &domainlessAdapter{fakeAdapter: &fakeAdapter{}}
	engine := NewEngine(ad, benchmark.NewEngineWithRounds(1),
		NewSearcher(SearchStrategyGrid, 1),
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45g"})
	var stages []string
	engine.SetObserver(func(e Event) { stages = append(stages, e.Stage+"|"+e.Message) })

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "domainless", WorkDir: t.TempDir()})
	if err == nil {
		t.Fatalf("所有数值参数都没有取值域时规则采样必须如实失败，实际产出报告（%d 个候选）: %+v",
			len(report.Candidates), report.Candidates)
	}
	if !strings.Contains(err.Error(), "取值域") {
		t.Fatalf("失败原因必须指名「取值域未知」（用户才知道该去启用模型），实际：%v", err)
	}
	// 实测文案落一份到 -v 日志：这条文案是用户在这条路径上唯一能看到的解释。
	t.Logf("无模型 + 无取值域目标的实测失败文案：%v", err)
	if strings.Contains(strings.Join(stages, "\n"), "BASELINING") {
		t.Fatalf("必须在采基线之前失败（注定失败的路径不该先打一场压测），实际事件：\n%s",
			strings.Join(stages, "\n"))
	}
}

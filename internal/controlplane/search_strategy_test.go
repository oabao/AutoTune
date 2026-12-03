package controlplane

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// testGoalForStrategy 是构造任务用的最小合法目标（minimize 非空 + 预算 > 0）。
func testGoalForStrategy() Goal {
	return Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 4}
}

// TestCreateNormalizesSearchStrategy 验证入口层把搜索策略归一化并写进**内存态任务**。
//
// 归一化放在入口的理由：内存态、落库、重跑三处必须看到同一个值；
// 若各处各自解释字符串（"Random" / " random "），迟早出现「界面显示 random、落库是 grid」。
func TestCreateNormalizesSearchStrategy(t *testing.T) {
	reg := NewRegistry(t.TempDir(), t.TempDir())
	r := NewRunner(reg, nil, nil, nil)

	cases := []struct {
		sent string
		want string
	}{
		{sent: " Random ", want: optimizer.SearchStrategyRandom},
		{sent: "grid", want: optimizer.SearchStrategyGrid},
		{sent: "", want: optimizer.SearchStrategyAuto}, // 没选 = 交给策略进化
		{sent: "auto", want: optimizer.SearchStrategyAuto},
	}
	for _, c := range cases {
		task, err := r.Create(CreateTaskRequest{
			ProgramID: "go-demo", Goal: testGoalForStrategy(), SearchStrategy: c.sent, Rounds: 2,
		})
		if err != nil {
			t.Fatalf("Create(search_strategy=%q) 失败: %v", c.sent, err)
		}
		if task.SearchStrategy != c.want {
			t.Errorf("search_strategy %q 应归一化为 %q，实际 %q", c.sent, c.want, task.SearchStrategy)
		}
		if task.Rounds != 2 {
			t.Errorf("rounds 应原样记录 2，实际 %d", task.Rounds)
		}
	}

	// 未传轮次 → 记录实际会跑的默认轮数（不能让任务行显示 0 轮而实际跑 3 轮）。
	task, err := r.Create(CreateTaskRequest{ProgramID: "go-demo", Goal: testGoalForStrategy()})
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if task.Rounds != defaultOptimizationRounds {
		t.Errorf("未传 rounds 应记录默认值 %d，实际 %d", defaultOptimizationRounds, task.Rounds)
	}
}

// TestCreateRejectsUnknownSearchStrategy 验证非法策略直接拒绝。
//
// 静默回落 grid 正是这次要消灭的病（「用户选了但不生效」），
// 用一个静默回落去兜住脏值等于换个地方再犯一次：调用方会以为策略生效了。
func TestCreateRejectsUnknownSearchStrategy(t *testing.T) {
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	_, err := r.Create(CreateTaskRequest{
		ProgramID: "go-demo", Goal: testGoalForStrategy(), SearchStrategy: "tpe",
	})
	if err == nil {
		t.Fatal("未知搜索策略必须返回错误，不能静默当成 grid")
	}
	if !strings.Contains(err.Error(), "未知搜索策略") {
		t.Fatalf("错误信息应说明是搜索策略非法，实际: %v", err)
	}
}

// TestExecuteWiresSearchStrategyIntoAgentRunner 是「用户选择在 agent 路径失效」的接线守卫。
//
// 真机背景：execute() 的 agent 分支从未读过 req.SearchStrategy，
// 于是任务走 LLM 多 Agent 自回归时（正常情况）界面上的选择完全不生效，
// 走到规则兜底用的还是注册表 ACTIVE 策略，且没有任何提示。
//
// 与 rounds_wiring_test.go 同样用静态检查：execute() 需要 registry/adapter/benchmark/
// docker 假实现才能真跑，而这里要守的不变量极其简单稳定 —— **接线不能消失**。
// 行为层面的正确性由 agent 包的 TestUserSearchStrategyBeatsActiveStrategy /
// TestRuleFallbackUsesUserStrategy 保证。
//
// 匹配必须基于「剥掉注释后的源码」（mustContainGoCode）：
// 直接 strings.Contains 会被 `// DISABLED: ar.SetSearchStrategy(...)` 这种**注释掉的接线**
// 骗过 —— 而那正是接线失效最常见的方式（见 source_guard_test.go 的说明）。
func TestExecuteWiresSearchStrategyIntoAgentRunner(t *testing.T) {
	src, err := os.ReadFile("runner.go")
	if err != nil {
		t.Fatalf("读取 runner.go 失败: %v", err)
	}
	body := string(src)

	idx := strings.Index(body, "ar := agent.New(")
	if idx < 0 {
		t.Fatal("runner.go 里找不到 ar := agent.New(...)：execute 的结构可能已变化，请更新本守卫")
	}
	tail := body[idx:]
	if len(tail) > 2500 {
		tail = tail[:2500]
	}
	mustContainGoCode(t, tail, "ar.SetSearchStrategy(req.SearchStrategy)",
		"execute 必须把用户的搜索策略传给 agent Runner（ar.SetSearchStrategy(req.SearchStrategy)）。\n"+
			"漏了这一行，界面上的 Grid/Random 在 LLM 主路径上静默失效：\n"+
			"用户以为自己选了 random，实际兜底采样用的是注册表 ACTIVE 策略（或默认 grid）。")

	// 产出量上下限（每轮候选数 / 假设数）同样必须接线：不接的话，界面配的 3~5 条假设
	// 不会进提示词，模型偷懒也拦不住（提示词里还是写死的数字）。
	mustContainGoCode(t, tail, "ar.SetGenerationLimits(req.GenerationLimits)",
		"execute 必须把产出量上下限传给 agent Runner（ar.SetGenerationLimits(req.GenerationLimits)）。\n"+
			"漏了这一行，「每轮候选数 / 假设数」配置在 LLM 主路径上完全不生效，且不会有任何提示。")

	// 三条接线还必须**接在正确的位置**：全都落在 ar.Run(goal, actx) 之前。
	// 写在 Run 之后等于没接（Run 已经跑完），而纯存在性检查对「挪到错误位置」无能为力。
	mustContainGoCodeInOrder(t, body, []string{
		"ar.SetRounds(rounds)",
		"ar.SetSearchStrategy(req.SearchStrategy)",
		"ar.SetGenerationLimits(req.GenerationLimits)",
		"ar.Run(goal, actx)",
	}, "execute 的接线必须落在 ar.Run(goal, actx) 之前（接线区在 Run 之后等于没接）")

	// 无模型（规则化 Engine）路径也要按同一优先级解析，不能各写一套判断。
	mustContainGoCode(t, body, "optimizer.ResolveSearchStrategy(req.SearchStrategy",
		"规则化路径必须用 optimizer.ResolveSearchStrategy 解析算法（与 agent 路径共用优先级实现）")
	// 反向检查也必须基于剥注释后的源码：否则将来某条注释里出现这段文字就会**误报失败**。
	// （方向上是「宁可误报也不静默放行」，但既然已有 stripGoComments，就没有理由不统一。）
	if strings.Contains(stripGoComments(body), `if req.SearchStrategy == "random"`) {
		t.Fatal("规则化路径不应再手写 req.SearchStrategy == \"random\" 判断（会与 agent 路径的优先级分叉）")
	}
}

// TestRerunCarriesRunParams 守「一键重跑不会丢掉用户参数」。
//
// 这些值此前不落库，重跑时从任务行重建请求必然拿不到，于是静默换回 grid + 3 轮 + 默认产出量：
// 用户以为在复现同一个实验，实际跑的是另一个配置，两次结果差异无迹可寻。
//
// 匹配前先剥注释（见 source_guard_test.go）：否则把接线注释掉也能通过。
func TestRerunCarriesRunParams(t *testing.T) {
	src, err := os.ReadFile("runner.go")
	if err != nil {
		t.Fatalf("读取 runner.go 失败: %v", err)
	}
	body := stripGoComments(string(src))

	idx := strings.Index(body, "func (r *Runner) Rerun(")
	if idx < 0 {
		t.Fatal("runner.go 里找不到 Rerun，请更新本守卫")
	}
	tail := body[idx:]
	end := strings.Index(tail, "\n}\n")
	if end < 0 {
		t.Fatal("无法定位 Rerun 函数结束位置")
	}
	fn := tail[:end]

	for _, want := range []string{
		`SearchStrategy:\s+old\.SearchStrategy`,
		`Rounds:\s+old\.Rounds`,
		`req\.GenerationLimits\s*=\s*\*old\.GenerationLimits`,
	} {
		// 用正则容忍 gofmt 的对齐（结构体字面量里字段名后的空白数量不稳定）。
		if !regexp.MustCompile(want).MatchString(fn) {
			t.Fatalf("Rerun 必须在新建请求里带上原任务的运行参数（缺 %q）：\n%s", want, fn)
		}
	}

	// 持续跑任务同样要沿用（检查点里的结果是在旧参数下产生的）。
	if !regexp.MustCompile(`SearchStrategy:\s+task\.SearchStrategy`).MatchString(body) {
		t.Fatal("ResumeTask 必须沿用原任务的搜索策略（SearchStrategy: task.SearchStrategy）")
	}
	if !regexp.MustCompile(`req\.GenerationLimits\s*=\s*\*task\.GenerationLimits`).MatchString(body) {
		t.Fatal("ResumeTask 必须沿用原任务的产出量上下限（req.GenerationLimits = *task.GenerationLimits）")
	}
}

// TestSaveTaskRunParamsRoundTrip 走真实 PostgreSQL：运行参数写进去、能读回来。
//
// 覆盖三条读路径：任务行（Rerun 重建请求用）、历史任务 DTO（页面对外展示用）、
// SaveTask 整体 upsert（启动恢复/外部补偿用，别把这两列覆盖成零值）。
func TestSaveTaskRunParamsRoundTrip(t *testing.T) {
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	p := NewPersister(repo)

	task := model.NewTask("org_t", "prj_t", "prg_t", "pvr_t", "goal_t", "wl_t", "cc_t", "运行参数回环任务")
	if err := repo.Create(task); err != nil {
		t.Fatalf("任务落库失败: %v", err)
	}
	if err := p.SaveTaskRunParams(task.ID, optimizer.SearchStrategyRandom, 2,
		optimizer.GenerationLimits{CandidatesPerRoundMin: 3, CandidatesPerRoundMax: 6, HypothesesMin: 2, HypothesesMax: 5}); err != nil {
		t.Fatalf("SaveTaskRunParams 失败: %v", err)
	}

	row, err := p.GetTaskRow(task.ID)
	if err != nil {
		t.Fatalf("GetTaskRow 失败: %v", err)
	}
	if row.SearchStrategy != optimizer.SearchStrategyRandom || row.Rounds != 2 {
		t.Fatalf("任务行应存 search_strategy=random / rounds=2，实际 %q / %d", row.SearchStrategy, row.Rounds)
	}
	if row.CandidatesPerRoundMin != 3 || row.CandidatesPerRoundMax != 6 || row.HypothesesMin != 2 || row.HypothesesMax != 5 {
		t.Fatalf("任务行应存产出量上下限 3/6/2/5，实际 %d/%d/%d/%d",
			row.CandidatesPerRoundMin, row.CandidatesPerRoundMax, row.HypothesesMin, row.HypothesesMax)
	}

	hist, err := p.GetHistoricalTask(task.ID)
	if err != nil {
		t.Fatalf("GetHistoricalTask 失败: %v", err)
	}
	if hist.SearchStrategy != optimizer.SearchStrategyRandom {
		t.Fatalf("历史任务 DTO 应回填 search_strategy=random，实际 %q", hist.SearchStrategy)
	}
	if hist.Rounds != 2 {
		t.Fatalf("历史任务 DTO 应回填 rounds=2，实际 %d", hist.Rounds)
	}
	// 不回填的后果：页面看不到、Rerun/ResumeTask 也拿不到，重跑会静默换默认配置。
	if hist.GenerationLimits == nil {
		t.Fatal("历史任务 DTO 必须回填产出量上下限（nil 会让重跑静默回到默认值）")
	}
	if hist.GenerationLimits.CandidatesPerRoundMin != 3 || hist.GenerationLimits.HypothesesMax != 5 {
		t.Fatalf("历史任务 DTO 回填的产出量上下限不对：%+v", *hist.GenerationLimits)
	}

	// SaveTask 整体 upsert 不能把这些列刷成零值（否则启动恢复后再重跑又丢参数）。
	row.Rounds = 5
	row.SearchStrategy = optimizer.SearchStrategyGrid
	row.CandidatesPerRoundMin = 4
	row.CandidatesPerRoundMax = 9
	row.HypothesesMin = 3
	row.HypothesesMax = 6
	if err := p.SaveTask(row); err != nil {
		t.Fatalf("SaveTask 失败: %v", err)
	}
	again, err := p.GetTaskRow(task.ID)
	if err != nil {
		t.Fatalf("GetTaskRow(again) 失败: %v", err)
	}
	if again.SearchStrategy != optimizer.SearchStrategyGrid || again.Rounds != 5 {
		t.Fatalf("SaveTask 应覆盖运行参数为 grid / 5，实际 %q / %d", again.SearchStrategy, again.Rounds)
	}
	if again.CandidatesPerRoundMin != 4 || again.HypothesesMax != 6 {
		t.Fatalf("SaveTask 应覆盖产出量上下限，实际 %d/%d/%d/%d",
			again.CandidatesPerRoundMin, again.CandidatesPerRoundMax, again.HypothesesMin, again.HypothesesMax)
	}
}

// TestCreateNormalizesGenerationLimits 验证入口把「未配置」填成默认值并写进内存态任务。
//
// 为什么必须在入口归一化一次：内存态、落库、重跑、agent 执行四处都读这份配置。
// 各处各自解释 0（「0 是不是等于没配？」）迟早出现「界面显示 2~8、实际跑 0~0」。
func TestCreateNormalizesGenerationLimits(t *testing.T) {
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)

	task, err := r.Create(CreateTaskRequest{ProgramID: "go-demo", Goal: testGoalForStrategy()})
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if task.GenerationLimits == nil {
		t.Fatal("任务必须带产出量配置（未配置时应填默认值，而不是 nil）")
	}
	if *task.GenerationLimits != optimizer.DefaultGenerationLimits() {
		t.Fatalf("未配置时应为默认值 %+v，实际 %+v", optimizer.DefaultGenerationLimits(), *task.GenerationLimits)
	}

	// 部分配置只补缺省字段，显式给的值原样保留。
	task2, err := r.Create(CreateTaskRequest{
		ProgramID: "go-demo", Goal: testGoalForStrategy(),
		GenerationLimits: optimizer.GenerationLimits{CandidatesPerRoundMin: 3, HypothesesMax: 6},
	})
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	want := optimizer.GenerationLimits{CandidatesPerRoundMin: 3, CandidatesPerRoundMax: 8, HypothesesMin: 2, HypothesesMax: 6}
	if *task2.GenerationLimits != want {
		t.Fatalf("部分配置应只补缺省字段，期望 %+v，实际 %+v", want, *task2.GenerationLimits)
	}
}

// TestCreateRejectsInvalidGenerationLimits 验证非法配置在入口被拒绝（不静默纠正）。
//
// 四种都必须报错：下限 > 上限（自相矛盾）、负数、超过硬上限。
// 静默交换/截断会让用户以为「我配的那组数生效了」，而实际跑的是另一组 ——
// 与搜索策略那次「用户选了但不生效」属于同一类缺陷（AGENTS.md 第 9 条）。
func TestCreateRejectsInvalidGenerationLimits(t *testing.T) {
	cases := []struct {
		name  string
		lim   optimizer.GenerationLimits
		words string
	}{
		{"候选下限大于上限", optimizer.GenerationLimits{CandidatesPerRoundMin: 8, CandidatesPerRoundMax: 2}, "下限"},
		{"假设下限大于上限", optimizer.GenerationLimits{HypothesesMin: 6, HypothesesMax: 3}, "下限"},
		{"负数", optimizer.GenerationLimits{HypothesesMin: -1}, "不能为负数"},
		{"超过硬上限", optimizer.GenerationLimits{CandidatesPerRoundMax: 200}, "超过允许的最大值"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
			_, err := r.Create(CreateTaskRequest{
				ProgramID: "go-demo", Goal: testGoalForStrategy(), GenerationLimits: c.lim,
			})
			if err == nil {
				t.Fatal("非法配置必须被拒绝，实际创建成功")
			}
			if !strings.Contains(err.Error(), c.words) {
				t.Fatalf("错误信息应包含 %q（说清哪一项不合法），实际: %v", c.words, err)
			}
		})
	}
}

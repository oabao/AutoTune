package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
)

// 本文件是「模型偷懒」的验收：假设数与每轮候选数的下限/上限配置是否真的起作用。
//
// 背景（客户反馈的原话是「避免模型偷懒」）：改之前提示词里写死「请提出 2~4 条假设」，
// 事后校验只有「不能为空」；候选那边把 n 传给模型，但模型只返回 1 个也算合格
// （nonEmptyConfigs 只看 len>0）。于是模型返回「最省事但仍合法」的 1 条/1 个时，
// 平台既不补、也不重试、也不提示 —— 用户配的预算和产出量全部落空，且无从察觉。
//
// 验收口径刻意选「用户能感知的东西」：模型被调了几次、实际测了几个候选、
// 事件里说清了什么。不看私有字段，避免「字段设了但没人读」也能通过。

// modelStub 是可配置产出的模型桩：按 system prompt 里的角色返回指定条数，
// 并记录每次调用的 user 原文（用来断言「提示词里的数字来自配置」）。
type modelStub struct {
	mu          sync.Mutex
	hypotheses  int
	candidates  int
	hypAsk      []string
	candAsk     []string
	hypothesisN int
	candidateN  int
	candSeq     int
}

// resolver 起一个 httptest 服务并包装成 llm.Resolver（与 multiShapeLLM 同一路子）。
func (s *modelStub) resolver(t *testing.T) llm.Resolver {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		sys, user := "", ""
		for _, m := range req.Messages {
			switch m.Role {
			case "system":
				sys = m.Content
			case "user":
				user = m.Content
			}
		}

		var content string
		switch {
		case strings.Contains(sys, "Hypothesis Agent"):
			s.mu.Lock()
			s.hypothesisN++
			s.hypAsk = append(s.hypAsk, user)
			n := s.hypotheses
			s.mu.Unlock()
			items := make([]map[string]string, 0, n)
			for i := 0; i < n; i++ {
				items = append(items, map[string]string{
					"hypothesis": fmt.Sprintf("假设%d", i+1), "reasoning": "r", "confidence": "high",
					"expected": "e", "risk": "r", "verification": "v",
				})
			}
			b, _ := json.Marshal(map[string]interface{}{"hypotheses": items})
			content = string(b)
		case strings.Contains(sys, "Optimizer Agent"):
			s.mu.Lock()
			s.candidateN++
			s.candAsk = append(s.candAsk, user)
			n := s.candidates
			base := s.candSeq
			s.candSeq += n
			s.mu.Unlock()
			items := make([]map[string]interface{}, 0, n)
			for i := 0; i < n; i++ {
				// 每次调用给**不同**的 workers（从 8 往下取）：相同配置会在 Run 里按
				// 「已测」被跳过，那样就测不出「到底生成/补足了几个」。从高往低取值是为了
				// 避开规则采样补足时从低端（1、2、3…）取的点。
				workers := 8 - (base+i)%8
				items = append(items, map[string]interface{}{
					"config":          map[string]interface{}{"workers": workers},
					"rationale":       "r",
					"expected_impact": "e",
					"risk":            "r",
					"verification":    "v",
				})
			}
			b, _ := json.Marshal(map[string]interface{}{"candidates": items})
			content = string(b)
		default:
			content = `{"findings":[{"finding_id":"f1","type":"latency_high","metric":"latency_ms","observation":"o","evidence":"e","confidence":0.8}]}`
		}
		resp, _ := json.Marshal(map[string]interface{}{
			"choices": []map[string]interface{}{{"message": map[string]string{"role": "assistant", "content": content}}},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	}))
	t.Cleanup(srv.Close)
	return llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: srv.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})
}

// runLimitCase 用指定预算/轮数跑一次完整 Run，返回报告、事件流与适配器（取实际应用次数）。
func runLimitCase(t *testing.T, stub *modelStub, budget, rounds int, limits *optimizer.GenerationLimits) (*optimizer.Report, []string, *flakyAdapter, error) {
	t.Helper()
	ad := &flakyAdapter{}
	r := New(stub.resolver(t), ad, benchmark.NewEngineWithRounds(1), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-limits"})
	r.SetTaskID("task-limits")
	r.SetRounds(rounds)
	if limits != nil {
		r.SetGenerationLimits(*limits)
	}
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Message) })

	actx := &adapter.Context{ProgramID: "fake", TaskID: "task-limits", WorkDir: t.TempDir()}
	report, err := r.Run(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: budget}, actx)
	return report, events, ad, err
}

// countEvents 统计包含 needle 的事件条数。
func countEvents(events []string, needle string) int {
	n := 0
	for _, e := range events {
		if strings.Contains(e, needle) {
			n++
		}
	}
	return n
}

// TestHypothesisPromptUsesConfiguredLimits 钉住「提示词里的数量来自配置，不是写死的」。
//
// 破坏方式：把 prompt 里的数字改回写死的 2~4，本用例立刻红（断言里显式排除 "2~4 条"）。
func TestHypothesisPromptUsesConfiguredLimits(t *testing.T) {
	stub := &modelStub{hypotheses: 4, candidates: 2}
	limits := optimizer.GenerationLimits{
		CandidatesPerRoundMin: 2, CandidatesPerRoundMax: 4, HypothesesMin: 3, HypothesesMax: 5,
	}
	report, _, _, err := runLimitCase(t, stub, 4, 2, &limits)
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if report == nil {
		t.Fatal("应产出报告")
	}
	if len(stub.hypAsk) == 0 || len(stub.candAsk) == 0 {
		t.Fatalf("假设/候选环节都应调用模型，实际假设 %d 次、候选 %d 次", len(stub.hypAsk), len(stub.candAsk))
	}

	ask := stub.hypAsk[0]
	if !strings.Contains(ask, "3~5 条") {
		t.Fatalf("假设提示词应使用配置的 3~5 条，实际：\n%s", ask)
	}
	if strings.Contains(ask, "2~4 条") {
		t.Fatalf("假设提示词里仍有写死的 2~4 条（配置没被读到）：\n%s", ask)
	}

	// 候选提示词同样要带「本轮要几个、少于几个算未完成」。
	candAsk := stub.candAsk[0]
	if !strings.Contains(candAsk, "少于 2 个视为未完成") {
		t.Fatalf("候选提示词应带上本轮数量下限，实际：\n%s", candAsk)
	}
}

// TestLazyHypothesesAreRetriedOnceThenReported 钉住假设「少于下限」的处理策略：
// **重试一次**（不补足 —— 平台不编造分析结论），仍不足则明确告知并继续。
//
// 破坏方式：去掉重试 → hypothesisN 变成 1，红。
func TestLazyHypothesesAreRetriedOnceThenReported(t *testing.T) {
	stub := &modelStub{hypotheses: 1, candidates: 2} // 模型永远只给 1 条
	limits := optimizer.GenerationLimits{HypothesesMin: 3, HypothesesMax: 5}
	_, events, _, err := runLimitCase(t, stub, 4, 2, &limits)
	if err != nil {
		t.Fatalf("Run 不应整体失败（假设条数不足不是致命错误）：%v", err)
	}

	if stub.hypothesisN != 2 {
		t.Fatalf("首批只有 1 条时应再要一次（共 2 次调用），实际 %d 次：\n%s",
			stub.hypothesisN, strings.Join(events, "\n"))
	}
	if !strings.Contains(stub.hypAsk[1], "上一次你只给出了 1 条") {
		t.Fatalf("重试的提示词必须说明上次给了几条，否则模型会重复同样的输出：\n%s", stub.hypAsk[1])
	}
	if countEvents(events, "模型偷懒") != 1 {
		t.Fatalf("必须 emit 一条「模型偷懒」事件（不许静默放过低于下限的产出）：\n%s", strings.Join(events, "\n"))
	}
	if !containsEvent(events, "重试后仍只有 1 条假设") {
		t.Fatalf("重试后仍不足时必须说清「仍不足、按实际条数继续」：\n%s", strings.Join(events, "\n"))
	}
	// 不补足：假设不能由平台编造，事件里必须说清这一点。
	if !containsEvent(events, "不会代模型编造假设") {
		t.Fatalf("事件应说明平台不会代模型编造假设（否则用户会以为少的那两条被补了）：\n%s", strings.Join(events, "\n"))
	}
}

// TestLazyCandidatesAreFilledToFloorWithEvent 钉住候选「少于下限」的处理策略：
// **用规则采样补足**（与模型不可用时的兜底通道同一机制），并 emit 说明补了几个。
//
// 这里不显式配 GenerationLimits，顺带验证「默认值也能拦住只给 1 个」。
// 破坏方式：去掉补齐 → 报告里只有 2 个候选（每轮 1 个 × 2 轮），红。
func TestLazyCandidatesAreFilledToFloorWithEvent(t *testing.T) {
	stub := &modelStub{hypotheses: 2, candidates: 1} // 模型每轮只给 1 个候选
	report, events, ad, err := runLimitCase(t, stub, 6, 2, nil)
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}

	// 默认配置：每轮下限 2 个。2 轮 × 2 个 = 4 个候选被真正测过。
	if report == nil || len(report.Candidates) != 4 {
		got := 0
		if report != nil {
			got = len(report.Candidates)
		}
		t.Fatalf("每轮应补足到下限 2 个（2 轮共 4 个候选），实际 %d 个（应用 %d 次）\n事件：\n%s",
			got, ad.applyCalls, strings.Join(events, "\n"))
	}
	if countEvents(events, "模型偷懒") != 2 {
		t.Fatalf("每轮少给候选都要 emit 一条「模型偷懒」，实际 %d 条：\n%s",
			countEvents(events, "模型偷懒"), strings.Join(events, "\n"))
	}
	if !containsEvent(events, "已用规则采样（grid）补足") {
		t.Fatalf("必须说清用哪种算法补足、补了几个：\n%s", strings.Join(events, "\n"))
	}
	if !containsEvent(events, "不会被直接采纳") {
		t.Fatalf("必须说明补足的候选仍要走完整实验与评价（否则会被误解为平台替模型下了结论）：\n%s", strings.Join(events, "\n"))
	}
}

// TestExcessCandidatesAreTruncated 钉住上限：模型超量返回时按「本轮应测数」截断。
//
// 为什么这条重要：Run 的候选循环内部不再检查剩余预算，模型一次返回 50 个就会把
// 「最多跑 N 次实验」这条承诺顶穿。
//
// 破坏方式：去掉截断 → 报告里 4 个候选（预算只有 2），红。
func TestExcessCandidatesAreTruncated(t *testing.T) {
	stub := &modelStub{hypotheses: 2, candidates: 4}
	report, events, _, err := runLimitCase(t, stub, 2, 1, nil)
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if report == nil || len(report.Candidates) != 2 {
		got := 0
		if report != nil {
			got = len(report.Candidates)
		}
		t.Fatalf("预算 2 时本轮最多测 2 个候选，实际测了 %d 个\n事件：\n%s", got, strings.Join(events, "\n"))
	}
	if !containsEvent(events, "已截断") {
		t.Fatalf("截断候选必须说明（否则用户会以为模型给的 4 个都测了）：\n%s", strings.Join(events, "\n"))
	}
}

// TestCandidateFloorIsCappedByRemainingBudget 守住「补足不能顶穿预算」。
//
// 预算 3、轮数 2：首轮 2 个（模型 1 + 补 1），次轮只剩 1 个预算 —— 此时下限必须被
// 剩余预算夹到 1，不能再补一个把总实验数变成 4。
//
// 破坏方式：让 CandidateFloor 直接返回配置下限（不 min(want)）→ 次轮会补出第 4 个候选。
func TestCandidateFloorIsCappedByRemainingBudget(t *testing.T) {
	stub := &modelStub{hypotheses: 2, candidates: 1}
	report, events, _, err := runLimitCase(t, stub, 3, 2, nil)
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if report == nil || len(report.Candidates) != 3 {
		got := 0
		if report != nil {
			got = len(report.Candidates)
		}
		t.Fatalf("实验预算 3 时最多测 3 个候选，实际 %d 个\n事件：\n%s", got, strings.Join(events, "\n"))
	}
	// 只有首轮该报「模型偷懒」：次轮只剩 1 个预算，要求 2 个候选是无意义的要求。
	if countEvents(events, "模型偷懒") != 1 {
		t.Fatalf("次轮预算只剩 1 个时不应再报「模型偷懒」（下限应被剩余预算夹住），实际 %d 条：\n%s",
			countEvents(events, "模型偷懒"), strings.Join(events, "\n"))
	}
}

// TestExcessHypothesesAreTruncated 钉住假设上限：超量时截断并说明。
//
// 破坏方式：去掉截断 → 「假设[」事件出现 6 次，红。
func TestExcessHypothesesAreTruncated(t *testing.T) {
	stub := &modelStub{hypotheses: 6, candidates: 1}
	limits := optimizer.GenerationLimits{HypothesesMin: 2, HypothesesMax: 3}
	_, events, _, err := runLimitCase(t, stub, 2, 1, &limits)
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if got := countEvents(events, "假设["); got != 3 {
		t.Fatalf("假设上限 3 条，实际进入后续流程 %d 条\n事件：\n%s", got, strings.Join(events, "\n"))
	}
	if !containsEvent(events, "超过配置上限 3 条") {
		t.Fatalf("截断假设必须说明：\n%s", strings.Join(events, "\n"))
	}
}

// TestGenerationLimitSummaryIsEmitted 守住「生效的配置必须自报」。
//
// 用户配了每轮 3~6 个 / 假设 2~3 条，若事件流里没有任何一行说「这次按什么配置跑」，
// 他唯一能确认配置生效的方式是数实验条数 —— 这正是本轮要消灭的「说不清」。
func TestGenerationLimitSummaryIsEmitted(t *testing.T) {
	stub := &modelStub{hypotheses: 2, candidates: 2}
	limits := optimizer.GenerationLimits{
		CandidatesPerRoundMin: 3, CandidatesPerRoundMax: 6, HypothesesMin: 2, HypothesesMax: 3,
	}
	_, events, _, err := runLimitCase(t, stub, 6, 2, &limits)
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if !containsEvent(events, "模型产出量配置：每轮候选 3~6 个、假设 2~3 条") {
		t.Fatalf("必须 emit 一条生效配置的说明：\n%s", strings.Join(events, "\n"))
	}
}

// TestBudgetCannotBeConsumedWarns 守住「每轮上限 × 轮数 < 总预算」必须提前告知。
//
// 这是新增「每轮上限」带来的新可能：上限 2 个 × 2 轮 = 4 < 预算 10，
// 任务最多只会测 4 个候选。不提前说的话，用户只会看到「预算 10、实际 4 个」。
func TestBudgetCannotBeConsumedWarns(t *testing.T) {
	stub := &modelStub{hypotheses: 2, candidates: 2}
	limits := optimizer.GenerationLimits{CandidatesPerRoundMin: 1, CandidatesPerRoundMax: 2}
	_, events, _, err := runLimitCase(t, stub, 10, 2, &limits)
	if err != nil {
		t.Fatalf("Run 失败: %v", err)
	}
	if !containsEvent(events, "配置与预算冲突") {
		t.Fatalf("每轮上限 × 轮数 < 总预算时必须提前说明：\n%s", strings.Join(events, "\n"))
	}
}

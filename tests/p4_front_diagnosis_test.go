package e2e

// 本文件钉住 `frontDiagnosis`（`p4_e2e_test.go`）的**每一个方向**，包括「不许假红」那一侧。
//
// # 为什么要单独一个文件（P1-fix review）
//
// 第一版把三态断言内联在 `TestP4EndToEndOptimization` 里，其中一条是：
//
//	if promising == 0 { t.Errorf("前沿为空且有候选已达统计定论 ⇒ 前沿筛选漏了候选") }
//
// 两处错，都会**假红**：
//
//	① 用 `promising == 0` 当「已有统计定论」的代理 —— 前者只说明「没有未决」；
//	② 漏了资格剥夺的守卫 —— 「全候选 VALID 但全被剥夺 ⇒ 前沿空、promising=0、disq=10」
//	   是完全合法的终局（归 T06 那格），却会被报成「漏筛」，归因指向错误的方向。
//
// 这两种错都极难靠 e2e 撞到（要稳定构造出某个分类分布），所以判据抽成纯函数、
// 用手搓 report 穷举。断言强度不变：真正「有定论却没进前沿」照样红。

import (
	"strings"
	"testing"

	"rsi-platform/internal/optimizer"
)

// TestFrontDiagnosis 逐方向断言「前沿为空」的归因判定。
func TestFrontDiagnosis(t *testing.T) {
	cases := []struct {
		name         string
		report       *optimizer.Report
		wantFatal    string // 非空 = 期望 fatal 文案里含这个子串
		wantProblems []string
		wantClean    bool // 期望既无 fatal 也无 problems
	}{
		{
			name: "前沿非空：什么都不判（正常程序必须零噪音）",
			report: &optimizer.Report{
				ParetoFront:         []*optimizer.EvaluatedCandidate{{}},
				ClassificationCount: map[string]int{optimizer.ClassParetoOptimal: 1},
				Improvement:         map[string]float64{"cpu": 0.4},
			},
			wantClean: true,
		},
		{
			name: "空前沿 + 有未决：可归因（这正是 P1-fix 要放行的那一格）",
			report: &optimizer.Report{
				ClassificationCount: map[string]int{optimizer.ClassPromising: 12, optimizer.ClassRegression: 8},
				Improvement:         map[string]float64{"cpu": 0, "mem": 0},
			},
			wantClean: true,
		},
		{
			name: "空前沿 + 有剥夺：可归因（T06 全剥夺，归因在资格侧）",
			report: &optimizer.Report{
				ClassificationCount:        map[string]int{optimizer.ClassValid: 10},
				QualificationsDisqualified: 10,
				Improvement:                map[string]float64{"cpu": 0},
			},
			// ★ 这个是「不许假红」的方向：第一版会在这里报「前沿筛选漏了候选」。
			wantClean: true,
		},
		{
			name: "空前沿 + 既无未决又无剥夺：报告给不出理由 ⇒ 必须 fatal",
			report: &optimizer.Report{
				ClassificationCount: map[string]int{optimizer.ClassRegression: 8},
				Improvement:         map[string]float64{"cpu": 0},
			},
			wantFatal: "给不出理由",
		},
		{
			name:      "空报告（连分类都没有）⇒ 必须 fatal",
			report:    &optimizer.Report{},
			wantFatal: "给不出理由",
		},
		{
			name:      "nil 报告不得 panic",
			report:    nil,
			wantClean: true,
		},
		{
			name: "空前沿却声称有改善 ⇒ 自相矛盾",
			report: &optimizer.Report{
				ClassificationCount: map[string]int{optimizer.ClassPromising: 3},
				Improvement:         map[string]float64{"cpu": 0.4},
			},
			wantProblems: []string{"改善率应为 0"},
		},
		{
			name: "空前沿 + 有 VALID 且无剥夺 ⇒ 漏筛",
			report: &optimizer.Report{
				ClassificationCount: map[string]int{optimizer.ClassValid: 5, optimizer.ClassPromising: 1},
				Improvement:         map[string]float64{"cpu": 0},
			},
			wantProblems: []string{"漏了候选"},
		},
		{
			name: "空前沿 + 有 PARETO_OPTIMAL 且无剥夺 ⇒ 漏筛",
			report: &optimizer.Report{
				ClassificationCount: map[string]int{optimizer.ClassParetoOptimal: 3},
				Improvement:         map[string]float64{"cpu": 0},
			},
			wantProblems: []string{"漏了候选"},
		},
		{
			name: "有定论但同时有剥夺 ⇒ 不许报漏筛（真因在资格侧）",
			report: &optimizer.Report{
				ClassificationCount:        map[string]int{optimizer.ClassValid: 5},
				QualificationsDisqualified: 2,
				Improvement:                map[string]float64{"cpu": 0},
			},
			wantClean: true,
		},
		{
			name: "两条问题同时存在 ⇒ 都报出来（t.Error 不互相掩盖）",
			report: &optimizer.Report{
				ClassificationCount: map[string]int{optimizer.ClassValid: 2, optimizer.ClassPromising: 1},
				Improvement:         map[string]float64{"cpu": 0.2},
			},
			wantProblems: []string{"改善率应为 0", "漏了候选"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fatal, problems := frontDiagnosis(tc.report)
			if tc.wantFatal != "" {
				if fatal == "" {
					t.Fatalf("应判「给不出理由」（fatal），实际放行：problems=%v", problems)
				}
				if !strings.Contains(fatal, tc.wantFatal) {
					t.Fatalf("fatal 文案应含 %q，实际 %q", tc.wantFatal, fatal)
				}
				return
			}
			if fatal != "" {
				t.Fatalf("不该判 fatal（这一格是可归因的），实际 %q", fatal)
			}
			if tc.wantClean && len(problems) != 0 {
				t.Fatalf("这一格必须零噪音（假红会让正常报告被判成缺陷），实际 %v", problems)
			}
			if len(problems) != len(tc.wantProblems) {
				t.Fatalf("问题条数应为 %d（%v），实际 %d（%v）",
					len(tc.wantProblems), tc.wantProblems, len(problems), problems)
			}
			joined := strings.Join(problems, " | ")
			for _, want := range tc.wantProblems {
				if !strings.Contains(joined, want) {
					t.Fatalf("问题清单应含 %q，实际 %q", want, joined)
				}
			}
		})
	}
}

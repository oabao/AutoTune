package controlplane

import (
	"errors"
	"testing"

	"rsi-platform/internal/experiment"
	"rsi-platform/internal/warmup"
)

// 本文件证明 P0-1 的**端到端映射**：
// internal/benchmark 预热阻断时返回的 *warmup.BlockedError，
// 经 ClassifyFailure 判为 INFRASTRUCTURE_INVALID（docs/archive/superseded/phase-4-consensus.md §1.2）。
//
// 为什么这条映射必须单独有测试：
//
//	「阻断」只是执行面的结论；④ 的状态才是落库事实。
//	如果 BlockedError 落到关键词兜底路径，文案一变就会被判成
//	「未识别 ⇒ infra 可重试」甚至「候选问题（不可修复）」——
//	前者无意义重试，后者永久淘汰好候选。

// TestClassifyFailureWarmupBlockedIsInfrastructureInvalid 覆盖设计表第一行：
// 程序未启动 / 依赖不可达 / 部署失败 ⇒ INFRASTRUCTURE_INVALID。
func TestClassifyFailureWarmupBlockedIsInfrastructureInvalid(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want experiment.ExperimentStatus
	}{
		{
			name: "程序未启动",
			err: &warmup.BlockedError{
				Kind:   warmup.KindProgramNotStarted,
				Reason: "预热遇到阻断类失败（程序未启动/部署失败）：program not started",
			},
			want: experiment.ExperimentInfrastructureInvalid,
		},
		{
			name: "依赖不可达",
			err: &warmup.BlockedError{
				Kind:   warmup.KindDependency,
				Reason: "预热遇到阻断类失败（依赖不可用）：connection refused",
			},
			want: experiment.ExperimentInfrastructureInvalid,
		},
		{
			name: "readiness 未就绪（未归类）",
			err:  &warmup.BlockedError{Reason: "预热是 readiness 必要条件，失败即程序未就绪"},
			want: experiment.ExperimentInfrastructureInvalid,
		},
		{
			// 反向探针：这条文案里带 "build failed"，关键词兜底表会判**候选问题**。
			// 必须靠 BlockedError 的结构化类别把它挡在候选问题之外 ——
			// 否则「预热期启动失败」会被记成候选的错，好候选被永久淘汰（不可修复）。
			name: "程序未启动且文案里带 build failed",
			err: &warmup.BlockedError{
				Kind:   warmup.KindProgramNotStarted,
				Reason: "预热遇到阻断类失败（程序未启动/部署失败）：program not started（构建产物缺失 build failed）",
			},
			want: experiment.ExperimentInfrastructureInvalid,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := ClassifyFailure(c.err)
			if f.Status != c.want {
				t.Errorf("状态应为 %s，实际 %s（原因 %s）", c.want, f.Status, f.Reason)
			}
			if f.CandidateProblem {
				t.Errorf("预热基础设施失败不得归罪候选（不可修复方向）: %s", f.Reason)
			}
			// 落库前的失败标志位也必须一致（两层不能各判一套）。
			if !f.ToFailureFlags().InfrastructureInvalid {
				t.Errorf("FailureFlags 应标 InfrastructureInvalid，实际 %+v", f.ToFailureFlags())
			}
		})
	}
}

// TestClassifyFailureWarmupDependencyKeepsKind 验证依赖类保留 InvalidDependency
// （供 ③ 分流六类状态，不能退化成普通 infra）。
func TestClassifyFailureWarmupDependencyKeepsKind(t *testing.T) {
	f := ClassifyFailure(&warmup.BlockedError{
		Kind:   warmup.KindDependency,
		Reason: "依赖不可用",
	})
	if f.InvalidKind != InvalidDependency {
		t.Errorf("依赖类失败应带 InvalidDependency，实际 %q", f.InvalidKind)
	}
}

// TestClassifyFailureWarmupCandidateCrashIsCandidateProblem 验证
// 「候选在预热期崩溃 ⇒ 候选问题」的归因没被这条新分支吃掉。
func TestClassifyFailureWarmupCandidateCrashIsCandidateProblem(t *testing.T) {
	f := ClassifyFailure(&warmup.BlockedError{
		Kind:   warmup.KindCandidateDefect,
		Reason: "候选代码在预热阶段崩溃：panic: runtime error",
	})
	if f.Status != experiment.ExperimentFailed {
		t.Errorf("候选崩溃应为 FAILED，实际 %s", f.Status)
	}
	if !f.CandidateProblem {
		t.Errorf("候选崩溃必须标 CandidateProblem（否则同一 panic 候选会被无限重试）")
	}
}

// TestClassifyFailureWrappedWarmupBlocked 验证错误被包装后仍能识别（错误链穿透）。
func TestClassifyFailureWrappedWarmupBlocked(t *testing.T) {
	inner := &warmup.BlockedError{Kind: warmup.KindProgramNotStarted, Reason: "program not started"}
	wrapped := errors.Join(errors.New("上下文"), inner)
	f := ClassifyFailure(wrapped)
	if f.Status != experiment.ExperimentInfrastructureInvalid {
		t.Errorf("包装后的 BlockedError 应仍判 INFRASTRUCTURE_INVALID，实际 %s", f.Status)
	}
}

// TestClassifyFailureWarmupDegradedNotBlocking 反向验证：
// 降级（warmup_degraded）不会产生 BlockedError，因此不会污染分类路径。
func TestClassifyFailureWarmupDegradedNotBlocking(t *testing.T) {
	out := warmup.Outcome{Degraded: true, Reason: "预热失败但选择继续"}
	if err := out.Err(); err != nil {
		t.Fatalf("降级不应产生 error，实际 %v", err)
	}
}
